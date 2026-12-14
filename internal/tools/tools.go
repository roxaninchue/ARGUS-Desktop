// Package tools is everything Argus can do on the PC: shell, files, code,
// git, web, background jobs, package installs, memory, skills and schedules.
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/sysinfo"
)

// Env is what tools need from the host: the PC profile and a way to ask the user.
type Env struct {
	Info    *sysinfo.Box
	Root    string // the folder Argus was started in (the "project")
	Yolo    bool
	Confirm func(title, detail string) bool
	// ConfirmCtx is Confirm with the call's context (Ctx), so Stop ends a card's wait and the card leaves the screen
	// (Push B: a background agent's Full access floor card waited on context.Background). nil = Confirm.
	ConfirmCtx func(ctx context.Context, title, detail string) bool
	Status     func(line string) // one-line progress ("Running: npm test")
	Shell      *Shell
	Jobs       *Jobs
	Conv       func() string // the conversation key tools turned on by find_tools belong to
	// Ctx ends with the turn: Stop cancels it and a running command is killed (with its
	// children) at once. nil = never cancelled.
	Ctx context.Context
	// Phone sends a request to the phone paired over Argus Link and returns its answer
	// (nil when this host has no Argus Link).
	Phone func(task string) string
	// Approve asks the user on screen and is never auto-approved (Autopilot, auto-approve):
	// for messages sent in the user's name. nil = use Confirm.
	Approve func(title, detail string) bool
	// ExecOverride redirects run_shell execution to the user's selected isolated Linux instance.
	ExecOverride func(ctx context.Context, cmd string, timeout time.Duration) (string, bool)
	// Workspace is the selected isolated instance's root folder on this computer and its shell's folder
	// inside it ("" root = this computer). The file tools read and write there (workspace.go).
	Workspace func() (root, cwd string)
	// JobWrap turns a command into one that runs it where ExecOverride runs commands (a bot's own Linux
	// computer), so background jobs (servers) live there too. nil = jobs run in Shell. 0.25.2.
	JobWrap func(cmd string) (string, error)
	// JobOwner tags the background jobs this Env starts, and job_log / job_stop only see that owner's
	// jobs ("" = all, Argus's own). A bot's jobs are "bot:<id>". 0.25.2.
	JobOwner string
	// OnJob is told about each background job this Env starts (id, the command as written). 0.25.2.
	OnJob func(id int, cmd string)
	// Agent is who runs these tools, for saved secrets' access lists: "argus" (default) or "bot:<id>". 0.40.0.
	Agent string
	// Secrets fills {{secret:…}} references in a call and cleans every result (secrets.go). nil = no secrets. 0.40.0.
	Secrets SecretFiller
}

func (e *Env) ctx() context.Context {
	if e == nil || e.Ctx == nil {
		return context.Background()
	}
	return e.Ctx
}

// RunCtx is Run for a turn that Stop can end: commands the tool started are killed
// when ctx is cancelled.
func RunCtx(ctx context.Context, e *Env, name, rawArgs string) string {
	ec := *e
	ec.Ctx = ctx
	return Run(&ec, name, rawArgs)
}

type handler func(e *Env, a args) string

type args map[string]any

func (a args) s(k string) string {
	switch v := a[k].(type) {
	case string:
		return v
	case nil:
		return ""
	default:
		b, _ := json.Marshal(v)
		return string(b)
	}
}

func (a args) i(k string, def int) int {
	switch v := a[k].(type) {
	case float64:
		return int(v)
	case string:
		var n int
		if _, err := fmt.Sscan(v, &n); err == nil {
			return n
		}
	}
	return def
}

func (a args) b(k string) bool {
	switch v := a[k].(type) {
	case bool:
		return v
	case string:
		return v == "true" || v == "yes" || v == "1"
	}
	return false
}

type def struct {
	tool llm.Tool
	run  handler
}

var registry = map[string]def{}

type prop struct{ name, typ, desc string }

func p(name, typ, desc string) prop { return prop{name, typ, desc} }

func register(name, desc string, props []prop, required []string, h handler) {
	t := llm.Tool{Type: "function"}
	t.Function.Name = name
	t.Function.Description = desc
	pm := map[string]any{}
	for _, pr := range props {
		sch := map[string]any{"type": pr.typ, "description": pr.desc}
		if pr.typ == "array<object>" { // a list of steps (distro_desktop actions); providers want the items' type
			sch["type"], sch["items"] = "array", map[string]any{"type": "object"}
		}
		pm[pr.name] = sch
	}
	if required == nil {
		required = []string{}
	}
	t.Function.Parameters = map[string]any{"type": "object", "properties": pm, "required": required}
	registry[name] = def{t, h}
}

// All returns every tool definition, sorted by name.
func All() []llm.Tool {
	names := make([]string, 0, len(registry))
	for n := range registry {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]llm.Tool, 0, len(names))
	for _, n := range names {
		out = append(out, registry[n].tool)
	}
	return out
}

