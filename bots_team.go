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

var teamToolNames = []string{"team_list", "ask_bot", "create_bot", "schedule_bot"}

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
	kitIDs := make([]string, 0, len(botKits))
	for _, k := range botKits {
		kitIDs = append(kitIDs, k.ID)
	}
	out := []llm.Tool{
		teamTool("create_bot", "Add a bot to the user's team when they ask for one (\"make me a bot that…\"). Give it ONLY the kits its job needs: web (search and read pages), files (its workspace), terminal (commands; in its own Linux computer when available), desktop (its own virtual Linux desktop with a browser the user can watch), memory, data (CSV reports), alerts (notifications). The user sees it on the Team view at once.",
			map[string]any{
				"name":         tstr("A short first name for the bot, e.g. Nova. Not Argus."),
				"label":        tstr("Its role in 1-3 words, e.g. Research, Reading list, Engineering."),
				"portfolio":    tstr("What it owns, one line."),
				"instructions": tstr("Its SOUL: how it thinks, speaks and works, 2-5 sentences in the second person (\"You are…\")."),
				"kits":         map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": kitIDs}, "description": "Kit ids, only what the job needs."},
				"color":        tstr("Optional #RRGGBB."),
			}, "name", "label", "kits"),
	}
	st := loadBotsStore()
	if len(st.Bots) > 1 {
		out = append(out,
			teamTool("team_list", "The user's team: their bots (also called agents or teammates), with each one's name, role, what it owns, its kits and whether it's busy. Use it when the user asks who is on their team, about their bots or agents, or who is busy.", map[string]any{}),
			teamTool("ask_bot", "Hand a task to one of the user's bots and return at once. It works in its own thread with its own tools (the user can watch it there), and its report comes back to you as a platform message. Use it when the user asks a bot by name, asks the team, or says to hand something to a bot. The brief must stand alone: the bot can't see this chat.",
				map[string]any{
					"bot":  tstr("The bot's name (or id)."),
					"task": tstr("A self-contained brief: the goal, every detail it needs, what done looks like and what to report."),
				}, "bot", "task"),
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
	st := loadBotsStore()
	if len(st.Bots) <= 1 {
		return "\nBOT TEAM\nThe user has no bots yet. When they ask for a bot (\"make me a bot that…\"), create it with create_bot, giving it only the kits its job needs.\n"
	}
	var b strings.Builder
	b.WriteString("\nBOT TEAM (you are the lead)\n")
	for _, x := range st.Bots[1:] {
		fmt.Fprintf(&b, "- %s (%s): %s [kits: %s]\n", x.Name, x.Label, clip1(x.Portfolio, 80), strings.Join(x.Kits, ", "))
	}
	b.WriteString("This is the user's team: when they ask about their team, their bots or their agents, answer from this list (team_list for who is busy), not from memory, and don't only open a view. list_agents is just this chat's background tasks.\n")
	b.WriteString("Do the user's tasks yourself unless they name a bot, ask the team, or ask you to hand it off: then use ask_bot (one bot per task, a brief that stands alone). Don't wait or poll after ask_bot; end your turn with one short line. A \"[Team result …]\" message is from the platform: tell the user the outcome briefly in your own words. To add a bot use create_bot.\n")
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
	case "create_bot":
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
