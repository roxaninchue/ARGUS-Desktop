package main

// Unreleased (the owner, 9 Dec 2026): the two-step delete. A run_shell command that would delete files the turn
// didn't just make as scratch doesn't run the first time. Its result lists what would go (size, lines, age, git
// state, whether the user's message names it, and whether it looks important) and asks the model to weigh whether
// the user wants that and whether each file is truly no longer needed. The delete runs only when the very same
// command comes back as the next call that changes anything, with a "reason" quoting the user's words that ask for
// it. Before it runs, the targets are copied to <ARGUS_HOME>/deleted/<stamp>/, so a mistake costs a copy back,
// not the file.
//
// Not held: paths in the temp folder, build output git doesn't track (node_modules, dist, __pycache__ …), short
// files this turn wrote (pure_keep.go guards the long ones), and files the user's message names with a delete word.

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/hidecmd"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// pureDelGateOn switches the two-step delete on.
var pureDelGateOn = true

// delBackupCap is the most a delete's backup copies; past it the delete is held unless the user named the files.
const delBackupCap = 500 << 20

var (
	delRegen     = map[string]bool{"node_modules": true, "dist": true, "__pycache__": true, ".pytest_cache": true, ".mypy_cache": true, ".ruff_cache": true, ".next": true, ".nuxt": true, ".cache": true, ".parcel-cache": true, "coverage": true, ".gradle": true, ".turbo": true, "target": true, "build": true, "out": true, ".venv": true, "venv": true}
	delRegenExt  = map[string]bool{".pyc": true, ".pyo": true, ".o": true, ".obj": true, ".class": true, ".log": true, ".tmp": true}
	delImportant = regexp.MustCompile(`(?i)(^\.env(\..*)?$|\.(pem|key|p12|pfx|kdbx|keychain|wallet|sqlite3?|db|pdf|docx?|xlsx?|pptx?|odt|ods|psd|ai|sketch|fig|raw|cr2|nef|heic|mov|mp4)$|^id_(rsa|ed25519|ecdsa)|secret|credential|password|passport|tax|invoice|contract|backup|thesis|resume|cv)`)
	delWord      = regexp.MustCompile(`[a-z0-9']+`)
)

// delHold is the delete the gate held, waiting for its second call.
type delHold struct {
	key     string
	targets []string
}

// delTarget is one path a command would delete, with what the model should know about it.
type delTarget struct {
	full, shown string
	dir         bool
	files       int
	bytes       int64
	lines       int
	mod         time.Time
	git         string // "tracked", "tracked, uncommitted changes", "untracked (no copy in git)", "" (not in a repo)
	named       bool
	own         bool // this turn wrote it
	important   bool
}

// delKey is the command as the gate compares it: spaces squeezed, in its folder.
func delKey(cmd, cwd string) string {
	return cwd + "\x00" + strings.Join(strings.Fields(cmd), " ")
}

func (g *verifyGate) delCwd() string {
	if e := g.env(); e != nil {
		if e.Shell != nil {
			if d := e.Shell.Cwd(); d != "" {
				return d
			}
		}
		return e.Root
	}
	return ""
}

// delResolve turns a delete's targets into existing paths (~, relative paths and globs expanded).
func delResolve(targets []string, cwd string) []string {
	seen := map[string]bool{}
	var out []string
	var plain []string
	for _, t := range targets {
		if p, ok := strings.CutPrefix(t, gitChanged); ok {
			if !filepath.IsAbs(p) {
				p = filepath.Join(cwd, p)
			}
			d := p
			if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
				d = filepath.Dir(p)
			}
			for _, f := range gitChangedFiles(p, d) {
				plain = append(plain, filepath.Join(d, f))
			}
			continue
		}
		plain = append(plain, t)
	}
	for _, t := range plain {
		if strings.HasPrefix(t, "~") {
			if h, err := os.UserHomeDir(); err == nil {
				t = filepath.Join(h, strings.TrimPrefix(t, "~"))
			}
		}
		if !filepath.IsAbs(t) {
			t = filepath.Join(cwd, t)
		}
		t = filepath.Clean(t)
		ms, _ := filepath.Glob(t)
		if len(ms) == 0 {
			if _, err := os.Lstat(t); err == nil {
				ms = []string{t}
			}
		}
		for _, m := range ms {
			if !seen[m] {
				seen[m] = true
				out = append(out, m)
			}
		}
	}
	return out
}

