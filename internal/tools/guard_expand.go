package tools

// runsOf reads a command the way a shell (or a script's call to one) will run it, so the floor checks see the
// commands themselves rather than the text around them (Argus_Loop.md Invariant 7: deleting the user's data and
// anything public always need a yes, in Full access too). Push B review, 2026-12-14: these all ran in Full access
// with no card, because the checks matched the raw text:
//
//	subprocess.run(['git','push','origin','main'])     a script's argument list ("git push" never appears as text)
//	execFileSync('git',['push'])  spawn('rm',['-rf', os.homedir()+'/x'])
//	bash <<'EOF' / rm -rf ~/x / EOF                     a heredoc fed to a shell (heredoc bodies were always skipped)
//	bash -euo pipefail -c 'rm -rf ~/x'                  a shell option that takes a value hid the -c
//
// and these asked though nothing is published or deleted (a word inside a message or a search isn't a command):
//
//	git commit -m 'Fix git push docs'   echo "npm publish"   grep -r "rm -rf" .   command -v rm
//
// runsOf returns one line per simple command it finds, with quotes and escapes resolved, wrappers (sudo, env,
// sh -c, xargs, timeout, …) taken off, the bodies of heredocs and -c strings that a shell or an interpreter runs
// read as commands, and the data arguments of commands that only print or search dropped. It is still pattern
// matching, not a sandbox: a command assembled at run time (a variable from a file, base64, a script written
// earlier and run later) can get past it. It only ever adds what the checks look at: the raw text is checked too.
//
// B1 (Push B review, 2026-12-14): where runsOf stops reading (past expandMax, or nesting past expandDepth) it hands
// back the raw text as well, so every check that reads runsOf sees at least what it saw on the raw text before Push
// B. xargs sh -c and a printout written to a file that the same command line then runs are read as commands too.

import (
	"regexp"
	"strconv"
	"strings"
)

// expandDepth bounds nested reading (sh -c inside python -c inside a heredoc …).
const expandDepth = 6

// expandMax bounds how much text is read; a longer snippet is read up to here (the raw checks still see all of it).
const expandMax = 256 << 10

// runsOf is cmd as the simple commands it runs, one per line. It reads backslashes both ways (a POSIX escape, as
// in g\it, and a Windows path separator, as in C:\Users) and keeps the lines of both.
func runsOf(cmd string) string {
	x, _, cut := readCmd(cmd, true)
	if cut { // not all of it was read: the raw text is checked too, as before Push B
		return x + "\n" + cmd
	}
	return x
}

// runsOfAll is runsOf that also reads the strings a script only prints or keeps (print('rm -rf /tmp/x'),
// msg = "…"): risky's Auto card reads them as main did; the floor doesn't (false positives, Push B review).
func runsOfAll(cmd string) string {
	x, _, cut := readCmd(cmd, false)
	if cut { // not all of it was read: the raw text is checked too, as before Push B
		return x + "\n" + cmd
	}
	return x
}

// readCmd is runsOf without the fallback, plus the code cmd hands to script interpreters (python -c, node -e, a
// heredoc or a pipe into python3, a script file written earlier on the line), for the delete checks that read code.
// cut is true when it stopped reading (the text is longer than expandMax, or nesting went past expandDepth).
func readCmd(cmd string, gate bool) (lines string, codes []string, cut bool) {
	cut = len(cmd) > expandMax
	raw := cmd
	if cut {
		raw = cmd[:expandMax]
	}
	seen := map[string]bool{}
	var out []string
	for _, posix := range []bool{true, false} {
		x := &expander{posix: posix, vars: map[string]string{}, cut: &cut, codes: &codes, strs: map[string]string{}, gitAlias: map[string]string{}, ungated: !gate}
		for _, l := range x.text(raw, 0) {
			if l = strings.TrimSpace(l); l != "" && !seen[l] {
				seen[l] = true
				out = append(out, l)
			}
		}
	}
	return strings.Join(out, "\n"), codes, cut
}

type expander struct {
	posix bool
	vars  map[string]string // NAME=value set earlier in the same command line ($NAME reads it)
	cut   *bool             // set when reading stopped at a limit (runsOf then adds the raw text)
	codes *[]string         // code handed to a script interpreter (readCmd)
	// strs are a script's string variables (c = "git push"): read as a command only when passed to a call that
	// isn't a printout (os.system(c), not print(c)).
	strs map[string]string
	// gitAlias are git aliases set on this command line (git -c alias.x=push, git config alias.x push).
	gitAlias map[string]string
	ungated  bool // read printed and kept strings as commands too (runsOfAll)
	// stopAtInterp makes unwrap stop at a shell or an interpreter instead of reading its -c string (pipedToInterp
	// asks whether a pipe reaches one: xargs sh -c '{}' does).
	stopAtInterp bool
}

// code records code handed to a script interpreter.
func (x *expander) code(s string) {
	if x.codes != nil && strings.TrimSpace(s) != "" {
		*x.codes = append(*x.codes, s)
	}
}

// limit records that reading stopped early.
func (x *expander) limit() {
	if x.cut != nil {
		*x.cut = true
	}
}

// shWord is one word: its text with quotes resolved; quoted when any part was quoted; spaced when a quoted part
// held whitespace (a string the program gets, not a word the shell split).
type shWord struct {
	s              string
	quoted, spaced bool
}

