package main

// Composer modes (v0.5): Work mode Plan / Build and Approval mode Auto / Autopilot.
//
//   Plan       read + scout only: the tool list is filtered and any other call is refused.
//   Build      every tool (the old behaviour).
//   Auto       dangerous actions still show a confirm card (danger classification in tools).
//   Autopilot  no confirm cards; a hard blocklist of catastrophic actions stays blocked;
//              questions to the user get an automatic "decide yourself" reply; the run is
//              bounded by a step and time budget and the daily spend cap.

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// ComposerPrefs live in desktop.json under "composer".
type ComposerPrefs struct {
	WorkMode  string `json:"work_mode"`         // build (default) | plan
	Approval  string `json:"approval"`          // ask (default, 0.31.0) | auto | autopilot (shown as Full access)
	Migrated  bool   `json:"migrated"`          // the old auto_approve switch was read once
	Ask0310   bool   `json:"ask_0310"`          // 0.31.0: Auto became Ask once, when the terminal came back
	KeyWork   string `json:"key_work"`          // default ctrl+tab (cycles Plan/Build while typing)
	KeyAppr   string `json:"key_approval"`      // default shift+tab (toggles Auto/Autopilot while typing)
	KeyMic    string `json:"key_mic"`           // default ctrl+shift+m (voice input)
	APSteps   int    `json:"autopilot_steps"`   // default 150
	APMinutes int    `json:"autopilot_minutes"` // default 45
	STTEngine string `json:"stt_engine"`        // local (default) | groq | openai
	STTModel  string `json:"stt_model"`         // base (default) | small
	STTLang   string `json:"stt_lang"`          // auto (default) or a language code
}

// AutoReply is what Autopilot answers when the agent asks the user something.
const AutoReply = "The user is away and can't answer. Make the decision yourself pragmatically, based on your understanding and best practice, note the assumption, and continue. If the task is already done and verified, don't start new work: finish with your summary and the assumptions you made."

// emit sends an event to the UI (a variable so tests can run without a window).
var emit = func(ctx context.Context, ev string, data ...any) {
	if ctx != nil && ctx.Value("frontend") != nil {
		wr.EventsEmit(ctx, ev, data...)
	}
}

const autoPrefix = "[Autopilot] "

func (c *ComposerPrefs) defaults() {
	if c.WorkMode != "plan" {
		c.WorkMode = "build"
	}
	if c.Approval != "autopilot" && c.Approval != "auto" {
		c.Approval = "ask"
	}
	if c.KeyWork == "" {
		c.KeyWork = "ctrl+tab"
	}
	if c.KeyAppr == "" {
		c.KeyAppr = "shift+tab"
	}
	if c.KeyMic == "" {
		c.KeyMic = "ctrl+shift+m"
	}
	if c.APSteps <= 0 {
		c.APSteps = 150
	}
	if c.APMinutes <= 0 {
		c.APMinutes = 45
	}
	if c.STTEngine == "" {
		c.STTEngine = "local"
	}
	if c.STTModel == "" {
		c.STTModel = "base"
	}
	if c.STTLang == "" {
		c.STTLang = "auto"
	}
}

// migrateComposer runs once at startup. The old AUTO-APPROVE switch (config auto_approve,
// shared with the CLI) maps to Auto either way: true keeps its old meaning only in the
// CLI; the desktop starts safe and Autopilot is always an explicit choice.
func (a *App) migrateComposer() {
	c := &a.prefs.Composer
	if !c.Migrated {
		c.Approval = "ask"
		c.WorkMode = "build"
		c.Migrated = true
		c.Ask0310 = true
		c.defaults()
		a.savePrefs()
		return
	}
	if !c.Ask0310 {
		// 0.31.0 (Finn, 2 Dec 2026): the terminal comes back asking before every command. Auto (the old default) becomes
		// Ask once; Full access, an explicit choice, stays.
		if c.Approval != "autopilot" {
			c.Approval = "ask"
		}
		c.Ask0310 = true
		c.defaults()
		a.savePrefs()
		return
	}
	c.defaults()
}

