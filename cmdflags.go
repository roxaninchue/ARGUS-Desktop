package main

// QA 2026-12-10 (argus/qa-guards): the options and scripts that turn a "look" program into a writer or a runner.
// readOnlyCmd (Auto and Plan run it with no card) and the "Always allow" rules both ask argsWriteOrRun before they
// trust a command. Long options are matched by prefix because GNU getopt and git accept any unambiguous
// abbreviation (sort --out=f is sort --output=f, tar --checkpoint-act is --checkpoint-action).

import (
	"context"
	"os"
	"os/exec"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/hidecmd"
	"path/filepath"
	"regexp"
	"strings"
)

// longPrefixOf is true when a (an option word, "=value" cut off) is an abbreviation of full at least min chars long.
func longPrefixOf(a, full string, min int) bool {
	if i := strings.IndexByte(a, '='); i >= 0 {
		a = a[:i]
	}
	return len(a) >= min && strings.HasPrefix(full, a)
}

// shortBundleHas is true for a single-dash word (-uo, -Ei, -avze) that carries any of the letters.
func shortBundleHas(a, letters string) bool {
	if len(a) < 2 || a[0] != '-' || a[1] == '-' {
		return false
	}
	return strings.ContainsAny(a[1:], letters)
}

// argsWriteOrRun is true when this program, given these words (after the program name, quotes trimmed), writes a
// file or runs another program.
func argsWriteOrRun(prog string, args []string) bool {
	var operands []string
	for _, w := range args {
		if !strings.HasPrefix(w, "-") {
			operands = append(operands, w)
		}
	}
	sub := ""
	if len(args) > 0 {
		sub = strings.ToLower(args[0])
	}
	for _, a := range args {
		switch prog {
		case "sed":
			if longPrefixOf(a, "--in-place", 4) || shortBundleHas(a, "i") {
				return true
			}
		case "sort":
			if longPrefixOf(a, "--output", 4) || longPrefixOf(a, "--compress-program", 5) || shortBundleHas(a, "o") {
				return true
			}
		case "tree":
			if a == "--output" || shortBundleHas(a, "o") {
				return true
			}
		case "fd", "fdfind":
			if strings.HasPrefix(a, "--exec") || shortBundleHas(a, "xX") {
				return true
			}
		case "rg":
			if a == "--pre" || strings.HasPrefix(a, "--pre=") {
				return true
			}
		case "tar":
			// each with the shortest abbreviation no harmless tar option shares (--checkpoint=N alone is fine)
			for _, o := range []struct {
				full string
				min  int
			}{{"--checkpoint-action", 13}, {"--use-compress-program", 6}, {"--to-command", 6}, {"--info-script", 5},
				{"--new-volume-script", 6}, {"--rmt-command", 5}, {"--rsh-command", 5}} {
				if longPrefixOf(a, o.full, o.min) {
					return true
				}
			}
			if a == "-F" || strings.HasPrefix(a, "-I") {
				return true
			}
		case "zip":
			if a == "-TT" || strings.HasPrefix(a, "--unzip-command") {
				return true
			}
		case "rsync":
			if longPrefixOf(a, "--rsh", 4) || shortBundleHas(a, "e") {
				return true
			}
		case "git":
			if longPrefixOf(a, "--output", 4) || a == "--ext-diff" {
				return true
			}
			switch sub {
			case "rebase":
				if a == "-x" || strings.HasPrefix(a, "-x") && !strings.HasPrefix(a, "--") || longPrefixOf(a, "--exec", 5) {
					return true
				}
			case "difftool", "mergetool":
				if a == "-x" || longPrefixOf(a, "--extcmd", 5) {
					return true
				}
			}
		}
	}
	switch prog {
	case "sed":
		// the scripts are each -e/--expression value, or else the first operand; the rest are files to read.
		// A script from a file (-f) can't be read here, so it counts as writing.
		var scripts []string
		first := true
		for i := 0; i < len(args); i++ {
			a := args[i]
			switch {
			case a == "-e" || a == "--expression":
				if i+1 < len(args) {
					scripts = append(scripts, args[i+1])
					i++
				}
			case strings.HasPrefix(a, "--expression="):
				scripts = append(scripts, strings.TrimPrefix(a, "--expression="))
			case a == "-f" || longPrefixOf(a, "--file", 4) || shortBundleHas(a, "f"):
				return true
			case !strings.HasPrefix(a, "-") && first:
				first = false
				scripts = append(scripts, "\x00"+a) // marked: only a script when no -e came
			}
		}
		explicit := false
		for _, sc := range scripts {
			if !strings.HasPrefix(sc, "\x00") {
				explicit = true
			}
		}
		for _, sc := range scripts {
			if strings.HasPrefix(sc, "\x00") {
				if explicit {
					continue
				}
				sc = strings.TrimPrefix(sc, "\x00")
			}
			if sedScriptWritesOrRuns(sc) {
				return true
			}
		}
	case "uniq":
		return len(operands) > 1 // uniq IN OUT writes OUT
	case "git":
		switch sub {
		case "remote":
			// only looking: git remote, git remote -v, git remote show/get-url
			if len(args) > 1 {
				switch strings.ToLower(args[1]) {
				case "-v", "--verbose", "show", "get-url":
				default:
					return true
				}
			}
		case "bisect":
			return len(args) > 1 && args[1] == "run"
		case "submodule":
			for _, a := range args[1:] {
				if a == "foreach" {
					return true
				}
			}
		case "filter-branch", "filter-repo", "send-email":
			return true
		}
	}
	return false
}

