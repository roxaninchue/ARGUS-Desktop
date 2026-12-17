package main

import (
	"context"
	"fmt"
	"github.com/lacksonkapapahue/argus-desktop/internal/privacy"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/config"

	"github.com/lacksonkapapahue/argus-desktop/internal/cloud"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/persona"
)

// The agent-loop tests pin the full loop; pure mode is switched on only in the tests below.
func init() { pureChat = false }

func TestPureHistory(t *testing.T) {
	h := []llm.Message{
		{Role: "system", Content: "persona"},
		{Role: "assistant", Content: "an earlier chat's last words"},
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "", ToolCalls: []llm.ToolCall{{ID: "1"}}},
		{Role: "tool", Content: "result", ToolCallID: "1"},
		{Role: "assistant", Content: "hello"},
		{Role: "user", Content: "one"},
		{Role: "user", Content: "two"},
	}
	got := pureHistory(h)
	if len(got) != 3 || got[0].Content != "hi" || got[1].Content != "hello" || got[2].Content != "one\n\ntwo" {
		t.Fatalf("pureHistory = %+v", got)
	}
	for _, m := range got {
		if len(m.ToolCalls) != 0 || m.Role == "system" || m.Role == "tool" {
			t.Fatalf("left in: %+v", m)
		}
	}
}

// A pure turn: one call, no tools, only the name-and-date line before the conversation, the reply streamed and saved as it came.
func TestRunPureSendsOnlyTheConversation(t *testing.T) {
	pureChat = true
	t.Cleanup(func() { pureChat = false })
	a := testApp(t)
	a.pv = &preview{}
	a.prefs.Folder = t.TempDir()
	a.newEnv()
	pureToolsHook = func() []llm.Tool { return nil } // a model with no tools: this test is the plain-chat turn
	t.Cleanup(func() { pureToolsHook = nil })
	n := 0
	var gotMsgs []llm.Message
	var gotTools []llm.Tool
	oldC, oldT := completeTurn, eventTap
	tp := &tap{}
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		gotMsgs, gotTools = msgs, tl
		o.OnText("I don't know Muse Wonder.")
		return &llm.Result{Text: "I don't know Muse Wonder.", Finish: "stop"}, nil
	}
	eventTap = tp.on
	t.Cleanup(func() { completeTurn, eventTap = oldC, oldT })
	s := a.screen()
	s.id = privatePrefix + "pure"
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "Which is stronger: Muse Spark 1.3 or Muse Wonder?"})
	a.run(context.Background(), s)
	if n != 1 || tp.has("done") == "" || tp.has("error") != "" {
		t.Fatalf("calls %d evs %v", n, tp.evs)
	}
	// 0.29.2: the one thing added is a system line: the name, then the date and time.
	if len(gotTools) != 0 || len(gotMsgs) != 2 || gotMsgs[0].Role != "system" || !strings.HasPrefix(gotMsgs[0].Content, pureIdentity+" "+pureVoice+" "+pureNoTools+" Current date and time: ") || gotMsgs[1].Role != "user" {
		t.Fatalf("sent tools %d msgs %+v", len(gotTools), gotMsgs)
	}
	if last := s.hist[len(s.hist)-1]; last.Role != "assistant" || last.Content != "I don't know Muse Wonder." {
		t.Fatalf("saved %+v", last)
	}
}

func TestRunawayTail(t *testing.T) {
	prose := ""
	for i := 0; i < 200; i++ {
		prose += fmt.Sprintf("Line %d says something different. ", i)
	}
	if n := runawayTail(prose); n != 0 {
		t.Fatalf("prose flagged as a loop (%d)", n)
	}
	head := "| Step | Example (`s = \"A man  \t  a plan"
	loop := head + strings.Repeat("\n   \t  ", 400)
	n := runawayTail(loop)
	if n == 0 {
		t.Fatal("whitespace loop not caught")
	}
	if kept := loop[:len(loop)-n]; !strings.HasPrefix(kept, head) || len(kept) > len(head)+20 {
		t.Fatalf("kept %q", kept)
	}
	if runawayTail(strings.Repeat("ab", 100)) != 0 {
		t.Fatal("short run flagged")
	}
}