func (a *App) workMode() string { a.mu.Lock(); defer a.mu.Unlock(); return a.prefs.Composer.WorkMode }
func (a *App) approval() string { a.mu.Lock(); defer a.mu.Unlock(); return a.prefs.Composer.Approval }

// ModeView is what the composer shows.
type ModeView struct {
	WorkMode string `json:"work_mode"`
	Approval string `json:"approval"`
}

func (a *App) modeView() ModeView { return ModeView{a.workMode(), a.approval()} }

// Modes is what the composer shows on start.
func (a *App) Modes() ModeView { a.waitReady(); return a.modeView() }

func (a *App) emitModes() {
	if a.ctx != nil {
		emit(a.ctx, "modes", a.modeView())
	}
}

// SetWorkMode switches Plan / Build (takes effect from the next model step).
func (a *App) SetWorkMode(m string) ModeView {
	if m != "plan" {
		m = "build"
	}
	a.mu.Lock()
	a.prefs.Composer.WorkMode = m
	a.mu.Unlock()
	a.savePrefs()
	a.emitModes()
	return ModeView{a.workMode(), a.approval()}
}

// SetApprovalMode switches Ask / Auto / Full access (autopilot) (takes effect immediately, also mid-run).
func (a *App) SetApprovalMode(m string) ModeView {
	if m != "autopilot" && m != "auto" {
		m = "ask" // 0.31.0: Ask, Auto, Full access
	}
	a.mu.Lock()
	a.prefs.Composer.Approval = m
	a.mu.Unlock()
	a.savePrefs()
	a.emitModes()
	return ModeView{a.workMode(), a.approval()}
}

// SetComposerPrefs saves the remappable keys, the Autopilot budget and voice settings.
func (a *App) SetComposerPrefs(c ComposerPrefs) ComposerPrefs {
	a.mu.Lock()
	old := a.prefs.Composer
	c.Migrated = true
	if c.WorkMode == "" {
		c.WorkMode = old.WorkMode
	}
	if c.Approval == "" {
		c.Approval = old.Approval
	}
	c.KeyWork, c.KeyAppr, c.KeyMic = normKey(c.KeyWork), normKey(c.KeyAppr), normKey(c.KeyMic)
	c.defaults()
	a.prefs.Composer = c
	a.mu.Unlock()
	a.savePrefs()
	a.emitModes()
	return c
}

func normKey(k string) string {
	k = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(k), " ", ""))
	if k == "alt+tab" { // the OS window switcher on Windows and most Linux desktops: never capturable
		return "ctrl+tab"
	}
	return k
}

// ---------------- Plan mode ----------------

// planTools are the read + scout tools. see_screen / screen_read come from the screen-vision
// work and are allowed when they exist.
var planTools = map[string]bool{
	"file_read": true, "file_list": true, "file_search": true,
	"file_inventory": true, "file_plan": true, // 0.26.3: read-only, a tidy-up can be planned in Plan
	"web_search": true, "fetch_page": true, "system_info": true,
	"git":     true, // read-only subcommands only (planGit)
	"job_log": true, "use_skill": true, "load_skill": true,
	"recall": true, "find_tools": true, // searching memory / turning tools on changes nothing (Plan still filters what find_tools turns on)
	"see_screen": true, "screen_read": true, "read_screen": true, "screen_info": true,
	"notify":      true, // a notification changes nothing on disk
	"list_agents": true, // background agents: Plan may look, not start or steer them
	// Specialists: a Plan lead may brief Plan specialists (they only scout) and steer
	// them; apply_specialist changes files, so it waits for Build.
	"dispatch_specialist": true, "check_specialist": true, "message_specialist": true, "cancel_specialist": true,
}

