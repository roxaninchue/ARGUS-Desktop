package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// pureJobApp is pureToolApp with the Stage 4 set sent (pureJobSet: the 0.34.0 candidate set and the three job tools;
// 0.36.0 adds Stage 5 on top in pureSet),
// and commands kept as jobs after 1 second instead of 60. Its jobs are stopped when the test ends.
func pureJobApp(t *testing.T, mode string) (*App, *session, *tap) {
	t.Helper()
	a, s, tp := pureToolApp(t, mode)
	pureToolsHook = func() []llm.Tool { return pureJobSet() }
	old := pureJobAfter
	pureJobAfter = time.Second
	t.Cleanup(func() { pureJobAfter = old; a.env.Jobs.StopAll() })
	return a, s, tp
}

var jobStartedRe = regexp.MustCompile(`^Job (\d+) started: `)

// startJob runs cmd through run_shell's job path (as approved) and returns the job's id.
func startJob(t *testing.T, a *App, s *session, cmd string) int {
	t.Helper()
	env := *a.tenv(s)
	res := a.pureShellJob(context.Background(), s, &env, cmd, false)
	m := jobStartedRe.FindStringSubmatch(res)
	if m == nil {
		t.Fatalf("not started as a job: %q", res)
	}
	id, _ := strconv.Atoi(m[1])
	return id
}

func jobCall(id, name, args string) llm.ToolCall { return fileCall(id, name, args) }

// waitFor polls f for up to d.
func waitFor(d time.Duration, f func() bool) bool {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if f() {
			return true
		}
	}
	return f()
}

// A server starts as a job from run_shell in a real turn: the result is the job id, its state, its address and its
// first output, as a fact. The turn isn't held. The call stays with its result in the history, the job shows in the
// app's job list (the Overview's Background Tasks), and the usage log has the call.
func TestPureJobStartsServerAsJob(t *testing.T) {
	a, s, _ := pureJobApp(t, "autopilot")
	n := 0
	var results []string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		if last := msgs[len(msgs)-1]; last.Role == "tool" {
			results = append(results, last.Content)
		}
		if n == 1 {
			if len(tl) != 9 {
				t.Errorf("sent %d tools", len(tl))
			}
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("c1", `{"command":"python3 -m http.server 0 --bind 127.0.0.1"}`)}, Finish: "tool_calls"}, nil
		}
		o.OnText("It's up.")
		return &llm.Result{Text: "It's up.", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "serve this folder"})
	t0 := time.Now()
	a.run(context.Background(), s)
	if time.Since(t0) > 20*time.Second {
		t.Fatalf("the turn was held %s", time.Since(t0))
	}
	if len(results) != 1 {
		t.Fatalf("results: %q", results)
	}
	r := results[0]
	if !regexp.MustCompile(`^Job \d+ started: python3 -m http\.server 0 --bind 127\.0\.0\.1\. It is running \(\d+s\) and serves on http://localhost:\d+\. First output:\n.*Serving HTTP`).MatchString(r) {
		t.Fatalf("result: %q", r)
	}
	id, _ := strconv.Atoi(jobStartedRe.FindStringSubmatch(r)[1])
	if l := a.Jobs(); !strings.Contains(l, fmt.Sprintf("Job %d [running", id)) {
		t.Fatalf("not in the app's job list: %q", l)
	}
	h := pureHistory(s.hist, "run_shell", "file_read", "file_list", "file_search", "file_write", "file_edit", "job_log", "job_input", "job_stop")
	kept := false
	for i, m := range h {
		if len(m.ToolCalls) == 1 && m.ToolCalls[0].ID == "c1" && i+1 < len(h) && h[i+1].ToolCallID == "c1" {
			kept = true
		}
	}
	if !kept {
		t.Fatalf("history lost the call: %+v", h)
	}
	b, _ := os.ReadFile(usageLogPath())
	var u toolUse
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(b))), &u); err != nil || len(u.Called) != 1 || u.Called[0] != "run_shell" || len(u.Sent) != 9 {
		t.Fatalf("usage log: %v %+v", err, u)
	}
	if res := a.pureRun(withDeclines(context.Background()), s, jobCall("x", "job_stop", fmt.Sprintf(`{"id":%d}`, id))); res != fmt.Sprintf("Stopped job %d.", id) {
		t.Fatalf("stop: %q", res)
	}
}

