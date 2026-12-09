package main

// Unreleased (the owner, 9 Dec 2026: "We really need new messages not to interrupt current runs unless the message
// says so please. Implement nicely thinking of edge cases").
//
// Before: a message sent while Argus worked stopped the turn (its foreground command killed, exit 130) and started a
// new one. Now a message sent mid-turn joins the running turn instead:
//   - It waits in s.steer. The turn takes it at the top of its next step (takeSteer), so it lands in the history right
//     after the tool results, as a user message, and the model reads it with everything it has done so far.
//   - It nudges the turn (tools.WithNudge): a job wait, a sleep or a loop-guard back-off ends early, and a command
//     still running in the foreground keeps running as a job, so the next step comes in seconds and nothing is killed.
//   - A message that says to stop (wantsInterrupt: "stop", "wait!", "cancel that", "never mind", "stop the build …")
//     still stops the turn as before, and so does SendNow (the composer's Send and interrupt, Ctrl/Cmd+Enter).
//   - A message that arrives too late for the turn to read (its last reply already streaming, or the turn stopped)
//     isn't lost: when the turn ends, the first waiting message starts the next turn and the rest join it.
//   - The turn's stall count, loop guard and wrap-up point start over when a message joins: the user may ask for the
//     same check again ("build completed?"), and a turn that was winding down has a new question to answer.

import (
	"regexp"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// interruptRe matches a message that asks the running turn to stop. Conservative on purpose: "wait for the build" or
// "also check the tests" join the turn; "stop", "wait!", "hold on", "cancel that", "never mind" stop it.
var (
	interruptWhole = regexp.MustCompile(`^(?:no[,.!\s]+)?(?:stop|halt|abort|cancel|pause|wait|hold on|hang on|hold up|enough|never ?mind|nvm|scratch that|forget (?:it|that)|stop it|stop that|stop this|stop now|stop everything|cancel (?:it|that|this)|don'?t do (?:it|that|this))(?:\s+please)?[.!\s]*$`)
	interruptLead  = regexp.MustCompile(`^(?:no[,.!\s]+|please\s+)?(?:stop|halt|abort|cancel|pause|wait|hold on|hang on|hold up|never ?mind|nvm|scratch that|forget (?:it|that))(?:[,.!:;—–-]|\s+(?:please|now|right now|everything|it|that|this|what you(?:'re| are) doing|the (?:build|run|command|job|test|tests|install|turn)|working|and|instead|a sec|a second|a minute|a moment)\b|\s*$)`)
	interruptAny   = regexp.MustCompile(`\b(?:stop what you(?:'re| are) doing|interrupt (?:it|that|this|the|and|now)|stop (?:the )?(?:current |running )?(?:build|run|turn|command|job|task)\b|cancel (?:the )?(?:current |running )?(?:build|run|turn|command|job|task)\b|abort (?:the )?(?:build|run|turn|command|job|task)\b)`)
	interruptNeg   = regexp.MustCompile(`\b(?:don'?t|do not|no need to|without) (?:stop|interrupt|cancel|abort)`)
)

// wantsInterrupt reports whether a message sent mid-turn asks for the running turn to stop.
func wantsInterrupt(text string) bool {
	t := strings.ToLower(strings.TrimSpace(stripAttached(text)))
	if i := strings.Index(t, "\n\n"); i >= 0 && strings.HasPrefix(t, "> ") {
		t = strings.TrimSpace(t[i+2:]) // a quoted reply: only the user's own words count
	}
	t = strings.NewReplacer("’", "'", "‘", "'").Replace(t)
	if t == "" || interruptNeg.MatchString(t) {
		return false
	}
	return interruptWhole.MatchString(t) || interruptLead.MatchString(t) || interruptAny.MatchString(t)
}

// steerWhy is how a wait that a new message ended says so.
const steerWhy = "a new message from the user arrived"

// steerState is a session's mid-turn messages. Fields guarded by a.mu.
type steerState struct {
	open bool           // a turn is running and still takes messages (set in turn, cleared when it ends)
	q    []agents.Input // messages waiting for the turn's next step, oldest first
	ch   chan struct{}  // closed while q has messages: the nudge the turn's waits listen to
	// joined counts the messages this turn took in mid-run (takeSteer); the self-kill guard reads the turn's own
	// opening message past them (pure_self.go turnAsk), so an interjection like "stop, Argus, wrong file" unlocks nothing.
	joined int
}

// nudgeCh is the channel the turn's waits listen to. Call with a.mu held.
func (st *steerState) nudgeCh() chan struct{} {
	if st.ch == nil {
		st.ch = make(chan struct{})
	}
	return st.ch
}

// steerTo adds a message to the running turn of s. ok is false when no turn takes it (none running, or the one
// running is already ending): the caller submits it as a turn of its own.
func (a *App) steerTo(s *session, in agents.Input) (n int, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !s.steer.open {
		return 0, false
	}
	s.steer.q = append(s.steer.q, in)
	ch := s.steer.nudgeCh()
	select {
	case <-ch:
	default:
		close(ch)
	}
	return len(s.steer.q), true
}

// takeSteer moves the waiting messages into the history at the top of a step and tells the screen they were read.
// It returns how many joined.
func (a *App) takeSteer(s *session) int {
	a.mu.Lock()
	q := s.steer.q
	s.steer.q = nil
	if len(q) > 0 {
		s.steer.ch = nil // the next message closes a fresh channel
		for _, in := range q {
			s.hist = append(s.hist, llm.Message{Role: "user", Content: in.Text, Attach: in.Attach})
		}
		s.steer.joined += len(q)
	}
	a.mu.Unlock()
	if len(q) > 0 {
		a.temit(s, "steer_read", map[string]any{"n": len(q)})
	}
	return len(q)
}

// openSteer marks s's turn as taking messages. Call with a.mu held, when the turn starts.
func (s *session) openSteer() { s.steer.open = true }

// closeSteer ends the turn's intake and returns what it never read. Call with a.mu held.
func (s *session) closeSteer() []agents.Input {
	q := s.steer.q
	s.steer = steerState{}
	return q
}

// nudgeFunc is the tools.WithNudge source for s's turn.
func (a *App) nudgeFunc(s *session) func() <-chan struct{} {
	return func() <-chan struct{} {
		a.mu.Lock()
		defer a.mu.Unlock()
		if !s.steer.open {
			return nil
		}
		return s.steer.nudgeCh()
	}
}

// requeueSteer starts the next turn with messages the ended turn never read: the first starts it (as a queued
// message does) and the rest wait for its first step.
func (a *App) requeueSteer(s *session, q []agents.Input) {
	if len(q) == 0 {
		return
	}
	a.mu.Lock()
	s.steer.q = append(q[1:len(q):len(q)], s.steer.q...)
	a.mu.Unlock()
	s.main().Submit(q[0])
}

// mergeInputs folds messages into one (an interrupt that also carries messages the stopped turn never read).
func mergeInputs(ins []agents.Input) agents.Input {
	out := agents.Input{Kind: "user"}
	var texts []string
	for _, in := range ins {
		if strings.TrimSpace(in.Text) != "" {
			texts = append(texts, in.Text)
		}
		out.Attach = append(out.Attach, in.Attach...)
	}
	out.Text = strings.Join(texts, "\n\n")
	return out
}
