package tools

import (
	"bytes"
	"context"
	"fmt"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Shell runs commands in the user's own shell and remembers the working
// directory between calls (cd sticks), like a real terminal session.
type Shell struct {
	mu  sync.Mutex
	cwd string
	// bareCd (chat turns, 5 Dec 2026): only a command that is just `cd DIR` moves the shell. Real-task eval,
	// Nemotron 3 Ultra: models write every command as if the shell were fresh ("cd calc && python -m unittest"), so
	// after the first one the second "cd calc && …" failed in calc/ and the model spent 2 to 4 more calls finding out
	// where it was.
	bareCd bool
	kind   string // bash, zsh, sh, fish, pwsh, powershell, cmd
	path   string
}

func NewShell(kind, path, cwd string) *Shell {
	// Agent commands use a POSIX shell or PowerShell; fish/cmd syntax differs too much.
	if path == "" && runtime.GOOS != "windows" { // 0.25.2: no shell detected (tests, odd setups)
		kind, path = "sh", "/bin/sh"
	}
	// On Windows no detected shell (tests, odd setups) or a POSIX path that can't exist there ("/bin/sh") left path
	// empty or unusable, and every command failed with "couldn't start the shell: exec: no command". Git Bash is used
	// when it is installed, else PowerShell.
	if runtime.GOOS == "windows" && (path == "" || strings.HasPrefix(path, "/")) {
		kind, path = windowsFallbackShell()
	}
	switch kind {
	case "fish", "tcsh", "csh", "nu", "xonsh":
		kind, path = "sh", "/bin/sh"
		if p, err := exec.LookPath("bash"); err == nil {
			kind, path = "bash", p
		}
	case "cmd":
		if p, err := exec.LookPath("powershell"); err == nil {
			kind, path = "powershell", p
		}
	}
	return &Shell{cwd: cwd, kind: kind, path: path}
}

func (s *Shell) Cwd() string { s.mu.Lock(); defer s.mu.Unlock(); return s.cwd }

// SetCwd moves the shell to dir when dir is a folder (a chat turn starts in the working folder).
func (s *Shell) SetCwd(dir string) {
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return
	}
	s.mu.Lock()
	s.cwd = dir
	s.mu.Unlock()
}

// SetBareCdOnly makes only a command that is just `cd DIR` (or pushd) move the shell; any other command runs where
// the shell is and leaves it there.
func (s *Shell) SetBareCdOnly(on bool) { s.mu.Lock(); s.bareCd = on; s.mu.Unlock() }

// Clone is a new shell of the same kind and settings starting in cwd (the
// current folder when cwd is ""). Each chat gets its own, so a cd in one chat
// never moves another chat's commands.
func (s *Shell) Clone(cwd string) *Shell {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cwd == "" {
		cwd = s.cwd
	}
	return &Shell{cwd: cwd, bareCd: s.bareCd, kind: s.kind, path: s.path}
}

var bareCdRe = regexp.MustCompile(`^\s*(?:cd|pushd|Set-Location|sl)(?:\s+[^;&|<>\n]*)?\s*$`)

func (s *Shell) Kind() string       { return s.kind }
func (s *Shell) IsPowerShell() bool { return s.kind == "pwsh" || s.kind == "powershell" }

const cwdMark = "__" + brand.UPPER + "_CWD__"