// A command that isn't a server but is still running after the wait keeps running as a job; one that ends in time is
// the plain 0.34.0 result. An explicit background=true starts a job at once.
func TestPureJobLongCommandContinues(t *testing.T) {
	a, s, _ := pureJobApp(t, "autopilot")
	ctx := withDeclines(context.Background())
	res := a.pureRun(ctx, s, shellCall("1", `{"command":"echo quick"}`))
	if !strings.HasPrefix(res, "exit 0 · cwd ") || !strings.HasSuffix(res, "\nquick") {
		t.Fatalf("quick: %q", res)
	}
	res = a.pureRun(ctx, s, shellCall("2", `{"command":"echo building; sleep 30"}`))
	if !regexp.MustCompile(`^Job \d+ started: echo building; sleep 30 was still running after 1 second, so it keeps running\. Output so far:\nbuilding$`).MatchString(res) {
		t.Fatalf("long: %q", res)
	}
	call, _ := pureFixCalls([]llm.ToolCall{fileCall("3", "Bash", `{"command":"echo bg; sleep 30","run_in_background":true}`)}, "run_shell", "job_log", "job_input", "job_stop")
	if call[0].Function.Arguments != `{"background":true,"command":"echo bg; sleep 30"}` {
		t.Fatalf("background args: %s", call[0].Function.Arguments)
	}
	t0 := time.Now()
	res = a.pureRun(ctx, s, call[0])
	if !regexp.MustCompile(`^Job \d+ started: echo bg; sleep 30\. It is running \(\d+s\)\. First output:\nbg$`).MatchString(res) || time.Since(t0) > 5*time.Second {
		t.Fatalf("background: %q (%s)", res, time.Since(t0))
	}
}

// job_log on a running job and on one that exited: its state, exit code and last lines, as facts. With no id it
// lists this chat's jobs.
func TestPureJobLogRunningAndExited(t *testing.T) {
	a, s, _ := pureJobApp(t, "ask")
	pureConfirmHook = func(string) bool { t.Error("job_log asked"); return false }
	ctx := withDeclines(context.Background())
	run := startJob(t, a, s, "for i in 1 2 3; do echo line$i; done; sleep 30")
	res := a.pureRun(ctx, s, jobCall("1", "job_log", fmt.Sprintf(`{"id":%d}`, run)))
	if !regexp.MustCompile(fmt.Sprintf(`^Job %d is running \(\d+s\)\. Last 3 lines:\nline1\nline2\nline3$`, run)).MatchString(res) {
		t.Fatalf("running: %q", res)
	}
	res = a.pureRun(ctx, s, jobCall("2", "job_log", fmt.Sprintf(`{"id":%d,"lines":1}`, run)))
	if !strings.HasSuffix(res, "Last line:\nline3") {
		t.Fatalf("lines 1: %q", res)
	}
	ex := startJob(t, a, s, "echo bye; sleep 1.5; exit 3")
	if !waitFor(5*time.Second, func() bool {
		return strings.Contains(a.pureRun(ctx, s, jobCall("3", "job_log", fmt.Sprintf(`{"id":%d}`, ex))), "exited")
	}) {
		t.Fatal("never exited")
	}
	res = a.pureRun(ctx, s, jobCall("4", "job_log", fmt.Sprintf(`{"id":%d}`, ex)))
	if res != fmt.Sprintf("Job %d exited with code 3. Last line:\nbye", ex) {
		t.Fatalf("exited: %q", res)
	}
	res = a.pureRun(ctx, s, jobCall("5", "job_log", `{}`))
	want := regexp.MustCompile(fmt.Sprintf(`^Jobs in this chat:\nJob %d is running \(\d+s\): for i in 1 2 3; do echo line\$i; done; sleep 30\nJob %d exited with code 3: echo bye; sleep 1\.5; exit 3$`, run, ex))
	if !want.MatchString(res) {
		t.Fatalf("list: %q", res)
	}
}

