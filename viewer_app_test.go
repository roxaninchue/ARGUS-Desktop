package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/dockit"
)

func TestViewKind(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	zipHead := []byte("PK\x03\x04\x14\x00\x00\x00")
	ustar := make([]byte, 600)
	copy(ustar[257:], "ustar")
	cases := []struct {
		name string
		head []byte
		want string
	}{
		{"a.png", png, "image"},
		{"a.PNG", png, "image"},
		{"photo.txt", png, "image"},              // the bytes win
		{"a.pdf", []byte("%PDF-1.7\n"), "pdf"},   //
		{"notes.txt", []byte("%PDF-1.4"), "pdf"}, // a PDF with the wrong name
		{"a.jpg", []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10}, "image"},
		{"a.svg", []byte("<svg xmlns='http://www.w3.org/2000/svg'/>"), "image"},
		{"fake.png", []byte("hello, I am text"), "text"},
		{"a.mp4", []byte("\x00\x00\x00\x18ftypmp42"), "video"},
		{"a.mkv", []byte{0x1A, 0x45, 0xDF, 0xA3, 0}, "video"},
		{"a.mp3", []byte("ID3\x04\x00\x00\x00"), "audio"},
		{"a.flac", []byte("fLaC\x00\x00\x00\x22"), "audio"},
		{"a.docx", zipHead, "doc"},
		{"a.xlsx", zipHead, "doc"},
		{"a.pptx", zipHead, "doc"},
		{"old.docx", []byte{0xD0, 0xCF, 0x11, 0xE0, 0}, "binary"},
		{"a.zip", zipHead, "archive"},
		{"a.epub", zipHead, "archive"},
		{"a.zip", []byte("not a zip\x00"), "binary"},
		{"a.tar", ustar, "archive"},
		{"a.tar.gz", []byte{0x1f, 0x8b, 8, 0}, "archive"},
		{"a.tgz", []byte{0x1f, 0x8b, 8, 0}, "archive"},
		{"a.tgz", []byte("nope"), "binary"},
		{"README.md", []byte("# Hi\n"), "markdown"},
		{"data.csv", []byte("a,b\n1,2\n"), "csv"},
		{"data.tsv", []byte("a\tb\n"), "csv"},
		{"x.json", []byte(`{"a":1}`), "json"},
		{"x.ipynb", []byte(`{"cells":[]}`), "json"},
		{"x.json", []byte("\x00\x01"), "binary"},
		{"index.html", []byte("<!doctype html>"), "html"},
		{"main.go", []byte("package main\n"), "text"},
		{"Makefile", []byte("all:\n\tgo build\n"), "text"},
		{"empty.txt", nil, "text"},
		{"empty.docx", nil, "text"},
		{"a.woff2", []byte("wOF2\x00\x01"), "font"},
		{"a.ttf", []byte{0, 1, 0, 0, 0}, "font"},
		{"blob.bin", []byte{0, 1, 2, 3}, "binary"},
		{"utf8.txt", []byte("caf\xc3\xa9 \xe2\x82"), "text"}, // a rune cut at the end of the head is still text
		{"latin1.txt", []byte("caf\xe9 au lait"), "binary"},
	}
	for _, c := range cases {
		if got := viewKind(c.name, c.head); got != c.want {
			t.Errorf("viewKind(%q) = %q, want %q", c.name, got, c.want)
		}
	}
}

