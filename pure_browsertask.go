package main

// Unreleased, browser tasks (the owner, 11 Dec 2026: "give sub agents with goals for browser tasks, the way a hosted assistant's
// handoff works"). Phase 1: one chat tool, browser_task {goal, start_url,
// session, context}, starts a background agent (bgagents.go) whose tools are the browser's, the saved logins and the
// web. Everything else is the background agents' own machinery: its steps, approvals (a click that buys, pays, sends
// or signs in asks on its card, browserRisk) and questions (ask_user, for a one-time code) show on its card; the
// chat steers it with agent message; its report comes back to the chat as a message, with the page the browser ended
// on (browserTaskEnd), so nothing polls.
//
//   - session names the browser work ("gitlab"; default: the start address's site). Sign-ins stay in the browser's
//     profile, and a later task with the same session in the same chat is told where the last one ended.
//   - Each session works in a tab of its own (browser_tasktabs.go): one task per session, and up to browserTaskCap
//     at once (4; 2 under 8 GB of memory; 1 on two cores). An engine that only drives the tab in front (WKWebView on
//     macOS) runs one at a time there. A task that can't start says why and names the ones running.
//   - A browser task gets browserTaskSteps steps: clicks and reads are small steps.

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

const (
	pureBrowserTaskName = "browser_task"
	browserTaskSteps    = 80
)

// pureBrowserTaskOn sends browser_task with the agent tools when the browser tools are sent.
var pureBrowserTaskOn = true

// browserTaskScope are a browser task's tools (ask_user is always added, agentTools).
var browserTaskScope = []string{pureBOpenName, pureBReadName, pureBClickName, pureBTypeName, pureBShotName, pureBAPIName, pureBCloseName,
	pureBMediaName, pureBSwipeName, pureBWatchName, pureBStepsName, pureReqSecretName, pureListSecretName, pureWebName, pureFetchName}

// pureBrowserTaskTool is the schema. It says what the tool does and returns.
func pureBrowserTaskTool() llm.Tool {
	return pureTool(pureBrowserTaskName, "Start a browser task: a background agent that works toward a goal in the built-in browser while this chat goes on. "+
		"It has the browser tools, the saved logins (list_secrets, request_secret) and web search; it signs in itself and asks the user on its own card for what it lacks, such as a one-time code. "+
		"Returns its handle at once; its report, with the page the browser ended on, comes back to this chat as a message when it finishes. agent message steers it. "+
		"Several browser tasks run at once, each in a browser tab of its own: when the work is the same steps for several sites, items or accounts, "+
		"or parts that don't wait on each other, start one browser_task per part in the same reply, each with its own session, rather than one task doing them in turn. "+
		"If there's no room for another, the result says so and names the ones running.",
		map[string]any{
			"goal":      str("What to get done, in plain words. The task doesn't see this chat, so the goal carries the names and details it needs."),
			"start_url": str("The page to start on (http or https). Optional."),
			"session":   str("A name for this browser work, such as gitlab. A later task with the same session carries on where this one ended. Default: the start page's site."),
			"context":   str("Anything else the task needs: what the user chose, limits, an address. Optional."),
			"profile":   str("Browser profile of the task's tab. Optional; " + pureBProfileDesc),
		}, "goal")
}

type browserTaskArgs struct {
	Goal     string `json:"goal"`
	Task     string `json:"task"`
	StartURL string `json:"start_url"`
	URL      string `json:"url"`
	Session  string `json:"session"`
	Context  string `json:"context"`
	Profile  string `json:"profile"`
}

