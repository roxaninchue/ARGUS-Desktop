package main

import (
	"context"
	"encoding/json"
	"github.com/lacksonkapapahue/argus-desktop/internal/privacy"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
	wr "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Chats run on their own (v0.9.3): a turn belongs to its chat, not to the screen. The
// user can open another chat, or start a new one, while a turn runs; it keeps going in
// the background, saves into its own chat, and the sidebar shows it working. Opening
// that chat again shows it live. Each chat has its own Mainline, so chats never wait
// on each other.
type session struct {
	id      string
	hist    []llm.Message
	folder  string     // the folder the chat works in (set when its turn starts)
	project string     // its project (set when its turn starts)
	started bool       // project has been set
	tab     string     // work or design, when its turn started
	env     *tools.Env // the tools' shell and folder for this chat's turn (kept if the user switches folders)
	cancel  context.CancelFunc
	found   []int // find_tools groups loaded this turn (pure_lookup.go)
	ml      *agents.Mainline
	app     *App
	ctxFrom int     // /clear: the model's context starts at this message (the transcript keeps everything)
	detach  bool    // v0.19.14: a new message came in mid-turn: a Cloud run moves to the background
	handoff bool    // unreleased: a new message stopped this turn; its unverified files go to a verifier agent
	bg      *bgSink // v0.19.14: a background shadow of a chat (runs_app.go): events go here, never to the screen
	pick    string  // 0.39.0: a model picked for this chat before it had an id ("provider|model", modelpick_app.go)
	pin     string  // 0.29.1: the model (route token) that answers this chat; every pure turn asks for it first
	wmu     sync.Mutex
	writes  *chatWrites  // 0.35.0: files this chat's file_write / file_edit wrote (pure_changes.go), for Changes
	turnN   int          // agents plan, step B: pure turns this chat has run
	turnAt  time.Time    // when the running turn started; a chat opened mid-turn keeps its clock (2026-12-09)
	stub    *stoppedWork // the last turn a new message stopped, resumable by agent_start continue_stopped
	steer   steerState   // Unreleased: messages sent mid-turn, read at the turn's next step (steer.go)
	deleted atomic.Bool  // the user deleted this chat: its running turn must not write it back (saveConv); read without a.mu
	err     string       // the last "error" event of this chat's turns, for the "couldn't finish" notification (a.mu)
	errAt   time.Time    // when it came
	partway string       // the handoff a turn that stopped early after changing things left for the next one (stoppartway.go; a.mu)
	asking  *chatAsk     // Unreleased: the question card the running turn waits on (pure_ask.go; a.mu)
}

// tenv is the env this chat's tools run in.
func (a *App) tenv(s *session) *tools.Env {
	if s.env != nil {
		return s.env
	}
	return a.env
}

// main is the chat's own turn runner (created on first use).
func (s *session) main() *agents.Mainline { return s.ml }

func (s *session) running() bool { return s.ml != nil && s.ml.Busy() }

// dir is the chat's folder, or def before its first turn.
func (s *session) dir(def string) string {
	if s.folder != "" {
		return s.folder
	}
	return def
}

// screen is the chat on screen, ready to take a turn.
func (a *App) screen() *session {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cur == nil {
		a.cur = &session{}
	}
	a.arm(a.cur)
	return a.cur
}

// arm gives s its Mainline. Call with a.mu held.
func (a *App) arm(s *session) {
	if s.ml == nil {
		s.app = a
		s.ml = &agents.Mainline{Run: func(in agents.Input) { a.turn(s, in) }, Idle: func() { a.sessionIdle(s) }}
	}
}

// sessionIdle: s's Mainline went idle, so its chat is no longer working. endSession keeps a chat in the live list
// while input waits behind its turn; when that input was dropped or ran no turn of its own, nothing took the chat
// out again and the sidebar kept it under Running, spinning, after the reply had finished.
func (a *App) sessionIdle(s *session) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if s.id == "" || a.live[s.id] != s || (s.ml != nil && s.ml.Busy()) {
		return
	}
	delete(a.live, s.id)
	a.busy = len(a.live) > 0
	a.emitLive()
}

