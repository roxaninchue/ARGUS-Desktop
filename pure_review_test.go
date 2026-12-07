package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// reviewGate is a verify gate with no app behind it: files are marked written and tested by hand.
type reviewGate struct {
	*verifyGate
	dir    string
	mu     sync.Mutex
	events []string
	inputs []string
}

func newReviewGate(t *testing.T, reply func(round int, input string) string) *reviewGate {
	t.Helper()
	oh, ov, oc := criticHook, pureVerifyOn, pureCriticOn
	pureVerifyOn, pureCriticOn = true, true
	t.Cleanup(func() { criticHook, pureVerifyOn, pureCriticOn = oh, ov, oc })
	rg := &reviewGate{dir: t.TempDir()}
	rg.verifyGate = &verifyGate{request: "write ball.py, a bouncing ball sim", files: map[string]*vfile{}, critOK: map[string]int{},
		env: func() *tools.Env { return &tools.Env{} },
		cfg: func() *config.Config { return &config.Config{} },
		emit: func(ev string, d any) {
			rg.mu.Lock()
			rg.events = append(rg.events, ev+":"+d.(map[string]any)["state"].(string))
			rg.mu.Unlock()
		},
	}
	criticHook = func(msgs []llm.Message) (string, error) {
		rg.mu.Lock()
		rg.inputs = append(rg.inputs, msgs[1].Content)
		n := len(rg.inputs)
		rg.mu.Unlock()
		return reply(n, msgs[1].Content), nil
	}
	return rg
}

func (rg *reviewGate) write(name, body string) {
	full := filepath.Join(rg.dir, name)
	_ = os.WriteFile(full, []byte(body), 0o600)
	rg.verifyGate.mu.Lock()
	f := rg.files[full]
	if f == nil {
		f = &vfile{full: full, shown: name, lang: "Python"}
		rg.files[full] = f
		rg.order = append(rg.order, full)
	}
	f.ver++
	f.syntaxOK, f.criticIssues = true, nil
	rg.verifyGate.mu.Unlock()
}

func (rg *reviewGate) test() {
	rg.verifyGate.mu.Lock()
	for _, f := range rg.files {
		f.testedVer = f.ver
	}
	rg.verifyGate.mu.Unlock()
}

func (rg *reviewGate) calls() int { rg.mu.Lock(); defer rg.mu.Unlock(); return len(rg.inputs) }

func (rg *reviewGate) waitJob(t *testing.T) {
	t.Helper()
	rg.verifyGate.mu.Lock()
	j := rg.job
	rg.verifyGate.mu.Unlock()
	if j == nil {
		t.Fatal("no review running")
	}
	select {
	case <-j.done:
	case <-time.After(5 * time.Second):
		t.Fatal("review never finished")
	}
}

const failGravity = `{"verdict":"fail","issues":[{"file":"ball.py","line":2,"problem":"gravity points up (+9.81)","fix":"use -9.81"}]}`