func viewWrite(t *testing.T, dir, name string, b []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestViewerOpenAndServe(t *testing.T) {
	dir := t.TempDir()
	a := &App{}
	big := bytes.Repeat([]byte("0123456789"), viewTextMax/10+50)
	big = append(big[:viewTextMax-1], []byte("é tail")...) // "é" straddles the cut
	files := map[string][]byte{
		"code.go": []byte("\uFEFFpackage main\n"), "big.log": big, "blob.bin": bytes.Repeat([]byte{0, 0xff}, 3000),
		"song.mp3": append([]byte("ID3\x04\x00"), bytes.Repeat([]byte{1, 0}, 5000)...), "t <b>x &amp; y.txt": []byte("hi"),
	}
	odd := "t <b>x &amp; y.txt"
	if runtime.GOOS == "windows" {
		odd = "t x &amp; y.txt" // Windows refuses < and > in a file name
		delete(files, "t <b>x &amp; y.txt")
		files[odd] = []byte("hi")
	}
	for n, b := range files {
		viewWrite(t, dir, n, b)
	}

	v := a.ViewerOpen(filepath.Join(dir, "code.go"))
	if v.Kind != "text" || v.Text != "package main\n" || v.Ext != "go" || v.Size != int64(len(files["code.go"])) || v.Path != filepath.Join(dir, "code.go") || v.Trunc {
		t.Fatalf("text: %+v", v)
	}
	if !strings.HasPrefix(v.URL, viewRoute) || !strings.HasSuffix(v.URL, "/code.go") {
		t.Fatalf("url %q", v.URL)
	}
	if again := a.ViewerOpen(filepath.Join(dir, "code.go")); again.URL != v.URL {
		t.Fatalf("the same file should keep its key: %q vs %q", again.URL, v.URL)
	}

	b := a.ViewerOpen(filepath.Join(dir, "big.log"))
	if !b.Trunc || len(b.Text) >= viewTextMax || !strings.HasPrefix(b.Text, "0123") || !viewUTF8(b.Text) {
		t.Fatalf("big: trunc=%v len=%d", b.Trunc, len(b.Text))
	}

	bin := a.ViewerOpen(filepath.Join(dir, "blob.bin"))
	raw, _ := hex.DecodeString(bin.Hex)
	if bin.Kind != "binary" || len(raw) != viewHexBytes || raw[1] != 0xff || bin.Text != "" {
		t.Fatalf("binary: kind %s, %d hex bytes", bin.Kind, len(raw))
	}

	if v := a.ViewerOpen(dir); v.Kind != "folder" || v.URL != "" {
		t.Fatalf("folder: %+v", v)
	}
	if v := a.ViewerOpen(filepath.Join(dir, "gone.txt")); v.Kind != "error" || !strings.Contains(v.Error, "isn't there") || v.URL != "" {
		t.Fatalf("missing: %+v", v)
	}

	h := viewHandler(http.NotFoundHandler())
	song := a.ViewerOpen(filepath.Join(dir, "song.mp3"))
	if song.Kind != "audio" || song.Mime != "audio/mpeg" || song.Text != "" {
		t.Fatalf("song: %+v", song)
	}
	// A byte range, as a <audio>/<video> seek asks.
	req := httptest.NewRequest("GET", song.URL, nil)
	req.Header.Set("Range", "bytes=0-9")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusPartialContent || rr.Body.Len() != 10 || !strings.HasPrefix(rr.Body.String(), "ID3") {
		t.Fatalf("range: %d %d", rr.Code, rr.Body.Len())
	}
	if got := rr.Header().Get("Content-Range"); got != "bytes 0-9/"+viewItoa(len(files["song.mp3"])) {
		t.Fatalf("content-range %q", got)
	}
	for k, want := range map[string]string{"Content-Type": "audio/mpeg", "X-Content-Type-Options": "nosniff", "Cache-Control": "no-store"} {
		if got := rr.Header().Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if csp := rr.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") || !strings.Contains(csp, "default-src 'none'") {
		t.Errorf("csp %q", csp)
	}
	if cd := rr.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, "inline") {
		t.Errorf("disposition %q", cd)
	}

	// The whole file, a HEAD, a POST, an unknown key, a bad key, and another route.
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", v.URL, nil))
	if rr.Code != 200 || rr.Body.String() != string(files["code.go"]) {
		t.Fatalf("whole: %d %q", rr.Code, rr.Body.String())
	}
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("POST", v.URL, nil))
	if rr.Code != http.StatusMethodNotAllowed {
		t.Fatalf("post: %d", rr.Code)
	}
	for _, u := range []string{viewRoute + strings.Repeat("a", 24) + "/x", viewRoute + "short/x", viewRoute + "../../etc/passwd", viewRoute} {
		rr = httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest("GET", u, nil))
		if rr.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", u, rr.Code)
		}
	}
	nextHit := false
	h2 := viewHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { nextHit = true }))
	h2.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/argus/file/x", nil))
	if !nextHit {
		t.Fatal("other routes go to next")
	}
	// A file deleted after it was opened is a 404, not a crash.
	os.Remove(filepath.Join(dir, "code.go"))
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", v.URL, nil))
	if rr.Code != http.StatusNotFound {
		t.Fatalf("deleted: %d", rr.Code)
	}
	// A name with markup and spaces is escaped in the URL.
	ov := a.ViewerOpen(filepath.Join(dir, odd))
	if strings.ContainsAny(ov.URL[len(viewRoute):], " <>") || ov.Name != odd {
		t.Fatalf("odd url %q", ov.URL)
	}
	if _, ok := viewFileOf(ov.URL); !ok {
		t.Fatal("escaped url should resolve")
	}
}

