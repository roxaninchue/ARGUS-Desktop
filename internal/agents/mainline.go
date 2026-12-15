package agents

import (
	"fmt"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"log"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// Input is one thing that starts a main-agent turn: a user message, a background
// agent's result, or a retry.
type Input struct {
	Kind   string       // user, agent, retry
	Text   string       // the message (user) or the result (agent)
	Handle string       // agent results: which agent
	Conv   string       // agent results: the chat the agent belongs to
	Attach []llm.Attach // user messages: what the composer attached (images, files, folders)
}

// Mainline runs main-agent turns one at a time. A turn that arrives while another
// runs waits its turn instead of being refused, so each finished agent wakes the
// main agent on its own, in the order results came in, never bundled behind the
// slowest one.
type Mainline struct {
	Run func(Input) // runs one whole turn (blocking)
	// Idle, when set, is called (outside the lock) each time the line goes idle: the last turn ended and nothing
	// waits behind it. A turn's own end can't always tell (it ends while queued input still waits, and that input
	// may be dropped or may run no turn), so this is the one sure word that the chat has stopped working.
	Idle func()

	mu   sync.Mutex
	busy bool
	q    []Input
}

// Submit runs in now, or queues it behind the turn in progress. It reports whether
// the input was queued.
func (m *Mainline) Submit(in Input) (queued bool) {
	m.mu.Lock()
	if m.busy {
		m.q = append(m.q, in)
		m.mu.Unlock()
		return true
	}
	m.busy = true
	m.mu.Unlock()
	go m.loop(in)
	return false
}

func (m *Mainline) loop(in Input) {
	for {
		func() {
			defer func() {
				// QA 2026-12-10 (GC-14): a panic here used to vanish with no trace. Log it so the
				// chat stuck on "working" afterwards can be explained.
				if r := recover(); r != nil {
					log.Printf("mainline: turn panicked: %v\n%s", r, debug.Stack())
				}
			}()
			m.Run(in)
		}()
		m.mu.Lock()
		if len(m.q) == 0 {
			m.busy = false
			idle := m.Idle
			m.mu.Unlock()
			if idle != nil {
				idle()
			}
			return
		}
		in = m.q[0]
		m.q = m.q[1:]
		m.mu.Unlock()
	}
}

// Busy reports whether a turn is running.
func (m *Mainline) Busy() bool { m.mu.Lock(); defer m.mu.Unlock(); return m.busy }

// Pending is how many inputs wait behind the current turn.
func (m *Mainline) Pending() int { m.mu.Lock(); defer m.mu.Unlock(); return len(m.q) }

// Drop removes queued inputs that match keep()==false (e.g. a chat was closed).
func (m *Mainline) Drop(keep func(Input) bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Input
	for _, in := range m.q {
		if keep(in) {
			out = append(out, in)
		}
	}
	m.q = out
}

// ResultPrefix starts every agent-result message in the main conversation. The UI
// shows such messages as a small marker, not as a user bubble.
const ResultPrefix = "[Background agent result"

// ResultMessage is what the chat's model reads when an agent finishes. Facts only (agents plan, step A): who
// finished, how, its report, and for an isolated agent what it changed and where. The receipt and claim check are
// not in it: they are for the user.
func ResultMessage(v View) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s · %s · %s · %d step(s) · %.0fs]\n", ResultPrefix, v.Handle, v.Status, v.N, v.Seconds)
	b.WriteString("This message is from the " + brand.NAME + " app, not the user: background agent " + strconv.Quote(v.Handle) + " ")
	if v.Status == Done {
		b.WriteString("finished. The user saw its steps on its card in the chat.\n")
	} else {
		b.WriteString("stopped without finishing. The user saw its steps on its card in the chat.\n")
	}
	fmt.Fprintf(&b, "<agent_result handle=%q status=%q>\n", v.Handle, v.Status)
	if v.Status == Done {
		b.WriteString(v.Result)
	} else {
		b.WriteString("It could not finish: " + v.Error)
		if v.Result != "" {
			b.WriteString("\n" + v.Result)
		}
	}
	b.WriteString("\n</agent_result>")
	if v.Kind == Specialist || v.Isolated {
		what := "agent"
		if v.Kind == Specialist {
			what = "specialist (" + v.Mode + ")"
		}
		b.WriteString("\n" + strconv.Quote(v.Handle) + " was an isolated " + what + ".")
		switch {
		case IsDirection(v.Handle) && v.Review == "pending":
			b.WriteString(" It is one of the user's Directions: the user compares the branches side by side in the Design tab and mixes them there.")
		case v.Review == "pending":
			fmt.Fprintf(&b, " It changed %d file(s) in its own copy: %s. Nothing has reached the user's folder yet; apply brings the changes in, discard throws the copy away.", len(v.Changes), changeList(v.Changes, 15))
		case v.Review == "none":
			b.WriteString(" It changed no files.")
		}
	}
	return b.String()
}

// DirectionPrefix starts the handle of a Directions branch (a specialist the user
// compares and mixes in the Design tab instead of the lead reviewing it).
const DirectionPrefix = "direction-"

// IsDirection reports whether a handle is a Directions branch.
func IsDirection(handle string) bool { return strings.HasPrefix(handle, DirectionPrefix) }