// shCmd is one simple command; pipe means its output feeds the next one. call is the word just before the ( that
// started it, in script code (print, os.system, console.log); "" when it didn't start with (.
type shCmd struct {
	w    []shWord
	pipe bool
	call string
}

var (
	heredocOp = regexp.MustCompile(`<<(-?)\s*(?:'([^'\n]*)'|"([^"\n]*)"|\\?([\w.@/+-]+))`)
	ifsVar    = regexp.MustCompile(`\$\{IFS[^}]*\}|\$IFS\b`)
)

// text expands a whole text: heredocs first (their bodies are read only when the line feeds an interpreter), then
// each line's commands.
func (x *expander) text(s string, depth int) []string {
	if depth > expandDepth {
		x.limit()
		return nil
	}
	s = ifsVar.ReplaceAllString(s, " ")
	lines := strings.Split(strings.ReplaceAll(s, "\r", "\n"), "\n")
	var out []string
	var buf []string // lines of shell text not yet read (joined, so a quote may span lines)
	flush := func() {
		if len(buf) > 0 {
			out = append(out, x.commands(strings.Join(buf, "\n"), depth)...)
			buf = nil
		}
	}
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		ms := heredocOp.FindAllStringSubmatchIndex(l, -1)
		var ends []struct {
			word string
			tabs bool
		}
		for _, m := range ms {
			if m[0] > 0 && l[m[0]-1] == '<' {
				continue // <<< is a here-string, read as a word
			}
			w := ""
			for _, k := range []int{2, 3, 4} {
				if m[2*k] >= 0 {
					w = l[m[2*k]:m[2*k+1]]
				}
			}
			if w == "" {
				continue
			}
			ends = append(ends, struct {
				word string
				tabs bool
			}{w, m[3] > m[2]})
		}
		buf = append(buf, l)
		if len(ends) == 0 {
			continue
		}
		feeds, code := x.feedsInterp(l)
		for _, e := range ends {
			// The body runs to the line that ends it. With no such line it isn't a heredoc ($((1<<2)), a "<<"
			// inside a string): the lines after it are read as commands, never skipped.
			end := -1
			for k := i + 1; k < len(lines); k++ {
				t := lines[k]
				if e.tabs {
					t = strings.TrimLeft(t, "\t")
				}
				if strings.TrimSpace(t) == e.word {
					end = k
					break
				}
			}
			if end < 0 {
				continue
			}
			body := lines[i+1 : end]
			i = end
			if feeds { // bash <<EOF, python3 - <<EOF, cat <<EOF | sh: the body runs
				flush()
				if code {
					x.code(strings.Join(body, "\n"))
				}
				out = append(out, x.text(strings.Join(body, "\n"), depth+1)...)
			} // cat > file <<EOF: the body is a file's text, not commands
		}
	}
	flush()
	return out
}

// feedsInterp is true when a line with a heredoc runs a shell or an interpreter anywhere on it: its stdin, a pipe
// or a later command may run the body (cat <<EOF > x.sh && bash x.sh runs it too).
func (x *expander) feedsInterp(line string) (feeds, code bool) {
	y := &expander{posix: x.posix, vars: map[string]string{}, cut: x.cut, stopAtInterp: true, strs: map[string]string{}, gitAlias: map[string]string{}}
	cmds, _ := y.lex(line)
	for _, c := range cmds {
		argv, _ := y.unwrap(c.w, 0)
		for _, w := range argv {
			if n := cmdName(w.s); isInterp(n) {
				feeds = true
				code = code || codeInterp.MatchString(n)
			}
		}
	}
	return feeds, code
}

