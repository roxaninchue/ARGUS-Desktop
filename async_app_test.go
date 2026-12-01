package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func callsOf(calls ...[3]string) *llm.Result {
	r := &llm.Result{Finish: "tool_calls"}
	for _, c := range calls {
		tc := llm.ToolCall{ID: c[0], Type: "function"}
		tc.Function.Name, tc.Function.Arguments = c[1], c[2]
		r.ToolCalls = append(r.ToolCalls, tc)
	}
	return r
}

func shellArgs(cmd string) string {
	b, _ := json.Marshal(map[string]any{"command": cmd})
	return string(b)
}

func toolMsg(s *session, id string) string {
	for _, m := range s.hist {
		if m.Role == "tool" && m.ToolCallID == id {
			return m.Content
		}
	}
	return ""
}

// 0.27.0 (Mark): a slow command doesn't hold up the others. The model goes on with the quick
// result, makes a change, and when the slow one lands it gets it with that change listed.
func TestAsyncLateResultComesWithReview(t *testing.T) {
	old := llm.Settle
	llm.Settle = 150 * time.Millisecond
	defer func() { llm.Settle = old }()
	sc, tp, s := runScript(t, "build it and fix the config",
		callsOf([3]string{"c1", "run_shell", shellArgs("sleep 1; echo BUILT-OK")}, [3]string{"c2", "run_shell", shellArgs("echo quick")}),
		callOf("c3", "file_write", map[string]any{"path": "notes.txt", "content": "x\n"}),
		&llm.Result{Text: "Config fixed.", Finish: "stop"},
		callOf("c4", "file_read", map[string]any{"path": "notes.txt"}),
		&llm.Result{Text: "Build passed and the config is fixed.", Finish: "stop"})
	all := strings.Join(sc.sys, "\n====\n")
	if !strings.Contains(all, "LATE RESULT") || !strings.Contains(all, "BUILT-OK") {
		t.Fatalf("the late result never reached the model: %d calls\n%s", sc.calls, all)
	}
	i := strings.Index(all, "LATE RESULT")
	if !strings.Contains(all[i:], "notes.txt") || !strings.Contains(all[i:], "If it changes or cancels") {
		t.Fatalf("the late result didn't list what was done meanwhile:\n%s", all[i:])
	}
	if !strings.Contains(toolMsg(s, "c1"), "BUILT-OK") {
		t.Fatalf("c1's tool result is still the placeholder: %q", toolMsg(s, "c1"))
	}
	if !strings.Contains(toolMsg(s, "c2"), "quick") {
		t.Fatalf("c2: %q", toolMsg(s, "c2"))
	}
	if tp.has("done") == "" {
		t.Fatalf("turn didn't finish: %v", tp.evs)
	}
}

// The model can choose to wait.
func TestAsyncWaitForCalls(t *testing.T) {
	old := llm.Settle
	llm.Settle = 100 * time.Millisecond
	defer func() { llm.Settle = old }()
	_, tp, s := runScript(t, "run the tests and the linter",
		callsOf([3]string{"c1", "run_shell", shellArgs("sleep 1; echo TESTS-PASS")}, [3]string{"c2", "run_shell", shellArgs("echo lint-clean")}),
		callOf("c3", waitCallsName, map[string]any{"seconds": 30}),
		&llm.Result{Text: "Tests pass and lint is clean.", Finish: "stop"})
	if w := toolMsg(s, "c3"); !strings.Contains(w, "TESTS-PASS") {
		t.Fatalf("wait_for_calls: %q", w)
	}
	if !strings.Contains(toolMsg(s, "c1"), "came back in wait_for_calls") {
		t.Fatalf("c1: %q", toolMsg(s, "c1"))
	}
	if tp.has("done") == "" {
		t.Fatalf("not done: %v", tp.evs)
	}
}
