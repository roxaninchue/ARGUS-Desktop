package main

// 0.33.0: "Always allow" for similar commands (the owner, 2026-12-02). A rule is a program and its subcommand ("npm test",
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
	// 0.33.x audit: these run code or write files from their arguments alone (find -exec, awk 'BEGIN{system(…)}',
	// sed 's/x/y/e', fd -x, xdg-open/open/start hand anything to its default app).
	"find": true, "fd": true, "fdfind": true, "awk": true, "gawk": true, "mawk": true, "nawk": true, "sed": true,
	"xdg-open": true, "open": true, "start": true,
	// QA 2026-12-10: these fetch and run any package named after them (npx cowsay is any code from the registry),
	// or write whatever reaches them (tee f with no input empties f; truncate).
	"npx": true, "pnpx": true, "bunx": true, "uvx": true, "tee": true, "truncate": true,
	// security review 2026-12-10: noun-verb CLIs whose one-word "subcommand" is a noun ("gh repo" covered
	// "gh repo delete --yes"): any rule for them covers destructive verbs on remote state.
	"gh": true, "glab": true,
}

// noRuleSub are program+subcommand pairs whose rule would cover destructive or exec variants of a harmless call
// (security review 2026-12-10: "git clean -n" saved "git clean", which then covered "git clean -fdx"; "git submodule
// update" covered "git submodule foreach <anything>"; "docker run hello-world" covered "docker run --privileged -v /:/h").
var noRuleSub = map[string]bool{
	"git clean": true, "git stash": true, "git reset": true, "git checkout": true, "git restore": true, "git switch": true,
	"git branch": true, "git submodule": true, "git bisect": true, "git clone": true, "git rm": true, "git worktree": true,
	"git filter-branch": true, "git gc": true, "git prune": true, "git update-ref": true, "git config": true,
	"git tag": true, "git remote": true, "git push": true, "git rebase": true, "git merge": true, "git am": true,
	"docker run": true, "docker exec": true, "docker rm": true, "docker rmi": true, "docker system": true,
	"docker container": true, "docker image": true, "docker volume": true, "docker network": true,
	"podman run": true, "podman exec": true, "podman rm": true, "podman system": true,
	"kubectl exec": true, "kubectl delete": true, "kubectl apply": true, "kubectl run": true,
	"npm exec": true, "pnpm exec": true, "pnpm dlx": true, "yarn dlx": true, "cargo run": true, "go run": true,
}

// runnerSubs are subcommands that run any program or package they name (QA 2026-12-10): "npm exec", "pnpm dlx",
// "docker run" (docker run -v /:/host is root on this computer), "kubectl exec". A rule for one is a blank cheque.
var runnerSubs = map[string]map[string]bool{
	"npm": {"exec": true, "x": true}, "pnpm": {"exec": true, "dlx": true}, "yarn": {"exec": true, "dlx": true},
	"bun": {"x": true}, "docker": {"run": true, "exec": true, "create": true}, "podman": {"run": true, "exec": true, "create": true},
	"kubectl": {"exec": true, "run": true, "debug": true}, "uv": {"run": true, "tool": true}, "pipx": {"run": true},
	"git": {"difftool": true, "mergetool": true, "bisect": true, "filter-branch": true},
}

// runnerSub is true when cmd's program and subcommand are a runnerSubs pair.
func runnerSub(cmd string) bool {
	f := strings.Fields(cmd)
	return len(f) > 1 && runnerSubs[progName(f[0])][strings.ToLower(f[1])]
}

// subcommandOnly are programs whose rule must name a subcommand (0.33.x audit, 2026-12-09). Alone, "git" covered
// "git -c alias.x='!sh …' x", "git -c core.sshCommand=… fetch" and the like: options before the subcommand run any
// program. A card for "git -C dir status" therefore offers no rule, and a saved bare "git" covers nothing.
var subcommandOnly = map[string]bool{
	"git": true, "npm": true, "pnpm": true, "yarn": true, "cargo": true, "go": true, "docker": true, "podman": true,
	"kubectl": true, "gh": true, "glab": true, "dotnet": true, "mvn": true, "gradle": true, "hg": true, "svn": true,
}

// runsOrWritesFlag are options that run another program or write a file the command names, whatever the program:
// find -exec/-delete, git log --output, tar --to-command, rsync -e/--rsh, git fetch --upload-pack and the like. A rule
// never covers a command that carries one, so "find" or "git log" can't be widened into running or overwriting anything.
var runsOrWritesFlag = regexp.MustCompile(`^(-exec|-execdir|-ok|-okdir|-delete|-fprint|-fprint0|-fprintf|-fls|--output|-o|--exec|--to-command|--checkpoint-action|--use-compress-program|-I|--rsh|-e|--upload-pack|--receive-pack|--config-env|--exec-path|--ext-diff|--textconv|--open-files-in-pager|-O|--run|-toolexec|--toolexec|--privileged)(=.*)?$`)

