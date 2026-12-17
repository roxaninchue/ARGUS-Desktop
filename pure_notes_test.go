package main

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/notepad"
	"github.com/lacksonkapapahue/argus-desktop/internal/review"
)

// notesApp is gateApp with the notepads on and the model's side calls (task note, review, session summary) answered
// by fn. It returns a function that waits for a background session summary.
func notesApp(t *testing.T, id string, fn func(system, user string) (string, error)) (*App, *session, *tap, func()) {
	t.Helper()
	a, s, tp := gateApp(t)
	s.id = id
	on, oh, os, rw := pureNotesOn, notesHook, notesSummarized, notesRefreshWait
	pureNotesOn = true
	notesRefreshWait = 5 * time.Second
	lo := pureLoopOn
	pureLoopOn = false // these tests cover the separate task note pass; with the plan tool the turn plans itself (pure_loop_test.go)
	t.Cleanup(func() { pureLoopOn = lo })
	sk, mm := notesSkillOn, notesMemoryOn
	notesSkillOn, notesMemoryOn = false, false // their own tests turn them on (pure_skills_test.go)
	t.Cleanup(func() { notesSkillOn, notesMemoryOn = sk, mm })
	var mu sync.Mutex
	notesHook = func(sys, user string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		return fn(sys, user)
	}
	done := make(chan string, 8)
	notesSummarized = func(id string) { done <- id }
	t.Cleanup(func() { pureNotesOn, notesHook, notesSummarized, notesRefreshWait = on, oh, os, rw })
	wait := func() {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("the session notes were never summarized")
		}
	}
	return a, s, tp, wait
}

func sysOf(msgs []llm.Message) string {
	if len(msgs) > 0 && msgs[0].Role == "system" {
		return msgs[0].Content
	}
	return ""
}

const flawedProof = "Proof. Let n be any integer. Then n^2 - n = n(n-1), and dividing both sides by n - 1 gives n^2 - n over n - 1 = n, so n(n-1) is always even because n is even. Therefore n^2 - n is even for every integer n, which completes the proof."
const fixedProof = "Proof. n^2 - n = n(n-1) is a product of two consecutive integers. Of any two consecutive integers one is even, so the product is even. Checked for n = -3..3 by running the computation: all even. Therefore n^2 - n is even for every integer n."