// job_input asks like a command: Ask and Auto show a card, Full access sends, Plan sends nothing. A no holds for the
// rest of the turn, across input and commands both ways.
func TestPureJobInputApprovalModes(t *testing.T) {
	for _, tc := range []struct {
		mode string
		card bool
	}{{"ask", true}, {"auto", true}, {"autopilot", false}} {
		a, s, _ := pureJobApp(t, tc.mode)
		cards := 0
		var shown string
		pureConfirmHook = func(d string) bool { cards++; shown = d; return true }
		id := startJob(t, a, s, "read x; echo got:$x; sleep 30")
		res := a.pureRun(withDeclines(context.Background()), s, jobCall("1", "job_input", fmt.Sprintf(`{"id":%d,"text":"hello"}`, id)))
		if res != fmt.Sprintf("Sent 1 line to job %d. Output since:\ngot:hello", id) {
			t.Fatalf("%s: %q", tc.mode, res)
		}
		if (cards == 1) != tc.card || (tc.card && shown != "hello") {
			t.Fatalf("%s: %d cards (%q)", tc.mode, cards, shown)
		}
	}
	// Plan mode: nothing sent, no card.
	a, s, _ := pureJobApp(t, "ask")
	pureConfirmHook = func(string) bool { t.Error("Plan mode asked"); return true }
	id := startJob(t, a, s, "read x; echo got:$x; sleep 30")
	a.prefs.Composer.WorkMode = "plan"
	if res := a.pureRun(withDeclines(context.Background()), s, jobCall("1", "job_input", fmt.Sprintf(`{"id":%d,"text":"hello"}`, id))); res != "Not sent: Plan mode." {
		t.Fatalf("plan: %q", res)
	}
	a.prefs.Composer.WorkMode = "build"
	// A declined input holds the next command, and a declined command holds the next input.
	cards := 0
	pureConfirmHook = func(string) bool { cards++; return false }
	ctx := withDeclines(context.Background())
	if res := a.pureRun(ctx, s, jobCall("2", "job_input", fmt.Sprintf(`{"id":%d,"text":"rm -rf x"}`, id))); res != "Not sent: the user declined this input." {
		t.Fatalf("declined: %q", res)
	}
	if res := a.pureRun(ctx, s, shellCall("3", `{"command":"touch y"}`)); res != "Not run: the user declined input to a job earlier in this turn (rm -rf x). No card was shown for this one. Commands, code and file changes stay held until the user's next message; reading still runs: file_read, file_list and file_search." {
		t.Fatalf("held command: %q", res)
	}
	ctx = withDeclines(context.Background())
	a.pureRun(ctx, s, shellCall("4", `{"command":"touch y"}`))
	if res := a.pureRun(ctx, s, jobCall("5", "job_input", fmt.Sprintf(`{"id":%d,"text":"y"}`, id))); res != "Not sent: the user declined a command earlier in this turn (touch y). No card was shown for this one. Commands, code and file changes stay held until the user's next message; reading still runs: file_read, file_list and file_search." {
		t.Fatalf("held input: %q", res)
	}
	if cards != 2 {
		t.Fatalf("%d cards", cards)
	}
	// Input to a job that ended says so.
	ex := startJob(t, a, s, "sleep 1.2; exit 2")
	waitFor(5*time.Second, func() bool { v, _ := a.env.Jobs.View(ex, pureJobOwner(s)); return !v.Running })
	if res := a.pureRun(withDeclines(context.Background()), s, jobCall("6", "job_input", fmt.Sprintf(`{"id":%d,"text":"y"}`, ex))); res != fmt.Sprintf("Not sent: job %d exited with code 2.", ex) {
		t.Fatalf("ended: %q", res)
	}
}

