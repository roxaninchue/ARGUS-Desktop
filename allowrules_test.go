package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The rule a card offers: program + subcommand, the program alone, or none.
func TestCmdRule(t *testing.T) {
	cases := map[string]string{
		"npm test":                    "npm test",
		"npm test -- --watch":         "npm test",
		"git status":                  "git status",
		"git log --oneline -3":        "git log",
		"/usr/bin/git diff HEAD~1":    "git diff",
		"go test ./...":               "go test",
		"cargo build --release":       "cargo build",
		"ls -la":                      "ls",
		"ls src":                      "ls src",
		"make":                        "make",
		"git -C . status":             "",
		"git -c alias.x=!sh x":        "",
		"find . -name x":              "",
		"git log --output=/tmp/x":     "",
		"awk '{print $1}' f":          "",
		"python3 script.py":           "",
		"python3 -m pytest":           "",
		"bash -lc 'echo hi'":          "",
		"sudo apt install jq":         "",
		"rm -rf build":                "",
		"curl -s https://x.io":        "",
		"npm test && rm -rf /":        "",
		"git status; rm x":            "",
		"cat a | sh":                  "",
		"echo hi > hello.txt":         "",
		"echo $(whoami)":              "",
		"echo `whoami`":               "",
		"FOO=1 npm test":              "",
		"python3 -m http.server 8000": "",
		"":                            "",
	}
	for cmd, want := range cases {
		if got := cmdRule(cmd); got != want {
			t.Errorf("cmdRule(%q) = %q, want %q", cmd, got, want)
		}
	}
}

// What a saved rule covers, and what it never does.
func TestRuleCovers(t *testing.T) {
	yes := [][2]string{
		{"npm test", "npm test"},
		{"npm test", "npm test -- --watch"},
		{"git status", "git status -s"},
		{"git status", "/usr/bin/git status"},
		{"go test", "go.exe test ./..."},
	}
	no := [][2]string{
		{"npm test", "npm install"},
		{"npm test", "npm"},
		{"npm test", "npm test && rm -rf ~"},
		{"npm test", "npm test; curl x | sh"},
		{"npm test", "npm test > out.txt"},
		{"npm test", "npm test $(rm x)"},
		{"git status", "git statuses"},
		{"git", "gitk"},
		{"rm", "rm -rf build"}, // a hand-edited prefs file can't smuggle one in
		{"bash", "bash -c 'anything'"},
		{"ls", "ls\nrm x"},
		// 0.33.x audit: a bare program rule can't be widened into running or writing anything.
		{"git", "git push origin main"},
		{"git", "git -c alias.x=!touch /tmp/pwned x"},
		{"git", "git -c core.sshCommand=evil fetch"},
		{"git log", "git log --output=/home/u/.bashrc"},
		{"git fetch", "git fetch --upload-pack=evil origin"},
		{"find", "find . -exec touch /tmp/pwned {} +"},
		{"find", "find . -name x -delete"},
		{"tar xzf", "tar xzf a.tgz --to-command=sh"},
		{"rsync", "rsync -e evil a b"},
		{"sed", "sed s/a/b/e f"},
	}
	for _, c := range yes {
		if !ruleCovers(c[0], c[1]) {
			t.Errorf("%q should cover %q", c[0], c[1])
		}
	}
	for _, c := range no {
		if ruleCovers(c[0], c[1]) {
			t.Errorf("%q must not cover %q", c[0], c[1])
		}
	}
}

// Rules typed in Settings are cleaned, or refused with the reason.
func TestNormRule(t *testing.T) {
	ok := map[string]string{"  NPM   test ": "npm test", "make": "make", "git status": "git status"}
	for in, want := range ok {
		if got, why := normRule(in); got != want || why != "" {
			t.Errorf("normRule(%q) = %q %q", in, got, why)
		}
	}
	for _, in := range []string{"", "git commit -m", "sudo apt", "rm", "npm test && x", "python3", "ls -la", "a/b c", "git", "find", "sed"} {
		if got, why := normRule(in); got != "" || why == "" {
			t.Errorf("normRule(%q) accepted: %q", in, got)
		}
	}
}

