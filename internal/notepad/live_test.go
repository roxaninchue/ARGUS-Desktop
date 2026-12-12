package notepad

import (
	"strings"
	"testing"
)

const noteWithStatus = `Goal: prove n^2 - n is even
Kind: math
Plan: 1. factor 2. parity
Done when: holds for every integer; checked for n in -5..5
Checks: compute n^2-n mod 2
Status:
- holds for every integer — met (parity of consecutive integers, step 2)
- checked for n in -5..5 — unverified (no run yet)
- n = 0 and n = 1 covered: open`

func TestStatusAndOpen(t *testing.T) {
	st := Status(noteWithStatus)
	if len(st) != 3 || st[0].State != "met" || st[1].State != "unverified" || st[2].State != "open" {
		t.Fatalf("status: %+v", st)
	}
	if !strings.Contains(st[0].Evidence, "consecutive") {
		t.Fatalf("evidence: %q", st[0].Evidence)
	}
	op := Open(noteWithStatus)
	if len(op) != 2 || !strings.HasPrefix(op[0].What, "checked for n") {
		t.Fatalf("open: %+v", op)
	}
	if Open("Goal: x\nDone when: y") != nil {
		t.Fatal("no Status section: nothing open")
	}
}

// The dump reaches the model at every step, and the task note keeps its open items in view.
func TestRenderLiveAndOpen(t *testing.T) {
	tn := NewTurn("Prove that n^2 - n is even for every integer n", &Session{})
	if strings.Contains(Render(nil, tn), "Turn so far") {
		t.Fatal("no steps yet, no Turn so far")
	}
	for i := 0; i < 11; i++ {
		tn.Add("step", "run_shell `python check.py` → exit 0")
	}
	tn.Add("step", "run_shell `python check.py` → exit status 1 Traceback ...")
	tn.Add("check", "Not finished: tests fail")
	tn.Summary = noteWithStatus
	tn.Lessons = []string{"divided by n - 1 without excluding n = 1 → use parity"}
	r := Render(nil, tn)
	for _, want := range []string{"Turn so far", "earlier steps not shown", "x run_shell", "! check: Not finished", "Not yet shown done", "checked for n in -5..5 (unverified)", "Lessons from earlier math tasks", "divided by n - 1"} {
		if !strings.Contains(r, want) {
			t.Errorf("render lacks %q:\n%s", want, r)
		}
	}
	if strings.Count(r, "\n    - run_shell")+strings.Count(r, "\n  - run_shell") > LiveSteps {
		t.Errorf("more than %d steps shown", LiveSteps)
	}
}

func TestDue(t *testing.T) {
	tn := NewTurn("Prove that n^2 - n is even for every integer n", &Session{})
	if tn.Depth != DepthDeep || tn.Due() {
		t.Fatal("nothing done yet: not due")
	}
	tn.Add("step", "file_read a.py → 3 lines")
	if tn.Due() {
		t.Fatal("one read: not due")
	}
	tn.Add("step", "file_write proof.py → Wrote proof.py (12 lines)")
	if !tn.Due() {
		t.Fatal("a file landed: due")
	}
	tn.Summarized("Goal: g\nDone when: d", TurnEntries)
	tn.Add("step", "run_shell `python proof.py` → exit 1")
	if !tn.Due() {
		t.Fatal("a failed step: due")
	}
	tn.Summarized("Goal: g\nDone when: d", TurnEntries)
	for i := 0; i < RefreshEvery; i++ {
		tn.Add("step", "file_read x → ok")
	}
	if !tn.Due() {
		t.Fatal("RefreshEvery steps: due")
	}
	tn.Refreshes = MaxRefreshes
	if tn.Due() {
		t.Fatal("cap reached")
	}
	light := NewTurn("make a mock website for a bakery", &Session{})
	light.Add("step", "file_write index.html → Wrote index.html")
	if light.Due() {
		t.Fatal("light turns make no extra calls")
	}
}

func TestLessons(t *testing.T) {
	dir := t.TempDir()
	if got := LoadLessons(dir).For("math", 5); len(got) != 0 {
		t.Fatalf("empty: %v", got)
	}
	_ = Learn(dir, "math", []string{"divides by n - 1, which is zero at n = 1 → use parity", "assumes n is even without saying why"})
	_ = Learn(dir, "math", []string{"Divides by n - 1 which is zero at n = 1 → use parity instead"}) // the same lesson again
	_ = Learn(dir, "science", []string{"units dropped in the final answer"})
	got := LoadLessons(dir).For("math", 5)
	if len(got) != 2 || !strings.Contains(got[0], "n - 1") {
		t.Fatalf("math lessons: %v", got)
	}
	if s := LoadLessons(dir).For("science", 5); len(s) != 1 {
		t.Fatalf("science: %v", s)
	}
	words := []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot", "golf", "hotel", "india", "juliet", "kilo", "lima", "mike", "november", "oscar"}
	for i := 0; i < 15; i++ {
		w := words[i]
		_ = Learn(dir, "code", []string{w + "one " + w + "two " + w + "three " + w + "four"})
	}
	if c := LoadLessons(dir).ByKind["code"]; len(c) != LessonsPerKind {
		t.Fatalf("kept %d", len(c))
	}
}
