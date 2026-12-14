package main

// 0.36.0 candidate, Stage 5 (docs/PURE-MODELS.md): git, run_code and install_tool come back to the pure chat, beside
// the Stage 4 set, under the Stage 1 rules. The owner (2026-12-03): "Let's add other tools please."
//
//	git:           git with the given arguments, run without a shell (every argument is quoted, a shell operator in
//	               the arguments is refused). Subcommands that only read (status, diff, log, show, blame, branch with
//	               no change …; gitClass) never ask, in any mode, Plan included. Changes ask like a command in Ask and
//	               Auto (a saved "Always allow" rule covers them as it covers run_shell's), Full access runs them, Plan
//	               answers "Not run: Plan mode." Pushes, remote changes and changes that can discard work (reset
//	               --hard, clean -f, push --force, branch -D, checkout -- …) ask the same way, with a why line, and are
//	               never offered or covered by a rule. tools.Blocked refuses in every mode, as for run_shell.
//	run_code:      a snippet (python, node, bash/sh, go, powershell) written to a temporary file in the working folder
//	               and run there. It asks like a command (no rule: interpreters never get one); Full access runs it;
//	               Plan answers "Not run: Plan mode." A run still going after 60 seconds keeps running as a job
//	               (Stage 4's RunOrKeep), and the file is removed when it ends.
//	install_tool:  packages with this computer's package manager, or npm, pip, pipx, go or cargo. It asks in Ask and
//	               Auto every time (no "Always allow", and saved rules never cover it), Full access runs it, Plan
//	               answers "Not installed: Plan mode."
//
// A no to any of the three holds for the rest of the turn, like a declined command (turnDeclines): each counts as a
// command. The loop guard counts them like any call; a read-only git call is a repeat only of the read-only git
// calls made since the last call that changed something (runPure).

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/hidecmd"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/sysinfo"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// pureStage5On switches Stage 5 on. Off, a pure turn sends the 0.35.0 candidate set exactly. The three flags turn one
// tool off each.
var (
	pureStage5On  = true
	pureGitOn     = true
	pureCodeOn    = true
	pureInstallOn = true
)

const (
	pureGitName     = "git"
	pureCodeName    = "run_code"
	pureInstallName = "install_tool"
)

func isPureStage5(name string) bool {
	return name == pureGitName || name == pureCodeName || name == pureInstallName
}

// pureStage5Tools are the schemas, in the order they are sent. Descriptions say what each does and returns.
func pureStage5Tools() []llm.Tool {
	var out []llm.Tool
	if pureGitOn {
		out = append(out, pureTool(pureGitName, "Run git with these arguments in a repository, without a shell. Returns its exit code and output.",
			map[string]any{"args": str("Everything after git"), "path": str("Repository folder (default: working folder)")}, "args"))
	}
	if pureCodeOn {
		out = append(out, pureTool(pureCodeName, "Run a snippet from a temporary file in the working folder. Returns its exit code and output, or a job id if it runs past "+fmt.Sprint(pureShellTimeout)+" seconds.",
			map[string]any{"language": str("python, node, bash, go or powershell"), "code": str("The code")}, "language", "code"))
	}
	if pureInstallOn {
		out = append(out, pureTool(pureInstallName, "Install packages with this computer's package manager, or npm, pip, pipx, go or cargo. Returns the command, its exit code and last output lines.",
			map[string]any{"name": str("Package names, space-separated"), "manager": str("system (default), npm, pip, pipx, go, cargo, or a manager's name")}, "name"))
	}
	return out
}

// ---------------- names and arguments ----------------

// gitSubs are the subcommands a git_<sub> tool name can carry (normalised name → subcommand).
var gitSubs = map[string]string{
	"status": "status", "diff": "diff", "log": "log", "show": "show", "add": "add", "commit": "commit", "checkout": "checkout",
	"switch": "switch", "branch": "branch", "push": "push", "pull": "pull", "fetch": "fetch", "clone": "clone", "stash": "stash",
	"reset": "reset", "restore": "restore", "merge": "merge", "rebase": "rebase", "tag": "tag", "blame": "blame", "init": "init",
	"remote": "remote", "rm": "rm", "mv": "mv", "cherrypick": "cherry-pick", "revert": "revert", "grep": "grep",
	"lsfiles": "ls-files", "revparse": "rev-parse", "diffunstaged": "diff", "diffstaged": "diff --cached",
	"createbranch": "branch", "newbranch": "branch", "checkoutbranch": "checkout", "listbranches": "branch", "branches": "branch",
}

var pureCodeAliases = map[string]string{ // normalised name → implied language ("" = from the call)
	"runcode": "", "executecode": "", "codeinterpreter": "", "codeexec": "", "codeexecution": "", "runsnippet": "",
	"evalcode": "", "runscript": "", "interpreter": "", "repl": "", "executescript": "",
	"python": "python", "runpython": "python", "pythonexec": "python", "execpython": "python", "executepython": "python",
	"ipython": "python", "jupyter": "python", "pythoninterpreter": "python", "pythonrepl": "python", "python3": "python",
	"runpythoncode": "python", "pythoncode": "python",
	"node": "node", "runnode": "node", "javascript": "node", "runjavascript": "node", "executejavascript": "node", "runjs": "node",
	"nodejs": "node", "executenode": "node",
	"rungo": "go", "gorun": "go",
}