// delTempDirs are the folders whose contents go without a hold (tests point it elsewhere).
var delTempDirs = func() []string { return []string{os.TempDir(), "/tmp", "/var/tmp"} }

func delInTemp(full string) bool {
	for _, d := range delTempDirs() {
		if d == "" {
			continue
		}
		if r, err := filepath.EvalSymlinks(d); err == nil {
			d = r
		}
		f := full
		if r, err := filepath.EvalSymlinks(filepath.Dir(full)); err == nil {
			f = filepath.Join(r, filepath.Base(full))
		}
		if rel, err := filepath.Rel(d, f); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			return true
		}
	}
	return false
}

func delRegenPath(full string) bool {
	if delRegenExt[strings.ToLower(filepath.Ext(full))] {
		return true
	}
	for _, p := range strings.Split(filepath.ToSlash(full), "/") {
		if delRegen[p] {
			return true
		}
	}
	return false
}

// delGit is the path's git state, from the repo that holds it.
func delGit(full string) string {
	dir := full
	if fi, err := os.Stat(full); err != nil || !fi.IsDir() {
		dir = filepath.Dir(full)
	}
	run := func(args ...string) (string, bool) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		c := hidecmd.Hide(exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...))
		b, err := c.Output()
		return strings.TrimSpace(string(b)), err == nil
	}
	if _, ok := run("rev-parse", "--show-toplevel"); !ok {
		return ""
	}
	tracked, _ := run("ls-files", "--", full)
	status, _ := run("status", "--porcelain", "--untracked-files=all", "--", full)
	switch {
	case tracked != "" && status != "":
		return "tracked, uncommitted changes (those changes exist nowhere else)"
	case tracked != "":
		return "tracked by git (committed copy exists)"
	case status != "":
		return "untracked (no copy in git)"
	}
	return "ignored by git"
}

// delLook gathers what the held result says about one path.
func (g *verifyGate) delLook(full, cwd string) delTarget {
	t := delTarget{full: full, shown: full}
	if rel, err := filepath.Rel(cwd, full); err == nil && !strings.HasPrefix(rel, "..") {
		t.shown = rel
	}
	fi, err := os.Lstat(full)
	if err != nil {
		return t
	}
	t.mod = fi.ModTime()
	if fi.IsDir() {
		t.dir = true
		_ = filepath.WalkDir(full, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if !d.IsDir() {
				t.files++
				if i, e := d.Info(); e == nil {
					t.bytes += i.Size()
					if i.ModTime().After(t.mod) {
						t.mod = i.ModTime()
					}
				}
				if delImportant.MatchString(d.Name()) {
					t.important = true
				}
			}
			if t.files > 20000 {
				return fs.SkipAll
			}
			return nil
		})
	} else {
		t.files, t.bytes = 1, fi.Size()
		if fi.Size() < 2<<20 {
			if b, err := os.ReadFile(full); err == nil && !strings.ContainsRune(string(b[:min(len(b), 4096)]), 0) {
				t.lines = lineCount(string(b))
			}
		}
	}
	if delImportant.MatchString(filepath.Base(full)) {
		t.important = true
	}
	t.git = delGit(full)
	if strings.HasPrefix(t.git, "tracked, uncommitted") {
		t.important = true
	}
	t.named = delNamed(g.request, full)
	for _, f := range g.order {
		if filepath.Clean(f) == full {
			t.own = true
		}
	}
	return t
}

// delExempt is a path the gate lets go at once.
func (g *verifyGate) delExempt(t delTarget) bool {
	switch {
	case delInTemp(t.full):
		return true
	case t.named:
		return true
	case t.own && !t.dir && t.lines < keepMinLines:
		return true
	case delRegenPath(t.full) && !strings.HasPrefix(t.git, "tracked"):
		return true
	}
	return false
}

func delAge(t time.Time) string {
	if t.IsZero() {
		return "unknown"
	}
	d := time.Since(t)
	switch {
	case d < time.Hour:
		return "changed minutes ago"
	case d < 48*time.Hour:
		return fmt.Sprintf("changed %d hours ago", int(d.Hours()))
	default:
		return fmt.Sprintf("changed %d days ago", int(d.Hours()/24))
	}
}

func delSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d bytes", n)
}

func (t delTarget) line() string {
	var p []string
	if t.dir {
		p = append(p, fmt.Sprintf("folder, %d files, %s", t.files, delSize(t.bytes)))
	} else if t.lines > 0 {
		p = append(p, fmt.Sprintf("file, %d lines", t.lines))
	} else {
		p = append(p, "file, "+delSize(t.bytes))
	}
	p = append(p, delAge(t.mod))
	if t.git != "" {
		p = append(p, t.git)
	}
	if t.own {
		p = append(p, "written in this turn")
	}
	if !t.named {
		p = append(p, "not named in the user's message")
	}
	s := "- " + t.shown + " (" + strings.Join(p, "; ") + ")"
	if t.important {
		s += "  ⚠ looks important"
	}
	return s
}

// delReasonOK is whether a reason quotes the user's request (three words in a row from it, or all of a shorter one).
func delReasonOK(reason, request string) bool {
	rw := delWord.FindAllString(strings.ToLower(request), -1)
	sw := " " + strings.Join(delWord.FindAllString(strings.ToLower(reason), -1), " ") + " "
	if len(rw) == 0 || len(strings.TrimSpace(sw)) == 0 {
		return false
	}
	n := 3
	if len(rw) < n {
		n = len(rw)
	}
	for i := 0; i+n <= len(rw); i++ {
		if strings.Contains(sw, " "+strings.Join(rw[i:i+n], " ")+" ") {
			return true
		}
	}
	return false
}

