package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// Unreleased: browser_task is sent with the agent tools when the browser tools are, and never to an agent.
func TestBrowserTaskToolSent(t *testing.T) {
	a, s, _ := agentApp(t, "auto", 2)
	base := []llm.Tool{pureTool(pureReadName, "r", map[string]any{})}
	if got := a.withAgentTools(s, base); toolSent(got, pureBrowserTaskName) {
		t.Fatal("browser_task without the browser tools")
	}
	got := a.withAgentTools(s, append(base, pureBrowserTools()...))
	if !toolSent(got, pureBrowserTaskName) || !toolSent(got, pureAgentStartName) {
		t.Fatalf("tools: %d", len(got))
	}
	if got := a.withAgentTools(&session{id: agentConv("x")}, append(base, pureBrowserTools()...)); toolSent(got, pureBrowserTaskName) {
		t.Fatal("an agent got browser_task")
	}
	if r := a.agentExec(context.Background(), &agents.Agent{Handle: "w", Folder: a.prefs.Folder}, pureBrowserTaskName, `{"goal":"x"}`); !strings.HasPrefix(r, "Not run:") {
		t.Fatalf("depth: %q", r)
	}
	b, _ := json.Marshal(pureBrowserTaskTool())
	for _, w := range []string{"should", "must", "always", "never"} {
		if strings.Contains(strings.ToLower(string(b)), w) {
			t.Errorf("an instruction word %q in the schema", w)
		}
	}
}

// Unreleased: a browser task is an agent with the browser's tools, a session, more steps, and a goal-shaped brief;
// one runs at a time; a later task in the same session hears where the last one ended.
func TestBrowserTaskStart(t *testing.T) {
	a, s, release := agentApp(t, "auto", 3)
	pureToolsHook = func() []llm.Tool {
		return append(append(append(pureWriteSet(), pureBrowserTools()...), pureSecretTools()...), pureWebTools()...)
	}
	r := a.browserTaskStart(s, `{"goal":"Sign in to GitLab and list my projects","start_url":"gitlab.com/users/sign_in","context":"Use my saved login."}`)
	if !strings.HasPrefix(r, `Started browser task "browser-gitlab" (session "gitlab").`) {
		t.Fatalf("%q", r)
	}
	v, _ := a.agents.Get("browser-gitlab")
	if v.Session != "gitlab" || !strings.Contains(v.Task, "Goal: Sign in to GitLab") || !strings.Contains(v.Task, "Start page: https://gitlab.com/users/sign_in") || !strings.Contains(v.Task, "Context: Use my saved login.") {
		t.Fatalf("view %+v", v)
	}
	ag := &agents.Agent{Handle: "browser-gitlab", Session: "gitlab", Scope: browserTaskScope, Folder: a.prefs.Folder}
	names := a.agentToolNames(ag)
	for _, w := range []string{pureBOpenName, pureBClickName, pureBTypeName, pureReqSecretName, pureListSecretName, "ask_user"} {
		if !toolNamed(names, w) {
			t.Errorf("missing %s in %v", w, names)
		}
	}
	if toolNamed(names, pureShellName) || toolNamed(names, pureWriteName) {
		t.Errorf("a browser task got %v", names)
	}
	line := a.agentSystemLine(ag, time.Now())
	if !strings.Contains(line, `session "gitlab"`) || !strings.Contains(line, "from_page") {
		t.Fatalf("system line: %q", line)
	}
	for _, w := range []string{"never", "don't", "must", "always", "should", "please", "only when"} {
		if strings.Contains(strings.ToLower(browserTaskFacts("gitlab")), w) {
			t.Errorf("an instruction (%q) in the browser facts", w)
		}
	}
	// One at a time.
	if r := a.browserTaskStart(s, `{"goal":"Check the weather","start_url":"https://example.com"}`); !strings.HasPrefix(r, `Not started: browser task "browser-gitlab" (session "gitlab") is using the browser.`) {
		t.Fatalf("second: %q", r)
	}
	if r := a.browserTaskStart(s, `{"goal":"more","session":"gitlab"}`); !strings.Contains(r, "already working in session") {
		t.Fatalf("same session: %q", r)
	}
	close(release)
	waitUntil(t, "the task to finish", func() bool { v, _ := a.agents.Get("browser-gitlab"); return !agents.Active(v.Status) })
	// The next task in the session hears where the last one ended.
	r = a.browserTaskStart(s, `{"goal":"Open my first project","session":"GitLab"}`)
	if !strings.HasPrefix(r, "Started browser task") {
		t.Fatalf("%q", r)
	}
	var next agents.View
	for _, v := range a.agents.List(s.id) {
		if v.Handle != "browser-gitlab" && v.Session == "gitlab" {
			next = v
		}
	}
	if !strings.Contains(next.Task, `Earlier in this session, browser task "browser-gitlab" done. Its report: done`) {
		t.Fatalf("next task: %q", next.Task)
	}
	if r := a.browserTaskStart(s, `{"goal":""}`); r != "Not started: the goal is empty." {
		t.Fatalf("%q", r)
	}
	if r := a.browserTaskStart(s, `{"goal":"x","start_url":"ftp://x.test"}`); !strings.HasPrefix(r, "Not started: ftp://x.test isn't") {
		t.Fatalf("%q", r)
	}
}

func TestBrowserSessionName(t *testing.T) {
	for _, c := range [][3]string{
		{"", "https://www.gitlab.com/users/sign_in", "gitlab"},
		{"", "https://accounts.hark.example.co/login", "example"},
		{"My Bank", "", "my-bank"},
		{"", "", "sign"},
	} {
		if got := browserSessionName(c[0], c[1], "Sign in to the bank"); got != c[2] {
			t.Errorf("%q %q: %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

// The report of a browser task carries the page the browser ended on; other agents' reports don't.
func TestBrowserTaskEnd(t *testing.T) {
	if browserTaskEnd(agents.View{Handle: "x"}) != "" {
		t.Fatal("a plain agent got a browser line")
	}
}
