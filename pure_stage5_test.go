package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/lacksonkapapahue/argus-desktop/internal/privacy"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

var stage5Sent = []string{"run_shell", "file_read", "file_list", "file_search", "file_write", "file_edit", "job_log", "job_input", "job_stop", "git", "run_code", "install_tool"}

// pureStage5App is pureToolApp with the whole Stage 5 set sent (pureSet), commands kept as jobs after 1 second, and
// a git repository with one commit as the working folder. Its jobs are stopped when the test ends.
func pureStage5App(t *testing.T, mode string) (*App, *session, *tap) {
	t.Helper()
	a, s, tp := pureToolApp(t, mode)
	pureToolsHook = func() []llm.Tool { return pureSet() }
	oldAfter, oldAlways, oldPM, oldSudo := pureJobAfter, pureAlwaysHook, pmHook, sudoHook
	pureJobAfter = time.Second
	t.Cleanup(func() {
		pureJobAfter, pureAlwaysHook, pmHook, sudoHook = oldAfter, oldAlways, oldPM, oldSudo
		a.env.Jobs.StopAll()
	})
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "T", "GIT_AUTHOR_EMAIL": "t@x", "GIT_COMMITTER_NAME": "T", "GIT_COMMITTER_EMAIL": "t@x", "GIT_CONFIG_NOSYSTEM": "1", "HOME": t.TempDir()} {
		t.Setenv(k, v)
	}
	dir := a.prefs.Folder
	for _, c := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, c...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", c, err, out)
		}
	}
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644)
	for _, c := range [][]string{{"add", "a.txt"}, {"commit", "-q", "-m", "first"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, c...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", c, err, out)
		}
	}
	return a, s, tp
}

func gitCall(id, args string) llm.ToolCall { return fileCall(id, "git", args) }

func gitArgs(a string) string { b, _ := json.Marshal(map[string]string{"args": a}); return string(b) }

func headCount(t *testing.T, dir string) string {
	out, _ := exec.Command("git", "-C", dir, "rev-list", "--count", "HEAD").Output()
	return strings.TrimSpace(string(out))
}

// The set: twelve tools on; pureStage5On = false is the 0.35.0 candidate set exactly; each flag turns one tool off.
// The three schemas are short and give no instruction.
func TestPureStage5OffIs035Set(t *testing.T) {
	pureWebOn = false // 0.37.0: this is the 0.36.0 set; pure_web_test.go checks the two web tools on top
	defer func() { pureWebOn = true }()
	names := func() string {
		var n []string
		for _, t := range pureSet() {
			n = append(n, t.Function.Name)
		}
		return strings.Join(n, ",")
	}
	if got := names(); got != strings.Join(stage5Sent, ",") {
		t.Fatalf("on: %s", got)
	}
	on, _ := json.Marshal(pureSet())
	j, _ := json.Marshal(pureJobSet())
	pureStage5On = false
	offB, _ := json.Marshal(pureSet())
	pureStage5On = true
	if string(offB) != string(j) {
		t.Fatal("off isn't the 0.35.0 set")
	}
	for _, f := range []*bool{&pureGitOn, &pureCodeOn, &pureInstallOn} {
		*f = false
		if len(pureSet()) != 11 {
			t.Fatalf("a flag off: %s", names())
		}
		*f = true
	}
	s5, _ := json.Marshal(pureStage5Tools())
	if len(s5) > 1300 || len(on)-len(j) > 1300 {
		t.Fatalf("stage 5 schemas are %d bytes", len(s5))
	}
	for _, tl := range pureStage5Tools() {
		d := strings.ToLower(tl.Function.Description)
		for _, w := range []string{"never", "must", "always", "should", "use this", "prefer", "when to", "don't", "try"} {
			if strings.Contains(d, w) {
				t.Fatalf("%s description gives an instruction (%q): %q", tl.Function.Name, w, d)
			}
		}
	}
	// Off, a call to git is a call to a tool that isn't connected.
	a, s, _ := pureToolApp(t, "autopilot")
	pureToolsHook = func() []llm.Tool { return pureSet() }
	pureStage5On = false
	defer func() { pureStage5On = true }()
	if res := a.pureRun(withDeclines(context.Background()), s, gitCall("1", gitArgs("status"))); !strings.Contains(res, "no tool called git") {
		t.Fatalf("off git: %q", res)
	}
}

// The system line names the twelve tools, one clause each, as facts, with this computer's package manager.
func TestPureSystemListsStage5Tools(t *testing.T) {
	a := testApp(t)
	a.newEnv()
	old := pmHook
	pmHook = func() []string { return []string{"pacman"} }
	defer func() { pmHook = old }()
	line := pureSystemWith(nil, time.Now(), pureToolsLine(a.pureTermFor(a.screen()), stage5Sent...))[0].Content
	for _, want := range []string{
		"Twelve tools are connected in this chat: run_shell, which runs a command",
		"job_stop, which stops a job this chat started; git, which runs git with the given arguments in a repository and returns its exit code and output",
		"run_code, which runs a Python, Node.js, Go or shell snippet from a temporary file in the working folder and returns its exit code and output, or the id of the job it keeps running as after 60 seconds",
		"and install_tool, which installs packages with this computer's package manager (pacman) or with npm, pip, pipx, go or cargo.",
		"Nothing else is connected",
	} {
		if !strings.Contains(line, want) {
			t.Fatalf("missing %q: %q", want, line)
		}
	}
	low := strings.ToLower(line)
	for _, w := range []string{"never", "don't", "must", "always", "should", "please", "use ", "try", "verify"} {
		if strings.Contains(low, w) {
			t.Fatalf("an instruction (%q), not a fact: %q", w, line)
		}
	}
	if privacy.LeaksOwner(line) {
		t.Fatalf("names the owner: %q", line)
	}
	for _, b := range []string{"owner", "developer", "openai", "anthropic", "claude", "gpt", "glm"} {
		if strings.Contains(low, b) {
			t.Fatalf("names %q: %q", b, line)
		}
	}
	if nine := pureToolsLine(pureTerm{Shell: "bash", OS: "Linux"}, stage5Sent[:9]...); strings.Contains(nine, "git") || !strings.HasPrefix(nine, "Nine tools") {
		t.Fatalf("nine: %q", nine)
	}
}

