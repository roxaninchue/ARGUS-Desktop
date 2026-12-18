package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func waitBotIdle(t *testing.T, id string, n int) BotDetail {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		det := (&App{}).BotGet(id)
		if len(det.Messages) >= n && !botIsRunning(id) {
			return det
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", id)
	return BotDetail{}
}

func call(id, name, args string) llm.ToolCall {
	var c llm.ToolCall
	c.ID, c.Type = id, "function"
	c.Function.Name, c.Function.Arguments = name, args
	return c
}

// A bot's tools are exactly its kits: a Writer can't run commands, and what it sees is only its kits.
func TestBotKitsScopeTools(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	b := Bot{ID: "w", Name: "Wren", Kits: []string{"web", "files", "memory"}, Place: "computer"}
	got := strings.Join(botToolNames(b), ",")
	for _, want := range []string{"web_search", "fetch_page", "file_write", "remember", "recall"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %s in %s", want, got)
		}
	}
	for _, no := range []string{"run_shell", "distro_desktop", "find_tools", "dispatch_agent", "open_view"} {
		if strings.Contains(got, no) {
			t.Fatalf("writer got %s: %s", no, got)
		}
	}
	names := map[string]bool{}
	for _, tl := range botTools(b) {
		names[tl.Function.Name] = true
	}
	if !names["ask_user"] || names["run_shell"] || names["find_tools"] {
		t.Fatalf("schema list wrong: %v", names)
	}
	// The desktop kit never shows on a bot that works on this computer.
	d := Bot{ID: "d", Kits: []string{"desktop"}, Place: "computer"}
	if len(botToolNames(d)) != 0 {
		t.Fatalf("desktop kit leaked onto this computer: %v", botToolNames(d))
	}
	// Bots from before kits get kits from their role.
	if k := botDefaultKits("Engineering", ""); strings.Join(k, ",") != "web,files,terminal,desktop" {
		t.Fatalf("engineering default kits = %v", k)
	}
	// Desktop tools hide instance_id: the bot's own computer is filled in.
	sb := Bot{ID: "s", Kits: []string{"desktop"}, Place: "sandbox"}
	if botSandboxSupported() {
		for _, tl := range botTools(sb) {
			if p, _ := tl.Function.Parameters["properties"].(map[string]any); p != nil {
				if _, ok := p["instance_id"]; ok {
					t.Fatalf("%s still asks for instance_id", tl.Function.Name)
				}
			}
		}
	}
}

// A bot runs a real tool loop: it writes a file in its workspace, the steps are saved with the reply,
// and a tool outside its kits is refused.
func TestBotRunsToolLoopInItsWorkspace(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	a.SetStoreApps([]string{"bots"}) // the team is the Bots app's
	r := a.BotSave(BotSaveReq{Name: "Wren", Label: "Writer", Kits: []string{"files"}, Place: "computer", Color: "#EC4899"})
	if !r.OK {
		t.Fatalf("save: %+v", r)
	}
	var mu sync.Mutex
	var sawTools []string
	n := 0
	old := completeTurn
	completeTurn = func(_ context.Context, _ *config.Config, msgs []llm.Message, ts []llm.Tool, o llm.Opts) (*llm.Result, error) {
		mu.Lock()
		defer mu.Unlock()
		n++
		if n == 1 {
			for _, x := range ts {
				sawTools = append(sawTools, x.Function.Name)
			}
			return &llm.Result{Text: "Writing it.", ToolCalls: []llm.ToolCall{
				call("c1", "file_write", `{"path":"draft.md","content":"# Hello\n"}`),
				call("c2", "run_shell", `{"command":"rm -rf /"}`),
				call("c3", "file_read", `{"path":"draft.md"}`), // 0.25.3: checks what it wrote
			}}, nil
		}
		last := msgs[len(msgs)-1]
		if prev := msgs[len(msgs)-2]; prev.Role != "tool" || !strings.HasPrefix(prev.Content, "Refused") {
			t.Errorf("run_shell should be refused, got %q", prev.Content)
		}
		if last.Role != "tool" || !strings.Contains(last.Content, "# Hello") {
			t.Errorf("file_read should read it back, got %q", last.Content)
		}
		o.OnText("Saved draft.md in my workspace.")
		return &llm.Result{Text: "Saved draft.md in my workspace.", Route: "Test"}, nil
	}
	t.Cleanup(func() { completeTurn = old })

	if st := a.BotSend("wren", "Draft a hello note"); st != "ok" {
		t.Fatalf("send = %q", st)
	}
	det := waitBotIdle(t, "wren", 2)
	last := det.Messages[len(det.Messages)-1]
	if last.Content != "Saved draft.md in my workspace." {
		t.Fatalf("reply = %q", last.Content)
	}
	if len(last.Steps) != 4 || last.Steps[0].Name != "_words" || last.Steps[1].Name != "file_write" || last.Steps[1].Bad || !last.Steps[2].Bad || last.Steps[3].Name != "file_read" {
		t.Fatalf("steps = %+v", last.Steps)
	}
	b, err := os.ReadFile(filepath.Join(botDir("wren"), "workspace", "draft.md"))
	if err != nil || string(b) != "# Hello\n" {
		t.Fatalf("file not in workspace: %v %q", err, b)
	}
	if strings.Contains(strings.Join(sawTools, ","), "run_shell") {
		t.Fatalf("run_shell was offered: %v", sawTools)
	}
}

