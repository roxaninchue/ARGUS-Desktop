package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/bgrun"
	"github.com/lacksonkapapahue/argus-desktop/internal/bgrun/bgruntest"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// 0.25.3 (Finn, 2026-11-30): "Setup a script I can run like free -p (prompt) from anywhere". Argus wrote
// the script, made it executable and said it was in place without ever running it. Now a turn that
// changed something and never tested it is sent back to test it.

func callOf(id, name string, args map[string]any) *llm.Result {
	b, _ := json.Marshal(args)
	tc := llm.ToolCall{ID: id, Type: "function"}
	tc.Function.Name, tc.Function.Arguments = name, string(b)
	return &llm.Result{ToolCalls: []llm.ToolCall{tc}, Finish: "tool_calls"}
}

func TestRunUntestedScriptIsSentBackToTest(t *testing.T) {
	sc, tp, _ := runScript(t, "Setup a script I can run like free -p (prompt) from anywhere in terminal so I can test it",
		callOf("c1", "file_write", map[string]any{"path": "bin/free", "content": "#!/bin/sh\necho \"reply to: $2\"\n"}),
		callOf("c2", "run_shell", map[string]any{"command": "chmod +x bin/free"}),
		&llm.Result{Text: "Script's in place at bin/free, executable, and your PATH already picks it up.", Finish: "stop"},
		callOf("c3", "run_shell", map[string]any{"command": "sh bin/free -p hello"}),
		&llm.Result{Text: "It works: `free -p hello` printed `reply to: hello`.", Finish: "stop"})
	if sc.calls != 5 {
		t.Fatalf("calls %d evs %v", sc.calls, tp.evs)
	}
	if !strings.Contains(sc.sys[3], "haven't run it since") {
		t.Fatalf("the model wasn't sent back to run it: %q", sc.sys[3])
	}
	if d := tp.has("done"); d == "" || strings.Contains(d, "untested") || strings.Contains(tp.out.String(), "Not tested") {
		t.Fatalf("a tested script is done: %s / %q", d, tp.out.String())
	}
}

func TestRunNeverTestedIsMarked(t *testing.T) {
	sc, tp, _ := runScript(t, "create a file notes.md with my plan",
		callOf("c1", "file_write", map[string]any{"path": "notes.md", "content": "# plan\n"}),
		&llm.Result{Text: "Created notes.md.", Finish: "stop"},
		&llm.Result{Text: "Created notes.md.", Finish: "stop"},
		&llm.Result{Text: "Created notes.md.", Finish: "stop"})
	if sc.calls != 4 {
		t.Fatalf("two nudges, then it ends: calls %d", sc.calls)
	}
	if d := tp.has("done"); !strings.Contains(d, `"untested":true`) || !strings.Contains(tp.out.String(), "Not tested") {
		t.Fatalf("untested work must say so: %s / %q", d, tp.out.String())
	}
}

func TestRunReadBackDocIsTested(t *testing.T) {
	sc, tp, _ := runScript(t, "create a file notes.md with my plan",
		callOf("c1", "file_write", map[string]any{"path": "notes.md", "content": "# plan\n"}),
		callOf("c2", "file_read", map[string]any{"path": "notes.md"}),
		&llm.Result{Text: "Created notes.md.", Finish: "stop"})
	if sc.calls != 3 || strings.Contains(tp.has("done"), "untested") {
		t.Fatalf("calls %d done %s", sc.calls, tp.has("done"))
	}
}

func TestRunFailedTestMustBeFixed(t *testing.T) {
	sc, tp, _ := runScript(t, "create a script run.sh that prints hi and run it",
		callOf("c1", "file_write", map[string]any{"path": "run.sh", "content": "#!/bin/sh\nGray: hi\n"}),
		callOf("c2", "run_shell", map[string]any{"command": "sh run.sh"}),
		&llm.Result{Text: "Done, run.sh is ready.", Finish: "stop"},
		callOf("c3", "file_write", map[string]any{"path": "run.sh", "content": "#!/bin/sh\necho hi\n"}),
		callOf("c4", "run_shell", map[string]any{"command": "sh run.sh"}),
		&llm.Result{Text: "Fixed a typo; `sh run.sh` prints hi.", Finish: "stop"})
	if sc.calls != 6 || !strings.Contains(sc.sys[3], "last check after your change failed") {
		t.Fatalf("calls %d sys %q", sc.calls, sc.sys)
	}
	if strings.Contains(tp.has("done"), "untested") {
		t.Fatalf("fixed and tested: %s", tp.has("done"))
	}
}

