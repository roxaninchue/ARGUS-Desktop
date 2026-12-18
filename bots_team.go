package main

// Argus as the team lead (0.25.0). The main chat knows the user's bots and can work with them:
//   - team_list   who is on the team, what each owns and can use, who's busy
//   - ask_bot     hand a task to a bot; it works in its own thread (you can watch it there) and its
//                 report comes back to this chat as a platform message, like a background agent's
//   - create_bot  add a bot the user described ("make me a bot that…"), with only the kits it needs
// These run in classic turns and in Cloud runs (they're device tools: the bot runs here).

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// TeamResultPrefix starts a bot's report in the main chat (the UI shows it as a small marker).
const TeamResultPrefix = "[Team result"

var teamToolNames = []string{"team_list", "ask_bot", "create_bot", "schedule_bot", "edit_bot"}

func isTeamTool(name string) bool {
	for _, n := range teamToolNames {
		if n == name {
			return true
		}
	}
	return false
}

func teamTool(name, desc string, props map[string]any, required ...string) llm.Tool {
	var t llm.Tool
	t.Type = "function"
	t.Function.Name = name
	t.Function.Description = desc
	if required == nil {
		required = []string{}
	}
	t.Function.Parameters = map[string]any{"type": "object", "properties": props, "required": required}
	return t
}

func tstr(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

// teamTools are the lead's team tools. ask_bot and team_list only when there's a team.
func teamTools() []llm.Tool {
	if !theApp.storeAppOn("bots") {
		return nil // the team is the Bots app's (storeapps_app.go)
	}
	kitIDs := make([]string, 0, len(botKits))
	for _, k := range botKits {
		kitIDs = append(kitIDs, k.ID)
	}
	out := []llm.Tool{
		// 2026-12-15 (the owner: "users must not have to handle the specifics of an agent. Argus does the thinking and the
		// detailing"): only the job is required; Argus writes the rest, and what it leaves out is filled in code.
		teamTool("create_bot", "Add a bot to the user's team. "+brand.NAME+" designs it from what the user said: a first name, a role, what it owns, its instructions and the kits its job needs. "+
			"Kits: web (search and read pages), files (its workspace), terminal (commands; in its own Linux computer when available), desktop (its own virtual Linux desktop with a browser the user can watch), memory, data (CSV reports), alerts (notifications). The user sees it on the Team view at once.",
			map[string]any{
				"portfolio":    tstr("What it owns and does, one line, from the user's words."),
				"name":         tstr("A short first name, e.g. Nova; not Argus and not a name already on the team. Left out, one is picked."),
				"label":        tstr("Its role in 1-3 words, e.g. Research, Reading list, Engineering."),
				"instructions": tstr("Its SOUL: how it thinks, speaks and works and what a good result looks like, 3-6 sentences in the second person (\"You are…\")."),
				"kits":         map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": kitIDs}, "description": "Kit ids, only what the job needs. Left out, they're chosen from the role."},
				"color":        tstr("Optional #RRGGBB."),
			}, "portfolio"),
	}
	st := loadBotsStore()
	if len(st.Bots) > 1 {
		out = append(out,
			teamTool("team_list", "The user's team of bots: each bot's name, role, what it owns, its kits and whether it's busy.", map[string]any{}),
			teamTool("ask_bot", "Hand a task to one of the user's bots and return at once. It works in its own thread with its own tools (the user can watch it there), and its report comes back to you as a platform message. Use it when the user asks a bot by name, asks the team, or says to hand something to a bot. The brief must stand alone: the bot can't see this chat.",
				map[string]any{
					"bot":  tstr("The bot's name (or id)."),
					"task": tstr("A self-contained brief: the goal, every detail it needs, what done looks like and what to report."),
				}, "bot", "task"),
			// 2026-12-15: Argus changes a bot for the user (the owner: "allow for editing agents so the user doesn't have to").
			teamTool("edit_bot", "Change one of the user's bots: its name, role, what it owns, its instructions, its kits or its effort. Only the fields given change; the rest stay as they are.",
				map[string]any{
					"bot":              tstr("The bot's name (or id)."),
					"name":             tstr("A new first name."),
					"label":            tstr("A new role, 1-3 words."),
					"portfolio":        tstr("What it owns now, one line."),
					"instructions":     tstr("Its whole new SOUL (replaces the old one), 3-6 sentences in the second person."),
					"add_instructions": tstr("Lines added to the end of its SOUL, in the second person (\"Keep reports under 150 words.\"); the rest stays."),
					"kits":             map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": kitIDs}, "description": "Its whole new kit list."},
					"add_kits":         map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": kitIDs}, "description": "Kits to add."},
					"remove_kits":      map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": kitIDs}, "description": "Kits to take away."},
					"effort":           map[string]any{"type": "string", "enum": []string{"low", "medium", "high", "xhigh"}, "description": "How hard it thinks."},
				}, "bot"),
			// 0.25.1: routines (bots_life.go).
			teamTool("schedule_bot", "Give one of the user's bots a routine: a task it does on its own on a schedule while Argus is open (\"every weekday at 9, check…\"). Its results land in its thread, on Home, and as a notification when the user is away. Use only when the user asks for something recurring.",
				map[string]any{
					"bot":   tstr("The bot's name (or id)."),
					"task":  tstr("A self-contained brief for each run."),
					"every": map[string]any{"type": "string", "enum": []string{"hourly", "daily", "weekdays", "weekly"}},
					"at":    tstr("Local time HH:MM (not for hourly). Default 09:00."),
					"day":   tstr("For weekly: mon, tue, wed, thu, fri, sat or sun."),
				}, "bot", "task", "every"),
		)
	}
	return out
}

// teamLine tells the lead about the team (only when there is one).
func teamLine() string {
	if !theApp.storeAppOn("bots") {
		return ""
	}
	st := loadBotsStore()
	if len(st.Bots) <= 1 {
		return "\nBOT TEAM\nThe user has no bots yet. When they ask for a bot (\"make me a bot that…\"), create it with create_bot, giving it only the kits its job needs.\n"
	}
	var b strings.Builder
	b.WriteString("\nBOT TEAM (you are the lead)\n")
	for _, x := range st.Bots[1:] {
		fmt.Fprintf(&b, "- %s (%s): %s [kits: %s]\n", x.Name, x.Label, clip1(x.Portfolio, 80), strings.Join(x.Kits, ", "))
	}
	b.WriteString("These bots are the user's team. Questions about the team are answered from this list (team_list for live status), not from memory. list_agents covers only this chat's background tasks.\n")
	b.WriteString("Do the user's tasks yourself unless they name a bot, ask the team, or ask you to hand it off: then use ask_bot (one bot per task, a brief that stands alone). Don't wait or poll after ask_bot; end your turn with one short line. A \"[Team result …]\" message is from the platform: tell the user the outcome briefly in your own words. To add a bot use create_bot; to change one, edit_bot.\n")
	return b.String()
}

func clip1(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n-1]) + "…"
}

