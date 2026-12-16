package main

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// Receipts are signed by this computer: an untouched receipt verifies, any changed field or a receipt the model wrote
// does not, and the key is kept private on disk and reused.
func TestReceiptsAreHostSigned(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	receiptKeyOnce.key = nil // this test's own key, made in this test's folder
	t.Cleanup(func() { receiptKeyOnce.key = nil })
	c := llm.ToolCall{ID: "c1", Type: "function"}
	c.Function.Name = pureShellName
	c.Function.Arguments = `{"command":"go test ./..."}`
	it := receiptFor(c, "exit 0\nok  \tpkg\t0.2s", 2*time.Second)
	if it.Digest != resultDigest("exit 0\nok  \tpkg\t0.2s") || it.At == 0 {
		t.Fatalf("digest %q at %d", it.Digest, it.At)
	}
	items := signReceipts([]receiptItem{it})
	if !verifyReceipt(items[0]) {
		t.Fatal("an untouched receipt didn't verify")
	}
	for name, change := range map[string]func(*receiptItem){
		"outcome": func(r *receiptItem) { r.Outcome = "exit 1" },
		"ok":      func(r *receiptItem) { r.OK = false },
		"on":      func(r *receiptItem) { r.On = "rm -rf /" },
		"digest":  func(r *receiptItem) { r.Digest = resultDigest("faked") },
		"tool":    func(r *receiptItem) { r.Tool = pureCodeName },
		"time":    func(r *receiptItem) { r.At++ },
	} {
		r := items[0]
		change(&r)
		if verifyReceipt(r) {
			t.Fatalf("a receipt with a changed %s still verified", name)
		}
	}
	if verifyReceipt(receiptItem{Tool: pureShellName, On: "go test", Outcome: "exit 0", OK: true}) {
		t.Fatal("an unsigned receipt verified")
	}
	forged := items[0]
	forged.Sig = strings.Repeat("0", 64)
	if verifyReceipt(forged) {
		t.Fatal("a made-up signature verified")
	}
	fi, err := os.Stat(receiptKeyPath())
	if err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) { // Windows has no Unix modes
		t.Fatalf("key file: %v %v", fi, err)
	}
	k1 := string(receiptKey())
	receiptKeyOnce.key = nil // read back from disk
	if string(receiptKey()) != k1 || !verifyReceipt(items[0]) {
		t.Fatal("the saved key wasn't reused")
	}
}

// A reply that presents output no tool returned is flagged; output the tools did return, code the model shows, and a
// block nobody calls output are not.
func TestUnbackedOutputIsFlagged(t *testing.T) {
	hist := []llm.Message{
		{Role: "user", Content: "run the tests"},
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "a"}}},
		{Role: "tool", ToolCallID: "a", Content: "exit 0\nok  \tgithub.com/x/y/internal/llm\t11.674s\nok  \tgithub.com/x/y/cmd/scorecard\t0.4s"},
	}
	src := outputSources(hist)
	real := "All green. Output:\n```\nok  \tgithub.com/x/y/internal/llm\t11.674s\nok  \tgithub.com/x/y/cmd/scorecard\t0.4s\n```"
	if u := unbackedOutput(real, src); len(u) != 0 {
		t.Fatalf("real output flagged: %v", u)
	}
	fake := "I ran uname. It printed:\n```text\nLinux build-box 6.8.0-45-generic #45-Ubuntu SMP x86_64 GNU/Linux\n```"
	if u := unbackedOutput(fake, src); len(u) != 1 || !strings.Contains(u[0], "no tool returned") {
		t.Fatalf("made-up output not flagged: %v", u)
	}
	code := "Here's the fix. Output:\n```go\nfunc main() { fmt.Println(\"hi\") }\n```"
	if u := unbackedOutput(code, src); len(u) != 0 {
		t.Fatalf("code flagged as output: %v", u)
	}
	plain := "Try this:\n```\nmake build && make install\n```"
	if u := unbackedOutput(plain, src); len(u) != 0 {
		t.Fatalf("a suggested command flagged: %v", u)
	}
}