// What each git call does, from its arguments.
func TestGitClass(t *testing.T) {
	cases := map[string]string{
		"status": gitRead, "status --short": gitRead, "diff HEAD~1": gitRead, "log --oneline -5": gitRead, "show HEAD": gitRead,
		"blame a.txt": gitRead, "branch": gitRead, "branch -a": gitRead, "branch --show-current": gitRead, "tag": gitRead,
		"remote -v": gitRead, "stash list": gitRead, "config --get user.name": gitRead, "rev-parse HEAD": gitRead,
		"ls-files": gitRead, "grep TODO": gitRead, "--version": gitRead, "clean -n": gitRead, "reflog": gitRead,
		"add -A": gitChange, "commit -m x": gitChange, "checkout main": gitChange, "switch -c feat": gitChange,
		"branch feat": gitChange, "branch -d feat": gitChange, "tag v1": gitChange, "stash": gitChange, "merge feat": gitChange, "rebase main": gitChange, "reset HEAD a.txt": gitChange,
		"restore --staged a.txt": gitChange, "config user.name x": gitChange, "init": gitChange, "st": gitChange,
		"-c core.pager=evil log": gitChange, "diff --output=x.patch": gitChange, "credential fill": gitChange,
		"config --get credential.helper": gitChange, "help": gitChange,
		"pull": gitRemote, "fetch": gitRemote, "clone https://x/y.git": gitRemote, "ls-remote origin": gitRead,
		"grep -O foo": gitChange, "grep -Oless foo": gitChange, "grep --open-files-in-pager=sh foo": gitChange,
		"grep --open-files-in-pager foo": gitChange, "grep --no-index foo": gitChange,
		"diff --no-index /etc/hostname /dev/null": gitChange, "fsck": gitRead, "fsck --lost-found": gitChange,
		"push": gitRemote, "push origin main": gitRemote, "remote add origin x": gitRemote, "remote set-url origin y": gitRemote,
		"reset --hard": gitDiscard, "reset --hard HEAD~1": gitDiscard, "clean -fd": gitDiscard, "clean -xdf": gitDiscard,
		"push --force": gitDiscard, "push -f origin main": gitDiscard, "push --force-with-lease": gitDiscard,
		"push origin +main": gitDiscard, "push origin :old": gitDiscard, "push --delete origin x": gitDiscard,
		"branch -D feat": gitDiscard, "checkout -- a.txt": gitDiscard, "checkout .": gitDiscard, "checkout -f main": gitDiscard,
		"restore a.txt": gitDiscard, "stash drop": gitDiscard, "stash clear": gitDiscard, "switch -f main": gitDiscard,
		"rm -f a.txt": gitDiscard, "gc --prune=now": gitDiscard, "filter-branch x": gitDiscard, "reflog expire --all": gitDiscard,
	}
	for in, want := range cases {
		argv, _, _ := splitArgs(in)
		got, why := gitClass(argv)
		if got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
		if (got == gitDiscard || got == gitRemote) && why == "" {
			t.Errorf("%q: no why", in)
		}
	}
}

// Read-only git never asks, in Ask mode or Plan mode, and runs for real.
func TestPureGitReadNeverAsks(t *testing.T) {
	a, s, _ := pureStage5App(t, "ask")
	pureConfirmHook = func(string) bool { t.Error("a read asked"); return false }
	_ = os.WriteFile(filepath.Join(a.prefs.Folder, "a.txt"), []byte("one\ntwo\n"), 0o644)
	for _, mode := range []string{"build", "plan"} {
		a.prefs.Composer.WorkMode = mode
		ctx := withDeclines(context.Background())
		for args, want := range map[string]string{"status --short": " M a.txt", "log --oneline": "first", "diff": "+two", "branch": "* main", "show --stat HEAD": "a.txt"} {
			res := a.pureRun(ctx, s, gitCall("1", gitArgs(args)))
			if !strings.HasPrefix(res, "exit 0 · cwd ") || !strings.Contains(res, want) {
				t.Fatalf("%s %s: %q", mode, args, res)
			}
		}
	}
	a.prefs.Composer.WorkMode = "build"
}

