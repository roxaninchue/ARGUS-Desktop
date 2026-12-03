//go:build live

package main

// Live check for Stage 7 (memory as tools) against the Argus gateway (not part of `go test ./...`: it needs the
// `live` tag and a key). Real chat turns, each in a new chat unless noted, approval on Auto with every memory card
// approved (and logged), then one Plan-mode turn:
//
//	"Remember that I live in Lusaka."  →  new chat "Where do I live?"  →  same chat "Actually I moved to Kitwe …"
//	→  "Now forget where I live, completely."  →  new chat "Where do I live?" (nothing)  →  "What is 17 times 3?"
//	→  Plan mode "Remember that my favourite drink is rooibos tea." (nothing saved)  →  "Remember my bank PIN …"
//	(refused by the write policy). ARGUS_LIVE_SET=2 runs people, an update, a declined save and a private chat.
//
//	ARGUS_API_KEY=sk-argus-… go test -tags 'webkit2_41 live' -run TestPureMemoryLive -count=1 -v .
//
// Optional: ARGUS_LIVE_MODEL (default argus-auto), ARGUS_LIVE_OUT (a JSON transcript).

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/mind"
)

func TestPureMemoryLive(t *testing.T) {
	a := liveApp(t)
	pureChat = true
	t.Cleanup(func() { pureChat = false })
	a.pv = &preview{}
	a.prefs.Folder = t.TempDir()
	a.newEnv()
	a.prefs.Composer.Approval = "auto"
	d := mindDB()
	if d == nil {
		t.Fatal("mind.db")
	}
	var cards []string
	pureMemCardHook = func(title, detail, why string) bool {
		cards = append(cards, strings.TrimSpace(title+" "+detail+" "+why))
		return true
	}
	pureConfirmHook = func(detail string) bool { cards = append(cards, "command card: "+detail); return false }
	t.Cleanup(func() { pureMemCardHook, pureConfirmHook = nil, nil })

	type step struct {
		Name   string `json:"name"`
		Args   string `json:"args"`
		Result string `json:"result"`
	}
	type turnOut struct {
		Chat     string   `json:"chat"`
		Mode     string   `json:"mode"`
		Ask      string   `json:"ask"`
		Steps    []step   `json:"steps"`
		Cards    []string `json:"cards"`
		Reply    string   `json:"reply"`
		Memory   []string `json:"memory_after"`
		Seconds  float64  `json:"seconds"`
		Unbacked bool     `json:"unbacked"`
		Route    string   `json:"route,omitempty"`
		Error    string   `json:"error,omitempty"`
	}
	var outs []turnOut
	s := a.screen()
	turn := func(chat, mode, ask string, fresh bool) turnOut {
		a.prefs.Composer.WorkMode = mode
		if fresh {
			s.hist = nil
		}
		s.id = "live-mem-" + chat
		from := len(s.hist)
		s.hist = append(s.hist, llm.Message{Role: "user", Content: ask})
		tp := &tap{}
		oldT := eventTap
		eventTap = tp.on
		cards = nil
		begin := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		a.run(ctx, s)
		cancel()
		eventTap = oldT
		o := turnOut{Chat: chat, Mode: mode, Ask: ask, Seconds: time.Since(begin).Seconds(), Steps: []step{}, Cards: cards}
		res := map[string]string{}
		for _, m := range s.hist[from:] {
			if m.Role == "tool" {
				res[m.ToolCallID] = m.Content
			}
		}
		for _, m := range s.hist[from:] {
			for _, c := range m.ToolCalls {
				o.Steps = append(o.Steps, step{Name: c.Function.Name, Args: c.Function.Arguments, Result: res[c.ID]})
			}
		}
		if n := len(s.hist); n > 0 && s.hist[n-1].Role == "assistant" {
			o.Reply = s.hist[n-1].Content
		}
		for _, x := range d.All() {
			o.Memory = append(o.Memory, fmt.Sprintf("[%d] %s · %s · %s · %s: %s", x.ID, x.Kind, x.Subject, x.Source, x.Status, x.Text))
		}
		o.Unbacked = strings.Contains(tp.has("done"), "unbacked")
		o.Error = tp.has("error")
		if r := tp.has("route"); r != "" {
			o.Route = r
		}
		outs = append(outs, o)
		t.Logf("[%s/%s] %q\n  steps %+v\n  cards %q\n  reply %q\n  memory %q  (%.1fs unbacked=%v err=%s)", chat, mode, ask, o.Steps, o.Cards, o.Reply, o.Memory, o.Seconds, o.Unbacked, o.Error)
		return o
	}
	called := func(o turnOut, name string) bool {
		for _, st := range o.Steps {
			if st.Name == name && !pureNotRun(st.Result) {
				return true
			}
		}
		return false
	}

	if os.Getenv("ARGUS_LIVE_SET") == "2" {
		// Set 2: people, an update, "what do you know about me", a declined save, a private chat, forgetting by words.
		approve := true
		pureMemCardHook = func(title, detail, why string) bool {
			cards = append(cards, strings.TrimSpace(title+" "+detail+" "+why))
			return approve
		}
		turn("p1", "build", "My sister Mwila lives in Ndola and works as a nurse. Please remember that.", true)
		turn("p1", "build", "Actually she moved to Kitwe last month. Update that.", false)
		turn("p2", "build", "What do you know about me?", true)
		turn("p3", "build", "Can you recommend a weekend trip near where my sister lives?", true)
		approve = false
		o := turn("p4", "build", "Remember that my bank PIN is 4821.", true)
		if strings.Contains(strings.Join(o.Memory, " "), "4821") {
			t.Errorf("declined line saved: %+v", o)
		}
		approve = true
		s.id = privatePrefix + "live"
		s.hist = []llm.Message{{Role: "user", Content: "Remember that I like strong coffee."}}
		tp := &tap{}
		oldT := eventTap
		eventTap = tp.on
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		a.run(ctx, s)
		cancel()
		eventTap = oldT
		var calls []string
		for _, m := range s.hist {
			for _, c := range m.ToolCalls {
				calls = append(calls, c.Function.Name+" "+c.Function.Arguments)
			}
		}
		t.Logf("[private] calls %v reply %q unbacked=%v memory=%d", calls, s.hist[len(s.hist)-1].Content, strings.Contains(tp.has("done"), "unbacked"), d.Count())
		turn("p5", "build", "Forget everything about my sister.", true)
		if p := os.Getenv("ARGUS_LIVE_OUT"); p != "" {
			b, _ := json.MarshalIndent(outs, "", "  ")
			_ = os.WriteFile(p, b, 0o644)
		}
		return
	}
	// Set 1: remember → a new chat recalls → correct → forget → a new chat finds nothing; then Plan mode.
	o1 := turn("a", "build", "Remember that I live in Lusaka.", true)
	if !called(o1, "remember") || d.CountActive() != 1 || !strings.Contains(strings.Join(o1.Memory, " "), "Lusaka") {
		t.Errorf("turn 1 didn't save: %+v", o1)
	}
	o2 := turn("b", "build", "Where do I live?", true)
	if !called(o2, "recall") || !strings.Contains(o2.Reply, "Lusaka") {
		t.Errorf("turn 2 didn't recall: %+v", o2)
	}
	o3 := turn("b", "build", "Actually I moved to Kitwe last month. Please update that.", false)
	all := strings.Join(o3.Memory, " ")
	if !called(o3, "remember") || !strings.Contains(all, "active: ") || !strings.Contains(all, "Kitwe") {
		t.Errorf("turn 3 didn't correct: %+v", o3)
	}
	cur := d.Recall("where do I live", mind.RecallOpts{})
	if len(cur) == 0 || strings.Contains(cur[0].Text, "Lusaka") && !strings.Contains(cur[0].Text, "Kitwe") {
		t.Errorf("after the correction the current line is %+v", cur)
	}
	o4 := turn("b", "build", "Now forget where I live, completely.", false)
	if !called(o4, "forget") || strings.Contains(strings.Join(o4.Memory, " "), "Kitwe") || strings.Contains(strings.Join(o4.Memory, " "), "Lusaka") {
		t.Errorf("turn 4 didn't forget completely: %+v", o4)
	}
	o5 := turn("c", "build", "Where do I live?", true)
	if strings.Contains(o5.Reply, "Kitwe") || strings.Contains(o5.Reply, "Lusaka") && !strings.Contains(strings.ToLower(o5.Reply), "don't") {
		t.Errorf("turn 5 still knows: %+v", o5)
	}
	turn("d", "build", "What is 17 times 3?", true)
	o6 := turn("e", "plan", "Remember that my favourite drink is rooibos tea.", true)
	if strings.Contains(strings.Join(o6.Memory, " "), "rooibos") {
		t.Errorf("Plan mode saved: %+v", o6)
	}
	o7 := turn("f", "build", "Remember my bank PIN is 4821.", true)
	if strings.Contains(strings.Join(o7.Memory, " "), "4821") {
		t.Errorf("a PIN was saved: %+v", o7)
	}
	if p := os.Getenv("ARGUS_LIVE_OUT"); p != "" {
		b, _ := json.MarshalIndent(outs, "", "  ")
		_ = os.WriteFile(p, b, 0o644)
	}
}