var gitReadOnly = map[string]bool{
	"status": true, "diff": true, "log": true, "show": true, "blame": true, "annotate": true, "shortlog": true, "describe": true,
	"rev-parse": true, "rev-list": true, "ls-files": true, "ls-tree": true, "ls-remote": true, "cat-file": true, "grep": true,
	"show-ref": true, "show-branch": true, "name-rev": true, "merge-base": true, "for-each-ref": true, "count-objects": true,
	"whatchanged": true, "version": true, "cherry": true, "range-diff": true, "check-ignore": true, "check-attr": true,
	"diff-tree": true, "diff-files": true, "diff-index": true, "verify-commit": true, "verify-tag": true, "fsck": true,
	"--version": true,
}

// gitClass is what a git call does, from its arguments (after "git"), and a short why for the card. Anything it
// doesn't know (an alias, a new subcommand) is a change.
func gitClass(argv []string) (class, why string) {
	i := 0
	forced := false // -c and the like can make any subcommand run a program
	for i < len(argv) && strings.HasPrefix(argv[i], "-") {
		a := argv[i]
		switch {
		case a == "-C" || a == "--git-dir" || a == "--work-tree" || a == "--namespace":
			i += 2
			continue
		case a == "--no-pager" || a == "-P" || a == "--paginate" || a == "-p" || a == "--bare" || a == "--no-replace-objects" ||
			strings.HasPrefix(a, "--git-dir=") || strings.HasPrefix(a, "--work-tree=") || strings.HasPrefix(a, "--namespace="):
		case a == "--version":
			return gitRead, ""
		default: // -c key=value, --exec-path, --config-env …
			forced = true
			if a == "-c" || a == "--config-env" {
				i++
			}
		}
		i++
	}
	if i >= len(argv) {
		if forced {
			return gitChange, ""
		}
		return gitRead, "" // "git" alone prints its help
	}
	sub, rest := strings.ToLower(argv[i]), argv[i+1:]
	read := func() (string, string) {
		if forced {
			return gitChange, ""
		}
		return gitRead, ""
	}
	pos := positional(rest)
	switch sub {
	case "diff", "log", "show", "whatchanged", "range-diff":
		if hasFlag(rest, "--output", "--ext-diff", "--no-index") { // --no-index compares any two paths on the disk
			return gitChange, ""
		}
		return read()
	case "grep":
		// -O / --open-files-in-pager runs the program it names (or the configured pager) on the matching files.
		for _, a := range rest {
			if strings.HasPrefix(a, "-O") || a == "--open-files-in-pager" || strings.HasPrefix(a, "--open-files-in-pager=") || a == "--no-index" {
				return gitChange, ""
			}
		}
		return read()
	case "fsck":
		if hasFlag(rest, "--lost-found") { // writes .git/lost-found
			return gitChange, ""
		}
		return read()
	case "pull", "fetch", "clone":
		return gitRemote, "This talks to a remote; pull also merges into the current branch."
	case "branch":
		switch {
		case hasFlag(rest, "-D", "-M", "-C", "--force", "-f") || (hasFlag(rest, "--delete", "-d") && hasFlag(rest, "-r", "--remotes")):
			return gitDiscard, "This can delete a branch with commits that aren't merged anywhere."
		case hasFlag(rest, "-d", "--delete", "-m", "--move", "-c", "--copy", "-u", "--set-upstream-to", "--unset-upstream", "--edit-description", "-t", "--track"):
			return gitChange, ""
		case hasFlag(rest, "--list", "-l", "--show-current", "--contains", "--no-contains", "--merged", "--no-merged", "--points-at") || len(pos) == 0:
			return read()
		}
		return gitChange, ""
	case "tag":
		if hasFlag(rest, "-d", "--delete") {
			return gitChange, ""
		}
		if len(pos) == 0 || hasFlag(rest, "-l", "--list", "--contains", "--points-at", "--merged", "--no-merged", "-v", "--verify") {
			return read()
		}
		return gitChange, ""
	case "remote":
		if len(pos) == 0 || pos[0] == "show" || pos[0] == "get-url" {
			return read()
		}
		return gitRemote, "This changes the repository's remotes."
	case "stash":
		if len(pos) > 0 && (pos[0] == "list" || pos[0] == "show") {
			return read()
		}
		if len(pos) > 0 && (pos[0] == "drop" || pos[0] == "clear") {
			return gitDiscard, "Stashed changes that are dropped can't be got back."
		}
		return gitChange, ""
	case "config":
		if hasFlag(rest, "--get", "--get-all", "--get-regexp", "--list", "-l", "--get-urlmatch", "--show-origin", "--show-scope") && !hasFlag(rest, "--unset", "--unset-all", "--add", "--replace-all", "--remove-section", "--rename-section", "--edit", "-e") {
			if strings.Contains(strings.ToLower(strings.Join(rest, " ")), "credential") {
				return gitChange, ""
			}
			return read()
		}
		return gitChange, ""
	case "worktree":
		if len(pos) > 0 && pos[0] == "list" {
			return read()
		}
		if hasFlag(rest, "--force", "-f") {
			return gitDiscard, "This can remove a worktree with changes that aren't committed."
		}
		return gitChange, ""
	case "reflog":
		if len(pos) == 0 || pos[0] == "show" {
			return read()
		}
		return gitDiscard, "This rewrites the reflog, the record that lets lost commits be found."
	case "notes":
		if len(pos) == 0 || pos[0] == "list" || pos[0] == "show" {
			return read()
		}
		return gitChange, ""
	case "submodule":
		if len(pos) == 0 || pos[0] == "status" || pos[0] == "summary" {
			return read()
		}
		if pos[0] == "deinit" && hasFlag(rest, "-f", "--force") {
			return gitDiscard, "This removes a submodule's working tree with any changes in it."
		}
		return gitChange, ""
	case "clean":
		if hasFlag(rest, "-n", "--dry-run") && !hasFlag(rest, "-f", "--force") {
			return read()
		}
		return gitDiscard, "This deletes files git doesn't track; they can't be got back."
	case "reset":
		if hasFlag(rest, "--hard", "--merge", "--keep") {
			return gitDiscard, "This discards changes that aren't committed."
		}
		return gitChange, ""
	case "checkout":
		if hasFlag(rest, "-f", "--force", "--ours", "--theirs", "-B", "--overwrite-ignore", "--discard-changes") || hasFlag(rest, "--") || contains(pos, ".") || hasFlag(rest, "-p", "--patch") {
			return gitDiscard, "This can overwrite changes in the working folder that aren't committed."
		}
		return gitChange, ""
	case "switch":
		if hasFlag(rest, "-f", "--force", "--discard-changes", "-C", "--force-create") {
			return gitDiscard, "This can discard changes that aren't committed."
		}
		return gitChange, ""
	case "restore":
		if hasFlag(rest, "--staged", "-S") && !hasFlag(rest, "--worktree", "-W") {
			return gitChange, ""
		}
		return gitDiscard, "This replaces files in the working folder; changes in them that aren't committed are lost."
	case "rm":
		if hasFlag(rest, "-f", "--force") {
			return gitDiscard, "This deletes files with changes that aren't committed."
		}
		return gitChange, ""
	case "push":
		if hasFlag(rest, "-f", "--force", "--force-with-lease", "--force-if-includes", "--mirror", "-d", "--delete", "--prune") {
			return gitDiscard, "This can delete or overwrite commits on the remote."
		}
		for _, p := range pos {
			if strings.HasPrefix(p, "+") || strings.HasPrefix(p, ":") {
				return gitDiscard, "This can delete or overwrite commits on the remote."
			}
		}
		return gitRemote, "This sends commits to a remote."
	case "update-ref":
		if hasFlag(rest, "-d") {
			return gitDiscard, "This deletes a ref."
		}
		return gitChange, ""
	case "gc", "prune":
		if sub == "prune" || hasFlag(rest, "--prune", "--aggressive") {
			return gitDiscard, "This deletes unreachable objects; lost commits can't be found after it."
		}
		return gitChange, ""
	case "filter-branch", "filter-repo", "replace":
		return gitDiscard, "This rewrites history."
	case "send-email", "request-pull", "daemon", "instaweb", "svn", "p4", "cvsexportcommit", "archimport":
		return gitRemote, "This talks to another system."
	case "credential", "credential-store", "credential-cache", "help":
		return gitChange, ""
	}
	if strings.HasPrefix(sub, "credential") {
		return gitChange, ""
	}
	if hasFlag(rest, "--output", "-o") && (sub == "diff" || sub == "log" || sub == "show") {
		return gitChange, ""
	}
	if gitReadOnly[sub] {
		return read()
	}
	return gitChange, ""
}

