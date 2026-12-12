package main

import (
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/notepad"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

var testSkills = []tools.Skill{
	{Name: "debugging", Desc: "Find and fix the root cause of a bug, crash, failing test, wrong output or build error."},
	{Name: "deep-research", Desc: "Research a topic across many sources and write a cited report."},
	{Name: "landing-page-builder", Desc: "Build a landing page or one-page website with a real hero and styled buttons."},
	{Name: "off-one", Desc: "Fix bugs in tests", Off: true},
}

// The skill library is matched to the request locally: no model call, the best first, a skill turned off never.
func TestMatchSkills(t *testing.T) {
	h := matchSkills("The tests fail with a crash in the parser, find the bug and fix it", testSkills, 3)
	if len(h) == 0 || h[0].Name != "debugging" || h[0].Shared < skillStrong {
		t.Fatalf("debugging first: %+v", h)
	}
	for _, x := range h {
		if x.Name == "off-one" {
			t.Fatal("a skill turned off was matched")
		}
	}
	if h := matchSkills("Build me a landing page for my bakery", testSkills, 3); len(h) == 0 || h[0].Name != "landing-page-builder" {
		t.Fatalf("landing page: %+v", h)
	}
	if h := matchSkills("hi", testSkills, 3); len(h) != 0 {
		t.Fatalf("hi matched: %+v", h)
	}
}

func TestParseSkillReply(t *testing.T) {
	body := "1. Reproduce with the smallest command.\n2. Read the error bottom-up.\n3. Fix the root cause and add a regression test that fails before the fix."
	name, desc, tags, b, ok := parseSkillReply("name: go-race-fix\ndescription: Fix a data race in Go code\ntags: go, concurrency\nbody:\n" + body)
	if !ok || name != "go-race-fix" || desc != "Fix a data race in Go code" || len(tags) != 2 || b != body {
		t.Fatalf("%v %q %q %v %q", ok, name, desc, tags, b)
	}
	if _, _, _, _, ok := parseSkillReply("NONE"); ok {
		t.Fatal("NONE is no skill")
	}
	if _, _, _, _, ok := parseSkillReply("name: x-y\ndescription: d\ntags:\nbody:\ntoo short"); ok {
		t.Fatal("a body too short to be a playbook")
	}
}

// The ask for a skill carries the task note, the steps, the lessons and the outcome.
func TestNotesSkillAsk(t *testing.T) {
	tn := notepad.NewTurn("Derive the period of a simple pendulum", &notepad.Session{})
	tn.Summary = "Goal: period\nDone when: units"
	tn.Lessons = []string{"state the small-angle limit"}
	tn.Add("step", "run_code python → T = 2.006 s")
	a := notesSkillAsk(tn, "T = 2π√(L/g)")
	for _, w := range []string{"Kind of work: science", "Task note:", "run_code python", "small-angle", "Outcome:"} {
		if !strings.Contains(a, w) {
			t.Errorf("ask lacks %q:\n%s", w, a)
		}
	}
}

// load_skill and write_skill are in the set, named in the system line, and a private chat isn't sent write_skill.
func TestSkillToolsInTheSet(t *testing.T) {
	set := pureSet()
	if !toolSent(set, pureLoadSkillName) || !toolSent(set, pureWriteSkillName) {
		t.Fatal("skill tools not sent")
	}
	if toolSent(pureDropMemoryWrites(set), pureWriteSkillName) {
		t.Fatal("a private chat was sent write_skill")
	}
	var names []string
	for _, tl := range set {
		names = append(names, tl.Function.Name)
	}
	if l := pureToolsLine(pureTerm{Shell: "bash", OS: "linux"}, names...); !strings.Contains(l, "load_skill, which reads a skill") {
		t.Fatalf("system line: %s", l)
	}
	_ = llm.Tool{}
}