// Run executes a tool call. It never panics: crashes and empty results become plain errors with a fix.
func Run(e *Env, name, rawArgs string) (out string) {
	d, ok := registry[name]
	if !ok {
		return "Error: there is no tool called " + name + ". Use one of the listed tools."
	}
	// 0.40.0: saved secrets are filled in here, right before the handler, and cleaned out of what it returns.
	rawArgs, senv, scrub, refused := e.fillSecrets(name, rawArgs)
	if refused != "" {
		return refused
	}
	if len(senv) > 0 {
		ec := *e
		ec.Ctx = WithEnv(e.ctx(), senv)
		e = &ec
	}
	if e != nil && e.Secrets != nil {
		defer func() { out = e.scrubOut(out, scrub) }()
	}
	a := args{}
	if strings.TrimSpace(rawArgs) != "" {
		if err := json.Unmarshal([]byte(rawArgs), &a); err != nil {
			return "Error in " + name + ": the arguments weren't valid JSON (" + err.Error() + "). Call it again with a JSON object."
		}
	}
	if !core[name] && !hidden[name] && name != "find_tools" {
		Activate(e.conv(), name) // called by exact name: keep it on for this conversation
	}
	defer func() {
		if r := recover(); r != nil {
			out = fmt.Sprintf("Error in %s: %v\nFix: check the arguments and try again, or take a different approach.", name, r)
		}
	}()
	out = e.wsShow(d.run(e, a))
	if strings.TrimSpace(out) == "" {
		out = name + " finished with no output."
	}
	if len(out) > 30000 {
		out = out[:14000] + "\n…[" + fmt.Sprint(len(out)-28000) + " chars cut]…\n" + out[len(out)-14000:]
	}
	return out
}

// ---------- paths ----------

func expand(e *Env, path string) string {
	if root, cwd := e.wsRoot(); root != "" {
		return wsExpand(root, cwd, path)
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return e.Shell.Cwd()
	}
	if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		h, _ := os.UserHomeDir()
		path = filepath.Join(h, path[1:])
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(e.Shell.Cwd(), path)
	}
	return filepath.Clean(path)
}

// inside reports whether path is in root once both are resolved through symlinks (v0.19.15):
// a picked folder that is itself a symlink (~/work -> /data/work) still holds its files,
// however the path is written, and a symlink inside it that points elsewhere (~/work/etc -> /etc)
// does not make what it points at count as inside.
func inside(root, path string) bool {
	if strings.TrimSpace(root) == "" {
		return false
	}
	return within(realPath(root), realPath(path))
}

// within is the plain path test, no symlinks resolved.
func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// realPath resolves every symlink in p (filepath.EvalSymlinks). A path that does not exist yet
// (a file about to be written) has its deepest existing parent resolved and the rest put back.
func realPath(p string) string {
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	dir, rest := p, ""
	for i := 0; i < 64; i++ {
		parent := filepath.Dir(dir)
		rest = filepath.Join(filepath.Base(dir), rest)
		if parent == dir {
			return p
		}
		dir = parent
		if r, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(r, rest)
		}
	}
	return p
}

// Shown is path as the user knows it: a path inside the picked folder is written under the
// folder exactly as they picked it (~/work/report.md), not under where a symlink leads
// (/data/work/report.md). Anything else is shown as it is.
func (e *Env) Shown(path string) string {
	if e.wsInside(path) {
		return e.wsShow(path)
	}
	if e == nil || strings.TrimSpace(e.Root) == "" {
		return path
	}
	root := filepath.Clean(e.Root)
	if within(root, filepath.Clean(path)) {
		return path // already written under the picked folder
	}
	rr, rp := realPath(root), realPath(path)
	if !within(rr, rp) {
		return path
	}
	if rel, err := filepath.Rel(rr, rp); err == nil {
		if rel == "." {
			return root
		}
		return filepath.Join(root, rel)
	}
	return path
}

func (e *Env) ask(title, detail string) bool {
	if e.Yolo {
		return true
	}
	return e.ConfirmIn(title, detail)
}

// ConfirmIn asks through ConfirmCtx with this call's context when there is one, else through Confirm (nil = no).
func (e *Env) ConfirmIn(title, detail string) bool {
	if e == nil {
		return false
	}
	if e.ConfirmCtx != nil {
		return e.ConfirmCtx(e.ctx(), title, detail)
	}
	if e.Confirm == nil {
		return false
	}
	return e.Confirm(title, detail)
}

func (e *Env) status(s string) {
	if e.Status != nil {
		e.Status(s)
	}
}

func dataDir(sub string) string {
	d := filepath.Join(config.Dir(), sub)
	_ = os.MkdirAll(d, 0o700)
	return d
}

func isWindows() bool { return runtime.GOOS == "windows" }

// Names lists every tool name (for repairing a model's tool calls).
func Names() []string {
	out := make([]string, 0, len(registry))
	for n := range registry {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// LocalPath resolves a tool's path argument the way file tools do (~, relative to the
// shell's folder, a workspace instance's folder on this computer).
func (e *Env) LocalPath(path string) (string, bool) {
	if e == nil || e.Shell == nil {
		return "", false
	}
	return expand(e, path), true
}
