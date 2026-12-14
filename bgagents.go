package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/privacy"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// Background agents (v0.4.7): the main chat hands long work to sub-agents and keeps
// chatting. The engine lives in internal/agents; this file wires it to the app: the
// model router, the tools and approval gate, the UI events and the main turn queue.

func agentsDir() string { return filepath.Join(config.Dir(), "desktop", "agents") }

// worktreesDir is where specialists get their own git worktree or folder copy (v0.6.0).
func worktreesDir() string { return filepath.Join(config.Dir(), "desktop", "worktrees") }

// agentGuard stops an agent at the lead's limits: the daily spend cap for every agent,
// and Autopilot's time budget for a specialist (it inherits the lead's budgets).
func (a *App) agentGuard(ag *agents.Agent) string {
	if c := a.cfg.DailyCap; c > 0 && llm.TodayCost() >= c {
		return fmt.Sprintf("stopped: today's spend cap ($%.2f) is reached", c)
	}
	if ag.Kind == agents.Specialist && a.approval() == "autopilot" && !ag.Started.IsZero() {
		a.mu.Lock()
		mins := a.prefs.Composer.APMinutes
		a.mu.Unlock()
		if mins > 0 && time.Since(ag.Started) > time.Duration(mins)*time.Minute {
			return fmt.Sprintf("stopped at the Full access time budget (%d min)", mins)
		}
	}
	return ""
}

// agentPlan is true when an agent may only read and scout: a Plan specialist, or any
// agent while the lead (the main chat) is in Plan mode. An agent never has more
// permissions than the lead.
func (a *App) agentPlan(ag *agents.Agent) bool { return ag.Mode == "plan" || a.workMode() == "plan" }

// agentBlock is why an agent's tool call is refused ("" = allowed): Plan limits, and an agent with its own copy
// writing into the original folder. Results are facts (agents plan, step A).
func (a *App) agentBlock(ag *agents.Agent, name, rawArgs string) string {
	if a.agentPlan(ag) {
		if why := a.planBlock(name, rawArgs); why != "" {
			return "Not run: this task is read-only (Plan) and " + why + "."
		}
	}
	if ag.Iso != nil && writesFiles[name] {
		var args map[string]any
		_ = json.Unmarshal([]byte(rawArgs), &args)
		p, _ := args["path"].(string)
		if p != "" && filepath.IsAbs(p) && insideDir(ag.Iso.OriginalWorkdir(), p) && !insideDir(ag.Iso.Path, p) {
			return "Not written: " + p + " is in the original folder; this task works in its own copy, " + ag.Iso.Workdir() + ", where the same relative path is the file."
		}
	}
	return ""
}

// writesFiles are the file tools a specialist could aim at the original folder.
var writesFiles = map[string]bool{"file_write": true, "file_edit": true, "file_delete": true}

func insideDir(dir, p string) bool {
	rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(p))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// agentCap is how many sub-agents may run at once (Settings › Behaviour).
func (a *App) agentCap() int {
	if a.prefs.MaxAgents > 0 {
		return a.prefs.MaxAgents
	}
	n := agents.DefaultCap
	if a.info.Get().Cores > 0 && a.info.Get().Cores <= 2 {
		n = 1 // a small machine: one agent's builds and installs at a time
	}
	return n
}

