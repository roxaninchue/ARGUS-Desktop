package main

import (
	"context"
	"strings"
	"testing"
)

// browser_steps runs the per-step tools in one call, keeps each step's own check, and stops where it must.
func TestPureBrowserSteps(t *testing.T) {
	a, s, f := pureBrowserApp(t, "ask")
	f.url = "https://shop.example.com/search"
	f.els[3] = browserEl{Tag: "input", Type: "search", Name: "Search"}
	f.els[4] = browserEl{Tag: "button", Name: "Go"}
	f.els[5] = browserEl{Tag: "a", Name: "Result", Href: "https://shop.example.com/item"}
	f.els[6] = browserEl{Tag: "button", Name: "Place order", InForm: true, Method: "post", Submits: true}
	var cards []string
	pureConfirmHook = func(d string) bool { cards = append(cards, d); return false }
	run := func(steps ...map[string]any) string {
		arr := make([]any, len(steps))
		for i, st := range steps {
			arr[i] = st
		}
		return a.pureRun(withDeclines(context.Background()), s, webCall("1", "browser_steps", map[string]any{"steps": arr}))
	}

	// Type then click: two steps, one result, the page once at the end.
	f.calls = nil
	res := run(map[string]any{"do": "type", "ref": 3, "text": "pizza"}, map[string]any{"do": "click", "ref": 4})
	if !strings.HasPrefix(res, "Ran 2 of 2 steps:\n1. Typed \"pizza\" into [3]\n2. Clicked [4]\nPage: ") || strings.Count(res, "Page: ") != 1 {
		t.Fatalf("type+click: %q", res)
	}
	if strings.Join(f.calls, ",") != "type,click" {
		t.Fatalf("calls: %v", f.calls)
	}
	if len(cards) != 0 {
		t.Fatalf("plain steps asked: %v", cards)
	}

	// A step that moves to another page stops the numbers after it; an open after it still runs.
	f.url = "https://shop.example.com/search"
	f.calls = nil
	res = run(map[string]any{"do": "click", "ref": 5}, map[string]any{"do": "click", "ref": 4})
	if !strings.Contains(res, "Ran 1 of 2 steps") || !strings.Contains(res, "Stopped before step 2: the page is now shop.example.com/item") || strings.Join(f.calls, ",") != "click" {
		t.Fatalf("nav stop: %q %v", res, f.calls)
	}
	f.calls = nil
	res = run(map[string]any{"do": "click", "ref": 5}, map[string]any{"do": "open", "url": "https://shop.example.com/search"}, map[string]any{"do": "click", "ref": 4})
	if !strings.HasPrefix(res, "Ran 3 of 3 steps") || strings.Join(f.calls, ",") != "click,open,click" {
		t.Fatalf("open resets the page: %q %v", res, f.calls)
	}

	// The check still runs per step: a click that places an order asks, and a no stops the batch there.
	f.url = "https://shop.example.com/search"
	f.calls = nil
	res = run(map[string]any{"do": "type", "ref": 3, "text": "pizza"}, map[string]any{"do": "click", "ref": 6}, map[string]any{"do": "click", "ref": 4})
	if len(cards) != 1 || !strings.Contains(res, "Ran 1 of 3 steps") || !strings.Contains(res, "Stopped at step 2: Not clicked: the user declined this click.") || strings.Join(f.calls, ",") != "type" {
		t.Fatalf("gate: %q %v %v", res, cards, f.calls)
	}

	// Plan mode refuses the risky step, as alone.
	a.prefs.Composer.WorkMode = "plan"
	res = run(map[string]any{"do": "click", "ref": 6})
	if !strings.Contains(res, "Stopped at step 1: Not clicked: Plan mode.") {
		t.Fatalf("plan: %q", res)
	}
	a.prefs.Composer.WorkMode = "build"

	// Bad calls are refused before anything runs.
	f.calls = nil
	for _, c := range []struct {
		steps []map[string]any
		want  string
	}{
		{nil, "Not run: the call had no steps."},
		{[]map[string]any{{"do": "click"}}, "Not run: step 1 (click) has no element number."},
		{[]map[string]any{{"do": "type", "ref": 3}}, "Not run: step 1 (type) has no text."},
		{[]map[string]any{{"do": "scroll"}}, "Not run: step 1: do is click, type, open or read"},
		{make([]map[string]any, browserStepsMax+1), "Not run: 9 steps; browser_steps runs at most 8 in one call."},
	} {
		for i := range c.steps {
			if c.steps[i] == nil {
				c.steps[i] = map[string]any{"do": "read"}
			}
		}
		if res := run(c.steps...); !strings.HasPrefix(res, c.want) {
			t.Errorf("want %q, got %q", c.want, res)
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("a refused call ran steps: %v", f.calls)
	}
}

// browser_steps is sent with the browser tools and to browser tasks, and the tools line names it.
func TestPureBrowserStepsSent(t *testing.T) {
	if !toolSent(pureSet(), pureBStepsName) {
		t.Fatal("browser_steps not in pureSet")
	}
	found := false
	for _, n := range browserTaskScope {
		found = found || n == pureBStepsName
	}
	if !found || !isPureBrowser(pureBStepsName) || !pureBrowserNames[pureBStepsName] {
		t.Fatal("browser_steps isn't wired as a browser tool")
	}
	if !strings.Contains(pureToolsLine(pureTerm{Shell: "bash", OS: "Linux"}, pureBStepsName), "browser_steps, which runs several browser steps") {
		t.Fatal("tools line")
	}
}