// A deep request (a proof): the task note is written first and shown to the model, the reply is reviewed against
// it, a flawed reply goes back with the defects and the check that settles them, and the corrected one stands. The
// review's lines leave the history.
func TestNotesDeepTurnReviewsTheAnswer(t *testing.T) {
	var asks []string
	reviews := 0
	a, s, tp, wait := notesApp(t, "notes-proof", func(sys, user string) (string, error) {
		switch {
		case sys == notepad.TaskNoteSystem:
			asks = append(asks, user)
			return "Goal: prove n^2 - n is even for every integer n.\nKind: math\nPlan: 1. factor 2. parity of consecutive integers\nDone when: the proof holds for every integer, negatives and 0 included, with no division by zero.\nChecks: compute n^2-n mod 2 for n in -5..5.", nil
		case strings.HasPrefix(sys, "You are a strict reviewer"):
			reviews++
			if !strings.Contains(sys, "quantifiers") || !strings.Contains(user, "Done when: the proof holds for every integer") {
				t.Errorf("review brief/rubric missing:\n%s\n%s", sys, user)
			}
			if reviews == 1 {
				return `{"verdict":"fix","issues":[{"where":"step 2","problem":"divides by n - 1, which is 0 at n = 1","fix":"use consecutive-integer parity","check":"evaluate n^2-n mod 2 for n in -5..5","serious":true},{"where":"step 3","problem":"assumes n is even","serious":true}]}`, nil
			}
			return `{"verdict":"pass","issues":[]}`, nil
		case sys == notepad.SessionSystem:
			return "Standing: none\nTopics: a parity proof\nOpen: none", nil
		}
		t.Errorf("unexpected side call: %q", sys)
		return "", nil
	})
	n := 0
	var firstSys, back string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		switch n {
		case 1:
			firstSys = sysOf(msgs)
			o.OnText(flawedProof)
			return &llm.Result{Text: flawedProof, Finish: "stop"}, nil
		case 2:
			back = lastUser(msgs)
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("r1", `{"command":"echo all even"}`)}, Finish: "tool_calls"}, nil
		default:
			o.OnText(fixedProof)
			return &llm.Result{Text: fixedProof, Finish: "stop"}, nil
		}
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "Prove that n^2 - n is even for every integer n"})
	a.run(context.Background(), s)
	wait()
	if len(asks) != 2 {
		t.Fatalf("task note passes: %d (one at the start, one after the review held the reply)", len(asks))
	}
	if !strings.Contains(firstSys, "Task note") || !strings.Contains(firstSys, "Done when: the proof holds") {
		t.Fatalf("the model never saw the task note:\n%s", firstSys)
	}
	if !strings.HasPrefix(back, gateMarker) || !strings.Contains(back, "divides by n - 1") || !strings.Contains(back, "Check: evaluate") || !strings.Contains(back, "compute with code") {
		t.Fatalf("review line: %q", back)
	}
	if !strings.Contains(asks[1], "divides by n - 1") {
		t.Fatalf("the second task note didn't see what the review found:\n%s", asks[1])
	}
	if reviews != 2 || n != 3 {
		t.Fatalf("reviews %d, model calls %d", reviews, n)
	}
	for _, m := range s.hist {
		if strings.HasPrefix(m.Content, gateMarker) || m.Content == flawedProof {
			t.Fatalf("left in the history: %q", m.Content)
		}
	}
	if s.hist[len(s.hist)-1].Content != fixedProof {
		t.Fatalf("answer: %q", s.hist[len(s.hist)-1].Content)
	}
	for _, ev := range []string{"notes", "task_note", "review", "retract"} {
		if tp.has(ev) == "" {
			t.Errorf("no %s event", ev)
		}
	}
}

// The owner: "simple tasks not requiring it must not use it (e.g. the user saying hi, wanting a mock website)".
func TestNotesSimpleTurnsPayNothing(t *testing.T) {
	calls := 0
	a, s, _, wait := notesApp(t, "notes-simple", func(sys, user string) (string, error) {
		calls++
		if sys != notepad.SessionSystem {
			t.Errorf("a simple turn made a %q call", sys[:min(40, len(sys))])
		}
		return "Standing: none\nTopics: a mock bakery site\nOpen: none", nil
	})
	var sys []string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		sys = append(sys, sysOf(msgs))
		reply := "Hi Kofi! What are we working on?"
		if strings.Contains(lastUser(msgs), "mock") {
			reply = strings.Repeat("Here's a quick mock bakery site layout with a hero, a menu and hours. ", 5)
		}
		o.OnText(reply)
		return &llm.Result{Text: reply, Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "hi"})
	a.run(context.Background(), s)
	if calls != 0 || strings.Contains(sys[0], "Notepads") {
		t.Fatalf("hi: %d side calls, system %q", calls, sys[0])
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "make a mock website for a bakery"})
	a.run(context.Background(), s)
	wait() // light work: only the session summary, after the turn
	if calls != 1 || strings.Contains(sys[1], "Task note") {
		t.Fatalf("mock site: %d side calls; system has a task note: %v", calls, strings.Contains(sys[1], "Task note"))
	}
}