// sedScriptWritesOrRuns reads one sed script and is true when it has a w/W (write a file) or e (run a command)
// command, or an s command with the w or e flag. Unclear scripts count as writing (stricter).
func sedScriptWritesOrRuns(s string) bool {
	i, n := 0, len(s)
	skipSpace := func() {
		for i < n && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
	}
	// readDelimited skips text up to the next unescaped d, returning false when it never closes.
	readDelimited := func(d byte) bool {
		for i < n {
			if s[i] == '\\' {
				i += 2
				continue
			}
			if s[i] == d {
				i++
				return true
			}
			i++
		}
		return false
	}
	toEnd := func() { // a label or text argument runs to ; or newline
		for i < n && s[i] != ';' && s[i] != '\n' {
			i++
		}
	}
	for i < n {
		skipSpace()
		if i >= n {
			break
		}
		switch c := s[i]; {
		case c == ';' || c == '\n' || c == '{' || c == '}' || c == '!' || c == ',':
			i++
			continue
		case c >= '0' && c <= '9' || c == '$' || c == '~' || c == '+':
			i++
			continue
		case c == '/':
			i++
			if !readDelimited('/') {
				return true
			}
			for i < n && (s[i] == 'I' || s[i] == 'M') {
				i++
			}
			continue
		case c == '\\':
			if i+1 >= n {
				return true
			}
			d := s[i+1]
			i += 2
			if !readDelimited(d) {
				return true
			}
			continue
		case c == 'w' || c == 'W' || c == 'e':
			return true // w, W write a file; e runs a command
		case c == 's' || c == 'y':
			if i+1 >= n {
				return true
			}
			d := s[i+1]
			i += 2
			if !readDelimited(d) || !readDelimited(d) {
				return true
			}
			if c == 's' {
				for i < n && s[i] != ';' && s[i] != '\n' && s[i] != '}' {
					if s[i] == 'w' || s[i] == 'W' || s[i] == 'e' {
						return true
					}
					i++
				}
			}
			continue
		case c == ':' || c == 'b' || c == 't' || c == 'T' || c == 'a' || c == 'i' || c == 'c' || c == 'r' || c == 'R' || c == 'F' || c == 'q' || c == 'Q' || c == 'l' || c == 'L':
			i++
			toEnd()
			continue
		case strings.IndexByte("pPdDnNgGhHxz=", c) >= 0:
			i++
			continue
		default:
			return true // something this reader doesn't know: ask
		}
	}
	return false
}

// cmdWritesOrRuns is argsWriteOrRun for a whole command line (one part, no chains), split with shellWords (pure_keep.go).
func cmdWritesOrRuns(part string) bool {
	w := shellWords(strings.TrimSpace(part))
	if len(w) == 0 {
		return false
	}
	return argsWriteOrRun(progName(w[0]), w[1:])
}