// 0.29.2: one system line, the name first, then the date.
func TestPureSystem(t *testing.T) {
	loc := time.FixedZone("CAT", 2*3600)
	m := pureSystem([]llm.Message{{Role: "user", Content: "hi"}}, time.Date(2026, 12, 2, 2, 3, 0, 0, loc))
	want := "You are Argus, an AI assistant in the Argus app. " + pureVoice + " No tools are connected in this chat: you can't run commands, read or write files, open websites or see the user's screen. Current date and time: Wednesday, 2 December 2026, 02:03 CAT (UTC+02:00)."
	if len(m) != 2 || m[0].Role != "system" || m[0].Content != want || m[1].Role != "user" || m[1].Content != "hi" {
		t.Fatalf("%+v", m)
	}
	if !strings.HasPrefix(m[0].Content, "You are "+brand.NAME+", an AI assistant in the "+brand.NAME+" app.") {
		t.Fatalf("identity sentence not first: %q", m[0].Content)
	}
	if !strings.Contains(m[0].Content, "Current date and time: ") {
		t.Fatalf("no date line: %q", m[0].Content)
	}
	n := 0
	for _, x := range m {
		if x.Role == "system" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d system messages, want 1", n)
	}
}

// 0.29.2: the system line names no person, provider or model.
func TestPureSystemNamesNoOneElse(t *testing.T) {
	line := strings.ToLower(pureSystem(nil, time.Now())[0].Content)
	if privacy.LeaksOwner(line) {
		t.Errorf("system line names the owner: %q", line)
	}
	banned := []string{"blazeinchue", strings.ToLower(brand.MAKER), "owner", "developer", "created by", "made by",
		"glm", "z.ai", "zhipu", "openai", "gpt", "chatgpt", "anthropic", "claude", "google", "gemini", "gemma", "meta", "llama",
		"mistral", "deepseek", "qwen", "alibaba", "moonshot", "kimi", "xai", "grok", "cohere", "microsoft", "phi-", "groq",
		"cerebras", "openrouter", "nvidia", "minimax", "blaze"}
	for _, b := range banned {
		if strings.Contains(line, b) {
			t.Errorf("system line mentions %q: %q", b, line)
		}
	}
}

// 0.29.1: a reply stuck in a loop is cut: the call stops, the repeats leave the screen, the words before them stay.
func TestRunPureStopsARunawayReply(t *testing.T) {
	pureChat = true
	t.Cleanup(func() { pureChat = false })
	a := testApp(t)
	oldC, oldT := completeTurn, eventTap
	tp := &tap{}
	stopped := false
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		o.OnText("Here it is:\n| a | b |")
		for i := 0; i < 5000; i++ {
			if ctx.Err() != nil {
				stopped = true
				return nil, ctx.Err()
			}
			o.OnText("\n   \t   ")
		}
		return &llm.Result{Text: "never"}, nil
	}
	eventTap = tp.on
	t.Cleanup(func() { completeTurn, eventTap = oldC, oldT })
	s := a.screen()
	s.id = privatePrefix + "loop"
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "palindrome please"})
	a.run(context.Background(), s)
	if !stopped || tp.has("retract") == "" || tp.has("done") == "" || tp.has("error") != "" {
		t.Fatalf("stopped %v evs %v", stopped, tp.evs)
	}
	if last := s.hist[len(s.hist)-1]; last.Role != "assistant" || last.Content != "Here it is:\n| a | b |" {
		t.Fatalf("saved %q", last.Content)
	}
}

// 0.30.1: an old agent turn keeps only its final answer. The narration of its tool steps goes with the calls, so the
// model never reads itself claiming work with nothing behind it (live, 2 Dec 2026: "All four checks pass. The game
// is ready at ~/Projects/snake-game/index.html" in a chat with no tools).
func TestPureHistoryDropsToolStepNarration(t *testing.T) {
	call := func(id string) []llm.ToolCall {
		c := llm.ToolCall{ID: id}
		c.Function.Name = "write_file"
		return []llm.ToolCall{c}
	}
	h := []llm.Message{
		{Role: "user", Content: "make a snake game"},
		{Role: "assistant", Content: "Let me write it.", ToolCalls: call("a")},
		{Role: "tool", ToolCallID: "a", Content: "wrote 9 KB"},
		{Role: "assistant", Content: "Reading it back to check it landed clean:", ToolCalls: call("b")},
		{Role: "tool", ToolCallID: "b", Content: "<!DOCTYPE html>…"},
		{Role: "assistant", Content: "Done: ~/Projects/snake-game/index.html."},
		{Role: "user", Content: "thanks"},
		{Role: "assistant", Content: "Enjoy."},
	}
	got := pureHistory(h)
	if len(got) != 4 || got[1].Content != "Done: ~/Projects/snake-game/index.html." || got[3].Content != "Enjoy." {
		t.Fatalf("%+v", got)
	}
	for _, m := range got {
		if strings.Contains(m.Content, "Let me write it") || strings.Contains(m.Content, "Reading it back") || len(m.ToolCalls) > 0 {
			t.Fatalf("tool-step narration kept: %+v", got)
		}
	}
	// A turn that ended on a tool step (stopped mid-run) leaves nothing of the model's that claims work.
	got = pureHistory([]llm.Message{{Role: "user", Content: "go"}, {Role: "assistant", Content: "Running the tests now.", ToolCalls: call("c")}, {Role: "user", Content: "and?"}})
	if len(got) != 1 || got[0].Role != "user" || !strings.Contains(got[0].Content, "go") || !strings.Contains(got[0].Content, "and?") {
		t.Fatalf("%+v", got)
	}
}