// command builds the process for cmd, printing the final cwd on the last line.
func (s *Shell) command(ctx context.Context, cmd string, track bool) *exec.Cmd {
	if s.IsPowerShell() {
		script := cmd
		if track {
			script = "$ErrorActionPreference='Continue'; " + cmd + "\n$__c = if ($LASTEXITCODE -ne $null) { $LASTEXITCODE } elseif ($?) { 0 } else { 1 }; Write-Output ''; Write-Output ('" + cwdMark + "' + (Get-Location).Path); exit $__c"
		}
		c := exec.CommandContext(ctx, s.path, "-NoProfile", "-NonInteractive", "-Command", script)
		c.Dir = s.Cwd()
		killTree(c)
		return c
	}
	script := cmd
	if track {
		pwd := "$(pwd)"
		if runtime.GOOS == "windows" { // Git Bash's pwd is /c/Users/…, which os.Stat can't find, so cd never stuck
			pwd = "$(pwd -W 2>/dev/null || pwd)"
		}
		script = cmd + "\n__c=$?; echo; echo \"" + cwdMark + pwd + "\"; exit $__c"
	}
	c := exec.CommandContext(ctx, s.path, "-c", script)
	c.Dir = s.Cwd()
	killTree(c)
	return c
}

var hints = []struct {
	re   *regexp.Regexp
	hint string
}{
	{regexp.MustCompile(`(?i)command not found|is not recognized as|not found$`), "the program isn't installed: use install_tool, or check the name"},
	{regexp.MustCompile(`(?i)permission denied|access is denied`), "permission problem: check the path, or the command may need admin/sudo (ask the user first)"},
	{regexp.MustCompile(`(?i)no such file or directory|cannot find path`), "wrong path: use file_list to see what's there"},
	{regexp.MustCompile(`(?i)ModuleNotFoundError|No module named`), "missing Python package: run_code with packages=[...] installs it"},
	{regexp.MustCompile(`(?i)Cannot find module`), "missing Node package: run_code with packages=[...] or npm install"},
	{regexp.MustCompile(`(?i)address already in use|EADDRINUSE`), "the port is taken: pick another port or stop the old job"},
	{regexp.MustCompile(`(?i)could not resolve host|network is unreachable|temporary failure in name resolution`), "no internet or DNS problem"},
}

// Run executes cmd with a timeout and returns "exit N · cwd X" plus the output.
func (s *Shell) Run(cmd string, timeout time.Duration) string {
	return s.RunCtx(context.Background(), cmd, timeout)
}

// RunCtx is Run that also ends when parent is cancelled (the user pressed Stop): the
// shell and everything it started are killed, and it returns at once.
func (s *Shell) RunCtx(parent context.Context, cmd string, timeout time.Duration) string {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	c := s.command(ctx, cmd, true)
	c.Stdin = nil
	c.Env = append(append(os.Environ(), brand.UPPER+"=1", "GIT_TERMINAL_PROMPT=0", "PAGER=cat", "GIT_PAGER=cat", "DEBIAN_FRONTEND=noninteractive"), EnvFrom(parent)...)
	var buf bytes.Buffer
	var live *liveWriter
	if fn := OutputOf(parent); fn != nil {
		live = newLiveWriter(fn) // what it prints shows in the step as it prints it (liveout.go)
		c.Stdout, c.Stderr = live, live
	} else {
		c.Stdout, c.Stderr = &buf, &buf
	}
	err := c.Run()
	out := buf.String()
	if live != nil {
		out = live.close()
	}
	code := 0
	if c.ProcessState != nil {
		code = c.ProcessState.ExitCode()
	}
	if parent.Err() != nil {
		return "exit 130 · stopped by the user\n" + tail(out, 2000)
	}
	if ctx.Err() == context.DeadlineExceeded {
		// Everything it printed before the timeout, as much as a command that finished gets (finish keeps 12000), not
		// a shorter tail: the output up to the kill is the whole story of what it did.
		if i := strings.LastIndex(out, cwdMark); i >= 0 {
			out = strings.TrimRight(out[:i], "\r\n ")
		}
		return fmt.Sprintf("exit 124 · timed out after %s\n%s\n[hint: long work or servers belong in run_shell background=true, then job_log]", timeout, tail(out, 12000))
	}
	if err != nil && c.ProcessState == nil {
		return "Error: couldn't start the shell: " + err.Error()
	}
	return s.finish(out, code, cmd)
}