// browserTaskStart answers browser_task: the agent is started (or queued), or why not.
func (a *App) browserTaskStart(s *session, raw string) string {
	var in browserTaskArgs
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &in); err != nil {
			return "Not started: the arguments weren't a JSON object (" + err.Error() + ")."
		}
	}
	goal := strings.TrimSpace(firstNonEmpty(in.Goal, in.Task))
	if goal == "" {
		return "Not started: the goal is empty."
	}
	start := strings.TrimSpace(firstNonEmpty(in.StartURL, in.URL))
	if start != "" {
		if !strings.Contains(start, "://") {
			start = "https://" + start
		}
		u, err := url.Parse(start)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return "Not started: " + start + " isn't an http or https address."
		}
		start = u.String()
	}
	// Browser profiles (browser_profiles.go): the session's tab opens in the profile asked for. Nothing asked keeps
	// whatever the session had; default puts it back in the shared profile.
	preq, perr := parseProfileArg(in.Profile)
	if perr != nil {
		return "Not started: profile: " + perr.Error() + "."
	}
	if preq.Kind != profUnset {
		if ok, why := profilesSupported(activeNativeBrowser()); !ok && preq.Key != profMain {
			return "Not started: profile " + profileLabel(preq.Key) + " can't be used: " + why + "."
		}
	}
	// The same task twice (a repeated call, or two identical calls in one reply) starts it once (browser_tabguard.go).
	dispatchMu.Lock()
	defer dispatchMu.Unlock()
	for _, v := range a.agents.List(s.id) {
		if v.Session == "" || !agents.Active(v.Status) {
			continue
		}
		if first, _, _ := strings.Cut(v.Task, "\n"); sameWork(first, "Goal: "+goal) && browserTaskStartOf(v.Task) == start {
			return fmt.Sprintf("Not started again: browser task %q (session %q) is already working on this goal. Its report comes back to this chat as a message; agent message sends it more to do.", v.Handle, v.Session)
		}
	}
	sess := browserSessionName(in.Session, start, goal)
	if strings.TrimSpace(in.Session) == "" {
		// The same workflow several times on one site (2026-12-12: "multiple of the same workflow"): a
		// session named by default after the site gets its own tab as gitlab-2, gitlab-3 … while gitlab works.
		sess = a.freeBrowserSession(sess)
	}
	if why := a.browserTaskRoom(sess); why != "" {
		return why
	}
	setSessionStart(sess, start)
	setBrowserSessionBusy(a.browserSessionBusy)
	var b strings.Builder
	b.WriteString("Goal: " + goal)
	if start != "" {
		b.WriteString("\nStart page: " + start)
	}
	if c := strings.TrimSpace(in.Context); c != "" {
		b.WriteString("\nContext: " + c)
	}
	if prev := a.lastBrowserTask(s.id, sess); prev != nil {
		b.WriteString(fmt.Sprintf("\nEarlier in this session, browser task %q %s.", prev.Handle, prev.Status))
		if r := strings.TrimSpace(firstNonEmpty(prev.Result, prev.Error)); r != "" {
			b.WriteString(" Its report: " + clipShortCU(strings.Join(strings.Fields(r), " "), 600))
		}
	}
	spec := &agents.Agent{Handle: a.agentHandleFor("browser "+sess, false), Task: b.String(), Scope: append([]string(nil), browserTaskScope...),
		Conv: s.id, Folder: a.chatFolder(s), Session: sess, MaxSteps: browserTaskSteps}
	if a.workMode() == "plan" {
		spec.Mode = "plan"
	}
	if preq.Kind != profUnset {
		setSessionProfile(sess, preq.Key, false)
		if preq.Kind == profNamed {
			profileTouch(preq.Key) // a throwaway profile is marked live when its tab opens (taskTab.bind)
		}
	}
	h, state, err := a.agents.DispatchAgent(spec)
	if err != nil {
		return "Not started: " + err.Error() + "."
	}
	profNote := ""
	if preq.Kind != profUnset {
		profNote = " Its tab is in browser profile " + profileLabel(preq.Key) + "."
		if preq.New {
			profNote += " That profile is deleted when its last tab closes."
		}
	}
	if state == "queued" {
		v, _ := a.agents.Get(h)
		return fmt.Sprintf("Queued browser task %q (session %q): %d agents run at once and it is number %d in the queue. Its report comes back to this chat as a message.", h, sess, a.agents.Cap(), max(v.Queue, 1)) + profNote
	}
	return fmt.Sprintf("Started browser task %q (session %q). Its steps, approvals and questions show on its card; its report comes back to this chat as a message when it finishes.", h, sess) + profNote
}

// browserTaskStartOf is the start page a browser task's brief names ("" = none).
func browserTaskStartOf(task string) string {
	for _, l := range strings.Split(task, "\n") {
		if u, ok := strings.CutPrefix(l, "Start page: "); ok {
			return strings.TrimSpace(u)
		}
	}
	return ""
}