// commands lexes shell text into simple commands and turns each into lines.
func (x *expander) commands(s string, depth int) []string {
	cmds, nested := x.lex(s)
	var out []string
	written := map[string]string{} // echo 'git push' > x.sh: the file's text, for a later sh x.sh on this line
	for _, n := range nested {     // $(…) and `…` run too
		out = append(out, x.text(n, depth+1)...)
	}
	for i, c := range cmds {
		argv, more := x.unwrap(c.w, depth)
		for _, n := range more {
			out = append(out, x.text(n, depth+1)...)
		}
		if len(argv) == 0 {
			continue
		}
		// Script code: an assignment (cmd = ['git','push']; args = ["rm","-rf",p]) reads as its value; a single string
		// (c = "git push") is kept, and read only if a call that runs commands gets it (os.system(c)).
		if len(argv) > 2 && argv[1].s == "=" {
			if len(argv) == 3 && argv[2].spaced && !x.ungated {
				x.strs[argv[0].s] = argv[2].s
				continue
			}
			argv = argv[2:]
		}
		// The arguments of a call that only prints, logs or compares text are data: print('git push'),
		// console.log('npm publish'), raise ValueError('rm -rf failed') (false positives, Push B review).
		if c.call != "" && harmlessCall(c.call) && !x.ungated {
			continue
		}
		if c.call != "" && !argv[0].quoted {
			if v, ok := x.strs[argv[0].s]; ok { // c = "git push"; os.system(c)
				out = append(out, x.text(v, depth+1)...)
			}
		}
		// A quoted string where a program name goes is a command line a script hands to a shell:
		// os.system("git push"), subprocess.call('rm -rf x', shell=True), watch 'npm publish'.
		if argv[0].spaced {
			out = append(out, x.text(joinWords(argv), depth+1)...)
			continue
		}
		name := cmdName(argv[0].s)
		if isInterp(name) { // bash <<< 'rm -rf ~/x', python3 <<< "…": the here-string is the code
			for k, w := range argv[1:] {
				hs := ""
				if w.s == "<<<" && k+2 < len(argv) {
					hs = argv[k+2].s
				} else if strings.HasPrefix(w.s, "<<<") && len(w.s) > 3 {
					hs = w.s[3:]
				}
				if hs != "" {
					if codeInterp.MatchString(name) {
						x.code(hs)
					}
					out = append(out, x.text(hs, depth+1)...)
				}
			}
		}
		if nonExec[name] || name == "command" && len(argv) > 1 && (argv[1].s == "-v" || argv[1].s == "-V") {
			if in := x.pipedToInterp(cmds, i, depth); in != "" { // echo 'rm -rf ~/x' | sh: what it prints runs
				t := strings.ReplaceAll(joinWords(argv[1:]), `\n`, "\n")
				if codeInterp.MatchString(in) {
					x.code(t)
				}
				out = append(out, x.text(t, depth+1)...)
			}
			if f, data := redirectTarget(argv); f != "" && (name == "echo" || name == "printf" || name == "write-output") {
				written[f] += strings.ReplaceAll(data, `\n`, "\n") + "\n"
			}
			out = append(out, keepRedirects(argv))
			continue
		}
		if f := runsFile(argv); f != "" && written[f] != "" { // echo git push > x.sh; sh x.sh
			if codeInterp.MatchString(name) {
				x.code(written[f])
			}
			out = append(out, x.text(written[f], depth+1)...)
		}
		argv = dropMessages(argv)
		if name == "git" { // global options taken off, aliases read (should-fix, Push B review)
			canon, run := x.gitCanon(argv)
			if run != "" {
				out = append(out, x.text(run, depth+1)...)
			}
			if canon != "" {
				out = append(out, canon)
			}
		}
		if name == "find" { // find … -exec rm {} \; runs rm on each file (B3, Push B review)
			for _, run := range findExecs(argv) {
				out = append(out, x.text(quoteWords(run), depth+1)...)
			}
		}
		// sh -c '…' further along (find -exec sh -c, docker exec c bash -lc, ssh host sh -c): read the string too.
		for k := 1; k < len(argv); k++ {
			if shellNames[cmdName(argv[k].s)] {
				if str, ok := shellC(argv[k+1:]); ok {
					out = append(out, x.text(str, depth+1)...)
				}
			}
		}
		out = append(out, joinWords(argv))
	}
	return out
}

// pipedToInterp is the shell or interpreter that command i's output reaches later in its pipeline, directly or
// through a wrapper (sudo bash, xargs -I{} sh -c '{}', xargs bash -c); "" = none.
func (x *expander) pipedToInterp(cmds []shCmd, i, depth int) string {
	y := *x
	y.stopAtInterp = true
	for j := i; j+1 < len(cmds) && cmds[j].pipe; j++ {
		argv, _ := y.unwrap(cmds[j+1].w, depth)
		if len(argv) > 0 && isInterp(cmdName(argv[0].s)) {
			return cmdName(argv[0].s)
		}
	}
	return ""
}

// harmlessCalls are script calls whose string arguments are text: printing, logging, building or comparing a
// string, an error to raise. Their arguments aren't read as commands.
var harmlessCalls = set("print", "println", "printf", "sprintf", "fprintf", "eprintln", "format", "puts", "echo", "log",
	"info", "debug", "warn", "warning", "error", "trace", "critical", "write", "writeln", "writeline", "alert", "say",
	"includes", "contains", "startswith", "endswith", "indexof", "match", "search", "replace", "split", "compile",
	"assert", "expect", "describe", "it", "test", "comment", "append", "push", "add", "str", "repr", "len", "dedent",
	"t", "gettext", "_", "write-host", "write-output", "write-verbose", "die", "croak", "panic", "errorf", "logf",
	"fatal", "fatalf", "printline", "insert", "set", "get", "has", "join", "strip", "lower", "upper", "encode", "decode")

// harmlessCall is a call (print, console.log, logging.info, raise ValueError) whose arguments are only text.
func harmlessCall(call string) bool {
	c := call
	if i := strings.LastIndexAny(c, ".:"); i >= 0 {
		c = c[i+1:]
	}
	c = strings.ToLower(c)
	return harmlessCalls[c] || strings.HasSuffix(c, "error") || strings.HasSuffix(c, "exception") || strings.HasSuffix(c, "warning")
}

// gitValOpts are git's global options that take the next word as their value.
var gitValOpts = set("-C", "-c", "--git-dir", "--work-tree", "--namespace", "--config-env", "--super-prefix", "--list-cmds")

// gitSub is the index of git's subcommand in argv (after its global options); len(argv) when there is none.
func gitSub(argv []shWord) int {
	i := 1
	for i < len(argv) && strings.HasPrefix(argv[i].s, "-") {
		if gitValOpts[argv[i].s] {
			i++
		}
		i++
	}
	return min(i, len(argv))
}