// The owner's example: a rocket sound, then a website in the same chat. The website turn sees only the standing
// notes and is told the rocket is not part of it; "make it louder" carries the session in full.
func TestNotesSessionWeighing(t *testing.T) {
	a, s, _, wait := notesApp(t, "notes-rocket", func(sys, user string) (string, error) {
		if sys == notepad.SessionSystem {
			return "Standing: Use Microsoft text to speech for voices.\nTopics: A sound of a SpaceX rocket launching, saved as rocket.mp3.\nOpen: none", nil
		}
		return "", nil
	})
	var sys string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		sys = sysOf(msgs)
		o.OnText("Done.")
		return &llm.Result{Text: "Done.", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "Create an audio of a rocket flying into space"})
	a.run(context.Background(), s)
	wait()
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "Make me a website for my bakery with the menu and opening hours"})
	a.run(context.Background(), s)
	wait()
	if !strings.Contains(sys, "(background)") || !strings.Contains(sys, "Microsoft text to speech") || !strings.Contains(sys, "Earlier topics, not part of this task") || strings.Contains(sys, "Topics: A sound") {
		t.Fatalf("website turn:\n%s", sys)
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "make it louder"})
	a.run(context.Background(), s)
	wait()
	if !strings.Contains(sys, "(carry)") || !strings.Contains(sys, "SpaceX rocket") {
		t.Fatalf("louder turn:\n%s", sys)
	}
	// Kept on disk for a normal chat.
	if got := notepad.Load(notesDir(), "notes-rocket"); got.Turns != 3 || !strings.Contains(got.Summary, "Microsoft") {
		t.Fatalf("saved: %d turns, %q", got.Turns, got.Summary)
	}
}

// A review that never answers with a verdict lets the reply stand (a lock that can't lift is worse than none).
func TestNotesReviewWithoutVerdict(t *testing.T) {
	a, s, tp, wait := notesApp(t, "notes-noverdict", func(sys, user string) (string, error) {
		if sys == notepad.SessionSystem {
			return "Topics: physics", nil
		}
		if sys == notepad.TaskNoteSystem {
			return "Goal: derive it\nDone when: units check", nil
		}
		return "I think it's fine overall.", nil
	})
	n := 0
	long := strings.Repeat("The period is T = 2π√(L/g) for small angles, from the linearised equation of motion. ", 4)
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		o.OnText(long)
		return &llm.Result{Text: long, Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "Derive the period of a simple pendulum"})
	a.run(context.Background(), s)
	wait()
	if n != 1 || !strings.Contains(tp.has("review"), "review") {
		t.Fatalf("model calls %d", n)
	}
}

// A render that exits 0 but makes a flat black video is held; the model gets what the check saw; a real one passes.
func TestMediaGateHoldsABrokenVideo(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("no ffprobe")
	}
	a, s, tp := gateApp(t)
	n := 0
	var firstRes, gate string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		switch n {
		case 1:
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("r1", `{"command":"ffmpeg -v error -y -f lavfi -i color=c=black:s=320x240:d=2 -pix_fmt yuv420p intro.mp4"}`)}, Finish: "tool_calls"}, nil
		case 2:
			firstRes = lastTool(msgs)
			o.OnText("Your intro.mp4 is ready.")
			return &llm.Result{Text: "Your intro.mp4 is ready.", Finish: "stop"}, nil
		case 3:
			gate = lastUser(msgs)
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("r2", `{"command":"ffmpeg -v error -y -f lavfi -i testsrc=s=320x240:d=2:r=25 -pix_fmt yuv420p intro.mp4"}`)}, Finish: "tool_calls"}, nil
		default:
			o.OnText("Re-rendered intro.mp4 and checked it.")
			return &llm.Result{Text: "Re-rendered intro.mp4 and checked it.", Finish: "stop"}, nil
		}
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "make an intro video, intro.mp4"})
	a.run(context.Background(), s)
	if !strings.Contains(firstRes, "Media check (intro.mp4, video): failed") || !strings.Contains(firstRes, "flat colour") {
		t.Fatalf("first result: %q", firstRes)
	}
	if !strings.HasPrefix(gate, gateMarker) || !strings.Contains(gate, "intro.mp4") || !strings.Contains(gate, "media check found problems") {
		t.Fatalf("gate: %q", gate)
	}
	if n != 4 || s.hist[len(s.hist)-1].Content != "Re-rendered intro.mp4 and checked it." {
		t.Fatalf("calls %d, answer %q", n, s.hist[len(s.hist)-1].Content)
	}
	if d := tp.last("done"); !strings.Contains(d, `"lang":"video"`) || !strings.Contains(d, `"green":true`) {
		t.Fatalf("done: %s", d)
	}
}