var pureInstallAliases = map[string]string{ // normalised name → implied manager ("" = from the call)
	"installtool": "", "install": "", "installpackage": "", "installpackages": "", "installdependency": "",
	"installdependencies": "", "addpackage": "", "installprogram": "", "installsoftware": "", "packageinstall": "",
	"systeminstall": "", "installcli": "",
	"pipinstall": "pip", "npminstall": "npm", "aptinstall": "apt", "brewinstall": "brew", "cargoinstall": "cargo",
	"goinstall": "go", "pipxinstall": "pipx", "pacmaninstall": "pacman", "wingetinstall": "winget", "chocoinstall": "choco",
	"dnfinstall": "dnf", "scoopinstall": "scoop",
}

// pureStage5Resolve maps a normalised tool name to git, run_code or install_tool ("" = none of them).
func pureStage5Resolve(n string) string {
	switch n {
	case "git", "rungit", "gitcommand", "gitcmd", "executegit", "gittool", "gitexec":
		return pureGitName
	}
	if strings.HasPrefix(n, "git") {
		if _, ok := gitSubs[n[3:]]; ok {
			return pureGitName
		}
	}
	if _, ok := pureCodeAliases[n]; ok {
		return pureCodeName
	}
	if _, ok := pureInstallAliases[n]; ok {
		return pureInstallName
	}
	return ""
}

var (
	gitRepoKeys  = []string{"repo_path", "repoPath", "repo", "repository", "repo_dir", "cwd", "directory", "dir", "working_dir", "workdir", "folder"}
	gitArgKeys   = []string{"args", "arguments", "command", "cmd", "git_args", "argv", "options", "flags", "extra_args"}
	gitFileKeys  = []string{"files", "paths", "file", "pathspec", "file_paths", "filenames"}
	gitMsgKeys   = []string{"message", "msg", "commit_message", "commitMessage", "m"}
	gitRefKeys   = []string{"target", "revision", "rev", "commit", "ref", "sha", "hash"}
	gitBrKeys    = []string{"branch_name", "branchName", "branch", "name", "new_branch"}
	gitBaseKeys  = []string{"base_branch", "baseBranch", "start_point", "startPoint", "from", "base"}
	gitCountKeys = []string{"max_count", "maxCount", "n", "limit", "count", "number"}
	codeKeys     = []string{"code", "source", "source_code", "sourceCode", "script", "snippet", "program", "python_code", "content", "input", "cmd", "command", "text"}
	langKeys     = []string{"language", "lang", "runtime", "kernel", "interpreter"}
	pkgKeys      = []string{"name", "package", "packages", "package_name", "packageName", "pkg", "pkgs", "tool", "program", "module", "dependency", "dependencies", "names", "tool_name"}
	pmKeys       = []string{"manager", "package_manager", "packageManager", "pm", "via", "using", "source", "ecosystem", "installer", "method"}
	gitFileSubs  = map[string]bool{"add": true, "restore": true, "rm": true, "blame": true, "diff": true}
)

// argWords is a string field or an array of strings as one list of words (array items keep their spaces).
func argWords(m map[string]any, keys []string) ([]string, bool) {
	for _, k := range keys {
		switch v := m[k].(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				return []string{v}, true
			}
		case []any:
			var out []string
			for _, x := range v {
				if s, ok := x.(string); ok && s != "" {
					out = append(out, s)
				} else if f, ok := x.(float64); ok {
					out = append(out, strconv.Itoa(int(f)))
				}
			}
			if len(out) > 0 {
				return out, true
			}
		}
	}
	return nil, false
}

// argWord quotes one word for a git args string when it needs it (spaces, quotes), so splitArgs reads it back whole.
func argWord(s string) string {
	if s != "" && safeWord.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

var safeWord = regexp.MustCompile(`^[A-Za-z0-9@%+=:,./_~^-]+$`)

func parseArgsMap(raw string) map[string]any {
	m := map[string]any{}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return m
	}
	if json.Unmarshal([]byte(raw), &m) != nil {
		if p, ok := llm.ParseArgs(raw); ok {
			return p
		}
		var s string
		if json.Unmarshal([]byte(raw), &s) == nil {
			raw = s
		}
		return map[string]any{"_raw": strings.TrimSpace(raw)}
	}
	return m
}