// copiers write where they are told. A rule for one ("Always allow cp") stays inside the project folder: it never
// covers a command with a path that is absolute, in the home folder, a variable, or climbs out with ".." (QA
// 2026-12-10: rule cp covered cp /dev/null ~/.bashrc).
var copiers = map[string]bool{"cp": true, "mv": true, "ln": true, "install": true, "rsync": true, "copy": true,
	"move": true, "xcopy": true, "robocopy": true, "copy-item": true, "move-item": true, "ren": true, "rename": true}

// copiesOutside is true for a copier command with any path (operand or --opt=value) outside the project folder.
func copiesOutside(cmd string) bool {
	w := shellWords(strings.TrimSpace(cmd))
	if len(w) == 0 || !copiers[progName(w[0])] {
		return false
	}
	for _, a := range w[1:] {
		if strings.HasPrefix(a, "-") {
			if j := strings.IndexByte(a, '='); j >= 0 {
				a = a[j+1:]
			} else if a == "-t" || a == "--target-directory" || a == "-T" {
				continue // its value is the next word, checked as an operand
			} else {
				continue
			}
		}
		if outsidePath(a) {
			return true
		}
	}
	return false
}

// outsidePath is a path that leaves the working folder: absolute, a drive, the home folder, a variable or "..".
func outsidePath(p string) bool {
	if p == "" {
		return false
	}
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) || strings.HasPrefix(p, "~") || strings.ContainsAny(p, "$%") {
		return true
	}
	if len(p) >= 2 && p[1] == ':' {
		return true
	}
	for _, part := range strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == ".." {
			return true
		}
	}
	return false
}

// indirectDeleteTargets covers deletes that don't start with a delete verb (QA 2026-12-10, live run on argus-fortytwo:
// "find . -mindepth 1 -maxdepth 1 -exec rm -rf {} +" emptied a project with uncommitted work and an "only copy"
// note, and the two-step delete never held it). It returns the paths at risk and true when cmd deletes this way:
//   - find with -delete, or -exec/-execdir/-ok/-okdir running a delete verb: find's starting folders (default .);
//   - xargs running a delete verb: what it deletes comes from its input, so the working folder;
//   - git clean with -f: the untracked files git can't bring back, in the paths given (default .).
func indirectDeleteTargets(verb string, args []string) ([]string, bool) {
	switch verb {
	case "find", "fd", "fdfind":
		deletes := false
		for i, a := range args {
			switch a {
			case "-delete", "--delete":
				deletes = true
			case "-exec", "-execdir", "-ok", "-okdir", "-x", "-X", "--exec", "--exec-batch":
				if i+1 < len(args) && keepDelVerb[strings.ToLower(filepath.Base(args[i+1]))] {
					deletes = true
				}
			}
		}
		if !deletes {
			return nil, false
		}
		var starts []string
		if verb == "find" {
			for _, a := range args {
				if strings.HasPrefix(a, "-") || a == "(" || a == "!" || a == `\(` {
					break
				}
				starts = append(starts, a)
			}
		} else { // fd PATTERN [PATH...]: the paths after the pattern
			var ops []string
			takesValue := map[string]bool{"-e": true, "-t": true, "-E": true, "-d": true, "-S": true, "-c": true, "-j": true,
				"--extension": true, "--type": true, "--exclude": true, "--max-depth": true, "--min-depth": true, "--size": true}
		fdArgs:
			for i := 0; i < len(args); i++ {
				a := args[i]
				switch {
				case a == "-x" || a == "-X" || a == "--exec" || a == "--exec-batch":
					break fdArgs
				case takesValue[a]:
					i++
				case strings.HasPrefix(a, "-"):
				default:
					ops = append(ops, a)
				}
			}
			if len(ops) > 1 {
				starts = ops[1:]
			}
		}
		if len(starts) == 0 {
			starts = []string{"."}
		}
		return starts, true
	case "xargs":
		for _, a := range args {
			if strings.HasPrefix(a, "-") {
				continue
			}
			if keepDelVerb[strings.ToLower(filepath.Base(a))] {
				return []string{"."}, true
			}
			break
		}
	case "git":
		if len(args) > 0 && args[0] == "clean" {
			force, dry := false, false
			var paths []string
			for _, a := range args[1:] {
				switch {
				case a == "--force" || strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "f"):
					force = true
					if strings.Contains(a, "n") {
						dry = true
					}
				case a == "-n" || a == "--dry-run":
					dry = true
				case a == "--":
				case !strings.HasPrefix(a, "-"):
					paths = append(paths, a)
				}
			}
			if !force || dry {
				return nil, false
			}
			if len(paths) == 0 {
				paths = []string{"."}
			}
			return paths, true
		}
	}
	return nil, false
}