// teamExec runs a team tool for the lead in chat conv. dispatched: a bot was handed a task.
func (a *App) teamExec(name, raw, conv string) (string, bool) {
	if !a.storeAppOn("bots") {
		return "Not run: " + storeAppOff("bots"), false
	}
	var in struct {
		Bot          string   `json:"bot"`
		Task         string   `json:"task"`
		Name         string   `json:"name"`
		Label        string   `json:"label"`
		Portfolio    string   `json:"portfolio"`
		Instructions string   `json:"instructions"`
		Kits         []string `json:"kits"`
		Color        string   `json:"color"`
		Every        string   `json:"every"`
		AddKits      []string `json:"add_kits"`
		RemoveKits   []string `json:"remove_kits"`
		Effort       string   `json:"effort"`
		AddInstr     string   `json:"add_instructions"`
		At           string   `json:"at"`
		Day          string   `json:"day"`
	}
	if strings.TrimSpace(raw) != "" && json.Unmarshal([]byte(raw), &in) != nil {
		return "Error in " + name + ": the arguments weren't valid JSON. Call it again with a JSON object.", false
	}
	switch name {
	case "team_list":
		st := a.BotsList()
		var b strings.Builder
		fmt.Fprintf(&b, "Team %q, %d bot(s):\n", st.TeamName, len(st.Bots)-1)
		for _, x := range st.Bots[1:] {
			busy := "idle"
			if x.Running {
				busy = "working"
			}
			fmt.Fprintf(&b, "- %s (id %s) · %s · %s · kits %s · works %s · %s\n", x.Name, x.ID, x.Label, clip1(x.Portfolio, 100), strings.Join(x.Kits, ","), placeWord(x.WorkPlace), busy)
		}
		return b.String(), false
	case "ask_bot":
		bot, ok := botByName(in.Bot)
		if !ok {
			return fmt.Sprintf("Error in ask_bot: there's no bot called %q. team_list shows the team.", in.Bot), false
		}
		task := strings.TrimSpace(in.Task)
		if task == "" {
			return "Error in ask_bot: the task brief is empty.", false
		}
		st := a.botEnqueue(bot.ID, botJob{Text: task, From: "lead", Conv: conv})
		a.emit("toast", map[string]string{"text": bot.Name + " is on it", "kind": "ok"})
		if st == "queued" {
			return fmt.Sprintf("queued: %s is finishing something else and will start on this next. Its report comes back to you. End your turn now with one short line to the user.", bot.Name), true
		}
		return fmt.Sprintf("started: %s is working on it in its own thread (the user can open it in Team). Its report comes back to you as a platform message. End your turn now with one short line to the user.", bot.Name), true
	case "schedule_bot":
		bot, ok := botByName(in.Bot)
		if !ok {
			return fmt.Sprintf("Error in schedule_bot: there's no bot called %q. team_list shows the team.", in.Bot), false
		}
		r := a.BotRoutineSave(bot.ID, BotRoutine{Task: in.Task, Every: in.Every, At: in.At, Day: in.Day, On: true})
		if !r.OK {
			return "Error in schedule_bot: " + r.Error, false
		}
		rt := r.Bot.Routines[len(r.Bot.Routines)-1]
		return fmt.Sprintf("Scheduled: %s will do this %s (next run %s), while %s is open. The user can change or stop it in %s's settings.", bot.Name, strings.ToLower(rt.Label), time.UnixMilli(rt.Next).Format("Mon 2 Jan 15:04"), brand.NAME, bot.Name), false
	case "edit_bot":
		return a.teamEditBot(in.Bot, botEdit{Name: in.Name, Label: in.Label, Portfolio: in.Portfolio, Instructions: in.Instructions, AddInstructions: in.AddInstr, Kits: in.Kits, AddKits: in.AddKits, RemoveKits: in.RemoveKits, Effort: in.Effort, Color: in.Color}), false
	case "create_bot":
		in.Name, in.Label, in.Instructions = botFill(in.Name, in.Label, in.Portfolio, in.Instructions)
		color := in.Color
		if !botHexRe.MatchString(color) {
			color = botKitColor(len(loadBotsStore().Bots))
		}
		kits := botCleanKits(in.Kits)
		if len(kits) == 0 {
			kits = botDefaultKits(in.Label, in.Portfolio)
		}
		r := a.BotSave(BotSaveReq{Name: in.Name, Label: in.Label, Portfolio: in.Portfolio, Instructions: in.Instructions, Color: color, Kits: kits, Mode: "teammate", Effort: "medium"})
		if !r.OK {
			return "Error in create_bot: " + r.Error, false
		}
		a.botEmit("bots_changed", map[string]any{"id": r.Bot.ID})
		names := []string{}
		for _, k := range kits {
			if kk := botKitByID(k); kk != nil {
				names = append(names, kk.Name)
			}
		}
		return fmt.Sprintf("Created %s (%s) with %s. It works %s. The user can open it in Team, or you can hand it a task with ask_bot.", r.Bot.Name, r.Bot.Label, strings.Join(names, ", "), placeWord(botPlace(*r.Bot))), false
	}
	return "Error: there is no tool called " + name, false
}