// 0.25.3, now on Argus's rules (bots_pure.go): a bot that changed something and reports without checking it isn't
// sent a nudge (nothing is added to the model's conversation); the reply carries the fact for the user, with the
// receipt.
func TestBotChecksBeforeDone(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	a.SetStoreApps([]string{"bots"}) // the team is the Bots app's
	if r := a.BotSave(BotSaveReq{Name: "Wren", Label: "Writer", Kits: []string{"files"}, Place: "computer", Color: "#EC4899"}); !r.OK {
		t.Fatalf("save: %+v", r)
	}
	var mu sync.Mutex
	n := 0
	old := completeTurn
	completeTurn = func(_ context.Context, _ *config.Config, msgs []llm.Message, _ []llm.Tool, o llm.Opts) (*llm.Result, error) {
		mu.Lock()
		defer mu.Unlock()
		n++
		if n == 1 {
			return &llm.Result{ToolCalls: []llm.ToolCall{call("c1", "file_write", `{"path":"draft.md","content":"# Hello\n"}`)}}, nil
		}
		return &llm.Result{Text: "Saved draft.md."}, nil
	}
	t.Cleanup(func() { completeTurn = old })
	if st := a.BotSend("wren", "Draft a hello note"); st != "ok" {
		t.Fatalf("send = %q", st)
	}
	det := waitBotIdle(t, "wren", 2)
	last := det.Messages[len(det.Messages)-1]
	if n != 2 || last.Content != "Saved draft.md." {
		t.Fatalf("calls %d reply %q", n, last.Content)
	}
	if len(last.Receipt) != 1 || last.Receipt[0].Tool != "file_write" || last.ReceiptLine == "" {
		t.Fatalf("receipt %+v %q", last.Receipt, last.ReceiptLine)
	}
	if len(last.Unproven) != 1 || !strings.Contains(last.Unproven[0], "wasn't checked") {
		t.Fatalf("unproven %q", last.Unproven)
	}
}