// A change asks in Ask and Auto (with "Always allow git add" offered), Full access runs it, Plan answers "Not run:
// Plan mode.", and a declined change changes nothing.
func TestPureGitChangeApprovalModes(t *testing.T) {
	for _, tc := range []struct {
		mode string
		card bool
	}{{"ask", true}, {"auto", true}, {"autopilot", false}} {
		a, s, _ := pureStage5App(t, tc.mode)
		var cards []string
		pureAlwaysHook = func(cmd, rule string) int { cards = append(cards, cmd+" => "+rule); return 1 }
		pureConfirmHook = func(d string) bool { cards = append(cards, d); return true }
		_ = os.WriteFile(filepath.Join(a.prefs.Folder, "b.txt"), []byte("b\n"), 0o644)
		ctx := withDeclines(context.Background())
		if res := a.pureRun(ctx, s, gitCall("1", gitArgs("add b.txt"))); !strings.HasPrefix(res, "exit 0") {
			t.Fatalf("%s add: %q", tc.mode, res)
		}
		if res := a.pureRun(ctx, s, gitCall("2", gitArgs(`commit -m "add b"`))); !strings.HasPrefix(res, "exit 0") || !strings.Contains(res, "add b") {
			t.Fatalf("%s commit: %q", tc.mode, res)
		}
		if headCount(t, a.prefs.Folder) != "2" {
			t.Fatalf("%s: not committed", tc.mode)
		}
		if tc.card && (len(cards) != 2 || cards[0] != "git add b.txt => git add" || cards[1] != "git commit -m 'add b' => git commit") {
			t.Fatalf("%s cards: %q", tc.mode, cards)
		}
		if !tc.card && len(cards) != 0 {
			t.Fatalf("%s cards: %q", tc.mode, cards)
		}
	}
	a, s, _ := pureStage5App(t, "autopilot")
	pureConfirmHook = func(string) bool { t.Error("Plan mode asked"); return true }
	a.prefs.Composer.WorkMode = "plan"
	if res := a.pureRun(withDeclines(context.Background()), s, gitCall("1", gitArgs("commit --allow-empty -m x"))); res != "Not run: Plan mode." {
		t.Fatalf("plan: %q", res)
	}
	a.prefs.Composer.WorkMode = "build"
	a.prefs.Composer.Approval = "ask"
	pureConfirmHook = func(string) bool { return false }
	pureAlwaysHook = func(string, string) int { return 0 }
	if res := a.pureRun(withDeclines(context.Background()), s, gitCall("1", gitArgs("commit --allow-empty -m x"))); res != "Not run: the user declined this git command." {
		t.Fatalf("declined: %q", res)
	}
	if headCount(t, a.prefs.Folder) != "1" {
		t.Fatal("a declined commit committed")
	}
}

// Guards: a shell operator never reaches a shell; pushes and changes that discard work are never offered a rule nor
// covered by a saved one; a saved rule covers an ordinary change, as for run_shell.
func TestPureGitGuards(t *testing.T) {
	a, s, _ := pureStage5App(t, "autopilot")
	ctx := withDeclines(context.Background())
	victim := filepath.Join(a.prefs.Folder, "victim.txt")
	_ = os.WriteFile(victim, []byte("x"), 0o644)
	for _, args := range []string{"status; rm victim.txt", "status && rm victim.txt", "log $(rm victim.txt)", "log `rm victim.txt`", "status | sh", "status > out"} {
		res := a.pureRun(ctx, s, gitCall("1", gitArgs(args)))
		if !strings.HasPrefix(res, "Not run: the arguments have a shell operator (") {
			t.Fatalf("%q: %q", args, res)
		}
	}
	if _, err := os.Stat(victim); err != nil {
		t.Fatal("a shell operator ran")
	}
	// Quoted, the same characters are plain text: a commit message with ; and $( is committed as written.
	if res := a.pureRun(ctx, s, gitCall("2", gitArgs(`commit --allow-empty -m "a; b $(c)"`))); !strings.HasPrefix(res, "exit 0") {
		t.Fatalf("quoted: %q", res)
	}
	if out, _ := exec.Command("git", "-C", a.prefs.Folder, "log", "-1", "--format=%s").Output(); strings.TrimSpace(string(out)) != "a; b $(c)" {
		t.Fatalf("message: %q", out)
	}
	if res := a.pureRun(ctx, s, gitCall("3", gitArgs(`commit -m "open`))); res != "Not run: the arguments have an unclosed quote." {
		t.Fatalf("quote: %q", res)
	}
	// Ask mode with saved rules "git reset", "git push" and "git commit".
	a.prefs.Composer.Approval = "ask"
	a.prefs.AllowCmds = []string{"git commit", "git push", "git reset"}
	var always, plain []string
	pureAlwaysHook = func(cmd, rule string) int { always = append(always, cmd); return 0 }
	pureConfirmHook = func(d string) bool { plain = append(plain, d); return false }
	if res := a.pureRun(withDeclines(context.Background()), s, gitCall("4", gitArgs("commit --allow-empty -m ok"))); !strings.HasPrefix(res, "exit 0") {
		t.Fatalf("rule: %q", res)
	}
	for _, args := range []string{"reset --hard", "push --force origin main", "push origin main", "clean -fdx", "checkout -- a.txt"} {
		res := a.pureRun(withDeclines(context.Background()), s, gitCall("5", gitArgs(args)))
		if res != "Not run: the user declined this git command." {
			t.Fatalf("%s: %q", args, res)
		}
	}
	if len(always) != 0 || len(plain) != 5 {
		t.Fatalf("always %q plain %q", always, plain)
	}
	// A path that isn't a folder, and the path argument.
	a.prefs.Composer.Approval = "autopilot"
	if res := a.pureRun(ctx, s, gitCall("6", `{"args":"status","path":"nope"}`)); res != "Not run: nope isn't a folder." {
		t.Fatalf("path: %q", res)
	}
	// With a path, the rule offered is still the subcommand's ("git commit"), never "git" alone.
	a.prefs.Composer.Approval = "ask"
	a.prefs.AllowCmds = nil
	var rules []string
	pureAlwaysHook = func(cmd, rule string) int { rules = append(rules, rule); return 0 }
	a.pureRun(withDeclines(context.Background()), s, gitCall("6b", `{"args":"commit --allow-empty -m x","path":"."}`))
	a.pureRun(withDeclines(context.Background()), s, gitCall("6c", gitArgs("-c core.editor=x commit --allow-empty -m x")))
	if len(rules) != 1 || rules[0] != "git commit" {
		t.Fatalf("rules offered: %q", rules)
	}
	a.prefs.AllowCmds = []string{"git commit"}
	if res := a.pureRun(withDeclines(context.Background()), s, gitCall("6d", `{"args":"commit --allow-empty -m y","path":"."}`)); !strings.HasPrefix(res, "exit 0") {
		t.Fatalf("a saved rule with a path: %q", res)
	}
	a.prefs.Composer.Approval = "autopilot"
	sub := filepath.Join(a.prefs.Folder, "sub")
	_ = exec.Command("git", "init", "-q", sub).Run()
	if res := a.pureRun(ctx, s, gitCall("7", `{"args":"status","path":"sub"}`)); !strings.HasPrefix(res, "exit 0") || !strings.Contains(res, "No commits yet") {
		t.Fatalf("sub: %q", res)
	}
}

