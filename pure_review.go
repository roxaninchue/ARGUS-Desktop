package main

// Unreleased (the owner, 7 Dec 2026: "have a look for what slows argus review … and how to make it faster but not
// less strict"). The review (the critic in pure_verify.go) used to start only once the model sent its answer, so every
// turn waited for a whole answer, then a whole review, in a row, and a review with findings threw that answer away.
// The checks are the same; what changed is when they run and what they are sent:
//
//  1. Early: the moment every changed file has a passing check, the review starts in the background (startJobLocked).
//     The model goes on (writing its answer, one more run); the gate waits only for what is left of the review.
//  2. Findings ride on the next tool result while the model is still working (reviewAfter), so no finished answer is
//     written and then thrown away for them.
//  3. A review is tied to the file versions it read (critJob.vers). A file that changed while it ran makes it stale:
//     it is dropped and a new one reads the new version. It never counts as a round.
//  4. Round two sends in full only the files that changed since the last review or had findings, with the last
//     review's findings. A file the last review read and cleared, unchanged since, is passed at that version and goes
//     along as context (up to reviewContextChars).
//  5. A review call that fails, times out, stalls mid-answer or answers with no verdict is asked once more before it
//     counts as skipped (it used to be skipped at once). Reading stops as soon as the verdict JSON is complete.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

const (
	reviewContextChars = 15000            // cleared, unchanged files sent along with round two
	reviewTimeout      = 3 * time.Minute  // one review call
	reviewStall        = 60 * time.Second // no new words after the answer began streaming
	reviewTries        = 2                // a failed or empty review is asked once more
)

// critJob is one review: the versions it read, and its result once done is closed.
type critJob struct {
	vers   map[string]int
	done   chan struct{}
	ran    bool // a verdict came back
	pass   bool
	issues []criticIssue
	used   bool
}

// allGreenLocked is whether there are changed files and every one has passed its checks.
func (g *verifyGate) allGreenLocked() bool {
	return len(g.order) > 0 && len(g.redLocked()) == 0
}

// jobCurrentLocked is whether no file changed since the job read them.
func (g *verifyGate) jobCurrentLocked(j *critJob) bool {
	if len(j.vers) != len(g.order) {
		return false
	}
	for _, full := range g.order {
		if v, ok := j.vers[full]; !ok || v != g.files[full].ver {
			return false
		}
	}
	return true
}

// reviewMsgsLocked is the reviewer's input: the request, the files to review in full, cleared files as context, the
// last review's findings and the checks that ran.
func (g *verifyGate) reviewMsgsLocked() ([]llm.Message, map[string]int) {
	vers := map[string]int{}
	var w strings.Builder
	w.WriteString("The user's request:\n" + vgClip(g.request, 4000) + "\n")
	if g.rubric != nil {
		if note := g.rubric(); note != "" {
			w.WriteString("\nThe task note (its Done when is part of what to check):\n" + vgClip(note, 2000) + "\n")
		}
	}
	w.WriteString("\nFiles written (line numbers added):\n")
	left := pureCriticChars
	var cleared []*vfile
	for _, full := range g.order {
		f := g.files[full]
		vers[full] = f.ver
		if f.media {
			continue
		}
		if g.critOK[full] == f.ver {
			cleared = append(cleared, f)
			continue
		}
		b, err := os.ReadFile(full)
		if err != nil || left <= 0 {
			continue
		}
		body := vgNumbered(string(b))
		if len(body) > left {
			body = body[:max(0, left)] + "\n… (cut)"
		}
		left -= len(body)
		w.WriteString("\n=== " + f.shown + " ===\n" + body + "\n")
	}
	if len(cleared) > 0 {
		w.WriteString("\nAlready reviewed with no problems and unchanged since (context for how the files above use them):\n")
		ctxLeft := reviewContextChars
		for _, f := range cleared {
			b, err := os.ReadFile(f.full)
			if err != nil {
				continue
			}
			body := string(b)
			if ctxLeft <= 0 {
				w.WriteString("\n=== " + f.shown + " === (not included: size)\n")
				continue
			}
			if len(body) > ctxLeft {
				body = body[:ctxLeft] + "\n… (cut)"
			}
			ctxLeft -= len(body)
			w.WriteString("\n=== " + f.shown + " ===\n" + body + "\n")
		}
	}
	if len(g.last) > 0 {
		w.WriteString("\nProblems the last review found (check each is fixed):\n")
		for _, is := range g.last {
			w.WriteString("- " + strings.TrimSpace(is.File) + ": " + is.String() + "\n")
		}
	}
	if len(g.ran) > 0 {
		w.WriteString("\nChecks that ran this turn (exit code · command):\n")
		for _, l := range g.ran[max(0, len(g.ran)-12):] {
			w.WriteString("- " + l + "\n")
		}
	}
	return []llm.Message{{Role: "system", Content: criticSystem}, {Role: "user", Content: w.String()}}, vers
}

// startJobLocked starts a review of the files as they are now.
func (g *verifyGate) startJobLocked(ctx context.Context) *critJob {
	msgs, vers := g.reviewMsgsLocked()
	j := &critJob{vers: vers, done: make(chan struct{})}
	g.job = j
	go func() {
		defer close(j.done)
		defer func() { recover() }()
		out := g.askReviewer(ctx, msgs)
		if v, issues, ok := parseCritic(out); ok {
			j.ran = true
			j.pass = v == "pass" || len(issues) == 0
			if !j.pass {
				j.issues = issues
			}
		}
	}()
	return j
}

