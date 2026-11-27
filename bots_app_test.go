package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func TestBotsCRUDRulesAndDemoTeam(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}

	// Fresh state has only locked Manager.
	st := a.BotsList()
	if st.TeamName != botDefaultTeamName {
		t.Fatalf("team name = %q, want %q", st.TeamName, botDefaultTeamName)
	}
	if len(st.Bots) != 1 || st.Bots[0].ID != botManagerID {
		t.Fatalf("expected only manager bot, got %+v", st.Bots)
	}

	// Reserved name & Manager lock checks.
	if r := a.BotSave(BotSaveReq{Name: "Argus"}); r.OK {
		t.Fatalf("expected reserved name Argus to fail")
	}
	if r := a.BotSave(BotSaveReq{ID: botManagerID, Name: "Other"}); r.OK {
		t.Fatalf("expected editing manager to fail")
	}
	if r := a.BotDelete(botManagerID); r.OK {
		t.Fatalf("expected deleting manager to fail")
	}

	// Create custom bot + verify SOUL.md persistence.
	face := 2
	created := a.BotSave(BotSaveReq{
		Name: "Scout", Label: "Market scout", Email: "scout@argus.ai",
		Portfolio: "Weekly pricing digest", Instructions: "Always cite sources.",
		Face: &face, Color: "#22C55E", Effort: "high", Mode: "teammate",
	})
	if !created.OK || created.Bot == nil || created.Bot.ID != "scout" {
		t.Fatalf("create failed: %+v", created)
	}
	det := a.BotGet("scout")
	if det.Instructions != "Always cite sources." || det.Bot.Effort != "high" || det.Bot.Mode != "teammate" {
		t.Fatalf("unexpected bot detail: %+v", det)
	}

	// Duplicate name refused (case-insensitive).
	if dup := a.BotSave(BotSaveReq{Name: "SCOUT"}); dup.OK {
		t.Fatalf("expected duplicate name to fail")
	}

	// Demo team adds Nova, Atlas (-> Nova), Echo (-> Nova), Vega; idempotent on second call.
	st2 := a.BotAddDemoTeam()
	if len(st2.Bots) != 6 { // Manager + Scout + 4 demo
		t.Fatalf("expected 6 bots after demo team, got %d", len(st2.Bots))
	}
	st3 := a.BotAddDemoTeam()
	if len(st3.Bots) != 6 {
		t.Fatalf("expected idempotent demo team, got %d", len(st3.Bots))
	}

	// Cycle detection: Nova cannot report to Atlas (who reports to Nova).
	cyc := a.BotSave(BotSaveReq{ID: "nova", Name: "Nova", ReportsTo: "atlas", Color: "#22C55E"})
	if cyc.OK {
		t.Fatalf("expected reporting cycle to be rejected")
	}

	// Deleting Nova re-parents Atlas & Echo to Manager.
	if del := a.BotDelete("nova"); !del.OK {
		t.Fatalf("delete nova failed: %+v", del)
	}
	if atlas := a.BotGet("atlas").Bot; atlas.ReportsTo != botManagerID {
		t.Fatalf("expected atlas to re-parent to manager, got %q", atlas.ReportsTo)
	}

	// Team name rename.
	if got := a.BotSetTeamName("Studio Ops"); got != "Studio Ops" {
		t.Fatalf("team rename got %q", got)
	}
}

func TestBotSendStreamsAndPersistsThread(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}

	res := a.BotSave(BotSaveReq{
		Name: "Vega", Label: "Engineering", Portfolio: "Gateway reliability",
		Instructions: "Answer in one crisp sentence.", Color: "#06B6D4",
	})
	if !res.OK {
		t.Fatalf("save failed: %+v", res)
	}

	var gotSys string
	oldComplete := completeTurn
	completeTurn = func(_ context.Context, _ *config.Config, msgs []llm.Message, _ []llm.Tool, opts llm.Opts) (*llm.Result, error) {
		if len(msgs) > 0 {
			gotSys = msgs[0].Content
		}
		if opts.OnText != nil {
			opts.OnText("All gateways ")
			opts.OnText("look healthy.")
		}
		return &llm.Result{Text: "All gateways look healthy.", Route: "Test · fast"}, nil
	}
	t.Cleanup(func() { completeTurn = oldComplete })

	if st := a.BotSend("vega", "Check gateway health"); st != "ok" {
		t.Fatalf("BotSend = %q, want ok", st)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		det := a.BotGet("vega")
		if len(det.Messages) == 2 && !det.Bot.Running {
			if !strings.Contains(gotSys, "Answer in one crisp sentence.") || !strings.Contains(gotSys, "Gateway reliability") {
				t.Fatalf("system prompt missing bot SOUL/portfolio: %q", gotSys)
			}
			if det.Messages[1].Content != "All gateways look healthy." {
				t.Fatalf("assistant reply = %q", det.Messages[1].Content)
			}
			// BotFresh clears thread cleanly.
			a.BotFresh("vega")
			if len(a.BotGet("vega").Messages) != 0 {
				t.Fatalf("expected fresh thread to be empty")
			}
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for bot reply")
}
