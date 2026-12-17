package main

// The two notepads and the answer review in the chat's turn (the owner, 11 Dec 2026; internal/notepad,
// internal/review, internal/mediacheck).
//
//	turn start   the request is weighed against the session pad (how far earlier work may reach into it) and
//	             given a depth. A deep request gets its task note first: one short pass that writes Goal, Plan,
//	             Done when and Checks.
//	every step   each tool call and its result go in the turn pad (the dump). The model sees the session notes at
//	             their weight and the task note in the system message.
//	a red check  when the verify gate holds a deep turn's reply, the task note is written again from the new notes
//	             (at most twice a turn): the plan follows what the checks found.
//	the reply    a deep reply, once every file is green, goes to the reviewer with the task note as its rubric and
//	             the turn's evidence. Defects send it back (at most twice a turn).
//	turn end     the turn goes in the session pad as one entry, and the session notes are summarized again in the
//	             background.
//
// A greeting or chit-chat (depth none) does none of this. Light work keeps the notes and the weighing but makes no
// extra model calls in the turn.

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/notepad"
	"github.com/lacksonkapapahue/argus-desktop/internal/review"
)

var (
	pureNotesOn  = true // the notepads (ARGUS_NOTES=0 in an eval turns them off)
	pureReviewOn = true // the answer review on deep turns
)

const (
	notesReplans   = 2
	notesReviews   = 2
	notesPassTime  = 45 * time.Second
	notesReviewMin = 160 // a deep reply shorter than this (a question back, a one-liner) isn't reviewed
	notesLessons   = 5   // lessons a turn starts from
)

// notesHook stands in for the model in tests: the summary passes and the review.
var notesHook func(system, user string) (string, error)

// notesDir is where session pads are kept.
var notesDir = func() string { return filepath.Join(config.Dir(), "notepads") }

var notesLocks sync.Map // chat id → *sync.Mutex: one session-pad writer at a time

// notesPrivate keeps a private chat's session pad in memory only, for as long as Argus runs.
var notesPrivate sync.Map // chat id → *notepad.Session

// loadSession is a chat's session pad: from disk, or from memory for a private chat. Call with its lock held.
func (n *turnNotes) loadSession() *notepad.Session {
	if n.keep {
		return notepad.Load(notesDir(), n.id)
	}
	v, _ := notesPrivate.LoadOrStore(n.id, &notepad.Session{})
	c := *v.(*notepad.Session) // a copy, like one read from disk
	c.Entries = append([]notepad.Entry(nil), c.Entries...)
	c.Kinds = append([]string(nil), c.Kinds...)
	return &c
}

func (n *turnNotes) saveSession(s *notepad.Session) {
	if n.keep {
		_ = notepad.Save(notesDir(), n.id, s)
	} else {
		notesPrivate.Store(n.id, s)
	}
}

func notesLock(id string) *sync.Mutex {
	m, _ := notesLocks.LoadOrStore(id, &sync.Mutex{})
	return m.(*sync.Mutex)
}

// turnNotes is one turn's notepads.
type turnNotes struct {
	a    *App
	s    *session
	id   string
	keep bool // saved to disk (not a private chat)
	mu   sync.Mutex
	sess *notepad.Session
	t    *notepad.Turn
	// loaded is the skills and memory lines matched to the request at the start (pure_skills.go), no model call.
	loaded string
	// refreshing is a task note pass running in the background (tick), so the turn never waits on one.
	refreshing bool
	// browsed: the turn used the browser (12 Dec 2026). What it read there never reaches the review's evidence, so
	// the review called right answers "fabricated" and sent them back; a browser turn's reply now stands unreviewed.
	browsed bool
	wg      sync.WaitGroup // background refreshes; end waits for them so the session entry has the last note
	// selfPlan: the turn keeps its own plan with the plan tool (pure_loop.go), so no separate pass writes, refreshes
	// or rewrites a task note. One planner per turn, the model doing the work.
	selfPlan bool
}

// notesStart opens the turn's notepads. nil when they're off or the request needs none.
func (a *App) notesStart(ctx context.Context, s *session, request string, canTool, selfPlan bool) *turnNotes {
	if !pureNotesOn || strings.TrimSpace(request) == "" {
		return nil
	}
	if notepad.Depth(request) == notepad.DepthNone {
		return nil
	}
	a.mu.Lock()
	id := s.id
	a.mu.Unlock()
	n := &turnNotes{a: a, s: s, id: id, keep: id != "" && !isPrivate(id), selfPlan: selfPlan}
	l := notesLock(id)
	l.Lock()
	n.sess = n.loadSession()
	l.Unlock()
	n.t = notepad.NewTurn(request, n.sess)
	n.t.Lessons = notepad.LoadLessons(notesDir()).For(n.t.Kind, notesLessons) // what earlier tasks of this kind got wrong
	n.loaded = skillsLine(request) + memoryLine(request)
	a.temit(s, "notes", map[string]any{"depth": n.t.Depth, "kind": n.t.Kind, "session_weight": n.t.Weights.Session, "tier": n.t.Weights.Tier, "why": n.t.Weights.Why})
	if n.t.Depth == notepad.DepthDeep && canTool && !selfPlan {
		a.temit(s, "status", "Writing the task note")
		n.plan(ctx)
	}
	return n
}