func (a *App) startAgents() {
	a.envs = map[string]*tools.Env{}
	a.questions = map[string]chan string{}
	steps := noStepLimit // no step count ends a background agent (Finn, 2026-12-13)
	a.agentSess = map[string]*session{}
	a.agentDec = map[string]*declines{}
	a.agents = agents.New(agents.Runtime{
		Complete: func(ctx context.Context, msgs []llm.Message, ts []llm.Tool) (*llm.Result, error) {
			return completeFitted(ctx, a.cfg, msgs, ts) // a long task's history fits the model's window (pure_fit.go)
		},
		Tools: a.agentTools,
		Fix: func(ag *agents.Agent, calls []llm.ToolCall) []llm.ToolCall {
			out, _ := pureFixCalls(calls, a.agentToolNames(ag)...) // the chat's call repairs
			return out
		},
		Exec:     a.agentExec,
		System:   func(ag *agents.Agent) string { return a.agentSystemLine(ag, time.Now()) },
		Check:    agentCheck,
		Describe: friendlyTool,
		MaxSteps: steps,
		Guard:    a.agentGuard,
		Parallel: func(name string) bool { return tools.ParallelSafe(name) },
		After:    a.agentAfter, // unreleased: the verify gate holds background agents too (pure_handoff.go)
		Hold:     a.agentHold,
	}, agentsDir(), a.agentCap())
	a.agents.SetIsolationDir(worktreesDir())
	a.agents.OnChange = func(v agents.View) {
		if !agents.Active(v.Status) {
			a.dropAgentRun(v.Handle)
		}
		if agents.Active(v.Status) {
			v.Steps = nil // steps stream as agent_step; the whole log comes with the final view
		}
		a.emit("agent", v)
	}
	a.agents.OnStep = func(h string, s agents.Step) {
		if len(s.Result) > 2000 {
			s.Result = s.Result[:2000] + "\n…"
		}
		a.emit("agent_step", map[string]any{"handle": h, "step": s})
	}
	a.agents.OnRemove = func(h string) { a.emit("agent_removed", h) }
	a.agents.OnResult = func(v agents.View) {
		end := browserTaskEnd(v)             // read the page before an agent's own tab closes
		endAgentBrowser(v.Session, v.Handle) // an agent that isn't a browser task: its tab closes with it
		a.dropAgentRun(v.Handle)
		dropAgentGate(v.Handle)
		in := agents.Input{Kind: "agent", Text: agents.ResultMessage(v) + end, Handle: v.Handle, Conv: v.Conv}
		if v.ByUser {
			a.keepResult(in) // the user's own agent: its card shows the report; no model turn answers it
			return
		}
		a.deliverResult(in)
	}
	a.agents.Load()
	a.agents.Prune(7 * 24 * time.Hour)
	a.resumeAfterUpdate()
}

func (a *App) emit(ev string, d any) {
	if h := loadEmitHook(); h != nil { // tests (sessions.go)
		h(ev, privacy.Event(ev, d))
		return
	}
	if a.ctx != nil {
		wr.EventsEmit(a.ctx, ev, privacy.Event(ev, d))
	}
}

// agentConv is a background agent's stand-in chat id: its jobs are owned by "chat:agent:<handle>".
func agentConv(handle string) string { return "agent:" + handle }

// isAgentConv is true for an agent's stand-in chat (agents can't start agents: depth 1).
func isAgentConv(id string) bool { return strings.HasPrefix(id, "agent:") }

// agentTools is an agent's tool list (agents plan, step A): the same set the pure chat sends (pureToolsFor, with the
// screen and app tools the way the chat gets them), without the agent tools, plus ask_user. A dispatch's scope and
// Plan narrow it.
func (a *App) agentTools(ag *agents.Agent) []llm.Tool {
	var all []llm.Tool
	for _, t := range a.pureToolsFor(a.cfg) {
		if !isPureAgentTool(t.Function.Name) {
			all = append(all, t)
		}
	}
	if len(ag.Scope) > 0 {
		want := map[string]bool{}
		for _, s := range ag.Scope {
			want[strings.TrimSpace(s)] = true
		}
		var out []llm.Tool
		for _, t := range all {
			if want[t.Function.Name] {
				out = append(out, t)
			}
		}
		if len(out) > 0 {
			all = out
		}
	}
	if a.agentPlan(ag) {
		var ro []llm.Tool
		for _, t := range all {
			if a.planAllows(t.Function.Name) {
				ro = append(ro, t)
			}
		}
		all = ro
	}
	return append(all, agents.AskTool())
}

// agentToolNames are the names agentTools sends.
func (a *App) agentToolNames(ag *agents.Agent) []string {
	ts := a.agentTools(ag)
	out := make([]string, 0, len(ts))
	for _, t := range ts {
		out = append(out, t.Function.Name)
	}
	return out
}

