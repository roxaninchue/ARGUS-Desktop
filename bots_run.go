package main

// Bot runs (0.25.0). A bot is no longer a chat window on a model: each message starts a real
// tool loop with the bot's own kits (bots_kits.go), in the bot's own place (its Linux computer or
// its workspace folder), with the same approvals as the main chat, shown in the bot's thread.
//
// One run per bot at a time. A message that arrives while the bot works waits its turn (the
// thread shows it as queued), whether it came from you or from Argus (the lead, bots_team.go).
// Stop ends the run and drops what was waiting.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/cloudai"
	"github.com/lacksonkapapahue/argus-desktop/internal/hidecmd"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/mind"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// BotStep is one tool call in a bot's reply, kept with the reply.
type BotStep struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Plain  string `json:"plain"`
	Args   string `json:"args,omitempty"`
	Result string `json:"result,omitempty"`
	Bad    bool   `json:"bad,omitempty"`
	Done   bool   `json:"done,omitempty"`
	At     int64  `json:"at"`
}

// botJob is one message for a bot to work on.
type botJob struct {
	Text string
	From string // "user" | "lead"
	Conv string // lead jobs: the main chat the result goes back to
	At   int64  // when it was filed (finds its message in the thread)
	// Done gets the reply when another bot asked (ask_teammate waits on it); nil otherwise.
	Done chan string
	// FromName: the asking bot's name, for the thread ("Task from Nova"); a routine's schedule.
	FromName string
	Files    []string // 0.25.1: files handed over with it
}

var (
	botQueue = map[string][]botJob{} // guarded by botMu
	botNeeds = map[string]string{}   // bot id -> "Waiting for your OK" (guarded by botMu)
	// botJobsShared: commands a bot starts in the background on this computer.
	botJobsShared = &tools.Jobs{}
	botInstMu     sync.Mutex         // one Linux computer set-up at a time
	botGen        = map[string]int{} // bumps per run loop, so a stopped loop never ends a newer one (botMu)
)

func botResolve(b *Bot) {
	b.WorkPlace = botPlace(*b)
	b.Tools = botToolNames(*b)
	b.Try = botStarterTry(b.Label)
	botMu.Lock()
	b.Needs = botNeeds[b.ID]
	botMu.Unlock()
}

func botMaxSteps(effort string) int {
	switch effort {
	case "low":
		return 12
	case "high":
		return 40
	case "xhigh":
		return 60
	}
	return 24
}

func botFind(id string) (Bot, []Bot, bool) {
	st := loadBotsStore()
	for _, b := range st.Bots {
		if b.ID == id {
			return b, st.Bots, true
		}
	}
	return Bot{}, st.Bots, false
}

// botUpdate changes one saved bot under the lock.
func botUpdate(id string, fn func(*Bot)) {
	botMu.Lock()
	defer botMu.Unlock()
	st := loadBotsStore()
	for i := range st.Bots {
		if st.Bots[i].ID == id {
			fn(&st.Bots[i])
			_ = saveBotsStore(st)
			return
		}
	}
}

func (a *App) botCtx() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

// BotSend posts your message into a bot's thread. The bot starts on it now, or after the run in
// progress ("queued").
func (a *App) BotSend(id, text string) string {
	text = strings.TrimSpace(text)
	if text == "" || id == "" || id == botManagerID {
		return "invalid"
	}
	if _, _, ok := botFind(id); !ok {
		return "not_found"
	}
	return a.botEnqueue(id, botJob{Text: text, From: "user"})
}

// botEnqueue files the message in the thread and starts the bot when it's free.
func (a *App) botEnqueue(id string, job botJob) string {
	job.At = time.Now().UnixMilli()
	// Asking again is permission again (custop.go), for this bot's computer only.
	for _, in := range a.termOwnedBy(id) {
		cuHaltClearInstance(in)
	}
	botMu.Lock()
	_, busy := botRuns[id]
	hist := loadBotThread(id)
	hist = append(hist, BotMsg{Role: "user", Content: job.Text, At: job.At, From: job.From, FromName: job.FromName, Queued: busy, Files: job.Files})
	_ = saveBotThread(id, hist)
	if busy {
		botQueue[id] = append(botQueue[id], job)
		n := len(botQueue[id])
		botMu.Unlock()
		a.botEmit("bot_queued", map[string]any{"id": id, "n": n})
		return "queued"
	}
	ctx, cancel := context.WithCancel(cloudai.WithTurn(a.botCtx(), cloudai.NewTurn()))
	botRuns[id] = cancel
	botGen[id]++
	gen := botGen[id]
	botMu.Unlock()
	go a.botLoop(ctx, id, gen, job)
	return "ok"
}