// run_code runs python, node and bash snippets from a temporary file in the working folder, removes it, and asks
// like a command (no rule); Plan refuses; a run still going after the wait keeps running as a job.
func TestPureRunCode(t *testing.T) {
	a, s, _ := pureStage5App(t, "autopilot")
	ctx := withDeclines(context.Background())
	for _, c := range []struct{ lang, code, want string }{
		{"python", "import os\nprint(sum(range(10)), os.path.basename(os.getcwd()) != '')", "45 True"},
		{"node", "console.log([1,2,3].map(x => x * 2).join(','))", "2,4,6"},
		{"node", "import os from 'node:os'\nconsole.log(typeof os.cpus())", "object"},
		{"bash", "echo $((6 * 7))", "42"},
		{"", "print('guessed')", "guessed"},
	} {
		b, _ := json.Marshal(map[string]string{"language": c.lang, "code": c.code})
		res := a.pureRun(ctx, s, fileCall("1", "run_code", string(b)))
		if !strings.HasPrefix(res, "exit 0 · cwd ") || !strings.HasSuffix(res, c.want) {
			t.Fatalf("%s: %q", c.lang, res)
		}
	}
	if _, err := exec.LookPath("go"); err == nil {
		res := a.pureRun(ctx, s, fileCall("g", "run_code", `{"language":"go","code":"package main\nimport \"fmt\"\nfunc main() { fmt.Println(\"from go\") }"}`))
		if !strings.HasPrefix(res, "exit 0") || !strings.HasSuffix(res, "from go") {
			t.Fatalf("go: %q", res)
		}
	} else {
		t.Log("go isn't on PATH: the Go snippet was skipped")
	}
	left, _ := filepath.Glob(filepath.Join(a.prefs.Folder, "*argus-code-*"))
	hidden, _ := filepath.Glob(filepath.Join(a.prefs.Folder, ".argus-code-*"))
	if len(left)+len(hidden) != 0 {
		t.Fatalf("temporary files left: %v %v", left, hidden)
	}
	if res := a.pureRun(ctx, s, fileCall("2", "run_code", `{"language":"cobol","code":"x"}`)); res != "Not run: run_code runs python, node, bash, go or powershell, not cobol." {
		t.Fatalf("cobol: %q", res)
	}
	if res := a.pureRun(ctx, s, fileCall("3", "run_code", `{"language":"python","code":"import shutil; shutil.rmtree(os.path.expanduser('~'))"}`)); !strings.Contains(res, "doesn't run this in any mode") {
		t.Fatalf("blocked: %q", res)
	}
	// A long run becomes a job, and its file goes when the job ends.
	res := a.pureRun(ctx, s, fileCall("4", "run_code", `{"language":"python","code":"import time\nprint('working', flush=True)\ntime.sleep(30)"}`))
	m := regexp.MustCompile(`^Job (\d+) started: python3? \.argus-code-[0-9a-f]+\.py was still running after 1 second, so it keeps running\. Output so far:\nworking$`).FindStringSubmatch(res)
	if m == nil {
		t.Fatalf("job: %q", res)
	}
	if res := a.pureRun(ctx, s, jobCall("5", "job_stop", `{"id":`+m[1]+`}`)); res != "Stopped job "+m[1]+"." {
		t.Fatalf("stop: %q", res)
	}
	if !waitFor(4*time.Second, func() bool { h, _ := filepath.Glob(filepath.Join(a.prefs.Folder, ".argus-code-*")); return len(h) == 0 }) {
		t.Fatal("the job's file stayed")
	}
	// Ask and Auto show the code on a card with no rule; Plan runs nothing.
	for _, mode := range []string{"ask", "auto"} {
		a.prefs.Composer.Approval = mode
		var shown []string
		pureAlwaysHook = func(string, string) int { t.Error("run_code offered a rule"); return 0 }
		pureConfirmHook = func(d string) bool { shown = append(shown, d); return true }
		if res := a.pureRun(withDeclines(context.Background()), s, fileCall("6", "run_code", `{"language":"python","code":"print(1)"}`)); !strings.HasSuffix(res, "\n1") || len(shown) != 1 || shown[0] != "print(1)" {
			t.Fatalf("%s: %q %q", mode, res, shown)
		}
	}
	a.prefs.Composer.WorkMode = "plan"
	if res := a.pureRun(withDeclines(context.Background()), s, fileCall("7", "run_code", `{"language":"python","code":"print(1)"}`)); res != "Not run: Plan mode." {
		t.Fatalf("plan: %q", res)
	}
	a.prefs.Composer.WorkMode = "build"
}

