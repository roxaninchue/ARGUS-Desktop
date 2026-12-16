package loopplan

import (
	"strings"
	"testing"
)

func TestStagesFollowThePlan(t *testing.T) {
	var p Plan
	if p.Stage() != StageUnderstand {
		t.Fatalf("no plan: %s", p.Stage())
	}
	if r := p.Apply(`{"action":"set","done_when":"tests pass","steps":["read the file","fix it"]}`); !strings.HasPrefix(r, "Plan set") {
		t.Fatal(r)
	}
	if p.Stage() != StageAct {
		t.Fatalf("plan set: %s", p.Stage())
	}
	if r := p.Apply(`{"action":"step","step":1,"state":"done"}`); !strings.Contains(r, "evidence") {
		t.Fatalf("done without evidence was taken: %s", r)
	}
	p.Apply(`{"action":"step","step":1,"state":"done","evidence":"read 40 lines"}`)
	if r := p.Apply(`{"action":"check","evidence":"x"}`); !strings.HasPrefix(r, "Not checked") {
		t.Fatalf("checked with a step open: %s", r)
	}
	p.Apply(`{"action":"step","step":2,"state":"done","evidence":"go test ok"}`)
	if p.Stage() != StageCheck {
		t.Fatalf("all steps done: %s", p.Stage())
	}
	p.Apply(`{"action":"check","evidence":"go test ./... ok"}`)
	if p.Stage() != StageReport {
		t.Fatalf("checked: %s", p.Stage())
	}
}

func TestDetourComesBackToTheStepItLeft(t *testing.T) {
	var p Plan
	p.Apply(`{"action":"set","done_when":"d","steps":["a","b"]}`)
	p.Apply(`{"action":"step","step":1,"state":"done","evidence":"e"}`)
	if r := p.Apply(`{"action":"detour","what":"look up the flag"}`); !strings.HasPrefix(r, "Detour") {
		t.Fatal(r)
	}
	if !strings.Contains(p.Render(), "back to step 2") {
		t.Fatalf("render: %s", p.Render())
	}
	var line string
	for i := 0; i < DetourSteps; i++ {
		line, _ = p.Tick(false, true)
	}
	if p.Detour != nil || !strings.Contains(line, "Continue step 2: b") {
		t.Fatalf("detour not closed after its steps: %q", line)
	}
}

func TestIdleStepsNudgeThenWrap(t *testing.T) {
	var p Plan
	p.Apply(`{"action":"set","done_when":"d","steps":["a"]}`)
	var lines []string
	steps := 0
	for {
		steps++
		line, wrap := p.Tick(false, true) // honest work that moves no plan step
		if line != "" {
			lines = append(lines, line)
		}
		if wrap {
			break
		}
		if steps > 100 {
			t.Fatal("never wrapped")
		}
	}
	if steps != WrapAfter || len(lines) != 2 || !strings.Contains(lines[0], "no step of the plan moved") {
		t.Fatalf("fresh steps: wrapped after %d, lines %q", steps, lines)
	}
	var q Plan
	q.Apply(`{"action":"set","done_when":"d","steps":["a"]}`)
	steps = 0
	for {
		steps++
		if _, wrap := q.Tick(false, false); wrap { // the same result again and again
			break
		}
	}
	if steps != (WrapAfter+1)/2 {
		t.Fatalf("repeats wrapped after %d steps", steps)
	}
	q.Apply(`{"action":"step","step":1,"state":"done","evidence":"e"}`)
	if q.Idle != 0 {
		t.Fatal("a landed step keeps the idle count")
	}
}

func TestNoPlanNudgesOnceAndNeverWraps(t *testing.T) {
	var p Plan
	n := 0
	for i := 0; i < 50; i++ {
		line, wrap := p.Tick(false, false)
		if wrap {
			t.Fatal("a turn with no plan was wrapped by the loop")
		}
		if line != "" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("nudges %d, want 1", n)
	}
}

func TestReplanBudgetAndSize(t *testing.T) {
	var p Plan
	if r := p.Apply(`{"action":"set","done_when":"d","steps":["1","2","3","4","5","6","7","8","9"]}`); !strings.Contains(r, "the most is") {
		t.Fatal(r)
	}
	set := `{"action":"set","done_when":"d","steps":["a"]}`
	p.Apply(set)
	p.Apply(set)
	p.Apply(set)
	if r := p.Apply(set); !strings.Contains(r, "its limit") {
		t.Fatalf("replans not capped: %s", r)
	}
}

func TestRenderAlwaysCarriesTheLoop(t *testing.T) {
	var p *Plan
	if !strings.Contains(p.Render(), "Understand") {
		t.Fatal("nil plan lost the loop line")
	}
	if Tool().Function.Name != Name {
		t.Fatal("tool name")
	}
}