// botLoop runs job, then whatever queued up behind it.
func (a *App) botLoop(ctx context.Context, id string, gen int, job botJob) {
	for {
		a.botRunJob(ctx, id, job)
		botMu.Lock()
		if botGen[id] != gen { // stopped, and a newer run took over
			botMu.Unlock()
			return
		}
		q := botQueue[id]
		if ctx.Err() != nil || len(q) == 0 {
			if cur, ok := botRuns[id]; ok {
				cur()
				delete(botRuns, id)
			}
			delete(botQueue, id)
			delete(botNeeds, id)
			botMu.Unlock()
			botDropQueued(id)
			a.clearBotComputerActive(id)
			a.botEmit("bot_idle", map[string]any{"id": id})
			return
		}
		job, botQueue[id] = q[0], q[1:]
		botMu.Unlock()
	}
}

// BotStop ends a bot's run and drops anything queued for it. 0.25.2: and the work it left running
// (its servers and other background jobs), so Stop means stop.
func (a *App) BotStop(id string) {
	if n := a.botJobs().StopOwned("bot:" + id); n > 0 {
		defer a.botEmitJobs(id)
	}
	botMu.Lock()
	if cancel, ok := botRuns[id]; ok {
		cancel()
		delete(botRuns, id)
	}
	delete(botQueue, id)
	delete(botNeeds, id)
	botMu.Unlock()
	botDropQueued(id)
}

// botJobs is where bots' background jobs live: Argus's own list when the app is up (so they show
// with its background tasks), else a list of their own (tests).
func (a *App) botJobs() *tools.Jobs {
	if a.env != nil && a.env.Jobs != nil {
		return a.env.Jobs
	}
	return botJobsShared
}

// BotJobs lists what a bot left running (servers, watchers), newest first, with the address each serves.
func (a *App) BotJobs(id string) []tools.JobInfo {
	js := a.botJobs().Owned("bot:" + id)
	out := make([]tools.JobInfo, 0, len(js))
	for i := len(js) - 1; i >= 0; i-- {
		if js[i].Running || time.Since(time.UnixMilli(js[i].Started)) < 10*time.Minute {
			out = append(out, js[i])
		}
	}
	return out
}

// BotJobStop ends one of a bot's jobs from its thread.
func (a *App) BotJobStop(id string, job int) bool {
	ok := a.botJobs().Stop(job, "bot:"+id)
	a.botEmitJobs(id)
	return ok
}

func (a *App) botEmitJobs(id string) {
	a.botEmit("bot_jobs", map[string]any{"id": id, "jobs": a.BotJobs(id)})
}

// botDropQueued: Stop drops what was waiting; its messages leave the thread too.
func botDropQueued(id string) {
	hist := loadBotThread(id)
	keep := hist[:0]
	dropped := false
	for _, m := range hist {
		if m.Queued {
			dropped = true
			continue
		}
		keep = append(keep, m)
	}
	if dropped {
		_ = saveBotThread(id, keep)
	}
}

// BotFresh clears a bot's conversation thread while preserving its SOUL, settings and computer.
func (a *App) BotFresh(id string) string {
	a.BotStop(id)
	_ = saveBotThread(id, []BotMsg{})
	return "ok"
}

// botRunJob is one bot reply: the tool loop, streamed to the thread, saved at the end.
func (a *App) botRunJob(ctx context.Context, id string, job botJob) {
	bot, team, ok := botFind(id)
	if !ok {
		return
	}
	botResolve(&bot)
	botPromote(id, job)
	a.botEmit("bot_start", map[string]any{"id": id, "from": job.From})
	started := time.Now()

	reply, steps, route, err := a.botRun(ctx, bot, team)
	stopped := ctx.Err() != nil
	reply = strings.TrimSpace(reply)
	if err != nil && !stopped {
		a.botEmit("bot_error", map[string]any{"id": id, "error": llm.Plain(err)})
		if reply == "" {
			reply = "I couldn't finish: " + llm.Plain(err)
		}
	}
	if stopped && reply == "" && len(steps) > 0 {
		reply = "Stopped."
	}
	if reply != "" || len(steps) > 0 {
		cur := loadBotThread(id)
		cur = append(cur, BotMsg{Role: "assistant", Content: reply, At: time.Now().UnixMilli(), Route: route, Steps: steps, Seconds: time.Since(started).Seconds()})
		_ = saveBotThread(id, cur)
	}
	a.botEmit("bot_done", map[string]any{"id": id, "text": reply, "route": route, "stopped": stopped})
	if job.Done != nil {
		switch {
		case stopped:
			reply = "Stopped before finishing. " + reply
		case err != nil:
			reply = "Couldn't finish: " + llm.Plain(err) + ". " + reply
		}
		select {
		case job.Done <- strings.TrimSpace(reply):
		default:
		}
	}
	if job.From == "lead" {
		a.botReportToLead(bot, job, reply, err, stopped, len(steps), time.Since(started))
	}
	a.botAfterRun(bot, job, reply, stopped, time.Since(started))
}