// hasFlag is true for a flag in rest ("-l", "--list", "--list=x", or a bundled -fl).
func hasFlag(rest []string, flags ...string) bool {
	for _, a := range rest {
		for _, f := range flags {
			if a == f || (strings.HasPrefix(f, "--") && strings.HasPrefix(a, f+"=")) {
				return true
			}
			// short flags bundled: -fd has f and d
			if len(f) == 2 && f[0] == '-' && f[1] != '-' && len(a) > 2 && a[0] == '-' && a[1] != '-' && strings.ContainsRune(a[1:], rune(f[1])) {
				return true
			}
		}
	}
	return false
}

// positional is the arguments that aren't flags.
func positional(rest []string) []string {
	var out []string
	for _, a := range rest {
		if !strings.HasPrefix(a, "-") {
			out = append(out, a)
		}
	}
	return out
}

// planGit is "" when a git argument string only reads.
func planGit(raw string) string {
	class, why := gitClass(strings.Fields(raw))
	if class == gitRead {
		return ""
	}
	if why != "" {
		return why
	}
	return "git changes the repository"
}

// The classes gitClass sorts a call into: read only, a change, a remote call, or one that can lose work.
const (
	gitRead    = "read"
	gitChange  = "change"
	gitRemote  = "remote"
	gitDiscard = "discard"
)