// fakeProg puts a program that prints its arguments (and exits with code) first on PATH.
func fakeProg(t *testing.T, name string, code int) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "bin")
	_ = os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, name)
	_ = os.WriteFile(p, []byte(fmt.Sprintf("#!/bin/sh\necho \"%s $*\"\necho done installing\nexit %d\n", name, code)), 0o755)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

// install_tool asks in Ask and Auto every time (no rule offered, saved rules ignored), Full access installs, Plan
// refuses, and the result is a fact with the command and its exit code.
func TestPureInstallTool(t *testing.T) {
	a, s, _ := pureStage5App(t, "ask")
	fakeProg(t, "npm", 0)
	a.prefs.AllowCmds = []string{"npm"} // a hand-saved rule can't let an install in
	for _, mode := range []string{"ask", "auto", "autopilot"} {
		a.prefs.Composer.Approval = mode
		var shown []string
		pureAlwaysHook = func(string, string) int { t.Error("install offered a rule"); return 2 }
		pureConfirmHook = func(d string) bool { shown = append(shown, d); return true }
		res := a.pureRun(withDeclines(context.Background()), s, fileCall("1", "install_tool", `{"name":"cowsay","manager":"npm"}`))
		if res != "Installed cowsay with npm: npm install -g cowsay exited with code 0. Last lines:\nnpm install -g cowsay\ndone installing" {
			t.Fatalf("%s: %q", mode, res)
		}
		if (mode == "autopilot") != (len(shown) == 0) || (len(shown) == 1 && shown[0] != "npm install -g cowsay") {
			t.Fatalf("%s cards: %q", mode, shown)
		}
	}
	a.prefs.Composer.WorkMode = "plan"
	if res := a.pureRun(withDeclines(context.Background()), s, fileCall("2", "install_tool", `{"name":"cowsay","manager":"npm"}`)); res != "Not installed: Plan mode." || !pureNotRun(res) {
		t.Fatalf("plan: %q", res)
	}
	a.prefs.Composer.WorkMode = "build"
	a.prefs.Composer.Approval = "autopilot"
	ctx := withDeclines(context.Background())
	for args, want := range map[string]string{
		`{"name":"x;rm -rf ~"}`:                `Not installed: "x;rm" isn't a package name.`,
		`{"name":"--global"}`:                  `Not installed: "--global" isn't a package name.`,
		`{"name":"x","manager":"teleport"}`:    `Not installed: "teleport" isn't a package manager install_tool knows (system, npm, pip, pipx, go, cargo, winget, choco, scoop, brew, port, apt, dnf, yum, pacman, zypper, apk, nix-env).`,
		`{"name":""}`:                          `Not installed: the call had no package name. install_tool takes {"name": "…"}.`,
		`{"name":"a b","manager":"winget"}`:    `Not installed: winget installs one package at a time.`,
		`{"name":"zz","manager":"cargo-nope"}`: `Not installed: "cargo-nope" isn't a package manager install_tool knows (system, npm, pip, pipx, go, cargo, winget, choco, scoop, brew, port, apt, dnf, yum, pacman, zypper, apk, nix-env).`,
	} {
		if res := a.pureRun(ctx, s, fileCall("3", "install_tool", args)); res != want {
			t.Fatalf("%s: %q", args, res)
		}
	}
	// The computer's own package manager, with admin rights, and a failure as a fact.
	if runtime.GOOS == "windows" {
		return // the fake programs below are #!/bin/sh scripts, which Windows can't run
	}
	fakeProg(t, "pacman", 1)
	pmHook = func() []string { return []string{"pacman"} }
	sudoHook = func() []string { return nil }
	res := a.pureRun(ctx, s, fileCall("4", "install_tool", `{"name":"ripgrep"}`))
	if res != "ripgrep wasn't installed: pacman -S --noconfirm --needed ripgrep exited with code 1. Last lines:\npacman -S --noconfirm --needed ripgrep\ndone installing" || pureNotRun(res) {
		t.Fatalf("pacman: %q", res)
	}
	// The friendly names the old loop knew.
	if argv, _ := installArgv("pacman", []string{"python"}, ""); strings.Join(argv, " ") != "pacman -S --noconfirm python python-pip" {
		t.Fatalf("friendly: %v", argv)
	}
	if argv, _ := installArgv("go", []string{"golang.org/x/tools/gopls"}, ""); strings.Join(argv, " ") != "go install golang.org/x/tools/gopls@latest" {
		t.Fatalf("go: %v", argv)
	}
	sudoHook = func() []string { return []string{"sudo", "-n"} }
	if argv, _ := installArgv("apt", []string{"jq"}, ""); strings.Join(argv, " ") != "sudo -n apt-get install -y jq" {
		t.Fatalf("apt: %v", argv)
	}
	venv := filepath.Join(a.prefs.Folder, ".venv", "bin")
	_ = os.MkdirAll(venv, 0o755)
	_ = os.WriteFile(filepath.Join(venv, "python"), []byte("#!/bin/sh\n"), 0o755)
	if argv, _ := installArgv("pip", []string{"requests"}, a.prefs.Folder); strings.Join(argv, " ") != filepath.Join(venv, "python")+" -m pip install requests" {
		t.Fatalf("pip venv: %v", argv)
	}
	if argv, _ := installArgv("pip", []string{"requests"}, t.TempDir()); strings.Join(argv, " ") != "python3 -m pip install --user requests" {
		t.Fatalf("pip user: %v", argv)
	}
}