// gitCanon reads a git command with its global options taken off (git -c "a=b c" -C repo push is git push) and its
// aliases put in: an alias set on this line (git -c alias.x=push x, git config alias.x push && git x) becomes its
// value, and one that starts with ! is a shell line (run). canon is "" when it is the same as the line.
func (x *expander) gitCanon(argv []shWord) (canon, run string) {
	for i := 1; i+1 < len(argv) && strings.HasPrefix(argv[i].s, "-"); i++ {
		if argv[i].s == "-c" {
			if k, v, ok := strings.Cut(argv[i+1].s, "="); ok && strings.HasPrefix(strings.ToLower(k), "alias.") {
				x.gitAlias[k[6:]] = v
			}
		}
		if gitValOpts[argv[i].s] {
			i++
		}
	}
	i := gitSub(argv)
	if i >= len(argv) {
		return "", ""
	}
	sub := argv[i:]
	if sub[0].s == "config" { // git config [--global] alias.x 'push -f'
		for k := 1; k+1 < len(sub); k++ {
			if strings.HasPrefix(strings.ToLower(sub[k].s), "alias.") {
				x.gitAlias[sub[k].s[6:]] = joinWords(sub[k+1:])
				break
			}
		}
	}
	words := []string{"git"}
	if v, ok := x.gitAlias[sub[0].s]; ok {
		if strings.HasPrefix(v, "!") {
			return "", strings.TrimPrefix(v, "!") + " " + joinWords(sub[1:])
		}
		words = append(words, v)
		sub = sub[1:]
	} else if i == 1 {
		return "", ""
	}
	for _, w := range sub {
		words = append(words, w.s)
	}
	return strings.Join(words, " "), ""
}

func joinWords(ws []shWord) string {
	p := make([]string, 0, len(ws))
	for _, w := range ws {
		p = append(p, w.s)
	}
	return strings.Join(p, " ")
}

// findExecs are the commands find runs: the words after -exec, -execdir, -ok or -okdir up to ; (\; or ';') or +.
func findExecs(argv []shWord) [][]shWord {
	var runs [][]shWord
	for k := 1; k < len(argv); k++ {
		switch argv[k].s {
		case "-exec", "-execdir", "-ok", "-okdir":
		default:
			continue
		}
		j := k + 1
		for j < len(argv) && argv[j].s != ";" && argv[j].s != "+" && argv[j].s != `\` && argv[j].s != `\;` {
			j++
		}
		if j > k+1 {
			runs = append(runs, argv[k+1:j])
		}
		k = j
	}
	return runs
}

// quoteWords joins words back into shell text, single-quoting any word a shell would split or read.
func quoteWords(ws []shWord) string {
	p := make([]string, 0, len(ws))
	for _, w := range ws {
		if w.s == "" || strings.ContainsAny(w.s, " \t\n'\"\\$`;&|<>(){}*?[]#~!") && w.s != "{}" {
			p = append(p, "'"+strings.ReplaceAll(w.s, "'", `'\''`)+"'")
			continue
		}
		p = append(p, w.s)
	}
	return strings.Join(p, " ")
}

// redirectTarget is the file a printing command writes to (echo … > f, printf … >> f) and the text it writes.
func redirectTarget(argv []shWord) (file, data string) {
	var d []string
	for i := 1; i < len(argv); i++ {
		w := argv[i]
		t := strings.TrimLeft(w.s, "1")
		if !w.quoted && strings.HasPrefix(t, ">") {
			f := strings.TrimLeft(t, ">|")
			if f == "" && i+1 < len(argv) {
				i++
				f = argv[i].s
			}
			if f != "" && !strings.HasPrefix(f, "&") {
				file = cleanRunPath(f)
			}
			continue
		}
		d = append(d, w.s)
	}
	return file, strings.Join(d, " ")
}

