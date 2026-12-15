package notepad

import (
	"strings"
	"testing"
)

func session(turns ...[2]string) *Session {
	s := &Session{}
	for _, t := range turns {
		tn := NewTurn(t[0], s)
		tn.Summary = "Goal: " + t[0]
		s.Done(tn, t[1])
	}
	return s
}

const rocketNotes = `Standing: The user is Kofi. Work in ~/projects/argus. Use Microsoft text to speech for voices.
Topics: A sound of a SpaceX rocket launching into space, saved as rocket_launch.mp3.
Open: none`

// The owner's example: a rocket sound, then "make me a website". The site must not turn into a rocket site.
func TestWeighRocketThenWebsite(t *testing.T) {
	s := session([2]string{"Create an audio of a rocket flying into space", "Saved rocket_launch.mp3, 12 s"})
	s.Summarized(rocketNotes, SessionKeep)
	cases := []struct {
		ask  string
		tier string
	}{
		{"Make me a website for my bakery with a menu and opening hours", TierBackground},
		{"Make me a website", TierBackground},
		{"Now build a portfolio website", TierBackground},
		{"Make a website for the rocket launch sound", TierCarry},
		{"make it louder and add a countdown", TierCarry},
		{"Same again but longer", TierCarry},
		{"Another rocket sound, a smaller rocket this time", TierCarry},
		{"Can you make an audio of rain on a tin roof", TierConsult},
	}
	for _, c := range cases {
		w := Weigh(c.ask, s)
		if w.Tier != c.tier {
			t.Errorf("%q: %s (%.2f, %v), want %s", c.ask, w.Tier, w.Session, w.Why, c.tier)
		}
	}
}

func TestWeighFirstTurnAndBounds(t *testing.T) {
	if w := Weigh("make it louder", nil); w.Tier != TierBackground || w.Session != 0 {
		t.Fatalf("no session: %+v", w)
	}
	if w := Weigh("anything", &Session{}); w.Session != 0 {
		t.Fatalf("empty session: %+v", w)
	}
	s := session([2]string{"rocket rocket rocket sound", "ok"})
	s.Summarized(rocketNotes, 0)
	w := Weigh("make it the same rocket sound again, same rocket, match it, continue", s)
	if w.Session > 1 || w.Session < 0.6 {
		t.Fatalf("clamped: %+v", w)
	}
}