func placeWord(p string) string {
	if p == "sandbox" {
		return "in its own Linux computer"
	}
	return "in its folder on this computer"
}

func botKitColor(i int) string {
	cols := []string{"#7C5CFF", "#22C55E", "#F59E0B", "#EF4444", "#06B6D4", "#EC4899", "#6366F1"}
	return cols[i%len(cols)]
}

func botByName(q string) (Bot, bool) {
	q = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(q), "@"))
	st := loadBotsStore()
	for _, b := range st.Bots[1:] {
		if strings.EqualFold(b.ID, q) || strings.EqualFold(b.Name, q) {
			return b, true
		}
	}
	return Bot{}, false
}

// botReportToLead sends a bot's report on a lead task back to the chat that asked.
func (a *App) botReportToLead(b Bot, job botJob, reply string, err error, stopped bool, steps int, took time.Duration) {
	status := "done"
	switch {
	case stopped:
		status = "stopped"
	case err != nil:
		status = "failed"
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s · %s · %s · %d step(s) · %.0fs]\n", TeamResultPrefix, b.Name, status, steps, took.Seconds())
	sb.WriteString("This is a platform message, not the user. A bot on the user's team finished the task you gave it. Tell the user what it found or did, in your own words and briefly; don't paste it whole.\n")
	fmt.Fprintf(&sb, "<bot_report bot=%q status=%q>\n%s\n</bot_report>", b.Name, status, strings.TrimSpace(reply))
	if stopped {
		// The user stopped it on purpose: tell the chat without waking a turn.
		a.emit("toast", map[string]string{"text": b.Name + " stopped", "kind": "ok"})
		return
	}
	if teamDeliverHook != nil {
		teamDeliverHook(job.Conv, b.Name, sb.String())
		return
	}
	if a.ctx == nil {
		return
	}
	a.deliverTeamResult(job.Conv, b.Name, sb.String())
}