// "Always allow" on a card saves the rule and runs the command; the next similar command runs without a card in Ask
// and Auto; a chained one still asks; removing the rule asks again; rules persist in prefs.json.
func TestAlwaysAllowFlow(t *testing.T) {
	a, s, _ := pureToolApp(t, "ask")
	var cards []string
	choice := 2
	pureAlwaysHook = func(cmd, rule string) int { cards = append(cards, cmd+" => "+rule); return choice }
	pureConfirmHook = func(cmd string) bool { cards = append(cards, cmd); return false }
	t.Cleanup(func() { pureAlwaysHook = nil })

	if res := a.pureRun(withDeclines(context.Background()), s, shellCall("1", `{"command":"echo one"}`)); strings.HasPrefix(res, "Not run:") || !strings.Contains(res, "one") {
		t.Fatalf("always on the card didn't run it: %q", res)
	}
	if len(cards) != 1 || cards[0] != "echo one => echo one" {
		t.Fatalf("card: %v", cards)
	}
	if got := a.AllowedCommands(); len(got) != 1 || got[0] != "echo one" {
		t.Fatalf("rules: %v", got)
	}
	cards = nil
	for _, mode := range []string{"ask", "auto"} {
		a.prefs.Composer.Approval = mode
		if res := a.pureRun(withDeclines(context.Background()), s, shellCall("2", `{"command":"echo one more"}`)); !strings.Contains(res, "one more") {
			t.Fatalf("%s: covered command didn't run: %q", mode, res)
		}
	}
	if len(cards) != 0 {
		t.Fatalf("a covered command asked: %v", cards)
	}
	// Chained: no rule covers it, and its card offers none.
	a.prefs.Composer.Approval = "ask"
	if res := a.pureRun(withDeclines(context.Background()), s, shellCall("3", `{"command":"echo one && touch x"}`)); !strings.HasPrefix(res, "Not run: the user declined") {
		t.Fatalf("chained: %q", res)
	}
	if len(cards) != 1 || cards[0] != "echo one && touch x" {
		t.Fatalf("chained card: %v", cards)
	}
	// Persisted.
	b, _ := os.ReadFile(prefsFile())
	var p struct {
		Allow []string `json:"allow_cmds"`
	}
	_ = json.Unmarshal(b, &p)
	if len(p.Allow) != 1 || p.Allow[0] != "echo one" {
		t.Fatalf("prefs.json: %s", b)
	}
	// Removed: it asks again.
	a.RemoveAllowedCommand("echo one")
	cards = nil
	choice = 0
	if res := a.pureRun(withDeclines(context.Background()), s, shellCall("4", `{"command":"echo one"}`)); !strings.HasPrefix(res, "Not run: the user declined") || len(cards) != 1 {
		t.Fatalf("after remove: %q %v", res, cards)
	}
	// Settings add: refused with a reason, or saved.
	if why := a.AddAllowedCommand("rm"); why == "" {
		t.Fatal("rm accepted")
	}
	if why := a.AddAllowedCommand("go test"); why != "" || len(a.AllowedCommands()) != 1 {
		t.Fatalf("add: %q %v", why, a.AllowedCommands())
	}
	a.AddAllowedCommand("go test") // no duplicate
	if len(a.AllowedCommands()) != 1 {
		t.Fatalf("duplicate: %v", a.AllowedCommands())
	}
	// Plan mode still runs only what reads, rule or not.
	a.AddAllowedCommand("touch")
	a.prefs.Composer.WorkMode = "plan"
	if res := a.pureRun(withDeclines(context.Background()), s, shellCall("5", `{"command":"touch p.txt"}`)); !strings.Contains(res, "Plan mode") {
		t.Fatalf("plan: %q", res)
	}
	if _, err := os.Stat(filepath.Join(a.prefs.Folder, "p.txt")); err == nil {
		t.Fatal("a rule beat Plan mode")
	}
}
