package main

// 0.35.0 candidate: the Changes row (Overview, the chat's changes strip, Files → Changes) showed only `git status`.
// A folder that isn't a git repository always read "Clean", even after file_write and file_edit had written files in
// this chat. Each chat now keeps the files its file_write / file_edit calls (and their aliases, which resolve to the
// same two tools) wrote, with what the file held before the chat's first write to it. FMChanges adds those files to
// what git reports, diffed against that first content. Facts only: a file is listed when what is on disk now differs
// from what was there before the chat wrote it. run_shell writes are not tracked here (git status still sees them in
// a repository). The list lives in memory for the app's run; it is not saved with the chat.

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/lacksonkapapahue/argus-desktop/internal/studio"
)

// chatWrite is one file a chat wrote: where, and what it held before the chat first wrote it.
type chatWrite struct {
	full    string
	before  string
	existed bool
}

// chatWrites is a chat's written files, in the order it first wrote them.
type chatWrites struct {
	mu    sync.Mutex
	order []string
	by    map[string]*chatWrite
}

// note records a write; the first write to a path keeps its "before".
func (w *chatWrites) note(full, before string, existed bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.by == nil {
		w.by = map[string]*chatWrite{}
	}
	if _, ok := w.by[full]; ok {
		return
	}
	w.by[full] = &chatWrite{full: full, before: before, existed: existed}
	w.order = append(w.order, full)
}

func (w *chatWrites) list() []chatWrite {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]chatWrite, 0, len(w.order))
	for _, p := range w.order {
		out = append(out, *w.by[p])
	}
	return out
}

// noteWrite records a successful file_write / file_edit on the chat s.
func (s *session) noteWrite(full, before string, existed bool) {
	if s == nil {
		return
	}
	s.wmu.Lock()
	if s.writes == nil {
		s.writes = &chatWrites{}
	}
	w := s.writes
	s.wmu.Unlock()
	w.note(full, before, existed)
}

// writtenFiles is what s wrote, oldest first (nil when nothing).
func (s *session) writtenFiles() []chatWrite {
	if s == nil {
		return nil
	}
	s.wmu.Lock()
	w := s.writes
	s.wmu.Unlock()
	if w == nil {
		return nil
	}
	return w.list()
}

// realPath resolves symlinks where it can (/private/var on macOS), for comparing paths.
func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return filepath.Clean(r)
	}
	if r, err := filepath.EvalSymlinks(filepath.Dir(p)); err == nil {
		return filepath.Join(r, filepath.Base(p))
	}
	return filepath.Clean(p)
}

// within says whether p is base or inside it.
func within(base, p string) bool {
	r, err := filepath.Rel(base, p)
	return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(os.PathSeparator)) && !filepath.IsAbs(r)
}

// chatChangeFile is one written file as a Changes card: its diff from the content before the chat's first write.
// ok is false when the file now holds what it held before (or was created and then removed).
func chatChangeFile(w chatWrite, base string, maxLines int) (FMChangeFile, bool) {
	rel := w.full
	if base != "" && within(realPath(base), realPath(w.full)) {
		if r, err := filepath.Rel(realPath(base), realPath(w.full)); err == nil {
			rel = r
		}
	}
	rel = filepath.ToSlash(rel)
	cf := FMChangeFile{Path: w.full, Rel: rel}
	b, err := os.ReadFile(w.full)
	if err != nil {
		if !w.existed {
			return cf, false
		}
		cf.Status = "D"
		cf.Removed = lineCount(w.before)
		return cf, true
	}
	now := string(b)
	if w.existed && now == w.before {
		return cf, false
	}
	if strings.IndexByte(now, 0) >= 0 || len(b) > 256*1024 {
		cf.Status = "M"
		if !w.existed {
			cf.Status = "A"
		}
		cf.Binary = true
		return cf, true
	}
	if !w.existed {
		cf.Status = "A"
		text := strings.TrimSuffix(now, "\n")
		var raw strings.Builder
		if text != "" {
			ls := strings.Split(text, "\n")
			raw.WriteString("@@ -0,0 +1," + strconv.Itoa(len(ls)) + " @@\n")
			for _, l := range ls {
				raw.WriteString("+" + l + "\n")
			}
		}
		cf.Lines, cf.Added, cf.Removed, cf.Binary, cf.Trunc = parseUnifiedDiff(raw.String(), maxLines)
		return cf, true
	}
	cf.Status = "M"
	cf.Lines, cf.Added, cf.Removed, cf.Binary, cf.Trunc = parseUnifiedDiff(studio.Diff(rel, w.before, now), maxLines)
	return cf, true
}

// chatOnScreen is the chat on screen, without creating one.
func (a *App) chatOnScreen() *session {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cur
}

// addChatChanges adds the on-screen chat's written files to res. A file is added when it is inside target (the
// folder asked about) or when target is the chat's own folder; in a git repository, a file inside the repository
// that git already lists, or that git reads as clean (committed since), is left to git.
func (a *App) addChatChanges(res *FMChangesResult, target string, maxFiles, maxLines int) {
	s := a.chatOnScreen()
	ws := s.writtenFiles()
	if len(ws) == 0 {
		return
	}
	base := target
	if res.IsRepo && res.Root != "" {
		base = res.Root
	}
	rt := realPath(target)
	chatDir := ""
	if s.folder != "" {
		chatDir = realPath(fmExpandPath(s.folder))
	} else if a.prefs.Folder != "" {
		chatDir = realPath(fmExpandPath(a.prefs.Folder))
	}
	ownFolder := chatDir != "" && chatDir == rt
	seen := map[string]bool{}
	for _, f := range res.Files {
		seen[realPath(f.Path)] = true
	}
	rroot := ""
	if res.IsRepo && res.Root != "" {
		rroot = realPath(res.Root)
	}
	for _, w := range ws {
		if len(res.Files) >= maxFiles {
			break
		}
		rp := realPath(w.full)
		if seen[rp] {
			continue
		}
		if rroot != "" && within(rroot, rp) {
			continue // git's answer stands for files in the repository
		}
		if !within(rt, rp) && !ownFolder {
			continue
		}
		cf, ok := chatChangeFile(w, base, maxLines)
		if !ok {
			continue
		}
		seen[rp] = true
		res.Files = append(res.Files, cf)
		res.TotalAdded += cf.Added
		res.TotalRemoved += cf.Removed
		res.ChatFiles++
	}
}