// botPromote: a queued message moves to the end of the thread when its turn comes, so the bot
// reads it after the reply it waited behind.
func botPromote(id string, job botJob) {
	hist := loadBotThread(id)
	for i, m := range hist {
		if m.Queued && m.At == job.At && m.Content == job.Text {
			m.Queued = false
			hist = append(append(hist[:i:i], hist[i+1:]...), m)
			_ = saveBotThread(id, hist)
			return
		}
	}
}

// botSystemPrompt is the bot's whole brief: who it is, what it may use and where it works.
func (a *App) botSystemPrompt(b Bot, soul string, team []Bot) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "You are %s", b.Name)
	if b.Label != "" {
		fmt.Fprintf(&sb, ", the user's %s bot", b.Label)
	}
	fmt.Fprintf(&sb, " on their %s team inside %s Desktop. %s is the team lead.\n", brand.NAME, brand.NAME, brand.NAME)
	if b.Portfolio != "" {
		fmt.Fprintf(&sb, "You own: %s\n", b.Portfolio)
	}
	if b.Mode == "teammate" {
		sb.WriteString("Mode: Teammate. Take work end to end, and report like a colleague: what you did, the result, what's left.\n")
	} else {
		sb.WriteString("Mode: Personal. Focus on the user's request; short, direct answers.\n")
	}
	for _, other := range team {
		if other.ID == b.ReportsTo && other.ID != botManagerID {
			fmt.Fprintf(&sb, "You report to %s (%s).\n", other.Name, other.Label)
		}
	}
	if reps := botReports(b.ID); len(reps) > 0 {
		var names []string
		for _, r := range reps {
			names = append(names, r.Name+" ("+r.Label+")")
		}
		fmt.Fprintf(&sb, "You lead: %s. Hand them pieces that fit their job with ask_teammate, then put their reports together.\n", strings.Join(names, ", "))
	}
	if soul = strings.TrimSpace(soul); soul != "" {
		sb.WriteString("\nYour instructions (SOUL):\n" + soul + "\n")
	}

	sb.WriteString("\nYOUR TOOLS\n")
	names := botToolNames(b)
	if len(names) == 0 {
		sb.WriteString("You have no tools: you answer from what you know and say so when something needs checking.\n")
	} else {
		fmt.Fprintf(&sb, "You may use only these tools: %s. You can't use anything else (no other apps, no other agents). When a task needs something you don't have, do the part you can and say which skill is missing, so the user can add it in your settings or ask %s.\n", strings.Join(names, ", "), brand.NAME)
		for _, id := range b.Kits {
			if k := botKitByID(id); k != nil && !(k.NeedsSandbox && botPlace(b) != "sandbox") {
				sb.WriteString("- " + k.Prompt + "\n")
			}
		}
	}
	switch botPlace(b) {
	case "sandbox":
		distro := b.Distro
		if distro == "" {
			distro = "alpine"
		}
		fmt.Fprintf(&sb, "\nWHERE YOU WORK\nYou have your own isolated Linux computer (%s), separate from the user's computer. Commands and files act inside it (home /root), so you can install and try things freely. Nothing you do there reaches the user's computer; to hand something over, put it in your reply (paste the text, or name the file path in your computer). Your computer's instance_id is filled in for you.\n", distro)
	default:
		if botWantsComputer(b.Kits) {
			fmt.Fprintf(&sb, "\nWHERE YOU WORK\nOn the user's computer, in your workspace folder %s. Keep your files there. Anything outside it, or risky, asks the user first.\n", botFolder(b))
		}
	}
	if botCanUseFiles(b) {
		sb.WriteString("Files the user hands you land in inbox/ in your workspace (/root/inbox on your own computer); their message names each path.\n")
	}
	// 0.25.1: Memory is the user's one memory, shared with Argus. A bot with it starts knowing the basics.
	for _, k := range b.Kits {
		if k == "memory" {
			if d := mindDB(); d != nil {
				if blk := strings.TrimSpace(mind.Block(d.Core(coreChars/2), d.Index(indexPerKind))); blk != "" {
					sb.WriteString("\nWHAT YOU KNOW ABOUT THE USER (their memory, shared with " + brand.NAME + "; search it for more)\n" + blk + "\n")
				}
			}
		}
	}
	sb.WriteString(botSecretsBlock(b))
	sb.WriteString("\nWORKING STYLE\n- Do the task with your tools; never pretend you ran something you didn't.\n" + tools.VerifyRule + "- Several independent reads can go in one reply.\n- If you truly can't continue without the user, use ask_user (one clear question).\n- End with a short report: what you did, the result (paths, links, numbers), anything for the user to decide.\n")
	switch b.Effort {
	case "low":
		sb.WriteString("- Keep it brief and quick.\n")
	case "high", "xhigh":
		sb.WriteString("- Be thorough where it matters: get the details right and check the result before you report.\n")
	}
	return sb.String()
}

