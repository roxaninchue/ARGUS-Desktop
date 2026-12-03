package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/lacksonkapapahue/argus-desktop/internal/hidecmd"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Inbuilt File Manager backend (files_app.go): lets the user browse, search, preview,
// create folders, rename, trash, open, and pick files/folders right inside Argus.

type FMPlace struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Icon string `json:"icon"`
	Kind string `json:"kind"` // "place" | "project"
}

type FMCrumb struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type FMEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	ModUnix int64  `json:"mod_unix"`
	ModText string `json:"mod_text"`
	Ext     string `json:"ext"`
	Hidden  bool   `json:"hidden"`
}

type FMListing struct {
	Path    string    `json:"path"`
	Parent  string    `json:"parent"`
	Crumbs  []FMCrumb `json:"crumbs"`
	Entries []FMEntry `json:"entries"`
	Error   string    `json:"error,omitempty"`
}

type FMPreviewData struct {
	Kind    string `json:"kind"` // "image" | "text" | "folder" | "binary" | "error"
	Name    string `json:"name"`
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	ModText string `json:"mod_text"`
	DataURL string `json:"data_url,omitempty"`
	Text    string `json:"text,omitempty"`
	Lines   int    `json:"lines,omitempty"`
	Items   int    `json:"items,omitempty"`
	Trunc   bool   `json:"trunc,omitempty"`
	Error   string `json:"error,omitempty"`
}

func fmExpandPath(p string) string {
	p = strings.TrimSpace(p)
	home, _ := os.UserHomeDir()
	if p == "" {
		return home
	}
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, "~\\") {
		p = filepath.Join(home, p[2:])
	}
	if abs, err := filepath.Abs(p); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(p)
}

func fmModText(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	now := time.Now()
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	if t.Year() == now.Year() {
		return t.Format("02 Jan")
	}
	return t.Format("02 Jan 2006")
}

func fmCrumbs(dir string) []FMCrumb {
	dir = filepath.Clean(dir)
	var out []FMCrumb
	vol := filepath.VolumeName(dir)
	rest := strings.TrimPrefix(dir, vol)
	sep := string(filepath.Separator)
	if strings.HasPrefix(rest, sep) {
		root := vol + sep
		label := root
		if root == "/" {
			label = "/"
		}
		out = append(out, FMCrumb{Name: label, Path: root})
		rest = strings.TrimPrefix(rest, sep)
	}
	cur := vol
	if len(out) > 0 {
		cur = out[0].Path
	}
	for _, seg := range strings.Split(rest, sep) {
		if seg == "" {
			continue
		}
		if cur == "" {
			cur = seg
		} else {
			cur = filepath.Join(cur, seg)
		}
		out = append(out, FMCrumb{Name: seg, Path: cur})
	}
	return out
}

// FMPlaces returns quick-access sidebar locations (Home, Downloads, Projects, etc. + saved Argus projects).
func (a *App) FMPlaces() []FMPlace {
	home, _ := os.UserHomeDir()
	var out []FMPlace
	seen := map[string]bool{}
	add := func(name, p, icon, kind string) {
		if p == "" {
			return
		}
		p = filepath.Clean(p)
		if seen[p] {
			return
		}
		if st, err := os.Stat(p); err != nil || !st.IsDir() {
			return
		}
		seen[p] = true
		out = append(out, FMPlace{Name: name, Path: p, Icon: icon, Kind: kind})
	}
	if home != "" {
		add("Home", home, "home", "place")
		add("Desktop", filepath.Join(home, "Desktop"), "monitor", "place")
		add("Documents", filepath.Join(home, "Documents"), "doc", "place")
		add("Downloads", filepath.Join(home, "Downloads"), "download", "place")
		add("Projects", filepath.Join(home, "Projects"), "folder", "place")
		add("Pictures", filepath.Join(home, "Pictures"), "image", "place")
		add("Music", filepath.Join(home, "Music"), "audio", "place")
		add("Videos", filepath.Join(home, "Videos"), "video", "place")
	}
	if runtime.GOOS != "windows" {
		add("Root", "/", "drive", "place")
	}
	if a != nil {
		if a.prefs.Folder != "" {
			add("Working folder", a.prefs.Folder, "folder", "place")
		}
		for _, pr := range a.Projects() {
			if pr.Folder != "" {
				add(pr.Name, pr.Folder, "folder", "project")
			}
		}
	}
	return out
}

