package tools

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
)

// 0.25.3 (Finn, 2026-11-30): "it claimed done without testing what it could before confirming".
// Proof watches a run's tool calls. A change (a file written or edited, a program installed, a
// write-only shell line) leaves the work untested until something after it actually checks it:
// a command that runs it, a request to it, a page read back. Changing something runnable (a
// script, code, a file made executable) needs a real run, not just reading the file back. A check
// whose result failed leaves it untested too. The run loops ask Untested() before they accept a
// final reply, and send the model back once with VerifyNote to test and fix it.
type Proof struct {
	changes  int
	pending  bool // changed since the last good check
	runnable bool // what changed since then needs running, not just reading
	failed   bool // the last check after the change failed
	other    bool // something other than a web page (html, css, svg) changed since the last good check
}

// pagePath: a web page or its stylesheet, which Design can show.
func pagePath(p string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(p))) {
	case ".html", ".htm", ".css", ".svg":
		return true
	}
	return false
}

// PagesOnly: what is still untested is only web pages (the app can check those itself by
// drawing them in Design).
func (p *Proof) PagesOnly() bool { return p != nil && p.pending && !p.failed && !p.other }

// Checked records a good check the app made itself (a page drawn in Design).
func (p *Proof) Checked() {
	if p != nil {
		p.pending, p.runnable, p.failed, p.other = false, false, false, false
	}
}

// runnableExt are files a person runs (or that run as part of a program).
var runnableExt = map[string]bool{
	".sh": true, ".bash": true, ".zsh": true, ".fish": true, ".ps1": true, ".bat": true, ".cmd": true,
	".py": true, ".js": true, ".mjs": true, ".cjs": true, ".ts": true, ".tsx": true, ".jsx": true,
	".go": true, ".rs": true, ".rb": true, ".php": true, ".pl": true, ".lua": true, ".java": true,
	".kt": true, ".c": true, ".cc": true, ".cpp": true, ".h": true, ".cs": true, ".swift": true,
	".html": true, ".vue": true, ".svelte": true, ".css": true, ".sql": true, ".service": true,
	".toml": true, ".yaml": true, ".yml": true, ".json": true, "": true,
}