// botTools is the bot's tool schema list: its kits, plus ask_user.
func botTools(b Bot) []llm.Tool {
	want := map[string]bool{}
	for _, n := range botToolNames(b) {
		want[n] = true
	}
	var out []llm.Tool
	for _, t := range tools.All() {
		if want[t.Function.Name] {
			out = append(out, botNarrowSchema(b, t))
		}
	}
	out = append(out, agents.AskTool())
	out = append(out, botSecretTool()) // 0.40.0
	if reps := botReports(b.ID); len(reps) > 0 {
		var names []string
		for _, r := range reps {
			names = append(names, r.Name+" ("+r.Label+")")
		}
		out = append(out, teamTool("ask_teammate", "Hand one piece of your task to a bot that reports to you, and wait for its report (it works in its own thread with its own tools). Your team: "+strings.Join(names, ", ")+". Use it for a piece that fits their job; the brief must stand alone.",
			map[string]any{"bot": tstr("Their name."), "task": tstr("A self-contained brief and what to report.")}, "bot", "task"))
	}
	return out
}

// botReports are the bots that report to id.
func botReports(id string) []Bot {
	var out []Bot
	for _, b := range loadBotsStore().Bots {
		if b.ReportsTo == id && b.ID != id && b.ID != botManagerID {
			out = append(out, b)
		}
	}
	return out
}

// botAskTeammate runs ask_teammate: the teammate works on it in its own thread; we wait for its report.
func (a *App) botAskTeammate(ctx context.Context, from Bot, raw string) string {
	var in struct{ Bot, Task string }
	_ = json.Unmarshal([]byte(raw), &in)
	var to *Bot
	for _, r := range botReports(from.ID) {
		if strings.EqualFold(r.Name, strings.TrimSpace(in.Bot)) || strings.EqualFold(r.ID, strings.TrimSpace(in.Bot)) {
			r := r
			to = &r
		}
	}
	if to == nil {
		return fmt.Sprintf("Error in ask_teammate: %q doesn't report to you.", in.Bot)
	}
	if strings.TrimSpace(in.Task) == "" {
		return "Error in ask_teammate: the task brief is empty."
	}
	done := make(chan string, 1)
	a.botEmit("bot_status", map[string]any{"id": from.ID, "line": "Waiting for " + to.Name})
	a.botEnqueue(to.ID, botJob{Text: strings.TrimSpace(in.Task), From: "bot:" + from.ID, FromName: from.Name, Done: done})
	select {
	case rep := <-done:
		return to.Name + " reported:\n" + rep
	case <-ctx.Done():
		a.BotStop(to.ID)
		return "Stopped before " + to.Name + " finished."
	}
}

// botNarrowSchema hides instance_id from the desktop tools: the bot's own computer is filled in.
func botNarrowSchema(b Bot, t llm.Tool) llm.Tool {
	switch t.Function.Name {
	case "distro_browser", "distro_desktop", "terminal_env":
	default:
		return t
	}
	params, _ := t.Function.Parameters["properties"].(map[string]any)
	np := map[string]any{}
	for k, v := range params {
		if k == "instance_id" || (t.Function.Name == "terminal_env" && (k == "distro" || k == "name")) {
			continue
		}
		np[k] = v
	}
	var req []string
	if r, ok := t.Function.Parameters["required"].([]string); ok {
		for _, k := range r {
			if k != "instance_id" {
				req = append(req, k)
			}
		}
	}
	if req == nil {
		req = []string{}
	}
	if t.Function.Name == "terminal_env" {
		np["action"] = map[string]any{"type": "string", "description": "run (a command in your computer), list, checkpoint (save its files), rollback (checkpoint_id), wake, idle"}
		req = []string{"action"}
		t.Function.Description = "Your own Linux computer: run a command in it, list it, save a checkpoint of its files or roll back to one."
	}
	nt := t
	nt.Function.Parameters = map[string]any{"type": "object", "properties": np, "required": req}
	return nt
}

