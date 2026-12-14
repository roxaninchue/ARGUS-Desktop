package tools

// The safety checks every command goes through before it runs: run_shell, run_code,
// git, job_input and scheduled commands, in every mode.
//
//   blocked  the hard blocklist (wiping a disk, the system or the home folder). Refused
//            in every mode, Build and Auto included, not only in Autopilot.
//   risky    asks the user first in Auto (Autopilot approves it unless it is blocked).
//
// This is best-effort pattern matching on the command text, not a sandbox: a command
// built at run time (a script, eval, a variable set earlier) can still get past it.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// homeVars are the ways a shell names the home folder; they are rewritten to ~.
var homeVars = regexp.MustCompile(`(?i)\$\{HOME\}|\$HOME\b|\$\{env:(USERPROFILE|HOME)\}|\$env:(USERPROFILE|HOME)\b|%USERPROFILE%|%HOMEDRIVE%%HOMEPATH%`)

// normalize undoes the simple tricks that hide a target from the regexes: quotes,
// $HOME spellings and long rm flags.
func normalize(cmd string) string {
	s := strings.NewReplacer(`"`, "", `'`, "").Replace(cmd)
	s = homeVars.ReplaceAllString(s, "~")
	s = longRec.ReplaceAllString(s, " -r")
	s = longForce.ReplaceAllString(s, " -f")
	s = endOpts.ReplaceAllString(s, " ")
	return s
}

var (
	longRec   = regexp.MustCompile(`(?i)\s--recursive\b`)
	longForce = regexp.MustCompile(`(?i)\s--force\b`)
	endOpts   = regexp.MustCompile(`\s--(\s|$)`)
	chmodMode = regexp.MustCompile(`^-[rwxXst]+$`)
)

// segments splits a (normalized) command into simple commands on anything that
// chains, pipes or nests one.
var segSplit = regexp.MustCompile("[;&|\n\r()`{}]+")

// fields splits a segment into words; commas and brackets count as spaces so the
// argument list of a script call (subprocess.run([rm,-rf,~])) reads like a command.
func fields(seg string) []string {
	return strings.FieldsFunc(seg, func(r rune) bool {
		return r == ' ' || r == '\t' || r == ',' || r == '[' || r == ']'
	})
}

