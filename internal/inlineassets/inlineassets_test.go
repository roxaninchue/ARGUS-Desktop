package inlineassets

import (
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	wailsassets "github.com/wailsapp/wails/v2/pkg/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

func page(body string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(body)} }

func TestInlineKeepsOrderAndPlace(t *testing.T) {
	fsys := fstest.MapFS{
		"index.html": page(`<head><link rel="stylesheet" href="a.css"><link rel="stylesheet" href="b.css"></head>` +
			`<body><div id=x></div><script src="one.js"></script><p>between</p><script src="two.js"></script></body>`),
		"a.css":  page(`.a{color:red}`),
		"b.css":  page(`.b{color:blue}`),
		"one.js": page(`const ONE = 1;`),
		"two.js": page(`const TWO = ONE + 1;`),
	}
	out, st := Inline(fsys, fsys["index.html"].Data)
	s := string(out)
	want := `<head><style>/* a.css */
.a{color:red}
</style><style>/* b.css */
.b{color:blue}
</style></head><body><div id=x></div><script>const ONE = 1;
//# sourceURL=one.js
</script><p>between</p><script>const TWO = ONE + 1;
//# sourceURL=two.js
</script></body>`
	if s != want {
		t.Fatalf("got\n%s\nwant\n%s", s, want)
	}
	if st.Scripts != 2 || st.Styles != 2 || st.Kept != 0 {
		t.Fatalf("stats %+v", st)
	}
}

func TestInlineEscapesAndLeavesUnsafeAlone(t *testing.T) {
	fsys := fstest.MapFS{
		"end.js":         page(`const s = "</script><b>"; const r = /<\/SCRIPT/i; // </Script`),
		"comment.js":     page(`const c = "<!--";`),
		"vendor/x/x.css": page(`.i{background:url(img.png)}`),
		"vendor/x/y.css": page(`.y{color:red}`),
		"bad.css":        page(`.q::after{content:"</style>"}`),
		"mod.js":         page(`export const m = 1;`),
	}
	html := `<script src="end.js"></script><script src="comment.js"></script>` +
		`<link rel="stylesheet" href="vendor/x/x.css"><link rel="stylesheet" href="vendor/x/y.css"><link rel="stylesheet" href="bad.css">` +
		`<script src="missing.js"></script><script src="https://cdn.example/x.js"></script><script type="module" src="mod.js"></script>` +
		`<script src="../up.js"></script>`
	out, st := Inline(fsys, []byte(html))
	s := string(out)
	if strings.Count(strings.ToLower(s), "</script") != strings.Count(strings.ToLower(html), "</script") {
		t.Fatalf("an escaped </script survived inside a script:\n%s", s)
	}
	if !strings.Contains(s, `const s = "<\/script><b>"; const r = /<\/SCRIPT/i; // <\/Script`) {
		t.Fatalf("end.js not escaped as expected:\n%s", s)
	}
	for _, kept := range []string{`<script src="comment.js"></script>`, `<link rel="stylesheet" href="vendor/x/x.css">`,
		`<link rel="stylesheet" href="bad.css">`, `<script src="missing.js"></script>`, `<script src="https://cdn.example/x.js"></script>`,
		`<script type="module" src="mod.js"></script>`, `<script src="../up.js"></script>`} {
		if !strings.Contains(s, kept) {
			t.Errorf("should stay a request: %s", kept)
		}
	}
	if !strings.Contains(s, "<style>/* vendor/x/y.css */\n.y{color:red}\n</style>") {
		t.Errorf("a stylesheet in a folder with no url() should be inlined:\n%s", s)
	}
	if st.Scripts != 1 || st.Styles != 1 || st.Kept != 4 {
		t.Errorf("stats %+v (want 1 script, 1 style, 4 kept: comment.js, x.css, bad.css, missing.js; ../up.js and the URL are not local)", st)
	}
}

func TestWrapServesInlinedIndexOnly(t *testing.T) {
	fsys := fstest.MapFS{
		"index.html": page(`<script src="a.js"></script>`),
		"a.js":       page(`var A=1;`),
		"logo.svg":   page(`<svg/>`),
	}
	w, st := Wrap(fsys)
	if st.Scripts != 1 {
		t.Fatalf("stats %+v", st)
	}
	b, err := fs.ReadFile(w, "index.html")
	if err != nil || !strings.Contains(string(b), "var A=1;") {
		t.Fatalf("index.html not inlined: %q %v", b, err)
	}
	f, _ := w.Open("index.html")
	fi, _ := f.Stat()
	all, _ := io.ReadAll(f)
	if fi.Size() != int64(len(all)) || fi.Name() != "index.html" || fi.IsDir() {
		t.Fatalf("stat %v/%d does not match content %d", fi.Name(), fi.Size(), len(all))
	}
	if _, ok := f.(io.ReadSeeker); !ok {
		t.Fatal("index.html must be seekable for http.ServeContent")
	}
	if b, _ := fs.ReadFile(w, "logo.svg"); string(b) != "<svg/>" {
		t.Fatalf("other files must pass through: %q", b)
	}
	if b, _ := fs.ReadFile(w, "a.js"); string(b) != "var A=1;" {
		t.Fatalf("the script itself must still be served: %q", b)
	}

	t.Setenv("ARGUS_INLINE_ASSETS", "0")
	if w2, _ := Wrap(fsys); w2 == nil || func() bool { b, _ := fs.ReadFile(w2, "index.html"); return strings.Contains(string(b), "var A") }() {
		t.Fatal("ARGUS_INLINE_ASSETS=0 must serve index.html as written")
	}
}

