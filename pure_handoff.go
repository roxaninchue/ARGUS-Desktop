package main

// Unreleased (the owner, 6 Dec 2026): "If this stops Argus from answering the user then make it so an instance of
// Argus writes the code and is the one stuck in the editing loop/guard and main Argus gets told when it's done."
//
// In Argus Desktop the user is never locked out: a new message stops the running turn (App.SendWith). So the gate
// stays inline, where the model has the whole conversation. What a stop would lose is the lock itself: files written
// that never passed a check. When a new message stops a turn with red files, they go to a background verifier agent
// that starts with the same gate state, is held by the same gate until every file is green (agents.Runtime.Hold), and
// reports to the chat that started it through the agents' OnResult path. Background agents' own writes are gated too.

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// VerifierPrefix opens the handle of an agent the app started to finish a stopped turn's checks.
const VerifierPrefix = "verify"

var agentGates sync.Map // agent handle → *verifyGate

// pureHandoffOn turns the hand-off off (tests that stop turns on purpose).
var pureHandoffOn = true

// agentVerifyGate is a background agent's gate: its files, its folder, the app's model, its events on the agent card.
func (a *App) agentVerifyGate(ag *agents.Agent) *verifyGate {
	if g, ok := agentGates.Load(ag.Handle); ok {
		return g.(*verifyGate)
	}
	h := ag.Handle
	g := &verifyGate{a: a, request: ag.Task, files: map[string]*vfile{}, critOK: map[string]int{},
		env:  func() *tools.Env { return a.agentEnv(ag) },
		cfg:  func() *config.Config { return a.cfg },
		emit: func(ev string, d any) { a.emit("agent_"+ev, map[string]any{"handle": h, "data": d}) },
	}
	actual, _ := agentGates.LoadOrStore(h, g)
	return actual.(*verifyGate)
}

// agentAfter and agentHold are the agents.Runtime hooks (bgagents.go).
func (a *App) agentAfter(ag *agents.Agent, name, args, res string) string {
	res = agentLoopAfter(ag.Handle, name, res) // the loop's count of steps that moved nothing (pure_loop.go)
	if !pureVerifyOn {
		return res
	}
	var c llm.ToolCall // agents use the same tool names as the chat (file_write, file_edit, run_shell, run_code)
	c.Function.Name, c.Function.Arguments = name, args
	return a.agentVerifyGate(ag).after(context.Background(), c, res)
}

func (a *App) agentHold(ctx context.Context, ag *agents.Agent, reply string, canGo bool) string {
	if !pureVerifyOn || ag.Mode == "plan" {
		return ""
	}
	return a.agentVerifyGate(ag).block(ctx, canGo, reply)
}

func dropAgentGate(handle string) { agentGates.Delete(handle) }

// handoffVerify starts a verifier agent for the stopped turn's red files. It returns the handle ("" = nothing to do).
func (a *App) handoffVerify(s *session, vg *verifyGate) string {
	if !pureHandoffOn || !pureVerifyOn || vg == nil || a.agents == nil {
		return ""
	}
	vg.mu.Lock()
	red := vg.redLocked()
	var seeds []*vfile
	for _, f := range red {
		c := *f
		seeds = append(seeds, &c)
	}
	vg.mu.Unlock()
	if len(seeds) == 0 {
		return ""
	}
	a.mu.Lock()
	conv, folder := s.id, a.prefs.Folder
	if e := s.env; e != nil && e.Root != "" {
		folder = e.Root
	}
	a.mu.Unlock()
	task := verifierBrief(vg.request, seeds)
	spec := &agents.Agent{Handle: VerifierPrefix, Task: task, Conv: conv, Folder: folder}
	// Seed the gate before the agent's first step so it starts locked on these files.
	h, _, err := a.agents.DispatchAgentWith(spec, func(ag *agents.Agent) {
		g := a.agentVerifyGate(ag)
		g.mu.Lock()
		for _, f := range seeds {
			g.files[f.full] = f
			g.order = append(g.order, f.full)
		}
		g.mu.Unlock()
	})
	if err != nil {
		a.temit(s, "toast", map[string]string{"text": "Couldn't start a background check for the unverified files: " + err.Error(), "kind": "warn"})
		return ""
	}
	a.temit(s, "handoff", map[string]any{"handle": h, "files": vg.Summary()})
	return h
}

// verifierBrief is the verifier agent's task: what was asked, which files have no passing check and why.
func verifierBrief(request string, red []*vfile) string {
	var w strings.Builder
	w.WriteString("Finish the checks on files the main chat wrote before the user moved on. Don't change what the files are for; fix only what a check shows is wrong.\n\n")
	if request = strings.TrimSpace(request); request != "" {
		w.WriteString("What the user asked for:\n" + vgClip(request, 2000) + "\n\n")
	}
	w.WriteString("Files with no passing check yet:\n")
	for _, f := range red {
		fmt.Fprintf(&w, "- %s (%s): %s. Checks that fit: %s\n", f.shown, f.lang, f.why(), checksFor(f.lang))
	}
	w.WriteString("\nRun real checks (tests with known answers, not only a syntax check). You can't finish until each file has a passing check on its latest version. Report in at most 4 lines: what you ran, what you fixed, and whether everything is green.")
	return w.String()
}