// FMList lists the files and folders in dir.
func (a *App) FMList(dir string, showHidden bool) FMListing {
	if strings.TrimSpace(dir) == "" && a != nil && a.prefs.Folder != "" {
		dir = a.prefs.Folder
	}
	target := fmExpandPath(dir)
	parent := filepath.Dir(target)
	if parent == target {
		parent = ""
	}
	res := FMListing{
		Path:    target,
		Parent:  parent,
		Crumbs:  fmCrumbs(target),
		Entries: []FMEntry{},
	}
	ents, err := os.ReadDir(target)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	for _, e := range ents {
		name := e.Name()
		hidden := strings.HasPrefix(name, ".")
		if hidden && !showHidden {
			continue
		}
		full := filepath.Join(target, name)
		isDir := e.IsDir()
		var size int64
		var mod time.Time
		// Follow symlinks gently so symlinked folders navigate cleanly.
		if e.Type()&os.ModeSymlink != 0 {
			if st, err := os.Stat(full); err == nil {
				isDir = st.IsDir()
				size = st.Size()
				mod = st.ModTime()
			}
		} else if info, err := e.Info(); err == nil {
			size = info.Size()
			mod = info.ModTime()
		}
		ext := ""
		if !isDir {
			ext = strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
		}
		res.Entries = append(res.Entries, FMEntry{
			Name:    name,
			Path:    full,
			IsDir:   isDir,
			Size:    size,
			ModUnix: mod.Unix(),
			ModText: fmModText(mod),
			Ext:     ext,
			Hidden:  hidden,
		})
	}
	sort.Slice(res.Entries, func(i, j int) bool {
		if res.Entries[i].IsDir != res.Entries[j].IsDir {
			return res.Entries[i].IsDir
		}
		return strings.ToLower(res.Entries[i].Name) < strings.ToLower(res.Entries[j].Name)
	})
	return res
}

var fmImageMime = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".svg":  "image/svg+xml",
	".bmp":  "image/bmp",
	".ico":  "image/x-icon",
	".avif": "image/avif",
}

// FMPreview returns a lightweight preview (image data URL, UTF-8 text snippet, or folder summary).
func (a *App) FMPreview(p string) FMPreviewData {
	full := fmExpandPath(p)
	st, err := os.Stat(full)
	if err != nil {
		return FMPreviewData{Kind: "error", Name: filepath.Base(full), Path: full, Error: err.Error()}
	}
	out := FMPreviewData{
		Name:    filepath.Base(full),
		Path:    full,
		Size:    st.Size(),
		ModText: fmModText(st.ModTime()),
	}
	if st.IsDir() {
		out.Kind = "folder"
		if ents, err := os.ReadDir(full); err == nil {
			out.Items = len(ents)
		}
		return out
	}
	ext := strings.ToLower(filepath.Ext(full))
	if mime, ok := fmImageMime[ext]; ok && st.Size() <= 8*1024*1024 {
		if b, err := os.ReadFile(full); err == nil {
			out.Kind = "image"
			out.DataURL = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b)
			return out
		}
	}
	const maxRead = 64 * 1024
	f, err := os.Open(full)
	if err != nil {
		out.Kind = "error"
		out.Error = err.Error()
		return out
	}
	defer f.Close()
	buf := make([]byte, maxRead)
	n, _ := f.Read(buf)
	buf = buf[:n]
	// Reject binary files (NUL bytes or invalid UTF-8).
	isBin := false
	for _, b := range buf {
		if b == 0 {
			isBin = true
			break
		}
	}
	if isBin || !utf8.Valid(buf) {
		out.Kind = "binary"
		return out
	}
	out.Kind = "text"
	out.Text = string(buf)
	out.Trunc = st.Size() > int64(n)
	out.Lines = strings.Count(out.Text, "\n") + 1
	return out
}

func validateEntryName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return "", errors.New("enter a valid name")
	}
	if strings.ContainsAny(name, "/\\\x00") {
		return "", errors.New("name cannot contain path separators")
	}
	return name, nil
}