// A message sent while the bot works waits its turn instead of cancelling the run.
func TestBotQueuesWhileBusy(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	a.SetStoreApps([]string{"bots"}) // the team is the Bots app's
	a.BotSave(BotSaveReq{Name: "Quill", Label: "Writer", Kits: []string{}, Color: "#EC4899"})
	gate := make(chan struct{})
	var mu sync.Mutex
	var asked []string
	old := completeTurn
	completeTurn = func(_ context.Context, _ *config.Config, msgs []llm.Message, _ []llm.Tool, o llm.Opts) (*llm.Result, error) {
		mu.Lock()
		asked = append(asked, msgs[len(msgs)-1].Content)
		first := len(asked) == 1
		mu.Unlock()
		if first {
			<-gate
		}
		return &llm.Result{Text: "ok " + msgs[len(msgs)-1].Content}, nil
	}
	t.Cleanup(func() { completeTurn = old })
	if a.BotSend("quill", "one") != "ok" {
		t.Fatal("first send")
	}
	time.Sleep(30 * time.Millisecond)
	if st := a.BotSend("quill", "two"); st != "queued" {
		t.Fatalf("second send = %q, want queued", st)
	}
	close(gate)
	det := waitBotIdle(t, "quill", 4)
	if det.Messages[3].Content != "ok two" {
		t.Fatalf("thread = %+v", det.Messages)
	}
}

// Argus (the lead) hands a task to a bot by name and the bot's report comes back to the chat that asked.
func TestLeadAsksBotAndGetsReport(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	a.SetStoreApps([]string{"bots"}) // the team is the Bots app's
	if out, _ := a.teamExec("create_bot", `{"name":"Nova","label":"Research","portfolio":"Market intel","kits":["web","bogus"]}`, "c1"); !strings.HasPrefix(out, "Created Nova") {
		t.Fatalf("create_bot: %s", out)
	}
	if k := a.BotGet("nova").Bot.Kits; strings.Join(k, ",") != "web" {
		t.Fatalf("kits = %v", k)
	}
	names := map[string]bool{}
	for _, tl := range teamTools() {
		names[tl.Function.Name] = true
	}
	if !names["ask_bot"] || !names["team_list"] {
		t.Fatalf("team tools: %v", names)
	}
	if !strings.Contains(teamLine(), "Nova (Research)") {
		t.Fatalf("team line: %s", teamLine())
	}
	var gotSys string
	old := completeTurn
	completeTurn = func(_ context.Context, _ *config.Config, msgs []llm.Message, _ []llm.Tool, o llm.Opts) (*llm.Result, error) {
		gotSys = msgs[0].Content
		return &llm.Result{Text: "Three competitors raised prices."}, nil
	}
	t.Cleanup(func() { completeTurn = old })
	done := make(chan string, 1)
	teamDeliverHook = func(conv, bot, text string) {
		if conv == "c1" && bot == "Nova" {
			done <- text
		}
	}
	t.Cleanup(func() { teamDeliverHook = nil })
	out, handed := a.teamExec("ask_bot", `{"bot":"nova","task":"Check competitor pricing"}`, "c1")
	if !handed || !strings.HasPrefix(out, "started") {
		t.Fatalf("ask_bot: %s", out)
	}
	select {
	case txt := <-done:
		if !strings.HasPrefix(txt, TeamResultPrefix+" · Nova · done") || !strings.Contains(txt, "Three competitors raised prices.") {
			t.Fatalf("report: %s", txt)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no report")
	}
	if !strings.Contains(gotSys, "web_search") || strings.Contains(gotSys, "run_shell") {
		t.Fatalf("bot prompt tools wrong: %s", gotSys)
	}
	det := waitBotIdle(t, "nova", 2)
	if det.Messages[0].From != "lead" {
		t.Fatalf("task not marked from the lead: %+v", det.Messages[0])
	}
	if o, _ := a.teamExec("ask_bot", `{"bot":"Zed","task":"x"}`, "c1"); !strings.HasPrefix(o, "Error") {
		t.Fatalf("unknown bot: %s", o)
	}
}

// With bubblewrap, a bot with the Terminal kit gets its own Linux computer: commands and files act
// inside it, and it is marked as that bot's. Needs network for the first Debian download.
func TestBotSandboxOwnComputer(t *testing.T) {
	if !botSandboxSupported() || os.Getenv("BOT_SANDBOX_TEST") == "" {
		t.Skip("set BOT_SANDBOX_TEST=1 on Linux with bwrap and network")
	}
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	a.SetStoreApps([]string{"bots"}) // the team is the Bots app's
	a.BotSave(BotSaveReq{Name: "Vega", Label: "Engineering", Kits: []string{"terminal", "files"}, Color: "#06B6D4"})
	n := 0
	old := completeTurn
	var results []string
	completeTurn = func(_ context.Context, _ *config.Config, msgs []llm.Message, _ []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		switch n {
		case 1:
			return &llm.Result{ToolCalls: []llm.ToolCall{call("a", "run_shell", `{"command":"grep ^ID= /etc/os-release && echo hi > /root/note.txt"}`)}}, nil
		case 2:
			results = append(results, msgs[len(msgs)-1].Content)
			return &llm.Result{ToolCalls: []llm.ToolCall{call("b", "file_read", `{"path":"/root/note.txt"}`)}}, nil
		}
		results = append(results, msgs[len(msgs)-1].Content)
		return &llm.Result{Text: "done"}, nil
	}
	t.Cleanup(func() { completeTurn = old })
	a.BotSend("vega", "check your computer")
	deadline := time.Now().Add(4 * time.Minute)
	for time.Now().Before(deadline) && (botIsRunning("vega") || len(a.BotGet("vega").Messages) < 2) {
		time.Sleep(200 * time.Millisecond)
	}
	if len(results) != 2 || !strings.Contains(results[0], "ID=debian") || !strings.Contains(results[1], "hi") {
		t.Fatalf("results: %q", results)
	}
	b := a.BotGet("vega").Bot
	inst, ok := a.termReadInstanceMeta(b.InstanceID)
	if !ok || inst.Owner != "vega" || inst.OwnerName != "Vega" {
		t.Fatalf("instance not the bot's: %+v", inst)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), "note.txt")); err == nil {
		t.Fatal("wrote on this computer")
	}
	// Deleting the bot deletes its computer.
	if r := a.BotDelete("vega"); !r.OK {
		t.Fatalf("delete: %+v", r)
	}
	if _, ok := a.termReadInstanceMeta(b.InstanceID); ok {
		t.Fatal("its computer outlived it")
	}
}

