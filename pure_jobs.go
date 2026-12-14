package main

// 0.35.0 candidate, Stage 4 (docs/PURE-MODELS.md): long jobs come back to the pure chat. Three tools beside the
// Stage 3 set: job_log, job_input and job_stop. They act on the same job list as the old loop's handlers
// (internal/tools/shell.go, Env.Jobs), so a pure chat's jobs show in the Overview's Background Tasks and on the Jobs
// page, and stop when the app quits. Each chat sees only the jobs it started (owner "chat:<id>").
//
// run_shell with jobs on: a server-like command (tools.LooksLikeServer, the old loop's own test) starts as a job and
// the turn gets its id and first output after it prints its address or 15 seconds. Any other command that is still
// running after pureShellTimeout keeps running as a job instead of being killed (tools.Jobs.RunOrKeep). Either way
// the result is a fact: "Job 2 started: …".
//
// What asks first:
//
//	job_log:    never asks (it reads), every mode, Plan included.
//	job_input:  input can do anything, so it asks like a command: Ask and Auto show a card, Full access sends,
//	            Plan answers "Not sent: Plan mode." One no holds for the rest of the turn, across commands, writes and
//	            input (turnDeclines).
//	job_stop:   never asks: it only ends a job this chat started, and changes nothing else. Plan included.

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// pureJobsOn switches Stage 4 on. Off, a pure turn sends the 0.34.0 candidate set and run_shell is 0.34.0's.
var pureJobsOn = true

const (
	pureLogName   = "job_log"
	pureInputName = "job_input"
	pureStopName  = "job_stop"

	pureJobLines    = 40                      // lines job_log returns when the call names none
	pureJobMaxLines = 500                     // the most job_log returns
	pureServerWait  = 15 * time.Second        // a server's wait for its address (the old loop's)
	pureBgWait      = 2 * time.Second         // an explicit background=true's wait for first output (the old loop's)
	pureInputWait   = 1500 * time.Millisecond // output collected after job_input (the old handler's)
	pureStopWait    = 3 * time.Second         // how long job_stop waits for the job to end
	pureJobMaxWait  = 10 * time.Minute        // Unreleased: the longest one job_log wait or sleep waits
)

// pureJobAfter is how long a command runs in the foreground before it keeps running as a job (run_shell's own
// timeout; a variable so tests can wait less).
var pureJobAfter = time.Duration(pureShellTimeout) * time.Second

// pureJobNames are the Stage 4 tools in the order they are sent.
var pureJobNames = []string{pureLogName, pureInputName, pureStopName}

func isPureJob(name string) bool {
	return name == pureLogName || name == pureInputName || name == pureStopName
}

// pureJobTools are the three schemas. Descriptions say what each does and returns, nothing about when to use it.
func pureJobTools() []llm.Tool {
	return []llm.Tool{
		pureTool(pureLogName, "A job's recent output and whether it is running or exited, with its exit code. No id: this chat's jobs. Waits first for wait seconds, ending early on exit or until.",
			map[string]any{"id": num("Job id"), "lines": num("Lines, default " + strconv.Itoa(pureJobLines)), "wait": num("Seconds, max 600"), "until": str("Text in new output")}),
		pureTool(pureInputName, "Write text and a newline to a running job's stdin. Returns the output that follows.",
			map[string]any{"id": num("Job id"), "text": str("What to write")}, "id", "text"),
		pureTool(pureStopName, "Stop a job this chat started, with its child processes.",
			map[string]any{"id": num("Job id")}, "id"),
	}
}

// pureShellJobTool is run_shell as Stage 4 sends it: the same tool, and its description says what happens to a
// command that keeps running.
func pureShellJobTool() llm.Tool {
	t := pureShellTool()
	t.Function.Description = "Run a command in the terminal on this computer and get back its exit code and output. The working folder stays the same between calls (cd sticks). A server, or a command still running after " + fmt.Sprint(pureShellTimeout) + " seconds, keeps running as a job; the result then gives its job id and output so far."
	return t
}

// ---------------- names and arguments ----------------

