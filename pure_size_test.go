package main

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// 2026-12-15 review (item 12): a mail check had 12k input tokens and nobody could say where they went. Measured the
// same day: the full tool list is 46 tools, about 29,100 bytes (~7,300 tokens), most of that request; with find_tools
// on (pureLookupOn) the core is about 18,900 bytes. This test keeps the list from growing unseen: a new tool, or a
// longer description, has to fit the budget or move the budget on purpose, with the five largest named in the log.
const pureToolBudgetBytes = 31000

func TestPureToolListBudget(t *testing.T) {
	set := pureSet()
	b, _ := json.Marshal(set)
	type sz struct {
		name string
		n    int
	}
	var each []sz
	for _, x := range set {
		j, _ := json.Marshal(x)
		each = append(each, sz{x.Function.Name, len(j)})
	}
	sort.Slice(each, func(i, j int) bool { return each[i].n > each[j].n })
	var top []string
	for _, e := range each[:min(5, len(each))] {
		top = append(top, e.name)
	}
	t.Logf("tool list: %d tools, %d bytes (~%d tokens); largest: %s", len(set), len(b), len(b)/4, strings.Join(top, ", "))
	if len(b) > pureToolBudgetBytes {
		t.Fatalf("the tool list is %d bytes, over its %d budget; largest: %s", len(b), pureToolBudgetBytes, strings.Join(top, ", "))
	}
}

// Each step of the trace says what its request was made of: system line, chat and tool list, in tokens.
func TestPromptParts(t *testing.T) {
	var tl0 llm.Tool
	tl0.Type, tl0.Function.Name, tl0.Function.Description = "function", "run_shell", strings.Repeat("x", 396)
	tools := []llm.Tool{tl0}
	var call llm.ToolCall
	call.Function.Name, call.Function.Arguments = "run_shell", strings.Repeat("a", 391)
	msgs := []llm.Message{
		{Role: "system", Content: strings.Repeat("s", 800)},
		{Role: "user", Content: strings.Repeat("u", 400)},
		{Role: "assistant", ToolCalls: []llm.ToolCall{call}},
	}
	sys, hist, tl := promptParts(tools, msgs)
	if sys != 200 || hist != 200 || tl < 100 || tl > 130 {
		t.Fatalf("parts: system %d, history %d, tools %d", sys, hist, tl)
	}
	if _, _, none := promptParts(nil, msgs); none != 0 {
		t.Fatalf("no tools sent (a bare hello) counts none: %d", none)
	}
	tr := &turnTrace{}
	tr.step(1, nil, nil, 0, 0, len(tools), len(msgs))
	tr.sizes(1, tools, msgs)
	b, _ := json.Marshal(tr.Steps[0])
	for _, k := range []string{`"system_tokens":200`, `"history_tokens":200`, `"tools_tokens":`} {
		if !strings.Contains(string(b), k) {
			t.Fatalf("trace step lacks %s: %s", k, b)
		}
	}
}