// finish turns a tracked command's whole output into run_shell's result: the cwd marker comes off the end (and cd
// sticks), then "exit N · cwd X", the output's tail and a hint for a known error. RunCtx and RunOrKeep share it.
func (s *Shell) finish(out string, code int, cmd string) string {
	// Pull the cwd marker off the end.
	if i := strings.LastIndex(out, cwdMark); i >= 0 {
		nl := strings.IndexAny(out[i:], "\r\n")
		end := len(out)
		if nl >= 0 {
			end = i + nl
		}
		dir := strings.TrimSpace(out[i+len(cwdMark) : end])
		s.mu.Lock()
		stick := !s.bareCd || bareCdRe.MatchString(cmd)
		s.mu.Unlock()
		if st, err := os.Stat(dir); stick && err == nil && st.IsDir() {
			s.mu.Lock()
			s.cwd = dir
			s.mu.Unlock()
		}
		out = strings.TrimRight(out[:i], "\r\n ")
	}
	// 5 Dec 2026 (real-task eval): `git show -- config.yaml` on a commit that didn't touch it printed nothing, the
	// result was a bare "exit 0 · cwd …", and the model tried four more forms of the same question. An empty output
	// now says so.
	body := tail(out, 12000)
	if strings.TrimSpace(out) == "" {
		body = "(no output)"
	}
	res := fmt.Sprintf("exit %d · cwd %s\n%s", code, s.Cwd(), body)
	if code != 0 {
		for _, h := range hints {
			if h.re.MatchString(out) {
				res += "\n[hint: " + h.hint + "]"
				break
			}
		}
	}
	return strings.TrimRight(res, "\n")
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}

var danger = regexp.MustCompile(`(?i)(\brm\s+-[a-z]*r[a-z]*f?\s+(/|~|\*|\$HOME|\.\s*$)|\bmkfs|\bdd\s+if=|\bshutdown\b|\breboot\b|\bformat\s+[a-z]:|Remove-Item.+-Recurse.+([A-Z]:\\|~|\$HOME|\*)|\breg\s+(delete|add)\b|Set-ExecutionPolicy|\bdiskpart\b|\bchmod\s+-R\s+777\s+/|:\(\)\s*\{|>\s*/dev/sd|\bsudo\b|\bgit\s+push\s+.*--force|\bgit\s+reset\s+--hard|\bgit\s+clean\s+-[a-z]*f)`)

// risky (guard.go, v0.19.13) is the full ask-first check; danger is one part of it.

// ---------- background jobs ----------

type job struct {
	ID        int
	Cmd       string
	Owner     string
	Started   time.Time
	proc      *exec.Cmd
	stdin     io.WriteCloser
	mu        sync.Mutex
	log       bytes.Buffer
	done      bool
	code      int
	stopped   bool      // 0.35.0: ended by job_stop / StopAll, not by itself
	ended     time.Time // 0.35.0: when it ended (zero while it runs)
	dismissed bool      // taken off the list (jobs_dismiss.go): its end posts no note
}

func (j *job) Write(b []byte) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.log.Write(b)
	if j.log.Len() > 400_000 {
		keep := j.log.Bytes()[j.log.Len()-300_000:]
		nb := append([]byte(nil), keep...)
		j.log.Reset()
		j.log.Write(nb)
	}
	defer jobsKick() // after the unlock: a waiter reads the new output at once (jobs_signal.go)
	return len(b), nil
}

func (j *job) text() string {
	t := j.rawText()
	if i := strings.LastIndex(t, cwdMark); i >= 0 { // 0.35.0: a RunOrKeep job's cwd line isn't output
		t = strings.TrimRight(t[:i], "\r\n ")
	}
	return t
}

func (j *job) rawText() string { j.mu.Lock(); defer j.mu.Unlock(); return j.log.String() }

type Jobs struct {
	mu   sync.Mutex
	next int
	all  []*job
}

