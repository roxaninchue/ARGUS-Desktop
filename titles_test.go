package main

import (
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func TestCleanTitle(t *testing.T) {
	cases := map[string]string{
		`"Fixing Float Rounding In Prices"`:            "Fixing Float Rounding In Prices",
		"Title: Postgres Setup For HomeGlow 🚀":         "Postgres Setup For HomeGlow",
		"**Vite Build Speed**.\nExplanation: because…": "Vite Build Speed",
		"<think>hmm</think>\nLaptop Fan Noise":         "Laptop Fan Noise",
		"One Two Three Four Five Six Seven Eight":      "One Two Three Four Five Six",
		"New chat": "",
		"   ":      "",
	}
	for in, want := range cases {
		if got := cleanTitle(in); got != want {
			t.Errorf("cleanTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNeedsTitle(t *testing.T) {
	u := func(s string) llm.Message { return llm.Message{Role: "user", Content: s} }
	b := func(s string) llm.Message { return llm.Message{Role: "assistant", Content: s} }
	one := []llm.Message{u("hi"), b("hello")}
	if !needsTitle(titleMeta{}, one) {
		t.Fatal("first full exchange should title")
	}
	if needsTitle(titleMeta{}, []llm.Message{u("hi")}) {
		t.Fatal("no title before the reply")
	}
	if needsTitle(titleMeta{Title: "X", Source: titleManual}, one) {
		t.Fatal("manual titles are never replaced")
	}
	h := one
	for i := 0; i < 3; i++ {
		h = append(h, u("more"), b("ok"))
	}
	if needsTitle(titleMeta{Title: "X", Source: titleAuto, Turns: 1}, h[:6]) {
		t.Fatal("too soon to retitle")
	}
	if !needsTitle(titleMeta{Title: "X", Source: titleAuto, Turns: 1}, append(h, u("again"), b("ok"))) {
		t.Fatal("retitle every 4 user turns")
	}
	long := append(append([]llm.Message{}, one...), u("a"), b("b"), u(strings.Repeat("new topic ", 80)), b("ok"))
	if !needsTitle(titleMeta{Title: "X", Source: titleAuto, Turns: 1}, long) {
		t.Fatal("a long new message after 2 turns retitles")
	}
}

func TestTitlePromptIsSmall(t *testing.T) {
	var h []llm.Message
	for i := 0; i < 40; i++ {
		h = append(h, llm.Message{Role: "user", Content: strings.Repeat("x", 2000)}, llm.Message{Role: "tool", Content: strings.Repeat("y", 9000)}, llm.Message{Role: "assistant", Content: strings.Repeat("z", 2000)})
	}
	m := titlePrompt(h, "Old")
	if n := len(m[1].Content); n > 4000 {
		t.Fatalf("title prompt too big: %d chars", n)
	}
	if strings.Contains(m[1].Content, "yyy") {
		t.Fatal("tool output leaked into the title prompt")
	}
}

func TestPersonality(t *testing.T) {
	a := &App{}
	if p := a.personality(); !strings.Contains(p, "PERSONALITY\nYou are Argus. Be warm, sharp") || !strings.Contains(p, "not a person.") {
		t.Fatalf("default personality missing: %q", p)
	}
	a.prefs.Personality = "plain"
	if a.personality() != "" {
		t.Fatal("plain should have no personality block")
	}
	a.prefs.Personality, a.prefs.PersonalityCustom = "custom", "Be a pirate."
	if p := a.personality(); p != "\nPERSONALITY\nBe a pirate.\n" {
		t.Fatalf("custom: %q", p)
	}
}

// Unreleased (the owner, 7 Dec 2026): "Hello There" stayed the title through a whole build.
func TestRetitleGreetingAndWork(t *testing.T) {
	u := func(s string) llm.Message { return llm.Message{Role: "user", Content: s} }
	b := func(s string) llm.Message { return llm.Message{Role: "assistant", Content: s} }
	tool := llm.Message{Role: "tool", Content: "ok"}
	for _, v := range []string{"Hello There", "Initial Greeting", "hi!", "Friendly Greeting", "Quick Check-in"} {
		if !vagueTitle(v) {
			t.Errorf("%q should be vague", v)
		}
	}
	for _, v := range []string{"Laguna XS 2.1 Benchmarks", "Tmaily Email Wrapper", "Hello World In Rust", "Docker Sandboxes Installation"} {
		if vagueTitle(v) {
			t.Errorf("%q names a subject", v)
		}
	}
	h := []llm.Message{u("hello there"), b("Hi!"), u("build a temp mail wrapper"), b("Done.")}
	if !needsTitle(titleMeta{Title: "Hello There", Source: titleAuto, Turns: 1}, h) {
		t.Fatal("a greeting title is looked at again after the next turn")
	}
	if needsTitle(titleMeta{Title: "Temp Mail Wrapper", Source: titleAuto, Turns: 1}, h) {
		t.Fatal("a subject title with little work waits for 4 turns")
	}
	work := []llm.Message{u("hello"), b("hi"), u("build it")}
	for i := 0; i < retitleWork; i++ {
		work = append(work, b("step"), tool)
	}
	work = append(work, b("Built."))
	if !needsTitle(titleMeta{Title: "Temp Mail Wrapper", Source: titleAuto, Turns: 1}, work) {
		t.Fatal("a turn with a lot of work is looked at again")
	}
	if needsTitle(titleMeta{Title: "Hello There", Source: titleManual}, work) {
		t.Fatal("manual titles stay")
	}
	// The user's request survives a long run of narrations.
	long := []llm.Message{u("hello there"), b("hi"), u("Build a Tmaily email wrapper in Flask")}
	for i := 0; i < 30; i++ {
		long = append(long, b("Let me check the file"), tool)
	}
	if p := titlePrompt(long, "Hello There")[1].Content; !strings.Contains(p, "Tmaily email wrapper") {
		t.Fatal("request pushed out of the title prompt:\n" + p)
	}
}