func TestViewKeysAreCapped(t *testing.T) {
	dir := t.TempDir()
	first := viewRegister(filepath.Join(dir, "first"))
	for i := 0; i < viewKeysMax+5; i++ {
		viewRegister(filepath.Join(dir, "f"+viewItoa(i)))
	}
	if _, ok := viewFileOf(viewRoute + first + "/x"); ok {
		t.Fatal("the oldest key should be dropped past the cap")
	}
	viewKeys.Lock()
	n := len(viewKeys.m)
	viewKeys.Unlock()
	if n > viewKeysMax {
		t.Fatalf("%d keys kept, cap %d", n, viewKeysMax)
	}
}

func TestViewerOpenReply(t *testing.T) {
	dir := t.TempDir()
	p := viewWrite(t, dir, "report.csv", []byte("a,b\n1,2\n"))
	replyFiles.Lock()
	replyFiles.m["0123456789abcdef"] = replyFile{Path: p, Name: "report.csv", Size: 8}
	replyFiles.Unlock()
	a := &App{}
	v := a.ViewerOpenReply("/argus/file/0123456789abcdef/report.csv")
	if v.Kind != "csv" || v.Text != "a,b\n1,2\n" || v.Path != "" || v.Name != "report.csv" || v.URL == "" {
		t.Fatalf("reply: %+v", v)
	}
	if v := a.ViewerOpenReply("/argus/file/ffffffffffffffff/x"); v.Kind != "error" || v.URL != "" {
		t.Fatalf("unknown card: %+v", v)
	}
	if v := a.ViewerOpenReply("/etc/passwd"); v.Kind != "error" {
		t.Fatalf("a path is not a card: %+v", v)
	}
}

func TestViewerDoc(t *testing.T) {
	dir := t.TempDir()
	a := &App{}
	docx, err := dockit.BuildDOCX("# Title\n\nHello **world**.\n\n- one\n- two\n", "T")
	if err != nil {
		t.Fatal(err)
	}
	xlsx, _ := dockit.BuildXLSX([]dockit.Sheet{{Name: "S1", Rows: [][]any{{"a", "b"}, {1, 2}}}, {Name: "S2", Rows: [][]any{{"z"}}}})
	pdf, _, _ := dockit.BuildPDF("# Report\n\nSome text here.", "R")
	pptx, _ := os.ReadFile("internal/dockit/testdata/python-pptx.pptx")
	open := func(name string, b []byte) string { return a.ViewerOpen(viewWrite(t, dir, name, b)).URL }

	d := a.ViewerDoc(open("w.docx", docx), "")
	if d.Error != "" || d.Kind != "docx" || !strings.Contains(d.Markdown, "Title") || !strings.Contains(d.Markdown, "one") {
		t.Fatalf("docx: %+v", d)
	}
	x := a.ViewerDoc(open("b.xlsx", xlsx), "")
	if x.Error != "" || x.Sheet != "S1" || strings.Join(x.Sheets, ",") != "S1,S2" || x.Rows[1][1] != "2" || x.TotalRows != 2 || x.Cols != 2 {
		t.Fatalf("xlsx: %+v", x)
	}
	if x2 := a.ViewerDoc(open("b.xlsx", xlsx), "S2"); x2.Sheet != "S2" || x2.Rows[0][0] != "z" {
		t.Fatalf("xlsx sheet 2: %+v", x2)
	}
	if x3 := a.ViewerDoc(open("b.xlsx", xlsx), "nope"); !strings.Contains(x3.Error, "no sheet") {
		t.Fatalf("xlsx bad sheet: %+v", x3)
	}
	s := a.ViewerDoc(open("d.pptx", pptx), "")
	if s.Error != "" || s.Pages == 0 || len(s.Slides) != s.Pages {
		t.Fatalf("pptx: %+v", s)
	}
	// The page reads slides as {n, text} (viewer.js).
	if js, _ := json.Marshal(s.Slides[0]); !strings.HasPrefix(string(js), `{"n":1,"text":`) {
		t.Fatalf("slide json %s", js)
	}
	p := a.ViewerDoc(open("r.pdf", pdf), "")
	if p.Error != "" || p.Pages != 1 || !strings.Contains(p.Text, "Some text here") {
		t.Fatalf("pdf: %+v", p)
	}
	if bad := a.ViewerDoc(open("bad.docx", []byte("PK\x03\x04garbage")), ""); bad.Error == "" {
		t.Fatal("a broken docx should say so")
	}
	if no := a.ViewerDoc("/argus/view/"+strings.Repeat("b", 24)+"/x", ""); no.Error == "" {
		t.Fatal("unknown key")
	}
	if md := a.ViewerDoc(open("n.md", []byte("# x")), ""); md.Error == "" {
		t.Fatal("markdown is shown by the page, not as a document")
	}
}

