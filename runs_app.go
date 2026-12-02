package main

// v0.19.14: "ack now, work in background, report when done" (Site RUNS_ACK_CONTRACT, gateway 0.8.38).
//
// Argus Cloud (work chats, not private, not Design): every turn is a Cloud run (POST /v1/runs with
// the user's IANA tz). The 202's ack line shows at once as a plain Argus bubble and the turn ends
// there, so the composer is free; the run keeps going on the gateway (also when the window
// closes), this computer answers its device tool calls, and the final lands later as one plain
// message. No ack (greetings, thanks, chat, questions): the normal typing state until the reply.
//
// Local / own-key models: an action request gets a local ack and runs in a background copy of
// the chat (App.run on a shadow session whose events never reach the screen); the same "Done ✓"
// or "Couldn't finish" message lands when it ends. Anything else runs as before.
//
// No "working" notices. A final that lands while the window isn't focused sends exactly one
// desktop notification, worded like a text from Argus; nothing while it is focused.

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/runevents"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/bgrun"
	"github.com/lacksonkapapahue/argus-desktop/internal/cloudai"
	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/longchat"
	"github.com/lacksonkapapahue/argus-desktop/internal/notify"
	"github.com/lacksonkapapahue/argus-desktop/internal/persona"
	"github.com/lacksonkapapahue/argus-desktop/internal/privacy"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// bgRuns follows Cloud runs and delivers every final (runs and local) exactly once.
var bgRuns *bgrun.Manager

// Test ports: the gateway's runs API, "is Argus Cloud on", the device tool runner and the clock
// of polls. nil means the real thing.
var (
	runsAPIOverride bgrun.API
	runsOnOverride  func() bool
	deviceToolTap   func(ctx context.Context, conv, name, args string) string
	runsPoll        time.Duration
	runsSleep       func(ctx context.Context, d time.Duration) error
	runsCreateSleep func(ctx context.Context, d time.Duration) error // tests: the offline retry's waits
)

// winFocused is the window's focus as the frontend reports it (focus / blur / visibility).
var winFocused atomic.Bool

// frontTZ is the IANA zone the frontend read from the OS (Intl), used when Go can't find one.
var frontTZ atomic.Value

func init() { winFocused.Store(true) }

// SetFocused is called by the frontend on window focus, blur and visibility changes. Coming back
// to the front picks up runs that finished meanwhile (at most every 30 s).
func (a *App) SetFocused(on bool) {
	was := winFocused.Swap(on)
	if on && !was {
		a.resumeRuns(30 * time.Second)
	}
}

// SetTimeZone is the frontend's Intl time zone (the OS setting), for platforms where Go can't
// read an IANA name (Windows).
func (a *App) SetTimeZone(tz string) {
	if validTZ(tz) {
		frontTZ.Store(tz)
	}
}

// windowFocused: Argus's window is on screen and focused.
func (a *App) windowFocused() bool {
	a.sh.mu.Lock()
	v := a.sh.visible
	a.sh.mu.Unlock()
	return v && winFocused.Load()
}

var tzRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_+-]*(/[A-Za-z0-9_+-]+){0,2}$`)

func validTZ(tz string) bool {
	tz = strings.TrimSpace(tz)
	return tz != "" && tz != "Local" && len(tz) < 64 && tzRe.MatchString(tz)
}

// osTimeZone is the user's IANA zone, from the OS: $TZ, /etc/localtime's link, /etc/timezone,
// then what the frontend read (Intl). "" when none is known (the gateway then marks tz_missing
// and never assumes a zone).
func osTimeZone() string {
	if tz := strings.TrimPrefix(os.Getenv("TZ"), ":"); validTZ(tz) {
		return tz
	}
	if runtime.GOOS != "windows" {
		if p, err := filepath.EvalSymlinks("/etc/localtime"); err == nil {
			if i := strings.Index(p, "zoneinfo/"); i >= 0 && validTZ(p[i+9:]) {
				return p[i+9:]
			}
		}
		if b, err := os.ReadFile("/etc/timezone"); err == nil && validTZ(strings.TrimSpace(string(b))) {
			return strings.TrimSpace(string(b))
		}
	}
	if s, _ := frontTZ.Load().(string); validTZ(s) {
		return s
	}
	if n := time.Local.String(); validTZ(n) {
		return n
	}
	return ""
}

// runCloudTools are the tools a Cloud run asks the gateway to run itself (like Argus Mobile's
// cloud tool loop): they need nothing from this computer.
var runCloudTools = []string{"web_search", "fetch_page"}

func (a *App) runsAPI() bgrun.API {
	if runsAPIOverride != nil {
		return runsAPIOverride
	}
	if cloudModels == nil || cloudModels.GW == nil {
		return nil
	}
	return &bgrun.HTTP{Base: cloudModels.GW.Base, Token: a.argusToken, HC: cloudModels.GW.HC}
}

// runsOn: Argus Cloud answers and Cloud runs aren't switched off (ARGUS_RUNS=0).
func (a *App) runsOn() bool {
	if runsOnOverride != nil {
		return runsOnOverride()
	}
	if os.Getenv(brand.UPPER+"_RUNS") == "0" {
		return false
	}
	return cloudModelsOn() && a.argusToken() != ""
}

// startBgRuns sets up the follower and picks up runs left from the last session.
func (a *App) startBgRuns() {
	a.ensureBgRuns()
	go func() {
		time.Sleep(3 * time.Second)
		a.resumeRuns(0)
	}()
}

var bgOnce sync.Mutex

func (a *App) ensureBgRuns() *bgrun.Manager {
	bgOnce.Lock()
	defer bgOnce.Unlock()
	if bgRuns != nil {
		return bgRuns
	}
	bgRuns = &bgrun.Manager{
		API:      a.runsAPI(),
		Store:    &bgrun.Store{Path: filepath.Join(config.Dir(), "runs-pending.json")},
		Follower: a.followerFor,
		Deliver:  a.deliverFinal,
		Notifier: &bgrun.Notifier{Focused: a.windowFocused, Send: a.notifyFinal},
	}
	return bgRuns
}

func (a *App) follower(conv string) *bgrun.Follower {
	return &bgrun.Follower{API: a.runsAPI(), Device: a.deviceFor(conv), Poll: runsPoll, Sleep: runsSleep, NewTools: a.runNewTools(conv)}
}

// runNewTools: after find_tools (or a connector group load) ran inside a Cloud run, the tools it
// turned on go to the gateway with the results, so the run can call them from its next step.
// This replaces the 0.19.14 keyword pre-activation (no keyword routing, docs/LEAN-TOOLS.md).
func (a *App) runNewTools(conv string) func([]bgrun.ToolCall) any {
	return func(calls []bgrun.ToolCall) any {
		grew := false
		for _, c := range calls {
			if n := c.Function.Name; n == "find_tools" || n == "connector_tools" {
				grew = true
			}
		}
		if !grew {
			return nil
		}
		all := tools.Select("chat:" + conv)
		if a.conn != nil {
			all = append(all, a.conn.Tools()...)
		}
		return a.modeTools(all)
	}
}

// followerFor follows run e and tells the chat what it is doing (working pill, delivery status)
// through the one adapter, internal/runevents. Steps are never notifications.
func (a *App) followerFor(e bgrun.Entry) *bgrun.Follower {
	f := a.follower(e.Conv)
	tr := &runevents.Tracker{RunID: e.RunID, ClientMsgID: e.ClientMsgID, Request: e.Ask}
	var mu sync.Mutex
	f.OnEvent = func(ev bgrun.Event) {
		mu.Lock()
		out := tr.FromRun(ev)
		mu.Unlock()
		a.emitRun(e.Conv, out...)
	}
	f.OnCall = func(c bgrun.ToolCall) {
		mu.Lock()
		out := tr.FromToolCall(c.Function.Name, friendlyTool(c.Function.Name, c.Function.Arguments))
		mu.Unlock()
		a.emitRun(e.Conv, out...)
	}
	// 0.24.5: a run that stops at the gateway's step limit carries on by itself (no "Couldn't finish that. The
	// run stopped after 12 steps. Break the task into smaller steps").
	f.Extend = func(ctx context.Context, from string, done []bgrun.DoneStep) (string, error) {
		return a.extendRun(ctx, from, done)
	}
	// 0.25.3 (Finn): a run that changed things and never tested them isn't done. It goes on in a run that
	// tests and fixes the work, the same way a step-limited run carries on.
	f.Untested = func(done []bgrun.DoneStep) string { return a.runUntestedIn(e.Conv, done) }
	f.Verify = func(ctx context.Context, from string, done []bgrun.DoneStep, reply, note string) (string, error) {
		return a.nextRun(ctx, from, bgrun.VerifyNote(done, reply, note))
	}
	f.OnExtend = func(from, to string) {
		m := a.ensureBgRuns()
		if m.Store == nil {
			return
		}
		for _, x := range m.Store.All() {
			if x.RunID == e.RunID || x.Live() == from {
				x.Cur = to
				m.Store.Add(x)
			}
		}
	}
	return f
}

// runReqs keeps each Cloud run's request while it runs (this session only), so a run stopped by the step limit
// can carry on in a new run with the same messages and tools.
var runReqs sync.Map // run id -> bgrun.CreateReq

// extendRun starts the run that carries on a request whose run `from` stopped at the step limit: the same
// messages and tools, plus one [Continue] message saying what already ran. It returns the new run's id.
func (a *App) extendRun(ctx context.Context, from string, done []bgrun.DoneStep) (string, error) {
	return a.nextRun(ctx, from, bgrun.ContinueNote(done))
}

// runUntested is why a Cloud run's work isn't proven yet ("" when it is), from what this computer ran.
func runUntested(done []bgrun.DoneStep) string {
	p := &tools.Proof{}
	for _, d := range done {
		p.Note(d.Name, d.Args, d.Result)
	}
	if !p.Untested() {
		return ""
	}
	return p.VerifyNote()
}

// runUntestedIn is runUntested for a chat: when only web pages are untested, the app checks
// them itself by opening the newest one in Design (0.26.3 retest: the Cloud run was sent back
// to test the page and the chat got three replies and a Not tested footer). A design's own chat
// is never sent back for a page.
func (a *App) runUntestedIn(conv string, done []bgrun.DoneStep) string {
	p := &tools.Proof{}
	for _, d := range done {
		p.Note(d.Name, d.Args, d.Result)
	}
	if !p.Untested() {
		return ""
	}
	if !p.PagesOnly() {
		return p.VerifyNote()
	}
	if isDesignConv(conv) {
		return ""
	}
	var pages []string
	for _, d := range done {
		if d.Name != "file_write" && d.Name != "file_edit" {
			continue
		}
		var args map[string]any
		_ = json.Unmarshal([]byte(d.Args), &args)
		if path, _ := args["path"].(string); path != "" {
			pages = append(pages, a.chatPath(conv, path))
		}
	}
	a.mu.Lock()
	s := a.live[conv]
	if s == nil && a.cur != nil && a.cur.id == conv {
		s = a.cur
	}
	a.mu.Unlock()
	if s == nil {
		s = &session{id: conv}
	}
	return a.pageCheck(s, pages, a.lastPrompt(conv))
}

// chatPath resolves a tool's path argument the way the chat's tools did: ~ is home, a
// relative path is in the chat's folder.
func (a *App) chatPath(conv, p string) string {
	p = strings.TrimSpace(strings.TrimPrefix(p, "file://"))
	if p == "~" || strings.HasPrefix(p, "~/") {
		return filepath.Join(homeDir(), p[1:])
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	a.mu.Lock()
	dir := a.prefs.Folder
	if s := a.live[conv]; s != nil && s.folder != "" {
		dir = s.folder
	}
	a.mu.Unlock()
	return filepath.Join(dir, p)
}

// nextRun starts the run that carries on run `from`'s request: the same messages and tools plus one
// user message (a [Continue] after the step limit, a [Check] for untested work). It returns its id.
func (a *App) nextRun(ctx context.Context, from, add string) (string, error) {
	v, ok := runReqs.Load(from)
	if !ok {
		return "", errors.New("no request kept for run " + from)
	}
	api := a.runsAPI()
	if api == nil {
		return "", errors.New("no runs API")
	}
	req := v.(bgrun.CreateReq)
	var msgs []json.RawMessage
	if err := json.Unmarshal(req.Messages, &msgs); err != nil {
		return "", err
	}
	note, _ := json.Marshal(map[string]string{"role": "user", "content": add})
	msgs = append(msgs, note)
	raw, err := json.Marshal(msgs)
	if err != nil {
		return "", err
	}
	next := req
	next.ClientMsgID = bgrun.NewClientMsgID()
	next.Messages = raw
	cr, err := runevents.Create(ctx, api, next, nil, runsCreateSleep)
	if err != nil {
		return "", err
	}
	runReqs.Store(cr.RunID, req) // a further carry-on starts from the original request again, with the full log
	runReqs.Delete(from)
	go func(id string) { // the stopped run is finished with: the gateway can forget it
		dctx, dcancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer dcancel()
		_ = api.Delete(dctx, id)
	}(from)
	return cr.RunID, nil
}

// clipAsk keeps the first line of a request, short, for Entry.Ask.
func clipAsk(s string) string {
	s = strings.TrimSpace(strings.SplitN(s, "\n", 2)[0])
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200])
	}
	return s
}

// emitRun sends run events to the chat view ("run_event"; the frontend's runEvents.js reads them).
func (a *App) emitRun(conv string, evs ...runevents.Ev) {
	for _, ev := range evs {
		ev.Conv = conv
		if eventTap != nil {
			eventTap("run_event", ev)
		}
		a.emit("run_event", ev)
	}
}

var lastResume atomic.Int64

// resumeRuns: GET /v1/runs and pick up our unfinished runs (finals that landed while Argus was
// away, device tool calls waiting for this computer). every throttles repeated calls.
func (a *App) resumeRuns(every time.Duration) {
	m := a.ensureBgRuns()
	if m.API == nil || len(m.Store.All()) == 0 {
		return
	}
	now := time.Now().UnixNano()
	if every > 0 && now-lastResume.Load() < int64(every) {
		return
	}
	lastResume.Store(now)
	if a.runsAPIOK() {
		_, _ = m.Resume(a.bgCtx()) // the follows it starts live as long as the app
	}
}

func (a *App) runsAPIOK() bool {
	return runsAPIOverride != nil || a.argusToken() != ""
}

// bgCtx lives as long as the app (background follows).
func (a *App) bgCtx() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

// ---------------- the turn ----------------

// bgTurn handles a user turn the ack-and-background way. false: run it the classic way.
func (a *App) bgTurn(ctx context.Context, s *session, in agents.Input) bool {
	if in.Kind != "" && in.Kind != "user" {
		return false
	}
	a.mu.Lock()
	last := ""
	for i := len(s.hist) - 1; i >= 0; i-- {
		if s.hist[i].Role == "user" {
			last = s.hist[i].Content
			break
		}
	}
	design := s.tab == "design" || strings.HasPrefix(last, "[Design edit]")
	private := isPrivate(s.id)
	s.detach = false
	a.mu.Unlock()
	if design || private || last == "" || strings.HasPrefix(last, continueTag) {
		return false
	}
	// Only a request to DO something (a change on this computer or out in the world) goes the
	// ack-and-background way. Greetings, chat, questions, look-ups and summaries stay the classic
	// streaming turn: the gateway's runs return a step's text whole (no token stream), so routing
	// them through a run made the first word wait for the whole reply (3-20 s in the 0.19.14
	// strict run), and they get no ack anyway.
	// 0.26.6 model-first (docs/MODEL-FIRST.md): a chat turn streams; no regex on the user's words
	// picks the ack-and-background route. Long work goes to a background agent when the model (or
	// the user) asks for one with dispatch_agent. The Cloud run path stays behind chatRuns for runs
	// already saved and for its tests.
	if !chatRuns {
		return false
	}
	intent, ok := bgAction(last)
	if !ok {
		return false
	}
	if a.runsOn() {
		return a.cloudRun(ctx, s, last, intent)
	}
	// Local / own-key turns stream directly instead of emitting an automated ack bubble.
	return false
}

// runRequest is the run's messages and tools: the same system prompt and history as a classic
// turn, Argus's own tools (they run on this computer when the gateway asks).
func (a *App) runRequest(ctx context.Context, s *session) ([]llm.Message, []llm.Tool) {
	a.mu.Lock()
	full := append([]llm.Message(nil), s.hist...)
	id := s.id
	a.mu.Unlock()
	hist, longExtra := a.longContext(withSkipFold(ctx), s, full)
	if longchat.Tokens(hist) > longchat.Budget(a.contextWindow()) {
		// 0.24.2: a Cloud run's request skips the fold (the ack waits on it), so the chat is compacted in
		// the background instead, quietly; the user is never asked to start a fresh chat.
		a.compactSoon(s)
	}
	hist = dropAcks(hist)
	conv := "chat:" + id
	q := recentQuery(hist)
	sys := promptOrder(a.systemStable(q), longChatLine, a.systemLive(q), tools.ExtraLine(conv), longExtra, "") + weatherLine + teamLine() + focusNote(hist)
	msgs := append([]llm.Message{{Role: "system", Content: persona.System()}, {Role: "system", Content: sys + a.firstNameLine()}}, hist...)
	var all []llm.Tool
	all = append(all, tools.Select(conv)...)
	if a.conn != nil {
		all = append(all, a.conn.Tools()...)
	}
	all = append(all, weatherTool())
	all = append(all, teamTools()...) // 0.25.0: the lead's bot team (bots_team.go)
	return msgs, a.modeTools(all)
}

// cloudRun is one Argus Cloud turn as a Cloud run. false: the gateway couldn't take it (an older
// gateway, too large, unreachable), so the classic loop answers instead.
// intent is the app's own read of the request (bgAction): it is an action, so when the gateway
// sends no ack line (live 0.19.14: "Run this command and tell me its output" came back without
// one and the chat sat on the typing state for 9-15 s) the local ack line is shown instead.
func (a *App) cloudRun(ctx context.Context, s *session, last, intent string) bool {
	api := a.runsAPI()
	m := a.ensureBgRuns()
	if api == nil {
		return false
	}
	msgs, sent := a.runRequest(ctx, s)
	req := bgrun.CreateReq{
		ClientMsgID: bgrun.NewClientMsgID(),
		TZ:          osTimeZone(),
		Messages:    llm.Wire(llm.Sanitize(msgs), true, false),
		Task:        cloudai.Task(msgs, sent, false),
		CloudTools:  runCloudTools,
	}
	if len(sent) > 0 {
		req.Tools = llm.AdaptTools(sent, "")
	}
	// Offline: the message stays "Sending" and is tried again with the same client_msg_id (the
	// gateway is idempotent on it: no second run, no duplicate message).
	cr, err := runevents.Create(ctx, api, req, func(ev runevents.Ev) { a.emitRun(s.id, ev) }, runsCreateSleep)
	if err != nil {
		code := bgrun.StatusOf(err)
		if code == 401 || code == 403 {
			line := cloudai.Friendly(code, err.Error())
			if code == 401 {
				line = cloudai.Expired
			}
			a.temit(s, "error", map[string]any{"message": line, "kind": "model"})
			a.finishTurn(s)
			return true
		}
		return false
	}
	runReqs.Store(cr.RunID, req)
	ack := bgrun.AckLine(cr.Ack)
	e := bgrun.Entry{RunID: cr.RunID, ClientMsgID: req.ClientMsgID, Conv: s.id, Action: ack != "" || cr.Ack != nil || intent != "", Created: time.Now(), Ask: clipAsk(stripAttached(last))}
	if cr.Ack != nil {
		e.Intent = cr.Ack.Intent
	}
	if e.Intent == "" && intent != "" {
		e.Intent, e.LocalIntent = intent, true
	}
	// Held from the start, so a resume (start-up, refocus) can't take the run between Track and
	// its follow (a foreground turn would then never end).
	m.Hold(e.RunID)
	m.Track(e)
	// No automated "On it..." ack chat bubbles: emit only the quiet receipt status and follow
	// in the foreground until the real reply lands (a new message detaches the run to background).
	if ack != "" || cr.Ack != nil {
		a.emitRun(s.id, runevents.For(cr, e.ClientMsgID).Ack()...)
	}
	f := a.followerFor(e)
	fin, ferr := f.Follow(ctx, e.RunID, 0, e.Action)
	if fin.Intent == "" {
		fin.Intent = e.Intent
	}
	if ferr == nil {
		runReqs.Delete(fin.RunID)
		runReqs.Delete(e.RunID)
		m.FinishHeld(e, fin)
		a.showFinal(s, fin)
	} else {
		m.Unhold(e.RunID)
	}
	switch {
	case ferr == nil:
	case ctx.Err() != nil:
		a.mu.Lock()
		detach := s.detach
		a.mu.Unlock()
		if detach {
			// A new message came in: this run keeps going and lands as its own message.
			if fin.RunID != "" && fin.RunID != e.RunID {
				e.Cur = fin.RunID // it was carried on past a step-limit stop: follow the run doing the work now
			}
			m.Follow(a.bgCtx(), e, 0)
		} else {
			// 0.24.3: the user pressed Stop. The run is forgotten here and ended on the gateway, so no
			// resume (start-up, refocus) picks it up and carries on clicking (custop.go).
			m.Store.Remove(e.RunID)
			runReqs.Delete(e.RunID)
			runReqs.Delete(fin.RunID)
			go func(ids ...string) {
				dctx, dcancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer dcancel()
				for _, id := range ids {
					if id != "" {
						_ = api.Delete(dctx, id)
					}
				}
			}(e.RunID, map[bool]string{true: fin.RunID}[fin.RunID != e.RunID])
			a.temit(s, "stopped", map[string]any{"resumable": false})
		}
	default:
		// Lost touch with the gateway: the run stays tracked and the next resume shows it.
		a.temit(s, "error", map[string]any{"message": cloudai.Unreachable, "kind": "model"})
	}
	a.finishTurn(s)
	return true
}

// dropAcks leaves the ack bubbles out of what the model sees: they stay in the chat for the user,
// but a history full of "On it. I'll confirm when it's done." taught the model to answer a new
// request with the same line and no tool call (live 0.19.14, files run with prior history).
//
// A task whose final hasn't landed yet (its ack is followed by a newer user message or ends the
// chat) is left out too, request and ack: it is being done in the background, and a model that
// sees the request unanswered does it again or answers it inside the next reply (live 0.19.14 N3:
// "51\n\nI'll create bg-1.txt…").
func dropAcks(h []llm.Message) []llm.Message {
	out := h[:0:0]
	for i, m := range h {
		if m.Role == "assistant" && len(m.ToolCalls) == 0 && bgrun.IsAckLine(m.Content) {
			pending := i+1 >= len(h) || h[i+1].Role == "user"
			if pending && len(out) > 0 && out[len(out)-1].Role == "user" {
				out = out[:len(out)-1]
			}
			continue
		}
		if m.Role == "assistant" && strings.HasPrefix(m.Content, "Done ✓") {
			// "Done ✓" is the chat's mark for a confirmed result, not the model's words: a model
			// that sees it starts its own replies with it, tool or not (live 0.19.14 memsave run
			// with prior history: "Done ✓ Got it…" and nothing saved).
			m.Content = strings.TrimSpace(strings.TrimPrefix(m.Content, "Done ✓"))
			if m.Content == "" {
				m.Content = "Done."
			}
		}
		out = append(out, m)
	}
	return out
}

// chatRuns turns on the 0.19.14 ack-and-background route for chat turns (off since 0.26.6: it
// chose the route with a keyword regex, bgAction).
var chatRuns = false

// cloudLocalAck: a Cloud action run the gateway sent no ack line for gets the local one. Tests of
// the no-ack foreground follow (kept for a run with no ack at all) switch it off.
var cloudLocalAck = true

// showAck shows the ack as Argus's bubble and keeps it in the chat.
func (a *App) showAck(s *session, line string) {
	a.temit(s, "delta", line)
	a.mu.Lock()
	s.hist = append(s.hist, llm.Message{Role: "assistant", Content: line})
	a.mu.Unlock()
	a.temit(s, "done", map[string]any{"ack": true, "route": cloudai.Name})
}

// showFinal shows a final in the turn's own bubble (foreground).
func (a *App) showFinal(s *session, f bgrun.Final) {
	a.mu.Lock()
	ask := stripAttached(lastUserText(s.hist))
	a.mu.Unlock()
	text := privacy.OwnerReply(ask, f.Message()) // v0.19.16 owner guard, as in run()
	a.temit(s, "delta", text)
	a.mu.Lock()
	s.hist = append(s.hist, llm.Message{Role: "assistant", Content: text})
	a.mu.Unlock()
	d := map[string]any{"route": cloudai.Name, "final": f.Kind}
	a.temit(s, "done", d)
}

// finishTurn ends a turn that bgTurn handled: the chat is idle and saved.
func (a *App) finishTurn(s *session) {
	a.clearComputerUseActive()
	a.endSession(s)
	a.saveConv(s)
	a.mu.Lock()
	id, hist := s.id, append([]llm.Message(nil), s.hist...)
	a.mu.Unlock()
	if a.ctx != nil && !isPrivate(id) {
		a.maybeRetitle(id, hist)
	}
	if id == mainConv {
		a.mcAfterTurn(hist) // 0.28.0 (mainchats.go)
	}
}

// deliverFinal puts a background final in its chat: the open session (on screen or working) or
// the saved chat, and tells the chat view.
func (a *App) deliverFinal(e bgrun.Entry, f bgrun.Final) {
	runReqs.Delete(f.RunID)
	runReqs.Delete(e.RunID)
	msg := llm.Message{Role: "assistant", Content: privacy.OwnerReply(e.Ask, f.Message())} // v0.19.16 owner guard
	a.mu.Lock()
	s := a.live[e.Conv]
	if s == nil && a.cur != nil && a.cur.id == e.Conv {
		s = a.cur
	}
	if s != nil {
		s.hist = insertFinal(s.hist, msg, s.running())
	}
	a.mu.Unlock()
	if s != nil {
		a.saveConv(s)
	} else {
		appendToConv(e.Conv, msg)
	}
	ev := map[string]any{"conv": e.Conv, "text": msg.Content, "kind": f.Kind, "run_id": e.RunID}
	if eventTap != nil {
		eventTap("argus_msg", ev)
	}
	a.emit("argus_msg", ev)
}

// insertFinal adds a background final to a chat's history. While a newer turn is running in that
// chat, the final goes in before that turn's user message: appended after it, the running turn
// (and any retry it builds from the history) would see the chat end on Argus's "Done ✓" instead of
// the user's question, and could answer the old task again (live 0.19.14 N3 run 1).
func insertFinal(hist []llm.Message, msg llm.Message, running bool) []llm.Message {
	if running {
		for i := len(hist) - 1; i >= 0; i-- {
			if hist[i].Role == "user" {
				out := make([]llm.Message, 0, len(hist)+1)
				out = append(out, hist[:i]...)
				out = append(out, msg)
				return append(out, hist[i:]...)
			}
		}
	}
	return append(hist, msg)
}

// notifyFinal is the one desktop notification for a final (the window isn't focused).
func (a *App) notifyFinal(conv, text string) {
	if notifyTap != nil {
		notifyTap(conv, text)
		return
	}
	if a.ctx == nil || a.prefs.Notify.Off || a.prefs.Notify.NoTasks {
		return
	}
	if isPrivate(conv) {
		text = brand.NAME + " answered in your private chat."
	}
	_, _ = a.send(notify.Note{Title: brand.NAME, Body: text, Kind: "task", Chat: conv})
}

// notifyTap lets tests see the desktop notifications.
var notifyTap func(conv, text string)

// ---------------- device tools ----------------

var badResult = regexp.MustCompile(`^(Error|exit [1-9]|Refused|` + brand.NAME + ` couldn't|Tool error)|did NOT approve`)

// toolFailed is a tool result that says it didn't work (same rule as the chat's step rows).
func toolFailed(res string) bool { return badResult.MatchString(strings.TrimSpace(res)) }

// deviceFor runs the gateway's tool calls for a run of chat conv on this computer.
func (a *App) deviceFor(conv string) bgrun.Device {
	return func(ctx context.Context, c bgrun.ToolCall) (string, bool) {
		name, args := c.Function.Name, c.Function.Arguments
		if strings.TrimSpace(args) == "" {
			args = "{}"
		}
		var out string
		switch {
		case deviceToolTap != nil:
			out = deviceToolTap(ctx, conv, name, args)
		case a.modeBlock(name, args) != "":
			out = a.modeBlock(name, args)
		case agents.IsMainTool(name):
			out = "Error: background agents aren't available in Cloud runs."
		case isTeamTool(name):
			out, _ = a.teamExec(name, args, conv)
		case name == "update_argus":
			out = a.selfUpdate()
		case name == "get_weather":
			out = a.runWeather(ctx, args)
		case a.conn != nil && a.conn.Handles(name):
			out = a.conn.Run(ctx, name, args)
		default:
			out = tools.RunCtx(ctx, a.envFor(conv), name, args)
		}
		return out, !toolFailed(out)
	}
}

// envFor is the tools' env of chat conv (its own folder and shell when it is open).
func (a *App) envFor(conv string) *tools.Env {
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.live[conv]; s != nil && s.env != nil {
		return s.env
	}
	if a.cur != nil && a.cur.id == conv && a.cur.env != nil {
		return a.cur.env
	}
	return a.env
}

// ---------------- local / own-key ----------------

// bgSink collects a shadow turn's events (they never reach the screen).
type bgSink struct {
	mu       sync.Mutex
	kind     string // done | error | stopped
	errLine  string
	noProof  bool
	untested bool
	tools    int
	lastBad  bool
	anyTools bool
	// step sees each tool call of the shadow turn (the working pill's line, from local intent).
	step func(name, args string)
}

func (b *bgSink) event(ev string, d any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch ev {
	case "done":
		b.kind = "done"
		if m, ok := d.(map[string]any); ok {
			if u, _ := m["unverified"].(bool); u {
				b.noProof = true
			}
			if u, _ := m["untested"].(bool); u {
				b.untested = true
			}
		}
	case "error":
		b.kind = "error"
		switch v := d.(type) {
		case string:
			b.errLine = v
		case map[string]any:
			b.errLine, _ = v["message"].(string)
		}
	case "stopped":
		b.kind = "stopped"
	case "tool":
		if m, ok := d.(map[string]string); ok && b.step != nil {
			go b.step(m["name"], m["args"])
		}
	case "tool_done":
		if m, ok := d.(map[string]string); ok {
			b.tools++
			b.anyTools = true
			b.lastBad = toolFailed(m["result"])
		}
	}
}

// final is the shadow turn's final; base is how long its history was when it started.
func (b *bgSink) final(s *session, base int, id, intent string) bgrun.Final {
	b.mu.Lock()
	defer b.mu.Unlock()
	f := bgrun.Final{RunID: id, Action: true, DeviceOK: true, Intent: intent}
	reply := ""
	for i := len(s.hist) - 1; i >= base && i >= 0; i-- {
		if s.hist[i].Role == "assistant" && strings.TrimSpace(s.hist[i].Content) != "" {
			reply = s.hist[i].Content
			break
		}
	}
	switch b.kind {
	case "done":
		f.Kind, f.Reply = bgrun.KindDone, reply
		f.DeviceRan = b.anyTools
		f.DeviceOK = !b.lastBad
		f.NoProof = b.noProof
		if b.untested {
			// the reply already ends with the line (app.go); only the "Done ✓" goes
			f.Untested = true
			f.Reply = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(f.Reply), strings.TrimSpace(tools.UntestedLine)))
		}
	case "stopped":
		f.Kind, f.Reason, f.Try = bgrun.KindFailed, "It was stopped before it finished.", "Ask again when you're ready."
	default:
		line := strings.TrimSpace(b.errLine)
		if line == "" {
			line = "Something went wrong before it finished."
		}
		f.Kind, f.Reason, f.Try = bgrun.KindFailed, line, "Retry and I'll have another go."
	}
	return f
}

