package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func TestFileAsked(t *testing.T) {
	u := func(s string) []llm.Message { return []llm.Message{{Role: "user", Content: s}} }
	for msg, want := range map[string]bool{
		"Python or Go for a small CLI that renames photos by date? You pick.": false,
		"Write fizzbuzz in Go, just the code.":                                false,
		"What's the capital of Zambia?":                                       false,
		"Explain how a goroutine works":                                       false,
		"Write fizzbuzz in Go and save it":                                    true,
		"Put fizzbuzz in main.go":                                             true,
		"Build a tic-tac-toe game in Python in ttt/game.py":                   true,
		"The tests in inv/ fail. Fix the code":                                true,
		"Make me a landing page":                                              true,
		"Write a script that renames photos by date":                          true,
		"Convert every CSV in data/ to JSON in out/":                          true,
		"Make a todo app, but don't save anything, just show me the code":     false,
		"You make the plan for the task and perform it":                       true,
		"Go ahead and do it":                                                  true,
		"Can you perform a quick sanity check of my reasoning? 2+2=4":         true,
		"What does this function do?":                                         false,
	} {
		if got := fileAsked(u(msg)); got != want {
			t.Errorf("%q: %v, want %v", msg, got, want)
		}
	}
	offer := []llm.Message{{Role: "user", Content: "Python or Go? You pick."}, {Role: "assistant", Content: "Go. Want me to save it as rename.go?"}, {Role: "user", Content: "yes please"}}
	if !fileAsked(offer) {
		t.Error("yes to an offer to save")
	}
	chat := []llm.Message{{Role: "user", Content: "Python or Go? You pick."}, {Role: "assistant", Content: "Go, for the single binary."}, {Role: "user", Content: "why?"}}
	if fileAsked(chat) {
		t.Error("short follow-up with no offer")
	}
	job := []llm.Message{{Role: "user", Content: "Fix the failing tests in inv/"}, {Role: "assistant", Content: "Fixed two."}, {Role: "user", Content: "and the other three too"}}
	if !fileAsked(job) {
		t.Error("follow-up in a conversation about files")
	}
	if !fileAsked(nil) {
		t.Error("no user words: not held back")
	}
}

// A write nobody asked for is held with no card, and so is anything after it this turn that would ask.
func TestPureUnaskedWriteHoldsTheTurn(t *testing.T) {
	a, s, _ := pureStage5App(t, "auto")
	cards := 0
	pureConfirmHook = func(string) bool { cards++; return true }
	pureWriteHook = func(string, string) bool { cards++; return true }
	t.Cleanup(func() { pureWriteHook = nil })
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "Python or Go for a small CLI that renames photos? You pick."})
	ctx := withDeclines(context.Background())
	res := a.pureRun(ctx, s, fileCall("1", "file_write", `{"path":"rename.py","content":"print(1)\n"}`))
	if !strings.HasPrefix(res, "Not written: the user didn't ask for a file") {
		t.Fatalf("write: %q", res)
	}
	if _, err := os.Stat(filepath.Join(a.prefs.Folder, "rename.py")); err == nil {
		t.Fatal("file written")
	}
	res = a.pureRun(ctx, s, shellCall("2", `{"command":"touch rename.py"}`))
	if !strings.Contains(res, "this turn saves nothing") {
		t.Fatalf("shell after: %q", res)
	}
	if res := a.pureRun(ctx, s, fileCall("3", "file_read", `{"path":"a.txt"}`)); !strings.Contains(res, "one") {
		t.Fatalf("read after: %q", res)
	}
	if cards != 0 {
		t.Fatalf("%d cards", cards)
	}
	// Asked for a file, the same write asks.
	s.hist = append(s.hist, llm.Message{Role: "assistant", Content: "Python."}, llm.Message{Role: "user", Content: "Save it as rename.py"})
	if res := a.pureRun(withDeclines(context.Background()), s, fileCall("4", "file_write", `{"path":"rename.py","content":"print(1)\n"}`)); cards != 1 || strings.HasPrefix(res, "Not written") {
		t.Fatalf("asked: %d cards, %q", cards, res)
	}
}

// 11 Dec 2026: a line the app put in the history (the "finish the task" note, a check) is not the user's request.
func TestFileAskedSkipsInjectedLines(t *testing.T) {
	h := []llm.Message{{Role: "user", Content: "Build an atomic token bucket rate limiter package in Go"},
		{Role: "assistant", Content: "Writing go.mod, then ratelimit.go. The"},
		{Role: "user", Content: pureContinueNote}}
	if !fileAsked(h) {
		t.Error("pureContinueNote read as the user's request")
	}
	h[2].Content = gateMarker + " Not finished: run the tests."
	if !fileAsked(h) {
		t.Error("a check line read as the user's request")
	}
}

// 11 Dec 2026 (the owner): Full access holds no write as unasked.
func TestPureFullAccessWritesUnasked(t *testing.T) {
	a, s, _ := pureStage5App(t, "autopilot")
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "Python or Go for a small CLI that renames photos? You pick."})
	res := a.pureRun(withDeclines(context.Background()), s, fileCall("1", "file_write", `{"path":"rename.py","content":"print(1)\n"}`))
	if strings.HasPrefix(res, "Not written") {
		t.Fatalf("held in Full access: %q", res)
	}
	if _, err := os.Stat(filepath.Join(a.prefs.Folder, "rename.py")); err != nil {
		t.Fatal("file not written")
	}
}
