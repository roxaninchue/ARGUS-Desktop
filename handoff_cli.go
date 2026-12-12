package main

// Unreleased (the owner, 9 Dec 2026: "if necessary and the user needs Argus to fix itself, make a way for Argus to move
// from the desktop to the CLI so it can safely make changes to the desktop").
//
// When the working folder is Argus Desktop's own source (isSelfSource), a turn also gets hand_to_cli. It writes a
// handoff file to ~/.argus/handoff/<id>.json (the task, the chat so far, this app's pid, program and how to start it
// again) and opens ARGUS CLI in its own terminal window with `argus handoff <file>`. The CLI shares ~/.argus (sign-in,
// memory) and runs in its own session, so it outlives this app: it can stop Argus Desktop, rebuild it and start it
// again, which a turn inside the app can't do without cutting itself off (pure_self.go). The CLI writes
// <id>.result.json when it is done; this app delivers it to the chat that asked, now if it is still running
// (watchHandoff) or on its next start (deliverHandoffs).

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

const pureToCLIName = "hand_to_cli"

// cliHandoff is the file ARGUS CLI reads (argus-cli handoff.go has the same shape; keep the two in step).
type cliHandoff struct {
	V       int    `json:"v"` // 1
	ID      string `json:"id"`
	Created string `json:"created"` // RFC 3339
	Conv    string `json:"conv"`    // the Desktop chat that asked; the result goes back there
	Folder  string `json:"folder"`  // Argus Desktop's source folder, where the CLI works
	Task    string `json:"task"`    // what to do, in full
	Context string `json:"context"` // the chat so far, newest last, trimmed
	Restart bool   `json:"restart"` // stop Argus Desktop before the change lands and start it again after
	Desktop struct {
		Pid      int      `json:"pid"`
		PPid     int      `json:"ppid"`
		Exe      string   `json:"exe"`
		Version  string   `json:"version"`
		Dev      bool     `json:"dev"`      // launched by a dev launcher (wails dev), which rebuilds and restarts it itself
		Relaunch []string `json:"relaunch"` // argv that starts it again ([] under a dev launcher)
	} `json:"desktop"`
	Result string `json:"result"` // where the CLI writes its cliHandoffResult
}

// cliHandoffResult is what ARGUS CLI writes back.
type cliHandoffResult struct {
	ID         string `json:"id"`
	OK         bool   `json:"ok"`
	Summary    string `json:"summary"`
	Finished   string `json:"finished"`
	Relaunched bool   `json:"relaunched"`
}

func handoffDir() string { return filepath.Join(config.Dir(), "handoff") }

func pureToCLITool() llm.Tool {
	return pureTool(pureToCLIName, "Open "+brand.NAME+" CLI in its own terminal window in "+brand.NAME+" Desktop's source folder with this task and this chat so far. The CLI runs apart from this app and outlives it: it can change "+brand.NAME+" Desktop's code, stop this app, rebuild it and start it again, and its result comes back to this chat. Returns whether the terminal opened.",
		map[string]any{
			"task":    str("Everything the CLI is to do, in full: it sees this chat only as a summary"),
			"restart": map[string]any{"type": "boolean", "description": "Stop " + brand.NAME + " Desktop for the change and start it again afterwards (default true)"},
		}, "task")
}

// withHandoffTool adds hand_to_cli to a turn that has a shell and works in Argus Desktop's own source.
func (a *App) withHandoffTool(s *session, sent []llm.Tool) []llm.Tool {
	if !toolSent(sent, pureShellName) || toolSent(sent, pureToCLIName) {
		return sent
	}
	if !isSelfSource(a.pureTermFor(s).Dir) {
		return sent
	}
	return append(sent, pureToCLITool())
}

// cliHook finds ARGUS CLI; tests replace it.
var cliHook = findCLI

// findCLI is the path of the ARGUS CLI program: argus, then blaze (its old name), on PATH or where its installer puts it.
func findCLI() (string, error) {
	for _, n := range []string{"argus", "blaze"} {
		if p, err := exec.LookPath(n); err == nil && !sameFile(p) {
			return p, nil
		}
	}
	home, _ := os.UserHomeDir()
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	for _, d := range []string{filepath.Join(home, ".local", "bin"), filepath.Join(home, "bin"), filepath.Join(config.Dir(), "bin"), "/usr/local/bin", "/opt/homebrew/bin"} {
		for _, n := range []string{"argus", "blaze"} {
			p := filepath.Join(d, n+ext)
			if st, err := os.Stat(p); err == nil && !st.IsDir() && !sameFile(p) {
				return p, nil
			}
		}
	}
	return "", errors.New("not found")
}

// sameFile reports whether p is this app's own program (an `argus` on PATH can be the desktop app on some installs).
func sameFile(p string) bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	a, err1 := os.Stat(exe)
	b, err2 := os.Stat(p)
	return err1 == nil && err2 == nil && os.SameFile(a, b)
}

// termHook opens argv in a new terminal window in dir; tests replace it.
var termHook = openTerminal

