package main

// Agents plan, step B (docs/plans/plan-agents.md, decisions of 8 Dec 2026): when an agent is made.
//
//   - Two tools on every pure tool turn (not private chats, not chat-only models, not inside an agent):
//     agent_start {brief, folder?, isolated?, continue_stopped?} and agent {action, handle, text}. Their
//     descriptions say what they do, never when to use them; misuse is measured by the eval, not prevented by a rule.
//   - The resumable stub: a turn a new message stops keeps its history, folder, files and step. The next turn can
//     hand it to an agent with continue_stopped; it expires after that turn or 30 minutes. The agent takes over the
//     stopped turn's verifier (its gate state; the verifier is stopped), so one agent owns the files.
//   - File claims: a file an active, non-isolated agent wrote is claimed; a write to it from the chat or another
//     agent doesn't run and the result names the agent. Claims end with the agent and are saved with it.
//
// Every result is a fact. Depth stays 1: an agent's stand-in chat gets no agent tools, and agentExec refuses them.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

const (
	pureAgentStartName = "agent_start"
	pureAgentName      = "agent"
	stubTTL            = 30 * time.Minute
)

// pureAgentsOn switches step B's tools on.
var pureAgentsOn = true

func isPureAgentTool(n string) bool {
	return n == pureAgentStartName || n == pureAgentName || n == pureBrowserTaskName
}

// pureAgentTools are agent_start and agent. Plain descriptions of what each does.
func pureAgentTools() []llm.Tool {
	boolean := func(desc string) map[string]any { return map[string]any{"type": "boolean", "description": desc} }
	return []llm.Tool{
		pureTool(pureAgentStartName, "Start a background agent: "+brand.NAME+" working on a brief on its own while this chat goes on. "+
			"It has this chat's tools except the agent tools, and its steps, approvals and questions show on its own card in the chat. "+
			"Returns its handle at once; its report comes back to this chat as a message when it finishes.",
			map[string]any{
				"brief":            str("What the agent works on. It doesn't see this chat, so the brief carries the paths, names and details it needs."),
				"folder":           str("The folder it works in, absolute or relative to this chat's folder. Default: this chat's folder."),
				"isolated":         boolean("Work in its own git worktree (or copy) of the folder; its changes reach the folder when agent apply brings them in."),
				"continue_stopped": boolean("Hand the work this chat's last turn was doing when a new message stopped it (its history, files and folder) to the agent, which carries on from there. The brief is optional then."),
			}),
		pureTool(pureAgentName, "This chat's background agents. list returns each one's handle, state, last step and the files it has claimed; "+
			"message sends a running agent text it reads at its next step; stop ends it; apply brings an isolated agent's changes into the folder; discard throws its copy away.",
			map[string]any{
				"action": map[string]any{"type": "string", "enum": []string{"list", "message", "stop", "apply", "discard"}},
				"handle": str("The agent's handle (not needed for list)."),
				"text":   str("The message, for message."),
			}, "action"),
	}
}

// withAgentTools adds agent_start and agent to a turn that sends tools, in a chat that can keep agents.
func (a *App) withAgentTools(s *session, sent []llm.Tool) []llm.Tool {
	if len(sent) == 0 || !a.agentsOffered(s) {
		return sent
	}
	sent = append(sent, pureAgentTools()...)
	if pureBrowserTaskOn && pureBrowserSent(sent) {
		sent = append(sent, pureBrowserTaskTool()) // Unreleased: browser tasks (pure_browsertask.go)
	}
	return sent
}

// agentsOffered: this chat can keep background agents (not private, not an agent's own chat, a manager running).
func (a *App) agentsOffered(s *session) bool {
	return pureAgentsOn && a.agents != nil && s != nil && !isPrivate(s.id) && !isAgentConv(s.id)
}

// ---------------- the resumable stub ----------------

// stoppedWork is a turn a new message stopped: what it was doing, so an agent can carry on.
type stoppedWork struct {
	hist     []llm.Message // from the turn's user message to where it stopped (calls paired with results)
	request  string
	folder   string
	files    []string // files the turn wrote (full paths)
	steps    int
	gate     *verifyGate
	verifier string // the verifier agent its red files went to ("" = none)
	why      string // "" = a new message stopped it; else why the turn ended with work left (the time budget)
	turn     int
	at       time.Time
}

