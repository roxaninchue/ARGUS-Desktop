package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

func modeApp(t *testing.T, work, appr string) *App {
	t.Helper()
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := NewApp()
	a.prefs.Composer = ComposerPrefs{WorkMode: work, Approval: appr, Migrated: true}
	a.prefs.Composer.defaults()
	return a
}

func names(ts []llm.Tool) map[string]bool {
	m := map[string]bool{}
	for _, t := range ts {
		m[t.Function.Name] = true
	}
	return m
}

// Plan mode is enforced in Go: the model never sees a tool that can change things.
func TestPlanModeFiltersTools(t *testing.T) {
	all := tools.All()
	a := modeApp(t, "plan", "auto")
	got := names(a.modeTools(all))
	for _, n := range []string{"file_write", "file_edit", "file_delete", "run_shell", "run_code", "install_tool", "job_input", "job_stop", "http_request", "download_file", "schedule", "remember", "forget", "write_skill", "open_url"} {
		if got[n] {
			t.Errorf("Plan mode offers %s", n)
		}
	}
	for _, n := range []string{"file_read", "file_list", "file_search", "web_search", "fetch_page", "system_info", "git"} {
		if !got[n] {
			t.Errorf("Plan mode is missing read/scout tool %s", n)
		}
	}
	for n := range got {
		if !planTools[n] {
			t.Errorf("Plan mode offers %s, which isn't on the read/scout list", n)
		}
	}
	if len(got) == 0 || len(got) >= len(all) {
		t.Fatalf("Plan mode kept %d of %d tools", len(got), len(all))
	}
}

func TestBuildModeKeepsEveryTool(t *testing.T) {
	all := tools.All()
	a := modeApp(t, "build", "auto")
	if n := len(a.modeTools(all)); n != len(all) {
		t.Fatalf("Build mode kept %d of %d tools", n, len(all))
	}
}

// A call the model makes anyway (a hallucinated or remembered tool) is refused in Plan.
func TestPlanModeRefusesCalls(t *testing.T) {
	a := modeApp(t, "plan", "auto")
	cases := []struct {
		name, args string
		refused    bool
	}{
		{"run_shell", `{"command":"rm -rf build"}`, true},
		{"file_write", `{"path":"a.txt","content":"x"}`, true},
		{"file_delete", `{"path":"a.txt"}`, true},
		{"file_read", `{"path":"a.txt"}`, false},
		{"web_search", `{"query":"x"}`, false},
		{"git", `{"args":"status"}`, false},
		{"git", `{"args":"log --oneline -5"}`, false},
		{"git", `{"args":"commit -am wip"}`, true},
		{"git", `{"args":"push --force"}`, true},
		{"git", `{"args":"branch -D main"}`, true},
		{"git", `{"args":"stash"}`, true},
		{"git", `{"args":"config user.name x"}`, true},
		{"git", `{"args":"config --get user.name"}`, false},
	}
	for _, c := range cases {
		why := a.modeBlock(c.name, c.args)
		if (why != "") != c.refused {
			t.Errorf("%s %s: refused=%v (%q)", c.name, c.args, why != "", why)
		}
		if why != "" && !strings.HasPrefix(why, "Refused") {
			t.Errorf("refusal should start with Refused so the UI marks the step: %q", why)
		}
	}
	b := modeApp(t, "build", "auto")
	if why := b.modeBlock("run_shell", `{"command":"ls"}`); why != "" {
		t.Errorf("Build refused run_shell: %q", why)
	}
}

func TestModeLineTellsTheModel(t *testing.T) {
	a := modeApp(t, "plan", "autopilot")
	l := a.modeLine()
	// The mode the user sees as Full access (autopilot inside) reads FULL ACCESS in the line too, as the chip does.
	if !strings.Contains(l, "PLAN") || !strings.Contains(l, "FULL ACCESS") {
		t.Fatalf("mode line: %q", l)
	}
}

