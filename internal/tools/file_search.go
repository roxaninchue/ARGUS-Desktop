package tools

// Bounded file search (Unreleased, the owner 2026-12-04: "quick targeted commands that aren't so random and so broad
// that it will take ages to run"). file_search used to walk every file under the folder it was given, home
// included, with no time limit and no way for Stop to end it. Now:
//
//   - A search of a whole home folder or drive with no file filter isn't run; the result names the narrower
//     folders that exist, so the next call can be targeted.
//   - Every search has a time budget (SearchBudget) and a file budget (SearchMaxFiles). Hitting one returns what
//     was found so far, with a line saying where and why it stopped.
//   - ripgrep is used when it is installed (much faster, skips binary files); the Go walk is the fallback.
//   - Stop ends either at once.
//   - Each result ends with a one-line receipt: how many files were read, how long it took, which engine.

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/hidecmd"
)

// SearchBudget is how long one file_search may run.
var SearchBudget = 10 * time.Second

// SearchMaxFiles is how many files one Go-walk search may read.
var SearchMaxFiles = 50000

// searchMaxHits caps the matches returned.
const searchMaxHits = 200

// rgPath finds ripgrep; tests swap it.
var rgPath = func() string {
	p, err := exec.LookPath("rg")
	if err != nil {
		return ""
	}
	return p
}

// TooBroad says why a search or listing of root with this file filter isn't run, or "" when it's fine: a whole
// home folder or drive, with no filter or a filter that matches everything.
func TooBroad(e *Env, root, glob string) string {
	g := strings.TrimSpace(glob)
	if g != "" && g != "*" && g != "*.*" && g != "**" && g != "**/*" {
		return ""
	}
	clean := filepath.Clean(root)
	home, _ := os.UserHomeDir()
	isHome := home != "" && clean == filepath.Clean(home)
	isDrive := filepath.Dir(clean) == clean
	if !isHome && !isDrive {
		return ""
	}
	where := "the whole drive"
	if isHome {
		where = "the whole home folder"
	}
	return fmt.Sprintf("Not run: %s with no file filter is too broad (it can take minutes). Folders there: %s. Search one of them, or add a glob such as *.go or *.env.",
		where, topFolders(clean, 14))
}

// topFolders lists the first n folders in dir, hidden ones last, as a hint for a narrower path.
func topFolders(dir string, n int) string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return "(unreadable)"
	}
	var vis, hid []string
	for _, d := range ents {
		if !d.IsDir() || skipDirs[d.Name()] {
			continue
		}
		if strings.HasPrefix(d.Name(), ".") {
			hid = append(hid, d.Name())
		} else {
			vis = append(vis, d.Name())
		}
	}
	sort.Strings(vis)
	sort.Strings(hid)
	all := append(vis, hid...)
	more := ""
	if len(all) > n {
		more = fmt.Sprintf(" and %d more", len(all)-n)
		all = all[:n]
	}
	if len(all) == 0 {
		return "none"
	}
	return strings.Join(all, ", ") + more
}

type searchRun struct {
	hits    []string
	files   int
	stopped string // "", "user", "time", "files", "hits"
	engine  string
}

func searchFiles(e *Env, pattern, path, glob string) string {
	root := expand(e, path)
	if why := TooBroad(e, root, glob); why != "" {
		return why
	}
	if st, err := os.Stat(root); err != nil {
		return "Not run: " + e.Shown(root) + " doesn't exist."
	} else if !st.IsDir() {
		root = filepath.Dir(root) // a file: search it alone below
		glob = st.Name()
	}
	re, err := regexp.Compile("(?i)" + pattern)
	literal := false
	if err != nil {
		re = regexp.MustCompile("(?i)" + regexp.QuoteMeta(pattern))
		literal = true
	}
	parent := e.ctx()
	ctx, cancel := context.WithTimeout(parent, SearchBudget)
	defer cancel()
	t0 := time.Now()
	var r searchRun
	if rg := rgPath(); rg != "" {
		r = searchRG(ctx, e, rg, pattern, literal, root, glob)
	} else {
		r = searchWalk(ctx, e, re, root, glob)
	}
	if r.stopped == "time" && parent.Err() != nil {
		r.stopped = "user"
	}
	return searchReport(e, r, root, time.Since(t0))
}

