package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/mind"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// 0.26.4, from the tuck shop sales export test (job three, 2026-11-30).

func TestImageShownInTheChat(t *testing.T) {
	dir := t.TempDir()
	png := filepath.Join(dir, "top sellers.png")
	if err := os.WriteFile(png, []byte("\x89PNG\r\n\x1a\nfake"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := imageToolText(png)
	m := regexp.MustCompile(`!\[top sellers\]\((/argus/img/[0-9a-f]{16}\.png)\)`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no image line in %q", out)
	}
	h := imageHandler(http.NotFoundHandler())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", m[1], nil))
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" || !strings.HasPrefix(rec.Body.String(), "\x89PNG") {
		t.Errorf("serving %s: %d %q", m[1], rec.Code, rec.Header().Get("Content-Type"))
	}
	for _, bad := range []string{"/argus/img/0000000000000000.png", "/argus/img/../../etc/passwd"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", bad, nil))
		if rec.Code != 404 {
			t.Errorf("%s served an unregistered file: %d", bad, rec.Code)
		}
	}
	if out := imageToolText(filepath.Join(dir, "notes.txt")); !strings.HasPrefix(out, "Error:") {
		t.Errorf("a text file was shown as an image: %q", out)
	}
	// open_url on a local image goes to the chat, not to another app.
	if tools.ShowImage == nil {
		t.Fatal("tools.ShowImage isn't wired")
	}
	got := tools.Run(&tools.Env{}, "open_url", `{"target":`+strconv.Quote(png)+`}`)
	if !strings.Contains(got, "/argus/img/") {
		t.Errorf("open_url on a PNG: %q", got)
	}
}

func TestOpenViewDesignWithAnImage(t *testing.T) {
	dir := t.TempDir()
	png := filepath.Join(dir, "chart.png")
	_ = os.WriteFile(png, []byte("\x89PNG\r\n\x1a\nfake"), 0o644)
	a := &App{}
	out := a.openDesignView(png, "main", "", func(p string) (string, bool) { return p, true }, func(string, any) {}, 0)
	if !strings.Contains(out, "/argus/img/") || strings.HasPrefix(out, "Error") {
		t.Errorf("open_view design with a PNG: %q", out)
	}
}

func TestApprovalPageNeverSaysNone(t *testing.T) {
	for _, h := range []string{"(none)", "", "localhost", " (None) "} {
		if realHostname(h) {
			t.Errorf("%q counted as a computer name", h)
		}
	}
	if !realHostname("mark-laptop") {
		t.Error("a real name was dropped")
	}
}

func TestRulesForDataScratchAndSteps(t *testing.T) {
	a := &App{}
	_ = a
	// 0.26.5 lean prompt: the data and scratch rules ride on csv_report and run_code (tools.DataRule,
	// tools.ScratchRule; lean_prompt_test.go); the step-line and card rules stay in the prompt.
	src, _ := os.ReadFile("app.go")
	rules := string(src) + tools.DataRule + tools.ScratchRule
	for _, want := range []string{"run csv_report first", "rows copied cell for cell", "go in a temp folder", "name every file you left there", "as your step lines", "never only inside a card"} {
		if !strings.Contains(rules, want) {
			t.Errorf("system prompt lost %q", want)
		}
	}
	if !strings.Contains(mind.ExtractPrompt, "A request is not a preference") || !strings.Contains(mind.MindRule, "not a preference unless they say it lasts") {
		t.Error("the memory pass can still save a one-off instruction as a standing preference")
	}
	sk, _ := os.ReadFile(filepath.Join("skills", "data-analysis", "SKILL.md"))
	for _, want := range []string{"version: 2", "csv_report", "run_code", "temp folder", "open_view"} {
		if !strings.Contains(string(sk), want) {
			t.Errorf("data-analysis skill lacks %q", want)
		}
	}
	if strings.Contains(string(sk), "Save the script (`analysis.py`) and outputs next to the data") {
		t.Error("the skill still tells Argus to leave scripts in the user's folder")
	}
}