func TestEvidenceAndRubricReachTheCritic(t *testing.T) {
	a, s, _ := gateApp(t)
	g := newVerifyGate(a, s, "write calc.py")
	g.rubric = func() string { return "Done when: add(2,3) == 5" }
	g.files["/x/calc.py"] = &vfile{full: "/x/calc.py", shown: "calc.py", lang: "Python", ver: 1, syntaxOK: true}
	g.order = []string{"/x/calc.py"}
	g.ran = []string{"exit 0 · python -m pytest"}
	msgs, _ := g.reviewMsgsLocked()
	if !strings.Contains(msgs[1].Content, "Done when: add(2,3) == 5") {
		t.Fatal("rubric missing from the critic")
	}
	ev := g.Evidence()
	if len(ev) != 2 || !strings.Contains(ev[1], "not tested") {
		t.Fatalf("evidence: %v", ev)
	}
	_ = review.Lens
}

// 12 Dec 2026 (the owner: "static, only coming once and then never being used again"): a deep turn's task note is
// written again after a dump of steps, the model sees the turn so far and the refreshed note at the next step, and
// what a review caught is kept as a lesson the next task of the same kind starts from.
func TestNotesLiveRefreshAndLessons(t *testing.T) {
	notes := 0
	a, s, _, wait := notesApp(t, "notes-live", func(sys, user string) (string, error) {
		switch {
		case sys == notepad.TaskNoteSystem:
			notes++
			if notes == 1 {
				return "Goal: derive the pendulum period\nKind: science\nPlan: 1. linearise 2. solve\nDone when: T = 2π√(L/g) with units; small-angle limit stated\nChecks: units\nStatus:\n- T with units — open\n- small-angle limit stated — open", nil
			}
			if notes == 2 && !strings.Contains(user, "echo step") { // later refreshes see only what came after
				t.Errorf("refresh didn't see the dump:\n%s", user)
			}
			return "Goal: derive the pendulum period\nKind: science\nPlan: 1. state the limit\nDone when: T = 2π√(L/g) with units; small-angle limit stated\nChecks: units\nStatus:\n- T with units — met (step 3 printed 2.006 s)\n- small-angle limit stated — open", nil
		case strings.HasPrefix(sys, "You are a strict reviewer"):
			return `{"verdict":"fix","criteria":[{"item":"small-angle limit stated","met":false}],"issues":[{"problem":"never states the small-angle approximation","fix":"state sin θ ≈ θ and when it holds","serious":true}]}`, nil
		case sys == notepad.SessionSystem:
			return "Topics: pendulum", nil
		}
		return "", nil
	})
	n := 0
	var second string
	long := strings.Repeat("The period is T = 2π√(L/g), about 2.006 s for L = 1 m. ", 5)
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		switch n {
		case 1:
			var cs []llm.ToolCall
			for i := 0; i < notepad.RefreshEvery; i++ {
				cs = append(cs, shellCall(fmt.Sprintf("e%d", i), fmt.Sprintf(`{"command":"echo step %d"}`, i)))
			}
			return &llm.Result{ToolCalls: cs, Finish: "tool_calls"}, nil
		case 2:
			second = sysOf(msgs)
		}
		o.OnText(long)
		return &llm.Result{Text: long, Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "Derive the period of a simple pendulum"})
	a.run(context.Background(), s)
	wait()
	if notes < 2 {
		t.Fatalf("task note passes: %d, want a refresh after the dump", notes)
	}
	for _, want := range []string{"Turn so far", "echo step", "met (step 3", "Not yet shown done", "small-angle limit stated (open)"} {
		if !strings.Contains(second, want) {
			t.Errorf("step 2 system lacks %q:\n%s", want, second)
		}
	}
	if l := notepad.LoadLessons(notesDir()).For("science", 5); len(l) == 0 || !strings.Contains(l[0], "small-angle") {
		t.Fatalf("lesson not kept: %v", l)
	}
}

func TestReviewSkipsBrowserTurns(t *testing.T) {
	n := &turnNotes{t: &notepad.Turn{Depth: notepad.DepthDeep}}
	var c llm.ToolCall
	c.Function.Name = pureBReadName
	n.step(c, "page")
	if !n.browsed {
		t.Fatal("a browser call didn't mark the turn")
	}
	if line := n.review(context.Background(), strings.Repeat("answer ", 200), nil, false); line != "" {
		t.Fatal(line)
	}
}