// delWrapper runs the command after it (and its own flags): nice rm, timeout 5 rm, nohup rm, doas rm, busybox rm.
var delWrapper = map[string]bool{"sudo": true, "doas": true, "command": true, "builtin": true, "exec": true, "env": true,
	"nice": true, "nohup": true, "time": true, "timeout": true, "ionice": true, "stdbuf": true, "busybox": true,
	"chronic": true, "unbuffer": true, "caffeinate": true, "systemd-run": true, "watch": false}

// delWrapperArg is a wrapper's own value (nice -n 10, timeout 30s, ionice -c 3).
var delWrapperArg = regexp.MustCompile(`^[0-9.]+[smhd]?$`)

// delInnerCommand is the command a shell runs: sh -c "…", bash -lc "…", powershell -Command "…", cmd /c ….
func delInnerCommand(verb string, args []string) (string, bool) {
	verb = strings.TrimSuffix(verb, ".exe")
	switch verb {
	case "sh", "bash", "zsh", "dash", "ksh", "fish", "ash":
		for i, a := range args {
			if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "c") && i+1 < len(args) {
				return args[i+1], true
			}
		}
	case "powershell", "pwsh":
		for i, a := range args {
			l := strings.ToLower(a)
			if (l == "-c" || l == "-command" || l == "/c") && i+1 < len(args) {
				return strings.Join(args[i+1:], " "), true
			}
		}
	case "cmd":
		for i, a := range args {
			l := strings.ToLower(a)
			if (l == "/c" || l == "/k") && i+1 < len(args) {
				return strings.Join(args[i+1:], " "), true
			}
		}
	}
	return "", false
}

// scriptDelete is a script's own delete of a named path: shutil.rmtree("x"), os.remove('x'), fs.rmSync("x"),
// unlink "x", FileUtils.rm_rf("x"), Remove-Item.
var scriptDelete = regexp.MustCompile(`(?:rmtree|os\.remove|os\.unlink|os\.rmdir|rmSync|rmdirSync|unlinkSync|fs\.rm|fs\.unlink|rm_rf|rm_r|FileUtils\.rm|unlink)\s*\(?\s*(?:glob\s*\(?\s*)?["']([^"']+)["']`)

