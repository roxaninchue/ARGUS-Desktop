package main

// The in-app file viewer (Dec 2026, frontend/dist/viewer.js). Files opened from the Files app or from a file card
// in a reply are shown inside Argus instead of handing every one to the system's app:
//
//	image     png, jpeg, gif, webp, svg, bmp, ico, avif, heic/heif (shown as <img>, so an SVG's scripts never run)
//	video     mp4, m4v, mov, webm, mkv, ogv, avi (the WebView plays what its engine can; the page offers the app otherwise)
//	audio     mp3, m4a, aac, wav, flac, ogg, oga, opus, weba
//	pdf       pdf (drawn by the WebView, with the PDF's text as a fallback)
//	doc       docx, xlsx/xlsm, pptx through internal/dockit (a document as Markdown, a sheet as a grid, slides as cards)
//	markdown  md, markdown        csv: csv, tsv        json: json, geojson, ipynb, webmanifest
//	html      html, htm (source, and a preview in a sandboxed frame with scripts off)
//	text      anything else that is UTF-8 text (code, logs, config), up to viewTextMax
//	archive   zip (and jar, apk, epub, ...), tar, tar.gz/tgz: the entries are listed, nothing is extracted
//	font      ttf, otf, woff, woff2
//	binary    anything else: a hex view of its first bytes
//
// Bytes reach the page only through /argus/view/<key>/<name>, by a random key handed out by ViewerOpen, with byte
// ranges (so video and audio seek) and as an inline resource that never runs: nosniff and a sandboxing CSP. A file
// from a reply card is opened by its card's /argus/file/ link (ViewerOpenReply), so the page still never names a
// path for those.

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/lacksonkapapahue/argus-desktop/internal/dockit"
)

const (
	viewRoute      = "/argus/view/"
	viewTextMax    = 2 << 20   // text shown inline; a longer file shows its first 2 MB
	viewHexBytes   = 4096      // bytes in a binary file's hex view
	viewDocMax     = 100 << 20 // the largest document read into memory
	viewArchiveMax = 5000      // archive entries listed
	viewGridRows   = 2000
	viewGridCols   = 200
	viewKeysMax    = 512 // keys kept; the oldest is dropped past this
)

// ViewerFile is what the viewer needs to show a file.
type ViewerFile struct {
	Kind    string `json:"kind"` // see the list above, or "error" / "folder"
	Name    string `json:"name"`
	Path    string `json:"path,omitempty"` // empty for a reply card's file
	Ext     string `json:"ext"`
	Mime    string `json:"mime,omitempty"`
	Size    int64  `json:"size"`
	ModText string `json:"mod_text,omitempty"`
	URL     string `json:"url,omitempty"`    // /argus/view/<key>/<name>
	Stream  string `json:"stream,omitempty"` // video and audio: the same file over the loopback server (viewer_stream.go)
	Text    string `json:"text,omitempty"`   // text kinds: the file (or its first viewTextMax bytes)
	Trunc   bool   `json:"trunc,omitempty"`
	Hex     string `json:"hex,omitempty"` // binary: the first viewHexBytes bytes, hex encoded
	Error   string `json:"error,omitempty"`
}

var viewExt = map[string]string{
	".png": "image", ".jpg": "image", ".jpeg": "image", ".gif": "image", ".webp": "image", ".svg": "image", ".bmp": "image",
	".ico": "image", ".avif": "image", ".heic": "image", ".heif": "image",
	".mp4": "video", ".m4v": "video", ".mov": "video", ".webm": "video", ".mkv": "video", ".ogv": "video", ".avi": "video",
	".mp3": "audio", ".m4a": "audio", ".aac": "audio", ".wav": "audio", ".flac": "audio", ".ogg": "audio", ".oga": "audio",
	".opus": "audio", ".weba": "audio",
	".pdf":  "pdf",
	".docx": "doc", ".xlsx": "doc", ".xlsm": "doc", ".pptx": "doc",
	".md": "markdown", ".markdown": "markdown",
	".csv": "csv", ".tsv": "csv",
	".json": "json", ".geojson": "json", ".ipynb": "json", ".webmanifest": "json",
	".html": "html", ".htm": "html",
	".zip": "archive", ".jar": "archive", ".apk": "archive", ".epub": "archive", ".whl": "archive", ".tar": "archive",
	".tgz": "archive", ".gz": "archive",
	".ttf": "font", ".otf": "font", ".woff": "font", ".woff2": "font",
}