// nameSession gives a new chat its id. Call with a.mu held.
func (a *App) nameSession(s *session) {
	if s.id == "" {
		proj := s.project
		if !s.started {
			proj = a.prefs.Project
		}
		if proj == "" {
			// 0.30.1: a Chat-mode chat of its own. The chat on screen when it is still empty and idle (✎ made it),
			// else a new one (mcAfterTurn puts it in the list).
			id := mainConvCached()
			if id == "" || a.live[id] != nil || len(readConvFile(id).Messages) > 0 {
				id = newMainChatID(time.Now())
			}
			s.id = id
		} else {
			s.id = time.Now().Format("20060102-150405") + "-" + newID()[:4]
		}
	}
	if s == a.cur {
		a.convID = s.id
	}
}

// startSession marks s's turn as running. Call with a.mu held.
func (a *App) startSession(s *session, cancel context.CancelFunc) {
	a.nameSession(s)
	s.cancel = cancel
	if s == a.cur || !s.started {
		// On screen, the chat works where the screen is: its folder, project and tab.
		s.folder, s.project, s.started, s.tab = a.prefs.Folder, a.prefs.Project, true, a.tab
		if a.env != nil && (s.env == nil || s.env.Root != a.env.Root) {
			e := *a.env
			if a.env.Shell != nil {
				e.Shell = a.env.Shell.Clone(s.folder) // its own shell: a cd here doesn't move other chats
			}
			e.Status = func(st string) { a.temit(s, "status", st) }
			id := s.id
			e.Conv = func() string { return "chat:" + id } // this chat's tools, search and brief (not the one on screen)
			s.env = &e
		}
	}
	if isPrivate(s.id) || isDesignConv(s.id) {
		s.project = "" // a private chat, or a design's own chat, belongs to no project
	}
	if s.tab == "" {
		s.tab = "work"
	}
	a.live[s.id] = s
	a.busy = true
	a.emitLive()
}

// endSession marks s's turn as finished.
func (a *App) endSession(s *session) {
	a.mu.Lock()
	// QA 2026-12-10 (GC-13): release the turn's context. Dropping the func without calling it left
	// every finished turn's child registered on the app context for the life of the app.
	if c := s.cancel; c != nil {
		defer c()
	}
	s.cancel = nil
	// The Mainline flips to idle just after this returns; a chat with nothing queued is done.
	if s.ml == nil || s.ml.Pending() == 0 {
		delete(a.live, s.id)
	}
	a.busy = len(a.live) > 0
	a.emitLive()
	a.mu.Unlock()
}

// emitLive tells the sidebar which chats are working. Call with a.mu held.
func (a *App) emitLive() {
	ids := make([]string, 0, len(a.live))
	for id := range a.live {
		ids = append(ids, id)
	}
	if a.ctx != nil {
		seq := liveSeq.Add(1)
		ctx := a.ctx
		go func() {
			// Emits run outside a.mu, in their own goroutines; drop one that a newer list overtook, so the
			// sidebar never ends on a stale "working" list.
			liveEmitMu.Lock()
			defer liveEmitMu.Unlock()
			if seq <= liveSent {
				return
			}
			liveSent = seq
			wr.EventsEmit(ctx, "live", ids)
		}()
	}
}

var (
	liveSeq    atomic.Uint64
	liveEmitMu sync.Mutex
	liveSent   uint64 // the newest "live" list sent (guarded by liveEmitMu)
)

// Live lists the chats whose turn is running.
func (a *App) Live() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	ids := make([]string, 0, len(a.live))
	for id := range a.live {
		ids = append(ids, id)
	}
	return ids
}

// temit sends a turn's event to the chat view only when that chat is on screen. A
// chat in the background still saves everything; the user sees it when they open it.
func (a *App) temit(s *session, ev string, d any) {
	if s != nil && s.bg != nil {
		s.bg.event(ev, d) // a background shadow turn: nothing reaches the screen (runs_app.go)
		return
	}
	if ev == "error" && s != nil {
		msg := errMessage(d)
		a.mu.Lock()
		s.err, s.errAt = msg, time.Now()
		a.mu.Unlock()
	}
	if eventTap != nil {
		eventTap(ev, d) // tests: App.run's events port (run_script_test.go)
	}
	if a.ctx == nil {
		return
	}
	a.mu.Lock()
	on := a.cur == s
	a.mu.Unlock()
	if !on {
		return
	}
	if t, ok := d.(string); ok && ev == "delta" {
		a.deltas.add(a, s, t)
		return
	}
	a.deltas.flush(a)                   // the words streamed so far land before what follows them (a tool row, done, retract…)
	a.emitNow(ev, privacy.Event(ev, d)) // never a provider or model in the chrome (0.19.16)
}