// askReviewer calls the reviewer, once more when the first call gives nothing usable.
func (g *verifyGate) askReviewer(ctx context.Context, msgs []llm.Message) string {
	for try := 0; try < reviewTries && ctx.Err() == nil; try++ {
		var out string
		if criticHook != nil {
			out, _ = criticHook(msgs)
		} else {
			out = g.reviewOnce(ctx, msgs)
		}
		if _, _, ok := parseCritic(out); ok {
			return out
		}
	}
	return ""
}

// reviewOnce is one streamed review call. It stops reading once the verdict JSON is complete, and gives up when the
// answer began and then stalled for reviewStall.
func (g *verifyGate) reviewOnce(ctx context.Context, msgs []llm.Message) string {
	cctx, cancel := context.WithTimeout(ctx, reviewTimeout)
	defer cancel()
	var mu sync.Mutex
	var buf strings.Builder
	var lastWord time.Time
	complete := false
	onText := func(d string) {
		mu.Lock()
		defer mu.Unlock()
		buf.WriteString(d)
		lastWord = time.Now()
		if !complete && strings.Contains(d, "}") && reviewJSONDone(buf.String()) {
			complete = true
			cancel() // the verdict is in: the rest is prose or nothing
		}
	}
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-cctx.Done():
				return
			case <-t.C:
				mu.Lock()
				stalled := !lastWord.IsZero() && time.Since(lastWord) > reviewStall
				mu.Unlock()
				if stalled {
					cancel()
					return
				}
			}
		}
	}()
	r, err := completeTurn(cctx, g.cfg(), msgs, nil, llm.Opts{OnText: onText})
	mu.Lock()
	defer mu.Unlock()
	if complete {
		return buf.String()
	}
	if err == nil && r != nil && strings.TrimSpace(r.Text) != "" {
		return r.Text
	}
	return buf.String() // a stalled or cut answer: parseCritic decides whether it holds a verdict
}

// reviewJSONDone is whether the text holds a whole JSON object with a verdict.
func reviewJSONDone(s string) bool {
	i := strings.Index(s, "{")
	if i < 0 || !strings.Contains(s, "verdict") {
		return false
	}
	depth, inStr, esc := 0, false, false
	for _, r := range s[i:] {
		switch {
		case esc:
			esc = false
		case inStr && r == '\\':
			esc = true
		case r == '"':
			inStr = !inStr
		case inStr:
		case r == '{':
			depth++
		case r == '}':
			depth--
			if depth == 0 {
				_, _, ok := parseCritic(s)
				return ok
			}
		}
	}
	return false
}

// useJobLocked takes a finished, current job's result as this turn's review round. Files with no findings are passed
// at the version it read, so the next round sends only what changed.
func (g *verifyGate) useJobLocked(j *critJob) []criticIssue {
	if j.used {
		return nil
	}
	j.used = true
	if g.job == j {
		g.job = nil
	}
	g.critics++
	round := g.critics
	if !j.ran {
		g.emit("critic", map[string]any{"state": "skipped", "round": round})
		return nil
	}
	if j.pass {
		for full, v := range j.vers {
			g.critOK[full] = v
		}
		g.last = nil
		g.emit("critic", map[string]any{"state": "pass", "round": round})
		return nil
	}
	hit := map[string]bool{}
	for _, is := range j.issues {
		hit[strings.ToLower(strings.TrimSpace(is.File))] = true
	}
	for full, v := range j.vers {
		f := g.files[full]
		if f == nil || hit[strings.ToLower(f.shown)] || hit[strings.ToLower(filepath.Base(f.full))] {
			continue
		}
		g.critOK[full] = v
	}
	if !g.issuesMatchLocked(j.issues) {
		// Findings that name no known file land on the last file (applyCriticLocked); keep that one unpassed.
		if n := len(g.order); n > 0 {
			delete(g.critOK, g.order[n-1])
		}
	}
	g.last = j.issues
	g.emit("critic", map[string]any{"state": "fail", "round": round, "issues": j.issues})
	return j.issues
}

func (g *verifyGate) issuesMatchLocked(issues []criticIssue) bool {
	for _, is := range issues {
		name := strings.ToLower(strings.TrimSpace(is.File))
		found := false
		for _, full := range g.order {
			f := g.files[full]
			if name == strings.ToLower(f.shown) || name == strings.ToLower(filepath.Base(f.full)) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// reviewAfter runs after every tool call of a turn with the gate on. With every file green and a review round left,
// it starts the review in the background; a finished review with findings, on the files as they still are, goes onto
// this result so the model fixes them before it writes its answer.
func (g *verifyGate) reviewAfter(ctx context.Context, res string) string {
	if !pureCriticOn || ctx.Err() != nil {
		return res
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	j := g.job
	if j != nil && !g.jobCurrentLocked(j) {
		g.job, j = nil, nil // read an older version: dropped, never a round
	}
	if j != nil {
		select {
		case <-j.done:
			if j.ran && !j.pass {
				if issues := g.useJobLocked(j); len(issues) > 0 {
					g.rounds++
					return strings.TrimRight(res, "\n") + "\n" + earlyReviewLine(g.applyCriticLocked(issues))
				}
			}
			return res // a pass or a skip is taken when the answer comes (block)
		default:
			return res // still running
		}
	}
	if g.critics < pureCriticRounds && g.allGreenLocked() && g.needsCriticLocked() {
		g.startJobLocked(ctx)
	}
	return res
}

// earlyReviewLine is the gate's review line as part of a tool result: no answer was held back, so it says none was.
func earlyReviewLine(line string) string {
	line = strings.TrimPrefix(line, gateMarker+" ")
	return strings.Replace(line, ", so the reply wasn't shown", "", 1)
}