// cmdName is a word's command name: no folder, lowercase, no .exe.
func cmdName(w string) string {
	if i := strings.LastIndexAny(w, `/\`); i >= 0 {
		w = w[i+1:]
	}
	return strings.TrimSuffix(strings.ToLower(w), ".exe")
}

// deleters are the commands whose targets are checked.
var deleters = map[string]bool{
	"rm": true, "remove-item": true, "ri": true, "rd": true, "rmdir": true, "del": true, "erase": true,
	"find": true, "chown": true, "chmod": true, "chgrp": true,
}

// target is one path a destructive command acts on.
type target struct {
	cmd  string
	path string
}

// destructive lists the targets of recursive deletes, find -delete and recursive
// chown/chmod in cmd. none is true when such a command has no visible target (it reads
// them from a pipe or xargs).
func destructive(cmd string) (ts []target, none bool) {
	for _, seg := range segSplit.Split(normalize(cmd), -1) {
		f := fields(seg)
		for i, w := range f {
			name := cmdName(w)
			if !deleters[name] {
				continue
			}
			got, ok := targetsOf(name, f[i+1:])
			if !ok {
				break
			}
			if len(got) == 0 {
				none = true
			}
			for _, p := range got {
				ts = append(ts, target{name, p})
			}
			break
		}
	}
	return ts, none
}

// targetsOf is the paths a command acts on; ok is false when it doesn't destroy anything
// (not recursive, no -delete).
func targetsOf(name string, rest []string) (paths []string, ok bool) {
	switch name {
	case "find":
		del := false
		var starts []string
		opts := false
		for i, a := range rest {
			if strings.HasPrefix(a, "-") || a == "!" {
				opts = true
			}
			if !opts {
				starts = append(starts, a)
			}
			if a == "-delete" || (a == "-exec" || a == "-execdir" || a == "-ok") && i+1 < len(rest) && cmdName(rest[i+1]) == "rm" {
				del = true
			}
		}
		if !del {
			return nil, false
		}
		if len(starts) == 0 {
			starts = []string{"."}
		}
		return starts, true
	case "chown", "chmod", "chgrp":
		rec := false
		var args []string
		for _, a := range rest {
			switch {
			case a == "-R" || a == "--recursive" || (strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "R")):
				rec = true
			case strings.HasPrefix(a, "-") && name == "chmod" && chmodMode.MatchString(a):
				args = append(args, a) // chmod -w: a mode, not a flag
			case strings.HasPrefix(a, "-"):
			default:
				args = append(args, a)
			}
		}
		if !rec || len(args) == 0 {
			return nil, rec
		}
		return args[1:], true // the first word is the owner or the mode
	default: // rm, Remove-Item and its aliases, rd/rmdir, del/erase
		rec := false
		for i := 0; i < len(rest); i++ {
			a := rest[i]
			l := strings.ToLower(a)
			win := len(a) == 2 && a[0] == '/' && (name == "rd" || name == "rmdir" || name == "del" || name == "erase")
			switch {
			case win: // cmd switches: /s /q /f
				if l == "/s" {
					rec = true
				}
			case l == "-path" || l == "-literalpath" || l == "-lp":
				if i+1 < len(rest) {
					paths = append(paths, rest[i+1])
					i++
				}
			case strings.HasPrefix(a, "-"):
				if strings.Contains(l[1:], "r") {
					rec = true // -r, -rf, -fr, -R, -Recurse (PowerShell)
				}
			default:
				paths = append(paths, a)
			}
		}
		if name == "rmdir" && !rec {
			return nil, false // rmdir only removes empty folders
		}
		return paths, rec
	}
}

var (
	driveRoot  = regexp.MustCompile(`(?i)^[a-z]:[\\/]*$`)
	driveSys   = regexp.MustCompile(`(?i)^[a-z]:[\\/]+(windows|users|program files( \(x86\))?|programdata)[\\/]*$`)
	globSuffix = regexp.MustCompile(`[\\/]+\*(\.\*)?$`)
)

// badTarget is true when deleting p would wipe a disk root, the system or the home folder.
func badTarget(p string) bool {
	p = strings.TrimSpace(p)
	if p == "" {
		return false
	}
	if strings.HasSuffix(p, "*") {
		q := globSuffix.ReplaceAllString(p, "")
		if q == "" {
			q = "/"
		}
		if q == "~*" || q == "*" {
			return false
		}
		p = q
	}
	if p == "/" || p == "~" || driveRoot.MatchString(p) || driveSys.MatchString(p) {
		return true
	}
	return catastrophicPath(p)
}

// unsafeTarget is true when a delete target isn't a plain path inside the current folder:
// absolute, the home folder, a variable, a glob, or one that climbs out with "..".
func unsafeTarget(p string) bool {
	if p == "." || p == ".." || p == "*" || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) || strings.HasPrefix(p, "~") ||
		strings.ContainsAny(p, "$%*?") || driveRoot.MatchString(p[:min(len(p), 3)]) {
		return true
	}
	for _, part := range strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == ".." {
			return true
		}
	}
	return false
}

// codeHome is a script expression that names the home folder or a disk root.
const codeHome = `(os\.path\.expanduser\(\s*['"]~[/\\]?['"]\s*\)|(pathlib\.)?Path\.home\(\)|os\.homedir\(\)|os\.environ\[\s*['"](HOME|USERPROFILE)['"]\s*\]|os\.getenv\(\s*['"](HOME|USERPROFILE)['"]\s*\)|process\.env\.(HOME|USERPROFILE)|['"](/|~[/\\]?|[A-Za-z]:[/\\]{0,2})['"])`

// codeWipe matches Python or Node code that deletes the home folder or a disk root.
var codeWipe = regexp.MustCompile(`(?i)(\b(rmtree|rmSync|rmdirSync|removedirs|rm|rmdir)\s*\(\s*` + codeHome + `\s*[,)])|(\[\s*['"]rm['"]\s*,[^\]]*` + codeHome + `\s*[,\]])`)

// codeDelete matches script calls that delete folders; they ask first in Auto.
var codeDelete = regexp.MustCompile(`(?i)\b(shutil\.rmtree|os\.removedirs|fs\.(rm|rmSync|rmdir|rmdirSync)|fsPromises\.rm|Remove-Item)\b`)

// blocked is the hard-blocklist reason for a command ("" = not on it).
func blocked(cmd string) string {
	if catastrophic.MatchString(cmd) || catastrophic.MatchString(normalize(cmd)) || codeWipe.MatchString(cmd) {
		return "it could wipe a disk, the system or your home folder"
	}
	x := runsOf(cmd) // Push B: sh -c, heredocs fed to a shell, a script's argument list (guard_expand.go)
	if catastrophic.MatchString(x) {
		return "it could wipe a disk, the system or your home folder"
	}
	ts, _ := destructive(cmd)
	tx, _ := destructive(x)
	for _, t := range append(ts, tx...) {
		if badTarget(t.path) {
			return "it would delete or change " + t.path + " (a disk root, your home folder or a system folder)"
		}
	}
	return ""
}

// riskyMore are risky commands the original danger pattern misses.
var riskyMore = regexp.MustCompile(`(?i)(\bwipefs\b|\bfdisk\b|\bsfdisk\b|\bparted\b|\bmkfs|\bdd\b[^|;&\n]*\bof=|\bFormat-Volume\b|\bClear-Disk\b|\bbcdedit\b|\bvssadmin\s+delete\b|\bcipher\s+/w\b|\bshred\b)`)

// risky is true when a command should ask first in Auto.
func risky(cmd string) bool {
	// The pattern checks read the text with its quoted strings and heredoc bodies masked: words inside a message, a
	// printout or a file's text (grep -r "rm -rf" ., printf '…', cat > x.sh <<EOF) aren't commands. Whatever a
	// quoted string or a heredoc runs (sh -c '…', python -c "…", bash <<EOF) is read by runsOf below instead.
	m := quoted.ReplaceAllString(stripHeredocs(cmd), "Q")
	if riskyNet(cmd) || danger.MatchString(m) || riskyMore.MatchString(m) || catastrophic.MatchString(normalize(m)) {
		return true
	}
	// Argus_Loop.md Invariant 7: whatever is on the floor (deleting the user's files, publishing) asks in Auto too.
	// 0.26.1: any delete of the user's files asks first.
	if FloorReason(cmd) != "" {
		return true
	}
	if movesOrEmpties(cmd) { // audit 2026-12-09: mv ~/.ssh away or : > thesis.docx ran with no card in Auto
		return true
	}
	// Push B: the same checks on the commands the text runs (bash -c '…', a heredoc fed to sh, g\it, a script's
	// argument list), not only on the text (guard_expand.go).
	x := runsOfAll(cmd)
	if _, codes, _ := readCmd(cmd, true); codeDelete.MatchString(x) || codeDeletesIn(codes) {
		return true
	}
	if riskyNet(x) || danger.MatchString(x) || riskyMore.MatchString(x) || catastrophic.MatchString(x) || movesOrEmptiesIn(x) {
		return true
	}
	for _, c := range []string{m, x} {
		ts, none := destructive(c)
		if none {
			return true
		}
		for _, t := range ts {
			if unsafeTarget(t.path) {
				return true
			}
		}
	}
	return false
}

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
	for _, d := range []string{"/etc", "/usr", "/bin", "/sbin", "/lib", "/lib64", "/boot", "/var", "/opt", "/root", "/home", "/Users", "/dev", "/sys", "/proc", "/private", "/System", "/Library", "/Applications", `C:\Windows`, `C:\Users`, `C:\Program Files`, `C:\Program Files (x86)`} {
		if eqPath(c, filepath.Clean(d)) {
			return true
		}
	}
	return false
}

// 0.26.1 (the owner, 2026-11-30): a tidy-up deleted four of the user's files with a plain
// `rm -f` under Auto approvals, since only recursive or out-of-folder deletes asked.
// Now any delete of a file asks first in Auto, unless every target is build output or
// temp (node_modules, dist, build, caches, *.o, *.pyc, /tmp…). The reply on a refusal
// points at file_trash, which asks once and sends files to the Trash.

// fileRemovers are commands that remove files, recursive or not.
var fileRemovers = map[string]bool{"rm": true, "del": true, "erase": true, "remove-item": true, "ri": true, "unlink": true, "shred": true, "srm": true}

// codeRemove is script code that removes a single file.
var codeRemove = regexp.MustCompile(`(?i)\b(os\.(remove|unlink)|\.unlink\(\s*(missing_ok\s*=\s*\w+)?\s*\)|fs\.(unlink|unlinkSync)|fsPromises\.unlink|File\.Delete|System\.IO\.File\]::Delete)\b|\.unlink\(`)

var throwawayDirs = map[string]bool{"node_modules": true, "dist": true, "build": true, "out": true, "target": true, ".cache": true, "__pycache__": true, ".pytest_cache": true, ".next": true, ".nuxt": true, ".parcel-cache": true, "coverage": true, ".gradle": true, ".turbo": true, "tmp": true, ".tmp": true, "temp": true, "bin": true, "obj": true, ".venv": true, "venv": true}
var throwawayExt = map[string]bool{".o": true, ".obj": true, ".pyc": true, ".pyo": true, ".class": true, ".log": true, ".tmp": true, ".swp": true, ".lock": true, ".pid": true, ".a": true, ".so": true, ".dll": true, ".exe": false}

// throwaway is a delete target that is build output or temp, never the user's own file.
func throwaway(p string) bool {
	p = strings.TrimSpace(p)
	if p == "" || strings.HasPrefix(p, "-") {
		return true // a flag, not a target
	}
	l := strings.ToLower(filepath.ToSlash(p))
	if strings.HasPrefix(l, "/tmp/") || strings.HasPrefix(l, "/var/tmp/") || strings.HasPrefix(l, "$tmpdir") || strings.HasPrefix(l, "%temp%") || strings.HasPrefix(l, "$env:temp") {
		return true
	}
	parts := strings.Split(strings.Trim(l, "/"), "/")
	for _, part := range parts[:len(parts)-1] {
		if throwawayDirs[part] {
			return true
		}
	}
	last := parts[len(parts)-1]
	if throwawayDirs[last] {
		return true
	}
	return throwawayExt[filepath.Ext(last)]
}

// Throwaway is a path that is build output or temp (build/, node_modules/, *.o, /tmp/…), never the user's own file.
func Throwaway(p string) bool { return throwaway(p) }

// removesUserFiles is true when cmd deletes a file that may be the user's: in its text (heredoc bodies aside), or in
// the commands it runs (runsOf: sh -c, a heredoc fed to a shell, a script's argument list).
//
// Should-fix (Push B review): the script-call patterns (codeRemove, codeDelete) read the commands, the text with its
// quoted strings masked, and the code given to interpreters (python -c, node -e, a heredoc into python3), never a
// search's or a message's words (grep -r 'shutil.rmtree' ., git commit -am "use fs.rmSync instead"). run_code reads
// the code itself (FloorReasonCode).
func removesUserFiles(cmd string) bool {
	x, codes, cut := readCmd(cmd, true)
	if cut {
		x += "\n" + cmd
	}
	return removesUserFilesIn(cmd, x, codes)
}

// removesUserFilesIn is removesUserFiles with cmd already read (x: what it runs, codes: its interpreters' code).
func removesUserFilesIn(cmd, x string, codes []string) bool {
	return codeRemove.MatchString(codeText(cmd, x, codes)) || removesIn(stripHeredocBodies(cmd)) || removesIn(x)
}

// codeText is what the script-call patterns read in a shell command: what it runs (x), its text with quoted
// strings and heredoc bodies masked, and the code it hands to interpreters.
func codeText(cmd, x string, codes []string) string {
	return x + "\n" + quoted.ReplaceAllString(stripHeredocs(cmd), "Q") + "\n" + strings.Join(codes, "\n")
}

// codeDeletesIn is whether code cmd hands to an interpreter deletes, with its imports resolved (codeDeletes).
func codeDeletesIn(codes []string) bool {
	for _, c := range codes {
		if codeDeletes(c) != "" {
			return true
		}
	}
	return false
}

// removesIn is removesUserFiles on command text whose heredocs are already dealt with.
func removesIn(text string) bool {
	for _, seg := range segSplit.Split(normalize(text), -1) {
		f := fields(seg)
		for i, w := range f {
			name := cmdName(w)
			if name == "sudo" || name == "command" || name == "xargs" || name == "time" || controlWords[name] {
				if name == "xargs" && i+1 < len(f) && fileRemovers[cmdName(f[i+1])] {
					return true // targets come from a pipe: can't tell what they are
				}
				continue
			}
			if !fileRemovers[name] {
				if name == "find" {
					for _, a := range f[i+1:] {
						if a == "-delete" {
							return true
						}
					}
				}
				break
			}
			n := 0
			for _, a := range f[i+1:] {
				if strings.HasPrefix(a, "-") || (len(a) == 2 && a[0] == '/') {
					continue
				}
				if a == ">" || a == "2>" || strings.HasPrefix(a, ">") {
					break
				}
				n++
				if !throwaway(a) {
					return true
				}
			}
			if n == 0 {
				return true
			}
			break
		}
	}
	return false
}

// stripHeredocBodies keeps a heredoc's text from reading as commands.
func stripHeredocBodies(cmd string) string { return stripHeredocs(cmd) }

// Blocked is why a command never runs, in any mode ("" = it may run). 0.31.0: the pure chat's run_shell checks it
// before asking the user.
func Blocked(cmd string) string { return blocked(cmd) }

// Risky reports a command that can change or delete things, or reach the network.
func Risky(cmd string) bool { return risky(cmd) }

// movers rename or move files; moving one out of the project is as good as deleting it there.
var movers = map[string]bool{"mv": true, "move": true, "move-item": true, "mi": true, "ren": true, "rename-item": true, "rni": true}

// movesOrEmpties is true for a command that moves a file or folder from outside the project (mv ~/.ssh /tmp/x,
// mv ~ /tmp/gone), or empties a file (truncate -s 0 f, : > f, > f, Clear-Content f). risky missed all of these:
// deleters has no mv, and an empty redirect has no command name (audit 2026-12-09).
func movesOrEmpties(cmd string) bool { return movesOrEmptiesIn(stripHeredocBodies(cmd)) }

// movesOrEmptiesIn is movesOrEmpties on command text whose heredocs are already dealt with.
func movesOrEmptiesIn(text string) bool {
	for _, seg := range segSplit.Split(normalize(text), -1) {
		f := fields(seg)
		for len(f) > 0 && (cmdName(f[0]) == "sudo" || cmdName(f[0]) == "command" || cmdName(f[0]) == "time" || controlWords[cmdName(f[0])]) {
			f = f[1:]
		}
		if len(f) == 0 {
			continue
		}
		name := cmdName(f[0])
		switch {
		case name == "truncate" || name == "clear-content" || name == "clc":
			return true
		case f[0] == ":" || f[0] == "true":
			if len(f) > 1 && strings.HasPrefix(f[1], ">") && !strings.HasPrefix(f[1], ">>") && !redirectsToDev(f[1:]) {
				return true
			}
		case strings.HasPrefix(f[0], ">") && !strings.HasPrefix(f[0], ">>"):
			if !redirectsToDev(f) {
				return true
			}
		case movers[name]:
			var args []string
			for _, a := range f[1:] {
				if strings.HasPrefix(a, "-") {
					continue
				}
				args = append(args, a)
			}
			if len(args) < 2 {
				continue
			}
			for _, src := range args[:len(args)-1] {
				if unsafeTarget(src) {
					return true
				}
			}
		}
	}
	return false
}

// redirectsToDev is a redirect (f[0] is >, >x or >&2) whose target is a device or a stream, not a file:
// >/dev/null, > /dev/stderr, >&2. A command left with only that (command -v rm >/dev/null, read by runsOf as
// "command >/dev/null") empties nothing.
func redirectsToDev(f []string) bool {
	t := strings.TrimLeft(f[0], ">|")
	if t == "" && len(f) > 1 {
		t = f[1]
	}
	return strings.HasPrefix(t, "&") || t == "/dev/null" || t == "/dev/stdout" || t == "/dev/stderr" || strings.EqualFold(t, "nul") || strings.EqualFold(t, "$null")
}

// publishes matches commands that put something outside this computer where others can see it: a git push, a
// package registry upload, a release, a pull/merge request, an image push, a deploy, a public repo or gist, and a
// copy to another machine or a bucket. A verb may sit a few words after its tool (pnpm -r publish, yarn npm
// publish, mvn -B deploy, gcloud run deploy). It leans toward asking: a few lookalikes ask too (Invariant 7).
var publishes = regexp.MustCompile(`(?i)` + strings.Join([]string{
	`\bgit\s+((-C|-c|--git-dir|--work-tree)\s+\S+\s+|-\S+\s+)*(subtree\s+)?push\b`, cmdStart + `gh-pages\b`,
	`\b(npm|pnpm|yarn|bun|cargo|poetry|uv|hatch|flit|lerna|changeset)\b` + pkgArgs + `\s+publish` + pubEnd,
	`\btwine\s+upload\b`, `\b(helm|crane|oras)\s+push\b`,
	`\b(gem|nuget)\s+push\b`, `\bdotnet\s+nuget\s+push\b`,
	`\bmvnw?\b` + pubArgs + `\s+deploy(:[\w-]+)?` + pubEnd, `\bgradlew?\b` + pubArgs + `\s+(:[\w-]+)*:?publish\w*` + pubEnd,
	`\b(gh|glab)\s+(release|pr|mr|issue|gist)\s+create\b`, `\bgh\s+release\s+upload\b`,
	`\bgh\s+repo\s+create\b[^;&|\n]*--public\b`, `\bgh\s+repo\s+edit\b[^;&|\n]*--visibility[\s=]+public\b`,
	`\b(docker|podman)\s+((image|compose)\s+)?(-[^\s;&|]*(\s+[^\s;&|-][^\s;&|]*)?\s+)*push\b`, `\bdocker-compose\b[^;&|\n]*\spush\b`, `\bdocker\s+(buildx\s+)?build\b[^;&|\n]*\s--push\b`,
	`\bwrangler\s+(pages\s+)?(deploy|publish)\b`,
	cmdStart + `((pnpm|yarn|bun)(\s+exec)?\s+)?vercel(` + pubArgs + `\s+(deploy|--prod|-p|--yes|-y|--prebuilt)\b|(\s+([./~]|--token|--cwd|-t\b)[^\s;&|]*(\s+[^\s;&|-][^\s;&|]*)?)*\s*($|[;&|)]))`, cmdStart + `surge\b`,
	`\b(netlify|firebase|flyctl|fly)\b` + pubArgs + `\s+(hosting:channel:)?deploy` + pubEnd,
	`\bgcloud\b` + pubArgs + `\s+deploy` + pubEnd,
	`\bshopify\s+theme\s+(push|publish)\b`,
	`\b(gsutil|gcloud\s+storage)\s+(-\S+\s+)*(cp|mv|rsync)\b[^;&|\n]*\s[^\s;&|-][^\s;&|]*(\s+-[^\s;&|]*)*\s+gs://`,
	`\b(serverless|sls|cdk|sam)\b` + pubArgs + `\s+deploy` + pubEnd,
	`\baws\b` + pubArgs + `\s+s3\s+(cp|sync|mv)\b[^;&|\n]*\s[^\s;&|-][^\s;&|]*(\s+-[^\s;&|]*)*\s+s3://`,
	`\b(scp|rsync)\b[^;&|\n]*\s[\w.@-]{2,}:[^\s;&|]*(\s+-[^\s;&|]*(\s+[^\s;&|:-][^\s;&|:]*)?)*\s*($|[;&|)])`,
}, "|"))

// pubArgs is up to five words between a tool and its publishing verb, staying inside one command.
// pubEnd ends the verb at a space, the end, or the next command, so "publish-docs" isn't "publish".
// pkgArgs is the same for a package manager, where only flags (and their values) or yarn's "npm" may come between,
// so "npm install --save publish" isn't a publish. cmdStart is a tool that is the command itself, so "echo vercel"
// and "npm i -g vercel" aren't deploys; it may follow sudo, env, time, nohup, VAR=value and npx with its flags.
const (
	pubArgs  = `(\s+[^\s;&|]+){0,5}?`
	pkgArgs  = `(\s+(-[^\s;&|]*(\s+[^\s;&|-][^\s;&|]*)?|npm|\+[\w.-]+))*?`
	pubEnd   = `(\s|$|[;&|)])`
	cmdStart = `(^|[;&|(\n])\s*((sudo|env|time|nohup|exec|command)(\s+-[^\s;&|]*)*\s+|\w+=[^\s;&|]*\s+)*((npx|bunx|pnpm\s+dlx|yarn\s+dlx)(\s+-[^\s;&|]*)*\s+)?`
)

// FloorReason is why a command needs a real yes in every mode, Full access included
// (Argus_Loop.md Invariant 7: deleting the user's data and anything public). "" = not on the floor.
// Throwaway build output (build/, node_modules/, …) isn't the user's data.
//
// Push B (2026-12-14): publishing is read from the commands the text runs (runsOf), not the raw text, so a script's
// argument list (subprocess.run(['git','push'])), a heredoc fed to a shell and bash -euo pipefail -c '…' are on the
// floor, and a message or a search (git commit -m 'Fix git push docs', echo "npm publish") isn't.
func FloorReason(cmd string) string {
	lines, codes, cut := readCmd(cmd, true)
	x := lines
	if cut {
		x += "\n" + cmd // B1: past runsOf's limits the raw text is read too
	}
	if removesUserFilesIn(cmd, x, codes) || codeDelete.MatchString(codeText(cmd, x, codes)) || codeDeletesIn(codes) || emptiesUserFile(x) || rsyncDeletes(x) {
		return "it permanently deletes files that may be yours"
	}
	if cleansUntracked(x) {
		return "it permanently deletes files git doesn't track, which may be yours"
	}
	if r := discardsWork(x); r != "" {
		return r
	}
	pub := notDryRun(lines) // a dry run publishes nothing (git push -n, npm publish --dry-run)
	if cut {
		pub += "\n" + cmd
	}
	if publishes.MatchString(pub) || publishesMore(pub) {
		return "it publishes outside this computer"
	}
	if deletesRemote(x) {
		return "it deletes something outside this computer"
	}
	return ""
}

// notDryRun is x without its dry runs: lines with --dry-run, and git push -n.
func notDryRun(x string) string {
	var keep []string
	for _, l := range strings.Split(x, "\n") {
		f := strings.Fields(l)
		dry := false
		for _, w := range f {
			if w == "--dry-run" || w == "--dryrun" {
				dry = true
			}
		}
		if g := gitWords(f); len(g) > 0 && g[0] == "push" {
			for _, w := range g[1:] {
				if len(w) > 1 && w[0] == '-' && w[1] != '-' && strings.ContainsRune(w, 'n') {
					dry = true
				}
			}
		}
		if !dry {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "\n")
}

// gitWords is a git line's words from its subcommand on (global options taken off); nil when it isn't git.
func gitWords(f []string) []string {
	if len(f) < 2 || cmdName(f[0]) != "git" {
		return nil
	}
	i := 1
	for i < len(f) && strings.HasPrefix(f[i], "-") {
		if gitValOpts[f[i]] {
			i++
		}
		i++
	}
	if i >= len(f) {
		return nil
	}
	return f[i:]
}

// discardsWork is why a git command throws away work it can't bring back ("" = it doesn't): reset --hard, checkout
// -- paths / . / -f, restore of the working tree, stash drop/clear, branch -D.
func discardsWork(x string) string {
	const why = "it throws away changes git can't bring back, which may be yours"
	for _, l := range strings.Split(x, "\n") {
		g := gitWords(strings.Fields(l))
		if len(g) == 0 {
			continue
		}
		has := func(ws ...string) bool {
			for _, a := range g[1:] {
				for _, w := range ws {
					if a == w {
						return true
					}
				}
			}
			return false
		}
		switch g[0] {
		case "reset":
			if has("--hard") {
				return why
			}
		case "checkout":
			if has("--", ".", "-f", "--force") && !has("-b", "-B", "--orphan") || has("-f", "--force") {
				return why
			}
		case "restore":
			if !has("--staged", "-S") || has("--worktree", "-W") {
				return why
			}
		case "stash":
			if len(g) > 1 && (g[1] == "drop" || g[1] == "clear") {
				return why
			}
		case "branch":
			if has("-D") || has("--delete", "-d") && has("--force", "-f") {
				return why
			}
		}
	}
	return ""
}

// emptiesUserFile is a command that empties or throws away a file that may be the user's: truncate -s 0 f, : > f,
// > f, true > f, cat /dev/null > f, cp /dev/null f, mv f /dev/null.
func emptiesUserFile(x string) bool {
	userFile := func(p string) bool {
		return p != "" && !strings.HasPrefix(p, "/dev/") && !strings.HasPrefix(p, "&") && !throwaway(p) && !strings.EqualFold(p, "nul")
	}
	for _, l := range strings.Split(x, "\n") {
		f := strings.Fields(l)
		for len(f) > 0 && (f[0] == "sudo" || f[0] == "command" || controlWords[f[0]]) {
			f = f[1:]
		}
		if len(f) == 0 {
			continue
		}
		// a bare redirect, or one after : / true / cat /dev/null
		start := -1
		switch {
		case strings.HasPrefix(f[0], ">"):
			start = 0
		case (f[0] == ":" || f[0] == "true") && len(f) > 1:
			start = 1
		case cmdName(f[0]) == "cat" && len(f) > 2 && f[1] == "/dev/null":
			start = 2
		}
		if start >= 0 && start < len(f) && strings.HasPrefix(f[start], ">") && !strings.HasPrefix(f[start], ">>") {
			t := strings.TrimLeft(f[start], ">|")
			if t == "" && start+1 < len(f) {
				t = f[start+1]
			}
			if userFile(t) {
				return true
			}
		}
		var args []string
		size := ""
		for i := 1; i < len(f); i++ {
			a := f[i]
			switch {
			case a == "-s" || a == "--size":
				if i+1 < len(f) {
					size = f[i+1]
					i++
				}
			case strings.HasPrefix(a, "--size="):
				size = a[7:]
			case strings.HasPrefix(a, "-s") && len(a) > 2 && cmdName(f[0]) == "truncate":
				size = a[2:]
			case strings.HasPrefix(a, "-"):
			default:
				args = append(args, a)
			}
		}
		switch cmdName(f[0]) {
		case "truncate":
			if size == "0" || size == "<0" {
				for _, a := range args {
					if userFile(a) {
						return true
					}
				}
			}
		case "cp", "copy":
			if len(args) == 2 && args[0] == "/dev/null" && userFile(args[1]) {
				return true
			}
		case "mv", "move":
			if len(args) >= 2 && args[len(args)-1] == "/dev/null" {
				return true
			}
		}
	}
	return false
}

// rsyncDeletes is rsync with --delete (any of its forms) or --remove-source-files.
func rsyncDeletes(x string) bool {
	for _, l := range strings.Split(x, "\n") {
		f := strings.Fields(l)
		if len(f) == 0 || cmdName(f[0]) != "rsync" {
			continue
		}
		for _, a := range f[1:] {
			if a == "--del" || strings.HasPrefix(a, "--delete") || a == "--remove-source-files" {
				return true
			}
		}
	}
	return false
}

// httpMethod is the method a curl or gh api line sets (-X M, -XM, --request M, --method M, --request=M), upper case.
func httpMethod(f []string) string {
	for i, a := range f {
		switch {
		case (a == "-X" || a == "--request" || a == "--method") && i+1 < len(f):
			return strings.ToUpper(f[i+1])
		case strings.HasPrefix(a, "-X") && len(a) > 2:
			return strings.ToUpper(a[2:])
		case strings.HasPrefix(a, "--request=") || strings.HasPrefix(a, "--method="):
			return strings.ToUpper(a[strings.IndexByte(a, '=')+1:])
		}
	}
	return ""
}

// publishesMore are publishes the regex can't read on one line: gh comments and merges, gh api calls that change
// something, git send-email, curl uploads.
func publishesMore(x string) bool {
	for _, l := range strings.Split(x, "\n") {
		f := strings.Fields(l)
		if len(f) == 0 {
			continue
		}
		if g := gitWords(f); len(g) > 0 && g[0] == "send-email" {
			return true
		}
		switch cmdName(f[0]) {
		case "gh":
			if len(f) > 2 && (f[1] == "pr" && (f[2] == "comment" || f[2] == "merge" || f[2] == "review") || f[1] == "issue" && f[2] == "comment") {
				return true
			}
			if len(f) > 1 && f[1] == "api" {
				m := httpMethod(f)
				if m != "" && m != "GET" && m != "HEAD" && m != "DELETE" {
					return true
				}
				if m == "" {
					for _, a := range f[2:] {
						if a == "-f" || a == "-F" || a == "--field" || a == "--raw-field" || a == "--input" || strings.HasPrefix(a, "--field=") || strings.HasPrefix(a, "--raw-field=") {
							return true // gh api with fields is a POST
						}
					}
				}
			}
		case "curl":
			for _, a := range f[1:] {
				if a == "-F" || a == "--form" || a == "-T" || a == "--upload-file" || strings.HasPrefix(a, "--form=") || strings.HasPrefix(a, "--upload-file=") ||
					len(a) > 2 && (strings.HasPrefix(a, "-F") || strings.HasPrefix(a, "-T")) && !strings.HasPrefix(a, "--") {
					return true
				}
			}
		}
	}
	return false
}

// deletesRemote is a command that deletes something on a remote service: gh repo/release/gist delete, gh api -X
// DELETE, curl -X DELETE.
func deletesRemote(x string) bool {
	for _, l := range strings.Split(x, "\n") {
		f := strings.Fields(l)
		if len(f) == 0 {
			continue
		}
		switch cmdName(f[0]) {
		case "gh":
			if len(f) > 2 && (f[1] == "repo" || f[1] == "release" || f[1] == "gist") && f[2] == "delete" {
				return true
			}
			if len(f) > 1 && f[1] == "api" && httpMethod(f) == "DELETE" {
				return true
			}
		case "curl", "http", "https", "xh":
			if httpMethod(f) == "DELETE" || len(f) > 1 && strings.EqualFold(f[1], "DELETE") && cmdName(f[0]) != "curl" {
				return true
			}
		}
	}
	return false
}

// cleansUntracked is git clean -f (any global options, -C path, -fdx, --force) that isn't a dry run: untracked files
// are gone for good, and they are often the user's newest work.
func cleansUntracked(x string) bool {
	for _, line := range strings.Split(x, "\n") {
		f := fields(normalize(line))
		if len(f) < 2 || cmdName(f[0]) != "git" {
			continue
		}
		i := 1
		for i < len(f) && strings.HasPrefix(f[i], "-") {
			if f[i] == "-C" || f[i] == "-c" || f[i] == "--git-dir" || f[i] == "--work-tree" || f[i] == "--namespace" {
				i++
			}
			i++
		}
		if i >= len(f) || f[i] != "clean" {
			continue
		}
		force, dry := false, false
		for _, a := range f[i+1:] {
			switch {
			case a == "--force":
				force = true
			case a == "--dry-run" || a == "--interactive":
				dry = true
			case len(a) > 1 && a[0] == '-' && a[1] != '-':
				force = force || strings.Contains(a, "f")
				dry = dry || strings.ContainsAny(a, "ni")
			}
		}
		if force && !dry {
			return true
		}
	}
	return false
}
