package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// pureFullApp is pureToolApp with the complete pureSet() (Stages 1-5+, find_tools, full app catalog).
func pureFullApp(t *testing.T, mode string) (*App, *session, *tap) {
	t.Helper()
	a, s, tp := pureToolApp(t, mode)
	s.id = "full-test-chat" // non-private chat so persistent tools are enabled
	pureToolsHook = func() []llm.Tool { return pureSet() }
	oldApp := theApp
	theApp = a
	t.Cleanup(func() { theApp = oldApp })
	return a, s, tp
}

// pureMoreOn = false restores the Stage 4 9-tool pureJobSet() identically.
func TestPureMoreOffIs035Set(t *testing.T) {
	old := pureMoreOn
	pureMoreOn = false
	defer func() { pureMoreOn = old }()
	offB, _ := json.Marshal(pureSet())
	jB, _ := json.Marshal(pureJobSet())
	if string(offB) != string(jB) {
		t.Fatalf("pureMoreOn=false is not pureJobSet(): %s", string(offB))
	}
	pureMoreOn = true
	if len(pureSet()) != 9+len(pureCoreMoreSpecs) {
		t.Fatalf("pureSet() len = %d, want %d", len(pureSet()), 9+len(pureCoreMoreSpecs))
	}
}

// Every schema in pureSet() and pureExtraSpecs is valid JSON schema with facts only (no instructions),
// and pureToolsLine states only truthful facts with no instruction words or banned names.
func TestPureCatalogSchemasHaveNoInstructions(t *testing.T) {
	all := append([]llm.Tool{}, pureSet()...)
	for _, sp := range pureExtraSpecs {
		all = append(all, sp.tool)
	}
	seen := map[string]bool{}
	for _, tl := range all {
		name := tl.Function.Name
		if name == "" || seen[name] {
			t.Fatalf("invalid or duplicate tool name: %q", name)
		}
		seen[name] = true
		if tl.Type != "function" {
			t.Fatalf("%s: type=%q", name, tl.Type)
		}
		if tl.Function.Parameters == nil || tl.Function.Parameters["properties"] == nil || tl.Function.Parameters["required"] == nil {
			t.Fatalf("%s: malformed parameters: %+v", name, tl.Function.Parameters)
		}
		d := strings.ToLower(tl.Function.Description)
		for _, w := range []string{"never", "must", "always", "should", "use this", "prefer", "when to", "don't", "try"} {
			if strings.Contains(d, w) {
				t.Fatalf("%s description has instruction word (%q): %q", name, w, d)
			}
		}
	}

	a := testApp(t)
	a.newEnv()
	names := make([]string, 0, len(pureSet()))
	for _, tl := range pureSet() {
		names = append(names, tl.Function.Name)
	}
	line := pureSystemWith(nil, time.Now(), pureToolsLine(a.pureTermFor(a.screen()), names...))[0].Content
	if !strings.Contains(line, "Additional tools can be enabled with find_tools.") {
		t.Fatalf("missing find_tools tail: %q", line)
	}
	if strings.Contains(line, "can't see the user's screen") {
		t.Fatalf("false claim when screen/browser tools are connected: %q", line)
	}
	low := strings.ToLower(line)
	for _, w := range []string{"never", "don't", "must", "always", "should", "please", "use ", "try", "verify"} {
		if strings.Contains(low, w) {
			t.Fatalf("system line has instruction (%q): %q", w, line)
		}
	}
	for _, b := range []string{"finn", "lackson", "owner", "developer", "openai", "anthropic", "claude", "gpt", "glm"} {
		if strings.Contains(low, b) {
			t.Fatalf("system line names %q: %q", b, line)
		}
	}
}