func TestViewerArchive(t *testing.T) {
	dir := t.TempDir()
	a := &App{}
	var zb bytes.Buffer
	zw := zip.NewWriter(&zb)
	for _, n := range []string{"docs/", "docs/a.txt", "../evil.sh", "<img src=x>.txt"} {
		w, _ := zw.Create(n)
		if !strings.HasSuffix(n, "/") {
			io.WriteString(w, "hello")
		}
	}
	zw.Close()
	z := a.ViewerArchive(a.ViewerOpen(viewWrite(t, dir, "a.zip", zb.Bytes())).URL)
	if z.Error != "" || z.Format != "zip" || z.Total != 4 || z.Size != 15 || len(z.Entries) != 4 || !z.Entries[0].Dir || z.Entries[2].Name != "../evil.sh" {
		t.Fatalf("zip: %+v", z)
	}
	if _, err := os.Stat(filepath.Join(dir, "docs")); err == nil {
		t.Fatal("listing must not extract")
	}

	var tb bytes.Buffer
	tw := tar.NewWriter(&tb)
	tw.WriteHeader(&tar.Header{Name: "dir/", Typeflag: tar.TypeDir, Mode: 0o755})
	tw.WriteHeader(&tar.Header{Name: "dir/x.txt", Size: 3, Mode: 0o644})
	tw.Write([]byte("abc"))
	tw.Close()
	tr := a.ViewerArchive(a.ViewerOpen(viewWrite(t, dir, "a.tar", tb.Bytes())).URL)
	if tr.Error != "" || tr.Format != "tar" || tr.Total != 2 || !tr.Entries[0].Dir || tr.Entries[1].Size != 3 {
		t.Fatalf("tar: %+v", tr)
	}
	var gb bytes.Buffer
	gw := gzip.NewWriter(&gb)
	gw.Write(tb.Bytes())
	gw.Close()
	tg := a.ViewerArchive(a.ViewerOpen(viewWrite(t, dir, "a.tar.gz", gb.Bytes())).URL)
	if tg.Error != "" || tg.Format != "tar.gz" || tg.Total != 2 || tg.Entries[1].Name != "dir/x.txt" {
		t.Fatalf("tar.gz: %+v", tg)
	}
	var pg bytes.Buffer
	gw = gzip.NewWriter(&pg)
	gw.Name = "notes.txt"
	gw.Write([]byte("plain text, not a tar"))
	gw.Close()
	g := a.ViewerArchive(a.ViewerOpen(viewWrite(t, dir, "n.gz", pg.Bytes())).URL)
	if g.Error != "" || g.Format != "gzip" || g.Total != 1 || g.Entries[0].Name != "notes.txt" || g.Entries[0].Size != 21 {
		t.Fatalf("gzip: %+v", g)
	}
	cut := a.ViewerArchive(a.ViewerOpen(viewWrite(t, dir, "cut.tar", tb.Bytes()[:600])).URL)
	if cut.Total != 1 || cut.Error == "" {
		t.Fatalf("truncated tar: %+v", cut)
	}
	if bad := a.ViewerArchive(a.ViewerOpen(viewWrite(t, dir, "bad.zip", []byte("PKnot really"))).URL); bad.Error == "" {
		t.Fatal("broken zip should say so")
	}
	// Past the cap the list stops, but the total still counts everything.
	zb.Reset()
	zw = zip.NewWriter(&zb)
	for i := 0; i < viewArchiveMax+3; i++ {
		zw.Create("f" + viewItoa(i))
	}
	zw.Close()
	many := a.ViewerArchive(a.ViewerOpen(viewWrite(t, dir, "many.zip", zb.Bytes())).URL)
	if !many.More || len(many.Entries) != viewArchiveMax || many.Total != viewArchiveMax+3 {
		t.Fatalf("cap: more=%v entries=%d total=%d", many.More, len(many.Entries), many.Total)
	}
}

func viewItoa(i int) string  { return strconv.Itoa(i) }
func viewUTF8(s string) bool { return strings.ToValidUTF8(s, "\uFFFD") == s }