// botRun is the tool loop. It returns the final words, the steps taken and the model's route.
func (a *App) botRun(ctx context.Context, b Bot, team []Bot) (string, []BotStep, string, error) {
	hist := loadBotThread(b.ID)
	msgs := []llm.Message{{Role: "system", Content: a.botSystemPrompt(b, loadBotSoul(b.ID), team)}}
	start := 0
	if len(hist) > 24 {
		start = len(hist) - 24
	}
	for _, m := range hist[start:] {
		if m.Queued {
			continue
		}
		c := m.Content
		if m.Role == "user" && m.From == "lead" {
			c = "[Task from " + brand.NAME + ", the team lead] " + c
		}
		if m.Role == "user" && m.From == "routine" { // 0.25.1: the user isn't waiting on it; report what's new
			c = "[Your routine (" + strings.ToLower(m.FromName) + "), running on its own. Do it and report briefly what you found or what changed since last time.] " + c
		}
		if m.Role == "user" && strings.HasPrefix(m.From, "bot:") {
			c = "[Task from your teammate " + m.FromName + "] " + c
		}
		if m.Role == "assistant" && len(m.Steps) > 0 {
			c = strings.TrimSpace(c + "\n\n(" + botStepsLine(m.Steps) + ")")
		}
		if strings.TrimSpace(c) == "" {
			continue
		}
		msgs = append(msgs, llm.Message{Role: m.Role, Content: c})
	}
	ts := botTools(b)
	known := make([]string, 0, len(ts))
	allowed := map[string]bool{}
	for _, t := range ts {
		known = append(known, t.Function.Name)
		allowed[t.Function.Name] = true
	}
	var tsArg []llm.Tool
	if len(ts) > 0 {
		tsArg = ts
	}
	box := &botBox{a: a, bot: b}
	proof, verifies := &tools.Proof{}, 0 // 0.25.3: a bot never reports untested changes as done
	var steps []BotStep
	route := ""
	max := botMaxSteps(b.Effort)
	for step := 0; step < max; step++ {
		if ctx.Err() != nil {
			return "", steps, route, ctx.Err()
		}
		if c := a.cfg; c != nil && c.DailyCap > 0 && llm.TodayCost() >= c.DailyCap {
			return fmt.Sprintf("Stopped: today's spend cap ($%.2f) is reached.", c.DailyCap), steps, route, nil
		}
		var text strings.Builder
		r, err := completeTurn(ctx, a.cfg, msgs, tsArg, llm.Opts{
			OnText: func(chunk string) {
				text.WriteString(chunk)
				a.botEmit("bot_delta", map[string]any{"id": b.ID, "chunk": chunk})
			},
			PlainFallback: true,
		})
		if err != nil {
			return text.String(), steps, route, err
		}
		if r.Route != "" {
			route = r.Route
		}
		words := strings.TrimSpace(text.String())
		if words == "" {
			words = strings.TrimSpace(r.Text)
			if words != "" {
				a.botEmit("bot_delta", map[string]any{"id": b.ID, "chunk": words})
			}
		}
		n := llm.NormalizeCalls(r.ToolCalls, known)
		if len(n.Calls) == 0 {
			if len(n.Dropped) > 0 && step < max-1 {
				msgs = append(msgs, llm.Message{Role: "assistant", Content: words}, llm.Message{Role: "user", Content: brand.NAME + " couldn't run " + strings.Join(n.Dropped, "; ") + ". Call the tool again with its exact name and a complete JSON object."})
				continue
			}
			if proof.Untested() && verifies < 2 && step < max-2 && ctx.Err() == nil {
				verifies++
				if words != "" {
					steps = append(steps, BotStep{ID: fmt.Sprintf("w%d", step), Name: "_words", Plain: words, Done: true, At: time.Now().UnixMilli()})
				}
				msgs = append(msgs, llm.Message{Role: "assistant", Content: words}, llm.Message{Role: "user", Content: "[" + brand.NAME + "] " + proof.VerifyNote()})
				a.botEmit("bot_status", map[string]any{"id": b.ID, "line": "Testing it before saying it's done"})
				continue
			}
			if proof.Untested() && words != "" {
				words += tools.UntestedLine
			}
			return botJoinWords(steps, words), steps, route, nil
		}
		if words != "" {
			steps = append(steps, BotStep{ID: fmt.Sprintf("w%d", step), Name: "_words", Plain: words, Done: true, At: time.Now().UnixMilli()})
		}
		msgs = append(msgs, llm.Message{Role: "assistant", Content: words, ToolCalls: n.Calls})
		for _, tc := range n.Calls {
			if ctx.Err() != nil {
				return "", steps, route, ctx.Err()
			}
			s := BotStep{ID: tc.ID, Name: tc.Function.Name, Args: tc.Function.Arguments, Plain: friendlyTool(tc.Function.Name, tc.Function.Arguments), At: time.Now().UnixMilli()}
			a.botEmit("bot_step", map[string]any{"id": b.ID, "step": s})
			res := a.botExec(ctx, box, allowed, tc.Function.Name, tc.Function.Arguments)
			s.Result, s.Done, s.Bad = clipStr(res, 1500), true, toolFailed(res)
			proof.Note(tc.Function.Name, tc.Function.Arguments, res)
			a.botEmit("bot_step", map[string]any{"id": b.ID, "step": s})
			steps = append(steps, s)
			msgs = append(msgs, llm.Message{Role: "tool", ToolCallID: tc.ID, Name: tc.Function.Name, Content: res})
		}
		msgs = foldDeskResults(msgs)
	}
	return botJoinWords(steps, fmt.Sprintf("I stopped after %d steps without finishing. Say \"continue\" and I'll pick it up.", max)), steps, route, nil
}