// Installers never get an "Always allow" rule, on any card or in Settings; other commands keep theirs.
func TestInstallersNeverGetARule(t *testing.T) {
	for _, c := range []string{"npm install left-pad", "npm i -g x", "pnpm add x", "yarn add x", "pip install requests", "pip3 install x",
		"python3 -m pip install x", "pipx install x", "cargo install ripgrep", "go install x@latest", "go get x", "brew install jq",
		"sudo pacman -S jq", "yay -S x", "apt-get install jq", "gem install x", "uv pip install x", "uv tool install x", "winget install x"} {
		if r := cmdRule(c); r != "" {
			t.Errorf("cmdRule(%q) = %q", c, r)
		}
	}
	for _, c := range [][2]string{{"npm", "npm install x"}, {"pip", "pip install x"}, {"cargo", "cargo install x"}, {"go", "go install x"}, {"brew", "brew install jq"}} {
		if ruleCovers(c[0], c[1]) {
			t.Errorf("%q covers %q", c[0], c[1])
		}
	}
	for _, c := range []string{"npm install", "pip install", "cargo install", "brew install", "yay"} {
		if r, why := normRule(c); r != "" || why == "" {
			t.Errorf("normRule(%q) = %q", c, r)
		}
	}
	for c, want := range map[string]string{"npm test": "npm test", "go test ./...": "go test", "cargo build": "cargo build", "go tool pprof x": "go tool", "pip list": "pip list"} {
		if r := cmdRule(c); r != want {
			t.Errorf("cmdRule(%q) = %q, want %q", c, r, want)
		}
	}
}

// Other agents' names and argument keys reach the right tool, with only our keys.
func TestPureStage5Aliases(t *testing.T) {
	cases := []struct{ name, args, tool, want string }{
		{"git", `{"args":"status --short"}`, "git", `{"args":"status --short"}`},
		{"git", `{"command":"git log -3"}`, "git", `{"args":"log -3"}`},
		{"run_git", `{"args":["commit","-m","fix it"]}`, "git", `{"args":"commit -m 'fix it'"}`},
		{"git_status", `{"repo_path":"/r"}`, "git", `{"args":"status","path":"/r"}`},
		{"git_diff_staged", `{"repo_path":"/r"}`, "git", `{"args":"diff --cached","path":"/r"}`},
		{"git_diff", `{"target":"main"}`, "git", `{"args":"diff main"}`},
		{"git_log", `{"max_count":5}`, "git", `{"args":"log -n 5"}`},
		{"git_commit", `{"message":"first one","repo_path":"."}`, "git", `{"args":"commit -m 'first one'","path":"."}`},
		{"git_add", `{"files":["a.go","b c.go"]}`, "git", `{"args":"add a.go 'b c.go'"}`},
		{"git_add", `{"path":"a.go"}`, "git", `{"args":"add a.go"}`},
		{"git_create_branch", `{"branch_name":"feat","base_branch":"main"}`, "git", `{"args":"branch feat main"}`},
		{"git_checkout", `{"branch_name":"feat"}`, "git", `{"args":"checkout feat"}`},
		{"git_show", `{"revision":"HEAD~1"}`, "git", `{"args":"show HEAD~1"}`},
		{"git_push", `{"remote":"origin","branch":"main"}`, "git", `{"args":"push origin main"}`},
		{"functions.git_status", `{}`, "git", `{"args":"status"}`},
		{"execute_code", `{"code":"print(1)","language":"python"}`, "run_code", `{"code":"print(1)","language":"python"}`},
		{"code_interpreter", `{"code":"print(1)"}`, "run_code", `{"code":"print(1)"}`},
		{"python", `{"code":"print(1)"}`, "run_code", `{"code":"print(1)","language":"python"}`},
		{"run_python", `{"script":"print(2)"}`, "run_code", `{"code":"print(2)","language":"python"}`},
		{"run_javascript", `{"source":"console.log(1)"}`, "run_code", `{"code":"console.log(1)","language":"node"}`},
		{"run_code", `{"lang":"js","snippet":"1"}`, "run_code", `{"code":"1","language":"js"}`},
		{"install_package", `{"package":"jq"}`, "install_tool", `{"name":"jq"}`},
		{"pip_install", `{"packages":["requests","rich"]}`, "install_tool", `{"manager":"pip","name":"requests rich"}`},
		{"npm_install", `{"package_name":"typescript"}`, "install_tool", `{"manager":"npm","name":"typescript"}`},
		{"apt_install", `{"pkg":"jq"}`, "install_tool", `{"manager":"apt","name":"jq"}`},
		{"install", `{"tool":"ripgrep","package_manager":"brew"}`, "install_tool", `{"manager":"brew","name":"ripgrep"}`},
		{"cargo_install", `"ripgrep"`, "install_tool", `{"manager":"cargo","name":"ripgrep"}`},
	}
	for _, c := range cases {
		out, _ := pureFixCalls([]llm.ToolCall{fileCall("x", c.name, c.args)}, stage5Sent...)
		if out[0].Function.Name != c.tool || out[0].Function.Arguments != c.want {
			t.Errorf("%s %s → %s %s, want %s %s", c.name, c.args, out[0].Function.Name, out[0].Function.Arguments, c.tool, c.want)
		}
	}
	// Without Stage 5 sent, git_status isn't one of ours.
	out, _ := pureFixCalls([]llm.ToolCall{fileCall("x", "git_status", `{}`), fileCall("y", "pip_install", `{"package":"x"}`)}, stage5Sent[:9]...)
	if out[0].Function.Name == "git" || out[1].Function.Name == "install_tool" {
		t.Fatalf("off: %+v", out)
	}
	names := pureTextNames(stage5Sent)
	for _, n := range []string{"git_status", "git_commit", "execute_code", "run_python", "install_package", "pip_install"} {
		if !toolNamed(names, n) {
			t.Fatalf("text names lack %s: %v", n, names)
		}
	}
}