// job_stop never asks (Plan mode included), stops the job with what it started, and says so as a fact.
func TestPureJobStop(t *testing.T) {
	a, s, _ := pureJobApp(t, "ask")
	pureConfirmHook = func(string) bool { t.Error("job_stop asked"); return false }
	a.prefs.Composer.WorkMode = "plan"
	id := startJob(t, a, s, "sleep 30")
	ctx := withDeclines(context.Background())
	if res := a.pureRun(ctx, s, jobCall("1", "job_stop", fmt.Sprintf(`{"id":%d}`, id))); res != fmt.Sprintf("Stopped job %d.", id) {
		t.Fatalf("stop: %q", res)
	}
	if res := a.pureRun(ctx, s, jobCall("2", "job_log", fmt.Sprintf(`{"id":%d}`, id))); res != fmt.Sprintf("Job %d was stopped. No output.", id) {
		t.Fatalf("log: %q", res)
	}
	if res := a.pureRun(ctx, s, jobCall("3", "job_stop", fmt.Sprintf(`{"id":%d}`, id))); res != fmt.Sprintf("Job %d had already been stopped.", id) {
		t.Fatalf("again: %q", res)
	}
	ex := startJob(t, a, s, "sleep 1.2")
	waitFor(5*time.Second, func() bool { v, _ := a.env.Jobs.View(ex, pureJobOwner(s)); return !v.Running })
	if res := a.pureRun(ctx, s, jobCall("4", "job_stop", fmt.Sprintf(`{"id":%d}`, ex))); res != fmt.Sprintf("Job %d had already exited with code 0.", ex) {
		t.Fatalf("exited: %q", res)
	}
}

// An id this chat doesn't have (none at all, or another chat's job) is a fact, never a guess, for all three tools.
func TestPureJobUnknownID(t *testing.T) {
	a, s, _ := pureJobApp(t, "autopilot")
	ctx := withDeclines(context.Background())
	if res := a.pureRun(ctx, s, jobCall("0", "job_log", `{}`)); res != "No jobs in this chat." {
		t.Fatalf("none: %q", res)
	}
	other := &session{id: "other-chat"}
	oid := startJob(t, a, other, "sleep 30")
	for _, n := range []string{"job_log", "job_input", "job_stop"} {
		for _, id := range []int{999, oid} {
			res := a.pureRun(ctx, s, jobCall("1", n, fmt.Sprintf(`{"id":%d,"text":"x"}`, id)))
			if res != fmt.Sprintf("No job %d in this chat.", id) || !pureNotRun(res) {
				t.Fatalf("%s %d: %q", n, id, res)
			}
		}
	}
	if v, _ := a.env.Jobs.View(oid, ""); !v.Running {
		t.Fatal("another chat's job was stopped")
	}
	if res := a.pureRun(ctx, s, jobCall("2", "job_input", `{"text":"x"}`)); res != `Not run: the call had no job id. job_input takes {"id": 2, "text": "…"}.` {
		t.Fatalf("no id: %q", res)
	}
}