// viewMime names types the system table may lack (the asset server serves these with their real type).
var viewMime = map[string]string{
	".mkv": "video/x-matroska", ".m4v": "video/mp4", ".mov": "video/quicktime", ".ogv": "video/ogg", ".avi": "video/x-msvideo",
	".m4a": "audio/mp4", ".aac": "audio/aac", ".flac": "audio/flac", ".oga": "audio/ogg", ".ogg": "audio/ogg", ".opus": "audio/ogg",
	".weba": "audio/webm", ".mp3": "audio/mpeg", ".wav": "audio/wav", ".webm": "video/webm", ".mp4": "video/mp4",
	".heic": "image/heic", ".heif": "image/heif", ".avif": "image/avif", ".webp": "image/webp", ".svg": "image/svg+xml",
	".ico": "image/x-icon", ".bmp": "image/bmp", ".pdf": "application/pdf",
	".ttf": "font/ttf", ".otf": "font/otf", ".woff": "font/woff", ".woff2": "font/woff2",
	".md": "text/markdown; charset=utf-8", ".csv": "text/csv; charset=utf-8", ".tsv": "text/tab-separated-values; charset=utf-8",
	".json": "application/json", ".txt": "text/plain; charset=utf-8",
}

func viewMimeOf(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if m, ok := viewMime[ext]; ok {
		return m
	}
	if m := mime.TypeByExtension(ext); m != "" {
		return m
	}
	return "application/octet-stream"
}

// viewKind is how a file is shown, from its name and its first bytes. The bytes win over a wrong extension for the
// formats that carry a signature (a PDF called .txt is a PDF; a .png that is really text is text).
func viewKind(name string, head []byte) string {
	lower := strings.ToLower(name)
	ext := filepath.Ext(lower)
	if strings.HasSuffix(lower, ".tar.gz") {
		ext = ".tgz"
	}
	switch {
	case bytes.HasPrefix(head, []byte("%PDF-")):
		return "pdf"
	case bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n")), bytes.HasPrefix(head, []byte("GIF8")), bytes.HasPrefix(head, []byte{0xFF, 0xD8, 0xFF}):
		if k := viewExt[ext]; k == "image" {
			return k
		}
		return "image"
	}
	k := viewExt[ext]
	switch k {
	case "doc", "archive":
		if ext == ".gz" || ext == ".tgz" {
			if bytes.HasPrefix(head, []byte{0x1f, 0x8b}) {
				return "archive"
			}
			return "binary"
		}
		if ext == ".tar" {
			if len(head) > 262 && string(head[257:262]) == "ustar" {
				return "archive"
			}
			return "binary"
		}
		if bytes.HasPrefix(head, []byte("PK")) {
			return k
		}
		if len(head) == 0 {
			return "text"
		}
		return "binary"
	case "image", "video", "audio", "font", "pdf":
		if len(head) > 0 && viewIsText(head) && ext != ".svg" {
			return "text" // a "picture" that is really text says what's in it instead of a broken image
		}
		return k
	case "markdown", "csv", "json", "html":
		if viewIsText(head) {
			return k
		}
		return "binary"
	}
	if viewIsText(head) {
		return "text"
	}
	return "binary"
}

// viewIsText is whether bytes read as UTF-8 text: no NUL, and valid UTF-8 apart from a rune cut at the end.
func viewIsText(b []byte) bool {
	if bytes.IndexByte(b, 0) >= 0 {
		return false
	}
	for i := 0; i < 3 && len(b) > 0 && !utf8.Valid(b); i++ {
		b = b[:len(b)-1]
	}
	return utf8.Valid(b)
}

