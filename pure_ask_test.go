package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// Interactive questions in the main chat (Unreleased, pure_ask.go): the chat's ask_user shows the shared card in the
// conversation, the turn waits on it, and the card's answers come back as the tool result, per question.

func askCall(id, args string) llm.ToolCall {
	var c llm.ToolCall
	c.ID, c.Type = id, "function"
	c.Function.Name = pureAskName
	c.Function.Arguments = args
	return c
}

// askTurn runs a turn whose first step calls ask_user with args. It returns the app, the session, the second model
// call's messages (once the turn ends), and a function that waits for the chat_question event.
type askRun struct {
	a      *App
	s      *session
	mu     sync.Mutex
	evs    map[string][]map[string]any
	calls  [][]llm.Message
	tools  [][]string
	system []string
}

func (r *askRun) event(name string) map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	if l := r.evs[name]; len(l) > 0 {
		return l[len(l)-1]
	}
	return nil
}

func (r *askRun) second() []llm.Message {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.calls) < 2 {
		return nil
	}
	return r.calls[1]
}

func startAskTurn(t *testing.T, mode, args string) *askRun {
	t.Helper()
	a, s, _ := pureToolApp(t, mode)
	s.id = "ask-chat" // a normal chat: its card shows on screen
	r := &askRun{a: a, s: s, evs: map[string][]map[string]any{}}
	eventTap = func(ev string, d any) {
		if m, ok := d.(map[string]any); ok && strings.HasPrefix(ev, "chat_question") {
			r.mu.Lock()
			r.evs[ev] = append(r.evs[ev], m)
			r.mu.Unlock()
		}
	}
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		r.mu.Lock()
		r.calls = append(r.calls, append([]llm.Message(nil), msgs...))
		var names []string
		for _, x := range tl {
			names = append(names, x.Function.Name)
		}
		r.tools = append(r.tools, names)
		r.system = append(r.system, msgs[0].Content)
		k := len(r.calls)
		r.mu.Unlock()
		if k == 1 {
			o.OnText("Two quick choices before I start.")
			return &llm.Result{Text: "Two quick choices before I start.", ToolCalls: []llm.ToolCall{askCall("q1", args)}, Finish: "tool_calls"}, nil
		}
		o.OnText("Done.")
		return &llm.Result{Text: "Done.", Finish: "stop"}, nil
	}
	if res := a.sendOn("set up the site", nil, false); res != "ok" {
		t.Fatalf("send: %q", res)
	}
	return r
}

func (r *askRun) waitQuestion(t *testing.T) map[string]any {
	t.Helper()
	var ev map[string]any
	if !waitFor(5*time.Second, func() bool { ev = r.event("chat_question"); return ev != nil }) {
		t.Fatal("no chat_question event")
	}
	return ev
}

func (r *askRun) waitEnd(t *testing.T) []llm.Message {
	t.Helper()
	if !waitFor(5*time.Second, func() bool { return !r.s.main().Busy() }) {
		t.Fatal("the turn didn't end")
	}
	return r.second()
}

func lastAskTool(msgs []llm.Message) llm.Message {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "tool" {
			return msgs[i]
		}
	}
	return llm.Message{}
}

const askTwo = `{"question":"Your site","questions":[{"id":"host","prompt":"Where should it run?","options":[{"label":"Netlify","description":"Free tier"},"Vercel"]},{"id":"color","prompt":"Main color?","options":["Blue","Green"],"allow_free_text":true}]}`