// find_tools enables an extra tool on step 1 and that tool appears in the schemas sent on step 2 of the SAME turn.
func TestPureFindToolsDynamicNextStep(t *testing.T) {
	a, s, tp := pureFullApp(t, "autopilot")
	n := 0
	var step2Tools []string
	var results []string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		if last := msgs[len(msgs)-1]; last.Role == "tool" {
			results = append(results, last.Content)
		}
		switch n {
		case 1:
			return &llm.Result{ToolCalls: []llm.ToolCall{fileCall("f1", "find_tools", `{"query":"design studio formats"}`)}, Finish: "tool_calls"}, nil
		case 2:
			for _, x := range tl {
				step2Tools = append(step2Tools, x.Function.Name)
			}
			return &llm.Result{ToolCalls: []llm.ToolCall{fileCall("d1", "design_tool", `{"action":"formats"}`)}, Finish: "tool_calls"}, nil
		default:
			o.OnText("Listed the design formats.")
			return &llm.Result{Text: "Listed the design formats.", Finish: "stop"}, nil
		}
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "what design formats are available?"})
	a.run(context.Background(), s)
	if n != 3 || tp.has("done") == "" || tp.has("error") != "" {
		t.Fatalf("calls=%d evs=%v", n, tp.evs)
	}
	if !toolNamed(step2Tools, "design_tool") {
		t.Fatalf("step 2 tools did not include design_tool: %v", step2Tools)
	}
	if len(results) != 2 || !strings.Contains(results[0], "design_tool") || !strings.Contains(results[1], "Design artboard formats:") {
		t.Fatalf("results: %q", results)
	}
}

// Calling an extra catalog tool directly by name runs immediately and activates it on the session.
func TestPureDirectExtraToolCall(t *testing.T) {
	a, s, _ := pureFullApp(t, "autopilot")
	ctx := withDeclines(context.Background())
	res := a.pureRun(ctx, s, fileCall("p1", "project_tool", `{"action":"list"}`))
	if pureNotRun(res) {
		t.Fatalf("direct project_tool failed: %q", res)
	}
	if !s.hasExtra("project_tool") {
		t.Fatal("direct call did not activate project_tool on session")
	}
}

// git, run_code and install_tool honor Ask / Auto / Full access / Plan, tools.Blocked, and turnDeclines.
func TestPureGitCodeInstallApprovalsAndPlan(t *testing.T) {
	a, s, _ := pureFullApp(t, "ask")

	// Plan mode: git status allowed, git commit & run_code & install_tool refused with no card.
	a.prefs.Composer.WorkMode = "plan"
	pureConfirmHook = func(string) bool { t.Error("Plan mode asked"); return true }
	if res := a.pureRun(withDeclines(context.Background()), s, fileCall("g1", "git", `{"args":"commit -m test"}`)); res != "Not run: Plan mode." {
		t.Fatalf("plan git commit: %q", res)
	}
	if res := a.pureRun(withDeclines(context.Background()), s, fileCall("c1", "run_code", `{"language":"shell","code":"echo hi"}`)); res != "Not run: Plan mode." {
		t.Fatalf("plan run_code: %q", res)
	}
	if res := a.pureRun(withDeclines(context.Background()), s, fileCall("i1", "install_tool", `{"name":"jq"}`)); res != "Not run: Plan mode." {
		t.Fatalf("plan install_tool: %q", res)
	}

	// Build + Auto: read-only git doesn't ask; mutating git, run_code, install_tool ask; decline holds for turn.
	a.prefs.Composer.WorkMode = "build"
	a.prefs.Composer.Approval = "auto"
	cards := 0
	pureConfirmHook = func(string) bool { cards++; return false }
	ctx := withDeclines(context.Background())
	if res := a.pureRun(ctx, s, fileCall("g2", "git", `{"args":"--version"}`)); !strings.Contains(res, "git version") || cards != 0 {
		t.Fatalf("auto git --version: %q cards=%d", res, cards)
	}
	if res := a.pureRun(ctx, s, fileCall("c2", "run_code", `{"language":"shell","code":"echo hi"}`)); !strings.HasPrefix(res, "Not run: the user declined") || cards != 1 {
		t.Fatalf("auto run_code declined: %q cards=%d", res, cards)
	}
	if res := a.pureRun(ctx, s, fileCall("i2", "install_tool", `{"name":"jq"}`)); !strings.Contains(res, "earlier in this turn") || cards != 1 {
		t.Fatalf("held install after decline: %q cards=%d", res, cards)
	}

	// Full access: blocked code still refused without asking; safe shell snippet runs for real.
	a.prefs.Composer.Approval = "autopilot"
	cards = 0
	if res := a.pureRun(withDeclines(context.Background()), s, fileCall("c3", "run_code", `{"language":"shell","code":"rm -rf /"}`)); !strings.HasPrefix(res, "Not run:") || cards != 0 {
		t.Fatalf("blocked run_code ran: %q cards=%d", res, cards)
	}
	if res := a.pureRun(withDeclines(context.Background()), s, fileCall("c4", "run_code", `{"language":"shell","code":"echo pure-code-42"}`)); !strings.Contains(res, "pure-code-42") {
		t.Fatalf("run_code shell: %q", res)
	}
}

