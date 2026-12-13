package main

import (
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// Argus_Loop.md, Stopping partway: a turn that ends early after changing things says what it changed, to the
// user (the event) and to the chat's next turn (a note), never as words in the conversation.
func TestStoppedPartwayListsChanges(t *testing.T) {
	a := &App{}
	ac := &asyncCalls{}
	hist := []llm.Message{{Role: "user", Content: "build and deploy the site"}, {Role: "assistant", Content: "Building\n\n(cut off here)"}}
	s := &session{hist: append([]llm.Message(nil), hist...)}

	// Nothing changed: no note, payload untouched.
	p := a.partway(s, ac, "the user pressed Stop", map[string]any{"resumable": true})
	if _, ok := p["changed"]; ok || a.takePartway(s) != "" {
		t.Fatalf("a turn that changed nothing got a note: %v", p)
	}

	// Reads don't count (a file read, a command that only reads, a GET), nor a call that never ran;
	// a write and a command do, in order.
	ac.didRes("file_read", `{"path":"index.html"}`, "<html>")
	ac.didRes("run_shell", `{"command":"git status"}`, "clean")
	ac.didRes("http_request", `{"url":"https://api.example.com/x"}`, "HTTP 200")
	ac.didRes("run_shell", `{"command":"git push"}`, "Not run: the user declined this command.")
	ac.didRes("file_write", `{"path":"a.txt","content":"x"}`, "Not written: a background agent owns a.txt.")
	ac.didRes("browser_read", `{}`, "page text")
	ac.didRes("argus_status", `{}`, "ok")
	ac.didRes("git", `{"args":"status"}`, "clean")
	ac.didRes("file_write", `{"path":"site/index.html","content":"x"}`, "Wrote site/index.html")
	ac.didRes("run_shell", `{"command":"npm run build"}`, "exit 1")
	p = a.partway(s, ac, "the user pressed Stop", map[string]any{"resumable": true})
	lines, _ := p["changed"].([]string)
	if len(lines) != 2 || !strings.Contains(lines[0], "site/index.html") || !strings.Contains(lines[1], "npm run build") {
		t.Fatalf("changed = %q", lines)
	}
	// A command cut off by Stop may be half done: it's listed as still running.
	cut := &asyncCalls{}
	cut.didRes("run_shell", `{"command":"npm run deploy"}`, "Stopped by the user while run_shell was running; its result was dropped.")
	cut.didRes("run_shell", `{"command":"ls"}`, "Stopped by the user while run_shell was running; its result was dropped.")
	if l, _ := partwayLines(cut); len(l) != 1 || !strings.Contains(l[0], "npm run deploy") || !strings.Contains(l[0], "still running when it stopped") {
		t.Fatalf("cut-off call = %q", l)
	}
	if p["resumable"] != true || p["changed_total"] != 2 {
		t.Fatalf("payload = %v", p)
	}
	// The conversation is untouched: a reload shows the turn as it was, and it still reads as unfinished.
	if len(s.hist) != len(hist) || s.hist[1].Content != hist[1].Content {
		t.Fatalf("the note went into the conversation: %+v", s.hist)
	}
	// The next turn gets the handoff once.
	note := a.takePartway(s)
	if !strings.Contains(note, "the user pressed Stop") || !strings.Contains(note, "npm run build") || !strings.Contains(note, "half-applied") {
		t.Fatalf("note = %q", note)
	}
	if a.takePartway(s) != "" {
		t.Fatal("the handoff was read twice")
	}

	// A new message that interrupts the turn is named as such, not as a Stop.
	s.handoff = true
	a.partway(s, ac, "the user pressed Stop", nil)
	if n := a.takePartway(s); !strings.Contains(n, "a new message from the user interrupted it") {
		t.Fatalf("handoff reason: %q", n)
	}

	// A long turn names twelve changes, counts the rest, and reports the real total.
	big := &asyncCalls{}
	for i := 0; i < 15; i++ {
		big.didRes("file_write", `{"path":"f`+string(rune('a'+i))+`.txt"}`, "ok")
	}
	if l, total := partwayLines(big); len(l) != partwayMax+1 || l[partwayMax] != "and 3 more" || total != 15 {
		t.Fatalf("long list = %q (%d)", l, total)
	}
}
