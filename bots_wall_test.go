package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// wallBot saves a bot that works in a folder on this computer and returns its box and allowed tools.
func wallBot(t *testing.T, a *App, name string, kits ...string) (*botBox, map[string]bool) {
	t.Helper()
	if r := a.BotSave(BotSaveReq{Name: name, Label: "Writer", Kits: kits, Place: "computer", Color: "#EC4899"}); !r.OK {
		t.Fatalf("save: %+v", r)
	}
	b := a.BotGet(strings.ToLower(name)).Bot
	botResolve(&b)
	allowed := map[string]bool{}
	for _, tl := range botTools(b) {
		allowed[tl.Function.Name] = true
	}
	return &botBox{a: a, bot: b}, allowed
}

// Agent chat is Argus chat: every tool a bot shares with Argus has Argus's own schema, word for word.
func TestBotToolsAreArgusTools(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	b := Bot{ID: "w", Name: "Wren", Kits: []string{"web", "files", "memory", "terminal"}, Place: "sandbox"}
	pure := botPureSchemas()
	n := 0
	for _, tl := range botTools(b) {
		want, ok := pure[tl.Function.Name]
		if !ok {
			continue
		}
		n++
		if !reflect.DeepEqual(want, tl) {
			t.Errorf("%s differs from Argus's schema", tl.Function.Name)
		}
	}
	if n < 11 { // run_shell, 3 readers, 2 writers, web_search, fetch_page, recall, remember, forget, argus_status
		t.Fatalf("only %d Argus tools on the bot", n)
	}
	for _, tl := range botTools(b) {
		for _, old := range []string{"memory_save", "memory_update", "memory_search", "http_request", "download_file", "browser_open"} {
			if tl.Function.Name == old {
				t.Errorf("bot still carries %s", old)
			}
		}
	}
}

// No terminal on the user's computer: the Terminal kit needs the bot's own Linux computer.
func TestBotNoTerminalOnUsersComputer(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	x, allowed := wallBot(t, a, "Wren", "terminal", "files")
	if allowed[pureShellName] {
		t.Fatal("run_shell offered to a bot that works on the user's computer")
	}
	if out := a.botShell(context.Background(), x, `{"command":"echo hi"}`); !strings.HasPrefix(out, "Not run:") || !strings.Contains(out, "no terminal") {
		t.Fatalf("botShell ran on this computer: %q", out)
	}
	if out := a.botExec(context.Background(), x, map[string]bool{pureShellName: true}, pureShellName, `{"command":"echo hi"}`); !strings.HasPrefix(out, "Not run:") {
		t.Fatalf("run_shell got through: %q", out)
	}
}