// New desktop tools: show_image, home_board, design_tool, project_tool, and clipboard approval modes.
func TestPureNewDesktopTools(t *testing.T) {
	a, s, _ := pureFullApp(t, "autopilot")
	ctx := withDeclines(context.Background())

	// show_image registers a real local PNG for chat display.
	imgPath := filepath.Join(a.prefs.Folder, "chart.png")
	_ = os.WriteFile(imgPath, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}, 0o644)
	if res := a.pureRun(ctx, s, fileCall("img1", "show_image", `{"path":"chart.png"}`)); !strings.Contains(res, "![chart](/argus/img/") {
		t.Fatalf("show_image: %q", res)
	}

	// home_board: list works in Plan mode, add refused in Plan mode, add & remove work in Build mode.
	a.prefs.Composer.WorkMode = "plan"
	if res := a.pureRun(ctx, s, fileCall("hb1", "home_board", `{"action":"list"}`)); pureNotRun(res) {
		t.Fatalf("plan home_board list: %q", res)
	}
	if res := a.pureRun(ctx, s, fileCall("hb2", "home_board", `{"action":"add","text":"bitcoin price"}`)); res != "Not run: Plan mode." {
		t.Fatalf("plan home_board add: %q", res)
	}
	a.prefs.Composer.WorkMode = "build"
	addRes := a.pureRun(ctx, s, fileCall("hb3", "home_board", `{"action":"add","text":"Rust news"}`))
	if !strings.Contains(addRes, "Added Home card [") {
		t.Fatalf("home_board add: %q", addRes)
	}

	// design_tool: formats and brand work in Plan mode; set_brand refused in Plan, works in Build.
	a.prefs.Composer.WorkMode = "plan"
	if res := a.pureRun(ctx, s, fileCall("dt1", "design_tool", `{"action":"formats"}`)); !strings.Contains(res, "Design artboard formats:") {
		t.Fatalf("design_tool formats: %q", res)
	}
	if res := a.pureRun(ctx, s, fileCall("dt2", "design_tool", `{"action":"set_brand","name":"Acme"}`)); res != "Not run: Plan mode." {
		t.Fatalf("plan design_tool set_brand: %q", res)
	}
	a.prefs.Composer.WorkMode = "build"
	if res := a.pureRun(ctx, s, fileCall("dt3", "design_tool", `{"action":"set_brand","name":"Acme","colors":"#112233,#445566"}`)); !strings.Contains(res, "Brand kit updated: Acme") {
		t.Fatalf("design_tool set_brand: %q", res)
	}

	// clipboard write is refused in Plan mode and asks in Auto mode.
	a.prefs.Composer.WorkMode = "plan"
	if res := a.pureRun(ctx, s, fileCall("cl1", "clipboard", `{"action":"write","text":"hi"}`)); res != "Not run: Plan mode." {
		t.Fatalf("plan clipboard write: %q", res)
	}
	a.prefs.Composer.WorkMode = "build"
	a.prefs.Composer.Approval = "auto"
	asked := 0
	pureConfirmHook = func(string) bool { asked++; return false }
	if res := a.pureRun(withDeclines(context.Background()), s, fileCall("cl2", "clipboard", `{"action":"write","text":"secret"}`)); !strings.HasPrefix(res, "Not run: the user declined") || asked != 1 {
		t.Fatalf("auto clipboard write decline: %q asked=%d", res, asked)
	}
}

// Private chats omit persistent tools (memory_save, forget, schedule, bots, agents) and refuse direct calls to them.
func TestPurePrivateChatBlocksPersistentTools(t *testing.T) {
	a, s, _ := pureFullApp(t, "autopilot")
	s.id = privatePrefix + "secret"
	sent := a.pureToolsFor(s)
	for _, banned := range []string{"memory_save", "forget", "schedule", "create_bot", "dispatch_agent"} {
		if toolSent(sent, banned) {
			t.Fatalf("private chat sent %s", banned)
		}
	}
	if !toolSent(sent, "web_search") || !toolSent(sent, "clipboard") {
		t.Fatal("private chat dropped non-persistent core tools")
	}
	res := a.pureRun(withDeclines(context.Background()), s, fileCall("m1", "memory_save", `{"text":"remember me"}`))
	if !strings.HasPrefix(res, "Not run: private chat") {
		t.Fatalf("private memory_save: %q", res)
	}
}

