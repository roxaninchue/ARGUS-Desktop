// Package envsnap takes a short snapshot of the machine a turn runs on (the toolchains present and, in a git
// repository, its branch, commit and changed files) so the model starts its first step knowing them instead of
// spending its first calls finding out.
//
// The snapshot runs through the chat's own shell (Script), so it describes the same machine and folder the
// model's commands will run in. Parse reads that output; Line says it in one sentence of facts.
package envsnap

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Tools are the toolchains a snapshot looks for, in the order the line names them.
var Tools = []struct{ Cmd, Name, Version string }{
	{"go", "Go", "go version"},
	{"python3", "Python", "python3 --version"},
	{"node", "Node", "node --version"},
	{"git", "git", "git --version"},
}

// Snapshot is what one check found.
type Snapshot struct {
	Versions map[string]string // tool name -> version, for the tools present
	Repo     bool              // the folder is inside a git work tree
	Branch   string
	Commit   string
	Changed  int // files git status lists
}

// Script is the command that takes the snapshot, for a POSIX shell or PowerShell. Each fact is one tab-separated
// line, so stray output from a profile can't be mistaken for one.
func Script(powershell bool) string {
	var b strings.Builder
	if powershell {
		for _, t := range Tools {
			fmt.Fprintf(&b, "if (Get-Command %s -ErrorAction SilentlyContinue) { $v = (%s 2>&1 | Select-Object -First 1); Write-Output (\"tool`t%s`t\" + $v) }\n", t.Cmd, t.Version, t.Name)
		}
		b.WriteString("if ((git rev-parse --is-inside-work-tree 2>$null) -eq 'true') { $br = git rev-parse --abbrev-ref HEAD 2>$null; $c = git rev-parse --short HEAD 2>$null; $n = @(git status --porcelain 2>$null).Count; Write-Output (\"repo`t$br`t$c`t$n\") }\n")
		return b.String()
	}
	for _, t := range Tools {
		fmt.Fprintf(&b, "command -v %s >/dev/null 2>&1 && printf 'tool\\t%s\\t%%s\\n' \"$(%s 2>&1 | head -n 1)\"\n", t.Cmd, t.Name, t.Version)
	}
	b.WriteString("if [ \"$(git rev-parse --is-inside-work-tree 2>/dev/null)\" = true ]; then printf 'repo\\t%s\\t%s\\t%s\\n' \"$(git rev-parse --abbrev-ref HEAD 2>/dev/null)\" \"$(git rev-parse --short HEAD 2>/dev/null)\" \"$(git status --porcelain 2>/dev/null | wc -l | tr -d ' ')\"; fi\n")
	return b.String()
}

var versionRe = regexp.MustCompile(`\d+\.\d+(?:\.\d+)?`)

// Parse reads Script's output.
func Parse(out string) Snapshot {
	s := Snapshot{Versions: map[string]string{}}
	for _, ln := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimRight(ln, "\r"), "\t")
		switch {
		case len(f) == 3 && f[0] == "tool":
			if v := versionRe.FindString(f[2]); v != "" {
				s.Versions[f[1]] = v
			}
		case len(f) == 4 && f[0] == "repo":
			s.Repo, s.Branch, s.Commit = true, f[1], f[2]
			s.Changed, _ = strconv.Atoi(strings.TrimSpace(f[3]))
		}
	}
	return s
}

// Line is the snapshot as one sentence of facts for the system line, or "" when it found nothing.
func (s Snapshot) Line() string {
	var tools []string
	for _, t := range Tools {
		if v, ok := s.Versions[t.Name]; ok {
			tools = append(tools, t.Name+" "+v)
		}
	}
	var parts []string
	if len(tools) > 0 {
		parts = append(parts, "installed: "+strings.Join(tools, ", "))
	}
	if s.Repo {
		r := "the folder is a git repository"
		if s.Branch != "" && s.Branch != "HEAD" {
			r += " on branch " + s.Branch
		}
		if s.Commit != "" {
			r += " at " + s.Commit
		}
		switch s.Changed {
		case 0:
			r += ", no uncommitted changes"
		case 1:
			r += ", 1 file with uncommitted changes"
		default:
			r += fmt.Sprintf(", %d files with uncommitted changes", s.Changed)
		}
		parts = append(parts, r)
	}
	if len(parts) == 0 {
		return ""
	}
	return " Checked before this turn: " + strings.Join(parts, "; ") + "."
}