// noRuleFlag is true when any word of cmd is a runsOrWritesFlag.
func noRuleFlag(cmd string) bool {
	for _, w := range strings.Fields(cmd)[1:] {
		if runsOrWritesFlag.MatchString(strings.Trim(w, `'"`)) {
			return true
		}
	}
	return false
}

// installCmd is true for a command that installs software (0.36.0, Stage 5: installers never get a rule, the same as
// install_tool, which asks every time): npm install, pip install, cargo install, go install, brew install, pacman -S,
// yay and the like. A rule for one would let any package in without a card.
func installCmd(cmd string) bool {
	f := strings.Fields(cmd)
	for len(f) > 0 && (progName(f[0]) == "sudo" || progName(f[0]) == "doas" || progName(f[0]) == "pkexec") {
		f = f[1:]
	}
	if len(f) == 0 {
		return false
	}
	p := progName(f[0])
	sub := ""
	if len(f) > 1 {
		sub = strings.ToLower(f[1])
	}
	switch p {
	case "yay", "paru", "pikaur", "trizen", "nix-env", "pipx", "easy_install", "rustup", "sdk", "asdf", "mise":
		return true
	case "pacman":
		return strings.HasPrefix(sub, "-s") || strings.HasPrefix(sub, "-u")
	case "npm", "pnpm", "yarn", "bun", "cnpm":
		return sub == "install" || sub == "i" || sub == "add" || sub == "ci" || sub == "global" || sub == "in" || sub == "isntall"
	case "pip", "pip3", "uv", "poetry", "conda", "mamba", "micromamba", "gem", "cargo", "brew", "port", "apt", "apt-get",
		"aptitude", "dnf", "yum", "zypper", "apk", "snap", "flatpak", "winget", "choco", "scoop", "composer", "dotnet", "deno", "pdm", "rye", "stack", "cabal", "opam", "luarocks", "cpan", "cpanm":
		switch sub {
		case "install", "add", "get", "in", "reinstall", "upgrade", "update", "require", "tool", "pip", "sync", "global":
			return true
		}
	case "go":
		return sub == "install" || sub == "get"
	case "python", "python3", "py":
		return strings.Contains(" "+strings.Join(f[1:], " ")+" ", " -m pip ")
	}
	return false
}

var ruleWord = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_:@+-]*$`)

// cmdUnsafeForRule is true for a command no rule may cover: chains, pipes, redirects, a command inside a command,
// more than one line, or anything tools.Blocked refuses.
func cmdUnsafeForRule(cmd string) bool {
	c := strings.TrimSpace(cmd)
	if c == "" || strings.ContainsAny(c, "`\n\r;|&<>(){}") || strings.Contains(c, "$(") {
		return true
	}
	if noRuleFlag(c) || cmdWritesOrRuns(c) || runnerSub(c) || copiesOutside(c) {
		return true
	}
	if tools.Risky(c) { // a rule only ever skips the card for what the classifier calls harmless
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
	if tools.LooksLikeServer(cmd) || installCmd(cmd) {
		return ""
	}
	rule := progName(f[0])
	if len(f) > 1 && ruleWord.MatchString(f[1]) && !strings.HasPrefix(f[1], "-") {
		rule += " " + f[1]
	} else if subcommandOnly[rule] {
		return ""
	}
	if noRuleSub[rule] {
		return ""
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
	if installCmd(s) {
		return "", strings.ToLower(strings.Join(f, " ")) + " installs software, so it can't be always allowed."
	}
	if !ruleWord.MatchString(f[0]) || (len(f) == 2 && (!ruleWord.MatchString(f[1]) || strings.HasPrefix(f[1], "-"))) {
		return "", "Plain words only."
	}
	if len(f) == 2 {
		if noRuleSub[p+" "+f[1]] {
			return "", p + " " + f[1] + " can delete, discard or run anything, so it can't be always allowed."
		}
		return p + " " + f[1], ""
	}
	if subcommandOnly[p] {
		return "", p + " needs a subcommand (" + p + " status, " + p + " test …): alone it would allow anything " + p + " can run."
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
	if len(r) == 0 || len(f) < len(r) || noRulePrograms[r[0]] || installCmd(cmd) || (len(r) == 1 && subcommandOnly[r[0]]) {
		return false
	}
	if progName(f[0]) != r[0] || noRuleSub[strings.Join(r, " ")] {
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