// runsFile is the script file a command runs: sh x.sh, bash -e ./x.sh, python3 x.py, source x.sh, . x.sh, ./x.sh.
func runsFile(argv []shWord) string {
	name := cmdName(argv[0].s)
	if isInterp(name) || name == "source" || name == "." {
		for _, w := range argv[1:] {
			if strings.HasPrefix(w.s, "-") || strings.HasPrefix(w.s, "+") {
				continue
			}
			return cleanRunPath(w.s)
		}
		return ""
	}
	if strings.ContainsAny(argv[0].s, `/\`) {
		return cleanRunPath(argv[0].s)
	}
	return ""
}

func cleanRunPath(p string) string { return strings.TrimPrefix(strings.TrimPrefix(p, "./"), ".\\") }

// keepRedirects is a printing command without its data, keeping its redirects (echo > notes.txt empties a file).
func keepRedirects(argv []shWord) string {
	p := []string{argv[0].s}
	for _, w := range argv[1:] {
		t := strings.TrimLeft(w.s, "0123456789&")
		if !w.quoted && (strings.HasPrefix(t, ">") || strings.HasPrefix(t, "<")) {
			p = append(p, w.s)
		}
	}
	return strings.Join(p, " ")
}

// nonExec are commands whose arguments are text they print, search for or look up, never commands they run.
var nonExec = map[string]bool{
	"echo": true, "printf": true, "which": true, "type": true, "whereis": true, "whatis": true, "man": true,
	"help": true, "apropos": true, "grep": true, "egrep": true, "fgrep": true, "rg": true, "ag": true, "ack": true,
	"write-host": true, "write-output": true, "select-string": true, "get-command": true, "hash": true,
}

// msgTools take a commit or tag message after -m/--message/-F; the message is text, not a command.
var msgTools = map[string]bool{"git": true, "hg": true, "svn": true, "jj": true, "sl": true}

// dropMessages takes the messages out of git commit -m '…' (and git tag/merge/stash -m, hg/svn commit -m), and the
// pattern out of git grep, so "git commit -m 'Fix git push docs'" isn't a push.
func dropMessages(argv []shWord) []shWord {
	if !msgTools[cmdName(argv[0].s)] {
		return argv
	}
	out := []shWord{argv[0]}
	logLike := false // git log/show/diff -S/-G <pattern>, --author: a search, not a command
	if cmdName(argv[0].s) == "git" {
		if k := gitSub(argv); k < len(argv) {
			switch argv[k].s {
			case "log", "show", "diff", "whatchanged", "rev-list", "reflog", "shortlog", "blame", "range-diff":
				logLike = true
			}
		}
	}
	for i := 1; i < len(argv); i++ {
		a := argv[i].s
		switch {
		case logLike && (a == "-S" || a == "-G" || a == "--author" || a == "--committer"):
			i++
			continue
		case logLike && (strings.HasPrefix(a, "-S") || strings.HasPrefix(a, "-G") || strings.HasPrefix(a, "--author=") || strings.HasPrefix(a, "--committer=")):
			continue
		case a == "grep" && cmdName(argv[0].s) == "git":
			return append(out, argv[i]) // git grep <pattern>: a search
		case a == "--message" || a == "--file" || a == "--grep":
			i++
		case strings.HasPrefix(a, "--message=") || strings.HasPrefix(a, "--file=") || strings.HasPrefix(a, "--grep="):
		case len(a) > 1 && a[0] == '-' && a[1] != '-' && strings.ContainsAny(a[1:], "mF"):
			// -m msg, -am msg, -mmsg: the message is the rest of the word, or the next word.
			k := strings.IndexAny(a[1:], "mF") + 1
			if k == len(a)-1 {
				i++
			}
			out = append(out, shWord{s: a[:k+1]})
		default:
			out = append(out, argv[i])
		}
	}
	return out
}

// shellNames are the shells whose -c string, stdin or heredoc is a command line.
var shellNames = map[string]bool{"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true, "mksh": true, "ash": true,
	"fish": true, "csh": true, "tcsh": true, "yash": true, "posh": true, "rbash": true}

var codeInterp = regexp.MustCompile(`^(python[\d.]*|pypy[\d.]*|ipython[\d.]*|node|nodejs|deno|bun|perl[\d.]*|ruby[\d.]*|pwsh|powershell|php[\d.]*|lua[\d.]*|luajit|osascript|tclsh|rscript|julia|elixir|swift|groovy|jshell)$`)

// isInterp is a shell or a script interpreter: its stdin (a heredoc, a pipe) is code it runs.
func isInterp(name string) bool { return shellNames[name] || codeInterp.MatchString(name) }

// shellC is the -c string of a shell's arguments (after the shell's name). Options that take a value consume it:
// -o pipefail, +o posix, -O extglob, --rcfile f; a bundle like -euo or -xec counts each o/O; + options are options
// too (+e, +x). ok is false when there is no -c (a script file, or stdin).
func shellC(args []shWord) (string, bool) {
	if k, ok := shellCAt(args); ok {
		return args[k].s, true
	}
	return "", false
}

// shellCAt is the index in args of the -c string (see shellC).
func shellCAt(args []shWord) (int, bool) {
	c := false
	for i := 0; i < len(args); i++ {
		a := args[i].s
		switch {
		case a == "--":
			i = len(args)
		case a == "--rcfile" || a == "--init-file":
			i++
		case strings.HasPrefix(a, "--"):
		case len(a) > 1 && (a[0] == '-' || a[0] == '+'):
			for _, r := range a[1:] {
				switch r {
				case 'c':
					c = true
				case 'o', 'O':
					i++
				}
			}
		default:
			if c {
				return i, true
			}
			return 0, false
		}
	}
	return 0, false
}

// codeFlags are the options that hand an interpreter code on its command line.
var codeFlags = map[string]bool{"-c": true, "-e": true, "-E": true, "--eval": true, "-p": true, "--print": true,
	"-r": true, "-command": true, "-Command": true, "-COMMAND": true, "/c": true, "/C": true}

// wrapVal are a wrapper's options that take a value as the next word.
var wrapVal = map[string]map[string]bool{
	"sudo":   set("-u", "-g", "-p", "-C", "-D", "-h", "-r", "-t", "-U", "-T", "--user", "--group", "--prompt", "--chdir", "--host", "--role", "--type", "--other-user", "--command-timeout", "--close-from"),
	"doas":   set("-u", "-C"),
	"env":    set("-u", "-C", "--unset", "--chdir", "-S", "--split-string"),
	"time":   set("-f", "-o", "--format", "--output"),
	"exec":   set("-a"),
	"xargs":  set("-I", "-L", "-n", "-P", "-s", "-d", "-E", "-e", "-a", "--max-args", "--max-procs", "--max-chars", "--delimiter", "--arg-file", "--eof", "--replace", "--max-lines"),
	"strace": set("-e", "-o", "-p", "-s", "-u", "-E", "-P", "-a", "-b", "-I", "-X", "-O", "-S"),
	"ltrace": set("-e", "-o", "-p", "-s", "-u", "-a", "-n"),
	"parallel": set("-j", "-S", "-a", "-d", "-I", "-E", "-L", "-n", "-N", "--jobs", "--sshlogin", "--arg-file", "--delimiter", "--colsep", "--joblog", "--results", "--tmpdir", "--workdir", "--wd", "--timeout", "--delay", "--retries", "--halt", "--load", "--memfree", "--basefile",
		"--return", "--transfer", "--env", "--tag", "--tagstring"),
	"nice":        set("-n", "--adjustment"),
	"ionice":      set("-c", "-n", "-p", "-P", "-u", "--class", "--classdata", "--pid", "--pgid", "--uid"),
	"timeout":     set("-s", "-k", "--signal", "--kill-after"),
	"stdbuf":      set("-i", "-o", "-e", "--input", "--output", "--error"),
	"watch":       set("-n", "--interval", "-d", "--differences", "-q", "--equexit"),
	"chrt":        set("-p", "-T", "-P", "-D"),
	"taskset":     set("-p", "-c", "--cpu-list"),
	"flock":       set("-w", "--timeout", "-E", "--conflict-exit-code"),
	"su":          set("-c", "--command", "-s", "--shell", "-g", "--group", "-G", "--supp-group", "-w", "--whitelist-environment"),
	"runuser":     set("-c", "--command", "-s", "--shell", "-g", "-G", "-u", "--user"),
	"setsid":      set(),
	"nohup":       set(),
	"unbuffer":    set(),
	"builtin":     set(),
	"command":     set(),
	"busybox":     set(),
	"script":      set("-c", "--command", "-t", "--timing", "-E", "--echo"),
	"caffeinate":  set("-t", "-w"),
	"systemd-run": set("-u", "--unit", "-p", "--property", "-M", "--machine", "-E", "--setenv", "--working-directory", "--uid", "--gid", "--nice", "--description", "--slice"),
}

func set(ws ...string) map[string]bool {
	m := map[string]bool{}
	for _, w := range ws {
		m[w] = true
	}
	return m
}

// controlWords start a shell control structure's part; the command after them is what runs (B2, Push B review:
// if/then/else/elif, for/while/until/select … do, ! cmd).
var controlWords = map[string]bool{"then": true, "else": true, "elif": true, "do": true, "!": true, "if": true,
	"while": true, "until": true}

var assignWord = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// unwrap takes the wrappers off a command: VAR=value, sudo, env, time, nohup, exec, command, xargs, strace,
// parallel, nice, ionice, timeout, stdbuf, watch, … (with the options each takes, values included), and a shell's
// or an interpreter's -c string, which comes back in nested to read as its own command line. A lookup
// (command -v rm) comes back as it is, for commands() to treat as printing.
func (x *expander) unwrap(w []shWord, depth int) (argv []shWord, nested []string) {
	for guard := 0; len(w) > 0; guard++ {
		if guard == 32 {
			x.limit() // 32 wrappers deep: stop reading, the raw text is checked
			break
		}
		for len(w) > 0 && assignWord.MatchString(w[0].s) {
			w = w[1:]
		}
		if len(w) == 0 {
			return nil, nested
		}
		name := cmdName(w[0].s)
		if controlWords[name] && !w[0].quoted { // then rm a.txt, do rm "$f", ! rm x, if rm x: the command follows
			w = w[1:]
			continue
		}
		if x.stopAtInterp && isInterp(name) {
			return w, nested
		}
		switch {
		case name == "command" && len(w) > 1 && (w[1].s == "-v" || w[1].s == "-V"):
			return w, nested // a lookup: prints where rm is, runs nothing
		case name == "eval":
			return nil, append(nested, joinWords(w[1:]))
		case shellNames[name]:
			if k, ok := shellCAt(w[1:]); ok {
				nested = append(nested, w[1+k].s)
				if !w[1+k].quoted && 2+k < len(w) {
					// sh -c git push runs git with $0=push; a model writing it means git push, so read that too
					// (main read the raw text and asked).
					nested = append(nested, joinWords(w[1+k:]))
				}
				return nil, nested
			}
			return w, nested
		case codeInterp.MatchString(name):
			for i := 1; i+1 < len(w); i++ {
				if codeFlags[w[i].s] {
					nested = append(nested, w[i+1].s)
					x.code(w[i+1].s)
					break
				}
			}
			return w, nested
		case name == "ssh": // ssh [options] host command…: the remote shell runs the words (should-fix, Push B review)
			i := 1
			for i < len(w) && strings.HasPrefix(w[i].s, "-") && w[i].s != "--" {
				if len(w[i].s) == 2 && strings.ContainsRune("bcDEeFIiJLlmOopQRSWwBP", rune(w[i].s[1])) {
					i++
				}
				i++
			}
			if i < len(w) && w[i].s == "--" {
				i++
			}
			if i+1 < len(w) {
				rest := w[i+1:]
				if rest[0].s == "--" {
					rest = rest[1:]
				}
				if len(rest) > 0 {
					nested = append(nested, joinWords(rest))
				}
			}
			return w, nested
		case name == "cmd" && len(w) > 2 && strings.EqualFold(w[1].s, "/c"):
			return nil, append(nested, joinWords(w[2:]))
		case name == "su" || name == "runuser" || name == "script":
			for i := 1; i+1 < len(w); i++ {
				if w[i].s == "-c" || w[i].s == "--command" {
					return nil, append(nested, w[i+1].s)
				}
			}
			return w, nested
		case name == "env":
			for i := 1; i+1 < len(w); i++ {
				if w[i].s == "-S" || w[i].s == "--split-string" {
					return nil, append(nested, joinWords(w[i+1:]))
				}
			}
		}
		vals, ok := wrapVal[name]
		if !ok {
			return w, nested
		}
		i := 1
		for ; i < len(w); i++ {
			a := w[i].s
			if a == "--" {
				i++
				break
			}
			if name == "parallel" && (a == ":::" || a == "::::") {
				break
			}
			if !strings.HasPrefix(a, "-") || a == "-" {
				break
			}
			if vals[a] {
				i++
				continue
			}
			if k := strings.IndexByte(a, '='); k > 0 && strings.HasPrefix(a, "--") {
				continue
			}
		}
		if i > len(w) {
			i = len(w)
		}
		rest := w[i:]
		switch name {
		case "timeout", "flock", "chrt", "taskset": // timeout 5 cmd, flock FILE cmd, chrt 10 cmd, taskset 0x3 cmd
			if len(rest) > 0 {
				rest = rest[1:]
			}
		case "env":
			for len(rest) > 0 && !rest[0].quoted && assignWord.MatchString(rest[0].s) {
				rest = rest[1:]
			}
		case "parallel": // parallel rm ::: a b  is rm a b
			var r []shWord
			for _, q := range rest {
				if q.s != ":::" && q.s != "::::" && q.s != ":::+" {
					r = append(r, q)
				}
			}
			rest = r
		}
		if name == "watch" && len(rest) > 0 { // watch joins its words into one shell line
			return nil, append(nested, joinWords(rest))
		}
		w = rest
	}
	return w, nested
}

// lex splits shell text into simple commands, resolving quotes and escapes. Commas and brackets split words, so a
// script's argument list (['git','push'], ('rm', ['-rf', p])) reads as words; parentheses and braces end a
// command, so a call's arguments start a new one. $(…) and `…` come back in nested, to read as commands too.
func (x *expander) lex(s string) (cmds []shCmd, nested []string) {
	var cur []shWord
	var b strings.Builder
	inWord, quoted, spaced := false, false, false
	braces := 0 // open { in the current word
	endWord := func() {
		if inWord {
			t := b.String()
			if !quoted { // $NAME set earlier on this line
				t = x.subst(t)
			}
			cur = append(cur, shWord{s: t, quoted: quoted, spaced: spaced})
		}
		b.Reset()
		inWord, quoted, spaced = false, false, false
		braces = 0
	}
	call := ""
	endCmd := func(pipe bool) {
		endWord()
		if len(cur) > 0 {
			x.remember(cur)
			cmds = append(cmds, shCmd{w: cur, pipe: pipe, call: call})
		} else if pipe && len(cmds) > 0 {
			cmds[len(cmds)-1].pipe = true
		}
		cur = nil
		call = ""
	}
	n := len(s)
	noClose := map[byte]int{'\'': n + 1, '"': n + 1}
	for i := 0; i < n; i++ {
		c := s[i]
		switch {
		case c == '\\' && x.posix:
			if i+1 < n {
				if s[i+1] == '\n' {
					i++
					continue
				}
				b.WriteByte(s[i+1])
				inWord, quoted = true, true
				i++
			}
		case c == '\'' || c == '"' || c == '$' && i+1 < n && (s[i+1] == '\'' || s[i+1] == '"'):
			ansi := false
			if c == '$' {
				ansi = s[i+1] == '\''
				i++
				c = s[i]
			}
			// A script's string prefix (f"…", r'…', b"…") isn't part of the text.
			if p := strings.ToLower(b.String()); inWord && !quoted && len(p) <= 2 && strings.Trim(p, "frbu") == "" {
				b.Reset()
			}
			j := -1
			if i+1 < noClose[c] {
				j = closeQuote(s, i+1, c, x.posix && (c == '"' || ansi))
			}
			if j < 0 { // no closing quote: a stray apostrophe in a comment or a word, read as a letter
				noClose[c] = min(noClose[c], i+1) // and none after it either: don't look again
				b.WriteByte(c)
				inWord = true
				continue
			}
			body := s[i+1 : j]
			if c == '"' || ansi {
				body = x.dq(body, ansi, &nested)
			}
			b.WriteString(body)
			inWord, quoted = true, true
			if strings.ContainsAny(body, " \t\n") {
				spaced = true
			}
			i = j
		case c == '`':
			j := strings.IndexByte(s[i+1:], '`')
			if j < 0 {
				b.WriteByte(c)
				inWord = true
				continue
			}
			nested = append(nested, s[i+1:i+1+j])
			b.WriteString("$SUB")
			inWord = true
			i += j + 1
		case c == '$' && i+1 < n && s[i+1] == '(':
			j := closeParen(s, i+1)
			nested = append(nested, s[i+2:j])
			b.WriteString("$SUB")
			inWord = true
			i = j
		case c == '#' && !inWord:
			for i < n && s[i] != '\n' {
				i++
			}
			endCmd(false)
		case c == ' ' || c == '\t' || c == ',' || c == '[' || c == ']':
			endWord()
		case c == '|':
			if i+1 < n && s[i+1] == '|' {
				i++
				endCmd(false)
			} else {
				endCmd(true)
			}
		case c == '{' && (inWord || i+1 < n && s[i+1] == '}'), c == '}' && braces > 0:
			// A brace inside a word (-I{}, ${x}) or an empty pair ({} in find -exec, xargs -I {}) is a letter.
			if c == '{' {
				braces++
			} else {
				braces--
			}
			b.WriteByte(c)
			inWord = true
		case c == '(':
			endWord()
			caller := ""
			if len(cur) > 0 && !cur[len(cur)-1].quoted {
				caller = cur[len(cur)-1].s
			}
			endCmd(false)
			call = caller
		case c == ';' || c == '&' || c == '\n' || c == ')' || c == '{' || c == '}':
			endCmd(false)
		default:
			b.WriteByte(c)
			inWord = true
		}
	}
	endCmd(false)
	return cmds, nested
}