// FMMkdir creates a new folder inside parent.
func (a *App) FMMkdir(parent, name string) (string, error) {
	clean, err := validateEntryName(name)
	if err != nil {
		return "", err
	}
	dir := fmExpandPath(parent)
	target := filepath.Join(dir, clean)
	if _, err := os.Stat(target); err == nil {
		return "", fmt.Errorf("%q already exists", clean)
	}
	if err := os.Mkdir(target, 0o755); err != nil {
		return "", err
	}
	return target, nil
}

// FMRename renames a file or folder in place.
func (a *App) FMRename(p, newName string) (string, error) {
	clean, err := validateEntryName(newName)
	if err != nil {
		return "", err
	}
	src := fmExpandPath(p)
	dst := filepath.Join(filepath.Dir(src), clean)
	if src == dst {
		return dst, nil
	}
	if _, err := os.Stat(dst); err == nil {
		return "", fmt.Errorf("%q already exists", clean)
	}
	if err := os.Rename(src, dst); err != nil {
		return "", err
	}
	return dst, nil
}

// FMDelete moves a file or folder to the desktop Trash (freedesktop spec on Linux; RemoveAll fallback).
func (a *App) FMDelete(p string) error {
	src := fmExpandPath(p)
	home, _ := os.UserHomeDir()
	if src == "/" || src == "" || (home != "" && src == filepath.Clean(home)) {
		return errors.New("refusing to delete root or home folder")
	}
	if _, err := os.Stat(src); err != nil {
		return err
	}
	if runtime.GOOS == "linux" && home != "" {
		trashDir := filepath.Join(home, ".local", "share", "Trash")
		filesDir := filepath.Join(trashDir, "files")
		infoDir := filepath.Join(trashDir, "info")
		if os.MkdirAll(filesDir, 0o700) == nil && os.MkdirAll(infoDir, 0o700) == nil {
			base := filepath.Base(src)
			dstName := base
			for i := 1; ; i++ {
				if _, err := os.Lstat(filepath.Join(filesDir, dstName)); os.IsNotExist(err) {
					break
				}
				dstName = fmt.Sprintf("%s.%d", base, i)
			}
			dst := filepath.Join(filesDir, dstName)
			if err := os.Rename(src, dst); err == nil {
				info := fmt.Sprintf("[Trash Info]\nPath=%s\nDeletionDate=%s\n",
					url.PathEscape(src), time.Now().Format("2006-01-02T15:04:05"))
				_ = os.WriteFile(filepath.Join(infoDir, dstName+".trashinfo"), []byte(info), 0o600)
				return nil
			}
		}
	}
	return os.RemoveAll(src)
}

// FMOpen opens a file or folder in the default system application.
func (a *App) FMOpen(p string) error {
	full := fmExpandPath(p)
	if _, err := os.Stat(full); err != nil {
		return err
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", full)
	case "windows":
		cmd = hidecmd.Hide(exec.Command("cmd", "/c", "start", "", full))
	default:
		cmd = exec.Command("xdg-open", full)
	}
	return cmd.Start()
}

// ---------------- git file changes & diffs ----------------

type FMDiffLine struct {
	Kind  string `json:"kind"` // "ctx" | "add" | "del" | "hunk"
	OldLn int    `json:"old_ln,omitempty"`
	NewLn int    `json:"new_ln,omitempty"`
	Text  string `json:"text"`
}

type FMChangeFile struct {
	Path    string       `json:"path"`
	Rel     string       `json:"rel"`
	Status  string       `json:"status"` // "M" | "A" | "D" | "R" | "?" | "U"
	Added   int          `json:"added"`
	Removed int          `json:"removed"`
	Binary  bool         `json:"binary,omitempty"`
	Trunc   bool         `json:"trunc,omitempty"`
	Lines   []FMDiffLine `json:"lines,omitempty"`
}

type FMChangesResult struct {
	IsRepo       bool           `json:"is_repo"`
	Root         string         `json:"root,omitempty"`
	Branch       string         `json:"branch,omitempty"`
	TotalAdded   int            `json:"total_added"`
	TotalRemoved int            `json:"total_removed"`
	Files        []FMChangeFile `json:"files"`
	ChatFiles    int            `json:"chat_files,omitempty"` // 0.35.0: files in Files that this chat wrote (outside git's view)
	Error        string         `json:"error,omitempty"`
}