// agentSystemLine is an agent's one system message (agents plan, step A), like botSystemLine: who it is, that this is
// a background task the user sees on a card, where it works, what is connected, the date. Every sentence is a fact
// (TestAgentSystemLineIsPure); the old rules prompts (the desktop prompt, SubSystem, SpecSystem) are gone.
func (a *App) agentSystemLine(ag *agents.Agent, now time.Time) string {
	s := a.agentSession(ag)
	names := a.agentToolNames(ag)
	var sb strings.Builder
	sb.WriteString(pureIdentity)
	if v := strings.TrimSpace(a.pureVoiceFor()); v != "" {
		sb.WriteString(" " + v)
	}
	sb.WriteString(" " + agentTaskLine + " " + pureDataFact)
	if f := agents.Facts(ag); f != "" {
		sb.WriteString(" " + f)
	}
	if ag.Session != "" {
		sb.WriteString(" " + browserTaskFacts(ag.Session)) // Unreleased: a browser task (pure_browsertask.go)
	}
	term := a.pureTermFor(s)
	if !toolNamed(names, pureShellName) {
		sb.WriteString(" The computer runs " + term.OS + ".") // run_shell's clause says it when it is there
	}
	sb.WriteString(" " + strings.Replace(pureToolsLine(term, names...), " in this chat: ", " for this task: ", 1))
	u := a.pureUserLine()
	if i := strings.Index(u, " "+brand.NAME+" greets"); i >= 0 {
		u = u[:i] // the name is a fact; how the chat greets with it isn't this task's
	}
	sb.WriteString(u)
	sb.WriteString(" Current date and time: " + now.Format("Monday, 2 January 2006, 15:04 MST (UTC-07:00)") + ".")
	return strings.TrimSpace(strings.ReplaceAll(sb.String(), "  ", " "))
}

// agentTaskLine says what a background task is, as facts.
const agentTaskLine = "This is a background task: " + brand.NAME + " works on it while the user does other things in the app. " +
	"The user sees each step, approval and question on the task's card in the chat. The last reply, the one with no tool call, is the task's report, and it goes back to the chat."

// agentSession is the agent's stand-in chat for the chat's runners (pureRun): its id, its own env (folder, shell,
// approvals on its card). Its history is empty: the brief is the user's hand-over of a whole task.
func (a *App) agentSession(ag *agents.Agent) *session {
	e := a.agentEnv(ag)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.agentSess == nil {
		a.agentSess = map[string]*session{}
	}
	if s := a.agentSess[ag.Handle]; s != nil && s.env == e {
		return s
	}
	s := &session{id: agentConv(ag.Handle), env: e, folder: e.Root, app: a}
	a.agentSess[ag.Handle] = s
	return s
}

// agentDeclines is the agent's "one no holds" (0.32.2) for its run.
func (a *App) agentDeclines(handle string) *declines {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.agentDec == nil {
		a.agentDec = map[string]*declines{}
	}
	d := a.agentDec[handle]
	if d == nil {
		d = &declines{}
		a.agentDec[handle] = d
	}
	return d
}

// dropAgentRun forgets an agent's env, stand-in chat and declines once it isn't running.
func (a *App) dropAgentRun(handle string) {
	a.mu.Lock()
	delete(a.envs, handle)
	delete(a.agentSess, handle)
	delete(a.agentDec, handle)
	a.mu.Unlock()
}

// agentCheck is the receipt and the claim check on an agent's result (pure_receipt.go): shown to the user on its
// card, never sent to a model.
func agentCheck(steps []agents.Step, result string) *agents.Check {
	if len(steps) == 0 && strings.TrimSpace(result) == "" {
		return nil
	}
	items := make([]receiptItem, 0, len(steps))
	for _, st := range steps {
		var c llm.ToolCall
		c.Function.Name, c.Function.Arguments = st.Name, st.Args
		items = append(items, receiptFor(c, st.Result, time.Duration(st.Ms)*time.Millisecond))
	}
	c := &agents.Check{Line: botReceiptLine(items), Unproven: unproven(result, items)}
	if len(items) > 0 {
		c.Items, _ = json.Marshal(items)
	}
	return c
}

// agentEnv is a sub-agent's own tool environment: its own shell (and working
// folder), the shared jobs, and an approval gate that shows on its card.
func (a *App) agentEnv(ag *agents.Agent) *tools.Env {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.envs == nil { // an App made without the agents setup (tests) has no map yet
		a.envs = map[string]*tools.Env{}
	}
	if e := a.envs[ag.Handle]; e != nil {
		e.Yolo = a.env.Yolo
		return e
	}
	root := ag.Folder
	if st, err := os.Stat(root); root == "" || err != nil || !st.IsDir() {
		root = a.prefs.Folder
	}
	h := ag.Handle
	e := &tools.Env{Info: &a.info, Root: root, Yolo: a.env.Yolo, Shell: tools.NewShell(a.info.Get().Shell, a.info.Get().ShellPath, root), Jobs: a.env.Jobs}
	e.Conv = func() string { return agentConv(h) }
	e.Confirm = func(title, detail string) bool { return a.agentGate(h, title, detail) }
	// Push B: a card a tool asks for during a run waits on that run, so Stop ends the wait and the card goes.
	e.ConfirmCtx = func(ctx context.Context, title, detail string) bool { return a.agentGateCtx(ctx, h, title, detail) }
	e.Status = func(s string) { a.agents.Status(h, s) }
	e.Phone = a.env.Phone
	e.Approve = func(title, detail string) bool { return a.confirm(title, detail) }
	e.Agent, e.Secrets = vaultAgentArgus, a.secretFiller() // 0.40.0: Argus's own helpers use Argus's secrets
	a.envs[h] = e
	return e
}

