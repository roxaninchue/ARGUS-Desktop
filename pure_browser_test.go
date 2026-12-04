package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/vault"
)

// 0.40.0 (Finn's screenshots, 4 Dec 2026): a browser task in Build · Full access made up a plan and handed the work
// back, because the pure chat sent no browser tool and its system line said there was no browser.

func TestPureSetSendsTheBrowser(t *testing.T) {
	var names []string
	for _, tl := range pureSet() {
		names = append(names, tl.Function.Name)
	}
	if !toolNamed(names, "browser") || !toolNamed(names, "fetch_page") || !toolNamed(names, "run_shell") {
		t.Fatalf("sent: %v", names)
	}
	line := pureToolsLine(pureTerm{Shell: "bash", OS: "Linux"}, names...)
	if strings.Contains(line, "open a browser window") {
		t.Fatalf("the system line still says there is no browser: %q", line)
	}
	if !strings.Contains(line, "browser, which drives") || !strings.Contains(line, "Plans you make are carried out with these tools") {
		t.Fatalf("line: %q", line)
	}
	// Without the browser the old fact stays.
	if l := pureToolsLine(pureTerm{Shell: "bash", OS: "Linux"}, "run_shell"); !strings.Contains(l, "open a browser window") {
		t.Fatalf("%q", l)
	}
}

func TestBrowserSchema(t *testing.T) {
	tl := pureBrowserTool()
	b, _ := json.Marshal(tl)
	s := string(b)
	for _, want := range []string{`"eval"`, `"open"`, `"click"`, `"type"`, `"script"`, "one short question"} {
		if !strings.Contains(s, want) {
			t.Fatalf("schema lacks %s: %s", want, s)
		}
	}
	if len(b) > 1600 {
		t.Fatalf("browser schema is %d bytes", len(b))
	}
	for _, w := range []string{"never", "must", "always", "should"} {
		if strings.Contains(strings.ToLower(tl.Function.Description), w) {
			t.Fatalf("description: %q", w)
		}
	}
}

// Other agents' browser names and shapes reach browser with an action.
func TestBrowserAliases(t *testing.T) {
	sent := []string{}
	for _, tl := range pureSet() {
		sent = append(sent, tl.Function.Name)
	}
	cases := []struct{ name, args, act string }{
		{"browser_navigate", `{"url":"example.com"}`, "open"},
		{"browser_click", `{"ref":3}`, "click"},
		{"evaluate_js", `{"code":"document.title"}`, "eval"},
		{"playwright", `{"action":"goto","url":"x.com"}`, "open"},
		{"browser", `{"action":"snapshot"}`, "read"},
	}
	for _, c := range cases {
		var tc llm.ToolCall
		tc.ID, tc.Function.Name, tc.Function.Arguments = "1", c.name, c.args
		out, _ := pureFixCalls([]llm.ToolCall{tc}, sent...)
		m := map[string]any{}
		_ = json.Unmarshal([]byte(out[0].Function.Arguments), &m)
		if out[0].Function.Name != "browser" || m["action"] != c.act {
			t.Errorf("%s %s → %s %s", c.name, c.args, out[0].Function.Name, out[0].Function.Arguments)
		}
		if c.act == "eval" && m["script"] != "document.title" {
			t.Errorf("eval script not mapped: %v", m)
		}
	}
}

func browserCall(m map[string]any) llm.ToolCall { return secretCall("b", "browser", m) }

