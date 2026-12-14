package tools

// 0.26.1 (the owner, 2026-11-30): tidying a folder safely. A test asked Argus to tidy a messy
// Downloads folder. It said "before touching anything, since deleting is permanent" and
// ran rm -f in the same step; called one file junk and three others with the same `file`
// result "corrupt but keep"; found duplicates by size alone; checked only the three
// smallest files; and moved with plain mv, which overwrites on a name clash.
//
// These tools make the safe way the easy way:
//
//	file_inventory  every file with the same evidence: size, date, age, what its content
//	                really is next to what its name says, a SHA-256, copies by name and
//	                duplicates by identical content.
//	file_move       moves that never overwrite, logged so they can be undone.
//	file_trash      removal that asks once for the whole list and goes to the Trash.
//	file_undo       puts a move or trash batch back.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/hidecmd"
)

func init() {
	register("file_inventory", "Look at every file in a folder before tidying, sorting, de-duplicating or cleaning it up: size, modified date and age, what the content really is next to what the name says (broken, empty or half-downloaded files), a SHA-256 for each, copies by name like \"(1)\" or \"copy\", and duplicates (identical content, never just the same size). Read-only."+TidyRule,
		[]prop{p("path", "string", "Folder (default: the current folder)"), p("recursive", "boolean", "Include subfolders (default: top level only)"), p("max", "integer", "Most files to list (default 500)")},
		nil, func(e *Env, a args) string {
			dir := expand(e, a.s("path"))
			st, err := os.Stat(dir)
			if err != nil || !st.IsDir() {
				return "Error: not a folder: " + dir
			}
			e.status("Looking at every file in " + filepath.Base(dir))
			inv, err := Inventory(dir, a.b("recursive"), a.i("max", 500))
			if err != nil {
				return "Error: " + err.Error()
			}
			return inv.Report()
		})

	register("file_move", "Move or rename files safely, one batch at a time: folders are made as needed, an existing file is NEVER overwritten (a clash gets a \" (2)\" name, or is skipped when it's an identical copy), and the batch is logged so file_undo can put it all back. Use this instead of mv/move/Move-Item for the user's own files.",
		[]prop{p("moves", "array<object>", "The moves: [{\"from\": \"photo.jpg\", \"to\": \"Images/\"}, …]. A \"to\" ending in / (or an existing folder) keeps the file's name"), p("note", "string", "What this batch is, for the log (e.g. \"Tidy Downloads\")")},
		[]string{"moves"}, func(e *Env, a args) string {
			moves, err := moveList(a["moves"])
			if err != nil {
				return "Error: " + err.Error()
			}
			for i := range moves {
				moves[i].From, moves[i].To = expand(e, moves[i].From), toPath(e, moves[i].To)
			}
			// 0.26.3: sorting a folder into its own subfolders (Downloads → Downloads/Images) is not
			// "outside this project", whatever folder the chat was left in.
			within := withinOneFolder(moves)
			for _, m := range moves {
				if !within && (!inside(e.Root, m.From) || !inside(e.Root, m.To)) && !e.wsInside(m.From) {
					if !e.ask("Move files outside this project?", fmt.Sprintf("%d file(s), e.g. %s → %s", len(moves), e.Shown(m.From), e.Shown(m.To))) {
						return "The user did NOT approve moving files there."
					}
					break
				}
			}
			e.status(fmt.Sprintf("Moving %d file(s)", len(moves)))
			return MoveFiles(moves, a.s("note")).Report()
		})

	register("file_trash", "Remove files the safe way: shows the user the whole list once and asks, then sends them to the Trash (Recycle Bin) where they can be restored; logged for file_undo. Use this, never rm/del/Remove-Item, for anything the user might want back: downloads, documents, photos, duplicates, junk.",
		[]prop{p("paths", "array", "Every file or folder to remove, all in this one call (the user is asked once for the whole list)"), p("why", "string", "One line per batch: why these go (e.g. \"exact duplicates and half-finished downloads\")"), p("differs", "string", "Only when keeping some files the inventory gave the same check: how the ones going differ (e.g. \"the user said to keep the bills\")")},
		[]string{"paths"}, func(e *Env, a args) string {
			var paths []string
			if l, ok := a["paths"].([]any); ok {
				for _, x := range l {
					if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
						paths = append(paths, expand(e, s))
					}
				}
			} else if s := a.s("paths"); s != "" {
				paths = append(paths, expand(e, s))
			}
			if len(paths) == 0 {
				return "Error: no paths."
			}
			h, _ := os.UserHomeDir()
			var lines []string
			for _, p := range paths {
				if p == h || p == "/" || filepath.Dir(p) == p || catastrophicPath(p) {
					return "Refused: " + p + " is a drive, the home folder or a system folder."
				}
				size := ""
				if st, err := os.Stat(p); err == nil {
					size = " (" + human(st.Size()) + ")"
				}
				lines = append(lines, "• "+e.Shown(p)+size)
			}
			// 0.26.3: one rule for every file. A file going while others with the same check stay
			// is sent back to be decided as a group, unless the call says how they differ.
			if strings.TrimSpace(a.s("differs")) == "" {
				if odd := sameCheckLeft(paths); odd != "" {
					return odd
				}
			}
			detail := strings.Join(lines, "\n")
			if w := strings.TrimSpace(a.s("why")); w != "" {
				detail = w + "\n" + detail
			}
			// Asks in Auto (Autopilot, which the user chose to run unattended, approves it; it's still reversible).
			if !e.ConfirmIn(trashTitle(len(paths)), detail) {
				return "The user did NOT approve removing these. Leave them where they are."
			}
			e.status(fmt.Sprintf("Moving %d item(s) to the Trash", len(paths)))
			noteTrashAsked(e)
			return TrashFiles(paths, a.s("why")).Report()
		})

	register("file_undo", "Undo a file_move or file_trash batch by its log id (or \"last\"): every file goes back where it was, without overwriting anything.",
		[]prop{p("id", "string", "The batch id from file_move or file_trash, or \"last\"")},
		[]string{"id"}, func(e *Env, a args) string {
			return UndoBatch(a.s("id"))
		})
}