// closeQuote is the index of the quote that closes one opened before i (-1 = none). esc: a backslash escapes the
// next character ("…" in a POSIX shell, $'…').
func closeQuote(s string, i int, q byte, esc bool) int {
	for ; i < len(s); i++ {
		if esc && s[i] == '\\' && i+1 < len(s) {
			i++
			continue
		}
		if s[i] == q {
			return i
		}
	}
	return -1
}

// closeParen is the index of the ) that closes the ( at i, or the end of s.
func closeParen(s string, i int) int {
	d := 0
	for j := i; j < len(s); j++ {
		switch s[j] {
		case '(':
			d++
		case ')':
			d--
			if d == 0 {
				return j
			}
		case '\'', '"':
			if k := closeQuote(s, j+1, s[j], s[j] == '"'); k > 0 {
				j = k
			}
		}
	}
	return len(s) - 1
}

// dq resolves a double-quoted (or $'…') string's escapes; a $(…) or `…` inside it still runs.
func (x *expander) dq(body string, ansi bool, nested *[]string) string {
	var b strings.Builder
	for i := 0; i < len(body); i++ {
		c := body[i]
		switch {
		case c == '\\' && i+1 < len(body) && (x.posix || ansi):
			i++
			d := body[i]
			if ansi {
				switch d {
				case 'n':
					b.WriteByte('\n')
				case 't':
					b.WriteByte('\t')
				case 'x':
					k := i + 1
					for k < len(body) && k < i+3 && strings.IndexByte("0123456789abcdefABCDEF", body[k]) >= 0 {
						k++
					}
					if v, err := strconv.ParseUint(body[i+1:k], 16, 8); err == nil && k > i+1 {
						b.WriteByte(byte(v))
						i = k - 1
					} else {
						b.WriteByte(d)
					}
				case '0', '1', '2', '3':
					k := i
					for k < len(body) && k < i+3 && body[k] >= '0' && body[k] <= '7' {
						k++
					}
					if v, err := strconv.ParseUint(body[i:k], 8, 8); err == nil {
						b.WriteByte(byte(v))
						i = k - 1
					}
				default:
					b.WriteByte(d)
				}
				continue
			}
			if strings.IndexByte("\"\\$`\n", d) < 0 {
				b.WriteByte('\\')
			}
			if d != '\n' {
				b.WriteByte(d)
			}
		case !ansi && c == '$' && i+1 < len(body) && body[i+1] == '(':
			j := closeParen(body, i+1)
			*nested = append(*nested, body[i+2:j])
			b.WriteString("$SUB")
			i = j
		case !ansi && c == '`':
			j := strings.IndexByte(body[i+1:], '`')
			if j < 0 {
				b.WriteByte(c)
				continue
			}
			*nested = append(*nested, body[i+1:i+1+j])
			b.WriteString("$SUB")
			i += j + 1
		default:
			b.WriteByte(c)
		}
	}
	s := b.String()
	if !ansi {
		s = x.subst(s)
	}
	return s
}