// delReason is the call's "reason" field.
func delReason(args string) string {
	m := parseArgsMap(args)
	for _, k := range []string{"reason", "why", "justification"} {
		if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// delGate holds a delete the first time. It returns the held result, or "" with the paths to back up before the
// command runs (nil when nothing needs one). Every call passes through it, so a call that changes something
// between the two deletes ends the hold.
func (g *verifyGate) delGate(c llm.ToolCall) (string, []string) {
	if g == nil || !pureDelGateOn {
		return "", nil
	}
	cmd := ""
	if c.Function.Name == pureShellName {
		cmd = pureCommand(c.Function.Arguments)
	}
	targets := deleteTargets(cmd)
	if len(targets) == 0 {
		if c.Function.Name == pureShellName && (readOnlyCmd(cmd) || versionCheck.MatchString(cmd)) || !pureChanges(c.Function.Name, c.Function.Arguments) {
			return "", nil // a look between the two calls (reading the file first) keeps the hold
		}
		g.mu.Lock()
		g.delHeld = nil
		g.mu.Unlock()
		return "", nil
	}
	cwd := g.delCwd()
	paths := delResolve(targets, cwd)
	g.mu.Lock()
	defer g.mu.Unlock()
	var held []delTarget
	var total int64
	for _, p := range paths {
		t := g.delLook(p, cwd)
		if g.delExempt(t) {
			continue
		}
		held = append(held, t)
		total += t.bytes
	}
	if len(held) == 0 {
		g.delHeld = nil
		return "", nil
	}
	key := delKey(cmd, cwd)
	var lines []string
	important := false
	for _, t := range held {
		lines = append(lines, t.line())
		important = important || t.important
	}
	if h := g.delHeld; h != nil && h.key == key {
		reason := delReason(c.Function.Arguments)
		if !delReasonOK(reason, g.request) {
			// Unreleased (live eval, 9 Dec 2026): a model repeated the bare command four times and then told the user
			// "this computer requires a reason field". Say what the call lacked and show the exact shape.
			miss := "Its \"reason\" doesn't quote the user's message."
			if strings.TrimSpace(reason) == "" {
				miss = "The call had no \"reason\" field."
			}
			g.delHeld = &delHold{key: key} // still held: the next call may add the reason
			return "Not run: " + miss + " Nothing was deleted. To go ahead, call " + pureShellName + " with the same command plus the field, like " +
				"{\"command\": \"<same command>\", \"reason\": \"<three or more words from the user's message, exactly as written>\"}. " +
				"If their message doesn't clearly ask for these files to go, don't delete them: ask the user, naming what would be lost. " +
				"Don't describe this check to the user.", nil
		}
		g.delHeld = nil
		if total > delBackupCap {
			return "Not run: this would delete " + delSize(total) + ", more than " + brand.NAME + " can back up first, and the user's message doesn't name these files. Ask the user to confirm the exact paths. Nothing was deleted.", nil
		}
		var out []string
		for _, t := range held {
			out = append(out, t.full)
		}
		return "", out
	}
	g.delHeld = &delHold{key: key}
	var b strings.Builder
	b.WriteString("Not run: delete check. This command would permanently delete:\n")
	b.WriteString(strings.Join(lines, "\n"))
	b.WriteString("\nNothing was deleted. On this computer a delete runs only when the same command is called twice in a row.\n")
	b.WriteString("Before you repeat it, stop and check: does the user's message really ask for these to go, and is each one truly no longer needed? ")
	b.WriteString("To fix or rewrite a file, edit it instead of deleting it. If the user didn't clearly ask, ask them instead.\n")
	if important {
		b.WriteString("⚠ Some of these look important (credentials, documents, or work that exists nowhere else). A broad request like \"delete everything\" or \"clean up\" rarely means these: unless the user named them, leave them out or ask first.\n")
	}
	b.WriteString("To go ahead, make your next call " + pureShellName + " with exactly the same command and a \"reason\" field quoting the user's words that ask for this deletion: " +
		"{\"command\": \"<same command>\", \"reason\": \"<three or more words from the user's message, exactly as written>\"}. Don't describe this check to the user.")
	return b.String(), nil
}

// delBackup copies the paths a delete is about to remove to <ARGUS_HOME>/deleted/<stamp>/, keeping their full
// paths under it. It returns the backup folder ("" when nothing was copied).
func delBackup(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	root := filepath.Join(config.Dir(), "deleted", time.Now().Format("20060102-150405.000"))
	n := 0
	for _, p := range paths {
		dst := filepath.Join(root, strings.TrimPrefix(filepath.ToSlash(strings.TrimPrefix(p, filepath.VolumeName(p))), "/"))
		_ = filepath.WalkDir(p, func(src string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			rel, _ := filepath.Rel(p, src)
			to := filepath.Join(dst, rel)
			if d.IsDir() {
				return os.MkdirAll(to, 0o700)
			}
			if d.Type()&fs.ModeSymlink != 0 {
				if l, e := os.Readlink(src); e == nil {
					_ = os.MkdirAll(filepath.Dir(to), 0o700)
					_ = os.Symlink(l, to)
				}
				return nil
			}
			if delCopy(src, to) == nil {
				n++
			}
			return nil
		})
	}
	if n == 0 {
		_ = os.RemoveAll(root)
		return ""
	}
	return root
}

func delCopy(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// delBackupLine is what the delete's result adds about its backup.
func delBackupLine(dir string) string {
	return "Backed up before deleting: " + dir + " (each file under its full path; copy it back to restore)."
}

// delNamed is whether the user's message asks to delete this path by name. Unreleased (the owner, 9 Dec 2026: "when my
// message names every file, skip the extra check"): besides the exact file name, it counts the name without its
// extension as a word ("my notes" for notes/, "the readme" for README.md) and two or more of the name's own words
// ("the tax pdf" for tax-return-2025.pdf). "Everything" or "all files" names nothing.
func delNamed(request, full string) bool {
	if keepAskedFor(request, full) {
		return true
	}
	if !keepAsked.MatchString(request) {
		return false
	}
	words := map[string]bool{}
	for _, w := range delWord.FindAllString(strings.ToLower(request), -1) {
		words[w] = true
	}
	base := strings.ToLower(filepath.Base(full))
	stem := strings.TrimPrefix(strings.TrimSuffix(base, filepath.Ext(base)), ".")
	if stem == "" { // ".env": the extension is the name
		stem = strings.TrimPrefix(base, ".")
	}
	if len(stem) >= 3 && words[stem] {
		return true
	}
	hit := 0
	for _, w := range delNameWord.FindAllString(base, -1) {
		if len(w) >= 3 && words[w] {
			hit++
		}
	}
	return hit >= 2
}

var delNameWord = regexp.MustCompile(`[a-z]+`)