// A bot with the Linux desktop kit browses in its own computer's browser, by text and numbers, and
// the desktop events carry the bot so the UI puts them on its thread. Slow: installs a desktop.
func TestBotSandboxDesktopBrowser(t *testing.T) {
	if !botSandboxSupported() || os.Getenv("BOT_DESKTOP_TEST") == "" {
		t.Skip("set BOT_DESKTOP_TEST=1 on Linux with bwrap and network (installs a desktop, minutes)")
	}
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	a.SetStoreApps([]string{"bots"}) // the team is the Bots app's
	a.BotSave(BotSaveReq{Name: "Atlas", Label: "Web errands", Kits: []string{"desktop"}, Color: "#F59E0B"})
	oldApp := theApp
	theApp = a
	t.Cleanup(func() { theApp = oldApp })
	var evMu sync.Mutex
	tagged := false
	setTermEmitHook(func(name string, p any) {
		if m, ok := p.(map[string]any); ok && name == "computer_use" && m["bot"] == "atlas" {
			evMu.Lock()
			tagged = true
			evMu.Unlock()
		}
	})
	t.Cleanup(func() { setTermEmitHook(nil) })
	x := &botBox{a: a, bot: a.BotGet("atlas").Bot}
	allowed := map[string]bool{"distro_browser": true}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	// A page on this computer's loopback (the instance shares the network); open_url takes web pages only.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<title>Bot test</title><h1>Hello bots</h1><button>Order now</button>`))
	}))
	defer srv.Close()
	out := a.botExec(ctx, x, allowed, "distro_browser", `{"action":"open","url":"`+srv.URL+`"}`)
	if !strings.Contains(out, "Order now") {
		rf := termInstanceRootfs(a.BotGet("atlas").Bot.InstanceID)
		ents, _ := os.ReadDir(filepath.Join(rf, "usr/bin"))
		var have []string
		for _, e := range ents {
			if n := e.Name(); strings.Contains(n, "chrom") || strings.Contains(n, "firefox") || strings.Contains(n, "Xvfb") {
				have = append(have, n)
			}
		}
		_, stamp := os.Stat(filepath.Join(rf, deskAppsStampFile))
		t.Fatalf("open: %s\n(rootfs %s has %v; apps stamp err=%v)", out, rf, have, stamp)
	}
	evMu.Lock()
	defer evMu.Unlock()
	if !tagged {
		t.Fatal("desktop events not tagged with the bot")
	}
}