// pureJobAliases are the names other agents use for the three tools (normalised: lower case, letters and digits).
var pureJobAliases = map[string]string{
	"getoutput": pureLogName, "readoutput": pureLogName, "checkjob": pureLogName, "bashoutput": pureLogName,
	"joblog": pureLogName, "joboutput": pureLogName, "getjoboutput": pureLogName, "shelloutput": pureLogName,
	"getjob": pureLogName, "jobstatus": pureLogName, "listjobs": pureLogName, "jobs": pureLogName, "readjob": pureLogName,
	"killshell": pureStopName, "kill": pureStopName, "stopjob": pureStopName, "jobstop": pureStopName, "killjob": pureStopName,
	"killbash": pureStopName, "killprocess": pureStopName, "stopprocess": pureStopName, "terminate": pureStopName,
	"sendinput": pureInputName, "writestdin": pureInputName, "processinput": pureInputName, "jobinput": pureInputName,
	"stdin": pureInputName, "sendtojob": pureInputName, "writeinput": pureInputName, "typeinput": pureInputName,
	// Unreleased (the owner, 9 Dec 2026: "give Argus a tool to wait"): the names models give a wait are job_log's wait.
	"wait": pureLogName, "waitjob": pureLogName, "jobwait": pureLogName, "waitforjob": pureLogName, "await": pureLogName,
	"sleep": pureLogName, "waitfor": pureLogName, "waitjobs": pureLogName, "awaitjob": pureLogName,
}

var (
	jobIDKeys   = []string{"id", "job_id", "jobId", "jobid", "shell_id", "shellId", "bash_id", "bashId", "pid", "job", "process_id", "task_id"}
	jobLineKeys = []string{"lines", "n", "tail", "last", "limit", "count", "max_lines", "num_lines"}
	jobTextKeys = []string{"text", "input", "data", "chars", "keys", "stdin", "line", "content", "message", "command"}
	jobWaitKeys = []string{"wait", "wait_s", "wait_seconds", "seconds", "secs", "timeout", "timeout_s", "duration", "block_s", "sleep"}
	jobTillKeys = []string{"until", "wait_for", "pattern", "match", "expect", "contains"}
)

var firstDigits = regexp.MustCompile(`\d+`)

// jobID reads a job id however a model wrote it: 2, "2", "job 2", "shell_2", "bash_2".
func jobID(m map[string]any) (int, bool) {
	for _, k := range jobIDKeys {
		switch v := m[k].(type) {
		case float64:
			return int(v), true
		case string:
			if d := firstDigits.FindString(v); d != "" {
				n, err := strconv.Atoi(d)
				return n, err == nil
			}
		}
	}
	return 0, false
}