// stubClock is time.Now (tests move it).
var stubClock = time.Now

// turnStarted counts the chat's pure turns and drops a stub that has outlived the turn after it.
func (a *App) turnStarted(s *session) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s.turnN++
	if st := s.stub; st != nil && (s.turnN > st.turn+1 || stubClock().Sub(st.at) > stubTTL) {
		s.stub = nil
	}
}

// keepStub keeps the stopped turn as a stub. vh is the verifier its red files went to.
func (a *App) keepStub(s *session, vg *verifyGate, vh string) { a.keepStubWhy(s, vg, vh, "") }

// keepStubWhy is keepStub with why the turn ended ("" = a new message stopped it).
func (a *App) keepStubWhy(s *session, vg *verifyGate, vh, why string) {
	if !pureAgentsOn || isPrivate(s.id) || isAgentConv(s.id) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	from := -1
	for i := len(s.hist) - 1; i >= 0; i-- {
		if s.hist[i].Role == "user" && !isAgentResult(s.hist[i]) {
			from = i
			break
		}
	}
	if from < 0 {
		return
	}
	hist := pairCalls(append([]llm.Message(nil), s.hist[from:]...))
	st := &stoppedWork{hist: hist, request: s.hist[from].Content, gate: vg, verifier: vh, why: why, turn: s.turnN, at: stubClock()}
	if e := s.env; e != nil && e.Root != "" {
		st.folder = e.Root
	} else if s.folder != "" {
		st.folder = s.folder
	} else {
		st.folder = a.prefs.Folder
	}
	for _, m := range hist {
		if m.Role == "assistant" && len(m.ToolCalls) > 0 {
			st.steps++
		}
	}
	if vg != nil {
		vg.mu.Lock()
		st.files = append(st.files, vg.order...)
		vg.mu.Unlock()
	}
	s.stub = st
}

// takeStub hands the stub over (nil = no stopped work, or it expired).
func (a *App) takeStub(s *session) *stoppedWork {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := s.stub
	s.stub = nil
	if st == nil || s.turnN > st.turn+1 || stubClock().Sub(st.at) > stubTTL {
		return nil
	}
	return st
}

// stubLine is the fact an agent that took a stub reads after the stopped turn's history.
const stubLine = "[" + brand.NAME + "] The chat's turn above was stopped here when the user sent a new message, and this work now continues as a background task."

// stubLineFor is stubLine for a stub; one kept at the time budget says the turn ended there instead.
func stubLineFor(st *stoppedWork) string {
	if st == nil || st.why == "" {
		return stubLine
	}
	return "[" + brand.NAME + "] The chat's turn above ended here at " + st.why + " with work left, and this work now continues as a background task."
}

// budgetKeptLine follows the last-step line when a turn runs out of time in a chat that can keep agents: a fact
// about what the next turn can do, never an instruction (agents plan, step B1).
const budgetKeptLine = " This turn's work so far is kept for the next turn: agent_start with continue_stopped carries it on in the background."

// ---------------- file claims ----------------

// writePath is the full path a file_write or file_edit call names, in s's folder ("" = none).
func (a *App) writePath(s *session, args string) string {
	m := map[string]any{}
	_ = json.Unmarshal([]byte(args), &m)
	p, _ := m["path"].(string)
	if strings.TrimSpace(p) == "" {
		return ""
	}
	e := a.tenv(s)
	if e == nil {
		return ""
	}
	full, ok := e.LocalPath(p)
	if !ok {
		return ""
	}
	return filepath.Clean(full)
}

// claimHeld is the result for a write to a file another active agent claims ("" = the write may run).
func (a *App) claimHeld(s *session, c llm.ToolCall) string {
	if a.agents == nil || s == nil {
		return ""
	}
	full := a.writePath(s, c.Function.Arguments)
	if full == "" {
		return ""
	}
	except := ""
	if isAgentConv(s.id) {
		except = strings.TrimPrefix(s.id, "agent:")
	}
	h := a.agents.ClaimedBy(full, except)
	if h == "" {
		return ""
	}
	return fmt.Sprintf("Not written: background agent %q is working on %s (it changed this file and is still running). The agent tool can message or stop it.", h, full)
}

// ---------------- running the tools ----------------