// localBg: an action request on a local / own-key model. The ack shows at once, the composer is
// free, and the work runs on a shadow copy of the chat in the background.
func (a *App) localBg(s *session, last string) bool {
	intent, line := bgrun.LocalAck(stripAttached(last), true)
	if line == "" {
		return false
	}
	m := a.ensureBgRuns()
	a.mu.Lock()
	base := append([]llm.Message(nil), s.hist...)
	id := "local-" + newID()
	tr := &runevents.Tracker{RunID: id, Request: stripAttached(last)}
	var trMu sync.Mutex
	sink := &bgSink{step: func(name, args string) {
		trMu.Lock()
		out := tr.FromToolCall(name, friendlyTool(name, args))
		trMu.Unlock()
		a.emitRun(s.id, out...)
	}}
	sh := &session{id: s.id, hist: base, folder: s.folder, project: s.project, started: true, tab: s.tab,
		app: a, ctxFrom: s.ctxFrom, bg: sink}
	if s.env != nil {
		e := *s.env
		e.Status = func(string) {} // no "working" lines
		sh.env = &e
	}
	a.mu.Unlock()
	// A local run: this computer has the message at once, and the ack is Argus reading it.
	a.emitRun(s.id, runevents.Accepted(&bgrun.Created{RunID: id}, ""))
	trMu.Lock()
	a.emitRun(s.id, tr.Ack()...)
	trMu.Unlock()
	a.showAck(s, line)
	a.finishTurn(s)
	e := bgrun.Entry{RunID: id, Conv: s.id, Action: true, Intent: intent, Created: time.Now(), Ask: clipAsk(stripAttached(last))}
	go func() {
		a.run(a.bgCtx(), sh)
		m.Land(e, sh.bg.final(sh, len(base), id, intent))
	}()
	return true
}