// botJoinWords: the final reply. Words said between steps live on the steps; the reply is the last words.
func botJoinWords(_ []BotStep, final string) string { return strings.TrimSpace(final) }

func botStepsLine(steps []BotStep) string {
	var names []string
	for _, s := range steps {
		if s.Name == "_words" {
			continue
		}
		names = append(names, s.Plain)
		if len(names) == 8 {
			break
		}
	}
	if len(names) == 0 {
		return "no tools used"
	}
	return "steps taken: " + strings.Join(names, "; ")
}

// botBox is one run's working place: the tool env, and the bot's Linux computer once it's needed.
type botBox struct {
	a    *App
	bot  Bot
	mu   sync.Mutex
	env  *tools.Env
	inst string
	err  error
}

// instance makes (first time) and returns the bot's own Linux computer.
func (x *botBox) instance(ctx context.Context) (string, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.inst != "" || x.err != nil {
		return x.inst, x.err
	}
	x.inst, x.err = x.a.botEnsureInstance(ctx, x.bot)
	return x.inst, x.err
}

func (x *botBox) envFor(ctx context.Context) *tools.Env {
	x.mu.Lock()
	if x.env != nil {
		e := x.env
		x.mu.Unlock()
		return e
	}
	x.mu.Unlock()
	a, b := x.a, x.bot
	root := botFolder(b)
	shellKind, shellPath := a.info.Shell, a.info.ShellPath
	e := &tools.Env{Info: &a.info, Root: root, Jobs: botJobsShared}
	if a.env != nil {
		e.Yolo = a.env.Yolo
		e.Jobs = a.env.Jobs
	}
	e.Shell = tools.NewShell(shellKind, shellPath, root)
	id := b.ID
	e.Conv = func() string { return "bot:" + id }
	e.Confirm = func(title, detail string) bool { return a.botGate(ctx, id, title, detail) }
	e.Approve = func(title, detail string) bool { return a.botAsk(ctx, id, title, detail) }
	e.Status = func(s string) { a.botEmit("bot_status", map[string]any{"id": id, "line": s}) }
	e.JobOwner = "bot:" + id
	e.OnJob = func(jid int, cmd string) { a.botEmitJobs(id) }
	e.Agent, e.Secrets = "bot:"+id, a.secretFiller() // 0.40.0: the team's saved secrets this bot may use
	if botPlace(b) == "sandbox" {
		e.ExecOverride = func(ctx context.Context, cmd string, to time.Duration) (string, bool) {
			inst, err := x.instance(ctx)
			if err != nil {
				return "Error: your Linux computer isn't available: " + err.Error(), true
			}
			return a.termExecInstanceCommand(ctx, inst, cmd, to)
		}
		e.JobWrap = func(cmd string) (string, error) { // 0.25.2: its servers run in its own computer too
			inst, err := x.instance(ctx)
			if err != nil {
				return "", fmt.Errorf("your Linux computer isn't available: %v", err)
			}
			return a.termInstanceJobCmd(inst, cmd)
		}
		e.Workspace = func() (string, string) {
			inst, err := x.instance(ctx)
			if err != nil {
				return "", ""
			}
			meta, _ := a.termReadInstanceMeta(inst)
			return termInstanceRootfs(inst), meta.SavedCwd
		}
	}
	x.mu.Lock()
	x.env = e
	x.mu.Unlock()
	return e
}