type agentArgs struct {
	Brief    string `json:"brief"`
	Folder   string `json:"folder"`
	Isolated any    `json:"isolated"`
	Continue any    `json:"continue_stopped"`
	Action   string `json:"action"`
	Handle   string `json:"handle"`
	Text     string `json:"text"`
	byUser   bool   // SendBackground: the user started it (never from a model's call)
}

func truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return strings.EqualFold(strings.TrimSpace(x), "true") || x == "1" || strings.EqualFold(x, "yes")
	case float64:
		return x != 0
	}
	return false
}

// pureAgentRun answers agent_start and agent.
func (a *App) pureAgentRun(ctx context.Context, s *session, c llm.ToolCall) string {
	if !pureAgentsOn || a.agents == nil || s == nil || isPrivate(s.id) || isAgentConv(s.id) {
		if s != nil && isAgentConv(s.id) {
			return "Not run: a background agent can't start, message or stop agents; the agent tools are the chat's."
		}
		return "Not run: there is no tool called " + c.Function.Name + " in this chat."
	}
	if c.Function.Name == pureBrowserTaskName {
		return a.browserTaskStart(s, c.Function.Arguments)
	}
	var m agentArgs
	if strings.TrimSpace(c.Function.Arguments) != "" {
		if err := json.Unmarshal([]byte(c.Function.Arguments), &m); err != nil {
			return "Not run: the arguments weren't a JSON object (" + err.Error() + ")."
		}
	}
	if m.Brief == "" {
		var loose map[string]any
		_ = json.Unmarshal([]byte(c.Function.Arguments), &loose)
		m.Brief = firstStr(loose, []string{"task", "prompt", "instructions", "description"})
	}
	if c.Function.Name == pureAgentStartName {
		return a.agentStart(s, m)
	}
	return a.agentAct(s, m)
}

// chatFolder is the folder s works in.
func (a *App) chatFolder(s *session) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if e := s.env; e != nil && e.Root != "" {
		return e.Root
	}
	if s.folder != "" {
		return s.folder
	}
	return a.prefs.Folder
}

// agentHandleFor is a short handle from the brief's first words, not used by an active agent.
func (a *App) agentHandleFor(brief string, cont bool) string {
	f := strings.Fields(agents.CleanHandle(strings.Join(strings.Fields(brief), " ")))
	base := ""
	if len(f) > 0 {
		parts := strings.Split(f[0], "-")
		if len(parts) > 3 {
			parts = parts[:3]
		}
		base = strings.Join(parts, "-")
	}
	if base == "" {
		base = "agent"
		if cont {
			base = "continue"
		}
	}
	h := base
	for i := 2; ; i++ {
		v, ok := a.agents.Get(h)
		if !ok || !agents.Active(v.Status) {
			return h
		}
		h = fmt.Sprintf("%s-%d", base, i)
	}
}