// Other agents' names and argument keys reach the right tool, with only our keys.
func TestPureJobAliases(t *testing.T) {
	sent := []string{"run_shell", "file_read", "file_list", "file_search", "file_write", "file_edit", "job_log", "job_input", "job_stop"}
	cases := []struct{ name, args, tool, want string }{
		{"get_output", `{"id":2}`, "job_log", `{"id":2}`},
		{"read_output", `{"job_id":"2","tail":10}`, "job_log", `{"id":2,"lines":10}`},
		{"check_job", `{"jobId":2}`, "job_log", `{"id":2}`},
		{"BashOutput", `{"bash_id":"shell_2"}`, "job_log", `{"id":2}`},
		{"job_log", `{"shell_id":"2","lines":5}`, "job_log", `{"id":2,"lines":5}`},
		{"KillShell", `{"shell_id":"shell_3"}`, "job_stop", `{"id":3}`},
		{"kill", `{"pid":3}`, "job_stop", `{"id":3}`},
		{"stop_job", `{"id":"job 3"}`, "job_stop", `{"id":3}`},
		{"send_input", `{"job_id":4,"input":"yes"}`, "job_input", `{"id":4,"text":"yes"}`},
		{"write_stdin", `{"id":4,"chars":"q\n"}`, "job_input", `{"id":4,"text":"q\n"}`},
		{"process_input", `{"bash_id":4,"data":"y"}`, "job_input", `{"id":4,"text":"y"}`},
		{"functions.job_stop", `5`, "job_stop", `{"id":5}`},
	}
	for _, c := range cases {
		out, _ := pureFixCalls([]llm.ToolCall{fileCall("x", c.name, c.args)}, sent...)
		if out[0].Function.Name != c.tool || out[0].Function.Arguments != c.want {
			t.Errorf("%s %s → %s %s, want %s %s", c.name, c.args, out[0].Function.Name, out[0].Function.Arguments, c.tool, c.want)
		}
	}
	// Without the job tools sent (0.34.0 set), bash_output isn't one of ours and run_in_background is dropped.
	out, _ := pureFixCalls([]llm.ToolCall{fileCall("x", "bash_output", `{"id":2}`), fileCall("y", "bash", `{"command":"ls","run_in_background":true}`)}, sent[:6]...)
	if out[0].Function.Name == "job_log" || out[1].Function.Arguments != `{"command":"ls"}` {
		t.Fatalf("off: %+v", out)
	}
	// A call written as text under another agent's name is recovered.
	names := pureTextNames(sent)
	for _, n := range []string{"bash_output", "kill_shell", "send_input"} {
		if !toolNamed(names, n) {
			t.Fatalf("text names lack %s: %v", n, names)
		}
	}
}

// pureJobsOn = false is the 0.34.0 candidate set exactly, run_shell's description included, and a server is refused
// as in 0.34.0. On, the three schemas are short and give no instruction.
func TestPureJobsOffIs034Set(t *testing.T) {
	names := func() string {
		var n []string
		for _, t := range pureJobSet() {
			n = append(n, t.Function.Name)
		}
		return strings.Join(n, ",")
	}
	if got := names(); got != "run_shell,file_read,file_list,file_search,file_write,file_edit,job_log,job_input,job_stop" {
		t.Fatalf("on: %s", got)
	}
	on, _ := json.Marshal(pureJobSet())
	old := pureJobsOn
	pureJobsOn = false
	defer func() { pureJobsOn = old }()
	if got := names(); got != "run_shell,file_read,file_list,file_search,file_write,file_edit" {
		t.Fatalf("off: %s", got)
	}
	offB, _ := json.Marshal(pureJobSet())
	w, _ := json.Marshal(pureWriteSet())
	if string(offB) != string(w) || pureJobSet()[0].Function.Description != pureShellTool().Function.Description {
		t.Fatal("off isn't the 0.34.0 set")
	}
	a, s, _ := pureToolApp(t, "autopilot")
	pureToolsHook = func() []llm.Tool { return pureJobSet() }
	if res := a.pureRun(withDeclines(context.Background()), s, shellCall("1", `{"command":"npm run dev"}`)); !strings.HasPrefix(res, "Not run: this looks like a server") {
		t.Fatalf("off server: %q", res)
	}
	if res := a.pureRun(withDeclines(context.Background()), s, jobCall("2", "job_log", `{"id":1}`)); !strings.Contains(res, "no tool called job_log") {
		t.Fatalf("off job_log: %q", res)
	}
	pureJobsOn = old
	jb, _ := json.Marshal(pureJobTools())
	// Unreleased (9 Dec 2026): job_log's wait and until add ~180 bytes.
	if len(jb) > 1100 || len(on)-len(w) > 1400 {
		t.Fatalf("job schemas are %d bytes (%d added)", len(jb), len(on)-len(w))
	}
	for _, tl := range append(pureJobTools(), pureShellJobTool()) {
		d := strings.ToLower(tl.Function.Description)
		for _, w := range []string{"never", "must", "always", "should", "use this", "prefer", "when to", "don't", "try"} {
			if strings.Contains(d, w) {
				t.Fatalf("%s description gives an instruction (%q): %q", tl.Function.Name, w, d)
			}
		}
	}
}