// emitHook lets tests see what reaches the webview; nil in the app.
var emitHook func(ev string, d any)

func (a *App) emitNow(ev string, d any) {
	if emitHook != nil {
		emitHook(ev, d)
		return
	}
	wr.EventsEmit(a.ctx, ev, d)
}

// deltaEvery is how often streamed words are sent to the screen.
const deltaEvery = 33 * time.Millisecond

// deltaBatch joins streamed words before they go to the webview (0.39.0). Every EventsEmit is a script run queued on
// the GTK main thread (WebKitGTK's ExecJS), and a fast model (Groq, Cerebras) streams hundreds of chunks a second,
// so each chunk was its own main-thread hop and JSON parse: the window stopped answering input while it streamed.
// The screen draws at most once a frame anyway (app.js renders the reply per animation frame since 0.23.1).
type deltaBatch struct {
	emu   sync.Mutex // held across a flush's take and emit, so no later event overtakes words in flight
	mu    sync.Mutex
	s     *session
	buf   strings.Builder
	timer *time.Timer
}

func (b *deltaBatch) add(a *App, s *session, t string) {
	b.mu.Lock()
	if b.s != s && b.buf.Len() > 0 {
		b.mu.Unlock()
		b.flush(a)
		b.mu.Lock()
	}
	b.s = s
	b.buf.WriteString(t)
	if b.timer == nil {
		b.timer = time.AfterFunc(deltaEvery, func() { b.flush(a) })
	}
	b.mu.Unlock()
}

func (b *deltaBatch) flush(a *App) {
	b.emu.Lock()
	defer b.emu.Unlock()
	b.mu.Lock()
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	t, s := b.buf.String(), b.s
	b.buf.Reset()
	b.s = nil
	b.mu.Unlock()
	if t == "" {
		return
	}
	a.mu.Lock()
	on := a.cur == s
	a.mu.Unlock()
	if on { // a chat switched away from keeps its words (saved with the turn), as before
		a.emitNow("delta", privacy.Event("delta", t))
	}
}

// deliverResult wakes the chat a background agent belongs to: the chat on screen, a
// chat whose turn is running, or a closed chat (filed there, and the user is told).
func (a *App) deliverResult(in agents.Input) {
	a.mu.Lock()
	s := a.live[in.Conv]
	if s == nil && a.cur != nil && (a.cur.id == in.Conv || in.Conv == "") {
		s = a.cur
	}
	if s != nil {
		a.arm(s)
	}
	a.mu.Unlock()
	if s == nil {
		appendToConv(in.Conv, llm.Message{Role: "user", Content: in.Text})
		// A toast in Argus that opens that chat, or a system notification when the user is elsewhere (notifyRoute).
		a.agentElsewhere(in.Handle, in.Conv)
		return
	}
	s.main().Submit(in)
}

// keepResult files the report of an agent the user started from the composer (Alt+Enter) without waking the chat's
// model: before, the report arrived as a turn and the model started talking about it. The report goes into the
// chat's history, so a later message can refer to it, and the agent's card opens on it. When the chat isn't on
// screen, the usual "Background agent finished" toast or notification says so.
func (a *App) keepResult(in agents.Input) {
	a.mu.Lock()
	s := a.live[in.Conv]
	if s == nil && a.cur != nil && a.cur.id == in.Conv {
		s = a.cur
	}
	onScreen := s != nil && a.cur == s
	if s != nil {
		s.hist = append(s.hist, llm.Message{Role: "user", Content: in.Text})
	}
	a.mu.Unlock()
	if s == nil {
		appendToConv(in.Conv, llm.Message{Role: "user", Content: in.Text})
	} else {
		a.saveConv(s)
	}
	if keepResultTap != nil {
		keepResultTap(in, onScreen)
		return
	}
	if !onScreen {
		a.agentElsewhere(in.Handle, in.Conv)
	}
}

// keepResultTap lets tests see a kept result and whether its chat was on screen.
var keepResultTap func(in agents.Input, onScreen bool)

// errMessage is the words of an "error" event: a string, or the "message" of a map or struct payload.
func errMessage(d any) string {
	if s, ok := d.(string); ok {
		return s
	}
	var m struct {
		Message string `json:"message"`
	}
	if b, err := json.Marshal(d); err == nil && json.Unmarshal(b, &m) == nil && m.Message != "" {
		return m.Message
	}
	return "Something went wrong."
}
