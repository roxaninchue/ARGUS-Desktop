package main

// Unreleased (the owner, 7 Dec 2026: "Woww what a waste! it deleted over a mistake???"). A live build turn wrote a
// 662-line app.py, found two stray spaces before MAIL_TM_API on line 26, ran `rm app.py` and set out to write the whole
// file again from nothing. A file this turn wrote is the turn's own work: a command that would delete it doesn't run,
// and its result says what the file holds and which tools change part of it. Short files (under keepMinLines: a scratch
// test, a probe) can still go. Deleting it still runs when the user's
// message asks for that file to go (it names the file and says delete or remove).

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// pureKeepOn switches the protection on.
var pureKeepOn = true

// keepMinLines: a file shorter than this (a scratch test, a probe script) can still be deleted.
const keepMinLines = 40

var (
	keepSplit   = regexp.MustCompile(`&&|\|\||[;|\n]`)
	keepDelVerb = map[string]bool{"rm": true, "unlink": true, "del": true, "erase": true, "remove-item": true, "ri": true, "rmdir": true, "rd": true, "shred": true, "trash": true, "trash-put": true, "gio": true}
	keepAsked   = regexp.MustCompile(`(?i)\b(delete|remove|erase|get rid of|trash|rm)\b`)
)

// deleteTargets are the paths a shell command would delete (rm, unlink, del, Remove-Item, rmdir, git rm, gio trash …),
// as written: flags and redirections left out.
//
// QA 2026-12-10 (argus/qa-guards, G11): also through a wrapper (nice, time, timeout 5, nohup, doas, busybox, \rm),
// inside sh -c / powershell -c / cmd /c, after a cd in the same command, with a variable target (a loop's "$f": the
// folder as a whole), a script's rmtree/rmSync/unlink("x"), and the commands that throw work away without rm:
// git reset --hard, git checkout -- x, git restore x, rsync --delete, mv out of the folder, truncate and "> file".
func deleteTargets(cmd string) []string { return deleteTargetsIn(cmd, 0) }

func deleteTargetsIn(cmd string, depth int) []string {
	var out []string
	dir := "" // where a cd earlier in the command moved to
	add := func(a string) {
		out = append(out, delTargetPath(a, dir))
	}
	if depth == 0 && scriptRun.MatchString(cmd) { // the script is cut at its own ";", so read it whole
		for _, m := range scriptDelete.FindAllStringSubmatch(cmd, -1) {
			out = append(out, m[1])
		}
	}
	for _, seg := range keepSplit.Split(cmd, -1) {
		f := shellWords(seg)
		for len(f) > 0 {
			w := strings.ToLower(strings.TrimPrefix(f[0], "\\"))
			switch {
			case w == "do" || w == "then" || w == "else" || w == "{" || w == "(" || w == "!":
				f = f[1:]
				continue
			case strings.Contains(f[0], "=") && !strings.HasPrefix(f[0], "-"):
				f = f[1:]
				continue
			case delWrapper[filepath.Base(w)]:
				f = f[1:]
				for len(f) > 0 && (strings.HasPrefix(f[0], "-") || delWrapperArg.MatchString(f[0])) {
					f = f[1:]
				}
				continue
			}
			break
		}
		if len(f) == 0 {
			continue
		}
		verb := strings.ToLower(filepath.Base(strings.TrimPrefix(f[0], "\\")))
		args := f[1:]
		if depth < 3 {
			if inner, ok := delInnerCommand(verb, args); ok {
				for _, t := range deleteTargetsIn(inner, depth+1) {
					add(t)
				}
				continue
			}
		}
		if more, ok := indirectDeleteTargets(verb, args); ok { // QA 2026-12-10: find -exec rm, find -delete, xargs rm, git clean
			for _, t := range more {
				add(t)
			}
			continue
		}
		if more, ok := discardTargets(verb, args); ok {
			for _, t := range more {
				add(t)
			}
			continue
		}
		switch {
		case verb == "cd" || verb == "pushd" || verb == "set-location" || verb == "sl" || verb == "chdir":
			if len(args) > 0 {
				dir = delTargetPath(args[len(args)-1], dir)
			}
			continue
		case verb == "popd":
			dir = ""
			continue
		case verb == "git" && len(args) > 0 && args[0] == "rm":
			args = args[1:]
		case verb == "gio" && len(args) > 0 && args[0] == "trash":
			args = args[1:]
		case verb == "gio":
			continue
		case !keepDelVerb[verb]:
			continue
		}
		for _, w := range args {
			a := w
			if a == "" || a == "--" || strings.HasPrefix(a, "-") || strings.HasPrefix(a, ">") || strings.HasPrefix(a, "2>") {
				continue // flags (Remove-Item -Path x: x is the next word) and redirections
			}
			if len(a) == 2 && a[0] == '/' { // rd /s /q, del /f
				continue
			}
			add(a)
		}
	}
	return out
}