// The system line names the nine tools sent, one clause each, as facts, and names no one.
func TestPureSystemListsJobTools(t *testing.T) {
	a := testApp(t)
	a.newEnv()
	line := pureSystemWith(nil, time.Now(), pureToolsLine(a.pureTermFor(a.screen()), "run_shell", "file_read", "file_list", "file_search", "file_write", "file_edit", "job_log", "job_input", "job_stop"))[0].Content
	for _, want := range []string{
		"Nine tools are connected in this chat: run_shell, which runs a command",
		"returns its exit code and output, or the id of the job it keeps running as when it is a server or still runs after 60 seconds",
		"job_log, which returns a job's recent output and whether it is running or exited with its code",
		"job_input, which writes a line to a running job's stdin",
		"and job_stop, which stops a job this chat started",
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
	for _, b := range []string{"finn", "lackson", "owner", "developer", "openai", "anthropic", "claude", "gpt", "glm"} {
		if strings.Contains(low, b) {
			t.Fatalf("names %q: %q", b, line)
		}
	}
	// Sent without the job tools, the line is 0.34.0's.
	six := pureToolsLine(pureTerm{Shell: "bash", OS: "Linux"}, "run_shell", "file_read", "file_list", "file_search", "file_write", "file_edit")
	if strings.Contains(six, "job") || !strings.HasPrefix(six, "Six tools") {
		t.Fatalf("six: %q", six)
	}
}

// The loop guard and polling: job_log calls whose result moved since the earlier ones aren't repeats, so a turn can
// watch a busy job. Polling a job whose output hasn't moved counts like any repeat: the 3rd gets the "Same as" line
// and the 6th doesn't run.
func TestPureJobLoopGuardPolling(t *testing.T) {
	poll := func(t *testing.T, cmd string, gap time.Duration) ([]string, []string) {
		a, s, tp := pureJobApp(t, "autopilot")
		id := startJob(t, a, s, cmd)
		var mu sync.Mutex
		var results []string
		n := 0
		completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
			n++
			if last := msgs[len(msgs)-1]; last.Role == "tool" {
				mu.Lock()
				results = append(results, last.Content)
				mu.Unlock()
			}
			if n <= 6 {
				time.Sleep(gap)
				return &llm.Result{ToolCalls: []llm.ToolCall{jobCall(fmt.Sprint("p", n), "BashOutput", fmt.Sprintf(`{"bash_id":"%d"}`, id))}, Finish: "tool_calls"}, nil
			}
			o.OnText("Watched it.")
			return &llm.Result{Text: "Watched it.", Finish: "stop"}, nil
		}
		s.hist = append(s.hist, llm.Message{Role: "user", Content: "watch the job"})
		a.run(context.Background(), s)
		var guards []string
		for _, e := range tp.evs {
			if strings.HasPrefix(e, "loopguard") {
				guards = append(guards, e)
			}
		}
		return results, guards
	}
	t.Run("busy job", func(t *testing.T) {
		res, guards := poll(t, "i=0; while true; do i=$((i+1)); echo tick$i; sleep 0.1; done", 300*time.Millisecond)
		if len(res) != 6 || len(guards) != 0 {
			t.Fatalf("results %q guards %v", res, guards)
		}
		for _, r := range res {
			if !strings.Contains(r, " is running (") || strings.Contains(r, "[Same as") {
				t.Fatalf("poll: %q", r)
			}
		}
	})
	t.Run("silent job", func(t *testing.T) {
		// Unreleased (the owner, 9 Dec 2026): a build piped through tail prints nothing until it ends. Polling it is no
		// longer held: from the 3rd poll each one first waits for the job to change (loopBackoff), then runs.
		oldUnit := loopBackoffUnit
		loopBackoffUnit = 150 * time.Millisecond
		defer func() { loopBackoffUnit = oldUnit }()
		res, guards := poll(t, "echo once; sleep 30", 0)
		if len(res) != 6 || len(guards) != 4 {
			t.Fatalf("results %q guards %v", res, guards)
		}
		for i, r := range res {
			if pureNotRun(r) || !strings.Contains(r, "Job 1 is running (") {
				t.Fatalf("poll %d: %q", i+1, r)
			}
		}
		if strings.Contains(res[1], "[Waited") || !strings.Contains(res[2], "[Same as 2 earlier calls this turn (identical).]\n[Waited 0s.]") {
			t.Fatalf("3rd poll: %q", res[2])
		}
		if strings.Contains(res[5], "last tool step") { // waiting on a running job isn't a stall
			t.Fatalf("6th poll wrapped the turn up: %q", res[5])
		}
	})
}

