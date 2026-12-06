package llm

// Finding a program the user adds by hand (Unreleased). Before, Add a program wanted an exact, absolute path or a name
// on PATH: a path missing its leading slash, pasted in quotes, typed in the wrong case, a folder or app bundle, or an
// AppImage not marked runnable all came back "Couldn't find". Now the path is read the way a person writes it, and
// the error says what was looked at and the nearest match.

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

// foundProgram is where a program was found and anything Argus had to do or assume to get there.
type foundProgram struct {
	Path string
	Note string // e.g. "Read home/… as /home/…" or "Marked it runnable"; "" when nothing needed saying
}

var winEnv = regexp.MustCompile(`%([A-Za-z_][A-Za-z0-9_]*)%`)

// cleanProgramInput undoes how paths usually arrive: quotes from "Copy as path", file:// links, ~, $VAR and %VAR%.
func cleanProgramInput(s string) string {
	s = strings.TrimSpace(s)
	for len(s) >= 2 && strings.ContainsRune(`"'`+"`", rune(s[0])) && s[len(s)-1] == s[0] {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if strings.HasPrefix(strings.ToLower(s), "file://") {
		if u, err := url.Parse(s); err == nil && u.Path != "" {
			s = u.Path
			if runtime.GOOS == "windows" && len(s) > 2 && s[0] == '/' && s[2] == ':' {
				s = s[1:] // file:///C:/x
			}
		}
	}
	s = strings.ReplaceAll(s, `\ `, " ") // a shell-escaped space
	s = winEnv.ReplaceAllStringFunc(s, func(m string) string {
		if v := os.Getenv(m[1 : len(m)-1]); v != "" {
			return v
		}
		return m
	})
	if strings.Contains(s, "$") {
		s = os.ExpandEnv(s)
	}
	return expandHome(s)
}

// locateProgram finds what the user typed, or returns "" and a plain account of where it looked.
func locateProgram(input string) (foundProgram, string) {
	p := cleanProgramInput(input)
	if p == "" {
		return foundProgram{}, "Name the program, like mybot or /opt/ai/bin/mybot."
	}
	var near []string
	if strings.ContainsAny(p, `/\`) {
		for _, c := range pathCandidates(p) {
			if f, ok := programAt(c.path); ok {
				f.Note = joinNotes(c.note, f.Note)
				return f, ""
			}
			if f, ok := caseInsensitive(c.path); ok {
				f.Note = joinNotes(c.note, joinNotes("Matched "+filepath.Base(f.Path)+" (different capitals)", f.Note))
				return f, ""
			}
			near = append(near, nearMatches(c.path)...)
		}
	} else {
		if path := findProgram(p); path != "" {
			return foundProgram{Path: path}, ""
		}
		if f, ok := findByName(p); ok {
			return f, ""
		}
	}
	msg := "Couldn't find " + strings.TrimSpace(input) + " on this computer."
	if near = uniq(near); len(near) > 0 {
		msg += " Did you mean " + strings.Join(near[:min(3, len(near))], " or ") + "?"
	} else if strings.ContainsAny(p, `/\`) {
		msg += " Check the folder it's in, or drag the file here."
	} else {
		msg += " It isn't on PATH or in the usual app folders; give the file's path."
	}
	return foundProgram{}, msg
}

type pathCandidate struct{ path, note string }

// pathCandidates is the path as typed, then the readings a person most likely meant when it isn't absolute.
func pathCandidates(p string) []pathCandidate {
	out := []pathCandidate{{path: p}}
	if filepath.IsAbs(p) {
		return out
	}
	home, _ := os.UserHomeDir()
	if runtime.GOOS != "windows" {
		out = append(out, pathCandidate{"/" + p, "Read " + p + " as /" + p})
	}
	if home != "" {
		out = append(out, pathCandidate{filepath.Join(home, p), "Read " + p + " as in your home folder"})
	}
	return out
}

// programAt says whether path is a program Argus can start: a file (made runnable if it is the user's and isn't
// yet), or a folder or app bundle holding one clear program.
func programAt(path string) (foundProgram, bool) {
	st, err := os.Stat(path)
	if err != nil {
		return foundProgram{}, false
	}
	if st.IsDir() {
		if inner := programInDir(path); inner != "" {
			f, ok := programAt(inner)
			if ok {
				f.Note = joinNotes("Using "+inner, f.Note)
			}
			return f, ok
		}
		return foundProgram{}, false
	}
	f := foundProgram{Path: path}
	if runtime.GOOS != "windows" && st.Mode()&0o111 == 0 {
		if err := os.Chmod(path, st.Mode()|0o100); err == nil {
			f.Note = "Marked it runnable (it wasn't)"
		} else {
			f.Note = "It isn't marked runnable; run chmod +x on it if starting it fails"
		}
	}
	return f, true
}

// programInDir finds the one program a folder is for: a macOS .app's main binary, or a runnable file named like the
// folder, at its top or in bin/.
func programInDir(dir string) string {
	base := strings.TrimSuffix(filepath.Base(dir), ".app")
	if strings.HasSuffix(strings.ToLower(dir), ".app") {
		mac := filepath.Join(dir, "Contents", "MacOS")
		if p := filepath.Join(mac, base); isFile(p) {
			return p
		}
		if fs := runnableFiles(mac); len(fs) == 1 {
			return fs[0]
		}
	}
	for _, d := range []string{dir, filepath.Join(dir, "bin")} {
		fs := runnableFiles(d)
		for _, f := range fs {
			if sameName(filepath.Base(f), base) {
				return f
			}
		}
		if len(fs) == 1 {
			return fs[0]
		}
	}
	return ""
}

func runnableFiles(dir string) []string {
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range es {
		if e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name())
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		low := strings.ToLower(e.Name())
		if st.Mode()&0o111 != 0 || strings.HasSuffix(low, ".appimage") || runtime.GOOS == "windows" && (strings.HasSuffix(low, ".exe") || strings.HasSuffix(low, ".cmd") || strings.HasSuffix(low, ".bat")) {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// caseInsensitive matches the path's last part in its folder ignoring capitals (DeepAI-Code.Appimage vs .AppImage).
func caseInsensitive(path string) (foundProgram, bool) {
	dir, base := filepath.Dir(path), filepath.Base(path)
	es, err := os.ReadDir(dir)
	if err != nil {
		return foundProgram{}, false
	}
	for _, e := range es {
		if e.Name() != base && strings.EqualFold(e.Name(), base) {
			return programAt(filepath.Join(dir, e.Name()))
		}
	}
	return foundProgram{}, false
}

// nearMatches are files in the path's folder whose names look like the one typed, to suggest.
func nearMatches(path string) []string {
	dir, base := filepath.Dir(path), filepath.Base(path)
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range es {
		if sameName(e.Name(), base) || strings.Contains(norm(e.Name()), norm(stripExt(base))) && len(norm(stripExt(base))) >= 3 {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

// findByName looks for a bare name in the usual places apps land: the search folders, ~/Applications, ~/Downloads,
// /Applications and /opt, matching capitals and extensions loosely (deepai-code finds DeepAI-Code.AppImage).
func findByName(name string) (foundProgram, bool) {
	home, _ := os.UserHomeDir()
	dirs := searchDirs()
	if home != "" {
		dirs = append(dirs, filepath.Join(home, "Applications"), filepath.Join(home, "Downloads"), filepath.Join(home, "Desktop"))
	}
	if runtime.GOOS == "darwin" {
		dirs = append(dirs, "/Applications")
	}
	if runtime.GOOS != "windows" {
		dirs = append(dirs, "/opt")
		if es, err := os.ReadDir("/opt"); err == nil {
			for _, e := range es {
				if e.IsDir() {
					dirs = append(dirs, filepath.Join("/opt", e.Name()), filepath.Join("/opt", e.Name(), "bin"))
				}
			}
		}
	}
	for _, d := range dirs {
		es, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range es {
			if !sameName(e.Name(), name) || !e.IsDir() && !looksRunnable(filepath.Join(d, e.Name())) {
				continue // a bare name never picks (or chmods) a document that only shares its name
			}
			if f, ok := programAt(filepath.Join(d, e.Name())); ok {
				f.Note = joinNotes("Found it at "+f.Path, f.Note)
				return f, true
			}
		}
	}
	return foundProgram{}, false
}

var appExts = []string{".appimage", ".exe", ".cmd", ".bat", ".app", ".sh", ".bin"}

func stripExt(s string) string {
	low := strings.ToLower(s)
	for _, e := range appExts {
		if strings.HasSuffix(low, e) {
			return s[:len(s)-len(e)]
		}
	}
	return s
}

// norm drops capitals, the app extension and separators, so "DeepAI-Code.AppImage" and "deepai_code" compare equal.
func norm(s string) string {
	s = strings.ToLower(stripExt(s))
	return strings.NewReplacer("-", "", "_", "", " ", "", ".", "").Replace(s)
}

func sameName(a, b string) bool { return norm(a) != "" && norm(a) == norm(b) }

// looksRunnable is a file already marked runnable, or one whose extension says it's an app.
func looksRunnable(p string) bool {
	st, err := os.Stat(p)
	if err != nil || st.IsDir() {
		return false
	}
	return st.Mode()&0o111 != 0 || stripExt(filepath.Base(p)) != filepath.Base(p)
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func joinNotes(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + ". " + b
}