// runnablePath: a script, source file, config a program reads, or anything in a bin folder.
func runnablePath(p string) bool {
	p = strings.ToLower(strings.TrimSpace(p))
	if p == "" {
		return false
	}
	if strings.Contains(p, "/bin/") || strings.Contains(p, `\bin\`) {
		return true
	}
	base := filepath.Base(p)
	switch base {
	case "makefile", "dockerfile", "justfile", "procfile":
		return true
	}
	if strings.HasPrefix(base, ".") {
		return false // dotfiles: read back is enough
	}
	return runnableExt[filepath.Ext(base)]
}

// writeOnlyLine is a shell segment that only changes files (it proves nothing by itself).
var writeOnlyLine = regexp.MustCompile(`^(sudo\s+)?(mkdir|chmod|chown|cp|mv|ln|touch|rm|rmdir|cat\s*>|tee|sed\s+-i|install\s+-|unzip|tar\s+-?x\w*)(\s|$)`)

// neutralLine changes nothing and checks nothing on its own (echo without a redirect, cd, setting a variable).
var neutralLine = regexp.MustCompile(`^(echo|printf|cd|exp` + `ort|set|true|:|sleep)(\s|$)`)

// installLine is a package install: a change, never a check.
var installLine = regexp.MustCompile(`^(sudo\s+)?(apt(-get)?|dnf|yum|pacman|apk|brew|pip3?|pipx|npm|pnpm|yarn|bun|cargo|go|gem|winget|choco|scoop)\s+(install|add|i|get|-S)(\s|$)`)

var (
	heredocStart = regexp.MustCompile(`<<-?\s*['"]?(\w+)['"]?`)
	quoted       = regexp.MustCompile(`"(\\.|[^"\\])*"|'[^']*'`)
)

// stripHeredocs drops heredoc bodies, so a file's content isn't read as commands.
func stripHeredocs(cmd string) string {
	lines := strings.Split(cmd, "\n")
	var out []string
	end := ""
	for _, l := range lines {
		if end != "" {
			if strings.TrimSpace(l) == end {
				end = ""
			}
			continue
		}
		if m := heredocStart.FindStringSubmatch(l); m != nil {
			end = m[1]
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

func shellSegments(cmd string) []string {
	cmd = quoted.ReplaceAllString(stripHeredocs(cmd), "Q")
	cmd = strings.NewReplacer("&&", "\n", "||", "\n", ";", "\n", "|", "\n").Replace(cmd)
	var out []string
	for _, s := range strings.Split(cmd, "\n") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// shellKind: "change" for a command line that only writes or installs, "check" when any part of
// it runs something, "" for nothing. mkx: it made a file executable.
func shellKind(cmd string) (kind string, mkx bool) {
	segs := shellSegments(cmd)
	if len(segs) == 0 {
		return "", false
	}
	for _, s := range segs {
		if strings.HasPrefix(s, "chmod") && strings.Contains(s, "+x") {
			mkx = true
		}
	}
	reads, writes, echoed := 0, 0, false
	for _, s := range segs {
		switch {
		case writeOnlyLine.MatchString(s) || installLine.MatchString(s) || (neutralLine.MatchString(s) && strings.Contains(s, ">")):
			writes++
		case neutralLine.MatchString(s):
			echoed = echoed || strings.HasPrefix(s, "echo") || strings.HasPrefix(s, "printf")
		case readOnlyLine.MatchString(s):
			reads++
		default:
			return "check", mkx
		}
	}
	switch {
	case writes > 0:
		return "change", mkx
	case reads > 0, echoed:
		return "read", mkx // looking or printing proves nothing about a change
	}
	return "", mkx
}

// readOnlyLine looks at files without running anything (ls, cat, which…): it can confirm a
// file is there, not that it works.
var readOnlyLine = regexp.MustCompile(`^(ls|ll|cat|head|tail|less|more|file|stat|which|type|command\s+-v|whereis|wc|grep|rg|find|tree|pwd|test|\[|du|df|md5sum|sha\w*sum|diff)(\s|$)`)

func argStr(args, key string) string {
	var m map[string]any
	if json.Unmarshal([]byte(args), &m) != nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return s
	}
	return ""
}

var (
	gitRead  = regexp.MustCompile(`\b(status|log|diff|show|branch)\b`)
	gitWrite = regexp.MustCompile(`\b(commit|push|checkout|reset|merge|rebase|apply|stash|rm|mv|add)\b`)
)

var badRes = regexp.MustCompile(`^(Error|exit [1-9]|exited [1-9]|Refused|Tool error|HTTP [45]\d\d)|did NOT approve|command not found|Traceback \(most recent call last\)|SyntaxError|No such file or directory`)

// Note records one finished tool call and its result.
func (p *Proof) Note(name, args, result string) {
	failed := badRes.MatchString(strings.TrimSpace(result))
	page := false
	change := func(runnable bool) {
		if strings.HasPrefix(strings.TrimSpace(result), "Refused") || strings.Contains(result, "did NOT approve") {
			return // nothing changed
		}
		if !page {
			p.other = true
		}
		p.changes++
		p.pending, p.failed = true, false
		p.runnable = p.runnable || runnable
	}
	check := func(runs bool) {
		if !p.pending && !p.failed {
			return
		}
		if !runs && p.runnable {
			return // reading a script back is not running it
		}
		if failed {
			p.failed = true
			return
		}
		p.pending, p.runnable, p.failed, p.other = false, false, false, false
	}
	switch name {
	case "file_write", "file_edit", "file_delete":
		path := argStr(args, "path")
		page = name != "file_delete" && pagePath(path)
		change(name != "file_delete" && runnablePath(path))
	case "file_move", "file_trash", "file_undo":
		// 0.26.1: these report exactly what happened (moved, renamed, skipped, failed), so the
		// result is its own check unless something failed.
		change(false)
		if !strings.Contains(result, "FAILED") && !strings.HasPrefix(result, "Error") && !strings.Contains(result, "did NOT") {
			check(false)
		}
	case "file_inventory", "file_plan":
		check(false)
	case "install_tool", "write_skill":
		change(name == "install_tool")
	case "git":
		a := argStr(args, "args") + argStr(args, "command")
		if gitRead.MatchString(a) && !gitWrite.MatchString(a) {
			check(false)
		} else {
			change(false)
		}
	case "run_shell", "terminal_env":
		cmd := argStr(args, "command") + argStr(args, "cmd")
		k, mkx := shellKind(cmd)
		switch k {
		case "change":
			change(mkx)
			if mkx {
				p.runnable = true
			}
		case "check":
			check(true)
		case "read":
			check(false)
		}
	case "run_code", "http_request", "job_log", "open_url", "browser", "distro_browser", "distro_desktop", "desk_fast":
		check(true)
	case "open_view":
		// 0.26.3 retest (Finn): a page opened in Design is the test the user will do themselves.
		// It wasn't counted, so after "Done" the run was sent back to test the page, tried the
		// built-in browser (not installed), opened Design again and sent the answer twice.
		// A drawn preview passes; a blank one fails; one that hasn't reported yet is open for
		// the user to look at (the tool's result already says not to call it live).
		switch {
		case strings.Contains(result, "drew a blank"):
			if p.pending || p.failed {
				p.failed = true
			}
		case strings.HasPrefix(strings.TrimSpace(result), "Opened") && strings.Contains(result, "in Design with its own chat"):
			check(true)
		}
	case "file_read", "file_list", "file_search", "fetch_page", "recall":
		check(false)
	}
}

// Changed reports whether the run changed anything.
func (p *Proof) Changed() bool { return p != nil && p.changes > 0 }

// Untested: the run changed something that nothing afterwards checked, or the last check failed.
func (p *Proof) Untested() bool { return p != nil && (p.pending || p.failed) }

// Note for the model when it tries to finish with untested work.
func (p *Proof) VerifyNote() string {
	if p.failed {
		return VerifyFailedNote
	}
	if p.runnable {
		return VerifyRunNote
	}
	return VerifyNote
}

// The habit, said once in every agent's rules (Argus, specialists, bots).
const VerifyRule = `- Prove it works before you say so. After you change anything, test it the way the user will use it, with your own tools, then fix what fails and test again until it passes. A script: run it from a new shell, from another folder, with a real input (e.g. ` + "`free -p \"hello\"`" + ` from ~). Code: build it and run its tests or the program. A server: request its URL. A config or setting: read it back or use it. A site action (posted, booked, saved): open the page that shows it. A fact you looked up: quote the page you actually opened, and when you can try it (call the API, open the URL), try it. Never tell the user a step is needed (a key, a restart, an install) unless a test showed it. Only what truly can't be tested here (needs the user's own password, hardware, or approval) is left, and then say exactly what is untested and why. Never write "done", "works" or "should work" on untested work.
`

const VerifyNote = "Before you finish: you changed things this turn and haven't checked the result since. Check it now with your tools the way the user will use it (read it back, open it, use it), fix anything wrong, and only then reply. If it truly can't be tested here, say plainly what is untested and why. Don't say it's done or works without a check that shows it."

const VerifyRunNote = "Before you finish: you wrote or changed something that runs (a script, code, a command, a config a program reads) and haven't run it since. Run it now the way the user will: from a new shell and another folder, with a real input. Read the output; if it fails, fix it and run it again until it works. Don't claim a requirement (like an API key or a restart) unless the test showed it. Only then reply, with what you ran and what it printed. If it truly can't be run here, say plainly what is untested and why."

const VerifyFailedNote = "Before you finish: the last check after your change failed (see its output). Fix the cause and run the check again until it passes. If you can't make it pass, tell the user plainly that it doesn't work yet, what fails, and what you tried. Never say it's done or works while the last check failed."

// UntestedLine ends a reply that still finished with untested work.
const UntestedLine = "\n\n_Not tested: the last change wasn't checked after it was made._"