func (a *App) agentExec(ctx context.Context, ag *agents.Agent, name, args string) string {
	if name == "ask_user" {
		return a.agentQuestion(ctx, ag.Handle, args)
	}
	if agents.IsMainTool(name) || isPureAgentTool(name) {
		return "Not run: a background agent can't start, message or stop agents; the agent tools are the chat's."
	}
	names := a.agentToolNames(ag)
	if !toolNamed(names, name) {
		return "Not run: there is no tool called " + name + " for this task. The tools connected are " + strings.Join(names, ", ") + "."
	}
	if why := a.agentBlock(ag, name, args); why != "" {
		return why
	}
	// Every call through the chat's runner (agents plan, step A): the same argument handling, approvals on the
	// agent's card (withAsker), the same results, and Stop's guarantee (pureRunStoppable).
	h := ag.Handle
	s := a.agentSession(ag)
	if name == pureReqSecretName { // Unreleased: a sign-in form on the chat holds this task until it is filled in
		a.agents.SetWaiting(h, true, "Waiting for you to fill in a sign-in form")
		defer a.agents.SetWaiting(h, false, "Working on it")
	}
	// A browser task's browser calls work in its own tab (browser_tasktabs.go); so do any other agent's, in a tab named
	// after it, where the engine can address a tab that isn't in front. Where it can't, one agent at a time drives the
	// tab in front (browser_tabguard.go).
	bsess := agentBrowserSession(ag.Session, h)
	if pureBrowserNames[name] && ag.Session == "" {
		if ok, _ := browserTasksParallel(); !ok {
			if why := takeFrontLease(h, time.Now()); why != "" {
				return why
			}
			bsess = ""
		}
	}
	ctx = withBrowserTask(ctx, bsess)
	ctx = withAsker(ctx, func(c context.Context, title, detail string) bool { return a.agentGateCtx(c, h, title, detail) })
	ctx = context.WithValue(ctx, declinesKey{}, a.agentDeclines(h))
	c := llm.ToolCall{ID: "agent", Type: "function"}
	c.Function.Name, c.Function.Arguments = name, args
	res := a.pureRunStoppable(ctx, s, c)
	if (isPureWrite(name) || isPureDocWrite(name)) && ag.Iso == nil && !pureNotRun(res) {
		if full := a.writePath(s, args); full != "" {
			a.agents.AddClaim(h, full) // file claims (agents plan, step B)
		}
	}
	return res
}

// agentGateCtx is agentGate for a card asked during a run (the pure runner's asker, a tool's ConfirmCtx): Stop on
// the agent (ctx) ends the wait and the card folds.
//
// Argus_Loop.md Invariant 7 (Push B): Full access approves for the agent, except the floor. A floor card (the pure
// runner's pureFloor marks it withFloor; a legacy card floorWhy reads as a delete or a publish) always asks on the
// agent's card, says why, and nobody answering by floorWait is a no. Before, an agent in Full access approved
// git push, npm publish and rm -rf ~/stuff itself.
func (a *App) agentGateCtx(ctx context.Context, handle, title, detail string) bool {
	if a.approval() == "autopilot" {
		if why := Catastrophic(title, detail); why != "" {
			a.agents.Status(handle, "Blocked: "+why)
			return false
		}
		why := floorFrom(ctx)
		if why == "" {
			why = floorWhy(title, detail)
		}
		if why == "" {
			return true
		}
		return a.askAgentWithin(ctx, handle, title, detail, why, floorWait)
	}
	if why := floorFrom(ctx); why != "" { // a floor card in Ask or Auto (an Always allow rule skipped the first card)
		return a.askAgentWithin(ctx, handle, title, detail, why, floorWait)
	}
	return a.askAgentCtx(ctx, handle, title, detail)
}

// agentGate is a sub-agent's approval: Autopilot approves (catastrophic commands stay
// blocked, the floor asks) like the main chat's gate in modes.go; Auto asks on the agent's card. It is for a
// caller with no run to wait on; a tool in a run asks through ConfirmCtx (agentGateCtx), which Stop ends.
func (a *App) agentGate(handle, title, detail string) bool {
	return a.agentGateCtx(context.Background(), handle, title, detail)
}