var viewKeys = struct {
	sync.Mutex
	m     map[string]string // key → file
	order []string
}{m: map[string]string{}}

func viewRegister(p string) string {
	viewKeys.Lock()
	defer viewKeys.Unlock()
	for k, v := range viewKeys.m {
		if v == p {
			return k
		}
	}
	var b [12]byte
	_, _ = rand.Read(b[:])
	k := hex.EncodeToString(b[:])
	viewKeys.m[k] = p
	viewKeys.order = append(viewKeys.order, k)
	for len(viewKeys.order) > viewKeysMax {
		delete(viewKeys.m, viewKeys.order[0])
		viewKeys.order = viewKeys.order[1:]
	}
	return k
}

func viewFileOf(urlPath string) (string, bool) {
	if !strings.HasPrefix(urlPath, viewRoute) {
		return "", false
	}
	key, _, _ := strings.Cut(strings.TrimPrefix(urlPath, viewRoute), "/")
	if len(key) != 24 {
		return "", false
	}
	viewKeys.Lock()
	defer viewKeys.Unlock()
	p, ok := viewKeys.m[key]
	return p, ok
}

// ViewerOpen describes a file for the viewer and hands out the address its bytes are served at.
func (a *App) ViewerOpen(p string) ViewerFile {
	return viewDescribe(fmExpandPath(p), true)
}

// ViewerOpenReply is ViewerOpen for a file card in a reply, by the card's /argus/file/ link.
func (a *App) ViewerOpenReply(href string) ViewerFile {
	f, ok := replyFileOf(href)
	if !ok {
		return ViewerFile{Kind: "error", Error: "That file is no longer available here (cards last until Argus restarts)."}
	}
	v := viewDescribe(f.Path, false)
	if f.Name != "" {
		v.Name = f.Name
	}
	return v
}

func viewDescribe(full string, showPath bool) ViewerFile {
	v := ViewerFile{Name: filepath.Base(full), Ext: strings.TrimPrefix(strings.ToLower(filepath.Ext(full)), ".")}
	if showPath {
		v.Path = full
	}
	st, err := os.Stat(full)
	if err != nil {
		v.Kind, v.Error = "error", viewErr(err)
		return v
	}
	v.Size, v.ModText = st.Size(), fmModText(st.ModTime())
	if st.IsDir() {
		v.Kind = "folder"
		return v
	}
	if !st.Mode().IsRegular() {
		v.Kind, v.Error = "error", "This isn't a regular file, so it can't be shown."
		return v
	}
	f, err := os.Open(full)
	if err != nil {
		v.Kind, v.Error = "error", viewErr(err)
		return v
	}
	defer f.Close()
	head := make([]byte, 8192)
	n, _ := io.ReadFull(f, head)
	head = head[:n]
	v.Kind = viewKind(v.Name, head)
	v.Mime = viewMimeOf(v.Name)
	v.URL = viewRoute + viewRegister(full) + "/" + url.PathEscape(v.Name)
	switch v.Kind {
	case "text", "markdown", "csv", "json", "html":
		buf := head
		if int64(n) < st.Size() {
			if _, err := f.Seek(0, io.SeekStart); err == nil {
				b, _ := io.ReadAll(io.LimitReader(f, viewTextMax))
				buf = b
			}
		}
		v.Trunc = st.Size() > int64(len(buf))
		if v.Trunc { // never end on half a character
			for len(buf) > 0 && !utf8.Valid(buf) {
				buf = buf[:len(buf)-1]
			}
		}
		v.Text = strings.TrimPrefix(string(buf), "\uFEFF")
	case "video", "audio":
		v.Stream = viewStreamURL(v.URL)
	case "binary":
		v.Hex = hex.EncodeToString(head[:min(len(head), viewHexBytes)])
	}
	return v
}

func viewErr(err error) string {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "This file isn't there any more."
	case errors.Is(err, os.ErrPermission):
		return "Argus isn't allowed to read this file."
	}
	return err.Error()
}