// botExec runs one of the bot's tool calls, inside its kits and its own computer.
func (a *App) botExec(ctx context.Context, x *botBox, allowed map[string]bool, name, args string) string {
	if name == "ask_user" {
		return a.botQuestion(ctx, x.bot.ID, args)
	}
	if name == "ask_teammate" {
		return a.botAskTeammate(ctx, x.bot, args)
	}
	if name == pureListSecretName { // 0.40.0: metadata of the secrets shared with this bot
		return secretList(a.secrets().ListFor("bot:" + x.bot.ID))
	}
	if !allowed[name] {
		return fmt.Sprintf("Refused: %s isn't one of your tools (your kits give you: %s). Do what you can with those, and tell the user which skill this needs.", name, strings.Join(botToolNames(x.bot), ", "))
	}
	if strings.TrimSpace(args) == "" {
		args = "{}"
	}
	if name == "notify" { // 0.25.1: titled with the bot's name; a click opens its thread
		var m struct{ Title, Body string }
		_ = json.Unmarshal([]byte(args), &m)
		if strings.TrimSpace(m.Title+m.Body) == "" {
			return "Error: notify needs a title and a body."
		}
		how, err := a.botNotify(x.bot, m.Title, m.Body, "tool")
		if err != nil {
			return "Error: the notification couldn't be shown: " + err.Error() + ". Say it in your reply instead."
		}
		return "Notification shown via " + how + "."
	}
	switch name {
	case "distro_browser", "distro_desktop", "terminal_env":
		inst, err := x.instance(ctx)
		if err != nil {
			return "Error: your Linux computer isn't available: " + err.Error()
		}
		var m map[string]any
		if json.Unmarshal([]byte(args), &m) != nil || m == nil {
			m = map[string]any{}
		}
		if name == "terminal_env" {
			act := strings.ToLower(strings.TrimSpace(fmt.Sprint(m["action"])))
			switch act {
			case "", "<nil>", "list":
				meta, _ := a.termReadInstanceMeta(inst)
				return fmt.Sprintf("Your computer: %s (%s) id=%s state=%s cwd=%s desktop_ready=%v", meta.Name, meta.DistroName, meta.ID, meta.State, meta.SavedCwd, meta.DesktopReady)
			case "run", "checkpoint", "rollback", "wake", "idle":
			default:
				return "Refused: you can only run, list, checkpoint, rollback, wake or idle your own computer."
			}
		}
		m["instance_id"] = inst
		raw, _ := json.Marshal(m)
		args = string(raw)
	}
	if a.conn != nil && a.conn.Handles(name) {
		return a.scrubSecrets(a.conn.Run(ctx, name, args))
	}
	return tools.RunCtx(ctx, x.envFor(ctx), name, args)
}

// botEnsureInstance returns the bot's Linux computer, making it the first time.
func (a *App) botEnsureInstance(ctx context.Context, b Bot) (string, error) {
	if !botSandboxSupported() {
		return "", fmt.Errorf("this computer can't run isolated Linux computers (needs Linux with bubblewrap)")
	}
	if cur, _, ok := botFind(b.ID); ok && cur.InstanceID != "" {
		if _, ok := a.termReadInstanceMeta(cur.InstanceID); ok {
			return cur.InstanceID, nil
		}
	}
	botInstMu.Lock()
	defer botInstMu.Unlock()
	if cur, _, ok := botFind(b.ID); ok && cur.InstanceID != "" { // made while we waited
		if _, ok := a.termReadInstanceMeta(cur.InstanceID); ok {
			return cur.InstanceID, nil
		}
	}
	distro := b.Distro
	if distro == "" {
		distro = "alpine"
	}
	a.botEmit("bot_status", map[string]any{"id": b.ID, "line": "Setting up " + b.Name + "'s Linux computer (first time only)…"})
	res := a.TermInstanceCreate(distro, b.Name+"'s computer")
	if !res.OK || res.Instance == nil {
		return "", fmt.Errorf("%s", res.Error)
	}
	inst := *res.Instance
	inst.Owner, inst.OwnerName, inst.OwnerColor = b.ID, b.Name, b.Color
	_ = a.termWriteInstanceMeta(inst)
	botUpdate(b.ID, func(x *Bot) { x.InstanceID = inst.ID; x.Distro = distro })
	a.termEmit("term_instances", a.TermInstances())
	a.botEmit("bot_status", map[string]any{"id": b.ID, "line": "Computer ready"})
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return inst.ID, nil
}