// system is the notepads' part of the system message.
func (n *turnNotes) system() string {
	if n == nil {
		return ""
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return notepad.Render(n.sess, n.t) + n.loaded
}

// taskNote is the current task note ("" when there is none).
func (n *turnNotes) taskNote() string {
	if n == nil {
		return ""
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.t.Summary
}

func (n *turnNotes) deep() bool { return n != nil && n.t.Depth == notepad.DepthDeep }

// step puts a tool call and its result in the turn pad.
func (n *turnNotes) step(c llm.ToolCall, res string) {
	if n == nil {
		return
	}
	what := c.Function.Name
	if c.Function.Name == pureShellName {
		what += " `" + vgClip(vgOneLine(pureCommand(c.Function.Arguments)), 160) + "`"
	} else if p, ok := parseArgsMap(c.Function.Arguments)["path"].(string); ok {
		what += " " + p
	}
	n.mu.Lock()
	if strings.HasPrefix(c.Function.Name, "browser") {
		n.browsed = true
	}
	n.t.Add("step", what+" → "+notesFlat(res, 360))
	if len(n.t.Entries) > notepad.TurnEntries {
		n.t.Entries = n.t.Entries[len(n.t.Entries)-notepad.TurnEntries:]
		n.t.SumAt = max(0, n.t.SumAt-1)
	}
	n.mu.Unlock()
}

// tick is called before each model step: on a deep turn whose dump has grown since the last task note (a few
// steps, a file that landed, a step that failed), the task note is written again so the plan, the Status of each
// Done when item and what is left follow the work (the owner, 12 Dec 2026: the note was written once and never
// again). At most notepad.MaxRefreshes a turn.
func (n *turnNotes) tick(ctx context.Context) {
	if n == nil || n.selfPlan || ctx.Err() != nil {
		return
	}
	n.mu.Lock()
	due := !n.refreshing && n.t.Due()
	if due {
		n.t.Refreshes++
		n.refreshing = true
	}
	n.mu.Unlock()
	if !due {
		return
	}
	// In the background (the owner, 12 Dec 2026: "we are still trying to keep some speed"): the step goes on with
	// the note it has, and the next step sees the new one.
	n.wg.Add(1)
	done := make(chan struct{})
	go func() {
		defer n.wg.Done()
		defer close(done)
		n.plan(ctx)
		n.mu.Lock()
		n.refreshing = false
		n.mu.Unlock()
	}()
	if notesRefreshWait > 0 {
		select {
		case <-done:
		case <-time.After(notesRefreshWait):
		}
	}
}

// notesRefreshWait is how long a step waits for a background refresh before going on with the note it has (0: not
// at all; tests set it so the next step sees the new note).
var notesRefreshWait time.Duration

// learn keeps what a review or a check caught as lessons for the next task of the same kind (any chat).
func (n *turnNotes) learn(lines []string) {
	if n == nil || len(lines) == 0 {
		return
	}
	n.mu.Lock()
	kind := n.t.Kind
	n.mu.Unlock()
	_ = notepad.Learn(notesDir(), kind, lines)
}

// held records that a check held the reply back, and on a deep turn writes the task note again from what it found.
func (n *turnNotes) held(ctx context.Context, line string) {
	if n == nil {
		return
	}
	n.mu.Lock()
	n.t.Add("check", notesFlat(strings.TrimPrefix(line, gateMarker), 560))
	again := n.deep() && !n.selfPlan && n.t.Replans < notesReplans
	if again {
		n.t.Replans++
	}
	n.mu.Unlock()
	if again {
		n.plan(ctx)
	}
}

// plan is the turn pad's summary pass: the task note.
func (n *turnNotes) plan(ctx context.Context) {
	n.mu.Lock()
	ask := notepad.TaskNoteAsk(n.sess, n.t)
	n.mu.Unlock()
	out, err := n.a.notesCall(ctx, n.s, notepad.TaskNoteSystem, ask)
	if err != nil || strings.TrimSpace(out) == "" {
		return
	}
	note := notepad.CleanNote(out)
	if notepad.Section(note, "Goal") == "" && notepad.Section(note, "Done when") == "" {
		return // not a task note: keep the last one
	}
	n.mu.Lock()
	n.t.Summarized(note, notepad.TurnEntries)
	n.mu.Unlock()
	n.a.temit(n.s, "task_note", map[string]any{"note": note})
}

// review judges a deep turn's reply. It returns the line that sends the reply back, "" when it stands.
func (n *turnNotes) review(ctx context.Context, reply string, evidence []string, canRun bool) string {
	if n == nil || !pureReviewOn || !n.deep() || len(strings.TrimSpace(reply)) < notesReviewMin {
		return ""
	}
	n.mu.Lock()
	if n.browsed || n.t.Reviews >= notesReviews {
		n.mu.Unlock()
		return ""
	}
	n.t.Reviews++
	round := n.t.Reviews
	in := review.Input{Request: n.t.Request, Kind: n.t.Kind, TaskNote: n.t.Summary, Evidence: evidence, Reply: reply}
	n.mu.Unlock()
	n.a.temit(n.s, "review", map[string]any{"state": "running", "round": round})
	var v review.Verdict
	ok := false
	for try := 0; try < 2 && !ok && ctx.Err() == nil; try++ {
		out, err := n.a.notesCall(ctx, n.s, review.System(in.Kind), review.User(in))
		if err == nil {
			v, ok = review.Parse(out)
		}
	}
	if !ok {
		n.a.temit(n.s, "review", map[string]any{"state": "skipped", "round": round})
		return "" // no verdict: the reply stands rather than a lock that can't lift
	}
	n.a.temit(n.s, "review", map[string]any{"state": map[bool]string{true: "pass", false: "fix"}[v.Pass], "round": round, "issues": v.Issues})
	if v.Pass {
		return ""
	}
	var lessons []string
	for _, is := range v.Issues {
		if !is.Serious {
			continue
		}
		l := is.Problem
		if is.Fix != "" {
			l += " → " + is.Fix
		}
		lessons = append(lessons, l)
	}
	n.learn(lessons)
	return review.Line(gateMarker, v, canRun) // held() puts it in the turn pad
}

// end folds the turn into the session pad and summarizes the session again in the background.
func (n *turnNotes) end(outcome string) {
	if n == nil {
		return
	}
	n.mu.Lock()
	busy := n.refreshing
	n.mu.Unlock()
	fold := func() {
		n.wg.Wait() // a refresh still running: the session entry gets the last note
		n.mu.Lock()
		t := n.t
		n.mu.Unlock()
		n.notesToSkill(t, outcome) // background: the turn's notes become or improve a skill (pure_skills.go)
		l := notesLock(n.id)
		l.Lock()
		sess := n.loadSession() // another turn may have saved since this one started
		sess.Done(t, outcome)
		n.saveSession(sess)
		l.Unlock()
		n.summarize()
	}
	if busy {
		go fold() // never hold the end of the turn for a note
		return
	}
	n.mu.Lock()
	t := n.t
	n.mu.Unlock()
	n.notesToSkill(t, outcome)
	l := notesLock(n.id)
	l.Lock()
	sess := n.loadSession()
	sess.Done(t, outcome)
	n.saveSession(sess)
	l.Unlock()
	go n.summarize()
}

// summarize is the session pad's summary pass.
func (n *turnNotes) summarize() {
	l := notesLock(n.id)
	l.Lock()
	sess := n.loadSession()
	if len(sess.Fresh()) == 0 {
		l.Unlock()
		return
	}
	ask := notepad.SessionAsk(sess)
	at := len(sess.Entries)
	l.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), notesPassTime)
	defer cancel()
	out, err := n.a.notesCall(ctx, n.s, notepad.SessionSystem, ask)
	if err != nil || strings.TrimSpace(out) == "" {
		return
	}
	note := notepad.CleanNote(out)
	if notepad.Section(note, "Standing") == "" && notepad.Section(note, "Topics") == "" && notepad.Section(note, "Open") == "" {
		return
	}
	l.Lock()
	defer l.Unlock()
	sess = n.loadSession()
	newer := sess.Entries[min(at, len(sess.Entries)):] // turns that ended while this pass ran stay fresh
	sess.Summarized(note, notepad.SessionKeep)
	if len(newer) > 0 {
		sess.SumAt = max(0, len(sess.Entries)-len(newer))
	}
	n.saveSession(sess)
	n.notesToMemory(note) // what the user stated for every task goes to memory (pure_skills.go)
	notesSummarized(n.id)
}

// notesSummarized is told when a chat's session notes were summarized again (tests wait on it).
var notesSummarized = func(id string) {}

// notesFlat is text on one line, its start and its end kept when it is long (a result's errors are often at the
// end).
func notesFlat(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= n {
		return s
	}
	h := n / 2
	t := len(s) - (n - h)
	for t < len(s) && s[t]&0xC0 == 0x80 {
		t++ // start the tail on a whole character
	}
	return notepad.Clip(s, h) + " " + s[t:]
}

// notesCall is one no-tools model call for a summary pass or a review.
func (a *App) notesCall(ctx context.Context, s *session, system, user string) (string, error) {
	if notesHook != nil {
		return notesHook(system, user)
	}
	cctx, cancel := context.WithTimeout(ctx, notesPassTime)
	defer cancel()
	r, err := completeTurn(cctx, a.turnCfg(s), []llm.Message{{Role: "system", Content: system}, {Role: "user", Content: user}}, nil, llm.Opts{})
	if err != nil {
		return "", err
	}
	if r == nil {
		return "", nil
	}
	return r.Text, nil
}
