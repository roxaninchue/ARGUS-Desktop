package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func lookupOn(t *testing.T) {
	old := pureLookupOn
	pureLookupOn = true
	t.Cleanup(func() { pureLookupOn = old })
}

func lookNames(ts []llm.Tool) []string {
	var out []string
	for _, t := range ts {
		out = append(out, t.Function.Name)
	}
	return out
}

// On by default since the tool list was measured (46 tools, about 29,100 bytes a turn); off, every call is sent
// exactly the full set.
func TestPureLookupOnByDefault(t *testing.T) {
	if !pureLookupOn {
		t.Fatal("find_tools must be on by default")
	}
}

func TestPureLookupOffSendsAll(t *testing.T) {
	old := pureLookupOn
	pureLookupOn = false
	t.Cleanup(func() { pureLookupOn = old })
	set := pureSet()
	a, _ := json.Marshal(set)
	b, _ := json.Marshal(pureOffer(&session{found: []int{0, 1}}, set))
	if string(a) != string(b) {
		t.Fatal("lookup off changed what is sent")
	}
}

// The groups name real tools, each tool in one group, and the core keeps what most turns use.
func TestPureLookupGroups(t *testing.T) {
	set := pureSet()
	seen := map[string]bool{}
	for _, g := range pureLookupGroups {
		for _, n := range g.Tools {
			if !toolSent(set, n) {
				t.Fatalf("group %s names %s, which isn't sent", g.Name, n)
			}
			if seen[n] {
				t.Fatalf("%s in two groups", n)
			}
			seen[n] = true
		}
	}
	for _, core := range []string{pureShellName, "file_read", "file_write", "file_edit", "web_search", "fetch_page", "recall", "remember", "browser_open", "browser_read"} {
		if seen[core] {
			t.Fatalf("%s must stay in the core", core)
		}
	}
	for _, waits := range []string{pureViewName, "doc_read", "write_skill", "add_model_program", "browser_steps"} {
		if !seen[waits] {
			t.Fatalf("%s must wait for find_tools", waits)
		}
	}
}

// On: the core, then find_tools, and nothing that waits; far fewer bytes; the core is a byte-for-byte prefix of the
// full set's order, and loading a group only adds after find_tools.
func TestPureLookupOffer(t *testing.T) {
	lookupOn(t)
	set := pureSet()
	s := &session{}
	offer := pureOffer(s, set)
	names := lookNames(offer)
	if names[len(names)-1] != pureFindName {
		t.Fatalf("find_tools not last: %v", names)
	}
	for _, n := range names {
		if pureLookupGroupOf(n) >= 0 {
			t.Fatalf("%s sent before it was loaded", n)
		}
	}
	full, _ := json.Marshal(set)
	lean, _ := json.Marshal(offer)
	if len(lean)*100/len(full) > 40 || len(offer) > 20 {
		t.Fatalf("lookup sends %d tools, %d of %d bytes; expected at most 20 tools and 60%% fewer bytes", len(offer), len(lean), len(full))
	}
	t.Logf("tools %d -> %d, bytes %d -> %d", len(set), len(offer), len(full), len(lean))
	if out := pureFindRun(s, set, `{"group":"media"}`); out != "Loaded for this turn: media." {
		t.Fatalf("load: %q", out)
	}
	after := pureOffer(s, set)
	pre, _ := json.Marshal(offer)
	post, _ := json.Marshal(after[:len(offer)])
	if string(pre) != string(post) || lookNames(after)[len(offer)] != pureMediaName || len(after) != len(offer)+1 {
		t.Fatalf("a load must only append: %v", lookNames(after))
	}
	// find_tools is the same bytes call after call.
	f1, _ := json.Marshal(pureFindTool(set))
	f2, _ := json.Marshal(pureFindTool(set))
	if string(f1) != string(f2) || len(f1) > 1200 { // twelve groups, each with what it is for
		t.Fatalf("find_tools schema %d bytes", len(f1))
	}
}

func TestPureFindRun(t *testing.T) {
	set := pureSet()
	for _, c := range []struct{ args, want string }{
		{`{"group":"browser"}`, "Loaded for this turn: browser_click, browser_type, browser_screenshot, browser_api, browser_close, browser_media, browser_swipe, browser_watch, browser_tabs, browser_steps."},
		{`{"group":"Request_Secret"}`, "Loaded for this turn: request_secret, list_secrets, update_secret, remove_secret."},
		{`{"group":"play some music"}`, "Loaded for this turn: media."},
		{`{"query":"stop the long job"}`, "Loaded for this turn: job_input, job_stop."},
		{`{"group":"click the button on the page"}`, "Loaded for this turn: browser_click"},
		{`{"group":"zzz qqq"}`, "No group matches zzz qqq. Groups: browser, documents, skills, views, programs, secrets, jobs, media, status, install, forget, extras."},
		{`{}`, "Not run: the call had no group."},
		{`nope`, "Not run: the arguments weren't valid JSON."},
	} {
		s := &session{}
		if out := pureFindRun(s, set, c.args); !strings.HasPrefix(out, c.want) {
			t.Fatalf("%s: %q", c.args, out)
		}
	}
	s := &session{}
	pureFindRun(s, set, `{"group":"forget"}`)
	if out := pureFindRun(s, set, `{"group":"forget"}`); out != "Already loaded: forget." || len(s.found) != 1 {
		t.Fatalf("twice: %q %v", out, s.found)
	}
	// A set without a group's tools doesn't offer it.
	if out := pureFindRun(&session{}, pureWebSet(), `{"group":"browser"}`); strings.HasPrefix(out, "Loaded") {
		t.Fatalf("offered a group the set lacks: %q", out)
	}
}

// A real turn: step 1 has no media, the model loads it, step 2 has it and the call runs; the next turn starts
// with the core again.
func TestPureLookupTurn(t *testing.T) {
	lookupOn(t)
	a, s, _ := pureViewApp(t, "full")
	var steps [][]string
	n := 0
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		steps = append(steps, lookNames(tl))
		switch n {
		case 1:
			return &llm.Result{ToolCalls: []llm.ToolCall{viewCall(pureFindName, `{"group":"media"}`)}, Finish: "tool_calls"}, nil
		case 2:
			return &llm.Result{ToolCalls: []llm.ToolCall{viewCall(pureMediaName, `{"kind":"music","action":"now"}`)}, Finish: "tool_calls"}, nil
		}
		return &llm.Result{Text: "Nothing is playing."}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "what's playing?"})
	a.run(context.Background(), s)
	if len(steps) != 3 || toolNamed(steps[0], pureMediaName) || !toolNamed(steps[1], pureMediaName) {
		t.Fatalf("steps %v", steps)
	}
	for _, m := range s.hist {
		if m.Role == "tool" && strings.Contains(m.Content, "no tool called") {
			t.Fatalf("a call was refused: %q", m.Content)
		}
	}
	n, steps = 2, nil // next turn: answer at once
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "thanks"})
	a.run(context.Background(), s)
	if len(steps) != 1 || toolNamed(steps[0], pureMediaName) {
		t.Fatalf("next turn kept the group: %v", steps)
	}
}
