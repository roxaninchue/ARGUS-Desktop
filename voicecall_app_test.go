package main

import (
	"context"
	"strings"
	"testing"
)

// The call speaks the chat on screen while it is on: sentences as they stream, the rest at the end,
// nothing after the caller cut in, and nothing at all once the call has ended.
func TestCallTap(t *testing.T) {
	var said []callPiece
	old := emit
	emit = func(ctx context.Context, ev string, data ...any) {
		if ev == "call_say" {
			said = append(said, data[0].(callPiece))
		}
	}
	defer func() { emit = old }()
	a := &App{}

	a.callTap("delta", "Not on a call. ")
	if len(said) != 0 || a.callLine() != "" {
		t.Fatal("no call: nothing is spoken and the prompt is unchanged")
	}

	a.CallStart()
	defer a.CallEnd()
	if !strings.Contains(a.callLine(), "VOICE CALL") {
		t.Fatal("prompt line missing during a call")
	}
	a.callTap("turn", map[string]any{"kind": "user"})
	a.callTap("delta", "Sure, it's sunny in Lusaka today. Highs of 29")
	a.callTap("tool", map[string]any{"name": "web_search"})
	a.callTap("delta", " degrees.")
	if len(said) != 1 || said[0].Text != "Sure, it's sunny in Lusaka today." || said[0].Final {
		t.Fatalf("streamed: %+v", said)
	}
	a.callTap("done", map[string]any{"seconds": 2})
	if len(said) != 2 || said[1].Text != "Highs of 29 degrees." || !said[1].Final {
		t.Fatalf("final: %+v", said)
	}

	// barge-in: the rest of this reply is not spoken, but the window still hears that it ended
	said = nil
	a.callTap("turn", nil)
	a.callTap("delta", "Here is a long answer that the caller cuts into. ")
	a.CallHush()
	a.callTap("delta", "More words nobody wants to hear now. And more. ")
	a.callTap("done", nil)
	if len(said) != 2 || said[1].Text != "" || !said[1].Final {
		t.Fatalf("hushed: %+v", said)
	}
	// the next turn speaks again
	said = nil
	a.callTap("turn", nil)
	a.callTap("delta", "Okay, starting over with the short version.")
	a.callTap("done", nil)
	if len(said) != 1 || !said[0].Final || said[0].Text == "" {
		t.Fatalf("after hush: %+v", said)
	}

	// a turn that only used tools still says something; an error says so plainly
	said = nil
	a.callTap("turn", nil)
	a.callTap("done", nil)
	a.callTap("turn", nil)
	a.callTap("error", map[string]any{"message": "429"})
	if len(said) != 2 || !strings.Contains(said[0].Text, "chat") || !strings.Contains(said[1].Text, "didn't work") {
		t.Fatalf("empty/error: %+v", said)
	}

	a.CallEnd()
	said = nil
	a.callTap("delta", "After the call. ")
	a.callTap("done", nil)
	if len(said) != 0 {
		t.Fatal("ended call should be silent")
	}
	if got := a.CallClassify("Bye!", true); got != "hangup" {
		t.Fatal(got)
	}
}