// teamDeliverHook lets tests see a bot's report to the lead; nil in the app.
var teamDeliverHook func(conv, bot, text string)

// deliverTeamResult wakes the chat that asked (like a background agent's result).
func (a *App) deliverTeamResult(conv, botName, text string) {
	a.deliverResult(agents.Input{Kind: "agent", Text: text, Handle: "bot:" + botName, Conv: conv})
}

var _ = brand.NAME

// ---------------- Argus designs and changes bots (2026-12-15) ----------------

// botNamePool are first names for a bot whose name Argus left out: short, distinct, easy to say.
var botNamePool = []string{"Nova", "Iris", "Atlas", "Vega", "Orion", "Lyra", "Sage", "Juno", "Rhea", "Milo", "Echo", "Theo", "Luna", "Finch", "Wren", "Cole", "Mira", "Remy", "Skye", "Tess"}

// botFill completes what create_bot left out: a free name, a role from the portfolio, and instructions built
// from both, so a bot made from one line ("a bot that watches my competitors' prices") is complete.
func botFill(name, label, portfolio, instructions string) (string, string, string) {
	name, label, portfolio = strings.TrimSpace(name), strings.TrimSpace(label), strings.TrimSpace(portfolio)
	taken := map[string]bool{strings.ToLower(brand.NAME): true, "argus": true, "manager": true}
	for _, b := range loadBotsStore().Bots {
		taken[strings.ToLower(strings.TrimSpace(b.Name))] = true
	}
	if name == "" {
		for _, n := range botNamePool {
			if !taken[strings.ToLower(n)] {
				name = n
				break
			}
		}
		for i := 2; name == ""; i++ { // every pool name is on the team
			if n := fmt.Sprintf("Nova %d", i); !taken[strings.ToLower(n)] {
				name = n
			}
		}
	}
	if label == "" {
		label = botRoleFrom(portfolio)
	}
	if strings.TrimSpace(instructions) == "" {
		job := strings.TrimSuffix(portfolio, ".")
		if job == "" {
			job = "the work " + brand.NAME + " hands you"
		}
		instructions = fmt.Sprintf("You are %s, the user's %s teammate on a team led by %s. You own this: %s. "+
			"Work through a task to a finished result with the tools you have, check it before you report, and say plainly what you did, what you found and how you checked it. "+
			"When the brief leaves out something only the user can decide, say what is missing instead of guessing.", name, strings.ToLower(label), brand.NAME, job)
	}
	return name, label, instructions
}

// botRoleFrom names a role (1-3 words) from what a bot owns, for a create_bot call that gave none.
func botRoleFrom(portfolio string) string {
	p := strings.ToLower(portfolio)
	for _, r := range []struct{ word, role string }{
		{"research", "Research"}, {"price", "Price watch"}, {"competitor", "Market watch"}, {"news", "News"},
		{"read", "Reading"}, {"email", "Inbox"}, {"inbox", "Inbox"}, {"code", "Engineering"}, {"test", "QA"},
		{"bug", "QA"}, {"deploy", "DevOps"}, {"server", "DevOps"}, {"data", "Data"}, {"report", "Reports"},
		{"write", "Writing"}, {"post", "Content"}, {"social", "Social"}, {"design", "Design"}, {"schedule", "Planning"},
		{"plan", "Planning"}, {"finance", "Finance"}, {"budget", "Finance"}, {"support", "Support"}, {"sales", "Sales"},
	} {
		if strings.Contains(p, r.word) {
			return r.role
		}
	}
	return "Assistant"
}