func (js *Jobs) Start(sh *Shell, cmd string) (*job, error) { return js.StartAs(sh, cmd, cmd, "") }

// StartAs runs run as a background job shown as cmd and tagged with owner ("" = Argus's own).
func (js *Jobs) StartAs(sh *Shell, run, cmd, owner string) (*job, error) {
	return js.StartAsEnv(sh, run, cmd, owner, nil)
}

// StartAsEnv is StartAs with extra NAME=value pairs for the job's process (0.40.0: saved secrets).
func (js *Jobs) StartAsEnv(sh *Shell, run, cmd, owner string, env []string) (*job, error) {
	js.mu.Lock()
	js.next++
	j := &job{ID: js.next, Cmd: cmd, Owner: owner, Started: time.Now()}
	js.all = append(js.all, j)
	js.mu.Unlock()
	c := sh.command(context.Background(), run, false)
	c.Env = append(append(os.Environ(), brand.UPPER+"=1", "PYTHONUNBUFFERED=1", "GIT_TERMINAL_PROMPT=0"), env...)
	c.Stdout = j
	c.Stderr = j
	in, _ := c.StdinPipe()
	j.stdin = in
	j.proc = c
	if err := c.Start(); err != nil {
		if in != nil {
			_ = in.Close()
		}
		// A job that never started isn't listed: it would show as running forever (done is never set).
		js.mu.Lock()
		for i, x := range js.all {
			if x == j {
				js.all = append(js.all[:i], js.all[i+1:]...)
				break
			}
		}
		js.mu.Unlock()
		return nil, err
	}
	go func() {
		_ = c.Wait()
		j.mu.Lock()
		j.done = true
		j.ended = time.Now()
		if c.ProcessState != nil {
			j.code = c.ProcessState.ExitCode()
		}
		code := j.code
		j.mu.Unlock()
		jobsKick()
		if OnJobDone != nil && j.noteDone() {
			OnJobDone(j.ID, j.Cmd, j.Owner, code, time.Since(j.Started).Seconds())
		}
	}()
	return j, nil
}

func (js *Jobs) Get(id int) *job {
	js.mu.Lock()
	defer js.mu.Unlock()
	for _, j := range js.all {
		if j.ID == id {
			return j
		}
	}
	return nil
}

func (js *Jobs) List() []*job {
	js.mu.Lock()
	defer js.mu.Unlock()
	return append([]*job(nil), js.all...)
}

func (js *Jobs) StopAll() {
	for _, j := range js.List() {
		j.stop()
	}
}

// stop ends a running job with everything it started: a server under "sh -c" or "go run" is a
// grandchild, and killing only the shell left it running and holding its port (0.25.2).
func (j *job) stop() bool {
	j.mu.Lock()
	done := j.done
	j.mu.Unlock()
	if done || j.proc == nil || j.proc.Process == nil {
		return false
	}
	j.mu.Lock()
	j.stopped = true
	j.mu.Unlock()
	if j.proc.Cancel != nil {
		_ = j.proc.Cancel()
	} else {
		_ = j.proc.Process.Kill()
	}
	return true
}

// JobInfo is one background job as the app shows it.
type JobInfo struct {
	ID      int    `json:"id"`
	Cmd     string `json:"cmd"`
	Owner   string `json:"owner,omitempty"`
	Running bool   `json:"running"`
	Code    int    `json:"code"`
	URL     string `json:"url,omitempty"` // the local address it serves, read from its output
	Started int64  `json:"started"`
	Last    string `json:"last,omitempty"`
}

func (j *job) info() JobInfo {
	t := j.text()
	j.mu.Lock()
	in := JobInfo{ID: j.ID, Cmd: j.Cmd, Owner: j.Owner, Running: !j.done, Code: j.code, Started: j.Started.UnixMilli()}
	j.mu.Unlock()
	in.URL = ServerURL(t)
	lines := strings.Split(strings.TrimRight(t, "\n"), "\n")
	in.Last = strings.TrimSpace(lines[len(lines)-1])
	if len(in.Last) > 200 {
		in.Last = in.Last[:200]
	}
	return in
}

