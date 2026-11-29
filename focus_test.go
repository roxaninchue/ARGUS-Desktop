package main

import (
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/bgrun"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func fu(s string) llm.Message { return llm.Message{Role: "user", Content: s} }
func fa(s string) llm.Message { return llm.Message{Role: "assistant", Content: s} }
func fcall(name string) llm.Message {
	tc := llm.ToolCall{ID: "c1", Type: "function"}
	tc.Function.Name, tc.Function.Arguments = name, "{}"
	return llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{tc}}
}
func fres(s string) llm.Message { return llm.Message{Role: "tool", ToolCallID: "c1", Content: s} }

// Live 29 Nov 2026: the coffee build broke off, a greeting got answered, then "open github.com"
// must not resume the coffee site.
func TestFocusNoteAfterBrokenTaskAndGreeting(t *testing.T) {
	h := []llm.Message{
		fu("Design a coffee website with motion graphics"),
		fcall("file_write"), fres("Wrote design/index.html"),
		fa("Long CSS block is getting mangled, I'm switching to a short HTML shell.\n\n(cut off here)"),
		fu("hey"), fa("Hey! What's up?"),
		fu("Please use your desktop and open github.com"),
	}
	if got := unfinishedEarlier(h); got != "Design a coffee website with motion graphics" {
		t.Fatalf("unfinishedEarlier = %q", got)
	}
	n := focusNote(h)
	if !strings.Contains(n, "NOT the current task") || !strings.Contains(n, "coffee website") {
		t.Fatalf("focusNote = %q", n)
	}
}

func TestFocusNoteCases(t *testing.T) {
	cases := []struct {
		name string
		h    []llm.Message
		want string
	}{
		{"all finished", []llm.Message{fu("a"), fa("Done, a is there."), fu("b")}, ""},
		{"first message", []llm.Message{fu("a")}, ""},
		{"ended on a tool result (Stop)", []llm.Message{fu("build x"), fcall("run_shell"), fres("ok"), fu("what time is it")}, "build x"},
		{"ended on a tool call", []llm.Message{fu("build x"), fcall("run_shell"), fu("hi")}, "build x"},
		{"no reply at all (error)", []llm.Message{fu("build x"), fu("hi")}, "build x"},
		{"unfinished announcement", []llm.Message{fu("build x"), fa("Now the other half. Let me create the"), fu("hi")}, "build x"},
		{"cloud run couldn't finish", []llm.Message{fu("build x"), fa("Couldn't finish that. I couldn't reach Argus Cloud."), fu("hi")}, "build x"},
		{"cloud run cut", []llm.Message{fu("build x"), fa("Half done.\n\n" + bgrun.CutLine), fu("hi")}, "build x"},
		{"newest is Continue", []llm.Message{fu("build x"), fcall("run_shell"), fu(continueTag + " Pick up exactly where you stopped.")}, ""},
		{"Continue finished it", []llm.Message{fu("build x"), fcall("run_shell"), fres("ok"), fu(continueTag + " go"), fa("Built x."), fu("hi")}, ""},
		{"Continue broke again", []llm.Message{fu("build x"), fcall("run_shell"), fres("ok"), fu(continueTag + " go"), fcall("run_shell"), fu("hi")}, "build x"},
		{"newer unfinished wins", []llm.Message{fu("build x"), fcall("a"), fu("build y"), fcall("b"), fu("hi")}, "build y"},
		{"too far back", append([]llm.Message{fu("old task"), fcall("a")}, repeatTurns(focusTurns)...), ""},
	}
	for _, c := range cases {
		if got := unfinishedEarlier(c.h); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
		if (focusNote(c.h) == "") != (c.want == "") {
			t.Errorf("%s: focusNote presence wrong", c.name)
		}
	}
}

func repeatTurns(n int) []llm.Message {
	var out []llm.Message
	for i := 0; i < n; i++ {
		out = append(out, fu("q"), fa("Answer."))
	}
	return append(out, fu("newest"))
}

func TestFocusLineInSystemPrompt(t *testing.T) {
	if !strings.Contains(focusLine, "newest message is the task") || !strings.Contains(focusLine, "do NOT resume") {
		t.Fatal("focus rule wording changed")
	}
}