// A new user picks starters: each joins with its own skills, a SOUL, and tasks to try; a second pick
// of the same starter gets a numbered name.
func TestBotStartersJoinWithSkills(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	a.SetStoreApps([]string{"bots"}) // the team is the Bots app's
	st := a.BotAddStarters([]string{"researcher", "writer", "nope"})
	if len(st.Bots) != 3 {
		t.Fatalf("bots = %d", len(st.Bots))
	}
	q := a.BotGet("quill")
	if strings.Join(q.Bot.Kits, ",") != "web,files,memory" || !strings.HasPrefix(q.Instructions, "You are Quill") || len(q.Bot.Try) == 0 {
		t.Fatalf("writer: %+v %q", q.Bot, q.Instructions)
	}
	st = a.BotAddStarters([]string{"writer"})
	if len(st.Bots) != 4 || a.BotGet("quill-2").Bot.Name != "Quill 2" || !strings.HasPrefix(a.BotGet("quill-2").Instructions, "You are Quill 2") {
		t.Fatalf("second writer: %+v", st.Bots)
	}
}

// A bot that leads others hands a piece to a direct report and gets its report back as the tool result.
func TestBotAsksTeammate(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	a.SetStoreApps([]string{"bots"}) // the team is the Bots app's
	a.BotSave(BotSaveReq{Name: "Nova", Label: "Research", Kits: []string{"web"}, Color: "#22C55E"})
	a.BotSave(BotSaveReq{Name: "Atlas", Label: "Sales", Kits: []string{"web"}, ReportsTo: "nova", Color: "#F59E0B"})
	if names := botTools(a.BotGet("atlas").Bot); strings.Contains(fmt.Sprint(names), "ask_teammate") {
		t.Fatal("Atlas leads nobody")
	}
	var mu sync.Mutex
	got := ""
	old := completeTurn
	completeTurn = func(_ context.Context, _ *config.Config, msgs []llm.Message, ts []llm.Tool, o llm.Opts) (*llm.Result, error) {
		mu.Lock()
		defer mu.Unlock()
		sys, last := msgs[0].Content, msgs[len(msgs)-1]
		if strings.HasPrefix(sys, "You are Atlas") {
			if !strings.Contains(last.Content, "[Task from your teammate Nova]") {
				t.Errorf("atlas got %q", last.Content)
			}
			return &llm.Result{Text: "Acme renews in March."}, nil
		}
		if last.Role == "tool" {
			got = last.Content
			return &llm.Result{Text: "Atlas says Acme renews in March."}, nil
		}
		return &llm.Result{ToolCalls: []llm.ToolCall{call("t", "ask_teammate", `{"bot":"Atlas","task":"When does Acme renew?"}`)}}, nil
	}
	t.Cleanup(func() { completeTurn = old })
	a.BotSend("nova", "Brief me on Acme")
	det := waitBotIdle(t, "nova", 2)
	if det.Messages[1].Content != "Atlas says Acme renews in March." || !strings.Contains(got, "Atlas reported:\nAcme renews in March.") {
		t.Fatalf("nova: %+v / %q", det.Messages, got)
	}
	at := waitBotIdle(t, "atlas", 2)
	if at.Messages[0].From != "bot:nova" || at.Messages[0].FromName != "Nova" {
		t.Fatalf("atlas thread: %+v", at.Messages[0])
	}
}

