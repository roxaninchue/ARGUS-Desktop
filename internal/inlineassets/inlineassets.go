// Package inlineassets serves the app's index.html with its local scripts and stylesheets written into the page.
//
// perf (Dec 2026): index.html pulled in 83 scripts and 55 stylesheets, about 150 requests before the first paint.
// In the desktop webview every one of those goes through the host (WebView2 asks the app for each file on its UI
// thread), so the count, not the bytes, was what made startup slow: measured in Chromium over a host that answers
// one request at a time, the page was ready in 248 ms inlined against 472 ms as shipped with no added delay, and
// 271 ms against 1005 ms at 5 ms per request.
//
// Each file keeps its own <script> or <style> element, in the same place and order, so nothing about how the
// page runs changes: every script is still a separate classic script (its top-level const/let/function stay
// global, and one that throws does not stop the rest), and every stylesheet keeps its place in the cascade.
// A "//# sourceURL=" line keeps file names in stack traces and dev tools.
//
// The source files on disk are untouched; tests and tools that read frontend/dist/index.html see the page as
// written. Only tags in the plain form `<script src="x.js"></script>` and `<link rel="stylesheet" href="x.css">`
// are inlined; anything else, and any file that cannot be inlined safely, is left as a normal request.
// ARGUS_INLINE_ASSETS=0 turns it off.
package inlineassets

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
	"time"
)

// Stats says what Wrap did, for the startup log and tests.
type Stats struct {
	Scripts, Styles int // inlined
	Kept            int // local tags left as requests (missing file, unsafe content)
	Before, After   int // index.html size in bytes
}

var (
	scriptTag = regexp.MustCompile(`<script src="([^"]+)"></script>`)
	styleTag  = regexp.MustCompile(`<link rel="stylesheet" href="([^"]+)">`)
)

// Inline returns index.html with the local scripts and stylesheets it names written in. fsys is the folder
// index.html is in.
func Inline(fsys fs.FS, html []byte) ([]byte, Stats) {
	st := Stats{Before: len(html)}
	out := scriptTag.ReplaceAllFunc(html, func(tag []byte) []byte {
		name := string(scriptTag.FindSubmatch(tag)[1])
		src, ok := read(fsys, name)
		if !ok || !safeScript(src) {
			if ok || local(name) {
				st.Kept++
			}
			return tag
		}
		st.Scripts++
		var b bytes.Buffer
		b.WriteString("<script>")
		b.Write(escapeEnd(src, "</script"))
		b.WriteString("\n//# sourceURL=" + name + "\n</script>")
		return b.Bytes()
	})
	out = styleTag.ReplaceAllFunc(out, func(tag []byte) []byte {
		name := string(styleTag.FindSubmatch(tag)[1])
		css, ok := read(fsys, name)
		if !ok || !safeStyle(name, css) {
			if ok || local(name) {
				st.Kept++
			}
			return tag
		}
		st.Styles++
		var b bytes.Buffer
		b.WriteString("<style>/* " + name + " */\n")
		b.Write(css)
		b.WriteString("\n</style>")
		return b.Bytes()
	})
	st.After = len(out)
	return out, st
}

// local is a path inside the app (not a URL, not absolute).
func local(name string) bool {
	return name != "" && !strings.Contains(name, ":") && !strings.HasPrefix(name, "/") && !strings.Contains(name, "..")
}

func read(fsys fs.FS, name string) ([]byte, bool) {
	if !local(name) {
		return nil, false
	}
	clean := path.Clean(name)
	b, err := fs.ReadFile(fsys, clean)
	return b, err == nil
}

// safeScript: "<!--" inside an inline script can switch the HTML parser into its double-escaped state and swallow
// the rest of the page, so such a file stays a request. "</script" is escaped (escapeEnd).
func safeScript(src []byte) bool { return !bytes.Contains(src, []byte("<!--")) }