func (a *App) agentStart(s *session, m agentArgs) string {
	cont := truthy(m.Continue)
	isolated := truthy(m.Isolated)
	brief := strings.TrimSpace(m.Brief)
	var st *stoppedWork
	if cont {
		if st = a.takeStub(s); st == nil {
			return "Not started: there is no stopped work in this chat."
		}
	}
	if brief == "" && !cont {
		return "Not started: the brief is empty."
	}
	// The same brief twice while the first still works (a repeated call, or two identical calls in one reply) starts
	// one agent (browser_tabguard.go).
	dispatchMu.Lock()
	defer dispatchMu.Unlock()
	if !cont {
		for _, v := range a.agents.List(s.id) {
			if agents.Active(v.Status) && v.Session == "" && sameWork(v.Task, brief) {
				return fmt.Sprintf("Not started again: agent %q is already working on this brief. Its report comes back to this chat; agent message sends it more to do.", v.Handle)
			}
		}
	}
	base := a.chatFolder(s)
	if st != nil && st.folder != "" {
		base = st.folder
	}
	folder := base
	if f := strings.TrimSpace(m.Folder); f != "" {
		if strings.HasPrefix(f, "~") {
			if home, err := os.UserHomeDir(); err == nil {
				f = filepath.Join(home, strings.TrimPrefix(f, "~"))
			}
		}
		if !filepath.IsAbs(f) && base != "" {
			f = filepath.Join(base, f)
		}
		folder = filepath.Clean(f)
	}
	if folder != "" {
		if fi, err := os.Stat(folder); err != nil || !fi.IsDir() {
			if st != nil {
				a.restoreStub(s, st)
			}
			return "Not started: the folder " + folder + " doesn't exist."
		}
	}
	plan := a.workMode() == "plan"
	if isolated && folder == "" {
		return "Not started: isolated needs a folder, and this chat has none."
	}
	if plan {
		isolated = false // Plan: a read-only agent changes nothing, so it needs no copy
	}
	// Two writers in one folder (the step D eval: a split across three started all three in the chat's folder): an agent
	// started where another of this chat's agents is still working gets its own copy, unless the call said isolated
	// false. The first one keeps the folder; continuing stopped work keeps it too, since that work's files are there.
	shared := ""
	if !isolated && !plan && st == nil && folder != "" && m.Isolated == nil {
		if h := a.busyIn(s.id, folder); h != "" {
			isolated, shared = true, h
		}
	}
	task := brief
	if task == "" && st != nil {
		task = st.request
	}
	spec := &agents.Agent{Handle: a.agentHandleFor(firstNonEmpty(brief, task), cont), Task: task, Conv: s.id, Folder: folder, ByUser: m.byUser}
	if isolated {
		spec.Isolated, spec.Workdir = true, folder
	}
	if plan {
		spec.Mode = "plan"
	}
	var old *verifyGate
	if st != nil {
		spec.Claims = append(spec.Claims, st.files...)
		old = st.gate
		if st.verifier != "" {
			if g, ok := agentGates.Load(st.verifier); ok {
				old = g.(*verifyGate) // the verifier's state is newer than the turn's
			}
			_ = a.agents.Cancel(st.verifier) // one agent owns the files
			dropAgentGate(st.verifier)
		}
	}
	h, state, err := a.agents.DispatchAgentWith(spec, func(ag *agents.Agent) {
		if st == nil {
			return
		}
		hist := append([]llm.Message(nil), st.hist...)
		hist = append(hist, llm.Message{Role: "user", Content: stubLineFor(st)})
		if brief != "" {
			hist = append(hist, llm.Message{Role: "user", Content: "[Message from the chat] " + brief})
		}
		ag.History = pairCalls(hist)
		if old != nil {
			g := a.agentVerifyGate(ag)
			old.mu.Lock()
			g.mu.Lock()
			for _, k := range old.order {
				if f := old.files[k]; f != nil {
					cp := *f
					g.files[k] = &cp
					g.order = append(g.order, k)
				}
			}
			g.mu.Unlock()
			old.mu.Unlock()
		}
	})
	if err != nil {
		if st != nil {
			a.restoreStub(s, st)
		}
		return "Not started: " + err.Error() + "."
	}
	var b strings.Builder
	v, _ := a.agents.Get(h)
	if state == "queued" {
		fmt.Fprintf(&b, "Queued background agent %q: %d agents run at once and it is number %d in the queue.", h, a.agents.Cap(), max(v.Queue, 1))
	} else {
		fmt.Fprintf(&b, "Started background agent %q.", h)
	}
	switch {
	case isolated && shared != "":
		fmt.Fprintf(&b, " Agent %q is already working in %s, so this one works in its own copy; its changes reach the folder when agent apply brings them in.", shared, folder)
	case isolated:
		fmt.Fprintf(&b, " It works in its own copy of %s; its changes reach that folder when agent apply brings them in.", folder)
	case folder != "":
		fmt.Fprintf(&b, " Folder: %s.", folder)
	}
	if plan {
		b.WriteString(" The chat is in Plan mode, so the agent is read-only.")
	}
	if st != nil {
		fmt.Fprintf(&b, " It carries on the stopped turn: %d step(s) so far", st.steps)
		if len(st.files) > 0 {
			fmt.Fprintf(&b, ", files %s", strings.Join(st.files, ", "))
		}
		b.WriteString(".")
		if st.verifier != "" {
			fmt.Fprintf(&b, " The verifier %q was stopped; this agent has its checks.", st.verifier)
		}
	}
	if brief != "" {
		b.WriteString(" Brief it got: " + vgClip(brief, 1200))
	}
	return b.String()
}

// restoreStub puts a stub back when agent_start didn't take it.
func (a *App) restoreStub(s *session, st *stoppedWork) {
	a.mu.Lock()
	if s.stub == nil {
		s.stub = st
	}
	a.mu.Unlock()
}