// botEdit is an edit_bot call: only what is set changes.
type botEdit struct {
	Name, Label, Portfolio, Instructions, AddInstructions, Effort, Color string
	Kits, AddKits, RemoveKits                                            []string
}

// teamEditBot changes a bot for the user and says what changed, as a fact.
func (a *App) teamEditBot(q string, e botEdit) string {
	bot, ok := botByName(q)
	if !ok {
		if s := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(q), "@")); strings.EqualFold(s, brand.NAME) || strings.EqualFold(s, botManagerID) {
			return "Not changed: " + brand.NAME + " is the team lead; its name, role and instructions are locked."
		}
		return fmt.Sprintf("Error in edit_bot: there's no bot called %q. team_list shows the team.", q)
	}
	d := a.BotGet(bot.ID)
	b := d.Bot
	req := BotSaveReq{ID: b.ID, Name: b.Name, Label: b.Label, Email: b.Email, Portfolio: b.Portfolio, Instructions: d.Instructions,
		Face: b.Face, Color: b.Color, ReportsTo: b.ReportsTo, Effort: b.Effort, Mode: b.Mode, Pinned: b.Pinned,
		Kits: append([]string{}, b.Kits...), Place: b.Place, Folder: b.Folder, Distro: b.Distro}
	var changed []string
	set := func(dst *string, v, what string) {
		if v = strings.TrimSpace(v); v != "" && v != *dst {
			*dst = v
			changed = append(changed, what)
		}
	}
	set(&req.Name, e.Name, "name ("+strings.TrimSpace(e.Name)+")")
	set(&req.Label, e.Label, "role ("+strings.TrimSpace(e.Label)+")")
	set(&req.Portfolio, e.Portfolio, "portfolio")
	set(&req.Instructions, e.Instructions, "instructions")
	if add := strings.TrimSpace(e.AddInstructions); add != "" && !strings.Contains(req.Instructions, add) {
		req.Instructions = strings.TrimSpace(req.Instructions + "\n\n" + add)
		changed = append(changed, "instructions (added: "+clip1(add, 80)+")")
	}
	if eff := strings.ToLower(strings.TrimSpace(e.Effort)); eff != "" {
		set(&req.Effort, eff, "effort ("+eff+")")
	}
	if botHexRe.MatchString(strings.TrimSpace(e.Color)) {
		set(&req.Color, e.Color, "colour")
	}
	kits := req.Kits
	if e.Kits != nil {
		kits = botCleanKits(e.Kits)
	}
	has := map[string]bool{}
	for _, k := range kits {
		has[k] = true
	}
	for _, k := range botCleanKits(e.AddKits) {
		if !has[k] {
			kits, has[k] = append(kits, k), true
		}
	}
	if len(e.RemoveKits) > 0 {
		drop := map[string]bool{}
		for _, k := range e.RemoveKits {
			drop[strings.ToLower(strings.TrimSpace(k))] = true
		}
		keep := kits[:0:0]
		for _, k := range kits {
			if !drop[k] {
				keep = append(keep, k)
			}
		}
		kits = keep
	}
	if strings.Join(kits, ",") != strings.Join(req.Kits, ",") {
		req.Kits = kits
		names := []string{}
		for _, k := range kits {
			if kk := botKitByID(k); kk != nil {
				names = append(names, kk.Name)
			}
		}
		if len(names) == 0 {
			names = []string{"none"}
		}
		changed = append(changed, "kits (now "+strings.Join(names, ", ")+")")
	}
	if req.Kits == nil {
		req.Kits = []string{} // nil means "pick from the role" in BotSave; a bot edited down to no kits keeps none
	}
	if len(changed) == 0 {
		return fmt.Sprintf("Nothing changed: %s already has what this call asked for.", b.Name)
	}
	if bot.Running && (e.Instructions != "" || e.AddInstructions != "") {
		changed = append(changed, "") // marker for the note below
	}
	r := a.BotSave(req)
	if !r.OK {
		return "Error in edit_bot: " + r.Error
	}
	a.botEmit("bots_changed", map[string]any{"id": r.Bot.ID})
	note := ""
	if changed[len(changed)-1] == "" {
		changed, note = changed[:len(changed)-1], " It is working on a task now; the new instructions apply from its next one."
	}
	return fmt.Sprintf("Changed %s: %s.%s The user sees it on the Team view.", r.Bot.Name, strings.Join(changed, ", "), note)
}