// pureStage5ArgsFor rewrites a call's arguments into {"args","path"}, {"language","code"} or {"name","manager"}.
// alias is the normalised name the model called (git_commit carries "commit", run_python carries python).
func pureStage5ArgsFor(tool, alias, raw string) string {
	m := parseArgsMap(raw)
	out := map[string]any{}
	switch tool {
	case pureGitName:
		sub := ""
		if strings.HasPrefix(alias, "git") {
			sub = gitSubs[alias[3:]]
		}
		var toks []string
		base := ""
		if w, ok := argWords(m, gitArgKeys); ok {
			if len(w) == 1 {
				base = strings.TrimSpace(w[0])
			} else {
				for _, x := range w {
					toks = append(toks, argWord(x))
				}
				base = strings.Join(toks, " ")
			}
		} else if r, ok := m["_raw"].(string); ok {
			base = r
		}
		base = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(base), "git "))
		if base == "git" {
			base = ""
		}
		if s, ok := m["subcommand"].(string); ok && sub == "" && strings.TrimSpace(s) != "" {
			sub = strings.TrimSpace(s)
		}
		parts := []string{}
		if sub != "" && !strings.HasPrefix(base, strings.Fields(sub)[0]) {
			parts = append(parts, sub)
		}
		if base != "" {
			parts = append(parts, base)
		}
		first := ""
		if f := strings.Fields(strings.Join(parts, " ")); len(f) > 0 {
			first = f[0]
		}
		repo := firstStr(m, gitRepoKeys)
		files, hasFiles := argWords(m, gitFileKeys)
		if p, ok := m["path"].(string); ok && strings.TrimSpace(p) != "" {
			if alias != "git" && gitFileSubs[first] && !hasFiles { // git's own schema: path is the repository folder
				files, hasFiles = []string{p}, true
			} else if repo == "" {
				repo = p
			}
		}
		if alias != "git" && sub != "" { // the structured shapes other agents' git tools take
			if msg := firstStr(m, gitMsgKeys); msg != "" && first == "commit" {
				parts = append(parts, "-m", argWord(msg))
			}
			if n, ok := firstInt(m, gitCountKeys); ok && n > 0 && first == "log" {
				parts = append(parts, "-n", strconv.Itoa(n))
			}
			if b, ok := m["staged"].(bool); ok && b && first == "diff" && !strings.Contains(strings.Join(parts, " "), "--cached") {
				parts = append(parts, "--cached")
			}
			if b, ok := m["all"].(bool); ok && b && first == "add" && !hasFiles {
				parts = append(parts, "-A")
			}
			if b := firstStr(m, gitBrKeys); b != "" && (first == "checkout" || first == "switch" || first == "branch") {
				if alias == "gitcreatebranch" || alias == "gitnewbranch" {
					if first == "checkout" {
						parts = append(parts, "-b")
					}
				}
				parts = append(parts, argWord(b))
				if bb := firstStr(m, gitBaseKeys); bb != "" {
					parts = append(parts, argWord(bb))
				}
			}
			if r := firstStr(m, gitRefKeys); r != "" && (first == "diff" || first == "show" || first == "log" || first == "revert" || first == "cherry-pick" || first == "reset") {
				parts = append(parts, argWord(r))
			}
			if first == "push" || first == "pull" || first == "fetch" {
				if r, _ := m["remote"].(string); r != "" {
					parts = append(parts, argWord(r))
					if b := firstStr(m, gitBrKeys); b != "" {
						parts = append(parts, argWord(b))
					}
				}
			}
			if first == "clone" {
				if u := firstStr(m, []string{"url", "repo_url", "repoUrl", "remote_url"}); u != "" {
					parts = append(parts, argWord(u))
				}
			}
		}
		if hasFiles {
			for _, f := range files {
				parts = append(parts, argWord(f))
			}
		}
		out["args"] = strings.Join(parts, " ")
		if repo != "" {
			out["path"] = repo
		}
	case pureCodeName:
		if c, ok := rawStr(m, codeKeys); ok {
			out["code"] = c
		} else if r, ok := m["_raw"].(string); ok {
			out["code"] = r
		}
		lang := firstStr(m, langKeys)
		if lang == "" {
			lang = pureCodeAliases[alias]
		}
		if lang != "" {
			out["language"] = lang
		}
	case pureInstallName:
		if w, ok := argWords(m, pkgKeys); ok {
			out["name"] = strings.Join(strings.Fields(strings.Join(w, " ")), " ")
		} else if r, ok := m["_raw"].(string); ok {
			out["name"] = r
		}
		pm := firstStr(m, pmKeys)
		if pm == "" {
			pm = pureInstallAliases[alias]
		}
		if pm != "" {
			out["manager"] = pm
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// ---------------- git: reading the arguments, and what a call does ----------------

// splitArgs splits git's arguments like a POSIX shell would split words ('…', "…", \x), without running anything.
// op is the first shell operator found outside quotes (; | & < > $( `), which git's arguments never need.
func splitArgs(s string) (argv []string, op string, err error) {
	var cur strings.Builder
	in := false
	var q rune
	rs := []rune(s)
	flush := func() {
		if in {
			argv = append(argv, cur.String())
			cur.Reset()
			in = false
		}
	}
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case q != 0:
			if r == q {
				q = 0
			} else if q == '"' && r == '\\' && i+1 < len(rs) && strings.ContainsRune(`"\$`+"`", rs[i+1]) {
				i++
				cur.WriteRune(rs[i])
			} else {
				cur.WriteRune(r) // quoted: plain text, since no shell ever reads it
			}
		case r == '\'' || r == '"':
			q, in = r, true
		case r == '\\' && i+1 < len(rs):
			i++
			cur.WriteRune(rs[i])
			in = true
		case r == ' ' || r == '\t':
			flush()
		case r == '\n' || r == '\r':
			if op == "" {
				op = "a new line"
			}
			flush()
		case strings.ContainsRune(";|&<>`", r):
			if op == "" {
				op = string(r)
			}
			cur.WriteRune(r)
			in = true
		case r == '$' && i+1 < len(rs) && rs[i+1] == '(':
			if op == "" {
				op = "$("
			}
			cur.WriteRune(r)
			in = true
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	if q != 0 {
		return nil, op, fmt.Errorf("unclosed quote")
	}
	flush()
	return argv, op, nil
}

// quoteLine is argv as one command line for this computer's shell, each word quoted when it needs it, so the shell
// runs exactly these words and nothing else.
func quoteLine(ps bool, argv []string) string {
	out := make([]string, len(argv))
	for i, a := range argv {
		switch {
		case a != "" && safeWord.MatchString(a) && !strings.HasPrefix(a, "~"):
			out[i] = a
		case ps:
			out[i] = "'" + strings.ReplaceAll(a, "'", "''") + "'"
		default:
			out[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
	}
	if ps && len(out) > 0 && strings.HasPrefix(out[0], "'") {
		out[0] = "& " + out[0]
	}
	return strings.Join(out, " ")
}

// Git call classes.
const (
	gitRead    = "read"    // only reads: never asks, Plan included
	gitChange  = "change"  // changes the repository: asks like a command, a rule may cover it
	gitRemote  = "remote"  // sends to or changes a remote: asks, never a rule
	gitDiscard = "discard" // can discard work or rewrite what was pushed: asks, never a rule
)

var gitReadSubs = map[string]bool{
	"status": true, "diff": true, "log": true, "show": true, "blame": true, "annotate": true, "shortlog": true, "describe": true,
	"rev-parse": true, "rev-list": true, "ls-files": true, "ls-tree": true, "ls-remote": true, "cat-file": true, "grep": true,
	"show-ref": true, "show-branch": true, "name-rev": true, "merge-base": true, "for-each-ref": true, "count-objects": true,
	"whatchanged": true, "version": true, "cherry": true, "range-diff": true, "check-ignore": true, "check-attr": true,
	"diff-tree": true, "diff-files": true, "diff-index": true, "verify-commit": true, "verify-tag": true, "fsck": true,
	"--version": true,
}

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

func positional(rest []string) []string {
	var out []string
	for _, a := range rest {
		if !strings.HasPrefix(a, "-") {
			out = append(out, a)
		}
	}
	return out
}

// gitClass is what a git call does, from its arguments (without "git"), and a short why for the card. Anything it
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
	if gitReadSubs[sub] {
		return read()
	}
	return gitChange, ""
}

// pureGitArgv reads a git call's arguments: the words after "git", or why they can't run.
func pureGitArgv(args string) ([]string, string) {
	argv, op, err := splitArgs(args)
	if err != nil {
		return nil, "Not run: the arguments have an unclosed quote."
	}
	if op != "" {
		return nil, "Not run: the arguments have a shell operator (" + op + "). git runs without a shell."
	}
	if len(argv) > 0 && progName(argv[0]) == "git" {
		argv = argv[1:]
	}
	if len(argv) == 0 {
		return nil, "Not run: the call had no arguments. git takes {\"args\": \"status\"}."
	}
	return argv, ""
}

// pureGitReads is true for a git call that only reads (the loop guard's state for it, runPure).
func pureGitReads(raw string) bool {
	m := parseArgsMap(raw)
	a, _ := m["args"].(string)
	argv, bad := pureGitArgv(a)
	if bad != "" {
		return false
	}
	c, _ := gitClass(argv)
	return c == gitRead
}

// pureChanges is true for a call that may change something when it runs: everything but the read-only tools.
func pureChanges(name, args string) bool {
	switch name {
	case pureReadName, pureListName, pureSearchName, pureLogName, pureWebName, pureFetchName, pureRecallName, pureBReadName, pureBShotName, pureDocReadName, pureManualName:
		return false // 0.37.0: a private fetch asks, but only reads; 0.38.0: recall reads; 0.39.0: the browser's reads
	case pureGitName:
		return !pureGitReads(args)
	case pureBAPIName: // 0.39.0: a GET or a list reads
		m := strings.ToUpper(strings.TrimSpace(fmt.Sprint(parseArgsMap(args)["method"])))
		return !(m == "" || m == "<NIL>" || m == "GET" || m == "HEAD")
	}
	return true
}

// ---------------- running a call ----------------

// pureExec runs one approved command line the way run_shell does with Stage 4 on: in the foreground for up to 60
// seconds, then as a job. In a selected Linux instance it is run_shell's 0.34.0 path.
func (a *App) pureExec(ctx context.Context, s *session, env *tools.Env, line string) string {
	env.Yolo = true // asked already (or Full access); tools.Blocked was checked by the caller
	if ws := a.activeWorkspace(); pureJobsSent(a.pureTools()) && env.Jobs != nil && env.Shell != nil && (ws == "" || ws == "host") {
		return a.pureShellJob(ctx, s, env, line, false)
	}
	b, _ := json.Marshal(map[string]any{"command": line, "timeout_s": pureShellTimeout})
	return capOutput(tools.RunCtx(ctx, env, pureShellName, string(b)), pureOutCap)
}

// pureHeld is the held result for a call that would ask after the user said no earlier in the turn ("" = not held).
func pureHeld(ctx context.Context, verb string) string {
	if d := turnDeclines(ctx); d != nil && d.declined != "" {
		return d.heldLine(verb)
	}
	return ""
}

func pureDeclined(ctx context.Context, what string) { pureDeclinedAs(ctx, what, "a command") }

// pureDeclinedAs records a no for the turn and the kind of thing declined ("a command", "code", "an install").
func pureDeclinedAs(ctx context.Context, what, kind string) {
	if d := turnDeclines(ctx); d != nil {
		d.declined, d.what = jobCmd(what), kind
	}
}

func (a *App) pureStage5Run(ctx context.Context, s *session, c llm.ToolCall) string {
	switch c.Function.Name {
	case pureGitName:
		return a.pureGitRun(ctx, s, c)
	case pureCodeName:
		return a.pureCodeRun(ctx, s, c)
	}
	return a.pureInstallRun(ctx, s, c)
}

func (a *App) pureGitRun(ctx context.Context, s *session, c llm.ToolCall) string {
	m := parseArgsMap(c.Function.Arguments)
	args, _ := m["args"].(string)
	argv, bad := pureGitArgv(args)
	if bad != "" {
		return bad
	}
	env := *a.tenv(s)
	if env.Shell == nil {
		return "Not run: no working folder."
	}
	line := []string{"git"}
	if p, _ := m["path"].(string); strings.TrimSpace(p) != "" {
		full, ok := env.LocalPath(p)
		if !ok {
			return "Not run: no working folder."
		}
		if st, err := os.Stat(full); err != nil || !st.IsDir() {
			return "Not run: " + pureShown(&env, full) + " isn't a folder."
		}
		line = append(line, "-C", full)
	}
	for _, w := range argv {
		if strings.HasPrefix(w, "~/") || w == "~" {
			if home, err := os.UserHomeDir(); err == nil {
				w = home + w[1:]
			}
		}
		line = append(line, w)
	}
	cmd := quoteLine(env.Shell.IsPowerShell(), line)
	if why := tools.Blocked(cmd); why != "" {
		return "Not run: " + why + ". " + brand.NAME + " doesn't run this in any mode."
	}
	class, why := gitClass(argv)
	if class != gitRead {
		if a.workMode() == "plan" {
			return "Not run: Plan mode."
		}
		rule := ""
		ask := a.approval() != "autopilot"
		if class == gitChange && !strings.HasPrefix(argv[0], "-") {
			// The rule and what a saved rule covers are read from git and its own arguments, without -C <path>:
			// "git -C /x commit" offered "Always allow git", which covers every git command (found in the 0.36.0
			// end-to-end run).
			bare := quoteLine(env.Shell.IsPowerShell(), append([]string{"git"}, argv...))
			rule = cmdRule(bare)
			if a.allowedBy(bare) != "" {
				ask = false // a saved "Always allow" rule (0.33.0), as for run_shell
			}
		}
		if ask {
			if h := pureHeld(ctx, "Not run:"); h != "" {
				return h
			}
			v := a.pureChoiceWith(ctx, "Run this git command?", cmd, why, rule, map[string]any{"kind": "git"})
			if v == 0 {
				if ctx.Err() != nil {
					return "Not run: the turn was stopped."
				}
				pureDeclined(ctx, cmd)
				return "Not run: the user declined this git command."
			}
			if v == 2 && rule != "" {
				a.addRule(rule)
			}
		} else if r := a.pureFloor(ctx, cmd, "Not run:", "a git command", map[string]any{"kind": "git"}); r != "" {
			return r // Full access or a saved rule: git push still asks (Argus_Loop.md Invariant 7)
		}
	}
	if env.Status != nil {
		env.Status(jobCmd(strings.Join(append([]string{"git"}, argv...), " ")))
	}
	return a.pureExec(ctx, s, &env, cmd)
}

// pureLang is a language as run_code takes it ("" = not one of them).
func pureLang(l string) string {
	switch strings.ToLower(strings.TrimSpace(l)) {
	case "python", "py", "python3", "python2", "ipython":
		return "python"
	case "node", "nodejs", "node.js", "javascript", "js", "cjs", "mjs":
		return "node"
	case "bash", "sh", "shell", "zsh":
		return "bash"
	case "go", "golang":
		return "go"
	case "powershell", "pwsh", "ps", "ps1":
		return "powershell"
	}
	return ""
}

// guessLang is the language of a snippet sent with none.
func guessLang(code string) string {
	t := strings.TrimSpace(code)
	switch {
	case strings.HasPrefix(t, "#!"):
		first := strings.SplitN(t, "\n", 2)[0]
		for _, k := range []string{"python", "node", "bash", "sh", "pwsh"} {
			if strings.Contains(first, k) {
				return pureLang(k)
			}
		}
	case regexp.MustCompile(`(?m)^package main\b`).MatchString(t):
		return "go"
	case shellStart.MatchString(t):
		return "bash"
	case regexp.MustCompile(`console\.log\(|\brequire\(|^\s*(const|let) \w+ =|=>`).MatchString(t):
		return "node"
	}
	return "python"
}

// shellStart is a snippet whose first word is a common shell command (echo hi, ls -la, cd x && make).
var shellStart = regexp.MustCompile(`^(echo|ls|cd|cat|grep|find|mkdir|rm|cp|mv|touch|curl|wget|chmod|pwd|which|uname|df|du|ps|head|tail|sed|awk|sort|wc|make|npm|git)(\s|$)`)

var langLabel = map[string]string{"python": "Python", "node": "Node.js", "bash": "Shell", "go": "Go", "powershell": "PowerShell"}

// pureInterp is the program that runs a language on this computer and the file extension it takes ("" = none here).
func pureInterp(lang, code string) (prog, ext string) {
	look := func(names ...string) string {
		for _, n := range names {
			if _, err := exec.LookPath(n); err == nil {
				return n
			}
		}
		return ""
	}
	switch lang {
	case "python":
		if runtime.GOOS == "windows" {
			return look("python", "py", "python3"), ".py"
		}
		return look("python3", "python"), ".py"
	case "node":
		ext = ".cjs"
		if regexp.MustCompile(`(?m)^\s*(import\s.+\sfrom\s|import\s+['"]|export\s)`).MatchString(code) {
			ext = ".mjs"
		}
		return look("node"), ext
	case "bash":
		return look("bash", "sh"), ".sh"
	case "go":
		return look("go"), ".go"
	case "powershell":
		return look("pwsh", "powershell"), ".ps1"
	}
	return "", ""
}

var jobStartedLine = regexp.MustCompile(`^Job (\d+) started: `)

func (a *App) pureCodeRun(ctx context.Context, s *session, c llm.ToolCall) string {
	m := parseArgsMap(c.Function.Arguments)
	code, _ := m["code"].(string)
	if strings.TrimSpace(code) == "" {
		return "Not run: the call had no code. " + pureCodeName + " takes {\"language\": \"python\", \"code\": \"…\"}."
	}
	asked, _ := m["language"].(string)
	lang := pureLang(asked)
	if strings.TrimSpace(asked) == "" {
		lang = guessLang(code)
	} else if lang == "" {
		return "Not run: " + pureCodeName + " runs python, node, bash, go or powershell, not " + strings.TrimSpace(asked) + "."
	}
	if why := tools.Blocked(code); why != "" {
		return "Not run: " + why + ". " + brand.NAME + " doesn't run this in any mode."
	}
	if why := a.selfKillHeld(s, code); why != "" {
		return "Not run: " + why // Unreleased (pure_self.go): run_code reaches the same processes run_shell does
	}
	prog, ext := pureInterp(lang, code)
	if prog == "" {
		return "Not run: " + langLabel[lang] + " isn't installed on this computer."
	}
	env := *a.tenv(s)
	if env.Shell == nil {
		return "Not run: no working folder."
	}
	if a.workMode() == "plan" {
		return "Not run: Plan mode."
	}
	if a.approval() != "autopilot" {
		if h := pureHeld(ctx, "Not run:"); h != "" {
			return h
		}
		why := ""
		if tools.Risky(code) {
			why = "This code can change or delete things, or reach the internet."
		}
		if a.pureChoiceWith(ctx, "Run this code?", code, why, "", map[string]any{"kind": "code", "lang": langLabel[lang]}) == 0 {
			if ctx.Err() != nil {
				return "Not run: the turn was stopped."
			}
			pureDeclinedAs(ctx, code, "code")
			return "Not run: the user declined this code, so what it would print is unknown."
		}
	} else if why := tools.FloorReasonCode(code); why != "" { // B4: imports resolved (from shutil import rmtree as r)
		if r := a.pureFloorWhy(ctx, pureFloorTitle, code, why, "Not run:", "code", map[string]any{"kind": "code", "lang": langLabel[lang]}); r != "" {
			return r // Full access: code that pushes, publishes or deletes the user's files still asks (Invariant 7)
		}
	}
	name := ".argus-code-" + randHex(4) + ext
	if lang == "go" {
		name = "argus-code-" + randHex(4) + ext // the go tool skips files whose names start with . or _
	}
	full, ok := env.LocalPath(name)
	if !ok {
		return "Not run: no working folder."
	}
	if err := os.WriteFile(full, []byte(code), 0o644); err != nil {
		return "Not run: the snippet couldn't be written: " + err.Error() + "."
	}
	var argv []string
	switch lang {
	case "go":
		// Build first, outside the run's wait: a cold `go run` spends most of the wait compiling, so even a
		// hello-world came back as "Job started, no output yet". The build gets its own budget.
		bin := strings.TrimSuffix(name, ext) + ".bin"
		if runtime.GOOS == "windows" {
			bin = strings.TrimSuffix(name, ext) + ".exe"
		}
		binFull := filepath.Join(filepath.Dir(full), bin)
		if env.Status != nil {
			env.Status("Building Go")
		}
		bctx, cancel := context.WithTimeout(ctx, goBuildBudget)
		cmd := hidecmd.Hide(exec.CommandContext(bctx, prog, "build", "-o", bin, name))
		cmd.Dir = filepath.Dir(full)
		out, err := cmd.CombinedOutput()
		cancel()
		_ = os.Remove(full)
		if err != nil {
			_ = os.Remove(binFull)
			if bctx.Err() == context.DeadlineExceeded {
				return fmt.Sprintf("Not run: the Go build took longer than %s.", goBuildBudget)
			}
			return "exit 1 · build failed\n" + strings.TrimSpace(string(out))
		}
		full = binFull
		argv = []string{"." + string(filepath.Separator) + bin}
	case "powershell":
		argv = []string{prog, "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", name}
	default:
		argv = []string{prog, name}
	}
	if env.Status != nil {
		env.Status("Running " + langLabel[lang])
	}
	res := a.pureExec(ctx, s, &env, quoteLine(env.Shell.IsPowerShell(), argv))
	if mm := jobStartedLine.FindStringSubmatch(res); mm != nil && env.Jobs != nil {
		id, _ := strconv.Atoi(mm[1])
		owner, jobs := pureJobOwner(s), env.Jobs
		go func() { // the file goes when the job ends
			for {
				v, ok := jobs.View(id, owner)
				if !ok || !v.Running {
					_ = os.Remove(full)
					return
				}
				time.Sleep(time.Second)
			}
		}()
		return res
	}
	_ = os.Remove(full)
	return res
}

// goBuildBudget is how long run_code waits for `go build` before giving up; separate from the run's own wait.
var goBuildBudget = 2 * time.Minute

// ---------------- install_tool ----------------

var pkgName = regexp.MustCompile(`^[A-Za-z0-9@][A-Za-z0-9._+@/:=~^<>!,\[\]-]*$`)

// systemPMs are the package managers install_tool knows by name, in the order a computer's own is picked.
var systemPMs = []string{"winget", "choco", "scoop", "brew", "port", "apt", "dnf", "yum", "pacman", "zypper", "apk", "nix-env"}

// pmName is a manager as install_tool takes it ("" = unknown; "system" = this computer's).
func pmName(s string) string {
	switch l := strings.ToLower(strings.TrimSpace(s)); l {
	case "", "system", "os", "default", "auto", "native", "package manager", "packagemanager":
		return "system"
	case "pip", "pip3", "python", "pypi":
		return "pip"
	case "npm", "node", "nodejs", "npmjs":
		return "npm"
	case "pipx":
		return "pipx"
	case "go", "golang", "go install":
		return "go"
	case "cargo", "rust", "crates", "crates.io":
		return "cargo"
	case "apt-get", "aptitude", "debian", "ubuntu":
		return "apt"
	case "homebrew":
		return "brew"
	case "chocolatey":
		return "choco"
	case "nix":
		return "nix-env"
	default:
		for _, p := range systemPMs {
			if l == p {
				return p
			}
		}
	}
	return ""
}

// pmHook replaces the lookup of this computer's package managers in tests (nil = sysinfo, then PATH).
var pmHook func() []string

func (a *App) systemPM(env *tools.Env) string {
	var list []string
	if pmHook != nil {
		list = pmHook()
	} else if env.Info != nil {
		list = env.Info.Get().PkgManagers
	}
	if len(list) == 0 && pmHook == nil {
		for _, p := range systemPMs {
			if _, err := exec.LookPath(p); err == nil {
				list = append(list, p)
			}
		}
	}
	if len(list) == 0 {
		return ""
	}
	return list[0]
}

// sudoHook replaces how a system install gets admin rights in tests (nil = sudo when it needs no password, else
// pkexec on a desktop, else sudo -n, which fails at once instead of waiting for a password nobody can type).
var sudoHook func() []string

func adminPrefix() []string {
	if sudoHook != nil {
		return sudoHook()
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if hidecmd.Hide(exec.CommandContext(ctx, "sudo", "-n", "true")).Run() == nil {
		return []string{"sudo"}
	}
	if runtime.GOOS == "linux" && (os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "") {
		if _, err := exec.LookPath("pkexec"); err == nil {
			return []string{"pkexec"}
		}
	}
	return []string{"sudo", "-n"}
}

// installArgv is the command that installs pkgs with pm, or why there is none.
func installArgv(pm string, pkgs []string, cwd string) ([]string, string) {
	admin := func(argv ...string) []string { return append(adminPrefix(), argv...) }
	if len(pkgs) == 1 { // the friendly names the old loop knew (python → python3 python3-pip python3-venv on apt)
		if c := (sysinfo.Info{PkgManagers: []string{pm}}).InstallCommand(strings.ToLower(pkgs[0])); c != "" && !strings.Contains(c, "|") {
			f := strings.Fields(c)
			if len(f) > 0 && f[0] == "sudo" {
				return admin(f[1:]...), ""
			}
			return f, ""
		}
	}
	switch pm {
	case "apt":
		return admin(append([]string{"apt-get", "install", "-y"}, pkgs...)...), ""
	case "dnf", "yum", "zypper":
		return admin(append([]string{pm, "install", "-y"}, pkgs...)...), ""
	case "pacman":
		return admin(append([]string{"pacman", "-S", "--noconfirm", "--needed"}, pkgs...)...), ""
	case "apk":
		return admin(append([]string{"apk", "add"}, pkgs...)...), ""
	case "port":
		return admin(append([]string{"port", "install"}, pkgs...)...), ""
	case "brew":
		return append([]string{"brew", "install"}, pkgs...), ""
	case "winget":
		if len(pkgs) > 1 {
			return nil, "winget installs one package at a time."
		}
		return []string{"winget", "install", "-e", "--accept-source-agreements", "--accept-package-agreements", "--id", pkgs[0]}, ""
	case "choco":
		return append([]string{"choco", "install", "-y"}, pkgs...), ""
	case "scoop":
		return append([]string{"scoop", "install"}, pkgs...), ""
	case "nix-env":
		var out []string
		for _, p := range pkgs {
			out = append(out, "nixpkgs."+p)
		}
		return append([]string{"nix-env", "-iA"}, out...), ""
	case "npm":
		return append([]string{"npm", "install", "-g"}, pkgs...), ""
	case "pipx":
		return append([]string{"pipx", "install"}, pkgs...), ""
	case "cargo":
		return append([]string{"cargo", "install"}, pkgs...), ""
	case "go":
		out := []string{"go", "install"}
		for _, p := range pkgs {
			if !strings.Contains(p, "@") {
				p += "@latest"
			}
			out = append(out, p)
		}
		return out, ""
	case "pip":
		// The working folder's own virtual environment when it has one, else the user's site-packages.
		for _, v := range []string{".venv", "venv", "env"} {
			py := filepath.Join(cwd, v, "bin", "python")
			if runtime.GOOS == "windows" {
				py = filepath.Join(cwd, v, "Scripts", "python.exe")
			}
			if _, err := os.Stat(py); err == nil {
				return append([]string{py, "-m", "pip", "install"}, pkgs...), ""
			}
		}
		py := "python3"
		if runtime.GOOS == "windows" {
			py = "python"
		}
		return append([]string{py, "-m", "pip", "install", "--user"}, pkgs...), ""
	}
	return nil, pm + " isn't a package manager " + pureInstallName + " knows."
}

func (a *App) pureInstallRun(ctx context.Context, s *session, c llm.ToolCall) string {
	m := parseArgsMap(c.Function.Arguments)
	name, _ := m["name"].(string)
	pkgs := strings.Fields(name)
	if len(pkgs) == 0 {
		return "Not installed: the call had no package name. " + pureInstallName + " takes {\"name\": \"…\"}."
	}
	for _, p := range pkgs {
		if !pkgName.MatchString(p) {
			return "Not installed: " + strconv.Quote(p) + " isn't a package name."
		}
	}
	asked, _ := m["manager"].(string)
	pm := pmName(asked)
	if pm == "" {
		return "Not installed: " + install5Known(asked)
	}
	env := *a.tenv(s)
	if env.Shell == nil {
		return "Not installed: no working folder."
	}
	if pm == "system" {
		pm = a.systemPM(&env)
		if pm == "" {
			return "Not installed: no package manager was found on this computer."
		}
	}
	if a.workMode() == "plan" {
		return "Not installed: Plan mode."
	}
	argv, why := installArgv(pm, pkgs, env.Shell.Cwd())
	if why != "" {
		return "Not installed: " + why
	}
	prog := argv[0]
	if prog == "sudo" || prog == "pkexec" {
		for _, w := range argv[1:] {
			if !strings.HasPrefix(w, "-") {
				prog = w
				break
			}
		}
	}
	if _, err := exec.LookPath(prog); err != nil && !filepath.IsAbs(prog) {
		return "Not installed: " + prog + " isn't on this computer."
	}
	cmd := quoteLine(env.Shell.IsPowerShell(), argv)
	if why := tools.Blocked(cmd); why != "" {
		return "Not installed: " + why + ". " + brand.NAME + " doesn't run this in any mode."
	}
	if a.approval() != "autopilot" { // every install asks in Ask and Auto; no saved rule covers it
		if h := pureHeld(ctx, "Not installed:"); h != "" {
			return h
		}
		cardWhy := ""
		if argv[0] == "sudo" || argv[0] == "pkexec" {
			cardWhy = "This runs with administrator rights."
		}
		title := "Install " + strings.Join(pkgs, ", ") + "?"
		if a.pureChoiceWith(ctx, title, cmd, cardWhy, "", map[string]any{"kind": "install", "manager": pm, "pkgs": strings.Join(pkgs, " ")}) == 0 {
			if ctx.Err() != nil {
				return "Not installed: the turn was stopped."
			}
			pureDeclinedAs(ctx, cmd, "an install")
			return "Not installed: the user declined this install."
		}
	}
	if env.Status != nil {
		env.Status("Installing " + strings.Join(pkgs, " "))
	}
	res := a.pureExec(ctx, s, &env, cmd)
	if jobStartedLine.MatchString(res) {
		return res
	}
	code, body := splitExit(res)
	what := strings.Join(pkgs, ", ")
	tail, _ := jobTail(body, 20)
	if code == 0 {
		out := fmt.Sprintf("Installed %s with %s: %s exited with code 0.", what, pm, cmd)
		if tail != "" {
			out += " Last lines:\n" + tail
		}
		return capOutput(out, pureOutCap)
	}
	out := fmt.Sprintf("%s wasn't installed: %s exited with code %d.", what, cmd, code)
	if tail != "" {
		out += " Last lines:\n" + tail
	}
	return capOutput(out, pureOutCap)
}

func install5Known(asked string) string {
	return strconv.Quote(strings.TrimSpace(asked)) + " isn't a package manager " + pureInstallName + " knows (system, npm, pip, pipx, go, cargo, " + strings.Join(systemPMs, ", ") + ")."
}

var exitLine = regexp.MustCompile(`^exit (\d+) · [^\n]*`)

// splitExit reads run_shell's "exit N · cwd X\n…" result into the code and the output.
func splitExit(res string) (int, string) {
	mm := exitLine.FindStringSubmatch(res)
	if mm == nil {
		return -1, res
	}
	n, _ := strconv.Atoi(mm[1])
	return n, strings.TrimLeft(res[len(mm[0]):], "\n")
}