func searchReport(e *Env, r searchRun, root string, took time.Duration) string {
	var b strings.Builder
	if len(r.hits) == 0 {
		b.WriteString("No matches.")
	} else {
		b.WriteString(strings.Join(r.hits, "\n"))
	}
	files := ""
	if r.files > 0 {
		files = fmt.Sprintf("%d files, ", r.files)
	}
	receipt := fmt.Sprintf("[searched %s: %s%.1fs, %s", e.Shown(root), files, took.Seconds(), r.engine)
	switch r.stopped {
	case "user":
		receipt += "; stopped by the user, so the search didn't finish"
	case "time":
		receipt += fmt.Sprintf("; stopped at the %ds limit, so it didn't finish: a narrower folder or a glob finishes", int(SearchBudget.Seconds()))
	case "files":
		receipt += fmt.Sprintf("; stopped after %d files, so it didn't finish: a narrower folder or a glob finishes", SearchMaxFiles)
	case "hits":
		receipt += fmt.Sprintf("; first %d matches", searchMaxHits)
	}
	b.WriteString("\n" + receipt + "]")
	return b.String()
}

func searchWalk(ctx context.Context, e *Env, re *regexp.Regexp, root, glob string) searchRun {
	r := searchRun{engine: "built-in search"}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			r.stopped = "time" // searchFiles turns it into "user" when Stop ended it
			return filepath.SkipAll
		}
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if skipDirs[d.Name()] && path != root {
				return filepath.SkipDir
			}
			return nil
		}
		if glob != "" {
			if ok, _ := filepath.Match(glob, d.Name()); !ok {
				return nil
			}
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if info, _ := d.Info(); info != nil && info.Size() > 2<<20 {
			return nil
		}
		if r.files >= SearchMaxFiles {
			r.stopped = "files"
			return filepath.SkipAll
		}
		r.files++
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 256*1024), 1024*1024)
		n := 0
		for sc.Scan() {
			n++
			if n%4096 == 0 && ctx.Err() != nil {
				r.stopped = "time"
				return filepath.SkipAll
			}
			l := sc.Text()
			if strings.ContainsRune(l, 0) {
				return nil
			}
			if re.MatchString(l) {
				r.hits = append(r.hits, hitLine(e, path, n, l))
				if len(r.hits) >= searchMaxHits {
					r.stopped = "hits"
					return filepath.SkipAll
				}
			}
		}
		return nil
	})
	return r
}

func hitLine(e *Env, path string, n int, l string) string {
	l = strings.TrimSpace(l)
	if len(l) > 200 {
		l = l[:200] + "…"
	}
	return fmt.Sprintf("%s:%d: %s", rel(e, path), n, l)
}

// searchRG runs ripgrep with the same rules as the walk: case-insensitive, hidden files included, the same
// folders skipped, files over 2 MB skipped, binary files skipped.
func searchRG(ctx context.Context, e *Env, rg, pattern string, literal bool, root, glob string) searchRun {
	r := searchRun{engine: "ripgrep"}
	args := []string{"--null", "--line-number", "--no-heading", "--color", "never", "--ignore-case", "--hidden",
		"--no-ignore", "--max-filesize", "2M", "--max-columns", "400", "--max-columns-preview"}
	for d := range skipDirs {
		args = append(args, "--glob", "!"+d+"/")
	}
	if glob != "" {
		args = append(args, "--glob", glob)
	}
	if literal {
		args = append(args, "--fixed-strings")
	}
	args = append(args, "--regexp", pattern, "--", root)
	cmd := hidecmd.Hide(exec.CommandContext(ctx, rg, args...))
	out, err := cmd.StdoutPipe()
	if err != nil {
		return searchWalkFallback(ctx, e, pattern, root, glob)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return searchWalkFallback(ctx, e, pattern, root, glob)
	}
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		i := strings.IndexByte(line, 0)
		if i < 0 {
			continue
		}
		path, rest := line[:i], line[i+1:]
		j := strings.IndexByte(rest, ':')
		if j < 0 {
			continue
		}
		var n int
		fmt.Sscan(rest[:j], &n)
		r.hits = append(r.hits, hitLine(e, path, n, rest[j+1:]))
		if len(r.hits) >= searchMaxHits {
			r.stopped = "hits"
			break
		}
	}
	if r.stopped == "hits" && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	werr := cmd.Wait()
	if ctx.Err() != nil && r.stopped == "" {
		r.stopped = "time"
	}
	// exit 2 with nothing found is ripgrep refusing the pattern: the built-in search reads Go's syntax.
	if ee, ok := werr.(*exec.ExitError); ok && ee.ExitCode() == 2 && len(r.hits) == 0 && r.stopped == "" && strings.Contains(stderr.String(), "regex") {
		return searchWalkFallback(ctx, e, pattern, root, glob)
	}
	return r
}

func searchWalkFallback(ctx context.Context, e *Env, pattern, root, glob string) searchRun {
	re, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		re = regexp.MustCompile("(?i)" + regexp.QuoteMeta(pattern))
	}
	return searchWalk(ctx, e, re, root, glob)
}