// Owned lists the jobs of one owner ("" = every job), oldest first.
func (js *Jobs) Owned(owner string) []JobInfo {
	var out []JobInfo
	for _, j := range js.List() {
		if owner == "" || j.Owner == owner {
			out = append(out, j.info())
		}
	}
	return out
}

// Stop ends job id if owner may (owner "" may stop any). It reports whether a running job was stopped.
func (js *Jobs) Stop(id int, owner string) bool {
	j := js.Get(id)
	if j == nil || (owner != "" && j.Owner != owner) {
		return false
	}
	return j.stop()
}

// StopOwned ends every running job of owner and returns how many.
func (js *Jobs) StopOwned(owner string) int {
	n := 0
	for _, j := range js.List() {
		if owner != "" && j.Owner == owner && j.stop() {
			n++
		}
	}
	return n
}

// ServerURL is the local address a server's output says it listens on ("" if none):
// "localhost:8080", "0.0.0.0:3000", "[::]:5173", or a bare ":8080" after "listening"/"serving".
func ServerURL(out string) string {
	if m := portRe.FindStringSubmatch(out); m != nil {
		return "http://localhost:" + m[1]
	}
	if m := listenRe.FindStringSubmatch(out); m != nil {
		return "http://localhost:" + m[1]
	}
	return ""
}

var listenRe = regexp.MustCompile(`(?i)(?:listen\w*|serv\w*|running|started)\b[^\n]{0,40}?(?:port\s+|\s:)(\d{2,5})\b`)

// serverCmd: a command that starts something that keeps running (a dev server, a web server, a
// watcher). Run in the foreground it would hold the turn until its timeout, so it goes to a job.
var serverCmd = regexp.MustCompile(`(?i)(?:^|[;&|(]\s*|\bthen\s+|&&\s*)(?:go run\b|(?:npm|pnpm|yarn|bun) (?:run )?(?:dev|start|serve|preview)\b|npx (?:vite|serve|http-server|next (?:dev|start))\b|python3? (?:-\w+ )*-m http\.server\b|python3? (?:-\w+ )*[\w./-]*(?:app|server|main|manage)\.py\b(?: runserver)?|flask run\b|uvicorn\b|gunicorn\b|php -S\b|rails s(?:erver)?\b|node [\w./-]*(?:server|app|index)\.m?js\b|deno run\b|cargo run\b|hugo server\b|jekyll serve\b|http-server\b|live-server\b)`)

// LooksLikeServer: cmd starts a long-running process and isn't already backgrounded or a test/build.
var notServerCmd = regexp.MustCompile(`(?i)\b(?:go (?:test|build|vet)|npm (?:run )?(?:test|build))\b|(?:^|\s)--?(?:version|help|h)\b`)

func LooksLikeServer(cmd string) bool {
	c := strings.TrimSpace(cmd)
	if strings.HasSuffix(c, "&") || strings.Contains(c, "nohup ") || notServerCmd.MatchString(c) {
		return false
	}
	return serverCmd.MatchString(c)
}

func (j *job) state() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.done {
		return fmt.Sprintf("exited %d", j.code)
	}
	return "running " + time.Since(j.Started).Round(time.Second).String()
}

var portRe = regexp.MustCompile(`(?i)(?:localhost|127\.0\.0\.1|0\.0\.0\.0|\[::\]):(\d{2,5})`)