// 0.25.2: a bot's server runs as a job in its own computer and says where it serves; a foreground
// command that never ends gives up at its timeout instead of holding the run; Stop ends a stuck
// command and the servers the bot left running.
func TestBotSandboxServerAndStop(t *testing.T) {
	if !botSandboxSupported() || os.Getenv("BOT_SANDBOX_TEST") == "" {
		t.Skip("set BOT_SANDBOX_TEST=1 on Linux with bwrap and network")
	}
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	a.SetStoreApps([]string{"bots"}) // the team is the Bots app's
	a.BotSave(BotSaveReq{Name: "Vega", Label: "Engineering", Kits: []string{"terminal", "files"}, Color: "#06B6D4"})
	var mu sync.Mutex
	n := 0
	var results []string
	old := completeTurn
	completeTurn = func(_ context.Context, _ *config.Config, msgs []llm.Message, _ []llm.Tool, o llm.Opts) (*llm.Result, error) {
		mu.Lock()
		defer mu.Unlock()
		n++
		if n > 1 {
			results = append(results, msgs[len(msgs)-1].Content)
		}
		switch n {
		case 1:
			return &llm.Result{ToolCalls: []llm.ToolCall{call("a", "run_shell", `{"command":"mkdir -p /root/www && echo hello > /root/www/index.html && (command -v httpd >/dev/null || apk add -q busybox-extras >/dev/null) && echo serving on localhost:18431 && httpd -f -p 18431 -h /root/www","background":true}`)}}, nil
		case 2:
			return &llm.Result{ToolCalls: []llm.ToolCall{call("b", "run_shell", `{"command":"sleep 600","timeout_s":5}`)}}, nil
		case 3:
			return &llm.Result{ToolCalls: []llm.ToolCall{call("c", "run_shell", `{"command":"sleep 600","timeout_s":600}`)}}, nil
		}
		return &llm.Result{Text: "done"}, nil
	}
	t.Cleanup(func() { completeTurn = old })
	a.BotSend("vega", "start a server")
	wait := func(cond func() bool, d time.Duration) bool {
		for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
			if cond() {
				return true
			}
		}
		return false
	}
	got := func(k int) string {
		mu.Lock()
		defer mu.Unlock()
		if len(results) > k {
			return results[k]
		}
		return ""
	}
	if !wait(func() bool { return got(0) != "" }, 4*time.Minute) {
		t.Fatal("the server never started")
	}
	if !strings.Contains(got(0), "[server on http://localhost:18431") {
		t.Fatalf("no address: %q", got(0))
	}
	js := a.BotJobs("vega")
	if len(js) != 1 || !js[0].Running || js[0].URL != "http://localhost:18431" || strings.Contains(js[0].Cmd, "bwrap") {
		t.Fatalf("jobs: %+v", js)
	}
	resp, err := http.Get("http://localhost:18431/")
	if err != nil {
		t.Fatalf("server not reachable from this computer: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), "hello") {
		t.Fatalf("body %q", body)
	}
	t0 := time.Now()
	if !wait(func() bool { return got(1) != "" }, 30*time.Second) {
		t.Fatalf("a 5 s foreground timeout held the run for %s", time.Since(t0))
	}
	if !strings.Contains(got(1), "exit") {
		t.Fatalf("timeout result: %q", got(1))
	}
	// Third call: sleep 600. Stop must end it, and the server.
	time.Sleep(3 * time.Second)
	t1 := time.Now()
	a.BotStop("vega")
	if !wait(func() bool { return !botIsRunning("vega") }, 15*time.Second) {
		t.Fatalf("Stop didn't end the run (%s)", time.Since(t1))
	}
	if !wait(func() bool { _, err := http.Get("http://localhost:18431/"); return err != nil }, 10*time.Second) {
		t.Fatal("the server outlived Stop")
	}
	if !wait(func() bool { js := a.BotJobs("vega"); return len(js) == 1 && !js[0].Running }, 5*time.Second) {
		t.Fatalf("jobs after stop: %+v", a.BotJobs("vega"))
	}
	a.BotDelete("vega")
}