// browserTaskRoom says why another browser task can't start now ("" = it can): one task per session (a session
// is one tab), and at most browserTaskCap at once; on an engine that only drives the tab in front, one at a time.
func (a *App) browserTaskRoom(sess string) string {
	var running []agents.View
	for _, v := range a.agents.List("") {
		if v.Session != "" && agents.Active(v.Status) {
			if v.Session == sess {
				return fmt.Sprintf("Not started: browser task %q is already working in session %q. agent message sends it more to do, or give this task another session.", v.Handle, sess)
			}
			running = append(running, v)
		}
	}
	if len(running) == 0 {
		return ""
	}
	if ok, engine := browserTasksParallel(); !ok {
		return fmt.Sprintf("Not started: browser task %q (session %q) is using the browser, and %s runs one browser task at a time (in the tab in front). Its report comes back to its chat when it finishes; start this one then.", running[0].Handle, running[0].Session, firstNonEmpty(engine, "this browser"))
	}
	if n := browserTaskCap(); len(running) >= n {
		var names []string
		for _, v := range running {
			names = append(names, fmt.Sprintf("%q", v.Handle))
		}
		return fmt.Sprintf("Not started: %d browser tasks run at once on this computer and %d are running (%s). Start this one when one reports back.", n, len(running), strings.Join(names, ", "))
	}
	return ""
}

// browserSessionBusy says whether a browser task is running in session sess.
func (a *App) browserSessionBusy(sess string) bool {
	for _, v := range a.agents.List("") {
		if v.Session == sess && agents.Active(v.Status) {
			return true
		}
	}
	return false
}

// freeBrowserSession is sess, or sess-2, sess-3 … the first one no running browser task works in.
func (a *App) freeBrowserSession(sess string) string {
	busy := map[string]bool{}
	for _, v := range a.agents.List("") {
		if v.Session != "" && agents.Active(v.Status) {
			busy[v.Session] = true
		}
	}
	if !busy[sess] {
		return sess
	}
	base := sess
	if len(base) > 28 { // names are ASCII (agents.CleanHandle); room for "-NN" within the 32 a session keeps
		base = strings.TrimRight(base[:28], "-")
	}
	for i := 2; ; i++ {
		if n := fmt.Sprintf("%s-%d", base, i); !busy[n] {
			return n
		}
	}
}

// browserSessionName is the session's name: the one given, else the start page's site, else the goal's first word.
func browserSessionName(given, start, goal string) string {
	n := given
	if strings.TrimSpace(n) == "" && start != "" {
		host := strings.TrimPrefix(pageHost(start), "www.")
		if parts := strings.Split(host, "."); len(parts) >= 2 {
			n = parts[len(parts)-2]
		} else {
			n = host
		}
	}
	if strings.TrimSpace(n) == "" {
		n = "browser"
		if f := strings.Fields(agents.CleanHandle(goal)); len(f) > 0 {
			n = strings.Split(f[0], "-")[0]
		}
	}
	n = agents.CleanHandle(strings.ToLower(n))
	if n == "" {
		n = "browser"
	}
	return clipShortCU(n, 32)
}

// lastBrowserTask is this chat's latest finished browser task in session sess (nil = none).
func (a *App) lastBrowserTask(conv, sess string) *agents.View {
	var last *agents.View
	for _, v := range a.agents.List(conv) {
		if v.Session != sess || agents.Active(v.Status) {
			continue
		}
		if last == nil || v.Ended > last.Ended {
			vv := v
			last = &vv
		}
	}
	return last
}

// browserTaskFacts is the line a browser task's system message adds: facts about where it works and what is there.
func browserTaskFacts(sess string) string {
	return "This task works in the built-in browser, session " + fmt.Sprintf("%q", sess) + "; the user can watch it in Browser and take over. " +
		"Sign-ins made in the browser stay in it. Saved logins are listed by list_secrets and typed with {{secret:<id>.<field>}} in browser_type; " +
		"request_secret with from_page true shows the user a form with the fields the browser's page asks for, and add_to adds the fields a saved login lacks. " +
		"ask_user puts a question on the task's card, and the user's answer comes back, such as a code sent to their email or phone. " +
		"A click or Enter that buys, pays, sends, posts or signs in asks the user on the task's card first."
}

// browserTaskEnd is the fact added to a browser task's report: the page the browser ended on.
func browserTaskEnd(v agents.View) string {
	if v.Session == "" {
		return ""
	}
	own, _ := browserTasksParallel()
	u := hostBrowserURL()
	if own {
		u = taskTabURL(v.Session) // its own tab, not whatever the user has in front
	}
	if u == "" {
		return ""
	}
	line := "\nBrowser session " + fmt.Sprintf("%q", v.Session) + " ended on " + u
	if !own && pureBrowserHook == nil && activeNativeBrowser() == nil {
		if t := strings.TrimSpace(hostBrowser.view().Title); t != "" {
			line += " (" + clipShortCU(t, 80) + ")"
		}
	}
	return line + "."
}