// Unreleased (the owner, 9 Dec 2026: "give Argus a tool to wait"): job_log's wait ends when the job exits or prints the
// until text; a sleep in run_shell waits in the app and ends when a job of this chat exits.
func TestPureJobWait(t *testing.T) {
	a, s, _ := pureJobApp(t, "autopilot")
	ctx := withDeclines(context.Background())
	id := startJob(t, a, s, "sleep 1.5; echo built; sleep 0.3")
	t0 := time.Now()
	res := a.pureRun(ctx, s, jobCall("w1", "job_log", fmt.Sprintf(`{"id":%d,"wait":20}`, id)))
	if time.Since(t0) > 8*time.Second || !strings.Contains(res, fmt.Sprintf("; job %d exited with code 0.", id)) || !strings.Contains(res, "built") {
		t.Fatalf("wait for exit: %q after %s", res, time.Since(t0))
	}
	id = startJob(t, a, s, "sleep 1.2; echo Listening on 4000; sleep 30")
	res = a.pureRun(ctx, s, jobCall("w2", "job_log", pureJobArgsFor(pureLogName, fmt.Sprintf(`{"bash_id":"%d","until":"Listening","timeout":"1m"}`, id))))
	if !strings.Contains(res, fmt.Sprintf(`job %d printed "Listening"`, id)) || !strings.Contains(res, "is running") {
		t.Fatalf("wait until: %q", res)
	}
	// A model's own name for a wait, with no id: it ends when one of this chat's running jobs exits.
	quick := startJob(t, a, s, "sleep 1.2; echo bye")
	if pureJobAliases["wait"] != pureLogName || pureJobAliases["sleep"] != pureLogName {
		t.Fatal("wait names")
	}
	res = a.pureRun(ctx, s, jobCall("w3", "job_log", pureJobArgsFor(pureLogName, `{"seconds":30}`)))
	if !strings.Contains(res, fmt.Sprintf("job %d exited with code 0", quick)) || !strings.Contains(res, "Jobs in this chat:") {
		t.Fatalf("wait for any: %q", res)
	}
	// sleep in run_shell, while a job runs: ends when it exits.
	startJob(t, a, s, "sleep 1.2")
	t0 = time.Now()
	res = a.pureRun(ctx, s, shellCall("s1", `{"command":"sleep 120"}`))
	if time.Since(t0) > 8*time.Second || !strings.HasPrefix(res, "Slept ") || !strings.Contains(res, " of 2m0s; job ") {
		t.Fatalf("sleep with a job: %q after %s", res, time.Since(t0))
	}
	a.env.Jobs.StopAll()
	waitFor(5*time.Second, func() bool { return !a.pureRunningJobs(s, 0) })
	if res := a.pureRun(ctx, s, shellCall("s2", `{"command":"sleep 0.3"}`)); res != "Slept 0s." {
		t.Fatalf("plain sleep: %q", res)
	}
	for cmd, want := range map[string]time.Duration{"sleep 30": 30 * time.Second, "Start-Sleep -Seconds 5": 5 * time.Second,
		"timeout /t 10 /nobreak > nul": 10 * time.Second, "sleep 2m": 2 * time.Minute, "sleep 99999": pureJobMaxWait} {
		if d, ok := pureSleepFor(cmd); !ok || d != want {
			t.Fatalf("%q: %v %v", cmd, d, ok)
		}
	}
	for _, cmd := range []string{"sleep 5 && cargo build", "sleep", "echo sleep 5", "sleep $N"} {
		if _, ok := pureSleepFor(cmd); ok {
			t.Fatalf("%q read as a sleep", cmd)
		}
	}
}