// safeStyle: "</style" would end the element early. A stylesheet below the page's folder may hold url()s or
// @imports relative to its own folder, which would point elsewhere once inlined, so those stay requests.
func safeStyle(name string, css []byte) bool {
	low := bytes.ToLower(css)
	if bytes.Contains(low, []byte("</style")) {
		return false
	}
	if strings.Contains(path.Clean(name), "/") && (bytes.Contains(low, []byte("url(")) || bytes.Contains(low, []byte("@import"))) {
		return false
	}
	return true
}

// escapeEnd turns "</script" (any case) into "<\/script", which is the same text in every place JavaScript can
// hold it (a string, a template, a regular expression, a comment) and never ends the element.
func escapeEnd(src []byte, end string) []byte {
	low := bytes.ToLower(src)
	if !bytes.Contains(low, []byte(end)) {
		return src
	}
	var b bytes.Buffer
	for {
		i := bytes.Index(low, []byte(end))
		if i < 0 {
			b.Write(src)
			return b.Bytes()
		}
		b.Write(src[:i])
		b.WriteString(`<\/`)
		src, low = src[i+2:], low[i+2:]
	}
}

// Wrap returns fsys with index.html (at its root) served inlined. Every other file is fsys's own. On any error,
// or with ARGUS_INLINE_ASSETS=0, it returns fsys unchanged.
func Wrap(fsys fs.FS) (fs.FS, Stats) {
	if os.Getenv("ARGUS_INLINE_ASSETS") == "0" {
		return fsys, Stats{}
	}
	html, err := fs.ReadFile(fsys, "index.html")
	if err != nil {
		return fsys, Stats{}
	}
	out, st := Inline(fsys, html)
	if st.Scripts+st.Styles == 0 {
		return fsys, st
	}
	mod := time.Time{}
	if fi, err := fs.Stat(fsys, "index.html"); err == nil {
		mod = fi.ModTime()
	}
	return &inlined{FS: fsys, index: out, mod: mod}, st
}

type inlined struct {
	fs.FS
	index []byte
	mod   time.Time
}

func (f *inlined) Open(name string) (fs.File, error) {
	if name == "index.html" {
		return &memFile{Reader: bytes.NewReader(f.index), info: memInfo{size: int64(len(f.index)), mod: f.mod}}, nil
	}
	return f.FS.Open(name)
}

// ReadFile and Stat keep fs.ReadFile / fs.Stat on index.html consistent with Open.
func (f *inlined) ReadFile(name string) ([]byte, error) {
	if name == "index.html" {
		return append([]byte(nil), f.index...), nil
	}
	return fs.ReadFile(f.FS, name)
}

func (f *inlined) Stat(name string) (fs.FileInfo, error) {
	if name == "index.html" {
		return memInfo{size: int64(len(f.index)), mod: f.mod}, nil
	}
	return fs.Stat(f.FS, name)
}

func (f *inlined) ReadDir(name string) ([]fs.DirEntry, error) {
	es, err := fs.ReadDir(f.FS, name)
	if err != nil || (name != "." && name != "") {
		return es, err
	}
	for i, e := range es {
		if e.Name() == "index.html" {
			es[i] = fs.FileInfoToDirEntry(memInfo{size: int64(len(f.index)), mod: f.mod})
		}
	}
	return es, nil
}

type memFile struct {
	*bytes.Reader
	info memInfo
}

func (m *memFile) Stat() (fs.FileInfo, error) { return m.info, nil }
func (m *memFile) Close() error               { return nil }

var _ io.ReadSeeker = (*memFile)(nil)

type memInfo struct {
	size int64
	mod  time.Time
}

func (i memInfo) Name() string       { return "index.html" }
func (i memInfo) Size() int64        { return i.size }
func (i memInfo) Mode() fs.FileMode  { return 0o444 }
func (i memInfo) ModTime() time.Time { return i.mod }
func (i memInfo) IsDir() bool        { return false }
func (i memInfo) Sys() any           { return nil }
