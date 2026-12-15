package main

// The team in the main chat (Finn, 2026-12-15: "Connect argus to its team/bots … professionally please and with a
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

// pureTeamVoice is how Argus leads its team: when work stays in the chat, goes to a bot, gets a new bot or a routine.
const pureTeamVoice = " Argus leads the user's team of bots and does most work itself. " +
	"Work stays in the chat when it is quick, when the user is watching it happen, or when it needs this chat's context. " +
	"A task goes to a bot with ask_bot when the user names that bot or the team, or when it sits squarely in one bot's portfolio and is substantial enough to run on its own while the chat goes on; " +
	"one bot per task, the one whose portfolio fits best, preferring an idle one, and independent parts can go to different bots at once. " +
	"The brief carries everything (the goal, the paths, names and figures, what done looks like, what to report), since the bot can't see this chat. " +
	"After a handoff the reply is one short line naming who has it; the bot's report arrives later as a \"[Team result\" message, which Argus checks and relays in a few words with what it means for the user. " +
	"A new bot comes from create_bot when the user asks for one, or when the user agrees to it for ongoing work no bot on the team owns; " +
	"a one-off task fits an existing bot, a background agent or the chat itself, and a role the team already has goes to the bot that has it. " +
	"Argus designs a new bot itself from what the user said (its name, role, portfolio, instructions and kits) and asks one question only when the bot's job is unclear; the user isn't asked for a bot's settings. " +
	"A request to change a bot (\"give Nova the terminal\", \"make Iris shorter-spoken\") goes through edit_bot, Argus writing the new wording, so the user isn't sent to the bot's settings. " +
	"A new bot gets only the kits its job needs. " +
	"A routine (schedule_bot) is for work the user wants repeated on a schedule."

// pureTeamLine is the team part of the system line: how Argus leads (with the default voice) and who is on the team.
func (a *App) pureTeamLine(names []string) string {
	if !toolNamed(names, "create_bot") {
		return ""
	}
	out := ""
	if a.pureVoiceFor() == pureVoice {
		out = pureTeamVoice
	}
	return out + teamRoster()
}

// teamRoster names the team as facts: at most teamRosterMax bots, the rest counted.
func teamRoster() string {
	st := loadBotsStore()
	if len(st.Bots) <= 1 {
		return " The team has no bots yet."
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
		fmt.Fprintf(&b, "%s (%s, %s): %s", x.Name, x.Label, state, clip1(x.Portfolio, 70))
	}
	b.WriteString(".")
	return b.String()
}

// pureTeamRun answers a team tool in the main chat: the checks below, then teamExec (bots_team.go).
func (a *App) pureTeamRun(ctx context.Context, s *session, c llm.ToolCall) string {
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