// ---------------- inventory ----------------

// InvFile is one file as file_inventory sees it.
type InvFile struct {
	Rel     string
	Size    int64
	Mod     time.Time
	Kind    string // what the content is (pdf, jpeg, zip, text, unknown…)
	Verdict string // ok | empty | partial | mismatch: … | unreadable
	Hash    string
	CopyOf  string // the name it's a numbered copy of ("" when it isn't one)
}

// Inv is a folder's inventory.
type Inv struct {
	Dir     string
	Files   []InvFile
	Dups    [][]int // indexes of files with identical content, oldest first
	Folders []string
	More    int // files not listed (over max)
}

var copyRe = regexp.MustCompile(`(?i)(\s*\((\d+|copy|final|final \d+|old|new)\))+$|\s*-\s*copy(\s*\(\d+\))?$|\s+copy(\s+\d+)?$|_\d$`)

// copyBase is a numbered copy's original name ("cv (1).pdf" → "cv.pdf").
func copyBase(name string) string {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	b := strings.TrimSpace(copyRe.ReplaceAllString(stem, ""))
	if b == stem || b == "" {
		return ""
	}
	return b + ext
}

var partialExt = map[string]bool{".crdownload": true, ".part": true, ".partial": true, ".download": true, ".opdownload": true, ".tmp": true, ".!ut": true}

// expectKind is what a file's content should be, by its extension.
var expectKind = map[string]string{
	".jpg": "jpeg", ".jpeg": "jpeg", ".png": "png", ".gif": "gif", ".webp": "webp", ".bmp": "bmp", ".ico": "ico",
	".pdf": "pdf", ".zip": "zip", ".docx": "zip", ".xlsx": "zip", ".pptx": "zip", ".odt": "zip", ".ods": "zip", ".epub": "zip", ".jar": "zip", ".apk": "zip",
	".gz": "gzip", ".tgz": "gzip", ".bz2": "bzip2", ".xz": "xz", ".7z": "7z", ".rar": "rar",
	".mp3": "mp3", ".wav": "wav", ".ogg": "ogg", ".flac": "flac", ".mp4": "mp4", ".m4a": "mp4", ".mov": "mp4", ".webm": "webm", ".mkv": "webm", ".avi": "avi",
	".exe": "exe", ".msi": "msi", ".dll": "exe", ".deb": "deb", ".rpm": "rpm", ".appimage": "elf", ".dmg": "dmg",
	".txt": "text", ".md": "text", ".csv": "text", ".json": "text", ".html": "text", ".htm": "text", ".xml": "text", ".svg": "text", ".ics": "text", ".log": "text",
	".doc": "ole", ".xls": "ole", ".ppt": "ole",
}