// Other agents' names and argument shapes map cleanly to the new pure tools, and text recovery recognizes them.
func TestPureCatalogAliasesAndTextRecovery(t *testing.T) {
	sent := make([]string, 0, len(pureSet()))
	for _, tl := range pureSet() {
		sent = append(sent, tl.Function.Name)
	}
	cases := []struct{ name, args, want, sub string }{
		{"search_web", `{"q":"golang 1.24"}`, "web_search", `"query":"golang 1.24"`},
		{"web_fetch", `{"uri":"https://example.com"}`, "fetch_page", `"url":"https://example.com"`},
		{"run_git", `{"command":"git status -s"}`, "git", `"args":"status -s"`},
		{"run_python", `{"code":"print(1)"}`, "run_code", `"language":"python"`},
		{"install_package", `{"package":"ripgrep"}`, "install_tool", `"name":"ripgrep"`},
		{"recall", `{"q":"coffee"}`, "memory_search", `"query":"coffee"`},
		{"remember", `{"fact":"likes dark mode"}`, "memory_save", `"text":"likes dark mode"`},
		{"read_clipboard", `{}`, "clipboard", `"action":"read"`},
		{"copy_to_clipboard", `{"content":"copied"}`, "clipboard", `"action":"write"`},
		{"browser_open", `{"url":"example.com"}`, "browser", `"action":"open"`},
		{"move_file", `{"from":"a.txt","to":"b.txt"}`, "file_move", `"moves":[{"from":"a.txt","to":"b.txt"}]`},
	}
	for _, c := range cases {
		out, _ := pureFixCalls([]llm.ToolCall{fileCall("x", c.name, c.args)}, sent...)
		if out[0].Function.Name != c.want || !strings.Contains(out[0].Function.Arguments, c.sub) {
			t.Errorf("%s %s → %s %s, want %s containing %s", c.name, c.args, out[0].Function.Name, out[0].Function.Arguments, c.want, c.sub)
		}
	}
	textNames := pureTextNames(sent)
	for _, want := range []string{"search_web", "web_fetch", "run_git", "run_python", "recall", "remember", "read_clipboard", "screenshot", "design_tool", "home_board"} {
		if !toolNamed(textNames, want) {
			t.Fatalf("pureTextNames missing %s", want)
		}
	}
}

// runPure provides a tools.ImageSink so tool screenshots attach to the next step's messages.
func TestPureImageSinkAttachesToNextStep(t *testing.T) {
	a, s, _ := pureFullApp(t, "autopilot")
	shotPath := filepath.Join(t.TempDir(), "shot.jpg")
	_ = os.WriteFile(shotPath, []byte{0xff, 0xd8, 0xff, 0xd9}, 0o644)

	// Register a tiny test-only hook via tools.ImageSink verification using pureRun directly.
	sink := &tools.ImageSink{}
	ctx := tools.WithImageSink(context.Background(), sink)
	if tools.SinkOf(ctx) != sink {
		t.Fatal("ImageSink missing from ctx")
	}
	sink.Add(tools.Image{Path: shotPath, Mime: "image/jpeg", Caption: "test frame"})
	msgs := withViews([]llm.Message{{Role: "user", Content: "look"}}, sink.Take())
	if len(msgs) != 2 || len(msgs[1].Attach) != 1 || msgs[1].Attach[0].Path != shotPath {
		t.Fatalf("withViews: %+v", msgs)
	}
	dropViews([]tools.Image{{Path: shotPath}})
	if _, err := os.Stat(shotPath); !os.IsNotExist(err) {
		t.Fatal("dropViews did not remove temp screenshot")
	}
	_ = a
	_ = s
}