// shellWords splits a command into words, keeping quoted text ("build dir", 'a b') as one word without its quotes.
func shellWords(s string) []string {
	var out []string
	var w strings.Builder
	in, has := rune(0), false
	for _, r := range s {
		switch {
		case in != 0 && r == in:
			in = 0
		case in != 0:
			w.WriteRune(r)
		case r == '"' || r == '\'':
			in, has = r, true
		case r == ' ' || r == '\t' || r == '\r':
			if w.Len() > 0 || has {
				out = append(out, w.String())
			}
			w.Reset()
			has = false
		default:
			w.WriteRune(r)
		}
	}
	if w.Len() > 0 || has {
		out = append(out, w.String())
	}
	return out
}

// keepHit is a file this turn wrote that a delete target covers: the file itself, a folder holding it, or a pattern
// that matches it.
func keepHit(target, cwd, full string) bool {
	t := target
	if strings.HasPrefix(t, "~") {
		if h, err := os.UserHomeDir(); err == nil {
			t = filepath.Join(h, strings.TrimPrefix(t, "~"))
		}
	}
	// A rooted path ("/home/x" or "\\home\\x") is absolute here even on Windows, where IsAbs wants a drive letter.
	if !filepath.IsAbs(t) && !strings.HasPrefix(t, "/") && !strings.HasPrefix(t, `\\`) {
		t = filepath.Join(cwd, t)
	}
	t = filepath.Clean(t)
	full = filepath.Clean(full)
	if strings.EqualFold(t, full) {
		return true
	}
	if ok, _ := filepath.Match(t, full); ok {
		return true
	}
	if t == string(filepath.Separator) || t == "." {
		return true
	}
	rel, err := filepath.Rel(t, full)
	return err == nil && rel != "." && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)
}

// keepAskedFor is whether the user's request asks for this file to be deleted.
func keepAskedFor(request, shown string) bool {
	return keepAsked.MatchString(request) && strings.Contains(strings.ToLower(request), strings.ToLower(filepath.Base(shown)))
}

// keepLine is the result of a delete that didn't run.
func keepLine(names []string, lines []int) string {
	var parts []string
	for i, n := range names {
		parts = append(parts, n+" ("+strconv.Itoa(lines[i])+" lines)")
	}
	what := strings.Join(parts, ", ")
	verb := "was"
	if len(names) > 1 {
		verb = "were"
	}
	return "Not run: " + what + " " + verb + " written in this turn, and this command would delete " +
		map[bool]string{true: "them", false: "it"}[len(names) > 1] + ". Nothing was deleted. " +
		pureEditName + " changes lines in place; " + pureReadName + " shows any part."
}

// heldDelete is the result for a run_shell call that would delete a file this turn wrote ("" = run it).
func (g *verifyGate) heldDelete(c llm.ToolCall) string {
	if g == nil || !pureKeepOn || c.Function.Name != pureShellName {
		return ""
	}
	targets := deleteTargets(pureCommand(c.Function.Arguments))
	if len(targets) == 0 {
		return ""
	}
	for i, t := range targets {
		targets[i] = strings.TrimPrefix(t, gitChanged)
	}
	cwd := ""
	if e := g.env(); e != nil {
		if e.Shell != nil {
			cwd = e.Shell.Cwd()
		}
		if cwd == "" {
			cwd = e.Root
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	var names []string
	var lines []int
	for _, full := range g.order {
		f := g.files[full]
		if keepAskedFor(g.request, f.shown) {
			continue
		}
		hit := false
		for _, t := range targets {
			if keepHit(t, cwd, full) {
				hit = true
				break
			}
		}
		if !hit {
			continue
		}
		b, err := os.ReadFile(full)
		if err != nil {
			continue // already gone: nothing to keep
		}
		if n := lineCount(string(b)); n >= keepMinLines {
			names = append(names, f.shown)
			lines = append(lines, n)
		}
	}
	if len(names) == 0 {
		return ""
	}
	return keepLine(names, lines)
}
