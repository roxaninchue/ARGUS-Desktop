package main

// 0.33.0: "Always allow" for similar commands (Finn, 2026-12-02). A rule is a program and its subcommand ("npm test",
// "git status", "go test"), or the program alone when the command has no subcommand ("ls"). It covers every command
// that starts with those words: "npm test -- --watch" is covered by "npm test". Rules hold everywhere (every chat,
// every project folder), in Ask and Auto. Full access asks nothing anyway; Plan mode still runs only what reads.
//
// Guards, in code:
//   - a rule never covers a command that chains (&& || ; |), redirects (> <), runs a command inside a command
//     ($(…), `…`, <(…)), spans lines, or that tools.Blocked refuses, and the card offers no rule for one;
//   - no rule is offered or accepted for shells, interpreters, privilege tools and deleters (sh, bash, python, node,
//     sudo, rm, dd …): "python" or "rm" alone would allow anything;
//   - a word that names a file or a value (has / . = or quotes, or starts with -) is never part of a rule, so
//     "python3 script.py" and "ls -la" become no rule and "ls" respectively.

import (
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// noRulePrograms run anything they're given, or delete or escalate: a rule for them would be a blank cheque.
var noRulePrograms = map[string]bool{
	"sh": true, "bash": true, "zsh": true, "fish": true, "dash": true, "ksh": true, "csh": true, "tcsh": true,
	"pwsh": true, "powershell": true, "cmd": true, "wsl": true,
	"python": true, "python2": true, "python3": true, "py": true, "node": true, "deno": true, "bun": true,
	"perl": true, "ruby": true, "php": true, "lua": true, "osascript": true, "java": true,
	"eval": true, "exec": true, "source": true, ".": true, "xargs": true, "env": true, "nohup": true, "time": true,
	"timeout": true, "watch": true, "nice": true, "command": true, "builtin": true, "parallel": true,
	"sudo": true, "su": true, "doas": true, "runas": true, "pkexec": true,
	"rm": true, "rmdir": true, "del": true, "erase": true, "dd": true, "shred": true, "mkfs": true, "format": true,
	"diskpart": true, "fdisk": true, "chmod": true, "chown": true, "kill": true, "killall": true, "pkill": true,
	"shutdown": true, "reboot": true, "curl": true, "wget": true, "ssh": true, "scp": true,
}

var ruleWord = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_:@+-]*$`)

// cmdUnsafeForRule is true for a command no rule may cover: chains, pipes, redirects, a command inside a command,
// more than one line, or anything tools.Blocked refuses.
func cmdUnsafeForRule(cmd string) bool {
	c := strings.TrimSpace(cmd)
	if c == "" || strings.ContainsAny(c, "`\n\r;|&<>") || strings.Contains(c, "$(") {
		return true
	}
	return tools.Blocked(c) != ""
}

func progName(w string) string {
	p := strings.ToLower(filepath.Base(strings.ReplaceAll(w, `\`, "/")))
	return strings.TrimSuffix(p, ".exe")
}

// cmdRule is the rule an "Always allow" button on this command's card would save, or "" when none is offered.
func cmdRule(cmd string) string {
	if cmdUnsafeForRule(cmd) {
		return ""
	}
	f := strings.Fields(cmd)
	if len(f) == 0 || strings.Contains(f[0], "=") || noRulePrograms[progName(f[0])] || !ruleWord.MatchString(progName(f[0])) {
		return ""
	}
	if tools.LooksLikeServer(cmd) {
		return ""
	}
	rule := progName(f[0])
	if len(f) > 1 && ruleWord.MatchString(f[1]) && !strings.HasPrefix(f[1], "-") {
		rule += " " + f[1]
	}
	return rule
}

// normRule cleans a rule typed in Settings ("  NPM   test " → "npm test"). "" and a reason when it can't be a rule.
func normRule(s string) (string, string) {
	f := strings.Fields(strings.TrimSpace(s))
	if len(f) == 0 {
		return "", "Type a command."
	}
	if len(f) > 2 {
		return "", "Use a program and one subcommand."
	}
	if cmdUnsafeForRule(s) {
		return "", "Plain words only."
	}
	p := progName(f[0])
	if noRulePrograms[p] {
		return "", p + " can't be always allowed."
	}
	if !ruleWord.MatchString(f[0]) || (len(f) == 2 && (!ruleWord.MatchString(f[1]) || strings.HasPrefix(f[1], "-"))) {
		return "", "Plain words only."
	}
	if len(f) == 2 {
		return p + " " + f[1], ""
	}
	return p, ""
}

// ruleCovers is true when a saved rule allows this command: the command is safe for rules and starts with the rule's
// words (the program compared by name, so /usr/bin/git and git.exe match "git").
func ruleCovers(rule, cmd string) bool {
	if cmdUnsafeForRule(cmd) {
		return false
	}
	r := strings.Fields(rule)
	f := strings.Fields(cmd)
	if len(r) == 0 || len(f) < len(r) || noRulePrograms[r[0]] {
		return false
	}
	if progName(f[0]) != r[0] {
		return false
	}
	for i := 1; i < len(r); i++ {
		if f[i] != r[i] {
			return false
		}
	}
	return true
}

// allowedBy is the saved rule that covers cmd, or "".
func (a *App) allowedBy(cmd string) string {
	a.mu.Lock()
	rules := append([]string{}, a.prefs.AllowCmds...)
	a.mu.Unlock()
	for _, r := range rules {
		if ruleCovers(r, cmd) {
			return r
		}
	}
	return ""
}

func (a *App) addRule(rule string) {
	a.mu.Lock()
	for _, r := range a.prefs.AllowCmds {
		if r == rule {
			a.mu.Unlock()
			return
		}
	}
	a.prefs.AllowCmds = append(a.prefs.AllowCmds, rule)
	sort.Strings(a.prefs.AllowCmds)
	a.mu.Unlock()
	a.savePrefs()
}

// ---------------- Settings › Behaviour › Always allowed commands ----------------

// AllowedCommands lists the saved rules, sorted.
func (a *App) AllowedCommands() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := append([]string{}, a.prefs.AllowCmds...)
	sort.Strings(out)
	return out
}

// AddAllowedCommand saves a rule typed in Settings. Returns "" when saved, else why it can't be a rule.
func (a *App) AddAllowedCommand(s string) string {
	r, why := normRule(s)
	if why != "" {
		return why
	}
	a.addRule(r)
	return ""
}

// RemoveAllowedCommand deletes a rule: its commands ask again.
func (a *App) RemoveAllowedCommand(rule string) {
	a.mu.Lock()
	out := a.prefs.AllowCmds[:0]
	for _, r := range a.prefs.AllowCmds {
		if r != rule {
			out = append(out, r)
		}
	}
	a.prefs.AllowCmds = out
	a.mu.Unlock()
	a.savePrefs()
}