// Autopilot answers the agent's question for the away user and the run continues.
func TestAutopilotAutoReply(t *testing.T) {
	a := modeApp(t, "build", "autopilot")
	ap, steps := a.startAutopilot(noStepLimit)
	if !ap.on || steps != noStepLimit { // Full access no longer caps steps (2026-12-13)
		t.Fatalf("autopilot run: on=%v steps=%d", ap.on, steps)
	}
	q := "I found two config files.\n\nShould I update both, or only `vite.config.ts`?"
	if !a.autoReply(a.cur, &ap, q) {
		t.Fatal("Autopilot didn't answer a question")
	}
	last := a.cur.hist[len(a.cur.hist)-1]
	if last.Role != "user" || !strings.Contains(last.Content, "The user is away") || !strings.Contains(last.Content, "pragmatically") || !strings.Contains(last.Content, "best practice") {
		t.Fatalf("auto-reply message: %+v", last)
	}
	if !strings.HasPrefix(last.Content, autoPrefix) {
		t.Fatalf("auto-reply should be marked for the chat view: %q", last.Content)
	}
	// A plain final answer is not a question: the run ends normally.
	if a.autoReply(a.cur, &ap, "Done. All 42 tests pass and the build takes 9.8s.") {
		t.Fatal("Autopilot replied to a statement")
	}
	// Bounded: at most 8 automatic replies per run.
	n := 1
	for i := 0; i < 20; i++ {
		if a.autoReply(a.cur, &ap, "Which one do you want?") {
			n++
		}
	}
	if n != 8 {
		t.Fatalf("auto replies = %d, want 8", n)
	}
}

func TestAutoModeDoesNotAutoReply(t *testing.T) {
	a := modeApp(t, "build", "auto")
	ap, steps := a.startAutopilot(40)
	if ap.on || steps != 40 {
		t.Fatalf("auto run: on=%v steps=%d", ap.on, steps)
	}
	if a.autoReply(a.cur, &ap, "Should I commit it?") {
		t.Fatal("Auto mode answered for the user")
	}
	if len(a.cur.hist) != 0 {
		t.Fatalf("history changed: %+v", a.cur.hist)
	}
}

func TestAsksUser(t *testing.T) {
	yes := []string{"Want me to commit it?", "Which option do you prefer:\n1. A\n2. B\n\nLet me know.", "Should I delete the old folder?\n", "Do you want the dark theme too"}
	no := []string{"", "Done: the tests pass.", "I asked myself why it failed? The cache. Fixed it and rebuilt; the build is green now and everything is committed to the branch."}
	for _, s := range yes {
		if !asksUser(s) {
			t.Errorf("missed a question: %q", s)
		}
	}
	for _, s := range no {
		if asksUser(s) {
			t.Errorf("not a question: %q", s)
		}
	}
}

// Auto shows a confirm card for risky actions; Autopilot approves them itself,
// except the hard blocklist, which it refuses without asking.
func TestGate(t *testing.T) {
	a := modeApp(t, "build", "auto")
	a.ctx = context.Background()
	answerWith := func(choice string) *int {
		n := new(int)
		confirmShown = func(id string) {
			*n++
			if choice != "" {
				go a.AnswerChoice(id, choice)
			}
		}
		return n
	}
	defer func() { confirmShown = nil }()
	if n := answerWith("no"); a.gate("Run a risky command?", "git push --force") || *n != 1 {
		t.Fatalf("Auto approved without asking (asked %d)", *n)
	}
	confirmShown = func(string) { t.Error("Full access asked about an ordinary risky command") }
	a.prefs.Composer.Approval = "autopilot"
	if !a.gate("Run a risky command?", "chmod -R 755 ./dist") {
		t.Fatal("Autopilot didn't approve a risky command")
	}
	if !a.gate("Run a risky command?", "rm -rf build node_modules") {
		t.Fatal("Autopilot asked about throwaway build output")
	}
	// Invariant 7: the floor still asks in Full access: a no, a yes, and a card nobody answers.
	for _, cmd := range []string{"git push --force", "rm -rf ~/thesis", "npm publish"} {
		n := answerWith("no")
		if a.gate("Run a risky command?", cmd) {
			t.Fatalf("Full access ran %q without a yes", cmd)
		}
		if *n != 1 {
			t.Fatalf("Full access asked %d times for %q", *n, cmd)
		}
	}
	if n := answerWith("once"); !a.gate("Run a risky command?", "git push origin main") || *n != 1 {
		t.Fatalf("Full access didn't run a floor command after a yes (asked %d)", *n)
	}
	old := floorWait
	floorWait = 30 * time.Millisecond
	defer func() { floorWait = old }()
	if n := answerWith(""); a.gate("Run a risky command?", "npm publish") || *n != 1 {
		t.Fatalf("an unanswered floor card didn't count as a no (asked %d)", *n)
	}
	if a.gate("Run a risky command?", "rm -rf ~/") {
		t.Fatal("Autopilot approved wiping the home folder")
	}
	home, _ := os.UserHomeDir()
	if a.gate("Delete?", home) {
		t.Fatal("Autopilot approved deleting the home folder")
	}
	if !a.gate("Delete?", filepath.Join(home, "code", "x", "build")) {
		t.Fatal("Autopilot refused an ordinary delete")
	}
}

