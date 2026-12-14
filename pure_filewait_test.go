package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/dockit"
)

// doc_read wait (Finn, 2026-12-14): the document is read the moment it is whole, not after a guessed delay; a file
// written in pieces isn't read half-way.
func TestDocReadWaitsUntilWhole(t *testing.T) {
	a, s := pureDocApp(t, "ask")
	pureWriteHook = func(string, string) bool { return true }
	writeDoc(t, a.prefs.Folder, "src.pdf", dockit.Content{Markdown: "# Report\n\nAll good."})
	data, err := os.ReadFile(filepath.Join(a.prefs.Folder, "src.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(a.prefs.Folder, "out.pdf")
	go func() { // a converter that writes the PDF in three pieces, 300 ms apart
		time.Sleep(200 * time.Millisecond)
		third := len(data) / 3
		_ = os.WriteFile(out, data[:third], 0o644)
		time.Sleep(300 * time.Millisecond)
		f, _ := os.OpenFile(out, os.O_APPEND|os.O_WRONLY, 0o644)
		_, _ = f.Write(data[third : 2*third])
		time.Sleep(300 * time.Millisecond)
		_, _ = f.Write(data[2*third:])
		_ = f.Close()
	}()
	start := time.Now()
	res := a.pureRun(withDeclines(context.Background()), s, fileCall("r", "doc_read", `{"path":"out.pdf","wait":60}`))
	took := time.Since(start)
	if !strings.HasPrefix(res, "Waited ") || !strings.Contains(res, "out.pdf (PDF, 1 page)") || !strings.Contains(res, "All good.") {
		t.Fatalf("%q", res)
	}
	if took < 800*time.Millisecond || took > 3*time.Second {
		t.Fatalf("read after %s (written by ~0.8s, settled 0.3s later)", took)
	}
	// an existing whole file is read with no wait at all
	start = time.Now()
	res = a.pureRun(withDeclines(context.Background()), s, fileCall("r", "doc_read", `{"path":"src.pdf","wait":60}`))
	if time.Since(start) > 500*time.Millisecond || !strings.HasPrefix(res, "src.pdf (PDF") {
		t.Fatalf("whole file waited %s: %q", time.Since(start), res[:min(len(res), 80)])
	}
	// one that never comes says so after the wait
	res = a.pureRun(withDeclines(context.Background()), s, fileCall("r", "doc_read", `{"path":"never.pdf","wait":1}`))
	if !strings.HasPrefix(res, "Not read: never.pdf doesn't exist (waited 1s)") {
		t.Fatalf("%q", res)
	}
}

func TestDocCompleteMarkers(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.pdf")
	_ = os.WriteFile(p, []byte("%PDF-1.4 half"), 0o644)
	if docComplete(p, dockit.PDF) {
		t.Fatal("a PDF without its end marker is complete")
	}
	_ = os.WriteFile(p, []byte("%PDF-1.4 ...\n%%EOF\n"), 0o644)
	if !docComplete(p, dockit.PDF) {
		t.Fatal("a PDF with its end marker is not complete")
	}
	z := filepath.Join(dir, "x.docx")
	_ = os.WriteFile(z, []byte("PK\x03\x04 entries"), 0o644)
	if docComplete(z, dockit.DOCX) {
		t.Fatal("a zip without its directory is complete")
	}
}

// file_search wait: nothing matches yet, so it searches again as the folder changes and returns at the first match.
func TestFileSearchWaitsForMatch(t *testing.T) {
	old := fileLook
	fileLook = 50 * time.Millisecond
	defer func() { fileLook = old }()
	a, s := pureDocApp(t, "ask")
	dir := a.prefs.Folder
	_ = os.WriteFile(filepath.Join(dir, "build.log"), []byte("compiling\n"), 0o644)
	go func() {
		time.Sleep(400 * time.Millisecond)
		_ = os.WriteFile(filepath.Join(dir, "build.log"), []byte("compiling\nBUILD SUCCESSFUL\n"), 0o644)
	}()
	start := time.Now()
	res := a.pureRun(withDeclines(context.Background()), s, fileCall("f", "file_search", `{"pattern":"build successful","wait":30}`))
	if !strings.HasPrefix(res, "Waited ") || !strings.Contains(res, "BUILD SUCCESSFUL") {
		t.Fatalf("%q", res)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("returned after %s", d)
	}
	res = a.pureRun(withDeclines(context.Background()), s, fileCall("f", "file_search", `{"pattern":"zzz-never","wait":1}`))
	if !strings.HasPrefix(res, "Waited 1s; nothing matched. No matches.") {
		t.Fatalf("%q", res)
	}
	// with no wait, a search is as it was
	if res := a.pureRun(withDeclines(context.Background()), s, fileCall("f", "file_search", `{"pattern":"zzz-never"}`)); !strings.HasPrefix(res, "No matches.") {
		t.Fatalf("%q", res)
	}
}