// openTerminal starts argv in a new terminal window that runs in its own session, apart from this app.
func openTerminal(dir string, argv []string) error {
	cands := terminalCommands(runtime.GOOS, dir, argv, os.Getenv("TERMINAL"))
	var last error = errors.New("no terminal program found")
	for _, c := range cands {
		if _, err := exec.LookPath(c[0]); err != nil {
			continue
		}
		cmd := detached(c[0], c[1:]...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "ARGUS_FROM_DESKTOP=1")
		if err := cmd.Start(); err != nil {
			last = err
			continue
		}
		go cmd.Wait() //nolint:errcheck // reap it; the terminal keeps running on its own
		return nil
	}
	return last
}

// terminalCommands are the ways to open argv in a new terminal window on goos, best first.
func terminalCommands(goos, dir string, argv []string, termEnv string) [][]string {
	switch goos {
	case "darwin":
		line := "cd " + shQuote(dir) + " && " + shJoin(argv)
		as := `tell application "Terminal" to do script "` + asEscape(line) + `"`
		return [][]string{{"osascript", "-e", as, "-e", `tell application "Terminal" to activate`}}
	case "windows":
		return [][]string{append([]string{"cmd", "/c", "start", brand.NAME + " CLI", "/D", dir}, argv...)}
	}
	var out [][]string
	if t := strings.TrimSpace(termEnv); t != "" {
		out = append(out, append([]string{t, "-e"}, argv...))
	}
	for _, t := range [][]string{
		{"x-terminal-emulator", "-e"}, {"gnome-terminal", "--"}, {"konsole", "-e"}, {"xfce4-terminal", "-x"},
		{"kitty"}, {"alacritty", "-e"}, {"wezterm", "start", "--"}, {"foot"}, {"tilix", "-e"}, {"xterm", "-e"},
	} {
		out = append(out, append(append([]string{}, t...), argv...))
	}
	return out
}

func shQuote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./:=@") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func shJoin(argv []string) string {
	q := make([]string, len(argv))
	for i, a := range argv {
		q[i] = shQuote(a)
	}
	return strings.Join(q, " ")
}

func asEscape(s string) string { return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) }

// handoffContext is the chat so far for the CLI: user and assistant text, newest last, at most max bytes.
func handoffContext(h []llm.Message, max int) string {
	var parts []string
	n := 0
	for i := len(h) - 1; i >= 0 && n < max; i-- {
		m := h[i]
		if (m.Role != "user" && m.Role != "assistant") || strings.TrimSpace(m.Content) == "" {
			continue
		}
		c := strings.TrimSpace(stripAttached(m.Content))
		if len(c) > 1500 {
			c = c[:1500] + " …"
		}
		who := "User"
		if m.Role == "assistant" {
			who = brand.NAME
		}
		line := who + ": " + c
		n += len(line)
		parts = append([]string{line}, parts...)
	}
	return strings.Join(parts, "\n\n")
}

func newHandoffID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return time.Now().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

// pureToCLIRun is hand_to_cli: write the handoff, open the CLI on it, watch for its result.
func (a *App) pureToCLIRun(ctx context.Context, s *session, c llm.ToolCall) string {
	m := parseArgsMap(c.Function.Arguments)
	task, _ := m["task"].(string)
	if strings.TrimSpace(task) == "" {
		return "Not handed off: the call had no task. " + pureToCLIName + ` takes {"task": "…", "restart": true}.`
	}
	dir := a.pureTermFor(s).Dir
	if !isSelfSource(dir) {
		return "Not handed off: the working folder isn't " + brand.NAME + " Desktop's source."
	}
	if a.workMode() == "plan" { // the CLI changes code and restarts the app
		return "Not handed off: Plan mode."
	}
	cli, err := cliHook()
	if err != nil {
		return "Not handed off: " + brand.NAME + " CLI isn't installed on this computer (no argus or blaze program found). " + brand.NAME + " CLI installs with `curl -fsSL https://blazeinchue.pages.dev/install | sh` (macOS, Linux) or `irm https://blazeinchue.pages.dev/install | iex` (Windows)."
	}
	if a.approval() != "autopilot" { // it runs outside the app with no cards of its own, so it asks like a command
		d0 := turnDeclines(ctx)
		if d0 != nil && d0.declined != "" {
			return d0.heldLine("Not handed off:")
		}
		if a.pureChoiceWith(ctx, "Hand this task to "+brand.NAME+" CLI?", strings.TrimSpace(task), "It runs in its own terminal and can change "+brand.NAME+" Desktop's code, stop this app, rebuild it and start it again.", "", map[string]any{"kind": "handoff"}) == 0 {
			if ctx.Err() != nil {
				return "Not handed off: the turn was stopped."
			}
			if d0 != nil {
				d0.declined, d0.what = "hand_to_cli", "a CLI handoff"
			}
			return "Not handed off: the user declined."
		}
	}
	h := cliHandoff{V: 1, ID: newHandoffID(), Created: time.Now().Format(time.RFC3339), Folder: dir, Task: strings.TrimSpace(task), Restart: true}
	if r, ok := m["restart"].(bool); ok {
		h.Restart = r
	}
	a.mu.Lock()
	h.Conv = s.id
	h.Context = handoffContext(s.hist, 12000)
	a.mu.Unlock()
	h.Desktop.Pid, h.Desktop.PPid, h.Desktop.Version = os.Getpid(), os.Getppid(), version
	if exe, err := os.Executable(); err == nil {
		h.Desktop.Exe = exe
	}
	h.Desktop.Dev = len(selfPids()) > 1
	if !h.Desktop.Dev && h.Desktop.Exe != "" {
		h.Desktop.Relaunch = relaunchArgv(runtime.GOOS, h.Desktop.Exe)
	}
	if err := os.MkdirAll(handoffDir(), 0o700); err != nil {
		return "Not handed off: " + err.Error()
	}
	file := filepath.Join(handoffDir(), h.ID+".json")
	h.Result = filepath.Join(handoffDir(), h.ID+".result.json")
	b, _ := json.MarshalIndent(h, "", "  ")
	if err := os.WriteFile(file, b, 0o600); err != nil {
		return "Not handed off: " + err.Error()
	}
	if err := termHook(dir, []string{cli, "handoff", file}); err != nil {
		_ = os.Remove(file)
		return "Not handed off: no terminal window opened (" + err.Error() + "). The user can run `" + shJoin([]string{cli, "handoff", file}) + "` in a terminal themselves."
	}
	go a.watchHandoff(h)
	how := "It may stop " + brand.NAME + " Desktop, rebuild it and start it again; this chat ends then, and the result shows up here when the app is back."
	if h.Desktop.Dev {
		how = brand.NAME + " Desktop runs under a dev launcher, which rebuilds and restarts it when the source changes; the result shows up here when the app is back."
	}
	if !h.Restart {
		how = "It leaves " + brand.NAME + " Desktop running; the result shows up here when it is done."
	}
	return fmt.Sprintf("Handed off: %s CLI opened in its own terminal window in %s with this task (handoff %s). %s", brand.NAME, dir, h.ID, how)
}