func TestVerifyRuleInSystemPrompt(t *testing.T) {
	sc, _, _ := runScript(t, "hi", &llm.Result{Text: "Hi!", Finish: "stop"})
	if !strings.Contains(sc.sys[0], "Prove it works before you say so") {
		t.Fatal("the rule is missing from Argus's prompt")
	}
	if !strings.Contains(tools.VerifyRule, "Never tell the user a step is needed") {
		t.Fatal("rule text")
	}
}

// Cloud runs: the gateway's run ended on untested work, so it goes on in a [Check] run, in the same follow.
func TestCloudUntestedRunGoesOnToTest(t *testing.T) {
	f := &bgruntest.Fake{}
	script := filepath.Join(t.TempDir(), "free")
	w, _ := json.Marshal(map[string]any{"path": script, "content": "#!/bin/sh\n"})
	f.Seed("r1", "desk-1", bgruntest.NeedsDevice("c1", "file_write", string(w)), bgruntest.Done("Script's in place.", "", ""))
	run, _ := json.Marshal(map[string]any{"command": "cd /tmp && " + script + " -p hi"})
	f.ScriptFor = func(bgrun.CreateReq) []bgrun.View {
		return []bgrun.View{bgruntest.NeedsDevice("c2", "run_shell", string(run)), bgruntest.Done("Ran it from /tmp: it answered.", "", "")}
	}
	dev := func(_ context.Context, c bgrun.ToolCall) (string, bool) {
		if c.Function.Name == "file_write" {
			return "Wrote " + script, true
		}
		return "exit 0 · cwd /tmp\nhello back", true
	}
	fl := &bgrun.Follower{API: f, Device: dev, Sleep: func(context.Context, time.Duration) error { return nil }}
	fl.Untested = runUntested
	var note string
	fl.Verify = func(ctx context.Context, from string, done []bgrun.DoneStep, reply, why string) (string, error) {
		note = bgrun.VerifyNote(done, reply, why)
		cr, err := f.Create(ctx, bgrun.CreateReq{ClientMsgID: "desk-2", Messages: []byte(`[]`)})
		if err != nil {
			return "", err
		}
		return cr.RunID, nil
	}
	fin, err := fl.Follow(context.Background(), "r1", 0, true)
	if err != nil || fin.Untested || !strings.Contains(fin.Message(), "Ran it from /tmp") {
		t.Fatalf("%v %+v %q", err, fin, fin.Message())
	}
	if !strings.Contains(note, "[Check]") || !strings.Contains(note, "Script's in place.") || !strings.Contains(note, "haven't run it since") || !strings.Contains(note, "file_write") {
		t.Fatalf("check note: %q", note)
	}
}

func TestCloudStillUntestedIsMarked(t *testing.T) {
	f := &bgruntest.Fake{}
	w, _ := json.Marshal(map[string]any{"path": "bin/free", "content": "#!/bin/sh\n"})
	f.Seed("r1", "desk-1", bgruntest.NeedsDevice("c1", "file_write", string(w)), bgruntest.Done("Done ✓ Script's in place.", "", ""))
	f.ScriptFor = func(bgrun.CreateReq) []bgrun.View { return []bgrun.View{bgruntest.Done("Script's in place.", "", "")} }
	dev := func(_ context.Context, c bgrun.ToolCall) (string, bool) { return "Wrote bin/free", true }
	fl := &bgrun.Follower{API: f, Device: dev, Sleep: func(context.Context, time.Duration) error { return nil }}
	fl.Untested = runUntested
	n := 0
	fl.Verify = func(ctx context.Context, from string, done []bgrun.DoneStep, reply, why string) (string, error) {
		n++
		cr, _ := f.Create(ctx, bgrun.CreateReq{ClientMsgID: "v" + strings.Repeat("x", n), Messages: []byte(`[]`)})
		return cr.RunID, nil
	}
	fin, _ := fl.Follow(context.Background(), "r1", 0, true)
	if n != bgrun.DefaultMaxVerifies || !fin.Untested || fin.Confirmed() || !strings.HasSuffix(fin.Message(), bgrun.UntestedLine) || strings.HasPrefix(fin.Message(), "Done ✓") {
		t.Fatalf("verifies %d fin %+v msg %q", n, fin, fin.Message())
	}
}