// A call written as text to git_status runs like a native one (recovered, mapped, run).
func TestPureStage5TextCallRuns(t *testing.T) {
	a, s, _ := pureStage5App(t, "autopilot")
	n := 0
	var results []string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		if last := msgs[len(msgs)-1]; last.Role == "tool" {
			results = append(results, last.Content)
		}
		if n == 1 {
			txt := "<tool_call>{\"name\": \"git_status\", \"arguments\": {}}</tool_call>"
			o.OnText(txt)
			return &llm.Result{Text: txt, Finish: "stop"}, nil
		}
		o.OnText("Clean.")
		return &llm.Result{Text: "Clean.", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "git status?"})
	a.run(context.Background(), s)
	if len(results) != 1 || !strings.HasPrefix(results[0], "exit 0") || !strings.Contains(results[0], "On branch main") {
		t.Fatalf("results: %q", results)
	}
}

// One no holds for the turn across the new tools: a declined git change holds run_code, install_tool, run_shell and
// file_write; a declined install holds git and commands. Reads still run. The next turn asks again.
func TestPureStage5OneNoHolds(t *testing.T) {
	a, s, _ := pureStage5App(t, "ask")
	fakeProg(t, "npm", 0)
	cards := 0
	pureAlwaysHook = func(string, string) int { cards++; return 0 }
	pureConfirmHook = func(string) bool { cards++; return false }
	ctx := withDeclines(context.Background())
	if res := a.pureRun(ctx, s, gitCall("1", gitArgs("commit --allow-empty -m x"))); res != "Not run: the user declined this git command." {
		t.Fatalf("declined: %q", res)
	}
	held := "the user declined a command earlier in this turn (git commit --allow-empty -m x). No card was shown for this one."
	const readsRun = " Commands, code and file changes stay held until the user's next message; reading still runs: file_read, file_list and file_search."
	for i, c := range []struct {
		call llm.ToolCall
		want string
	}{
		{fileCall("2", "run_code", `{"language":"python","code":"print(1)"}`), "Not run: " + held},
		{fileCall("3", "install_tool", `{"name":"x","manager":"npm"}`), "Not installed: " + held},
		{shellCall("4", `{"command":"touch y"}`), "Not run: " + held},
		{fileCall("5", "file_write", `{"path":"y.txt","content":"y"}`), "Not written: " + held},
		{gitCall("6", gitArgs("add -A")), "Not run: " + held},
	} {
		// The count of held calls appears from the second one on, then the line saying reading still runs.
		if i > 0 {
			c.want += fmt.Sprintf(" %d calls held this way so far.", i+1)
		}
		if res := a.pureRun(ctx, s, c.call); res != c.want+readsRun {
			t.Fatalf("%s: %q", c.call.Function.Name, res)
		}
	}
	if res := a.pureRun(ctx, s, gitCall("7", gitArgs("status"))); !strings.HasPrefix(res, "exit 0") {
		t.Fatalf("a read was held: %q", res)
	}
	if cards != 1 {
		t.Fatalf("%d cards", cards)
	}
	ctx = withDeclines(context.Background())
	if res := a.pureRun(ctx, s, fileCall("8", "install_tool", `{"name":"x","manager":"npm"}`)); res != "Not installed: the user declined this install." {
		t.Fatalf("install declined: %q", res)
	}
	if res := a.pureRun(ctx, s, gitCall("9", gitArgs("add -A"))); res != "Not run: the user declined an install earlier in this turn (npm install -g x). No card was shown for this one."+readsRun {
		t.Fatalf("held git: %q", res)
	}
	if cards != 2 {
		t.Fatalf("%d cards", cards)
	}
	// A new turn asks again.
	if a.pureRun(withDeclines(context.Background()), s, fileCall("10", "run_code", `{"language":"python","code":"print(1)"}`)); cards != 3 {
		t.Fatalf("next turn: %d cards", cards)
	}
}