// ---------------- approvals and questions, on the bot's thread ----------------

// botGate: Autopilot approves (catastrophic commands stay blocked), else ask on the bot's thread.
func (a *App) botGate(ctx context.Context, id, title, detail string) bool {
	if a.approval() == "autopilot" {
		if why := Catastrophic(title, detail); why != "" {
			a.botEmit("bot_status", map[string]any{"id": id, "line": "Blocked: " + why})
			return false
		}
		return true
	}
	return a.botAsk(ctx, id, title, detail)
}

func (a *App) botSetNeeds(id, line string) {
	botMu.Lock()
	if line == "" {
		delete(botNeeds, id)
	} else {
		botNeeds[id] = line
	}
	botMu.Unlock()
	a.botEmit("bot_needs", map[string]any{"id": id, "line": line})
}

// botAsk is the approval card on the bot's thread; it blocks only this bot.
func (a *App) botAsk(ctx context.Context, id, title, detail string) bool {
	rid := newID()
	ch := make(chan int, 1)
	a.mu.Lock()
	if a.pending == nil {
		a.pending = map[string]chan int{}
	}
	a.pending[rid] = ch
	a.mu.Unlock()
	defer func() { a.mu.Lock(); delete(a.pending, rid); a.mu.Unlock() }()
	a.botSetNeeds(id, "Needs your OK")
	defer a.botSetNeeds(id, "")
	b, _, _ := botFind(id)
	a.botEmit("confirm", map[string]any{"id": rid, "title": title, "detail": detail, "bot": id, "bot_name": b.Name})
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case v := <-ch:
		return v > 0
	case <-a.botCtx().Done():
		return false
	case <-ctx.Done():
		return false
	}
}

// botQuestion is ask_user for a bot: a question on its thread.
func (a *App) botQuestion(ctx context.Context, id, raw string) string {
	var q struct {
		Question string   `json:"question"`
		Choices  []string `json:"choices"`
	}
	_ = json.Unmarshal([]byte(raw), &q)
	if strings.TrimSpace(q.Question) == "" {
		return "Error in ask_user: write the question."
	}
	if a.approval() == "autopilot" {
		return AutoReply
	}
	rid := newID()
	ch := make(chan string, 1)
	a.mu.Lock()
	if a.questions == nil {
		a.questions = map[string]chan string{}
	}
	a.questions[rid] = ch
	a.mu.Unlock()
	defer func() { a.mu.Lock(); delete(a.questions, rid); a.mu.Unlock() }()
	a.botSetNeeds(id, "Has a question for you")
	defer a.botSetNeeds(id, "")
	a.botEmit("bot_question", map[string]any{"id": rid, "bot": id, "question": q.Question, "choices": q.Choices})
	select {
	case ans := <-ch:
		return "The user answered: " + ans
	case <-ctx.Done():
		return "Stopped before the user answered."
	case <-a.botCtx().Done():
		return brand.NAME + " closed before the user answered."
	}
}

// BotOpenWorkspace returns the folder a bot keeps its files in on this computer (for "Open folder"),
// or, for a bot with its own Linux computer, that computer's home folder.
func (a *App) BotOpenWorkspace(id string) string {
	b, _, ok := botFind(id)
	if !ok {
		return ""
	}
	if botPlace(b) == "sandbox" && b.InstanceID != "" {
		p := termInstanceRootfs(b.InstanceID) + "/root"
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return p
		}
	}
	return botFolder(b)
}

// BotRevealWorkspace opens the bot's files (its workspace folder, or its Linux computer's /root)
// in the file manager.
func (a *App) BotRevealWorkspace(id string) {
	p := a.BotOpenWorkspace(id)
	if p == "" {
		return
	}
	var c *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		c = exec.Command("explorer", p)
	case "darwin":
		c = exec.Command("open", p)
	default:
		c = exec.Command("xdg-open", p)
	}
	_ = hidecmd.Hide(c).Start()
}

// termOwnedBy lists the Linux computers a bot owns.
func (a *App) termOwnedBy(botID string) []string {
	ents, err := os.ReadDir(termInstancesRoot())
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if inst, ok := a.termReadInstanceMeta(e.Name()); ok && inst.Owner == botID {
			out = append(out, inst.ID)
		}
	}
	return out
}