// Unreleased (the owner, 7 Dec 2026: "make it faster but not less strict"): the review starts once every file is
// green, before the answer; its findings ride on the next tool result; round two sends only what changed in full.
func TestReviewStartsEarlyAndFindingsRideOnResults(t *testing.T) {
	rg := newReviewGate(t, func(n int, in string) string {
		if n == 1 {
			return failGravity
		}
		return `{"verdict":"pass","issues":[]}`
	})
	ctx := context.Background()
	rg.write("ball.py", "y = 0\ng = 9.81\n")
	rg.write("util.py", "def clamp(x, a, b):\n    return max(a, min(b, x))\n")
	if res := rg.reviewAfter(ctx, "Wrote ball.py"); res != "Wrote ball.py" || rg.job != nil {
		t.Fatal("no review before every file passes a check")
	}
	rg.test()
	rg.reviewAfter(ctx, "exit 0 · python ball.py") // green: the review starts now, in the background
	rg.waitJob(t)
	res := rg.reviewAfter(ctx, "exit 0 · ls")
	if !strings.Contains(res, "gravity points up") || !strings.Contains(res, "line 2") || strings.Contains(res, gateMarker) || strings.Contains(res, "reply wasn't shown") {
		t.Fatalf("findings on the next result: %q", res)
	}
	if rg.critics != 1 || len(rg.redLocked()) != 1 {
		t.Fatalf("round %d, red %d", rg.critics, len(rg.redLocked()))
	}
	// util.py had no findings: passed at that version, so round two gets it as context only.
	rg.write("ball.py", "y = 0\ng = -9.81\n")
	rg.test()
	rg.reviewAfter(ctx, "exit 0 · python ball.py")
	rg.waitJob(t)
	if line := rg.block(ctx, true, "fixed gravity"); line != "" {
		t.Fatalf("pass should let the answer stand: %q", line)
	}
	if rg.calls() != 2 || rg.critics != 2 {
		t.Fatalf("calls %d rounds %d", rg.calls(), rg.critics)
	}
	in2 := rg.inputs[1]
	if !strings.Contains(in2, "=== ball.py ===\n   1  y = 0") || strings.Contains(in2, "1  def clamp") || !strings.Contains(in2, "Already reviewed") || !strings.Contains(in2, "def clamp") {
		t.Fatalf("round two input:\n%s", in2)
	}
	if !strings.Contains(in2, "Problems the last review found") || !strings.Contains(in2, "gravity points up") {
		t.Fatalf("round two doesn't carry the findings:\n%s", in2)
	}
	if strings.Join(rg.events, ",") != "critic:fail,critic:pass" {
		t.Fatalf("events: %v (no 'running' while the model still works, none at all when done in time)", rg.events)
	}
}

// A review that read an older version is dropped and never counts as a round; the answer waits for a new one.
func TestReviewStaleIsDropped(t *testing.T) {
	gate := make(chan struct{})
	rg := newReviewGate(t, func(n int, in string) string {
		if !strings.Contains(in, "-9.81") {
			<-gate
			return failGravity // about the old version
		}
		return `{"verdict":"pass","issues":[]}`
	})
	ctx := context.Background()
	rg.write("ball.py", "g = 9.81\n")
	rg.test()
	rg.reviewAfter(ctx, "exit 0")
	old := rg.job
	rg.write("ball.py", "g = -9.81\n")
	rg.test()
	rg.reviewAfter(ctx, "exit 0") // drops the old one, starts a new one
	close(gate)
	<-old.done
	if rg.job == old || rg.critics != 0 {
		t.Fatalf("stale review kept (rounds %d)", rg.critics)
	}
	if line := rg.block(ctx, true, "done"); line != "" {
		t.Fatalf("answer: %q", line)
	}
	if rg.critics != 1 {
		t.Fatalf("rounds %d", rg.critics)
	}
}

// An empty or unreadable review is asked once more before it counts as skipped.
func TestReviewRetriesOnce(t *testing.T) {
	rg := newReviewGate(t, func(n int, in string) string {
		if n == 1 {
			return "sorry, I can't"
		}
		return failGravity
	})
	ctx := context.Background()
	rg.write("ball.py", "g = 9.81\n")
	rg.test()
	line := rg.block(ctx, true, "done") // no early start: block starts it and waits
	if !strings.Contains(line, "gravity points up") || !strings.HasPrefix(line, gateMarker) {
		t.Fatalf("gate line: %q", line)
	}
	if rg.calls() != 2 || strings.Join(rg.events, ",") != "critic:running,critic:fail" {
		t.Fatalf("calls %d events %v", rg.calls(), rg.events)
	}
}

func TestReviewJSONDone(t *testing.T) {
	for s, want := range map[string]bool{
		`{"verdict":"pass","issues":[]}`: true,
		"```json\n{\"verdict\":\"fail\",\"issues\":[{\"file\":\"a\",\"problem\":\"x }\"}]}": true,
		`{"verdict":"fail","issues":[{"file":"a"`:                                           false,
		`{"issues":[]}`:           false,
		`thinking about {braces}`: false,
	} {
		if got := reviewJSONDone(s); got != want {
			t.Errorf("%q: %v", s, got)
		}
	}
}