// The real page: every local script and stylesheet is inlined, in the order index.html names them, with each
// file's exact content, and nothing else in the page changes.
func TestRealIndex(t *testing.T) {
	dist := filepath.Join("..", "..", "frontend", "dist")
	if _, err := os.Stat(filepath.Join(dist, "index.html")); err != nil {
		t.Skip("no frontend/dist")
	}
	fsys := os.DirFS(dist)
	src, _ := fs.ReadFile(fsys, "index.html")
	out, st := Inline(fsys, src)

	scripts := scriptTag.FindAllSubmatch(src, -1)
	styles := styleTag.FindAllSubmatch(src, -1)
	if st.Scripts != len(scripts) || st.Styles != len(styles) || st.Kept != 0 {
		t.Fatalf("stats %+v; index.html names %d scripts and %d stylesheets", st, len(scripts), len(styles))
	}
	if len(scriptTag.FindAll(out, -1))+len(styleTag.FindAll(out, -1)) != 0 {
		t.Fatal("a local script or stylesheet tag is still a request")
	}
	// Same order, each file whole.
	marks := regexp.MustCompile(`//# sourceURL=(\S+)\n</script>`).FindAllSubmatch(out, -1)
	if len(marks) != len(scripts) {
		t.Fatalf("%d inlined scripts, want %d", len(marks), len(scripts))
	}
	for i, m := range marks {
		name := string(scripts[i][1])
		if string(m[1]) != name {
			t.Fatalf("script %d is %s, want %s: order changed", i, m[1], name)
		}
		body, _ := fs.ReadFile(fsys, name)
		if !strings.Contains(string(out), "<script>"+string(escapeEnd(body, "</script"))+"\n//# sourceURL="+name+"\n</script>") {
			t.Fatalf("%s is not inlined whole", name)
		}
	}
	cssMarks := regexp.MustCompile(`<style>/\* (\S+) \*/\n`).FindAllSubmatch(out, -1)
	for i, m := range cssMarks {
		if string(m[1]) != string(styles[i][1]) {
			t.Fatalf("stylesheet %d is %s, want %s: cascade order changed", i, m[1], styles[i][1])
		}
	}
	// Undo the inlining: the page must be exactly what was written.
	back := regexp.MustCompile(`(?s)<script>.*?\n//# sourceURL=(\S+)\n</script>`).ReplaceAll(out, []byte(`<script src="$1"></script>`))
	back = regexp.MustCompile(`(?s)<style>/\* (\S+) \*/\n.*?\n</style>`).ReplaceAll(back, []byte(`<link rel="stylesheet" href="$1">`))
	if string(back) != string(src) {
		t.Fatal("inlining changed something besides the script and stylesheet tags")
	}
	if p := os.Getenv("ARGUS_INLINE_DUMP"); p != "" { // ci/inline_check.py loads this in a browser
		if err := os.WriteFile(p, out, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("inlined %d scripts and %d stylesheets; index.html %d -> %d bytes", st.Scripts, st.Styles, st.Before, st.After)
}

// Through Wails's own asset handler: "/" and "/index.html" come back inlined, with Wails's runtime still injected,
// and the original files are still served for anything that asks for them.
func TestWailsAssetHandler(t *testing.T) {
	fsys := fstest.MapFS{
		"index.html": page(`<!doctype html><html><head><link rel="stylesheet" href="s.css"></head><body><script src="a.js"></script></body></html>`),
		"a.js":       page(`var A=1;`),
		"s.css":      page(`body{margin:0}`),
	}
	w, _ := Wrap(fsys)
	h, err := wailsassets.NewAssetServer("{}", assetserver.Options{Assets: w}, false, nil, rt{})
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"/", "/index.html"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, u, nil))
		body := rec.Body.String()
		if rec.Code != 200 || !strings.Contains(body, "var A=1;") || !strings.Contains(body, "body{margin:0}") || strings.Contains(body, `src="a.js"`) {
			t.Fatalf("%s: %d\n%s", u, rec.Code, body)
		}
		if !strings.Contains(body, "/wails/runtime.js") || !strings.Contains(body, "/wails/ipc.js") {
			t.Fatalf("%s: Wails no longer injects its runtime:\n%s", u, body)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/a.js", nil))
	if rec.Body.String() != "var A=1;" {
		t.Fatalf("a.js: %q", rec.Body.String())
	}
}

type rt struct{}

func (rt) DesktopIPC() []byte       { return []byte("ipc") }
func (rt) WebsocketIPC() []byte     { return []byte("ws") }
func (rt) RuntimeDesktopJS() []byte { return []byte("rt") }