func TestModesPersist(t *testing.T) {
	a := modeApp(t, "build", "auto")
	a.SetWorkMode("plan")
	a.SetApprovalMode("autopilot")
	b := NewApp()
	data, err := os.ReadFile(prefsFile())
	if err != nil {
		t.Fatal(err)
	}
	if err := jsonUnmarshal(data, &b.prefs); err != nil {
		t.Fatal(err)
	}
	b.migrateComposer()
	if b.workMode() != "plan" || b.approval() != "autopilot" {
		t.Fatalf("after restart: %s / %s", b.workMode(), b.approval())
	}
	// Junk values fall back to the safe defaults.
	a.SetWorkMode("yolo")
	a.SetApprovalMode("whatever")
	if a.workMode() != "build" || a.approval() != "ask" { // 0.31.0: Ask is the safe default
		t.Fatalf("junk modes: %s / %s", a.workMode(), a.approval())
	}
}

func TestFirstRunStartsSafe(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := NewApp()
	a.prefs.Composer.Approval = "autopilot" // whatever was there before the migration
	a.migrateComposer()
	if a.approval() != "ask" || a.workMode() != "build" || a.prefs.Composer.KeyWork != "ctrl+tab" || a.prefs.Composer.KeyAppr != "shift+tab" {
		t.Fatalf("first run: %+v", a.prefs.Composer)
	}
	if normKey("Alt + Tab") != "ctrl+tab" {
		t.Fatal("Alt+Tab must never be the work-mode key")
	}
}

// 0.31.0: the terminal comes back asking first. An install that was on Auto moves to Ask once; Full access stays;
// after that, Auto is a choice that sticks.
func TestApprovalBecomesAskOnce(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := NewApp()
	a.prefs.Composer = ComposerPrefs{Migrated: true, Approval: "auto"}
	a.migrateComposer()
	if a.approval() != "ask" || !a.prefs.Composer.Ask0310 {
		t.Fatalf("auto → %q", a.approval())
	}
	a.SetApprovalMode("auto")
	a.migrateComposer()
	if a.approval() != "auto" {
		t.Fatalf("Auto chosen after 0.31.0 was reset: %q", a.approval())
	}
	b := NewApp()
	b.prefs.Composer = ComposerPrefs{Migrated: true, Approval: "autopilot"}
	b.migrateComposer()
	if b.approval() != "autopilot" {
		t.Fatalf("Full access dropped: %q", b.approval())
	}
	for _, m := range []string{"ask", "auto", "autopilot"} {
		if got := a.SetApprovalMode(m).Approval; got != m {
			t.Fatalf("SetApprovalMode(%q) = %q", m, got)
		}
	}
}

// 2026-12-19: the optional shortcut that cycles Approval is off by default, takes only its listed keys, rides on every
// ModeView the composer reads, and changes nothing else.
func TestApprovalCycleKey(t *testing.T) {
	a := modeApp(t, "build", "ask")
	if v := a.Modes(); v.KeyCycle != "" {
		t.Fatalf("on by default: %+v", v)
	}
	if v := a.SetApprovalCycleKey(" Ctrl+Shift+A "); v.KeyCycle != "ctrl+shift+a" || v.Approval != "ask" || v.WorkMode != "build" {
		t.Fatalf("set: %+v", v)
	}
	if v := a.SetApprovalMode("autopilot"); v.KeyCycle != "ctrl+shift+a" || v.Approval != "autopilot" {
		t.Fatalf("SetApprovalMode dropped the key: %+v", v)
	}
	if v := a.SetWorkMode("plan"); v.KeyCycle != "ctrl+shift+a" {
		t.Fatalf("SetWorkMode dropped the key: %+v", v)
	}
	if v := a.SetApprovalCycleKey("ctrl+alt+delete"); v.KeyCycle != "" {
		t.Fatalf("an unlisted key turns it off: %+v", v)
	}
	if v := a.SetApprovalCycleKey("alt+a"); v.KeyCycle != "alt+a" || a.prefs.Composer.KeyCycle != "alt+a" {
		t.Fatalf("alt+a: %+v", v)
	}
}