func (a *App) agentAct(s *session, m agentArgs) string {
	act := strings.ToLower(strings.TrimSpace(m.Action))
	if act == "" || act == "list" {
		return a.agentList(s.id)
	}
	h := agents.CleanHandle(m.Handle)
	if h == "" {
		return "Not run: " + act + " needs the agent's handle."
	}
	v, ok := a.agents.Get(h)
	if !ok || v.Conv != s.id {
		return fmt.Sprintf("Not run: no agent called %q in this chat.", h)
	}
	switch act {
	case "message":
		if strings.TrimSpace(m.Text) == "" {
			return "Not run: message needs text."
		}
		if err := a.agents.Message(h, m.Text); err != nil {
			return "Not run: " + err.Error() + "."
		}
		return fmt.Sprintf("Sent to %q; it reads it at its next step.", h)
	case "stop":
		if err := a.agents.Cancel(h); err != nil {
			return "Not run: " + err.Error() + "."
		}
		return fmt.Sprintf("Stopped %q.", h)
	case "apply", "discard":
		if act == "apply" && a.workMode() == "plan" {
			return "Not run: the chat is in Plan mode, where nothing is applied."
		}
		msg, err := a.agents.ApplySpecialist(h, act)
		if err != nil {
			return "Not run: " + err.Error() + "."
		}
		return msg
	}
	return "Not run: action is one of list, message, stop, apply, discard."
}

// agentList is agent list: facts for each of this chat's agents.
func (a *App) agentList(conv string) string {
	vs := a.agents.List(conv)
	if len(vs) == 0 {
		return "No background agents in this chat."
	}
	var b strings.Builder
	for _, v := range vs {
		fmt.Fprintf(&b, "- %s · %s · %d step(s)", v.Handle, v.Status, v.N)
		if v.Queue > 0 {
			fmt.Fprintf(&b, " · number %d in the queue", v.Queue)
		}
		last := v.Now
		for i := len(v.Steps) - 1; last == "" && i >= 0; i-- {
			last = firstNonEmpty(v.Steps[i].Plain, v.Steps[i].Name)
		}
		if last != "" {
			fmt.Fprintf(&b, " · last step: %s", vgClip(last, 120))
		}
		if v.Isolated || v.Iso != "" {
			fmt.Fprintf(&b, " · isolated copy")
			if v.Review != "" {
				fmt.Fprintf(&b, " (review: %s)", v.Review)
			}
		}
		if len(v.Claims) > 0 && agents.Active(v.Status) {
			fmt.Fprintf(&b, " · files claimed: %s", strings.Join(v.Claims, ", "))
		}
		fmt.Fprintf(&b, "\n  brief: %s\n", vgClip(strings.Join(strings.Fields(v.Task), " "), 160))
		if v.Error != "" {
			fmt.Fprintf(&b, "  error: %s\n", vgClip(v.Error, 200))
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// SendBackground is "Run in background" on the composer (agents plan, step B3): the message and its @ files become
// the brief of a background agent in the chat on screen. A turn that is running carries on; nothing is added to the
// chat's history, and the agent's report comes back to the chat as a message when it finishes.
func (a *App) SendBackground(text string, files []string) string {
	s := a.screen()
	if !a.agentsOffered(s) {
		return "Not started: this chat can't keep background agents."
	}
	var b strings.Builder
	a.writeWithFiles(&b, strings.TrimSpace(text), files)
	return a.agentStart(s, agentArgs{Brief: b.String(), byUser: true})
}

// busyIn is the handle of an agent of this chat that is still working (queued, running or waiting) in folder, a folder
// inside it or one it is inside, and not in a copy; "" when none is.
func (a *App) busyIn(conv, folder string) string {
	for _, v := range a.agents.List(conv) {
		if v.Isolated || v.Folder == "" || !nestedIn(v.Folder, folder) && !nestedIn(folder, v.Folder) {
			continue
		}
		if agents.Active(v.Status) {
			return v.Handle
		}
	}
	return ""
}

// nestedIn reports whether dir is base or a folder inside it.
func nestedIn(dir, base string) bool {
	r, err := filepath.Rel(filepath.Clean(base), filepath.Clean(dir))
	return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator))
}
