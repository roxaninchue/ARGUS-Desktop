package main

import (
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// argus_docs is in the chat, reads only, and answers from the built-in guide and the live tools page.
func TestArgusDocs(t *testing.T) {
	if !toolNamed(func() []string {
		var n []string
		for _, tl := range pureSet() {
			n = append(n, tl.Function.Name)
		}
		return n
	}(), pureManualName) {
		t.Fatal("argus_docs isn't sent")
	}
	if pureChanges(pureManualName, `{}`) {
		t.Fatal("argus_docs should count as a read")
	}
	a := testApp(t)
	run := func(args string) string { return a.pureManualRun(acall(pureManualName, args)) }
	if r := run(`{}`); !strings.Contains(r, "- start: Getting started") || !strings.Contains(r, "- tools: Tools in this chat") {
		t.Fatalf("index: %q", r)
	}
	if r := run(`{"query":"where are my API keys stored"}`); !strings.Contains(r, "Where keys are stored") {
		t.Fatalf("search: %q", r)
	}
	if r := run(`{"page":"tools"}`); !strings.Contains(r, "## "+pureStatusName) || !strings.Contains(r, "## "+pureManualName) {
		t.Fatalf("live tools page: %q", r)
	}
	if r := run(`{"page":"nope"}`); !strings.HasPrefix(r, "No page nope. The pages:") {
		t.Fatalf("missing page: %q", r)
	}
	if r := run(`not json`); r != "Not run: the arguments weren't valid JSON." {
		t.Fatalf("%q", r)
	}
	// the old loop has it too
	if r := tools.Run(&tools.Env{Yolo: true}, pureManualName, `{"query":"pair phone"}`); !strings.Contains(r, "Pairing") {
		t.Fatalf("old loop: %q", r)
	}
}