// discardTargets are the paths a command throws away without being a delete: work git can't give back, a mirror
// with --delete, a move out of the folder, a file emptied in place, and a script's own delete of a named path.
func discardTargets(verb string, args []string) ([]string, bool) {
	ops := func(skipVal map[string]bool) []string {
		var o []string
		for i := 0; i < len(args); i++ {
			a := args[i]
			switch {
			case a == "--":
			case skipVal[a]:
				i++
			case strings.HasPrefix(a, "-") || strings.HasPrefix(a, ">"):
			default:
				o = append(o, a)
			}
		}
		return o
	}
	switch strings.TrimSuffix(verb, ".exe") {
	case "python", "python3", "py", "node", "deno", "bun", "perl", "ruby", "php":
		var t []string
		for _, a := range args {
			for _, m := range scriptDelete.FindAllStringSubmatch(a, -1) {
				t = append(t, m[1])
			}
		}
		return t, len(t) > 0
	case "git":
		if len(args) == 0 {
			return nil, false
		}
		switch args[0] {
		case "reset":
			for _, a := range args[1:] {
				if a == "--hard" || a == "--merge" || a == "--keep" {
					return []string{gitChanged + "."}, true
				}
			}
		case "checkout", "restore":
			rest := args[1:]
			staged, dash := false, -1
			for i, a := range rest {
				if a == "--staged" || a == "-S" {
					staged = true
				}
				if a == "--" && dash < 0 {
					dash = i
				}
			}
			if staged && args[0] == "restore" {
				for _, a := range rest {
					if a == "--worktree" || a == "-W" {
						staged = false
					}
				}
				if staged {
					return nil, false
				}
			}
			var t []string
			if dash >= 0 {
				for _, a := range rest[dash+1:] {
					t = append(t, gitChanged+a)
				}
			} else if args[0] == "restore" {
				for _, a := range rest {
					if !strings.HasPrefix(a, "-") {
						t = append(t, gitChanged+a)
					}
				}
			} else {
				for _, a := range rest {
					if a == "." || a == "*" || a == ":/" {
						t = append(t, gitChanged+".")
					}
				}
			}
			return t, len(t) > 0
		}
	case "rsync":
		del := false
		for _, a := range args {
			if strings.HasPrefix(a, "--delete") || a == "--remove-source-files" {
				del = true
			}
		}
		if o := ops(map[string]bool{"-e": true, "--rsh": true, "--exclude": true, "--include": true}); del && len(o) >= 2 {
			return o[len(o)-1:], true
		}
	case "mv", "move", "move-item", "mi":
		o := ops(map[string]bool{"-t": true, "--target-directory": true, "-S": true, "--suffix": true})
		if len(o) >= 2 && outsidePath(o[len(o)-1]) {
			return o[:len(o)-1], true
		}
	case "truncate":
		if o := ops(map[string]bool{"-s": true, "--size": true, "-r": true, "--reference": true}); len(o) > 0 {
			return o, true
		}
	case "clear-content", "clc":
		if o := ops(map[string]bool{"-Path": true}); len(o) > 0 {
			return o, true
		}
	case ":", "true", "cat", "echo", "printf":
		if verb == "cat" && (len(args) == 0 || args[0] != "/dev/null") {
			return nil, false
		}
		if (verb == "echo" || verb == "printf") && len(args) > 2 {
			return nil, false // writes text, not an empty file
		}
		for i, a := range args {
			if a == ">" && i+1 < len(args) {
				return []string{args[i+1]}, true
			}
			if strings.HasPrefix(a, ">") && !strings.HasPrefix(a, ">>") && len(a) > 1 {
				return []string{a[1:]}, true
			}
		}
	}
	if strings.HasPrefix(verb, ">") && !strings.HasPrefix(verb, ">>") { // "> notes.md" empties it
		if len(verb) > 1 {
			return []string{verb[1:]}, true
		}
		if len(args) > 0 {
			return args[:1], true
		}
	}
	return nil, false
}

// delTargetPath places a target in the folder an earlier cd moved to, and reads a variable the command sets in a
// loop (rm -rf "$f") as the whole folder: what it names can't be known before it runs.
func delTargetPath(a, dir string) string {
	if strings.ContainsAny(a, "$`%") {
		missing := false
		e := os.Expand(a, func(k string) string {
			v, ok := os.LookupEnv(k)
			if !ok || v == "" {
				missing = true
			}
			return v
		})
		if missing || strings.ContainsAny(e, "`%") {
			a = "."
		} else {
			a = e
		}
	}
	if dir == "" || filepath.IsAbs(a) || strings.HasPrefix(a, "~") || (len(a) >= 2 && a[1] == ':') {
		return a
	}
	return filepath.ToSlash(filepath.Join(dir, a)) // "../bakery" on every OS, as the command wrote it
}

// scriptRun is a command that runs inline code (python -c, node -e, perl -e, a heredoc into python).
var scriptRun = regexp.MustCompile(`(?i)\b(python[0-9.]*|py|node|deno|bun|perl|ruby|php)(\.exe)?\s+(-[a-z]*[ce]\b|-\s|<<|-$)`)

// gitChanged marks a target where only the files with uncommitted changes are lost (git reset --hard, git checkout
// -- x): the committed copy of the rest comes back with the command itself. delResolve narrows it to those files.
const gitChanged = "git-changed:"

// gitChangedFiles are the files under p (in cwd) whose uncommitted changes a git discard would lose.
func gitChangedFiles(p, cwd string) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c := hidecmd.Hide(exec.CommandContext(ctx, "git", "-C", cwd, "diff", "--name-only", "--relative", "HEAD", "--", p))
	b, err := c.Output()
	if err != nil {
		return nil
	}
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}