// A bot on this computer reaches its workspace and nothing else: no card, no way round it with .., ~ or a symlink.
func TestBotFilesStayInWorkspace(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	x, allowed := wallBot(t, a, "Wren", "files")
	old := pureConfirmHook
	pureConfirmHook = nil // no test answer: a card would wait on the bot's thread and the test would hang
	t.Cleanup(func() { pureConfirmHook = old })

	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	_ = os.WriteFile(secret, []byte("user's file"), 0o600)
	ws := botFolder(x.bot)
	_ = os.Symlink(outside, filepath.Join(ws, "escape"))

	ctx := context.Background()
	q := strconv.Quote // Windows paths carry backslashes, which must be escaped inside JSON
	root := "/"
	if v := filepath.VolumeName(outside); v != "" {
		root = v + `\` // "/" isn't absolute on Windows; the drive's root is
	}
	noVol := strings.TrimPrefix(filepath.ToSlash(strings.TrimPrefix(secret, filepath.VolumeName(secret))), "/")
	for _, c := range []struct{ name, args string }{
		{"file_read", `{"path":` + q(secret) + `}`},
		{"file_read", `{"path":` + q("../../../../../../"+noVol) + `}`},
		{"file_read", `{"path":"escape/secret.txt"}`},
		{"file_read", `{"path":"~/.bashrc"}`},
		{"file_list", `{"path":` + q(root) + `}`},
		{"file_search", `{"pattern":"user","path":` + q(outside) + `}`},
		{"file_write", `{"path":` + q(filepath.Join(outside, "new.txt")) + `,"content":"x"}`},
		{"file_write", `{"path":"escape/new.txt","content":"x"}`},
		{"file_edit", `{"path":` + q(secret) + `,"old_text":"user","new_text":"bot"}`},
	} {
		out := a.botExec(ctx, x, allowed, c.name, c.args)
		if !strings.HasPrefix(out, "Not run:") || !strings.Contains(out, "outside") {
			t.Errorf("%s %s got through: %q", c.name, c.args, out)
		}
	}
	if b, _ := os.ReadFile(secret); string(b) != "user's file" {
		t.Fatal("the user's file changed")
	}
	if _, err := os.Stat(filepath.Join(outside, "new.txt")); err == nil {
		t.Fatal("a file was written outside the workspace")
	}
	// Inside its workspace it works like Argus, with no card: the wall already kept it there.
	if out := a.botExec(ctx, x, allowed, "file_write", `{"path":"notes/a.md","content":"# A\n"}`); !strings.HasPrefix(out, "Wrote") && !strings.Contains(out, "a.md") {
		t.Fatalf("write in workspace: %q", out)
	}
	if out := a.botExec(ctx, x, allowed, "file_read", `{"path":"notes/a.md"}`); !strings.Contains(out, "# A") {
		t.Fatalf("read in workspace: %q", out)
	}
	if b, err := os.ReadFile(filepath.Join(ws, "notes", "a.md")); err != nil || string(b) != "# A\n" {
		t.Fatalf("not in the workspace: %v %q", err, b)
	}
}

// No bot reaches another bot's computer or folder.
func TestBotNoOtherBotsComputer(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	x, allowed := wallBot(t, a, "Wren", "files")
	wallBot(t, a, "Sol", "files")
	botUpdate("sol", func(b *Bot) { b.InstanceID = "inst-sol-1234" })
	sol := botFolder(a.BotGet("sol").Bot)
	_ = os.WriteFile(filepath.Join(sol, "plan.md"), []byte("sol's"), 0o600)
	ctx := context.Background()
	for _, c := range []struct{ name, args string }{
		{"file_read", `{"path":"` + filepath.Join(sol, "plan.md") + `"}`},
		{"file_list", `{"path":"` + filepath.Dir(sol) + `"}`},
		{"terminal_env", `{"action":"run","instance_id":"inst-sol-1234","command":"ls"}`},
	} {
		out := a.botExec(ctx, x, map[string]bool{c.name: allowed[c.name] || c.name == "terminal_env"}, c.name, c.args)
		if !strings.HasPrefix(out, "Not run:") {
			t.Errorf("%s reached Sol: %q", c.name, out)
		}
	}
}

// No fetch to the user's computer or network; the public web works as in the main chat.
func TestBotNoLocalNetwork(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	x, allowed := wallBot(t, a, "Wren", "web")
	oldF := pureFetchHook
	pureFetchHook = func(u string, private bool) (int, string, string, string, error) {
		if private {
			t.Errorf("fetched as private: %s", u)
		}
		return 200, u, "text/plain", "hello from the web", nil
	}
	t.Cleanup(func() { pureFetchHook = oldF })
	ctx := context.Background()
	for _, u := range []string{"http://localhost:8080/", "http://127.0.0.1/", "192.168.1.1", "http://[::1]/", "http://169.254.169.254/latest"} {
		args, _ := json.Marshal(map[string]string{"url": u})
		if out := a.botExec(ctx, x, allowed, "fetch_page", string(args)); !strings.HasPrefix(out, "Not fetched:") || !strings.Contains(out, "can't reach") {
			t.Errorf("%s got through: %q", u, out)
		}
	}
	oldH := pureHostHook
	pureHostHook = func(string) bool { return false }
	t.Cleanup(func() { pureHostHook = oldH })
	if out := a.botExec(ctx, x, allowed, "fetch_page", `{"url":"https://example.com"}`); !strings.Contains(out, "hello from the web") {
		t.Fatalf("public page: %q", out)
	}
}

// An approval card from a runner the main chat shares lands with the caller (a bot's thread), not the main chat.
func TestAskerRoutesCards(t *testing.T) {
	a := &App{pending: map[string]chan int{}}
	got := ""
	ctx := withAsker(context.Background(), func(_ context.Context, title, detail string) bool { got = title + "|" + detail; return true })
	if v := a.pureChoiceWith(ctx, "Save to memory?", "x", "", "", nil); v != 1 || got != "Save to memory?|x" {
		t.Fatalf("v=%d got=%q", v, got)
	}
	ctx = withAsker(context.Background(), func(context.Context, string, string) bool { return false })
	if v := a.pureChoiceWith(ctx, "t", "d", "", "", nil); v != 0 {
		t.Fatalf("no = %d", v)
	}
}

// A bot's calls get the main chat's repairs: read_file and {"filepath": …} still read the file.
func TestBotGetsArgusRepairs(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	wallBot(t, a, "Wren", "files")
	_ = os.WriteFile(filepath.Join(botFolder(a.BotGet("wren").Bot), "hello.txt"), []byte("hi there"), 0o600)
	var mu sync.Mutex
	n := 0
	var seen string
	old := completeTurn
	completeTurn = func(_ context.Context, _ *config.Config, msgs []llm.Message, _ []llm.Tool, o llm.Opts) (*llm.Result, error) {
		mu.Lock()
		defer mu.Unlock()
		n++
		if n == 1 {
			return &llm.Result{ToolCalls: []llm.ToolCall{call("c1", "read_file", `{"file_path":"hello.txt"}`)}}, nil
		}
		seen = msgs[len(msgs)-1].Content
		return &llm.Result{Text: "It says hi there."}, nil
	}
	t.Cleanup(func() { completeTurn = old })
	if st := a.BotSend("wren", "what's in hello.txt?"); st != "ok" {
		t.Fatalf("send = %q", st)
	}
	waitBotIdle(t, "wren", 2)
	if !strings.Contains(seen, "hi there") {
		t.Fatalf("read_file wasn't repaired: %q", seen)
	}
}

// The system line says what the bot reaches, as a fact.
func TestBotSystemLineNamesTheWall(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	x, _ := wallBot(t, a, "Wren", "files")
	line := a.botSystemPrompt(x.bot, "", nil)
	if !strings.Contains(line, "nothing else") || !strings.Contains(line, "no terminal runs there") {
		t.Fatalf("wall missing: %q", line)
	}
	s := Bot{ID: "v", Name: "Vega", Kits: []string{"terminal"}, Place: "sandbox"}
	if botPlace(s) == "sandbox" && !strings.Contains(botWallLine(s), "outside its reach") {
		t.Fatalf("sandbox wall: %q", botWallLine(s))
	}
}

// In its own Linux computer a bot's commands and files see that computer only: a file on this computer is not
// there, and what it writes stays in its own computer. Needs bwrap and network (the first Alpine download).
func TestBotSandboxWall(t *testing.T) {
	if !botSandboxSupported() || os.Getenv("BOT_SANDBOX_TEST") == "" {
		t.Skip("set BOT_SANDBOX_TEST=1 on Linux with bwrap and network")
	}
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	a.BotSave(BotSaveReq{Name: "Vega", Label: "Engineering", Kits: []string{"terminal", "files"}, Color: "#06B6D4"})
	b := a.BotGet("vega").Bot
	botResolve(&b)
	if botPlace(b) != "sandbox" {
		t.Fatalf("place %s", botPlace(b))
	}
	secret := filepath.Join(t.TempDir(), "host-secret.txt")
	_ = os.WriteFile(secret, []byte("HOSTONLY"), 0o600)
	hostTmp := filepath.Join(os.Getenv("HOME"), "argus-wall-probe.txt")
	_ = os.Remove(hostTmp)
	x := &botBox{a: a, bot: b}
	allowed := map[string]bool{}
	for _, tl := range botTools(b) {
		allowed[tl.Function.Name] = true
	}
	ctx := context.Background()
	if out := a.botExec(ctx, x, allowed, "run_shell", `{"command":"cat `+secret+`; echo done"}`); strings.Contains(out, "HOSTONLY") || !strings.Contains(out, "done") {
		t.Fatalf("run_shell saw this computer: %q", out)
	}
	if out := a.botExec(ctx, x, allowed, "file_read", `{"path":"`+secret+`"}`); strings.Contains(out, "HOSTONLY") {
		t.Fatalf("file_read saw this computer: %q", out)
	}
	if out := a.botExec(ctx, x, allowed, "file_write", `{"path":"/root/argus-wall-probe.txt","content":"in vega"}`); !strings.Contains(out, "Wrote") {
		t.Fatalf("write in its computer: %q", out)
	}
	if _, err := os.Stat(hostTmp); err == nil {
		t.Fatal("the write landed on this computer")
	}
	if out := a.botExec(ctx, x, allowed, "run_shell", `{"command":"cat /root/argus-wall-probe.txt"}`); !strings.Contains(out, "in vega") {
		t.Fatalf("its own file: %q", out)
	}
	_ = a.BotDelete("vega")
}