func TestPureSystemSaysNoTools(t *testing.T) {
	line := pureSystem(nil, time.Now())[0].Content
	for _, w := range []string{"No tools are connected", "run commands", "read or write files", "open websites", "see the user's screen"} {
		if !strings.Contains(line, w) {
			t.Fatalf("missing %q: %q", w, line)
		}
	}
	for _, w := range []string{"never", "don't", "must", "always", "should"} {
		if strings.Contains(strings.ToLower(line), w) {
			t.Fatalf("an instruction (%q), not a fact: %q", w, line)
		}
	}
}

// 0.39.1: the voice stays under its length cap, is a description and not rules, names nobody, and follows Settings ›
// Personality. The cap is 2000 since the voice review (2026-12-13); the tool-work part is in pureToolVoice.
func TestPureVoiceIsShort(t *testing.T) {
	if n := len(pureVoice); n > 2000 { // 800 until the mid-task line (2026-12-09); 900 until the voice review (2026-12-13)
		t.Fatalf("pureVoice is %d chars, keep it under 2000", n)
	}
	for _, w := range []string{"I'd be happy to help", "Could you provide the details?", "you make the plan", "asks only for what it can't work out"} {
		if !strings.Contains(pureVoice, w) {
			t.Fatalf("voice lost %q", w)
		}
	}
}

func TestPureVoiceFollowsPersonality(t *testing.T) {
	a := testApp(t)
	now := time.Now()
	line := func() string { return pureSystemVoice(nil, now, pureNoTools, a.pureVoiceFor())[0].Content }
	a.prefs.Personality = "default"
	if !strings.Contains(line(), pureVoice) {
		t.Fatalf("default has no voice: %q", line())
	}
	a.prefs.Personality = "plain"
	if l := line(); strings.Contains(l, "Argus talks") || !strings.HasPrefix(l, pureIdentity+" "+pureNoTools) {
		t.Fatalf("plain: %q", l)
	}
	a.prefs.Personality, a.prefs.PersonalityCustom = "custom", "  Dry, terse, British.  "
	if l := line(); !strings.HasPrefix(l, pureIdentity+" Dry, terse, British. "+pureNoTools) {
		t.Fatalf("custom: %q", l)
	}
	a.prefs.PersonalityCustom = " "
	if l := line(); !strings.HasPrefix(l, pureIdentity+" "+pureNoTools) {
		t.Fatalf("empty custom: %q", l)
	}
}

// 0.39.1: a real pure turn sends the voice in its one system message.
func TestRunPureSendsTheVoice(t *testing.T) {
	pureChat = true
	t.Cleanup(func() { pureChat = false })
	a := testApp(t)
	old := completeTurn
	var sys []string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		for _, m := range msgs {
			if m.Role == "system" {
				sys = append(sys, m.Content)
			}
		}
		o.OnText("Hi.")
		return &llm.Result{Text: "Hi."}, nil
	}
	t.Cleanup(func() { completeTurn = old })
	s := a.screen()
	s.id = privatePrefix + "voice"
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "hi"})
	a.run(context.Background(), s)
	if len(sys) == 0 || !strings.Contains(sys[0], "Argus talks like a sharp, warm friend") {
		t.Fatalf("system %q", sys)
	}
}

// Unreleased (5 Dec 2026): the signed-in user's first name is a fact in the pure system line; nothing when signed out.
func TestPureUserLine(t *testing.T) {
	a := testApp(t)
	if l := a.pureUserLine(); l != "" {
		t.Fatalf("signed out: %q", l)
	}
	a.cloud = &cloudState{user: &cloud.User{Name: "  Ada Mwale "}}
	if l := a.pureUserLine(); l != " The user's first name is Ada. Argus greets them by it when they say hello, then uses it now and then." {
		t.Fatalf("signed in: %q", l)
	}
	a.prefs.Personality = "plain"
	if l := a.pureUserLine(); l != " The user's first name is Ada." {
		t.Fatalf("plain: %q", l)
	}
}