// askAgentCtx is the approval card for a sub-agent: it shows on the agent's card and blocks only that agent, never
// the main chat. Stop on the agent (ctx) folds the card.
func (a *App) askAgentCtx(ctx context.Context, handle, title, detail string) bool {
	return a.askAgentWithin(ctx, handle, title, detail, "", 0)
}

// askAgentWithin is askAgentCtx for a floor card (floor = why the floor asks, shown on the card; "" = an ordinary
// card) with a limit (0 = none): unanswered by then it is a no, and confirm_expired folds the card.
func (a *App) askAgentWithin(ctx context.Context, handle, title, detail, floor string, limit time.Duration) bool {
	if pureConfirmHook != nil { // tests
		return pureConfirmHook(detail)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	id := newID()
	ch := make(chan int, 1)
	a.mu.Lock()
	a.pending[id] = ch
	a.mu.Unlock()
	defer func() { a.mu.Lock(); delete(a.pending, id); a.mu.Unlock() }()
	a.agents.SetWaiting(handle, true, "Waiting for your approval")
	defer a.agents.SetWaiting(handle, false, "Working on it")
	payload := map[string]any{"id": id, "title": title, "detail": detail, "agent": handle}
	if floor != "" {
		payload["why"], payload["floor"] = floorLine(floor), true
	}
	a.emit("confirm", payload)
	a.needsYou(a.agentConv(handle), "Agent "+handle+" needs your OK", cardLine(title, detail))
	if confirmShown != nil {
		confirmShown(id)
	}
	var expire <-chan time.Time
	if limit > 0 {
		t := time.NewTimer(limit)
		defer t.Stop()
		expire = t.C
	}
	select {
	case v := <-ch:
		return v > 0
	case <-expire:
		floorExpired(ctx)
		a.emit("confirm_expired", map[string]any{"id": id, "agent": handle})
		return false
	case <-ctx.Done():
		a.emit("confirm_gone", map[string]any{"id": id, "agent": handle})
		return false
	case <-appDone(a):
		return false
	}
}

// appDone is the app's Done channel (nil ctx in tests: never).
func appDone(a *App) <-chan struct{} {
	if a.ctx == nil {
		return nil
	}
	return a.ctx.Done()
}

// agentAway is the Autopilot hook: in Autopilot (modes.go) the user is away, so a
// sub-agent's question gets the same away-reply as the main agent's.
var agentAway = func(a *App) (string, bool) {
	if a.approval() == "autopilot" {
		return AutoReply, true
	}
	return "", false
}

// agentQuestion is ask_user for a sub-agent: a question, or a card of questions, on its card (internal/agents/ask.go).
func (a *App) agentQuestion(ctx context.Context, handle, raw string) string {
	k, err := agents.ParseAsk(raw)
	if err != nil {
		return "Error in ask_user: " + err.Error() + "."
	}
	if reply, ok := agentAway(a); ok {
		return reply
	}
	id := newID()
	ch := make(chan string, 1)
	a.mu.Lock()
	a.questions[id] = ch
	a.mu.Unlock()
	defer func() { a.mu.Lock(); delete(a.questions, id); a.mu.Unlock() }()
	a.agents.SetWaiting(handle, true, "Waiting for your answer")
	defer a.agents.SetWaiting(handle, false, "Working on it")
	ev := k.Event()
	ev["id"], ev["agent"] = id, handle
	a.emit("agent_question", ev)
	a.needsYou(a.agentConv(handle), "Agent "+handle+" has a question", k.Summary())
	select {
	case ans := <-ch:
		return k.FormatAnswer(ans)
	case <-ctx.Done():
		return "The agent was stopped before the user answered."
	case <-a.ctx.Done():
		return brand.NAME + " closed before the user answered."
	}
}

// ---------------- bound methods for the UI ----------------

// Agents lists background agents for a chat ("" = all chats).
func (a *App) Agents(conv string) []agents.View {
	a.waitReady()
	return a.agents.List(conv)
}

// AgentStop is the Stop button on an agent card.
func (a *App) AgentStop(handle string) string { return errText(a.agents.Cancel(handle)) }

// AgentResume restarts an interrupted (or stopped) agent.
func (a *App) AgentResume(handle string) string { return errText(a.agents.Resume(handle)) }

// AgentDiscard forgets an agent that isn't running.
func (a *App) AgentDiscard(handle string) string { return errText(a.agents.Discard(handle)) }

// SpecialistReview is the Apply / Discard button on a finished specialist's row: the
// same as the lead's apply_specialist, for when the user decides themselves.
func (a *App) SpecialistReview(handle, action string) string {
	if action == "apply" && a.workMode() == "plan" {
		return brand.NAME + " is in Plan mode: switch to Build to apply changes."
	}
	msg, err := a.agents.ApplySpecialist(handle, action)
	if err != nil {
		return err.Error()
	}
	a.emit("toast", map[string]string{"text": msg, "kind": "ok"})
	return ""
}

// AnswerAgent answers a sub-agent's or a bot's question: plain text, or a question card's answers as JSON
// ({"answers":[{"id","choice"|"text"}]}), which the asker formats for the model (agents.Ask.FormatAnswer).
func (a *App) AnswerAgent(id, text string) {
	a.mu.Lock()
	ch := a.questions[id]
	a.mu.Unlock()
	if ch != nil {
		select {
		case ch <- strings.TrimSpace(text):
		default:
		}
	}
}

// SetMaxAgents sets how many background agents run at once (1-6).
func (a *App) SetMaxAgents(n int) int {
	if n < 1 {
		n = 1
	}
	if n > agents.MaxCap {
		n = agents.MaxCap
	}
	a.setPrefs(func(pr *Prefs) { pr.MaxAgents = n })
	a.agents.SetCap(n)
	return n
}

// ---------------- the main turn queue ----------------

// turn runs one main-agent turn in chat s for an input from s's Mainline: a user
// message, a background agent's result, or a retry. The chat may be on screen or not:
// a turn keeps going when the user switches to another chat (sessions.go).
func (a *App) turn(s *session, in agents.Input) {
	a.mu.Lock()
	switch in.Kind {
	case "agent", "job": // a background agent's report, a finished job (job_result.go)
		s.hist = append(s.hist, llm.Message{Role: "user", Content: in.Text, From: in.Kind})
	case "retry":
		last := -1
		for i, m := range s.hist {
			if m.Role == "user" {
				last = i
			}
		}
		if last < 0 {
			a.mu.Unlock()
			return
		}
		s.hist = s.hist[:last+1]
	default:
		s.hist = append(s.hist, llm.Message{Role: "user", Content: in.Text, Attach: in.Attach})
	}
	base := a.ctx
	if base == nil {
		base = context.Background() // tests run turns without the app's lifecycle context
	}
	ctx, cancel := context.WithCancel(base)
	a.startSession(s, cancel)
	a.tagMemoryTurn(s)
	conv := s.id
	s.openSteer() // Unreleased (steer.go): messages sent from now on join this turn
	a.mu.Unlock()
	ctx = tools.WithNudge(ctx, a.nudgeFunc(s))
	// A panic outside run()'s own recover (bgTurn, the steer requeue) was swallowed by the Mainline with no log,
	// and endSession never ran: the chat showed "working" forever. Say so, log it and end the turn.
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "turn panic: %v\n%s", r, debug.Stack())
			if panicTap != nil {
				panicTap(r)
			}
			a.temit(s, "error", fmt.Sprint(brand.NAME+" hit an internal error: ", r))
			cancel()
			a.endSession(s)
		}
	}()
	defer func() {
		a.mu.Lock()
		unread := s.closeSteer()
		a.mu.Unlock()
		a.requeueSteer(s, unread) // what the turn never read starts the next one
	}()
	a.temit(s, "turn", map[string]any{"kind": in.Kind, "handle": in.Handle, "conv": conv})
	if a.bgTurn(ctx, s, in) { // v0.19.14: ack now, work in background (runs_app.go)
		return
	}
	a.run(ctx, s)
}

// appendToConv adds a message to a saved chat that isn't open.
func appendToConv(id string, m llm.Message) {
	convWriteMu.Lock()
	defer convWriteMu.Unlock()
	p := filepath.Join(convDir(), id+".json")
	b, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var c Conv
	if json.Unmarshal(b, &c) != nil {
		return
	}
	c.Messages = append(c.Messages, m)
	c.Updated = time.Now()
	out, err := json.Marshal(c)
	if err != nil {
		return
	}
	_ = writeFileAtomic(p, out, 0o600)
}

func isAgentResult(m llm.Message) bool {
	return m.Role == "user" && strings.HasPrefix(m.Content, agents.ResultPrefix)
}