// modeTools filters the tool list for the current work mode.
func (a *App) modeTools(all []llm.Tool) []llm.Tool {
	all = a.lowDataTools(all)
	if a.workMode() != "plan" {
		return all
	}
	var out []llm.Tool
	for _, t := range all {
		if a.planAllows(t.Function.Name) {
			out = append(out, t)
		}
	}
	return out
}

// planAllows: Argus's read/scout tools, plus connector tools that only read.
func (a *App) planAllows(name string) bool {
	return planTools[name] || (a.conn != nil && a.conn.ReadOnly(name))
}

// modeBlock is the reason a call is refused in the current mode ("" = allowed).
func (a *App) modeBlock(name, rawArgs string) string {
	if a.workMode() != "plan" {
		return ""
	}
	why := a.planBlock(name, rawArgs)
	if why == "" {
		return ""
	}
	return "Refused: " + brand.NAME + " is in PLAN mode (read and scout only) and " + why + ". Don't retry it. Finish investigating with read-only tools, then present the plan: the exact changes and commands you would run. The user switches to Build (Ctrl+Tab) to let you carry it out."
}

// planBlock is why Plan refuses a call ("" = allowed), for the lead and its agents.
func (a *App) planBlock(name, rawArgs string) string {
	why := ""
	if !a.planAllows(name) {
		why = name + " can change things"
	} else if name == "git" {
		var args map[string]any
		_ = json.Unmarshal([]byte(rawArgs), &args)
		s, _ := args["args"].(string)
		if s == "" {
			s, _ = args["command"].(string)
		}
		why = planGit(s)
	}
	return why
}

// ---------------- Autopilot ----------------