// 2026-12-13 audit: the voice names nobody and sends no one looking for a name (the name and how it greets with it
// ride in pureUserLine), and the tool-work part (pureToolVoice) reaches the main chat only when tools are sent, with
// the default voice: never a chat with no tools, a background agent or a bot.
func TestPureToolVoiceOnlyWithTools(t *testing.T) {
	for _, w := range []string{"Ada", "by name", "Hold tight", "412", "Before a tool step", "none fits"} {
		if strings.Contains(pureVoice, w) {
			t.Errorf("pureVoice has %q", w)
		}
	}
	low := strings.ToLower(pureToolVoice)
	for _, w := range []string{"never", "don't", "must", "always", "should", "please", "only when", "use ", "try", "verify"} {
		if strings.Contains(low, w) {
			t.Errorf("an instruction (%q), not a fact: %q", w, pureToolVoice)
		}
	}
	if l := pureSystem(nil, time.Now())[0].Content; strings.Contains(l, pureToolVoice) || strings.Contains(l, "Before a tool step") {
		t.Fatalf("no-tools chat got the tool voice: %q", l)
	}
	a := testApp(t)
	if a.pureToolVoiceLine() != pureToolVoice {
		t.Fatal("default voice has no tool voice")
	}
	for _, p := range []string{"plain", "custom"} {
		a.prefs.Personality, a.prefs.PersonalityCustom = p, "Dry."
		if l := a.pureToolVoiceLine(); l != "" {
			t.Fatalf("%s: %q", p, l)
		}
	}
	ag, _, _ := agentApp(t, "auto", 2)
	if l := ag.agentSystemLine(&agents.Agent{Handle: "fix", Task: "fix it", Folder: ag.prefs.Folder}, time.Now()); strings.Contains(l, "Before a tool step") || strings.Contains(l, "none fits") {
		t.Fatalf("agent got the tool voice: %q", l)
	}
}

// 2026-12-15 review (item 8): the first reply after tool work over-talked (a recap of each step, a list of other things
// it could do, two offers). The tool voice says the reply is the result and at most one next-step offer, with an
// example that is exactly that; the plain voice still rules out a stock sign-off.
func TestPureReplyAfterToolsIsResultAndOneOffer(t *testing.T) {
	for _, w := range []string{"The reply after tool work is the result in a few lines and at most one offer of the next step", "no recap of each step", "no list of other things it could do"} {
		if !strings.Contains(pureToolVoice, w) {
			t.Errorf("tool voice lost %q", w)
		}
	}
	i := strings.Index(pureToolVoice, "(\"14 unread")
	if i < 0 {
		t.Fatal("no example reply")
	}
	ex := pureToolVoice[i : i+strings.Index(pureToolVoice[i:], "\")")]
	if strings.Count(ex, "?") != 1 || len(ex) > 140 {
		t.Errorf("the example is the result and one offer, short: %q", ex)
	}
	if !strings.Contains(pureVoice, "no stock closing offer") || !strings.Contains(pureVoice, "Shout if you need anything else") {
		t.Error("the plain voice still rules out a stock sign-off")
	}
}

// Benchmark 2026-12-15 #9 and #10: a plain page read ran a Python script first, and a result the page's text already
// showed got minutes of OCR, crops and proof screenshots. The tools line says, as facts of browser_read, that the read
// is the quicker way to see a page and that a read showing the result is its proof.
func TestPureBrowserReadIsTheCheck(t *testing.T) {
	line := pureToolsLine(pureTerm{Shell: "bash", OS: "Linux"}, pureBOpenName, pureBReadName, pureBClickName)
	for _, w := range []string{"quicker way to see what a page says than a script, a download or OCR", "a read that shows the expected result is its proof", "adds nothing to it"} {
		if !strings.Contains(line, w) {
			t.Errorf("tools line lacks %q", w)
		}
	}
	low := strings.ToLower(pureBReadFact)
	for _, w := range []string{"never", "don't", "must", "always", "should", "please", "verify"} {
		if strings.Contains(low, w) {
			t.Errorf("an instruction (%q), not a fact: %q", w, pureBReadFact)
		}
	}
}

// 2026-12-17: a hello is answered naturally. No stock ready line or quoted greeting is left for the model to copy,
// in the pure voice, the name line or the bundled persona.
func TestHelloHasNoStockLine(t *testing.T) {
	a := testApp(t)
	a.cloud = &cloudState{user: &cloud.User{Name: "Ada"}}
	sys := persona.System()
	for _, s := range []string{pureVoice, a.pureUserLine(), sys} {
		for _, w := range []string{"Ready for your command", "Ready when you are", "Hey there"} {
			if strings.Contains(s, w) {
				t.Errorf("still has %q: %s", w, s)
			}
		}
	}
	if !strings.Contains(pureVoice, "natural hello") || !strings.Contains(sys, "greet back naturally") {
		t.Error("the hello lost its natural-reply line")
	}
}