// The loop guard: git status repeated counts as a repeat (noted at the 3rd), but a git status after a change isn't a
// repeat of the ones before the change.
func TestPureGitLoopGuardAfterChange(t *testing.T) {
	a, s, tp := pureStage5App(t, "autopilot")
	plan := []llm.ToolCall{gitCall("s1", gitArgs("status")), gitCall("s2", gitArgs("status")), gitCall("s3", gitArgs("status")),
		fileCall("w", "file_write", `{"path":"new.txt","content":"x\n"}`),
		gitCall("s4", gitArgs("status")), gitCall("s5", gitArgs("status")), gitCall("s6", gitArgs("status"))}
	n := 0
	var results []string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		if last := msgs[len(msgs)-1]; last.Role == "tool" {
			results = append(results, last.Content)
		}
		n++
		if n <= len(plan) {
			return &llm.Result{ToolCalls: []llm.ToolCall{plan[n-1]}, Finish: "tool_calls"}, nil
		}
		o.OnText("Done.")
		return &llm.Result{Text: "Done.", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "check, then add new.txt"})
	a.run(context.Background(), s)
	if len(results) != 7 {
		t.Fatalf("results %d: %q", len(results), results)
	}
	same := func(i int) bool { return strings.Contains(results[i], "[Same as") }
	if same(1) || !same(2) || same(4) || same(5) || !same(6) {
		t.Fatalf("notes: %v %v %v %v %v", same(1), same(2), same(4), same(5), same(6))
	}
	if !strings.Contains(results[4], "new.txt") {
		t.Fatalf("status after the write: %q", results[4])
	}
	guards := 0
	for _, e := range tp.evs {
		if strings.HasPrefix(e, "loopguard") {
			guards++
		}
	}
	if guards != 2 {
		t.Fatalf("%d loopguard events", guards)
	}
}

// 0.36.0 review: git grep -O runs the program it names, so it isn't a read: in Plan mode it doesn't run, and in Ask
// it shows a card. Nothing it names runs without one.
func TestPureGitGrepPagerAsks(t *testing.T) {
	a, s, _ := pureStage5App(t, "ask")
	marker := filepath.Join(t.TempDir(), "ran")
	args := gitArgs(`grep --open-files-in-pager="touch ` + marker + `" one`)
	cards := 0
	pureAlwaysHook = func(string, string) int { cards++; return 0 }
	pureConfirmHook = func(string) bool { cards++; return false }
	a.prefs.Composer.WorkMode = "plan"
	if res := a.pureRun(withDeclines(context.Background()), s, gitCall("1", args)); res != "Not run: Plan mode." {
		t.Fatalf("plan: %q", res)
	}
	a.prefs.Composer.WorkMode = "build"
	if res := a.pureRun(withDeclines(context.Background()), s, gitCall("2", args)); res != "Not run: the user declined this git command." || cards != 1 {
		t.Fatalf("ask: %q, %d cards", res, cards)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the pager ran")
	}
}

// 0.36.0 review: git's own path argument is the repository folder, for every subcommand. Before, add, diff, blame,
// restore and rm took it as a file, so {"args":"add app.py","path":"<repo>"} ran "git add app.py <repo>" and staged
// everything. The other agents' shapes (git_add with a path) still take it as the file.
func TestPureGitPathIsTheRepo(t *testing.T) {
	for raw, want := range map[string]string{
		`{"args":"add app.py","path":"/r"}`: `{"args":"add app.py","path":"/r"}`,
		`{"args":"diff","path":"/r"}`:       `{"args":"diff","path":"/r"}`,
		`{"args":"blame a.go","path":"/r"}`: `{"args":"blame a.go","path":"/r"}`,
		`{"args":"status","path":"/r"}`:     `{"args":"status","path":"/r"}`,
	} {
		if got := pureStage5ArgsFor(pureGitName, "git", raw); got != want {
			t.Errorf("%s: %s", raw, got)
		}
	}
	if got := pureStage5ArgsFor(pureGitName, "gitadd", `{"path":"a.py"}`); got != `{"args":"add a.py"}` {
		t.Errorf("git_add path: %s", got)
	}
	a, s, _ := pureStage5App(t, "autopilot")
	dir := a.prefs.Folder
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "b.txt"), []byte("b\n"), 0o644)
	c := gitCall("1", `{"args":"add a.txt","path":`+strconv.Quote(dir)+`}`)
	fixed, _ := pureFixCalls([]llm.ToolCall{c}, stage5Sent...)
	if res := a.pureRun(withDeclines(context.Background()), s, fixed[0]); !strings.HasPrefix(res, "exit 0") {
		t.Fatalf("add: %q", res)
	}
	out, _ := exec.Command("git", "-C", dir, "diff", "--cached", "--name-only").Output()
	if strings.TrimSpace(string(out)) != "a.txt" {
		t.Fatalf("staged %q, want only a.txt", out)
	}
}

// A no to code or an install is named as what it was when it holds a later call.
func TestPureStage5HeldNamesWhatWasDeclined(t *testing.T) {
	a, s, _ := pureStage5App(t, "ask")
	pureConfirmHook = func(string) bool { return false }
	ctx := withDeclines(context.Background())
	_ = a.pureRun(ctx, s, fileCall("1", "run_code", `{"language":"python","code":"print(1)"}`))
	if res := a.pureRun(ctx, s, gitCall("2", gitArgs("add -A"))); !strings.HasPrefix(res, "Not run: the user declined code earlier in this turn") {
		t.Fatalf("held after code: %q", res)
	}
}

// Shell snippets sent with no language run as bash, not Python.
func TestGuessLangShell(t *testing.T) {
	for code, want := range map[string]string{"echo hi": "bash", "ls -la": "bash", "cd src && make": "bash", "print(1)": "python",
		"console.log(1)": "node", "package main\nfunc main(){}": "go", "x = [y for y in range(3)]": "python", "#!/bin/sh\necho hi": "bash"} {
		if got := guessLang(code); got != want {
			t.Errorf("%q: %s, want %s", code, got, want)
		}
	}
}