// ViewerDocData is a document the viewer draws: Word as Markdown, a workbook sheet as a grid, a deck as slides, and
// a PDF's text (the fallback when the WebView can't draw the PDF).
type ViewerDocData struct {
	Kind      string         `json:"kind"` // docx | xlsx | pptx | pdf
	Markdown  string         `json:"markdown,omitempty"`
	Sheets    []string       `json:"sheets,omitempty"`
	Sheet     string         `json:"sheet,omitempty"`
	Rows      [][]string     `json:"rows,omitempty"`
	Cols      int            `json:"cols,omitempty"`
	TotalRows int            `json:"total_rows,omitempty"`
	TotalCols int            `json:"total_cols,omitempty"`
	Slides    []dockit.Slide `json:"slides,omitempty"`
	Pages     int            `json:"pages,omitempty"`
	Text      string         `json:"text,omitempty"`
	Error     string         `json:"error,omitempty"`
}

// ViewerDoc reads a document for the viewer by the address ViewerOpen gave (part: a workbook's sheet).
func (a *App) ViewerDoc(viewURL, part string) ViewerDocData {
	full, ok := viewFileOf(viewURL)
	if !ok {
		return ViewerDocData{Error: "Open the file again; the viewer lost track of it."}
	}
	return viewDoc(full, part)
}

func viewDoc(full, part string) ViewerDocData {
	k := dockit.KindOf(full)
	out := ViewerDocData{Kind: string(k)}
	if k == "" || k == dockit.MD {
		out.Error = "This isn't a document the viewer reads."
		return out
	}
	st, err := os.Stat(full)
	if err != nil {
		out.Error = viewErr(err)
		return out
	}
	if st.Size() > viewDocMax {
		out.Error = fmt.Sprintf("This document is %s, too big to show here.", humanSize(st.Size()))
		return out
	}
	data, err := os.ReadFile(full)
	if err != nil {
		out.Error = viewErr(err)
		return out
	}
	switch k {
	case dockit.XLSX:
		g, err := dockit.XLSXGrid(data, part, viewGridRows, viewGridCols)
		if err != nil {
			out.Error = err.Error()
			return out
		}
		out.Sheets, out.Sheet, out.Rows, out.Cols, out.TotalRows, out.TotalCols = g.Sheets, g.Sheet, g.Rows, g.Cols, g.TotalRows, g.TotalCols
	case dockit.PPTX:
		s, err := dockit.PPTXSlides(data)
		if err != nil {
			out.Error = err.Error()
			return out
		}
		out.Slides, out.Pages = s, len(s)
	case dockit.DOCX:
		d, err := dockit.Read(full, data, dockit.ReadOptions{})
		if err != nil {
			out.Error = err.Error()
			return out
		}
		out.Markdown = d.Text
	case dockit.PDF:
		d, err := dockit.Read(full, data, dockit.ReadOptions{})
		if d != nil {
			out.Text, out.Pages = d.Text, d.Pages
		}
		if err != nil {
			if errors.Is(err, dockit.ErrNoText) {
				out.Error = "This PDF has no text to show (it may be scanned pages)."
			} else {
				out.Error = err.Error()
			}
		}
	}
	return out
}

// ViewerEntry is one entry of an archive.
type ViewerEntry struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Dir  bool   `json:"dir,omitempty"`
	Mod  string `json:"mod,omitempty"`
}

// ViewerArchiveData lists an archive's entries (nothing is extracted).
type ViewerArchiveData struct {
	Format  string        `json:"format"` // zip | tar | tar.gz | gzip
	Entries []ViewerEntry `json:"entries"`
	Total   int           `json:"total"`
	Size    int64         `json:"size"` // uncompressed bytes of every entry
	More    bool          `json:"more,omitempty"`
	Error   string        `json:"error,omitempty"`
}

// ViewerArchive lists an archive by the address ViewerOpen gave.
func (a *App) ViewerArchive(viewURL string) ViewerArchiveData {
	full, ok := viewFileOf(viewURL)
	if !ok {
		return ViewerArchiveData{Error: "Open the file again; the viewer lost track of it."}
	}
	return viewArchive(full)
}