// sniff names what a file's first bytes are.
func sniff(b []byte) string {
	switch {
	case len(b) == 0:
		return "empty"
	case bytes.HasPrefix(b, []byte("%PDF")):
		return "pdf"
	case bytes.HasPrefix(b, []byte("\xFF\xD8\xFF")):
		return "jpeg"
	case bytes.HasPrefix(b, []byte("\x89PNG")):
		return "png"
	case bytes.HasPrefix(b, []byte("GIF8")):
		return "gif"
	case len(b) > 12 && bytes.HasPrefix(b, []byte("RIFF")) && string(b[8:12]) == "WEBP":
		return "webp"
	case len(b) > 12 && bytes.HasPrefix(b, []byte("RIFF")) && string(b[8:12]) == "WAVE":
		return "wav"
	case len(b) > 12 && bytes.HasPrefix(b, []byte("RIFF")) && string(b[8:12]) == "AVI ":
		return "avi"
	case bytes.HasPrefix(b, []byte("BM")):
		return "bmp"
	case bytes.HasPrefix(b, []byte("\x00\x00\x01\x00")):
		return "ico"
	case bytes.HasPrefix(b, []byte("PK\x03\x04")) || bytes.HasPrefix(b, []byte("PK\x05\x06")):
		return "zip"
	case bytes.HasPrefix(b, []byte("\x1F\x8B")):
		return "gzip"
	case bytes.HasPrefix(b, []byte("BZh")):
		return "bzip2"
	case bytes.HasPrefix(b, []byte("\xFD7zXZ")):
		return "xz"
	case bytes.HasPrefix(b, []byte("7z\xBC\xAF")):
		return "7z"
	case bytes.HasPrefix(b, []byte("Rar!")):
		return "rar"
	case bytes.HasPrefix(b, []byte("ID3")) || (len(b) > 1 && b[0] == 0xFF && b[1]&0xE0 == 0xE0):
		return "mp3"
	case bytes.HasPrefix(b, []byte("OggS")):
		return "ogg"
	case bytes.HasPrefix(b, []byte("fLaC")):
		return "flac"
	case len(b) > 8 && string(b[4:8]) == "ftyp":
		return "mp4"
	case bytes.HasPrefix(b, []byte("\x1A\x45\xDF\xA3")):
		return "webm"
	case bytes.HasPrefix(b, []byte("MZ")):
		return "exe"
	case bytes.HasPrefix(b, []byte("\xD0\xCF\x11\xE0")):
		return "ole" // old Office files and .msi
	case bytes.HasPrefix(b, []byte("!<arch>")):
		return "deb"
	case bytes.HasPrefix(b, []byte("\xED\xAB\xEE\xDB")):
		return "rpm"
	case bytes.HasPrefix(b, []byte("\x7FELF")):
		return "elf"
	}
	if allZero(b) {
		return "zeros"
	}
	ct := http.DetectContentType(b)
	if strings.HasPrefix(ct, "text/") {
		if strings.HasPrefix(ct, "text/html") {
			return "html"
		}
		return "text"
	}
	if looksRandom(b) {
		return "random" // 0.26.3: no format at all; `file` may still call it an "OpenPGP key"
	}
	return "unknown"
}

func allZero(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return true
}

