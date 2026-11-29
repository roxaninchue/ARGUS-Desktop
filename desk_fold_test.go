package main

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

func TestWebStopHaltsAndHostRefused(t *testing.T) {
	a, _, _ := deskTest(t)
	if out := tools.Run(a.env, "distro_browser", `{"instance_id":"host","action":"open","url":"github.com"}`); !strings.HasPrefix(out, "Error") {
		t.Fatalf("host: %s", out)
	}
	if out := tools.Run(a.env, "distro_browser", `{"instance_id":"alpine-1","action":"fly"}`); !strings.Contains(out, "unknown action") {
		t.Fatal(out)
	}
}

func TestWebBlockedSigns(t *testing.T) {
	for _, p := range []webPage{{Title: "Access Denied"}, {Title: "Just a moment...", Text: "Checking your browser"}, {Text: "Sorry, this service is not available in your country."}} {
		if webBlocked(p) == "" {
			t.Errorf("not blocked: %+v", p)
		}
	}
	for _, p := range []webPage{{Title: "Pizza Hut | Order online", Text: "Deals and menu. Access your account."}, {Title: "GitHub"}} {
		if why := webBlocked(p); why != "" {
			t.Errorf("blocked (%s): %+v", why, p)
		}
	}
}

func TestWebChromiumCommand(t *testing.T) {
	rf := t.TempDir()
	if n, _ := webChromium(rf, 9333); n != "" {
		t.Fatal("found a browser in an empty rootfs")
	}
	os.MkdirAll(rf+"/usr/bin", 0o755)
	os.WriteFile(rf+"/usr/bin/chromium", []byte("#!/bin/sh\n"), 0o755)
	n, cmd := webChromium(rf, 9333)
	for _, want := range []string{"--remote-debugging-port=9333", "--remote-debugging-address=127.0.0.1", "--user-data-dir=" + webProfileDir, "--hide-crash-restore-bubble", "--test-type"} {
		if n != "Chromium" || !strings.Contains(cmd, want) {
			t.Fatalf("%s: %s missing %s", n, cmd, want)
		}
	}
	if p := webPort("alpine-1"); p < 9300 || p >= 9800 || p != webPort("alpine-1") || p == webPort("alpine-2") && webPort("alpine-3") == p {
		t.Fatalf("port %d", p)
	}
}

// Older page views shrink to one line; the newest two stay whole; the chat keeps them all.
func TestFoldDeskResults(t *testing.T) {
	var hist []llm.Message
	hist = append(hist, llm.Message{Role: "user", Content: "order a pizza"})
	for i := 1; i <= 4; i++ {
		c := llm.ToolCall{ID: fmt.Sprint("c", i)}
		c.Function.Name = "distro_browser"
		hist = append(hist, llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{c}},
			llm.Message{Role: "tool", ToolCallID: c.ID, Content: fmt.Sprintf("OK (1.0s) · Clicked [%d]\nPage: \"Step %d\" · https://x/%d\nElements (click or type by number):\n[1] link \"a\"\nText: %s", i, i, i, strings.Repeat("words ", 300))})
	}
	other := llm.ToolCall{ID: "r1"}
	other.Function.Name = "read_file"
	hist = append(hist, llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{other}}, llm.Message{Role: "tool", ToolCallID: "r1", Content: strings.Repeat("file ", 400)})
	before := hist[2].Content
	out := foldDeskResults(hist)
	if hist[2].Content != before {
		t.Fatal("the chat's own copy changed")
	}
	if !strings.HasPrefix(out[2].Content, "OK (1.0s) · Clicked [1] · Page: \"Step 1\"") || !strings.Contains(out[2].Content, "older view folded") || len(out[2].Content) > 400 {
		t.Fatalf("oldest: %q", out[2].Content)
	}
	if !strings.Contains(out[4].Content, "older view folded") {
		t.Fatal("second oldest folded")
	}
	if out[6].Content != hist[6].Content || out[8].Content != hist[8].Content || out[10].Content != hist[10].Content {
		t.Fatal("the newest two views and other tools stay whole")
	}
	sum := func(ms []llm.Message) (n int) {
		for _, m := range ms {
			n += len(m.Content)
		}
		return
	}
	t.Logf("request text %d → %d chars", sum(hist), sum(out))
	blocked := []llm.Message{{Role: "tool", Name: "distro_browser", Content: "OK (2.0s) · Opened https://pizzahut.com\nPage: \"Access Denied\" · https://pizzahut.com\nBLOCKED: this site refused THIS browser"}}
	if l := deskFoldLine(blocked[0].Content); !strings.Contains(l, "Access Denied") {
		t.Fatal(l)
	}
	if l := deskFoldLine("OK (2.0s) · Opened x\nElements:\n[1] a\nBLOCKED: refused"); !strings.Contains(l, "BLOCKED") {
		t.Fatal(l)
	}
}
