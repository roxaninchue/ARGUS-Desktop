package llm

import "testing"

// Finn, 2026-12-09: a reply ended "[I called: run_shell({…})]" as text and nothing ran.
func TestCalledNoteRuns(t *testing.T) {
	known := []string{"run_shell", "file_read"}
	text := "Checking the build log.\n[I called: run_shell({\"command\":\"grep -n \\\"^error\\\" /tmp/zeph-build.log | head -100\"}); file_read({\"path\":\"a;b.txt\"})]"
	rest, calls := ExtractTextCalls(text, known)
	if len(calls) != 2 {
		t.Fatalf("calls = %d, want 2 (rest %q)", len(calls), rest)
	}
	if calls[0].Function.Name != "run_shell" || calls[1].Function.Name != "file_read" {
		t.Fatalf("names: %s, %s", calls[0].Function.Name, calls[1].Function.Name)
	}
	if rest != "Checking the build log." {
		t.Fatalf("rest = %q", rest)
	}
}

func TestCalledNoteUnknownToolStaysText(t *testing.T) {
	text := "[I called: launch_rocket({\"x\":1})]"
	if rest, calls := ExtractTextCalls(text, []string{"run_shell"}); len(calls) != 0 || rest != text {
		t.Fatalf("got %d calls, rest %q", len(calls), rest)
	}
}

func TestCalledNoteMidTextIsNotACall(t *testing.T) {
	text := "Earlier [I called: run_shell({\"command\":\"ls\"})] and it listed the folder."
	if _, calls := ExtractTextCalls(text, []string{"run_shell"}); len(calls) != 0 {
		t.Fatalf("a note mid-sentence ran %d calls", len(calls))
	}
}

func TestFlattenRoundTrips(t *testing.T) {
	m := Message{Role: "assistant", Content: "Reading it.", ToolCalls: []ToolCall{{ID: "c1", Type: "function"}}}
	m.ToolCalls[0].Function.Name, m.ToolCalls[0].Function.Arguments = "file_read", `{"path":"x.go"}`
	out := Flatten([]Message{{Role: "user", Content: "hi"}, m, {Role: "tool", ToolCallID: "c1", Name: "file_read", Content: "ok"}})
	_, calls := ExtractTextCalls(out[1].Content, []string{"file_read"})
	if len(calls) != 1 || calls[0].Function.Arguments != `{"path":"x.go"}` {
		t.Fatalf("flattened %q gave %+v", out[1].Content, calls)
	}
}

// Finn's second screenshot, 2026-12-09: the copied call carried Flatten's 300-character cut.
func TestCalledNoteCutArgsStayText(t *testing.T) {
	text := "Re-checking.\n[I called: run_shell({\"command\":\"cd ~/zephium-src \\u0026\\u0026 rustc --vers…)]"
	if rest, calls := ExtractTextCalls(text, []string{"run_shell"}); len(calls) != 0 || rest != text {
		t.Fatalf("a cut call ran: %+v", calls)
	}
}
