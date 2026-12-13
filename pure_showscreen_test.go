package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// show_screen is sent beside attach_file, is strict, gives no instructions, and is named on the tools line.
func TestShowScreenTool(t *testing.T) {
	var found bool
	for _, tl := range pureSet() {
		if tl.Function.Name != pureShowScreenName {
			continue
		}
		found = true
		checkToolSchema(t, tl)
		b, _ := json.Marshal(tl)
		d := strings.ToLower(string(b))
		for _, x := range []string{"never", "must", "always", "should", "use this", "when to", "don't", "prefer"} {
			if strings.Contains(d, x) {
				t.Errorf("show_screen gives an instruction (%q)", x)
			}
		}
	}
	if !found {
		t.Fatal("show_screen isn't sent")
	}
	if line := pureToolsLine(pureTerm{Shell: "bash", OS: "Linux"}, pureShellName, pureShowScreenName); !strings.Contains(line, "show_screen, which shows a cloud PC's or remote desktop's screen") {
		t.Fatalf("tools line: %s", line)
	}
}

// A screenshot (a file or an https URL), a live link, or both come back as the one line md.js draws as a screen card.
func TestShowScreenRun(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a, s := pureWebApp(t, "ask")
	dir := t.TempDir()
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x02\x00\x00\x00\x90wS\xde")
	_ = os.WriteFile(filepath.Join(dir, "shot.png"), png, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644)
	s.env = hostEnv(t, dir, func(string, string) bool { return false })
	old := screenFetch
	t.Cleanup(func() { screenFetch = old })
	screenFetch = func(_ context.Context, raw string) ([]byte, string, error) {
		switch raw {
		case "https://pc.example/shot":
			return png, "image/png", nil
		case "https://pc.example/page":
			return []byte("<html>"), "text/html", nil
		}
		return nil, "", errors.New("the address answered 404 Not Found")
	}
	run := func(m map[string]any) string {
		return a.pureRun(context.Background(), s, webCall("1", pureShowScreenName, m))
	}
	card := func(out string) []string {
		lines := strings.Split(out, "\n")
		return screenLine.FindStringSubmatch(lines[len(lines)-1])
	}

	if m := card(run(map[string]any{"title": "bright-lotus", "image": filepath.Join(dir, "shot.png"), "live_url": "https://live.example/vnc?id=1"})); m == nil || m[1] != "bright-lotus" || m[2] == "" || m[3] != "https://live.example/vnc?id=1" {
		t.Fatalf("file + live: %v", m)
	}
	if m := card(run(map[string]any{"title": "Orgo", "image": "https://pc.example/shot"})); m == nil || m[2] == "" || m[3] != "" {
		t.Fatalf("https screenshot: %v", m)
	}
	if m := card(run(map[string]any{"title": "Orgo [pc]", "live_url": "http://10.0.0.5:6080/vnc.html"})); m == nil || m[1] != "Orgo (pc)" || m[2] != "" || m[3] == "" {
		t.Fatalf("live only: %v", m)
	}
	if out := run(map[string]any{"title": "Orgo", "image": "https://pc.example/gone", "live_url": "https://live.example/v"}); !strings.HasPrefix(out, "Shown with the live link only") || card(out) == nil {
		t.Fatalf("a screenshot that fails keeps the live link: %q", out)
	}
	for name, m := range map[string]map[string]any{
		"nothing":       {"title": "x"},
		"ftp live":      {"title": "x", "live_url": "ftp://pc.example/v"},
		"js live":       {"title": "x", "live_url": "javascript:alert(1)"},
		"http picture":  {"title": "x", "image": "http://pc.example/shot"},
		"not a picture": {"title": "x", "image": filepath.Join(dir, "notes.txt")},
		"web page":      {"title": "x", "image": "https://pc.example/page"},
		"missing file":  {"title": "x", "image": filepath.Join(dir, "nope.png")},
	} {
		if out := run(m); !pureNotRun(out) || card(out) != nil {
			t.Errorf("%s: %q", name, out)
		}
	}
}

// md.js draws the line as a screen card and app.js opens Watch live in Argus's own browser.
func TestShowScreenCardFrontend(t *testing.T) {
	js, _ := os.ReadFile("frontend/dist/md.js")
	app, _ := os.ReadFile("frontend/dist/app.js")
	css, _ := os.ReadFile("frontend/dist/chat.css")
	if !strings.Contains(string(js), `class="rscreen"`) || !strings.Contains(string(app), `.rscreen .rslive[data-live]`) || !strings.Contains(string(app), "ArgusBrowser.open(u)") || !strings.Contains(string(css), ".md .rscreen {") {
		t.Fatal("the screen card isn't wired")
	}
	// Full screen (Finn, 2026-12-13: "make this expandable for full screen view").
	if !strings.Contains(string(js), `class="rsfull"`) || !strings.Contains(string(app), "function screenFull(") || !strings.Contains(string(app), `".rscreen .rsfull, .rscreen img.rsimg"`) ||
		cssEffective(string(css), ".rsfs", "position") != "fixed" || cssEffective(string(css), ".rsfs-stage img", "object-fit") != "contain" {
		t.Fatal("the screen card doesn't open full screen")
	}
}