// pureJobArgsFor rewrites the arguments a model sent into {"id","lines"}, {"id","text"} or {"id"}. Missing fields stay
// missing, so the run can say which one it was.
func pureJobArgsFor(tool, raw string) string {
	m := map[string]any{}
	raw = strings.TrimSpace(raw)
	if raw != "" && json.Unmarshal([]byte(raw), &m) != nil {
		if p, ok := llm.ParseArgs(raw); ok {
			m = p
		} else if d := firstDigits.FindString(raw); d != "" { // a bare id: 2 or "2"
			n, _ := strconv.Atoi(d)
			m = map[string]any{"id": float64(n)}
		}
	}
	out := map[string]any{}
	if id, ok := jobID(m); ok {
		out["id"] = id
	}
	switch tool {
	case pureLogName:
		if n, ok := firstInt(m, jobLineKeys); ok && n > 0 {
			out["lines"] = n
		}
		if w := jobWaitSecs(m); w > 0 {
			out["wait"] = w
		}
		if t, ok := rawStr(m, jobTillKeys); ok && strings.TrimSpace(t) != "" {
			out["until"] = t
		}
	case pureInputName:
		if t, ok := rawStr(m, jobTextKeys); ok {
			out["text"] = t
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// pureShellBackground is true when a run_shell call asked to run in the background, as some agents' shells take it.
func pureShellBackground(raw string) bool {
	m := map[string]any{}
	if json.Unmarshal([]byte(strings.TrimSpace(raw)), &m) != nil {
		return false
	}
	for _, k := range []string{"background", "run_in_background", "is_background", "runInBackground", "bg"} {
		switch v := m[k].(type) {
		case bool:
			if v {
				return true
			}
		case string:
			if v == "true" || v == "yes" || v == "1" {
				return true
			}
		}
	}
	return false
}

// ---------------- what a job reads as ----------------

func pureJobOwner(s *session) string { return "chat:" + s.id }

// jobDur is a duration as the results write it: "3s", "4m12s", "1h2m0s".
func jobDur(d time.Duration) string {
	if d < time.Second {
		return "0s"
	}
	return d.Round(time.Second).String()
}

// jobCmd is a job's command in one short line.
func jobCmd(c string) string {
	c = strings.TrimSpace(c)
	if i := strings.IndexAny(c, "\r\n"); i >= 0 {
		c = strings.TrimSpace(c[:i]) + " …"
	}
	if len(c) > 120 {
		c = c[:120] + "…"
	}
	return c
}

// jobState is "is running (4m12s)", "exited with code 1" or "was stopped".
func jobState(v tools.JobView) string {
	switch {
	case v.Running:
		return "is running (" + jobDur(time.Since(v.Started)) + ")"
	case v.Stopped:
		return "was stopped"
	}
	return "exited with code " + strconv.Itoa(v.Code)
}

// jobTail is the last n lines of a job's output, and how many there are.
func jobTail(out string, n int) (string, int) {
	out = strings.TrimRight(out, "\r\n ")
	if strings.TrimSpace(out) == "" {
		return "", 0
	}
	lines := strings.Split(out, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n"), len(lines)
}

// jobLines is "Last 40 lines:\n…" (or "No output yet." / "No output.").
func jobLines(v tools.JobView, n int) string {
	t, k := jobTail(v.Output, n)
	if k == 0 {
		if v.Running {
			return "No output yet."
		}
		return "No output."
	}
	head := fmt.Sprintf("Last %d line%s:\n", k, plural(k))
	if k == 1 {
		head = "Last line:\n"
	}
	return head + t
}

// pureJobStarted is run_shell's result for a command that keeps running as a job.
func pureJobStarted(v tools.JobView, server bool) string {
	var b strings.Builder
	if server || !v.Running {
		fmt.Fprintf(&b, "Job %d started: %s. It %s", v.ID, jobCmd(v.Cmd), jobState(v))
	} else {
		secs := int(pureJobAfter.Round(time.Second).Seconds())
		fmt.Fprintf(&b, "Job %d started: %s was still running after %d second%s, so it keeps running", v.ID, jobCmd(v.Cmd), secs, plural(secs))
	}
	if u := v.URL(); u != "" && v.Running {
		b.WriteString(" and serves on " + u)
	}
	b.WriteString(". ")
	t, k := jobTail(v.Output, pureJobLines)
	switch {
	case k == 0:
		b.WriteString("No output yet.")
	case server:
		b.WriteString("First output:\n" + t)
	default:
		b.WriteString("Output so far:\n" + t)
	}
	return capOutput(b.String(), pureOutCap)
}

// pureJobFingerprint is what a job_log call would read, without the clock: each job's state and output. The loop guard
// counts two job_log calls as the same only when this is unchanged between them (loopguard.go).
func (a *App) pureJobFingerprint(s *session, args string) string {
	e := a.tenv(s)
	if e == nil || e.Jobs == nil {
		return ""
	}
	m := map[string]any{}
	_ = json.Unmarshal([]byte(args), &m)
	var vs []tools.JobView
	if id, ok := jobID(m); ok && id > 0 {
		if v, ok := e.Jobs.View(id, pureJobOwner(s)); ok {
			vs = append(vs, v)
		}
	} else {
		vs = e.Jobs.Views(pureJobOwner(s))
	}
	h := fnv.New64a()
	for _, v := range vs {
		fmt.Fprintf(h, "%d|%v|%v|%d|%d|", v.ID, v.Running, v.Stopped, v.Code, len(v.Output))
		h.Write([]byte(v.Output))
	}
	return strconv.FormatUint(h.Sum64(), 16)
}

// ---------------- waiting (Unreleased) ----------------
//
// The owner, 9 Dec 2026 (a Rust build piped through tail: job_log said the same thing 14 times, the loop guard held
// the rest, and the model fell back to `ps` until that was held too): "give Argus a tool to wait … we don't want to
// eliminate [the guard], just make it smarter". Three ways to wait, none of them a loop:
//
//   - job_log {"id": 1, "wait": 120, "until": "Finished"}: waits up to wait seconds, ending early when the job exits or
//     until shows up in output it prints from now on. No id: ends when any of this chat's running jobs exits.
//   - run_shell {"command": "sleep 60"} (and Start-Sleep, timeout /t): waits in the app instead of the shell, ending
//     early when one of this chat's jobs exits, up to pureJobMaxWait. It asks nothing: it changes nothing.
//   - the loop guard's back-off (pure.go): a poll that would be a repeat while a job is still running waits for the
//     job to change first (loopBackoff) and then runs, instead of being held.

// jobWaitSecs reads a wait in seconds however a model wrote it: 30, "30", "30s", "2m", true (= the longest).
func jobWaitSecs(m map[string]any) int {
	for _, k := range jobWaitKeys {
		switch v := m[k].(type) {
		case float64:
			if v > 0 {
				return min(int(math.Ceil(v)), int(pureJobMaxWait/time.Second))
			}
		case bool:
			if v {
				return int(pureJobMaxWait / time.Second)
			}
		case string:
			if d, ok := parseWaitDur(v); ok && d > 0 {
				return min(int(math.Ceil(d.Seconds())), int(pureJobMaxWait/time.Second))
			}
		}
	}
	return 0
}

var waitDurRe = regexp.MustCompile(`^\s*(\d+(?:\.\d+)?)\s*(ms|s|sec|secs|seconds?|m|min|mins|minutes?|h)?\s*$`)

// parseWaitDur is "30", "30s", "1.5m", "2 minutes" as a duration.
func parseWaitDur(s string) (time.Duration, bool) {
	m := waitDurRe.FindStringSubmatch(strings.ToLower(s))
	if m == nil {
		return 0, false
	}
	f, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, false
	}
	switch u := m[2]; {
	case u == "ms":
		return time.Duration(f * float64(time.Millisecond)), true
	case strings.HasPrefix(u, "m"):
		return time.Duration(f * float64(time.Minute)), true
	case u == "h":
		return time.Duration(f * float64(time.Hour)), true
	}
	return time.Duration(f * float64(time.Second)), true
}

// sleepCmdRe is a command that only waits: sleep 30, sleep 2m, Start-Sleep -Seconds 30, Start-Sleep 30, timeout /t 30.
var sleepCmdRe = regexp.MustCompile(`(?i)^\s*(?:sleep|start-sleep(?:\s+-s(?:econds)?)?|timeout(?:\.exe)?\s+/t)\s+(\d+(?:\.\d+)?[smh]?)(?:\s+/nobreak)?(?:\s*>\s*nul)?\s*;?\s*$`)

// pureSleepFor is how long a run_shell command that only waits asks to wait (ok false for any other command).
func pureSleepFor(cmd string) (time.Duration, bool) {
	m := sleepCmdRe.FindStringSubmatch(cmd)
	if m == nil {
		return 0, false
	}
	d, ok := parseWaitDur(m[1])
	return min(d, pureJobMaxWait), ok
}

// jobChange is why a wait ended: "" when it ran its full time.
type jobWaitEnd struct {
	waited time.Duration
	why    string // "job 1 exited with code 0", "job 1 printed \"Finished\"", "job 1 printed new output", "" (the full time)
	exited int    // the job whose end ended the wait (0 = none): job_log then returns its whole output
}

// pureJobWait waits up to d on this chat's job id (0: any of its running jobs). It ends early when a watched job exits,
// when until (if set) shows up in output printed after the wait began, when anyOutput is set and a watched job prints
// anything new, or when ctx ends. Jobs that weren't running when it began aren't watched.
func (a *App) pureJobWait(ctx context.Context, s *session, id int, d time.Duration, until string, anyOutput bool) jobWaitEnd {
	start := time.Now()
	env := a.tenv(s)
	if env == nil || env.Jobs == nil || d <= 0 {
		return jobWaitEnd{}
	}
	owner := pureJobOwner(s)
	watch := map[int]int{} // job id → output length when the wait began
	for _, v := range env.Jobs.Views(owner) {
		if v.Running && (id <= 0 || v.ID == id) {
			watch[v.ID] = len(v.Output)
		}
	}
	if len(watch) == 0 {
		return jobWaitEnd{}
	}
	if env.Status != nil {
		env.Status(fmt.Sprintf("Waiting up to %s for a background job", jobDur(d)))
	}
	// Woken by the jobs themselves (tools.JobsChanged: any new output or an exit), so the wait ends the moment a job
	// exits or prints what it waits for; the ticker is only a safety net.
	t := time.NewTicker(time.Second)
	defer t.Stop()
	end := time.NewTimer(d)
	defer end.Stop()
	nudge := tools.Nudged(ctx) // Unreleased (steer.go): a new message from the user ends the wait
	for {
		changed := tools.JobsChanged() // taken before the look, so what happens after it still wakes the wait
		for jid, from := range watch {
			v, ok := env.Jobs.View(jid, owner)
			if !ok {
				continue
			}
			if !v.Running {
				return jobWaitEnd{waited: time.Since(start), why: fmt.Sprintf("job %d %s", v.ID, jobState(v)), exited: v.ID}
			}
			fresh := ""
			if from < len(v.Output) {
				fresh = v.Output[from:] // a log that shrank (its cwd marker taken off, or trimmed) has nothing new to say
			}
			if until != "" && strings.Contains(fresh, until) {
				return jobWaitEnd{waited: time.Since(start), why: fmt.Sprintf("job %d printed %q", v.ID, until)}
			}
			if anyOutput && strings.TrimSpace(fresh) != "" {
				return jobWaitEnd{waited: time.Since(start), why: fmt.Sprintf("job %d printed new output", v.ID)}
			}
		}
		select {
		case <-ctx.Done():
			return jobWaitEnd{waited: time.Since(start), why: "the turn was stopped"}
		case <-nudge:
			return jobWaitEnd{waited: time.Since(start), why: steerWhy}
		case <-end.C:
			return jobWaitEnd{waited: time.Since(start)}
		case <-changed:
		case <-t.C:
		}
	}
}

// waitedLine is the fact a wait adds to a result: "Waited 42s; job 1 exited with code 0." / "Waited 2m0s."
func (w jobWaitEnd) line() string {
	if w.waited <= 0 {
		return ""
	}
	if w.why == "" {
		return "Waited " + jobDur(w.waited) + "."
	}
	return "Waited " + jobDur(w.waited) + "; " + w.why + "."
}

// pureRunningJobs reports whether this chat has a running job (id 0: any; otherwise that job).
func (a *App) pureRunningJobs(s *session, id int) bool {
	env := a.tenv(s)
	if env == nil || env.Jobs == nil {
		return false
	}
	for _, v := range env.Jobs.Views(pureJobOwner(s)) {
		if v.Running && (id <= 0 || v.ID == id) {
			return true
		}
	}
	return false
}

// pureJobsShape is this chat's jobs as the loop guard's state for run_shell: each job's id and whether it runs. A
// command after a job started, stopped or exited (curl the dev server after restarting it) isn't a repeat of the
// ones before.
func (a *App) pureJobsShape(s *session) string {
	env := a.tenv(s)
	if env == nil || env.Jobs == nil {
		return ""
	}
	var b strings.Builder
	for _, v := range env.Jobs.Views(pureJobOwner(s)) {
		fmt.Fprintf(&b, "%d:%v,", v.ID, v.Running)
	}
	return b.String()
}

// pureSleepRun is run_shell for a command that only waits: the wait happens in the app, ends early when one of this
// chat's jobs exits, and is never longer than pureJobMaxWait.
func (a *App) pureSleepRun(ctx context.Context, s *session, d time.Duration) string {
	if a.pureRunningJobs(s, 0) {
		w := a.pureJobWait(ctx, s, 0, d, "", false)
		if w.why == "" {
			return "Slept " + jobDur(w.waited) + "."
		}
		return "Slept " + jobDur(w.waited) + " of " + jobDur(d) + "; " + w.why + "."
	}
	start := time.Now()
	select {
	case <-ctx.Done():
		return "Slept " + jobDur(time.Since(start)) + " of " + jobDur(d) + "; the turn was stopped."
	case <-tools.Nudged(ctx):
		return "Slept " + jobDur(time.Since(start)) + " of " + jobDur(d) + "; " + steerWhy + "."
	case <-time.After(d):
	}
	return "Slept " + jobDur(d) + "."
}

// ---------------- running a call ----------------

// pureJobsSent is true when this turn sent the job tools (run_shell then keeps long commands as jobs).
func pureJobsSent(sent []llm.Tool) bool { return toolSent(sent, pureLogName) }

// pureShellJob runs an approved command with jobs on: in the foreground for up to pureShellTimeout, and as a job after
// that, or as a job from the start for a server (or a call that asked for the background).
func (a *App) pureShellJob(ctx context.Context, s *session, env *tools.Env, cmd string, bg bool) string {
	server := tools.LooksLikeServer(cmd) || bg
	wait := pureJobAfter
	var until func(string) bool
	if server {
		wait = pureServerWait
		if bg && !tools.LooksLikeServer(cmd) {
			wait = pureBgWait
		}
		until = func(out string) bool { return tools.ServerURL(out) != "" }
	}
	if env.Status != nil {
		env.Status("Running: " + jobCmd(cmd))
	}
	out, id := env.Jobs.RunOrKeep(ctx, env.Shell, cmd, pureJobOwner(s), wait, until)
	if id == 0 {
		return capOutput(out, pureOutCap)
	}
	v, _ := env.Jobs.View(id, pureJobOwner(s))
	emit(a.ctx, "jobs_changed", map[string]any{"id": id})
	return capOutput(pureJobStarted(v, server)+a.signInLine(s, v), pureOutCap)
}

// pureJobRun answers one job_log, job_input or job_stop call. Every answer is a fact.
func (a *App) pureJobRun(ctx context.Context, s *session, c llm.ToolCall) string {
	name := c.Function.Name
	m := map[string]any{}
	_ = json.Unmarshal([]byte(c.Function.Arguments), &m)
	env := a.tenv(s)
	if env == nil || env.Jobs == nil {
		return "No jobs in this chat."
	}
	owner := pureJobOwner(s)
	id, hasID := jobID(m)
	waited := ""
	if name == pureLogName {
		until, _ := m["until"].(string)
		w := jobWaitSecs(m)
		if w == 0 && until != "" {
			w = int(pureJobMaxWait / time.Second / 2) // until alone: wait for it, up to 5 minutes
		}
		if w > 0 {
			we := a.pureJobWait(ctx, s, max(id, 0), time.Duration(w)*time.Second, until, false)
			waited = we.line()
			if waited != "" {
				waited += " "
			}
		}
	}
	if name == pureLogName && (!hasID || id <= 0) {
		vs := env.Jobs.Views(owner)
		if len(vs) == 0 {
			return "No jobs in this chat."
		}
		var b strings.Builder
		b.WriteString(waited + "Jobs in this chat:")
		for _, v := range vs {
			fmt.Fprintf(&b, "\nJob %d %s: %s", v.ID, jobState(v), jobCmd(v.Cmd))
		}
		return b.String()
	}
	if !hasID || id <= 0 {
		shape := `{"id": 2}`
		if name == pureInputName {
			shape = `{"id": 2, "text": "…"}`
		}
		return "Not run: the call had no job id. " + name + " takes " + shape + "."
	}
	v, ok := env.Jobs.View(id, owner)
	if !ok {
		return fmt.Sprintf("No job %d in this chat.", id)
	}
	switch name {
	case pureLogName:
		n := pureJobLines
		l, named := firstInt(m, []string{"lines"})
		if named && l > 0 {
			n = min(l, pureJobMaxLines)
		}
		v, _ = env.Jobs.View(id, owner) // after a wait, the job as it is now
		if !v.Running && !(named && l > 0) {
			// Finn, 2026-12-14: a job that ended is read whole, not its last 40 lines: what a command printed up to its
			// exit is its result (capOutput still keeps the end of a very long one, and says what it cut).
			n = pureJobMaxLines
		}
		head := fmt.Sprintf("Job %d %s", v.ID, jobState(v))
		if u := v.URL(); u != "" && v.Running {
			head += " and serves on " + u
		}
		if !v.Running && !v.Stopped {
			a.jobSeen(s, v.ID) // this turn read how it ended: no report about it later (job_result.go)
		}
		return capOutput(waited+head+". "+jobLines(v, n)+a.signInLine(s, v), pureOutCap)
	case pureStopName:
		if !v.Running {
			if v.Stopped {
				return fmt.Sprintf("Job %d had already been stopped.", v.ID)
			}
			return fmt.Sprintf("Job %d had already exited with code %d.", v.ID, v.Code)
		}
		stopped, _ := env.Jobs.StopWait(id, owner, pureStopWait)
		emit(a.ctx, "jobs_changed", map[string]any{"id": id})
		if !stopped {
			v, _ = env.Jobs.View(id, owner)
			return fmt.Sprintf("Job %d had already exited with code %d.", v.ID, v.Code)
		}
		return fmt.Sprintf("Stopped job %d.", v.ID)
	}
	// job_input
	text, hasText := m["text"].(string)
	if !hasText {
		return "Not sent: the call had no text. " + pureInputName + " takes {\"id\": 2, \"text\": \"…\"}."
	}
	if a.workMode() == "plan" {
		return "Not sent: Plan mode."
	}
	if !v.Running {
		if v.Stopped {
			return fmt.Sprintf("Not sent: job %d was stopped.", v.ID)
		}
		return fmt.Sprintf("Not sent: job %d exited with code %d.", v.ID, v.Code)
	}
	if a.approval() != "autopilot" {
		d := turnDeclines(ctx)
		if d != nil && d.declined != "" {
			return d.heldLine("Not sent:")
		}
		title := fmt.Sprintf("Send this to job %d?", v.ID)
		extra := map[string]any{"kind": "input", "job": v.ID, "job_cmd": jobCmd(v.Cmd)}
		if a.pureChoiceWith(ctx, title, text, "", "", extra) == 0 {
			if ctx.Err() != nil {
				return "Not run: the turn was stopped."
			}
			if d != nil {
				d.declined, d.what = jobCmd(text), "input to a job"
			}
			return "Not sent: the user declined this input."
		}
	}
	before := len(v.Output)
	if err := env.Jobs.Input(id, owner, text); err != nil {
		v, _ = env.Jobs.View(id, owner)
		if !v.Running {
			return fmt.Sprintf("Not sent: job %d exited with code %d.", v.ID, v.Code)
		}
		return "Not sent: " + err.Error() + "."
	}
	for end := time.Now().Add(pureInputWait); time.Now().Before(end) && ctx.Err() == nil; time.Sleep(100 * time.Millisecond) {
		if w, _ := env.Jobs.View(id, owner); !w.Running {
			break
		}
	}
	v, _ = env.Jobs.View(id, owner)
	k := lineCount(strings.TrimSuffix(text, "\n") + "\n")
	res := fmt.Sprintf("Sent %d line%s to job %d.", k, plural(k), v.ID)
	if !v.Running {
		res += fmt.Sprintf(" Job %d then %s.", v.ID, jobState(v))
	}
	newOut := ""
	if before <= len(v.Output) {
		newOut = strings.TrimSpace(v.Output[before:])
	} else {
		newOut = strings.TrimSpace(v.Output) // the kept log was trimmed meanwhile
	}
	if newOut == "" {
		return res + fmt.Sprintf(" No new output within %.1fs.", pureInputWait.Seconds())
	}
	t, _ := jobTail(newOut, pureJobLines)
	return capOutput(res+" Output since:\n"+t, pureOutCap)
}

// signInLine opens a running job's sign-in page in Argus's browser (signin_link.go) and says so; "" otherwise.
func (a *App) signInLine(s *session, v tools.JobView) string {
	if !v.Running {
		return ""
	}
	if u := a.openSignIn(pureJobOwner(s), v.ID, v.Output); u != "" {
		return "\nIts sign-in page is open in " + brand.NAME + "'s browser beside the chat: " + u
	}
	return ""
}