func init() {
	register("run_shell", "Run a command in the user's shell on this PC (cd and exported variables stick between calls). Returns exit code, cwd and output. For servers or anything over ~2 minutes set background=true and follow with job_log. Not for writing files (file_write) or quick Python/Node snippets (run_code).",
		[]prop{p("command", "string", "The command"), p("background", "boolean", "Run as a background job (servers, watchers, long builds)"), p("timeout_s", "integer", "Foreground timeout, default 120, max 1800"), p("summary", "string", "Optional: 2-5 plain words the user sees while it runs, e.g. \"Checking disk space\". No commands or paths.")},
		[]string{"command"}, func(e *Env, a args) string {
			cmd := strings.TrimSpace(a.s("command"))
			if cmd == "" {
				return "Error: empty command."
			}
			bg := a.b("background")
			auto := !bg && LooksLikeServer(cmd) // 0.25.2: a server run in the foreground held the turn (and Stop)
			if e.ExecOverride != nil && len(EnvFrom(e.ctx())) > 0 {
				// 0.40.0: an isolated Linux computer gets the command as text; a secret would have to be in it.
				return "Not run: saved secrets can't be passed into an isolated Linux computer yet. Run this on This Computer instead."
			}
			if e.ExecOverride != nil && !((bg || auto) && e.JobWrap != nil) {
				e.status("Running in workspace: " + firstLine(cmd))
				to := a.i("timeout_s", 120)
				if to < 5 {
					to = 5
				}
				if to > 1800 {
					to = 1800
				}
				if out, handled := e.ExecOverride(e.ctx(), cmd, time.Duration(to)*time.Second); handled {
					return out
				}
			}
			if why := blocked(cmd); why != "" {
				return shellRefusal(why)
			}
			if risky(cmd) && !e.ask("Run a risky command?", cmd) {
				return "The user did NOT approve this command. Don't run it; suggest a safer way or ask them."
			}
			if bg || auto {
				run := cmd
				if e.JobWrap != nil {
					w, err := e.JobWrap(cmd)
					if err != nil {
						return "Error: couldn't start the job: " + err.Error()
					}
					run = w
				}
				j, err := e.Jobs.StartAsEnv(e.Shell, run, cmd, e.JobOwner, EnvFrom(e.ctx()))
				if err != nil {
					return "Error: couldn't start the job: " + err.Error()
				}
				if e.OnJob != nil {
					e.OnJob(j.ID, cmd)
				}
				e.status(fmt.Sprintf("Job %d started: %s", j.ID, firstLine(cmd)))
				// Wait for it to say where it serves (or to finish: "go run ." of a CLI is over in seconds).
				wait := 2 * time.Second
				if auto {
					wait = 15 * time.Second
				}
				t := j.text()
				for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(250 * time.Millisecond) {
					t = j.text()
					j.mu.Lock()
					done := j.done
					j.mu.Unlock()
					if done || ServerURL(t) != "" || e.ctx().Err() != nil {
						break
					}
				}
				t = j.text()
				j.mu.Lock()
				done, code := j.done, j.code
				j.mu.Unlock()
				if auto && done {
					return fmt.Sprintf("exit %d\n%s", code, tail(strings.TrimSpace(t), 6000))
				}
				res := fmt.Sprintf("Started job %d (%s). First output:\n%s", j.ID, j.state(), tail(t, 1500))
				if auto {
					res = fmt.Sprintf("This keeps running, so it runs as background job %d (%s). Output so far:\n%s", j.ID, j.state(), tail(t, 1500))
				}
				if u := ServerURL(t); u != "" {
					res += "\n[server on " + u + " — open_url can show it to the user]"
				} else if !done {
					res += "\n[still starting: check job_log " + fmt.Sprint(j.ID) + " for the address it serves on; job_stop " + fmt.Sprint(j.ID) + " ends it]"
				}
				return res
			}
			e.status("Running: " + firstLine(cmd))
			to := a.i("timeout_s", 120)
			if to < 5 {
				to = 5
			}
			if to > 1800 {
				to = 1800
			}
			return e.Shell.RunCtx(e.ctx(), cmd, time.Duration(to)*time.Second) // 0.27.0: Stop ends a command that runs beside others
		})

	register("job_log", "Background jobs. No id: list every job with its state and last lines. With id: that job's latest output.",
		[]prop{p("id", "integer", "Job number"), p("lines", "integer", "Last N lines, default 80")}, nil,
		func(e *Env, a args) string {
			id := a.i("id", 0)
			if id == 0 {
				var js []*job
				for _, j := range e.Jobs.List() {
					if e.JobOwner == "" || j.Owner == e.JobOwner {
						js = append(js, j)
					}
				}
				if len(js) == 0 {
					return "No background jobs."
				}
				var b strings.Builder
				for _, j := range js {
					lines := strings.Split(strings.TrimRight(j.text(), "\n"), "\n")
					last := lines[len(lines)-1]
					fmt.Fprintf(&b, "Job %d [%s] %s\n   %s\n", j.ID, j.state(), j.Cmd, last)
				}
				return b.String()
			}
			j := e.Jobs.Get(id)
			if j == nil || (e.JobOwner != "" && j.Owner != e.JobOwner) {
				return fmt.Sprintf("No job %d. Call job_log with no id to list them.", id)
			}
			lines := strings.Split(j.text(), "\n")
			n := a.i("lines", 80)
			if len(lines) > n {
				lines = lines[len(lines)-n:]
			}
			return fmt.Sprintf("Job %d [%s] %s\n%s", j.ID, j.state(), j.Cmd, strings.Join(lines, "\n"))
		})

	register("job_input", "Type a line into a running background job (answers a prompt, sends a command to a REPL).",
		[]prop{p("id", "integer", "Job number"), p("text", "string", "What to type (a newline is added)")}, []string{"id", "text"},
		func(e *Env, a args) string {
			j := e.Jobs.Get(a.i("id", 0))
			if j == nil || j.done || (e.JobOwner != "" && j.Owner != e.JobOwner) {
				return "That job isn't running."
			}
			if _, err := io.WriteString(j.stdin, a.s("text")+"\n"); err != nil {
				return "Error: " + err.Error()
			}
			time.Sleep(1500 * time.Millisecond)
			return "Sent. Latest output:\n" + tail(j.text(), 1500)
		})

	register("job_stop", "Stop a background job.", []prop{p("id", "integer", "Job number")}, []string{"id"},
		func(e *Env, a args) string {
			j := e.Jobs.Get(a.i("id", 0))
			if j == nil || (e.JobOwner != "" && j.Owner != e.JobOwner) {
				return "No such job."
			}
			if j.done {
				return fmt.Sprintf("Job %d had already %s.", j.ID, j.state())
			}
			j.stop()
			return fmt.Sprintf("Stopped job %d.", j.ID)
		})
}

func firstLine(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		return s[:i] + " …"
	}
	if len(s) > 100 {
		return s[:100] + "…"
	}
	return s
}

// windowsFallbackShell picks a shell on Windows when none was detected: Git Bash first (the agent's commands are
// POSIX by default), never System32's bash.exe (the WSL launcher), then pwsh, then Windows PowerShell.
func windowsFallbackShell() (kind, path string) {
	for _, env := range []string{"ProgramFiles", "ProgramW6432", "ProgramFiles(x86)", "LOCALAPPDATA"} {
		root := os.Getenv(env)
		if root == "" {
			continue
		}
		sub := `Git\bin\bash.exe`
		if env == "LOCALAPPDATA" {
			sub = `Programs\Git\bin\bash.exe`
		}
		p := root + `\` + sub
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return "bash", p
		}
	}
	if p, err := exec.LookPath("bash"); err == nil && !strings.Contains(strings.ToLower(p), `\windows\system32\`) {
		return "bash", p
	}
	if p, err := exec.LookPath("pwsh"); err == nil {
		return "pwsh", p
	}
	if p, err := exec.LookPath("powershell"); err == nil {
		return "powershell", p
	}
	return "powershell", "powershell.exe"
}