func viewArchive(full string) ViewerArchiveData {
	out := ViewerArchiveData{Entries: []ViewerEntry{}}
	f, err := os.Open(full)
	if err != nil {
		out.Error = viewErr(err)
		return out
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	head = head[:n]
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		out.Error = err.Error()
		return out
	}
	add := func(e ViewerEntry) {
		out.Total++
		out.Size += e.Size
		if len(out.Entries) < viewArchiveMax {
			out.Entries = append(out.Entries, e)
		} else {
			out.More = true
		}
	}
	mod := func(t time.Time) string {
		if t.IsZero() || t.Year() < 1981 {
			return ""
		}
		return t.Format("02 Jan 2006 15:04")
	}
	switch {
	case bytes.HasPrefix(head, []byte("PK")):
		out.Format = "zip"
		st, _ := f.Stat()
		zr, err := zip.NewReader(f, st.Size())
		if err != nil {
			out.Error = "The zip can't be read: " + err.Error()
			return out
		}
		for _, z := range zr.File {
			add(ViewerEntry{Name: z.Name, Size: int64(z.UncompressedSize64), Dir: z.FileInfo().IsDir(), Mod: mod(z.Modified)})
		}
	case bytes.HasPrefix(head, []byte{0x1f, 0x8b}):
		gz, err := gzip.NewReader(f)
		if err != nil {
			out.Error = "The archive can't be read: " + err.Error()
			return out
		}
		defer gz.Close()
		br := &peekReader{r: gz}
		peek := br.peek(512)
		if len(peek) > 262 && string(peek[257:262]) == "ustar" {
			out.Format = "tar.gz"
			viewTar(br, add, mod, &out)
			return out
		}
		out.Format = "gzip"
		name := gz.Name
		if name == "" {
			name = strings.TrimSuffix(filepath.Base(full), filepath.Ext(full))
		}
		sz, _ := io.Copy(io.Discard, io.LimitReader(br, 1<<34))
		add(ViewerEntry{Name: name, Size: sz, Mod: mod(gz.ModTime)})
	case len(head) > 262 && string(head[257:262]) == "ustar":
		out.Format = "tar"
		viewTar(f, add, mod, &out)
	default:
		out.Error = "This archive format isn't one the viewer lists (zip, tar, tar.gz)."
	}
	return out
}

func viewTar(r io.Reader, add func(ViewerEntry), mod func(time.Time) string, out *ViewerArchiveData) {
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return
		}
		if err != nil {
			if out.Total == 0 {
				out.Error = "The archive can't be read: " + err.Error()
			} else {
				out.Error = "The archive ends early; the entries before that are listed."
			}
			return
		}
		add(ViewerEntry{Name: h.Name, Size: h.Size, Dir: h.Typeflag == tar.TypeDir, Mod: mod(h.ModTime)})
	}
}

// peekReader lets the first bytes of a stream be looked at and then read again.
type peekReader struct {
	r   io.Reader
	buf []byte
}

func (p *peekReader) peek(n int) []byte {
	b := make([]byte, n)
	m, _ := io.ReadFull(p.r, b)
	p.buf = append(p.buf, b[:m]...)
	return p.buf
}

func (p *peekReader) Read(b []byte) (int, error) {
	if len(p.buf) > 0 {
		n := copy(b, p.buf)
		p.buf = p.buf[n:]
		return n, nil
	}
	return p.r.Read(b)
}

// viewHandler serves registered files inline with byte ranges, as resources that never run, and hands everything
// else to next.
func viewHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, viewRoute) {
			next.ServeHTTP(w, r)
			return
		}
		viewServe(w, r)
	})
}

// viewServe answers one /argus/view/<key>/<name> request, on the asset server or on the loopback server
// (viewer_stream.go).
func viewServe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	full, ok := viewFileOf(r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(full)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	name := filepath.Base(full)
	w.Header().Set("Content-Type", viewMimeOf(name))
	w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self' data:; media-src 'self'; style-src 'unsafe-inline'; sandbox")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, path.Base(name), st.ModTime(), f)
}