func runGit(dir string, args ...string) (string, error) {
	cmd := hidecmd.Hide(exec.Command("git", append([]string{"-C", dir}, args...)...))
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	return out.String(), err
}

func parseUnifiedDiff(raw string, maxLines int) (lines []FMDiffLine, added, removed int, binary, trunc bool) {
	if strings.Contains(raw, "Binary files ") || strings.Contains(raw, "GIT binary patch") {
		return nil, 0, 0, true, false
	}
	oldLn, newLn := 0, 0
	inHunk := false
	for _, l := range strings.Split(strings.TrimSuffix(raw, "\n"), "\n") {
		if strings.HasPrefix(l, "@@") {
			inHunk = true
			// Parse "@@ -oldStart,oldCount +newStart,newCount @@..."
			if parts := strings.Split(l, " "); len(parts) >= 3 {
				oldLn = parseHunkStart(parts[1])
				newLn = parseHunkStart(parts[2])
			}
			if len(lines) < maxLines {
				lines = append(lines, FMDiffLine{Kind: "hunk", Text: l})
			} else {
				trunc = true
			}
			continue
		}
		if !inHunk {
			continue
		}
		if strings.HasPrefix(l, `\ No newline`) {
			continue
		}
		if strings.HasPrefix(l, "+") {
			added++
			if len(lines) < maxLines {
				lines = append(lines, FMDiffLine{Kind: "add", NewLn: newLn, Text: l[1:]})
			} else {
				trunc = true
			}
			newLn++
		} else if strings.HasPrefix(l, "-") {
			removed++
			if len(lines) < maxLines {
				lines = append(lines, FMDiffLine{Kind: "del", OldLn: oldLn, Text: l[1:]})
			} else {
				trunc = true
			}
			oldLn++
		} else if strings.HasPrefix(l, " ") {
			if len(lines) < maxLines {
				lines = append(lines, FMDiffLine{Kind: "ctx", OldLn: oldLn, NewLn: newLn, Text: l[1:]})
			} else {
				trunc = true
			}
			oldLn++
			newLn++
		}
	}
	return lines, added, removed, false, trunc
}

func parseHunkStart(tok string) int {
	tok = strings.TrimLeft(tok, "-+")
	if i := strings.IndexByte(tok, ','); i >= 0 {
		tok = tok[:i]
	}
	n, err := strconv.Atoi(tok)
	if err != nil || n < 1 {
		return 1
	}
	return n
}

func untrackedFileDiff(full, rel string, maxLines int) FMChangeFile {
	cf := FMChangeFile{Path: full, Rel: rel, Status: "?"}
	st, err := os.Stat(full)
	if err != nil || st.IsDir() {
		return cf
	}
	if st.Size() > 256*1024 {
		cf.Binary = true
		return cf
	}
	b, err := os.ReadFile(full)
	if err != nil {
		return cf
	}
	if bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
		cf.Binary = true
		return cf
	}
	text := strings.TrimSuffix(string(b), "\n")
	if text == "" {
		return cf
	}
	rawLines := strings.Split(text, "\n")
	cf.Added = len(rawLines)
	limit := len(rawLines)
	if limit > maxLines {
		limit = maxLines
		cf.Trunc = true
	}
	cf.Lines = make([]FMDiffLine, 0, limit)
	for i := 0; i < limit; i++ {
		cf.Lines = append(cf.Lines, FMDiffLine{Kind: "add", NewLn: i + 1, Text: rawLines[i]})
	}
	return cf
}

func diffOneFile(root, rel, status string, hasHead bool, maxLines int) FMChangeFile {
	full := filepath.Join(root, filepath.FromSlash(rel))
	if status == "?" {
		return untrackedFileDiff(full, rel, maxLines)
	}
	var raw string
	var err error
	if hasHead {
		raw, err = runGit(root, "diff", "HEAD", "--no-color", "-U3", "--", rel)
	} else {
		raw, err = runGit(root, "diff", "--cached", "--no-color", "-U3", "--", rel)
		if err != nil || raw == "" {
			raw, err = runGit(root, "diff", "--no-color", "-U3", "--", rel)
		}
	}
	cf := FMChangeFile{Path: full, Rel: rel, Status: status}
	if err != nil || raw == "" {
		if status == "A" {
			u := untrackedFileDiff(full, rel, maxLines)
			u.Status = "A"
			return u
		}
		return cf
	}
	cf.Lines, cf.Added, cf.Removed, cf.Binary, cf.Trunc = parseUnifiedDiff(raw, maxLines)
	return cf
}