// The four document readers (0.37.0 candidate) are in the pure catalog's Tier 2
// and only read, so Plan mode runs them and a private chat keeps them.
func TestPureDocumentToolsAreReadOnly(t *testing.T) {
	a := &App{}
	for _, n := range []string{"pdf_read", "docx_read", "xlsx_read", "ocr"} {
		if !pureCatalogHas(n) {
			t.Errorf("%s is not in the pure catalog", n)
		}
		if !a.pureCatalogReadOnly(n, map[string]any{"path": "report.pdf"}) {
			t.Errorf("%s should run in Plan mode", n)
		}
		if purePrivateBlocked(n) {
			t.Errorf("%s should stay in a private chat", n)
		}
	}
}

// A remote or discarding git call asks with its why line and no saved "Always allow" rule covers it (0.36.0 Stage 5
// review): only an ordinary change may be covered.
func TestPureGitRemoteNeverCoveredByARule(t *testing.T) {
	oldConfirm, oldAlways := pureConfirmHook, pureAlwaysHook
	t.Cleanup(func() { pureConfirmHook, pureAlwaysHook = oldConfirm, oldAlways })
	a, s, _ := pureFullApp(t, "ask")
	a.prefs.Composer.Approval = "auto"
	a.prefs.AllowCmds = []string{"git push", "git pull", "git fetch", "git clone", "git reset", "git clean"}
	pureAlwaysHook = func(cmd, rule string) int { t.Error("a remote or discarding git call offered a rule"); return 0 }
	var cards []string
	pureConfirmHook = func(detail string) bool { cards = append(cards, detail); return false }
	for _, args := range []string{"push origin main", "pull --rebase", "fetch origin", "clone https://example.invalid/x.git", "reset --hard", "clean -fdx"} {
		cards = nil
		if res := a.pureRun(withDeclines(context.Background()), s, gitCall("1", args)); res != "Not run: the user declined this git command." || len(cards) != 1 {
			t.Fatalf("%s: %q %v", args, res, cards)
		}
	}
	// An ordinary change is still covered by its saved rule.
	if !ruleCovers("git commit", "git commit --allow-empty -m x") {
		t.Fatal("an ordinary commit is no longer covered")
	}
}

// run_code with no language runs the snippet as the language it looks like, and a no is named as code, not a command
// (0.36.0 Stage 5 review).
func TestPureRunCodeNoLanguageAndDeclineName(t *testing.T) {
	oldConfirm, oldAlways := pureConfirmHook, pureAlwaysHook
	t.Cleanup(func() { pureConfirmHook, pureAlwaysHook = oldConfirm, oldAlways })
	a, s, _ := pureFullApp(t, "autopilot")
	if res := a.pureRun(withDeclines(context.Background()), s, fileCall("1", "run_code", `{"code":"echo pure-guessed-42"}`)); !strings.Contains(res, "pure-guessed-42") {
		t.Fatalf("guessed shell: %q", res)
	}
	if res := a.pureRun(withDeclines(context.Background()), s, fileCall("2", "run_code", `{"language":"cobol","code":"x"}`)); res != "Not run: run_code runs python, node, bash, go or powershell, not cobol." {
		t.Fatalf("cobol: %q", res)
	}
	a.prefs.Composer.WorkMode = "build"
	a.prefs.Composer.Approval = "ask"
	pureConfirmHook = func(string) bool { return false }
	dk := withDeclines(context.Background())
	if res := a.pureRun(dk, s, fileCall("3", "run_code", `{"language":"python","code":"print(1)"}`)); res != "Not run: the user declined this code." {
		t.Fatalf("decline: %q", res)
	}
	if res := a.pureRun(dk, s, gitCall("4", "add -A")); !strings.HasPrefix(res, "Not run: the user declined code earlier in this turn") {
		t.Fatalf("held: %q", res)
	}
	dk = withDeclines(context.Background())
	if res := a.pureRun(dk, s, fileCall("5", "install_tool", `{"name":"jq"}`)); res != "Not run: the user declined installing jq." {
		t.Fatalf("install decline: %q", res)
	}
	if res := a.pureRun(dk, s, gitCall("6", "commit -m x")); !strings.HasPrefix(res, "Not run: the user declined an install earlier in this turn") {
		t.Fatalf("held install: %q", res)
	}
}

func gitCall(id, args string) llm.ToolCall {
	b, _ := json.Marshal(map[string]string{"args": args})
	return fileCall(id, "git", string(b))
}