// relaunchArgv starts the app at exe again: the .app bundle on macOS, the program itself elsewhere.
func relaunchArgv(goos, exe string) []string {
	if goos == "darwin" {
		if i := strings.Index(exe, ".app/Contents/MacOS/"); i >= 0 {
			return []string{"open", "-n", exe[:i+4]}
		}
	}
	return []string{exe}
}

// handoffPoll is how often a running app looks for a result; tests shorten it.
var handoffPoll = 2 * time.Second

// watchHandoff delivers h's result while this app still runs (restart false, or the CLI left it alone).
func (a *App) watchHandoff(h cliHandoff) {
	deadline := time.Now().Add(12 * time.Hour)
	for time.Now().Before(deadline) {
		time.Sleep(handoffPoll)
		if a.deliverHandoff(h.Result) {
			return
		}
		if _, err := os.Stat(filepath.Join(handoffDir(), h.ID+".json")); err != nil {
			return // gone: delivered elsewhere or cleaned up
		}
	}
}

// deliverHandoffs hands any results that came in while this app was closed to their chats (on start, after boot).
func (a *App) deliverHandoffs() {
	l, _ := filepath.Glob(filepath.Join(handoffDir(), "*.result.json"))
	for _, p := range l {
		a.deliverHandoff(p)
	}
}

// deliverHandoff delivers one result file, once: whoever renames it to .delivered first delivers it.
func (a *App) deliverHandoff(result string) bool {
	b, err := os.ReadFile(result)
	if err != nil {
		return false
	}
	var r cliHandoffResult
	if json.Unmarshal(b, &r) != nil || r.ID == "" {
		return false // still being written
	}
	hb, err := os.ReadFile(filepath.Join(handoffDir(), r.ID+".json"))
	if err != nil {
		return false
	}
	var h cliHandoff
	if json.Unmarshal(hb, &h) != nil {
		return false
	}
	if os.Rename(result, strings.TrimSuffix(result, ".result.json")+".delivered.json") != nil {
		return false // another delivery got there first
	}
	_ = os.Remove(filepath.Join(handoffDir(), r.ID+".json"))
	state := "finished"
	if !r.OK {
		state = "stopped without finishing"
	}
	text := fmt.Sprintf("%s CLI %s the handoff %s (%q).", brand.NAME, state, r.ID, oneLine(h.Task, 120))
	if r.Relaunched {
		text += " It started " + brand.NAME + " Desktop again; this is the new build."
	}
	if s := strings.TrimSpace(r.Summary); s != "" {
		text += "\n\n" + s
	}
	if handoffDeliverHook != nil {
		handoffDeliverHook(h.Conv, text)
		return true
	}
	a.deliverResult(agents.Input{Kind: "agent", Text: text, Handle: "cli-handoff", Conv: h.Conv})
	return true
}

// handoffDeliverHook lets tests see a delivered result; nil in the app.
var handoffDeliverHook func(conv, text string)

func oneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > max {
		s = s[:max] + "…"
	}
	return s
}