// FMChanges returns uncommitted git file changes and diffs for dir (or the current working folder).
func (a *App) FMChanges(dir string) FMChangesResult {
	if strings.TrimSpace(dir) == "" && a != nil && a.prefs.Folder != "" {
		dir = a.prefs.Folder
	}
	target := fmExpandPath(dir)
	res := FMChangesResult{Files: []FMChangeFile{}}
	if st, err := os.Stat(target); err == nil && !st.IsDir() {
		target = filepath.Dir(target)
	}
	rootRaw, err := runGit(target, "rev-parse", "--show-toplevel")
	root := strings.TrimSpace(rootRaw)
	if err != nil || root == "" {
		// 0.35.0: not a git repository: the files this chat wrote are its changes.
		a.addChatChanges(&res, target, 80, 400)
		return res
	}
	res.IsRepo = true
	res.Root = root
	if br, err := runGit(root, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		res.Branch = strings.TrimSpace(br)
	}
	_, headErr := runGit(root, "rev-parse", "--verify", "HEAD")
	hasHead := headErr == nil

	porcelain, err := runGit(root, "status", "--porcelain=v1", "-uall")
	if err != nil {
		res.Error = err.Error()
		return res
	}
	const maxFiles = 80
	const maxLinesPerFile = 400
	for _, line := range strings.Split(porcelain, "\n") {
		if len(line) < 4 {
			continue
		}
		if len(res.Files) >= maxFiles {
			break
		}
		xy := line[:2]
		rel := strings.TrimSpace(line[3:])
		// Handle renamed entries "old -> new"
		if idx := strings.Index(rel, " -> "); idx >= 0 {
			rel = rel[idx+4:]
		}
		rel = strings.Trim(rel, `"`)
		status := "M"
		switch {
		case xy == "??":
			status = "?"
		case strings.Contains(xy, "A"):
			status = "A"
		case strings.Contains(xy, "D"):
			status = "D"
		case strings.Contains(xy, "R"):
			status = "R"
		case strings.Contains(xy, "U"):
			status = "U"
		}
		cf := diffOneFile(root, rel, status, hasHead, maxLinesPerFile)
		res.TotalAdded += cf.Added
		res.TotalRemoved += cf.Removed
		res.Files = append(res.Files, cf)
	}
	// 0.35.0: files this chat wrote outside the repository (git can't see them).
	a.addChatChanges(&res, target, maxFiles, maxLinesPerFile)
	return res
}

// FMFileDiff returns the git diff for a single file path (empty status if unchanged or not in a repo).
func (a *App) FMFileDiff(p string) FMChangeFile {
	full := fmExpandPath(p)
	dir := filepath.Dir(full)
	rootRaw, err := runGit(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return FMChangeFile{Path: full}
	}
	root := strings.TrimSpace(rootRaw)
	// git prints the top level with symlinks and 8.3 names resolved (/private/var on macOS,
	// C:/Users/runneradmin for RUNNER~1 on Windows), so a filepath.Rel against it can miss. Ask git
	// where this folder sits inside the repo instead.
	prefix, err := runGit(dir, "rev-parse", "--show-prefix")
	if err != nil {
		return FMChangeFile{Path: full}
	}
	rel := strings.TrimSpace(prefix) + filepath.Base(full)
	stOut, err := runGit(root, "status", "--porcelain=v1", "--", rel)
	if err != nil || strings.TrimSpace(stOut) == "" {
		return FMChangeFile{Path: full, Rel: rel}
	}
	xy := stOut[:2]
	status := "M"
	if xy == "??" {
		status = "?"
	} else if strings.Contains(xy, "A") {
		status = "A"
	} else if strings.Contains(xy, "D") {
		status = "D"
	}
	_, headErr := runGit(root, "rev-parse", "--verify", "HEAD")
	return diffOneFile(root, rel, status, headErr == nil, 800)
}