var varRef = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}|\$([A-Za-z_][A-Za-z0-9_]*)`)

// subst puts in the value of a variable set earlier on the same command line (x=git; $x push).
func (x *expander) subst(t string) string {
	if len(x.vars) == 0 || !strings.Contains(t, "$") {
		return t
	}
	return varRef.ReplaceAllStringFunc(t, func(m string) string {
		k := strings.Trim(m, "${}")
		if v, ok := x.vars[k]; ok {
			return v
		}
		return m
	})
}

// remember records NAME=value from a command that only sets variables (x=git; export Y=push; local z=rm).
func (x *expander) remember(w []shWord) {
	i := 0
	if len(w) > 0 && !w[0].quoted {
		switch w[0].s {
		case "export", "local", "declare", "typeset", "readonly", "set":
			i = 1
		}
	}
	if i >= len(w) {
		return
	}
	for _, a := range w[i:] {
		if a.quoted && !strings.Contains(a.s, "=") || !assignWord.MatchString(a.s) && !strings.HasPrefix(a.s, "-") {
			return // a command follows the assignments: they apply to it only
		}
	}
	for _, a := range w[i:] {
		if k := strings.IndexByte(a.s, '='); k > 0 && assignWord.MatchString(a.s) {
			x.vars[a.s[:k]] = a.s[k+1:]
		}
	}
}
