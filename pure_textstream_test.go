package main

import (
	"strings"
	"testing"
	"time"
)

// Unreleased (the owner, 7 Dec 2026: "it doesn't always trigger"): a file_write the model writes as text previews
// as it streams, like a native call; prose and code in a fence that only mention writing never open a preview.
func TestFileStreamTextCalls(t *testing.T) {
	var evs []map[string]any
	f := newFileStreamer(func(d map[string]any) { evs = append(evs, d) })
	clock := time.Unix(0, 0)
	f.now = func() time.Time { clock = clock.Add(time.Second); return clock }
	call := `<tool_call>{"name":"file_write","arguments":{"path":"app.py","content":"import os\nprint(1)\nprint(2)\n"}}</tool_call>`
	for i := 20; i <= len(call); i += 7 {
		f.textDelta(call[:i])
	}
	f.textDelta(call)
	f.finish()
	var got strings.Builder
	path := ""
	for _, e := range evs {
		if s, ok := e["append"].(string); ok {
			got.WriteString(s)
		}
		if p, _ := e["path"].(string); p != "" {
			path = p
		}
		if e["slot"] != pureTextSlot {
			t.Fatalf("slot: %+v", e)
		}
	}
	if got.String() != "import os\nprint(1)\nprint(2)\n" || path != "app.py" || len(evs) < 3 {
		t.Fatalf("preview %q path %q events %d", got.String(), path, len(evs))
	}
	if last := evs[len(evs)-1]; last["done"] != true || last["lines"] != 3 {
		t.Fatalf("last: %+v", last)
	}

	for _, held := range []string{
		"```python\nwith open('a.txt') as f:\n    f.write(\"content\")\n",
		"I'll write the file and edit it, then replace the text.",
		`{"name":"run_shell","arguments":{"command":"echo hi > a.txt"}}`,
	} {
		if n := textWriteName(held); n != "" {
			t.Fatalf("%q named %q", held, n)
		}
	}
	for held, want := range map[string]string{
		"file_write {\"path\":\"a\"": pureWriteName, "```json\n{\"tool\":\"write_file\",": pureWriteName,
		"<function=edit_file>": pureEditName, `{"name": "str_replace_editor", "input": {`: pureEditName,
	} {
		if n := textWriteName(held); n != want {
			t.Fatalf("%q: %q want %q", held, n, want)
		}
	}

	// Held text that was prose after all leaves the screen.
	evs = nil
	f = newFileStreamer(func(d map[string]any) { evs = append(evs, d) })
	f.textDelta(`file_write {"path":"x.py","content":"a`)
	f.drop(pureTextSlot)
	if len(evs) != 2 || evs[1]["drop"] != true {
		t.Fatalf("drop: %+v", evs)
	}
}