// Unreleased: a held call isn't remembered as a result, so it doesn't make the next similar calls look stuck.
func TestLoopGuardHeldIsNotAResult(t *testing.T) {
	g := &loopGuard{}
	for i := 0; i < 5; i++ {
		g.see("run_shell", `{"command":"ls target"}`)
		g.done("same")
	}
	n, _ := g.see("run_shell", `{"command":"ls target"}`)
	if g.loopVerdictFor(n) != "block" {
		t.Fatal("6th identical not held")
	}
	g.skip()
	if n, _ := g.see("run_shell", `{"command":"ls target"}`); n != 5 {
		t.Fatalf("a held call counted: %d", n)
	}
}

// Unreleased: commands that change files from the shell (so the checks after them aren't repeats).
func TestPureShellEdits(t *testing.T) {
	for _, c := range []string{"sed -i 's/a/b/' x.rs", "perl -pi -e 's/a/b/' f", "patch -p1 < fix.diff", "git checkout -- src", "npm install left-pad",
		"pip install requests", "cargo fmt", "echo hi > out.txt", "cat a >> b.log", "go mod tidy", "prettier --write src", "Set-Content a.txt hi", "rm -rf target/debug/incremental"} {
		if !pureShellEdits(c) {
			t.Errorf("%q not an edit", c)
		}
	}
	for _, c := range []string{"cargo build 2>&1 | tail -20", "ps aux | grep rustc", "ls target/debug/deps", "go test ./... > /dev/null", "cat file.txt", "git status", "npm run build", "curl -s localhost:3000/health", "tail -n 50 build.log"} {
		if pureShellEdits(c) {
			t.Errorf("%q read as an edit", c)
		}
	}
	if loopBackoff(2) != 0 || loopBackoff(3) != loopBackoffUnit || loopBackoff(5) != 4*loopBackoffUnit || loopBackoff(30) != 12*loopBackoffUnit {
		t.Fatal("backoff steps")
	}
}

// Unreleased (the owner's screenshot, 9 Dec 2026): with a silent build running, the model checked it from the shell
// eight times ("ps aux | grep rustc"); from the 7th every check was "Not run". Now each repeat waits for the job to
// change first and runs, and the turn isn't wrapped up as stalled.
func TestPureJobShellChecksBackOff(t *testing.T) {
	oldUnit := loopBackoffUnit
	loopBackoffUnit = 100 * time.Millisecond
	defer func() { loopBackoffUnit = oldUnit }()
	a, s, tp := pureJobApp(t, "autopilot")
	startJob(t, a, s, "echo compiling; sleep 30")
	var calls []llm.ToolCall
	for i := 0; i < 8; i++ {
		calls = append(calls, shellCall(fmt.Sprintf("c%d", i+1), `{"command":"echo still building"}`))
	}
	res, guards := loopGuardTurn(t, a, s, tp, calls)
	if len(res) != 8 {
		t.Fatalf("results: %q", res)
	}
	for i, r := range res {
		if pureNotRun(r) || strings.Contains(r, "last tool step") {
			t.Fatalf("check %d: %q", i+1, r)
		}
	}
	if !strings.Contains(res[7], "[Waited ") || len(guards) != 6 || guards[5]["ran"] != true {
		t.Fatalf("8th: %q events %v", res[7], guards)
	}
	// With no job running, the same command is held at the 6th as before.
	a.env.Jobs.StopAll()
	waitFor(5*time.Second, func() bool { return !a.pureRunningJobs(s, 0) })
	res, _ = loopGuardTurn(t, a, s, tp, calls[:6])
	if !strings.HasPrefix(res[5], "Not run: this call matches 5 earlier calls this turn.") {
		t.Fatalf("no job: %q", res[5])
	}
}