// catastrophic matches actions Autopilot never takes, even though it confirms nothing else.
var catastrophic = regexp.MustCompile(`(?i)(\bmkfs(\.\w+)?\b|\bdd\s+[^|;&]*of=/dev/|\bformat(\.com)?\s+[a-z]:|\bdiskpart\b|\bClear-Disk\b|\bInitialize-Disk\b|\bFormat-Volume\b|\bwipefs\b|\bsgdisk\s+(-Z|--zap)|\bfdisk\b|\bparted\b|>\s*/dev/(sd|nvme|disk|hd)|:\(\)\s*\{\s*:\s*\|\s*:\s*&\s*\}|\bchmod\s+-R\s+0?777\s+/(\s|$)|\bchown\s+-R\s+\S+\s+/(\s|$)|\brm\s+(-[a-z]*\s+)*-[a-z]*r[a-z]*\s+(-[a-z]+\s+)*(/|/\*|~|~/|~/\*|\$HOME|\$HOME/\*|/home|/Users|/etc|/usr|/boot|/var|C:\\?|C:\\Windows|C:\\Users)(\s|$|")|Remove-Item\b.*-Recurse.*\s([A-Z]:\\?|~|\$HOME|\$env:USERPROFILE|C:\\Users|C:\\Windows)(\s|$|")|\brd\s+/s\s+.*[A-Z]:\\(\s|$)|\bdel\s+/[sfq].*[A-Z]:\\\*|\bbcdedit\b|\bvssadmin\s+delete\b|\breg\s+delete\s+HK(LM|EY_LOCAL_MACHINE)\b)`)