func TestKind(t *testing.T) {
	for in, want := range map[string]string{
		"Create an audio of a rocket":                 "audio",
		"make me a website":                           "web",
		"a three.js scene with a spinning cube":       "3d",
		"render a title card video for Argus":         "video",
		"design a logo":                               "image",
		"fix the bug in parser.go":                    "code",
		"hey how are you":                             "chat",
		"a website for the rocket sound":              "web",
		"turn this csv into a chart":                  "data",
		"write a cover letter as a pdf":               "doc",
		"Use Microsoft text to speech for a greeting": "audio",
	} {
		if got := Kind(in); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
}

func TestRenderByTier(t *testing.T) {
	s := session([2]string{"Create an audio of a rocket flying into space", "Saved rocket_launch.mp3"})
	s.Summarized(rocketNotes, SessionKeep)

	bg := NewTurn("Make me a website for my bakery", s)
	bg.Summary = "Goal: a bakery website\nDone when: menu and hours show"
	r := Render(s, bg)
	if !strings.Contains(r, "background") || !strings.Contains(r, "Microsoft text to speech") || !strings.Contains(r, "Don't carry earlier topics") {
		t.Fatalf("background keeps Standing and warns:\n%s", r)
	}
	if strings.Contains(r, "Topics:") || !strings.Contains(r, "Earlier topics, not part of this task: A sound of a SpaceX rocket") {
		t.Fatalf("background names topics only as not part of the task:\n%s", r)
	}
	if !strings.Contains(r, "Task note") || !strings.Contains(r, "menu and hours") {
		t.Fatalf("task note:\n%s", r)
	}

	carry := NewTurn("make it louder", s)
	r = Render(s, carry)
	if !strings.Contains(r, "(carry)") || !strings.Contains(r, "Topics: A sound of a SpaceX rocket") || strings.Contains(r, "Task note") {
		t.Fatalf("carry shows everything, and no task note before there is one:\n%s", r)
	}
	if Render(s, nil) != "" {
		t.Fatal("no turn, nothing")
	}
	// No session summary yet: only the task note.
	fresh := &Session{}
	tt := NewTurn("write a haiku", fresh)
	tt.Summary = "Goal: a haiku"
	if r := Render(fresh, tt); strings.Contains(r, "Session notes") || !strings.Contains(r, "Goal: a haiku") {
		t.Fatalf("fresh:\n%s", r)
	}
}

// Benchmark 2026-12-15 #12: the task note was printed in full in the chat before the first action. The model is
// told it is internal and to start with the first step.
func TestTaskNoteStaysInternal(t *testing.T) {
	tt := NewTurn("check the dynamic loading page", &Session{})
	tt.Summary = "Goal: the loaded text\nPlan: 1. open the page\nDone when: the text is read"
	r := Render(&Session{}, tt)
	for _, want := range []string{"It is internal", "never write it", "don't announce a plan", "start with the first step"} {
		if !strings.Contains(r, want) {
			t.Fatalf("missing %q:\n%s", want, r)
		}
	}
}

func TestSection(t *testing.T) {
	sum := "**Standing:** likes dark mode\nuses ~/work\n## Topics: rockets\nOpen: none"
	if got := Section(sum, "standing"); got != "likes dark mode\nuses ~/work" {
		t.Fatalf("standing %q", got)
	}
	if got := Section(sum, "Topics"); got != "rockets" {
		t.Fatalf("topics %q", got)
	}
	if Section(sum, "Open") != "" || Section(sum, "Missing") != "" {
		t.Fatal("none and missing are empty")
	}
}

func TestPadSummaryAndTrim(t *testing.T) {
	var p Pad
	for i := 0; i < 10; i++ {
		p.Add("step", strings.Repeat("x", 700))
	}
	p.Add("step", "   ")
	if len(p.Entries) != 10 || len(p.Entries[0].Text) > EntryMax+4 {
		t.Fatalf("add: %d entries, %d chars", len(p.Entries), len(p.Entries[0].Text))
	}
	if len(p.Fresh()) != 10 {
		t.Fatal("all fresh")
	}
	p.Summarized("sum", 4)
	if len(p.Entries) != 4 || len(p.Fresh()) != 0 || p.Summary != "sum" {
		t.Fatalf("trim: %d %d", len(p.Entries), len(p.Fresh()))
	}
	p.Add("check", "new")
	if f := p.Fresh(); len(f) != 1 || f[0].Text != "new" {
		t.Fatalf("fresh after: %+v", f)
	}
	p.SumAt = 99
	if len(p.Fresh()) != len(p.Entries) {
		t.Fatal("a bad SumAt resets")
	}
}

func TestSessionDoneAndAsks(t *testing.T) {
	s := &Session{}
	tn := NewTurn("Create an audio of a rocket flying into space", s)
	tn.Summary = "Goal: rocket audio\nDone when: 10 s of rumble"
	tn.Add("step", "run_shell ffmpeg … exit 0")
	if a := TaskNoteAsk(s, tn); !strings.Contains(a, "Request:\nCreate an audio") || !strings.Contains(a, "task note so far") || !strings.Contains(a, "exit 0") {
		t.Fatalf("task ask:\n%s", a)
	}
	s.Done(tn, "Saved rocket.mp3")
	if s.Turns != 1 || s.LastKind != "audio" || len(s.Kinds) != 1 || !strings.Contains(s.Entries[0].Text, "Outcome: Saved rocket.mp3") {
		t.Fatalf("done: %+v", s)
	}
	if a := SessionAsk(s); !strings.Contains(a, "New entries") || !strings.Contains(a, "rocket") {
		t.Fatalf("session ask:\n%s", a)
	}
	s.Summarized(rocketNotes, SessionKeep)
	tn2 := NewTurn("make me a website", s)
	if a := TaskNoteAsk(s, tn2); strings.Contains(a, "SpaceX") || !strings.Contains(a, "Microsoft") {
		t.Fatalf("a background task note sees Standing only:\n%s", a)
	}
	for i := 0; i < 25; i++ {
		s.Done(NewTurn("hi", s), "")
	}
	if len(s.Kinds) != 20 {
		t.Fatalf("kinds kept: %d", len(s.Kinds))
	}
	s.Done(nil, "x")
}

func TestCleanNote(t *testing.T) {
	if got := CleanNote("```\nSure! Here are the notes:\nStanding: x\nTopics: y\n```"); got != "Standing: x\nTopics: y" {
		t.Fatalf("%q", got)
	}
	if got := CleanNote("Goal: g"); got != "Goal: g" {
		t.Fatalf("%q", got)
	}
}

func TestLoadSave(t *testing.T) {
	dir := t.TempDir()
	s := session([2]string{"a rocket sound", "ok"})
	s.Summarized(rocketNotes, 0)
	if err := Save(dir, "conv/../x 1", s); err != nil {
		t.Fatal(err)
	}
	got := Load(dir, "conv/../x 1")
	if got.Turns != 1 || got.Summary != rocketNotes || got.LastKind != "audio" {
		t.Fatalf("load: %+v", got)
	}
	Remove(dir, "conv/../x 1")
	if Load(dir, "conv/../x 1").Turns != 0 {
		t.Fatal("removed")
	}
	if Load("", "x").Turns != 0 || Save("", "x", s) != nil {
		t.Fatal("no dir")
	}
}

func TestClip(t *testing.T) {
	if got := Clip("héllo", 2); got != "h…" {
		t.Fatalf("%q", got)
	}
	if Clip("abc", 5) != "abc" {
		t.Fatal()
	}
}

func TestDepth(t *testing.T) {
	for in, want := range map[string]string{
		"hi":                               DepthNone,
		"hey, how are you?":                DepthNone,
		"thanks!":                          DepthNone,
		"what's the capital of Peru":       DepthNone,
		"make a mock website for a bakery": DepthLight,
		"quick landing page for my app":    DepthLight,
		"Create an audio of a rocket flying into space":                          DepthLight,
		"rename these files to lowercase":                                        DepthLight,
		"Prove that there are infinitely many primes":                            DepthDeep,
		"derive the period of a pendulum with large amplitude":                   DepthDeep,
		"Explain the main result of the Harness2 paper and where its limits are": DepthDeep,
		"how does quantum tunnelling work in a scanning tunnelling microscope":   DepthDeep,
		"write a production ready rate limiter in Go":                            DepthDeep,
		"hi, can you prove the AM-GM inequality":                                 DepthDeep,
		"a quick proof sketch that sqrt 2 is irrational":                         DepthDeep,
		"just a simple physics demo page with a bouncing ball":                   DepthLight,
		"compute the eigenvalues of [[2,1],[1,2]]":                               DepthDeep,
	} {
		if got := Depth(in); got != want {
			t.Errorf("%q: %s, want %s (kind %s)", in, got, want, Kind(in))
		}
	}
}