// ask -> event -> answer -> tool result: the card reaches the screen with its questions and the call's id, the turn
// waits, the answer comes back formatted per question, and the turn goes on with it.
func TestChatAskRoundTrip(t *testing.T) {
	r := startAskTurn(t, "ask", askTwo)
	ev := r.waitQuestion(t)
	qs, _ := ev["questions"].([]agents.AskQuestion)
	if len(qs) != 2 || ev["title"] != "Your site" || ev["call"] != "q1" || ev["conv"] != "ask-chat" || qs[0].Options[0].Description != "Free tier" {
		t.Fatalf("event: %+v", ev)
	}
	if !r.s.main().Busy() || r.second() != nil {
		t.Fatal("the turn didn't wait for the card")
	}
	// A chat reopened while the card waits shows it live again.
	if err := os.WriteFile(filepath.Join(convDir(), r.s.id+".json"), []byte(`{"id":"ask-chat"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r.a.mu.Lock()
	r.a.live[r.s.id] = r.s
	r.a.mu.Unlock()
	if c := r.a.OpenConversation(r.s.id); c.Asking == nil || c.Asking["id"] != ev["id"] || c.Asking["call"] != "q1" {
		t.Fatalf("reopened chat: running %v asking %+v", c.Running, c.Asking)
	}
	r.a.AnswerAgent(ev["id"].(string), `{"answers":[{"id":"host","choice":"Netlify"},{"id":"color","text":"Teal"}]}`)
	second := r.waitEnd(t)
	m := lastAskTool(second)
	if m.ToolCallID != "q1" || m.Name != pureAskName {
		t.Fatalf("tool result: %+v", m)
	}
	if !strings.Contains(m.Content, "The user answered 2 questions:") || !strings.Contains(m.Content, `host ("Where should it run?"): chose option "Netlify"`) ||
		!strings.Contains(m.Content, `color ("Main color?"): typed their own answer "Teal"`) {
		t.Fatalf("result: %q", m.Content)
	}
	// The saved history keeps the call and its answer: how the card is drawn again, answered, on reload.
	r.a.mu.Lock()
	h := append([]llm.Message(nil), r.s.hist...)
	asking := r.s.asking
	r.a.mu.Unlock()
	found := false
	for i, x := range h {
		if len(x.ToolCalls) == 1 && x.ToolCalls[0].Function.Name == pureAskName && i+1 < len(h) && h[i+1].ToolCallID == "q1" && strings.Contains(h[i+1].Content, "Netlify") {
			found = true
		}
	}
	if !found || asking != nil {
		t.Fatalf("history %+v asking %+v", h, asking)
	}
	if r.event("chat_question_gone") != nil {
		t.Fatal("an answered card was folded as gone")
	}
	// The chat sends ask_user and says what it is for.
	if !toolNamed(r.tools[0], pureAskName) || !strings.Contains(r.system[0], pureAskLine) || !strings.Contains(r.system[0], "goes on an ask_user card") {
		t.Fatalf("tools %v / system %q", r.tools[0], r.system[0])
	}
}

// The old shape still reads as it always did.
func TestChatAskLegacy(t *testing.T) {
	r := startAskTurn(t, "ask", `{"question":"Which branch?","choices":["main","dev"]}`)
	ev := r.waitQuestion(t)
	if ev["question"] != "Which branch?" || len(ev["choices"].([]string)) != 2 {
		t.Fatalf("event: %+v", ev)
	}
	r.a.AnswerAgent(ev["id"].(string), "dev")
	if m := lastAskTool(r.waitEnd(t)); m.Content != "The user answered: dev" {
		t.Fatalf("result: %q", m.Content)
	}
}

// Stop while the card waits: the turn ends, the card is told it's gone, and the call's result says it wasn't answered.
func TestChatAskStop(t *testing.T) {
	r := startAskTurn(t, "ask", askTwo)
	ev := r.waitQuestion(t)
	r.a.Stop()
	if !waitFor(5*time.Second, func() bool { return !r.s.main().Busy() }) {
		t.Fatal("Stop didn't end the turn")
	}
	g := r.event("chat_question_gone")
	if g == nil || g["id"] != ev["id"] || g["why"] != "stopped" {
		t.Fatalf("gone: %+v", g)
	}
	r.a.mu.Lock()
	h := append([]llm.Message(nil), r.s.hist...)
	r.a.mu.Unlock()
	if m := lastAskTool(h); m.ToolCallID != "q1" || m.Content != pureAskStopped || !pureNotRun(m.Content) {
		t.Fatalf("result: %+v", m)
	}
	if r.second() != nil {
		t.Fatal("the model was called again after Stop")
	}
	r.a.mu.Lock()
	_, waiting := r.a.questions[ev["id"].(string)]
	r.a.mu.Unlock()
	if waiting {
		t.Fatal("the question is still registered")
	}
	r.a.AnswerAgent(ev["id"].(string), `{"answers":[]}`) // a late answer goes nowhere and doesn't block
}

// A message sent while the card waits ends the wait: the card folds, the result says the user wrote instead, and the
// message joins the turn right after it, so the model reads it as the answer.
func TestChatAskNewMessage(t *testing.T) {
	r := startAskTurn(t, "ask", askTwo)
	ev := r.waitQuestion(t)
	if res := r.a.sendOn("use vercel, blue", nil, false); res != "steered" {
		t.Fatalf("mid-turn send: %q", res)
	}
	second := r.waitEnd(t)
	if g := r.event("chat_question_gone"); g == nil || g["id"] != ev["id"] || g["why"] != "message" {
		t.Fatalf("gone: %+v", g)
	}
	if len(second) < 2 {
		t.Fatalf("second call: %+v", second)
	}
	if m := second[len(second)-1]; m.Role != "user" || m.Content != "use vercel, blue" {
		t.Fatalf("the message isn't what the model reads next: %+v", m)
	}
	if m := second[len(second)-2]; m.ToolCallID != "q1" || m.Content != pureAskSteered {
		t.Fatalf("result: %+v", m)
	}
}

// Full access: the user is away, so the card isn't shown and the call gets the away-reply, as an agent's does.
func TestChatAskAutopilot(t *testing.T) {
	// Full access still shows the card (Finn, 15 Dec 2026); unanswered within askAwayWait, the turn decides and goes on.
	old := askAwayWait
	askAwayWait = 300 * time.Millisecond
	t.Cleanup(func() { askAwayWait = old })
	r := startAskTurn(t, "autopilot", askTwo)
	second := r.waitEnd(t)
	if m := lastAskTool(second); m.Content != AutoReply {
		t.Fatalf("result: %q", m.Content)
	}
	if r.event("chat_question") == nil {
		t.Fatal("no card was shown in Full access")
	}
	if g := r.event("chat_question_gone"); g == nil {
		t.Fatal("the unanswered card wasn't folded")
	}
}

// A call with nothing to ask comes back as a fact the model can fix, and shows nothing.
func TestChatAskNeedsAQuestion(t *testing.T) {
	r := startAskTurn(t, "ask", `{}`)
	second := r.waitEnd(t)
	if m := lastAskTool(second); !strings.HasPrefix(m.Content, "Not asked: write the question") {
		t.Fatalf("result: %q", m.Content)
	}
	if r.event("chat_question") != nil {
		t.Fatal("an empty card was shown")
	}
}

// ask_user goes only where someone can answer: not to a background shadow turn or an agent's stand-in chat, and not
// twice; time waiting on the card isn't the turn's work.
func TestChatAskOffered(t *testing.T) {
	a := testApp(t)
	base := []llm.Tool{pureShellTool()}
	if got := a.withAskTool(&session{id: "c"}, base); !toolSent(got, pureAskName) {
		t.Fatal("a chat has no ask_user")
	}
	if got := a.withAskTool(&session{id: "c", bg: &bgSink{}}, base); toolSent(got, pureAskName) {
		t.Fatal("a background shadow turn got ask_user")
	}
	if got := a.withAskTool(&session{id: agentConv("x")}, base); toolSent(got, pureAskName) {
		t.Fatal("an agent's chat got ask_user")
	}
	if got := a.withAskTool(&session{id: "c"}, nil); len(got) != 0 {
		t.Fatal("a chat with no tools got ask_user")
	}
	twice := a.withAskTool(&session{id: "c"}, a.withAskTool(&session{id: "c"}, base))
	if len(twice) != 2 {
		t.Fatalf("ask_user twice: %d tools", len(twice))
	}
	if pureAskVoiceFor([]string{pureShellName}) != "" || pureAskVoiceFor([]string{pureAskName}) != pureAskVoice {
		t.Fatal("the card's line rides only with ask_user")
	}
	low := strings.ToLower(pureAskVoice)
	for _, w := range []string{"never", "don't", "must", "always", "should", "please"} {
		if strings.Contains(low, w) {
			t.Errorf("an instruction (%q), not a fact: %q", w, pureAskVoice)
		}
	}
	// An agent's line keeps its own card.
	if !strings.Contains(pureAskTaskLine, "this task's card") || strings.Contains(pureAskLine, "task") {
		t.Fatal("ask_user's clauses")
	}
}
