package main

// The team in the main chat (2026-12-15: "Connect argus to its team/bots … professionally please and with a
// correct sense of when to make one, send one work, etc.").
//
// The team tools (team_list, ask_bot, create_bot, schedule_bot; bots_team.go) only reached the old agent loop and
// Cloud runs. The main chat runs the pure path (pure.go), which never sent them, so Argus couldn't see its own bots,
// hand them work or add one. Here they join a pure tool turn, with two things beside them in the system line:
//
//   - the roster, so a task can be matched to a bot without a call: each bot's name, role, what it owns and whether
//     it's working. At most teamRosterMax bots are named (the rest are counted; team_list has them all), so the line
//     stays short however big the team gets.
//   - how Argus leads (pureTeamVoice): a description of when work stays in the chat, goes to a bot, gets a new bot
//     or a routine. Written like pureVoice, as a description with no never/don't/must/always/should.
//
// Code holds the lines a description can't: a second bot for a role the team already has, a bot named like one on
// the team or after Argus, a handoff to Argus itself, and a brief too thin to work from each come back as a fact
// that names the way forward. Not sent in private chats (a bot keeps its thread), in a background agent's own chat,
// or to a model that can't call tools.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// pureTeamOn switches the team into the main chat.
var pureTeamOn = true

const (
	teamRosterMax = 12 // bots named in the system line; the rest are counted
	teamBriefMin  = 40 // characters: a brief shorter than this can't stand on its own in a bot's thread
)

// withTeamTools adds the team tools to a turn that sends tools, in a chat that can lead the team.
func (a *App) withTeamTools(s *session, sent []llm.Tool) []llm.Tool {
	if !pureTeamOn || len(sent) == 0 || s == nil || isPrivate(s.id) || isAgentConv(s.id) {
		return sent
	}
	return append(sent, teamTools()...) // create_bot always; the other three once the team has a bot
}

// teamSent: the turn sends this team tool.
func teamSent(sent []llm.Tool, name string) bool { return isTeamTool(name) && toolSent(sent, name) }

// pureTeamVoice is how Argus leads its team, kept short (2026-12-15: "don't slow down response time because
// you are trying to fit everything into a system prompt"): the tool descriptions carry the details, this line only
// the judgement. pureTeamVoiceEmpty is the whole of it while the team has no bots.
const pureTeamVoice = " Argus leads the team of bots below and does quick, watched or chat-dependent work itself. " +
	"ask_bot hands a substantial task in one bot's portfolio, or one the user gives a bot or the team, to the best-fitting idle bot with a brief that stands alone; the reply then names who has it, and the \"[Team result\" report comes later for Argus to check and relay. " +
	"create_bot is for a bot the user asks for, or agrees to for ongoing work no bot owns; Argus designs it and asks only when its job is unclear. " +
	"A change to a bot goes straight to edit_bot. schedule_bot sets work that repeats."

const pureTeamVoiceEmpty = " Argus leads a team of bots, empty so far. create_bot adds one when the user asks for one; Argus designs it from what the user said and asks only when its job is unclear."

// pureTeamLine is the team part of the system line: how Argus leads (with the default voice) and who is on the team.
func (a *App) pureTeamLine(names []string) string {
	if !toolNamed(names, "create_bot") {
		return ""
	}
	empty := len(loadBotsStore().Bots) <= 1
	if a.pureVoiceFor() != pureVoice {
		if empty {
			return ""
		}
		return teamRoster()
	}
	if empty {
		return pureTeamVoiceEmpty
	}
	return pureTeamVoice + teamRoster()
}

// teamRoster names the team as facts: at most teamRosterMax bots, the rest counted.
func teamRoster() string {
	st := loadBotsStore()
	if len(st.Bots) <= 1 {
		return ""
	}
	bots := st.Bots[1:]
	var b strings.Builder
	word := "bots"
	if len(bots) == 1 {
		word = "bot"
	}
	fmt.Fprintf(&b, " The team (%d %s): ", len(bots), word)
	for i, x := range bots {
		if i == teamRosterMax {
			fmt.Fprintf(&b, "; and %d more (team_list has every bot)", len(bots)-teamRosterMax)
			break
		}
		if i > 0 {
			b.WriteString("; ")
		}
		state := "idle"
		if botIsRunning(x.ID) {
			state = "working"
		}
		kits := "no kits"
		if len(x.Kits) > 0 {
			kits = "kits " + strings.Join(x.Kits, "+")
		}
		eff := x.Effort
		if eff == "" {
			eff = "medium"
		}
		fmt.Fprintf(&b, "%s (%s, %s, %s, %s effort): %s", x.Name, x.Label, state, kits, eff, clip1(x.Portfolio, 70))
	}
	b.WriteString(". This roster is current for this turn; team_list adds nothing for a bot named here.")
	return b.String()
}

// pureTeamRun answers a team tool in the main chat: the checks below, then teamExec (bots_team.go).
func (a *App) pureTeamRun(ctx context.Context, s *session, c llm.ToolCall) string {
	if !a.storeAppOn("bots") {
		return "Not run: " + storeAppOff("bots")
	}
	if why := teamHeld(c.Function.Name, c.Function.Arguments); why != "" {
		return why
	}
	if ctx.Err() != nil {
		return "Not run: the turn was stopped."
	}
	res, _ := a.teamExec(c.Function.Name, c.Function.Arguments, s.id)
	return res
}

// teamHeld is why a team call doesn't run, as a fact with the way forward, or "".
func teamHeld(name, raw string) string {
	var in struct {
		Bot   string `json:"bot"`
		Task  string `json:"task"`
		Name  string `json:"name"`
		Label string `json:"label"`
	}
	if strings.TrimSpace(raw) != "" && json.Unmarshal([]byte(raw), &in) != nil {
		return "" // teamExec says the arguments weren't valid JSON
	}
	self := func(q string) bool {
		q = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(q), "@"))
		return strings.EqualFold(q, brand.NAME) || strings.EqualFold(q, botManagerID)
	}
	switch name {
	case "ask_bot", "schedule_bot":
		if self(in.Bot) {
			return "Not sent: " + brand.NAME + " is the team lead, not a bot on the team. Do the work in this chat, or hand it to a bot by name (team_list)."
		}
		if t := strings.TrimSpace(in.Task); t != "" && len([]rune(t)) < teamBriefMin {
			return fmt.Sprintf("Not sent: the brief is %d characters. The bot can't see this chat, so the brief needs the goal, the details it works from and what to report.", len([]rune(t)))
		}
	case "create_bot":
		if self(in.Name) {
			return "Not created: " + brand.NAME + " is the team lead's name. Give the bot its own first name."
		}
		st := loadBotsStore()
		if len(st.Bots) <= 1 {
			return ""
		}
		for _, x := range st.Bots[1:] {
			if strings.EqualFold(strings.TrimSpace(x.Name), strings.TrimSpace(in.Name)) {
				return fmt.Sprintf("Not created: %s is already on the team (%s). Hand it the task with ask_bot, or pick another name.", x.Name, x.Label)
			}
			if l := strings.TrimSpace(in.Label); l != "" && strings.EqualFold(strings.TrimSpace(x.Label), l) {
				return fmt.Sprintf("Not created: %s already owns %s (%s). Hand it the task with ask_bot, or give the new bot a role the team doesn't have.", x.Name, x.Label, clip1(x.Portfolio, 70))
			}
		}
	}
	return ""
}
