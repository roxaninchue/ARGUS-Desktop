package main

import (
	"encoding/json"
	"sort"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// Finn, 13 Dec 2026: "close the open tabs in browser" ran browser_tabs ten times as a list and the model said it
// couldn't. pureFixCalls rebuilt browser_tabs' arguments from a map that knew none of them, so every call reached the
// tool as {}; browser_swipe and browser_watch lost theirs the same way. This guards the whole class: every argument
// a tool's own schema names reaches the tool after the call repairs, for every pure tool.
func pureSchemaTools() []llm.Tool {
	var all []llm.Tool
	for _, ts := range [][]llm.Tool{
		pureBMediaTools(), pureAgentTools(), pureBrowserTools(), pureBGestureTools(), pureBTabsTools(),
		{pureBrowserTaskTool(), pureShellJobTool(), pureShowScreenTool(), pureShellTool()},
		pureDocTools(), pureExtrasTools(), pureFileTools(), pureJobTools(), pureManualTools(), pureMemoryTools(),
		pureProgramTools(), pureScreenTools(), pureSecretTools(), pureSkillTools(), pureStage5Tools(), pureStatusTools(),
		pureViewTools(), pureWebTools(), pureWriteTools(), pureAttachTools(),
	} {
		all = append(all, ts...)
	}
	return all
}

func TestPureFixCallsKeepsSchemaArgs(t *testing.T) {
	all := pureSchemaTools()
	var names []string
	for _, x := range all {
		names = append(names, x.Function.Name)
	}
	for _, x := range all {
		var sch struct {
			Properties map[string]map[string]any `json:"properties"`
		}
		b, _ := json.Marshal(x.Function.Parameters)
		_ = json.Unmarshal(b, &sch)
		var keys []string
		for k := range sch.Properties {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			p := sch.Properties[k]
			var v any = "https://example.com/x"
			switch p["type"] {
			case "number", "integer":
				v = 3
			case "boolean":
				v = true
			case "array":
				v = []any{"1"}
			case "object":
				v = map[string]any{"a": "b"}
			}
			if e, ok := p["enum"].([]any); ok && len(e) > 0 {
				v = e[len(e)-1]
			}
			a, _ := json.Marshal(map[string]any{k: v})
			var c llm.ToolCall
			c.ID, c.Type = "1", "function"
			c.Function.Name, c.Function.Arguments = x.Function.Name, string(a)
			out, _ := pureFixCalls([]llm.ToolCall{c}, names...)
			if len(out) != 1 {
				t.Errorf("%s(%s): the call was dropped", x.Function.Name, a)
				continue
			}
			var got map[string]any
			_ = json.Unmarshal([]byte(out[0].Function.Arguments), &got)
			if _, ok := got[k]; !ok || out[0].Function.Name != x.Function.Name {
				t.Errorf("%s(%s) reached the tool as %s(%s): %q was lost", x.Function.Name, a, out[0].Function.Name, out[0].Function.Arguments, k)
			}
		}
	}
}

func TestTabsCloseArgsSurviveRepairs(t *testing.T) {
	var c llm.ToolCall
	c.ID, c.Type = "1", "function"
	c.Function.Name, c.Function.Arguments = pureBTabsName, `{"action":"close","ids":["t1","t2"]}`
	out, _ := pureFixCalls([]llm.ToolCall{c}, pureBTabsName, pureBOpenName)
	if len(out) != 1 || out[0].Function.Arguments != `{"action":"close","ids":["t1","t2"]}` {
		t.Fatalf("browser_tabs close reached the tool as %+v", out)
	}
}