// verdict compares what a file is with what its name says. One rule for every file.
func verdict(name string, size int64, kind string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if partialExt[ext] {
		return "partial (an unfinished download)"
	}
	if size == 0 {
		return "empty (0 bytes)"
	}
	if kind == "zeros" {
		return "broken (all zero bytes)"
	}
	want, known := expectKind[ext]
	switch {
	case !known && ext == "":
		if kind == "random" {
			return "unidentified (no extension; random-looking bytes with no file format)"
		}
		if kind == "unknown" {
			return "unidentified (no extension, content not recognized)"
		}
		return "ok (no extension; content is " + kind + ")"
	case !known:
		return "ok"
	case want == kind, want == "text" && kind == "html", want == "msi" && kind == "ole", want == "dmg" && kind != "empty":
		return "ok"
	case kind == "html" && want != "text":
		return "mismatch (named " + ext + " but it is a web page: often a failed download)"
	case kind == "unknown":
		return "unreadable (named " + ext + " but the content isn't a " + want + " file)"
	case kind == "random":
		return "unreadable (named " + ext + " but the content is random-looking bytes with no file format)"
	}
	return "mismatch (named " + ext + " but the content is " + kind + ")"
}

func hashFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Inventory looks at every file in dir the same way.
func Inventory(dir string, recursive bool, max int) (*Inv, error) {
	if max <= 0 || max > 5000 {
		max = 500
	}
	inv := &Inv{Dir: dir}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p == dir {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		if d.IsDir() {
			if !recursive {
				inv.Folders = append(inv.Folders, filepath.ToSlash(rel))
				return filepath.SkipDir
			}
			if strings.HasPrefix(d.Name(), ".") || skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if len(inv.Files) >= max {
			inv.More++
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		f := InvFile{Rel: filepath.ToSlash(rel), Size: info.Size(), Mod: info.ModTime()}
		head := make([]byte, 512)
		if fh, err := os.Open(p); err == nil {
			n, _ := io.ReadFull(fh, head)
			fh.Close()
			head = head[:n]
		} else {
			head = nil
		}
		f.Kind = sniff(head)
		f.Verdict = verdict(d.Name(), f.Size, f.Kind)
		f.Hash, _ = hashFile(p)
		f.CopyOf = copyBase(d.Name())
		inv.Files = append(inv.Files, f)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(inv.Files, func(i, j int) bool { return inv.Files[i].Rel < inv.Files[j].Rel })
	byHash := map[string][]int{}
	for i, f := range inv.Files {
		if f.Hash != "" && f.Size > 0 {
			byHash[f.Hash] = append(byHash[f.Hash], i)
		}
	}
	for _, g := range byHash {
		if len(g) > 1 {
			sort.Slice(g, func(a, b int) bool { return inv.Files[g[a]].Mod.Before(inv.Files[g[b]].Mod) })
			inv.Dups = append(inv.Dups, g)
		}
	}
	sort.Slice(inv.Dups, func(a, b int) bool { return inv.Files[inv.Dups[a][0]].Rel < inv.Files[inv.Dups[b][0]].Rel })
	rememberInventory(inv)
	return inv, nil
}

func ageDays(t time.Time) int { return int(time.Since(t).Hours() / 24) }

// Report is the inventory as the model reads it.
func (inv *Inv) Report() string {
	var b strings.Builder
	var total int64
	for _, f := range inv.Files {
		total += f.Size
	}
	fmt.Fprintf(&b, "%s: %d files, %s", inv.Dir, len(inv.Files), human(total))
	if len(inv.Folders) > 0 {
		fmt.Fprintf(&b, ", %d subfolders (%s)", len(inv.Folders), strings.Join(firstN(inv.Folders, 12), ", "))
	}
	if inv.More > 0 {
		fmt.Fprintf(&b, ". %d more files not listed (raise max)", inv.More)
	}
	b.WriteString("\n\nfile | size | modified (age) | content | check | sha256 (first 12)\n")
	for _, f := range inv.Files {
		age := ageDays(f.Mod)
		old := ""
		if age > 90 {
			old = ", over 90 days"
		}
		cp := ""
		if f.CopyOf != "" {
			cp = " [name says copy of " + f.CopyOf + "]"
		}
		h := f.Hash
		if len(h) > 12 {
			h = h[:12]
		}
		fmt.Fprintf(&b, "%s | %s | %s (%dd%s) | %s | %s | %s%s\n", f.Rel, human(f.Size), f.Mod.Format("2006-01-02"), age, old, f.Kind, f.Verdict, h, cp)
	}
	if len(inv.Dups) > 0 {
		b.WriteString("\nDUPLICATES (identical content, same SHA-256; oldest first):\n")
		for _, g := range inv.Dups {
			var names []string
			for _, i := range g {
				names = append(names, inv.Files[i].Rel+" ("+inv.Files[i].Mod.Format("2006-01-02 15:04")+")")
			}
			b.WriteString("• " + strings.Join(names, " = ") + "\n")
		}
	} else {
		b.WriteString("\nDUPLICATES: none (no two files have identical content).\n")
	}
	// Copies by name whose content differs are NOT duplicates: say so.
	var diff []string
	idx := map[string]int{}
	for i, f := range inv.Files {
		idx[f.Rel] = i
	}
	for _, f := range inv.Files {
		if f.CopyOf == "" {
			continue
		}
		orig := filepath.ToSlash(filepath.Join(filepath.Dir(f.Rel), f.CopyOf))
		if j, ok := idx[orig]; ok && inv.Files[j].Hash != f.Hash {
			diff = append(diff, f.Rel+" differs from "+orig)
		}
	}
	if len(diff) > 0 {
		b.WriteString("NAMED LIKE COPIES BUT DIFFERENT CONTENT (keep both unless the user says): " + strings.Join(diff, "; ") + "\n")
	}
	// 0.26.3: grouped by check, so "untitled" can't be junk while three files just like it are kept.
	if groups := inv.suspectGroups(); len(groups) > 0 {
		b.WriteString("NEEDS A LOOK, grouped by check (one decision per group: every file in a group is removed, or every one is kept):\n")
		for _, g := range groups {
			fmt.Fprintf(&b, "• %s (%d): %s\n", g.check, len(g.files), strings.Join(g.files, ", "))
		}
		b.WriteString("Call a file only what its content column says. Never name a type the inventory didn't (a `file` guess such as \"OpenPGP key\" or \"data\" on random-looking bytes is not a fact).\n")
	}
	b.WriteString("\nRules: duplicates are only the files listed above with identical SHA-256. Treat every file flagged the same way the same way. Nothing is removed without the user's yes: show the plan, then file_move (never overwrites) and file_trash (asks, goes to the Trash).")
	return b.String()
}

func firstN(s []string, n int) []string {
	if len(s) <= n {
		return s
	}
	return append(append([]string(nil), s[:n]...), fmt.Sprintf("+%d more", len(s)-n))
}

// ---------------- moves, trash and undo ----------------

// Move is one move in a batch.
type Move struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// batch is one logged file_move or file_trash.
type batch struct {
	ID    string    `json:"id"`
	Kind  string    `json:"kind"` // move | trash
	Note  string    `json:"note,omitempty"`
	When  time.Time `json:"when"`
	Done  []Move    `json:"done"`           // what really happened (trash: To is where it went)
	Info  []string  `json:"info,omitempty"` // trash: the .trashinfo files written (Linux)
	Made  []string  `json:"made,omitempty"` // move: folders this batch created, outermost first (0.26.3)
	Undo  bool      `json:"undone,omitempty"`
	extra batchResult
}

type batchResult struct {
	renamed, skipped, failed []string
}

func undoDir() string { return dataDir(filepath.Join("desktop", "undo")) }

func (b *batch) save() {
	data, _ := json.MarshalIndent(b, "", " ")
	_ = os.WriteFile(filepath.Join(undoDir(), b.ID+".json"), data, 0o600)
}

func newBatch(kind, note string) *batch {
	return &batch{ID: time.Now().Format("20060102-150405") + "-" + kind, Kind: kind, Note: note, When: time.Now()}
}

func moveList(v any) ([]Move, error) {
	var out []Move
	switch l := v.(type) {
	case []any:
		for _, x := range l {
			m, ok := x.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("each move is {\"from\": …, \"to\": …}")
			}
			f, _ := m["from"].(string)
			t, _ := m["to"].(string)
			if f == "" || t == "" {
				return nil, fmt.Errorf("each move needs from and to")
			}
			out = append(out, Move{f, t})
		}
	case string:
		if err := json.Unmarshal([]byte(l), &out); err != nil {
			return nil, fmt.Errorf("moves must be a list of {from, to}")
		}
	default:
		return nil, fmt.Errorf("moves must be a list of {from, to}")
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no moves")
	}
	return out, nil
}

// toPath keeps a trailing slash (a folder target) through expand.
func toPath(e *Env, to string) string {
	dirish := strings.HasSuffix(to, "/") || strings.HasSuffix(to, `\`)
	p := expand(e, to)
	if dirish {
		p += string(filepath.Separator)
	}
	return p
}

// freeName is p, or "name (2).ext", "name (3).ext"… whichever doesn't exist yet.
func freeName(p string) string {
	if _, err := os.Lstat(p); os.IsNotExist(err) {
		return p
	}
	ext := filepath.Ext(p)
	stem := strings.TrimSuffix(p, ext)
	for i := 2; ; i++ {
		q := fmt.Sprintf("%s (%d)%s", stem, i, ext)
		if _, err := os.Lstat(q); os.IsNotExist(err) {
			return q
		}
	}
}

// moveNoClobber moves a file or folder without ever replacing something already there.
func moveNoClobber(from, to string) error {
	if _, err := os.Lstat(to); err == nil {
		return os.ErrExist
	}
	if err := os.Rename(from, to); err == nil {
		return nil
	} else if !isCrossDevice(err) {
		return err
	}
	// Another drive: copy, check, then remove the original.
	if err := copyTree(from, to); err != nil {
		_ = os.RemoveAll(to)
		return err
	}
	return os.RemoveAll(from)
}

func isCrossDevice(err error) bool {
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "cross-device") || strings.Contains(s, "different disk") || strings.Contains(s, "not same device")
}

func copyTree(from, to string) error {
	st, err := os.Stat(from)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		src, err := os.Open(from)
		if err != nil {
			return err
		}
		defer src.Close()
		dst, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, st.Mode().Perm())
		if err != nil {
			return err
		}
		if _, err := io.Copy(dst, src); err != nil {
			dst.Close()
			return err
		}
		_ = os.Chtimes(to, time.Now(), st.ModTime())
		return dst.Close()
	}
	if err := os.MkdirAll(to, st.Mode().Perm()); err != nil {
		return err
	}
	ents, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, en := range ents {
		if err := copyTree(filepath.Join(from, en.Name()), filepath.Join(to, en.Name())); err != nil {
			return err
		}
	}
	return nil
}

// MoveFiles runs a batch of moves that never overwrite, and logs it.
func MoveFiles(moves []Move, note string) *batch {
	b := newBatch("move", note)
	for _, m := range moves {
		to := m.To
		if strings.HasSuffix(to, string(filepath.Separator)) || strings.HasSuffix(to, "/") {
			to = filepath.Join(to, filepath.Base(m.From))
		} else if st, err := os.Stat(to); err == nil && st.IsDir() {
			to = filepath.Join(to, filepath.Base(m.From))
		}
		if filepath.Clean(to) == filepath.Clean(m.From) {
			continue
		}
		src, err := os.Lstat(m.From)
		if err != nil {
			b.extra.failed = append(b.extra.failed, m.From+": not found")
			continue
		}
		if dst, err := os.Stat(to); err == nil {
			// A name clash. Identical content: leave the copy where it is and say so.
			if !src.IsDir() && !dst.IsDir() && src.Size() == dst.Size() {
				h1, _ := hashFile(m.From)
				h2, _ := hashFile(to)
				if h1 != "" && h1 == h2 {
					b.extra.skipped = append(b.extra.skipped, m.From+" (identical to "+to+"; left in place)")
					continue
				}
			}
			nto := freeName(to)
			b.extra.renamed = append(b.extra.renamed, filepath.Base(to)+" → "+filepath.Base(nto)+" (a different file already had that name)")
			to = nto
		}
		made := missingDirs(filepath.Dir(to))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			b.extra.failed = append(b.extra.failed, m.From+": "+err.Error())
			continue
		}
		b.Made = append(b.Made, made...)
		if err := moveNoClobber(m.From, to); err != nil {
			b.extra.failed = append(b.extra.failed, m.From+": "+err.Error())
			continue
		}
		b.Done = append(b.Done, Move{m.From, to})
	}
	if len(b.Done) > 0 {
		b.save()
	}
	return b
}

// Report says exactly what the batch did, from what happened (not from the plan).
func (b *batch) Report() string {
	var s strings.Builder
	verb := "Moved"
	if b.Kind == "trash" {
		verb = "Moved to the Trash"
	}
	fmt.Fprintf(&s, "%s: %d", verb, len(b.Done))
	if len(b.Done) > 0 {
		fmt.Fprintf(&s, " (undo id %s)", b.ID)
	}
	s.WriteString("\n")
	byDir := map[string][]string{}
	var dirs []string
	for _, m := range b.Done {
		d := filepath.Dir(m.To)
		if b.Kind == "trash" {
			d = "Trash"
		}
		if _, ok := byDir[d]; !ok {
			dirs = append(dirs, d)
		}
		byDir[d] = append(byDir[d], filepath.Base(m.From))
	}
	for _, d := range dirs {
		fmt.Fprintf(&s, "• %s (%d): %s\n", d, len(byDir[d]), strings.Join(byDir[d], ", "))
	}
	if len(b.extra.renamed) > 0 {
		s.WriteString("Renamed to avoid overwriting: " + strings.Join(b.extra.renamed, "; ") + "\n")
	}
	if len(b.extra.skipped) > 0 {
		s.WriteString("Skipped: " + strings.Join(b.extra.skipped, "; ") + "\n")
	}
	if len(b.extra.failed) > 0 {
		s.WriteString("FAILED (not moved): " + strings.Join(b.extra.failed, "; ") + "\n")
	}
	return strings.TrimRight(s.String(), "\n")
}

// TrashFiles sends paths to the system Trash (Recycle Bin on Windows), or to
// ~/.argus/trash when there is none, and logs the batch.
func TrashFiles(paths []string, why string) *batch {
	b := newBatch("trash", why)
	for _, p := range paths {
		if _, err := os.Lstat(p); err != nil {
			b.extra.failed = append(b.extra.failed, p+": not found")
			continue
		}
		to, info, err := trashOne(p)
		if err != nil {
			b.extra.failed = append(b.extra.failed, p+": "+err.Error())
			continue
		}
		b.Done = append(b.Done, Move{p, to})
		if info != "" {
			b.Info = append(b.Info, info)
		}
	}
	if len(b.Done) > 0 {
		b.save()
	}
	return b
}

// TrashPath sends one file or folder to the Trash exactly as TrashFiles does (logged, so
// file_undo can put it back) and says why when it could not. It never deletes outright.
func TrashPath(p, why string) error {
	b := TrashFiles([]string{p}, why)
	if len(b.Done) == 1 {
		return nil
	}
	if len(b.extra.failed) > 0 {
		return fmt.Errorf("couldn't move it to the Trash: %s", strings.TrimPrefix(b.extra.failed[0], p+": "))
	}
	return fmt.Errorf("couldn't move it to the Trash")
}

// trashOne moves p to the Trash: freedesktop Trash on Linux, ~/.Trash on macOS, the Recycle
// Bin on Windows. Returns where it went and (Linux) its .trashinfo.
func trashOne(p string) (string, string, error) {
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "linux", "freebsd", "openbsd", "netbsd":
		base := os.Getenv("XDG_DATA_HOME")
		if base == "" {
			base = filepath.Join(home, ".local", "share")
		}
		tdir := filepath.Join(base, "Trash")
		files, infos := filepath.Join(tdir, "files"), filepath.Join(tdir, "info")
		if err := os.MkdirAll(files, 0o700); err == nil && os.MkdirAll(infos, 0o700) == nil {
			to := freeName(filepath.Join(files, filepath.Base(p)))
			name := filepath.Base(to)
			info := filepath.Join(infos, name+".trashinfo")
			abs, _ := filepath.Abs(p)
			body := "[Trash Info]\nPath=" + trashEscape(abs) + "\nDeletionDate=" + time.Now().Format("2006-01-02T15:04:05") + "\n"
			if err := os.WriteFile(info, []byte(body), 0o600); err == nil {
				if err := moveNoClobber(p, to); err == nil {
					return to, info, nil
				}
				_ = os.Remove(info)
			}
		}
	case "darwin":
		tdir := filepath.Join(home, ".Trash")
		if st, err := os.Stat(tdir); err == nil && st.IsDir() {
			to := freeName(filepath.Join(tdir, filepath.Base(p)))
			if err := moveNoClobber(p, to); err == nil {
				return to, "", nil
			}
		}
	case "windows":
		// The Recycle Bin, through .NET (no window, no prompt: the user already said yes).
		ps := "Add-Type -AssemblyName Microsoft.VisualBasic; $p = $env:ARGUS_TRASH_PATH; if (Test-Path -LiteralPath $p -PathType Container) { [Microsoft.VisualBasic.FileIO.FileSystem]::DeleteDirectory($p, 'OnlyErrorDialogs', 'SendToRecycleBin') } else { [Microsoft.VisualBasic.FileIO.FileSystem]::DeleteFile($p, 'OnlyErrorDialogs', 'SendToRecycleBin') }"
		c := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", ps)
		c.Env = append(os.Environ(), "ARGUS_TRASH_PATH="+p)
		hidecmd.Hide(c)
		if err := c.Run(); err == nil {
			if _, err := os.Lstat(p); os.IsNotExist(err) {
				return "Recycle Bin", "", nil
			}
		}
	}
	// No system Trash: Argus's own, which file_undo restores from.
	tdir := dataDir(filepath.Join("trash", time.Now().Format("2006-01-02")))
	to := freeName(filepath.Join(tdir, filepath.Base(p)))
	if err := moveNoClobber(p, to); err != nil {
		return "", "", err
	}
	return to, "", nil
}

func trashEscape(p string) string {
	var b strings.Builder
	for _, c := range []byte(p) {
		if c == '/' || c == '-' || c == '_' || c == '.' || c == '~' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// UndoBatch puts a logged batch back, newest move first, never overwriting.
func UndoBatch(id string) string {
	id = strings.TrimSpace(strings.TrimSuffix(id, ".json"))
	if id == "" || id == "last" {
		ents, _ := os.ReadDir(undoDir())
		var names []string
		for _, e := range ents {
			if strings.HasSuffix(e.Name(), ".json") {
				names = append(names, strings.TrimSuffix(e.Name(), ".json"))
			}
		}
		sort.Strings(names)
		for i := len(names) - 1; i >= 0; i-- {
			var b batch
			data, _ := os.ReadFile(filepath.Join(undoDir(), names[i]+".json"))
			if json.Unmarshal(data, &b) == nil && !b.Undo {
				id = names[i]
				break
			}
		}
		if id == "" || id == "last" {
			return "Nothing to undo."
		}
	}
	if strings.ContainsAny(id, `/\`) {
		return "Error: bad id."
	}
	var b batch
	data, err := os.ReadFile(filepath.Join(undoDir(), id+".json"))
	if err != nil || json.Unmarshal(data, &b) != nil {
		return "No batch " + id + "."
	}
	if b.Undo {
		return "Batch " + id + " was already undone."
	}
	var back, failed []string
	for i := len(b.Done) - 1; i >= 0; i-- {
		m := b.Done[i]
		if m.To == "Recycle Bin" {
			failed = append(failed, filepath.Base(m.From)+": restore it from the Recycle Bin")
			continue
		}
		if err := os.MkdirAll(filepath.Dir(m.From), 0o755); err != nil {
			failed = append(failed, m.From+": "+err.Error())
			continue
		}
		dest := m.From
		if _, err := os.Lstat(dest); err == nil {
			dest = freeName(dest)
		}
		if err := moveNoClobber(m.To, dest); err != nil {
			failed = append(failed, m.From+": "+err.Error())
			continue
		}
		back = append(back, filepath.Base(dest))
	}
	for _, info := range b.Info {
		_ = os.Remove(info)
	}
	b.Undo = true
	b.save()
	// Folders the batch made and left empty go too, parents included (0.26.3: undo left an
	// empty Documents/ behind when it removed only Documents/Finance).
	if b.Kind == "move" {
		removeEmptyMade(&b)
	}
	out := fmt.Sprintf("Put back %d item(s) from batch %s.", len(back), id)
	if len(failed) > 0 {
		out += " Not restored: " + strings.Join(failed, "; ")
	}
	return out
}