func TestBrowserRunModes(t *testing.T) {
	a, s, _ := pureToolApp(t, "ask")
	pureToolsHook = func() []llm.Tool { return pureSet() }
	ran := []string{}
	pureBrowserHook = func(args string) string { ran = append(ran, args); return "OK (0.1s) · Example Domain" }
	t.Cleanup(func() { pureBrowserHook = nil })
	// Reading never asks.
	pureConfirmHook = func(string) bool { t.Fatal("open must not ask"); return false }
	if r := a.pureRun(context.Background(), s, browserCall(map[string]any{"action": "open", "url": "example.com"})); !strings.HasPrefix(r, "OK") {
		t.Fatalf("%q", r)
	}
	// Changing the page asks in Ask; a no is a fact.
	pureConfirmHook = func(string) bool { return false }
	ctx := withDeclines(context.Background())
	if r := a.pureRun(ctx, s, browserCall(map[string]any{"action": "eval", "script": "document.title='x'"})); r != "Not run: the user declined this browser action." {
		t.Fatalf("%q", r)
	}
	// Full access runs it.
	a.prefs.Composer.Approval = "autopilot"
	pureConfirmHook = func(string) bool { t.Fatal("full access must not ask"); return false }
	if r := a.pureRun(context.Background(), s, browserCall(map[string]any{"action": "eval", "script": "document.title='x'"})); !strings.HasPrefix(r, "OK") {
		t.Fatalf("%q", r)
	}
	// Plan mode reads but doesn't change.
	a.prefs.Composer.WorkMode = "plan"
	if r := a.pureRun(context.Background(), s, browserCall(map[string]any{"action": "click", "ref": 2})); !strings.HasPrefix(r, "Not run: the chat is in Plan mode") {
		t.Fatalf("%q", r)
	}
	a.prefs.Composer.WorkMode = ""
	// A failure says what still works, so the model retries instead of handing the work back.
	pureBrowserHook = func(string) string { return "Error: navigation timed out" }
	if r := a.pureRun(context.Background(), s, browserCall(map[string]any{"action": "open", "url": "example.com"})); !strings.Contains(r, "The browser is still open") || !strings.Contains(r, "eval runs JavaScript") {
		t.Fatalf("%q", r)
	}
	if len(ran) != 2 {
		t.Fatalf("ran %v", ran)
	}
}

// The browser types a saved login only on its own site, and the result never shows it.
func TestBrowserTypesSecretOnItsSite(t *testing.T) {
	a, s, _ := pureToolApp(t, "autopilot")
	pureToolsHook = func() []llm.Tool { return pureSet() }
	v := testVault(t)
	sec, _, _ := v.Save(vault.Secret{Kind: vault.KindLogin, Title: "GitLab login", Hosts: []string{"gitlab.com"}}, map[string]string{"username": "finn", "password": "hunter2-TESTONLY-pw"})
	var got string
	pureBrowserHook = func(args string) string { got = args; return "OK · typed into 4: hunter2-TESTONLY-pw" }
	browserHostHook = func() string { return "gitlab.com" }
	t.Cleanup(func() { pureBrowserHook, browserHostHook = nil, nil })
	c := browserCall(map[string]any{"action": "type", "ref": 4, "text": "{{secret:" + sec.ID + ".password}}"})
	r := a.pureCall(context.Background(), s, c)
	if !strings.Contains(got, "hunter2-TESTONLY-pw") || strings.Contains(r, "TESTONLY") {
		t.Fatalf("typed %q, result %q", got, r)
	}
	browserHostHook = func() string { return "gitlab.phish.example" }
	if r := a.pureCall(context.Background(), s, c); !strings.Contains(r, "may only be sent to gitlab.com") {
		t.Fatalf("%q", r)
	}
}

// A vague browser task: the turn sends the browser with the one-question line, so a model that reads its tools can
// ask "which site, and what should I do there?" instead of inventing a demo.
func TestVagueBrowserTaskTurnSendsRealTools(t *testing.T) {
	a, s, _ := pureToolApp(t, "autopilot")
	pureToolsHook = func() []llm.Tool { return pureSet() }
	var sys string
	var sent []string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		sys = msgs[0].Content
		for _, x := range tl {
			sent = append(sent, x.Function.Name)
		}
		return &llm.Result{Text: "Which site, and what should I do there?", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "A browser task. Create the plan"})
	a.runPure(context.Background(), s, &turnTrace{})
	if !toolNamed(sent, "browser") || !strings.Contains(sys, "built-in web browser") || strings.Contains(sys, "open a browser window") {
		t.Fatalf("sent %v\n%s", sent, sys)
	}
}