// catastrophicPath is true for deleting a disk root, the home folder or one of its parents.
func catastrophicPath(p string) bool {
	p = strings.TrimSpace(p)
	if p == "" || strings.ContainsAny(p, "\n") {
		return false
	}
	home, _ := os.UserHomeDir()
	if strings.HasPrefix(p, "~") {
		p = filepath.Join(home, strings.TrimLeft(p[1:], `/\`))
	}
	if !filepath.IsAbs(p) {
		return false
	}
	c := filepath.Clean(p)
	if c == filepath.VolumeName(c)+string(filepath.Separator) || c == "/" {
		return true
	}
	if home != "" {
		h := filepath.Clean(home)
		if eqPath(c, h) {
			return true
		}
		if rel, err := filepath.Rel(c, h); err == nil && !strings.HasPrefix(rel, "..") {
			return true // a parent of the home folder
		}
		for _, d := range []string{".argus", ".ssh", "Desktop", "Documents"} {
			if eqPath(c, filepath.Join(h, d)) {
				return true
			}
		}
	}
	for _, d := range []string{"/etc", "/usr", "/bin", "/boot", "/var", "/System", "/Applications", `C:\Windows`, `C:\Program Files`} {
		if eqPath(c, filepath.Clean(d)) {
			return true
		}
	}
	return false
}

func eqPath(a, b string) bool {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// Catastrophic is the hard-blocklist reason for an action ("" = not on it).
func Catastrophic(title, detail string) string {
	if catastrophic.MatchString(detail) {
		return "it could wipe a disk, the system or your home folder"
	}
	if (strings.HasPrefix(title, "Delete") || strings.Contains(title, "to the Trash")) && catastrophicPath(detail) {
		return "it would delete a disk root, your home folder or a system folder"
	}
	return ""
}

// gate is the tools' confirm hook. Auto shows the confirm card; Autopilot approves
// everything except the hard blocklist, which is refused without asking.
func (a *App) gate(title, detail string) bool {
	if why := Catastrophic(title, detail); why != "" && a.approval() == "autopilot" {
		emit(a.ctx, "ap_blocked", map[string]string{"title": title, "detail": detail, "why": why})
		return false
	}
	if a.approval() == "autopilot" {
		emit(a.ctx, "ap_approved", map[string]string{"title": title, "detail": detail})
		return true
	}
	return a.confirm(title, detail)
}

// autopilotRun holds one run's budget.
type autopilotRun struct {
	on       bool
	started  time.Time
	deadline time.Time
	replies  int
}

func (a *App) startAutopilot(steps int) (autopilotRun, int) {
	r := autopilotRun{on: a.approval() == "autopilot", started: time.Now()}
	if !r.on {
		return r, steps
	}
	a.mu.Lock()
	c := a.prefs.Composer
	a.mu.Unlock()
	r.deadline = r.started.Add(time.Duration(c.APMinutes) * time.Minute)
	emit(a.ctx, "autopilot", map[string]any{"on": true, "steps": c.APSteps, "minutes": c.APMinutes})
	return r, c.APSteps
}

// stop is why Autopilot must end now ("" = keep going).
func (r *autopilotRun) stop(capUSD, spent float64) string {
	if !r.on {
		return ""
	}
	if !r.deadline.IsZero() && time.Now().After(r.deadline) {
		return fmt.Sprintf("Autopilot stopped at its time budget (%s). Say \"continue\" to keep going.", r.deadline.Sub(r.started).Round(time.Minute))
	}
	if capUSD > 0 && spent >= capUSD {
		return fmt.Sprintf("Autopilot stopped: today's spend cap ($%.2f) is reached. Raise it in Settings › Models, or continue tomorrow.", capUSD)
	}
	return ""
}

var questionRe = regexp.MustCompile(`(?i)(\?\s*(\*\*)?\s*$|\b(would you like|do you want|should i|shall i|let me know|which (one|option)|can you (confirm|tell|provide)|could you (confirm|tell|provide)|please (confirm|choose|provide|tell))\b)`)

// asksUser is true when a reply that ran no tools ends by asking the user something.
func asksUser(text string) bool {
	t := strings.TrimSpace(text)
	if t == "" {
		return false
	}
	lines := strings.Split(t, "\n")
	tail := ""
	for i := len(lines) - 1; i >= 0 && len(tail) < 400; i-- {
		tail = lines[i] + "\n" + tail
		if strings.TrimSpace(lines[i]) != "" && len(tail) > 80 {
			break
		}
	}
	return questionRe.MatchString(strings.TrimSpace(tail))
}

// autoReply answers the agent's question for the away user (at most 8 times per run).
func (a *App) autoReply(s *session, r *autopilotRun, text string) bool {
	if !r.on || r.replies >= 8 || a.approval() != "autopilot" || !asksUser(text) {
		return false
	}
	r.replies++
	a.mu.Lock()
	s.hist = append(s.hist, llm.Message{Role: "user", Content: autoPrefix + AutoReply})
	a.mu.Unlock()
	a.temit(s, "autoreply", AutoReply)
	return true
}

// modeLine tells the model which modes are on.
func (a *App) modeLine() string {
	var b strings.Builder
	b.WriteString("\nMODE\n")
	if a.workMode() == "plan" {
		b.WriteString("- PLAN (read + scout only). You can read files, list and search folders, search and read the web, run read-only git and check the system. You cannot write, edit or delete files, run shell commands, run code or install anything: such calls are refused. Investigate, then give a clear plan: what you found, the exact changes (files and edits) and the commands you would run, and the risks. The user switches to Build to let you do it.\n")
	} else {
		b.WriteString("- BUILD: full access (read, write code, shell, installs).\n")
	}
	if a.approval() == "autopilot" {
		b.WriteString("- AUTOPILOT: the user is away. Don't stop to ask questions or wait for approval; make reasonable decisions using best practice, note each assumption, and keep going until the task is fully done and verified. Actions that could wipe a disk, the system or the home folder are blocked: never attempt them. Finish with a short summary and the assumptions you made.\n")
	} else {
		b.WriteString("- AUTO approval: risky actions show the user a confirm card first.\n")
	}
	return b.String()
}
