package main

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func teamCall(name, args string) llm.ToolCall {
	var c llm.ToolCall
	c.Function.Name, c.Function.Arguments = name, args
	return c
}

func sentNames(sent []llm.Tool) []string {
	out := []string{}
	for _, t := range sent {
		out = append(out, t.Function.Name)
	}
	return out
}

// The main chat reaches the team: create_bot from the start, the rest once there is a bot; not in private chats or
// an agent's own chat; and the checks that keep handoffs and new bots sensible.
func TestPureTeamInTheMainChat(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	a.SetStoreApps([]string{"bots"}) // the team is the Bots app's
	s := &session{id: "c1"}
	base := []llm.Tool{pureShellTool()}

	got := sentNames(a.withTeamTools(s, base))
	if !toolNamed(got, "create_bot") || toolNamed(got, "ask_bot") {
		t.Fatalf("no bots yet: want create_bot only, got %v", got)
	}
	if n := sentNames(a.withTeamTools(&session{id: privatePrefix + "x"}, base)); len(n) != 1 {
		t.Fatalf("private chat got team tools: %v", n)
	}
	if n := sentNames(a.withTeamTools(&session{id: "agent:1"}, base)); len(n) != 1 {
		t.Fatalf("an agent's chat got team tools: %v", n)
	}
	if n := a.withTeamTools(s, nil); len(n) != 0 {
		t.Fatalf("a turn with no tools (chat-only model) got team tools")
	}
	line := a.pureTeamLine(got)
	if !strings.Contains(line, "empty so far") || strings.Contains(line, "ask_bot hands") {
		t.Fatalf("team line: %q", line)
	}
	if regexp.MustCompile(`(?i)\b(never|don't|must|always|should)\b`).MatchString(pureTeamVoice + pureTeamVoiceEmpty) {
		t.Fatalf("the team voice is a description, not rules")
	}

	ctx := context.Background()
	r := a.pureTeamRun(ctx, s, teamCall("create_bot", `{"name":"Nova","label":"Research","portfolio":"Market and competitor research","kits":["web","files"]}`))
	if !strings.HasPrefix(r, "Created Nova") {
		t.Fatalf("create: %s", r)
	}
	for args, want := range map[string]string{
		`{"name":"Iris","label":"research","kits":["web"]}`:  "Nova already owns Research",
		`{"name":"nova","label":"Writing","kits":["files"]}`: "Nova is already on the team",
		`{"name":"Argus","label":"Ops","kits":["files"]}`:    "the team lead's name",
	} {
		if r := a.pureTeamRun(ctx, s, teamCall("create_bot", args)); !strings.Contains(r, want) {
			t.Fatalf("create %s: %s", args, r)
		}
	}
	if len(loadBotsStore().Bots) != 2 {
		t.Fatalf("a held create still made a bot")
	}

	got = sentNames(a.withTeamTools(s, base))
	for _, n := range []string{"team_list", "ask_bot", "schedule_bot", "create_bot", "edit_bot"} {
		if !toolNamed(got, n) {
			t.Fatalf("with a bot: %s missing from %v", n, got)
		}
	}
	if l := pureToolsLine(pureTerm{Shell: "sh", OS: "Linux"}, got...); !strings.Contains(l, "ask_bot, which hands a task") || !strings.Contains(l, "Six tools") {
		t.Fatalf("tools line: %s", l)
	}
	if l := a.pureTeamLine(got); !strings.Contains(l, "The team (1 bot): Nova (Research, idle, kits web+files, medium effort): Market and competitor research. This roster is current") {
		t.Fatalf("roster: %q", l)
	}
	if r := a.pureTeamRun(ctx, s, teamCall("ask_bot", `{"bot":"Argus","task":"Look into the three cheapest GPU hosts in Europe and compare them"}`)); !strings.Contains(r, "is the team lead") {
		t.Fatalf("ask Argus: %s", r)
	}
	if r := a.pureTeamRun(ctx, s, teamCall("ask_bot", `{"bot":"Nova","task":"research it"}`)); !strings.Contains(r, "Not sent: the brief is 11 characters") {
		t.Fatalf("thin brief: %s", r)
	}
	if r := a.pureTeamRun(ctx, s, teamCall("ask_bot", `{"bot":"Zed","task":"Look into the three cheapest GPU hosts in Europe and compare them"}`)); !strings.Contains(r, `no bot called "Zed"`) {
		t.Fatalf("unknown bot: %s", r)
	}
	if r := a.pureTeamRun(ctx, s, teamCall("team_list", `{}`)); !strings.Contains(r, "Nova") || !strings.Contains(r, "idle") {
		t.Fatalf("team_list: %s", r)
	}

	// Argus designs a bot from one line: the rest is filled in.
	if r := a.pureTeamRun(ctx, s, teamCall("create_bot", `{"portfolio":"Watches competitor pricing pages and flags changes"}`)); !strings.HasPrefix(r, "Created Iris (Market watch)") {
		t.Fatalf("one-line create: %s", r)
	}
	if d := a.BotGet("iris"); !strings.Contains(d.Instructions, "You are Iris, the user's market watch teammate") || len(d.Bot.Kits) == 0 {
		t.Fatalf("filled bot: %q %v", d.Instructions, d.Bot.Kits)
	}
	// Argus changes a bot for the user: only what's given changes.
	if r := a.pureTeamRun(ctx, s, teamCall("edit_bot", `{"bot":"Nova","add_kits":["terminal"],"remove_kits":["files"],"effort":"high"}`)); !strings.Contains(r, "Changed Nova: effort (high), kits (now ") || strings.Contains(r, "Files") {
		t.Fatalf("edit: %s", r)
	}
	if d := a.BotGet("nova"); d.Bot.Label != "Research" || d.Bot.Portfolio != "Market and competitor research" || d.Bot.Effort != "high" {
		t.Fatalf("edit kept the rest? %+v", d.Bot)
	}
	if r := a.pureTeamRun(ctx, s, teamCall("edit_bot", `{"bot":"Nova","add_instructions":"Keep reports under 150 words."}`)); !strings.Contains(r, "added: Keep reports") {
		t.Fatalf("add instructions: %s", r)
	}
	if d := a.BotGet("nova"); !strings.HasSuffix(d.Instructions, "\n\nKeep reports under 150 words.") || len(d.Instructions) < 40 {
		t.Fatalf("instructions kept + added: %q", d.Instructions)
	}
	if r := a.pureTeamRun(ctx, s, teamCall("edit_bot", `{"bot":"Nova","effort":"high"}`)); !strings.HasPrefix(r, "Nothing changed") {
		t.Fatalf("no-op edit: %s", r)
	}
	if r := a.pureTeamRun(ctx, s, teamCall("edit_bot", `{"bot":"Nova","name":"Iris"}`)); !strings.Contains(r, "already called Iris") {
		t.Fatalf("name clash: %s", r)
	}
	if r := a.pureTeamRun(ctx, s, teamCall("edit_bot", `{"bot":"Argus","label":"Boss"}`)); !strings.Contains(r, "locked") {
		t.Fatalf("edit Argus: %s", r)
	}

	// A big team: the system line names 12 and counts the rest.
	for i := 0; i < 13; i++ {
		if r := a.BotSave(BotSaveReq{Name: fmt.Sprintf("Bot%c", 'A'+i), Label: fmt.Sprintf("Role %d", i), Kits: []string{"files"}, Mode: "teammate", Effort: "medium"}); !r.OK {
			t.Fatal(r.Error)
		}
	}
	if l := a.pureTeamLine(got); !strings.Contains(l, "The team (15 bots)") || !strings.Contains(l, "and 3 more (team_list has every bot)") {
		t.Fatalf("big roster: %q", l)
	}
}
