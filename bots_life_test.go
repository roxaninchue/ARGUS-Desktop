package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/notify"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

func waitIdle(t *testing.T, id string) {
	t.Helper()
	for i := 0; i < 250 && botIsRunning(id); i++ {
		time.Sleep(20 * time.Millisecond)
	}
}

// Files you hand a bot are copied into its workspace inbox, and the message it reads names each path.
// A bot with no skill that reads files says so instead of taking them.
func TestBotFilesHandedOver(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	a.SetStoreApps([]string{"bots"}) // the team is the Bots app's
	a.BotSave(BotSaveReq{Name: "Sol", Label: "Data", Kits: []string{"files", "data"}, Place: "computer", Color: "#7C5CFF"})
	a.BotSave(BotSaveReq{Name: "Juno", Label: "Planning", Kits: []string{"memory"}, Color: "#6366F1"})
	src := t.TempDir()
	csv := filepath.Join(src, "sales.csv")
	_ = os.WriteFile(csv, []byte("month,total\njan,10\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(src, "notes", ".git"), 0o755)
	_ = os.WriteFile(filepath.Join(src, "notes", "a.md"), []byte("hello"), 0o644)
	_ = os.WriteFile(filepath.Join(src, "notes", ".git", "HEAD"), []byte("x"), 0o644)

	var mu sync.Mutex
	seen := ""
	old := completeTurn
	completeTurn = func(_ context.Context, _ *config.Config, msgs []llm.Message, _ []llm.Tool, _ llm.Opts) (*llm.Result, error) {
		mu.Lock()
		seen = msgs[len(msgs)-1].Content
		mu.Unlock()
		return &llm.Result{Text: "Got them."}, nil
	}
	t.Cleanup(func() { completeTurn = old })

	if r := a.BotSendFiles("juno", "plan this", []string{csv}); r != "no_files" {
		t.Fatalf("juno: %q", r)
	}
	if r := a.BotSendFiles("sol", "chart this", []string{csv, filepath.Join(src, "notes")}); r != "ok" {
		t.Fatalf("send: %q", r)
	}
	waitIdle(t, "sol")
	inbox := filepath.Join(botFolder(a.BotGet("sol").Bot), "inbox")
	if b, err := os.ReadFile(filepath.Join(inbox, "sales.csv")); err != nil || !strings.Contains(string(b), "jan,10") {
		t.Fatalf("csv not copied: %v", err)
	}
	if _, err := os.Stat(filepath.Join(inbox, "notes", "a.md")); err != nil {
		t.Fatal("folder not copied")
	}
	if _, err := os.Stat(filepath.Join(inbox, "notes", ".git")); err == nil {
		t.Fatal("hidden folders should stay behind")
	}
	mu.Lock()
	got := seen
	mu.Unlock()
	if !strings.Contains(got, "chart this") || !strings.Contains(got, "inbox/sales.csv") || !strings.Contains(got, "inbox/notes") {
		t.Fatalf("model saw: %q", got)
	}
	msgs := a.BotGet("sol").Messages
	if len(msgs) == 0 || strings.Join(msgs[0].Files, ",") != "sales.csv,notes" {
		t.Fatalf("thread files: %+v", msgs)
	}
	// The same name again gets " (2)".
	if r := a.BotSendFiles("sol", "", []string{csv}); r != "ok" {
		t.Fatalf("again: %q", r)
	}
	waitIdle(t, "sol")
	if _, err := os.Stat(filepath.Join(inbox, "sales (2).csv")); err != nil {
		t.Fatal("second copy overwrote the first")
	}
}

// Routines: the next run follows the schedule; a due one runs once on the bot's queue (marked as a
// routine for the model), and runs missed while Argus was closed run once, not as a backlog.
func TestBotRoutines(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	a.SetStoreApps([]string{"bots"}) // the team is the Bots app's
	a.BotSave(BotSaveReq{Name: "Nova", Label: "Research", Kits: []string{"web"}, Color: "#22C55E"})
	loc := time.Local
	mon := time.Date(2026, 11, 30, 8, 59, 0, 0, loc) // a Monday
	now := mon
	botNow = func() time.Time { return now }
	t.Cleanup(func() { botNow = time.Now })
	var mu sync.Mutex
	var sys, last string
	runs := 0
	old := completeTurn
	completeTurn = func(_ context.Context, _ *config.Config, msgs []llm.Message, _ []llm.Tool, _ llm.Opts) (*llm.Result, error) {
		mu.Lock()
		runs++
		sys, last = msgs[0].Content, msgs[len(msgs)-1].Content
		mu.Unlock()
		return &llm.Result{Text: "Linear raised Business to $16."}, nil
	}
	t.Cleanup(func() { completeTurn = old })

	if r := a.BotRoutineSave("nova", BotRoutine{Task: "Check competitor pricing", Every: "weekdays", At: "9:00", On: true}); !r.OK {
		t.Fatalf("save: %+v", r)
	}
	rt := a.BotGet("nova").Bot.Routines[0]
	if rt.Label != "Every weekday at 09:00" || time.UnixMilli(rt.Next) != time.Date(2026, 11, 30, 9, 0, 0, 0, loc) {
		t.Fatalf("routine: %+v next %v", rt, time.UnixMilli(rt.Next))
	}
	if n := a.botRoutineTick(); n != 0 {
		t.Fatal("ran early")
	}
	now = mon.Add(90 * time.Second)
	if n := a.botRoutineTick(); n != 1 {
		t.Fatalf("due runs = %d", n)
	}
	waitIdle(t, "nova")
	mu.Lock()
	if runs != 1 || !strings.Contains(last, "Your routine (every weekday at 09:00)") || !strings.Contains(last, "Check competitor pricing") || sys == "" {
		t.Fatalf("model saw %q (runs %d)", last, runs)
	}
	mu.Unlock()
	if m := a.BotGet("nova").Messages; len(m) < 2 || m[0].From != "routine" {
		t.Fatalf("thread: %+v", m)
	}
	rt = a.BotGet("nova").Bot.Routines[0]
	if time.UnixMilli(rt.Next) != time.Date(2026, 12, 1, 9, 0, 0, 0, loc) {
		t.Fatalf("next after Monday: %v", time.UnixMilli(rt.Next))
	}
	// Closed from Tuesday to Friday noon: one run, then next Monday 09:00 (Saturday and Sunday skipped).
	now = time.Date(2026, 12, 4, 12, 0, 0, 0, loc)
	if n := a.botRoutineTick(); n != 1 {
		t.Fatalf("missed runs = %d, want 1", n)
	}
	waitIdle(t, "nova")
	if n := a.botRoutineTick(); n != 0 {
		t.Fatal("ran twice")
	}
	rt = a.BotGet("nova").Bot.Routines[0]
	if time.UnixMilli(rt.Next) != time.Date(2026, 12, 7, 9, 0, 0, 0, loc) {
		t.Fatalf("next after Friday: %v", time.UnixMilli(rt.Next))
	}
	// Paused routines don't run; weekly and hourly schedules; bad input says what's wrong.
	rt.On = false
	a.BotRoutineSave("nova", rt)
	now = time.Date(2026, 12, 7, 9, 1, 0, 0, loc)
	if n := a.botRoutineTick(); n != 0 {
		t.Fatal("paused routine ran")
	}
	if got := botRoutineNext(BotRoutine{Every: "weekly", Day: "fri", At: "17:30"}, mon); got != time.Date(2026, 12, 4, 17, 30, 0, 0, loc) {
		t.Fatalf("weekly: %v", got)
	}
	if got := botRoutineNext(BotRoutine{Every: "hourly"}, mon); got != time.Date(2026, 11, 30, 9, 0, 0, 0, loc) {
		t.Fatalf("hourly: %v", got)
	}
	if r := a.BotRoutineSave("nova", BotRoutine{Task: "x", Every: "fortnightly", On: true}); r.OK || !strings.Contains(r.Error, "hourly, daily, weekdays or weekly") {
		t.Fatalf("bad schedule: %+v", r)
	}
	if r := a.BotRoutineSave("nova", BotRoutine{Task: "x", Every: "daily", At: "25:00", On: true}); r.OK {
		t.Fatal("bad time accepted")
	}
	if r := a.BotRoutineDelete("nova", rt.ID); !r.OK || len(a.BotGet("nova").Bot.Routines) != 0 {
		t.Fatalf("delete left %d", len(a.BotGet("nova").Bot.Routines))
	}
}

// Argus gives a bot a routine when you ask for something recurring.
func TestLeadSchedulesBot(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	a.SetStoreApps([]string{"bots"}) // the team is the Bots app's
	a.BotSave(BotSaveReq{Name: "Nova", Label: "Research", Kits: []string{"web"}, Color: "#22C55E"})
	found := false
	for _, tl := range teamTools() {
		found = found || tl.Function.Name == "schedule_bot"
	}
	if !found || !isTeamTool("schedule_bot") {
		t.Fatal("schedule_bot not offered")
	}
	out, _ := a.teamExec("schedule_bot", `{"bot":"nova","task":"Summarize AI news","every":"weekly","day":"monday","at":"08:00"}`, "main")
	if !strings.HasPrefix(out, "Scheduled: Nova will do this every mon at 08:00") {
		t.Fatalf("got %q", out)
	}
	if rs := a.BotGet("nova").Bot.Routines; len(rs) != 1 || !rs[0].On || rs[0].Day != "mon" {
		t.Fatalf("routines: %+v", rs)
	}
}

// A bot's notification carries its name and opens its thread; finishing while you're away notifies
// once (not for a task from Argus, which Argus reports itself, and not while you're looking).
func TestBotNotifyAndAway(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	a.SetStoreApps([]string{"bots"}) // the team is the Bots app's
	a.BotSave(BotSaveReq{Name: "Juno", Label: "Planning", Kits: []string{"alerts"}, Color: "#6366F1"})
	var got []notify.Note
	botNotifySink = func(n notify.Note) { got = append(got, n) }
	hidden := true
	botAppHidden = func(*App, string) bool { return hidden }
	t.Cleanup(func() {
		botNotifySink = nil
		botAppHidden = func(a *App, bot string) bool { return !a.seenNow("bot:" + bot) }
	})
	x := &botBox{a: a, bot: a.BotGet("juno").Bot}
	out := a.botExec(context.Background(), x, map[string]bool{"notify": true}, "notify", `{"title":"Flight price dropped","body":"LUN-JNB is $180 now."}`)
	if !strings.HasPrefix(out, "Notification shown") || len(got) != 1 || got[0].Title != "Juno: Flight price dropped" || got[0].Chat != "bot:juno" {
		t.Fatalf("notify: %q %+v", out, got)
	}
	b := a.BotGet("juno").Bot
	a.botAfterRun(b, botJob{From: "user"}, "**Plan ready.** Three steps.", false, 30*time.Second)
	if len(got) != 2 || got[1].Title != "Juno: finished" || got[1].Body != "Plan ready. Three steps." {
		t.Fatalf("away: %+v", got)
	}
	a.botAfterRun(b, botJob{From: "lead"}, "done", false, time.Minute)
	a.botAfterRun(b, botJob{From: "user"}, "quick", false, 2*time.Second)
	hidden = false
	a.botAfterRun(b, botJob{From: "routine"}, "done", false, time.Minute)
	if len(got) != 2 {
		t.Fatalf("notified when it shouldn't: %+v", got[2:])
	}
	hidden = true
	a.botAfterRun(b, botJob{From: "routine"}, "Nothing changed.", false, time.Second)
	if len(got) != 3 || got[2].Title != "Juno: routine done" {
		t.Fatalf("routine: %+v", got)
	}
}

// The Memory skill is the user's one memory: what a bot saves, Argus finds, and a bot with the skill
// starts with the basics in its prompt. A bot without it sees none of it.
func TestBotMemoryKitShared(t *testing.T) {
	a := mindTestApp(t)
	oldApp := theApp
	theApp = a
	t.Cleanup(func() { theApp = oldApp })
	a.BotSave(BotSaveReq{Name: "Quill", Label: "Writing", Kits: []string{"memory"}, Color: "#EC4899"})
	a.BotSave(BotSaveReq{Name: "Vega", Label: "Engineering", Kits: []string{"web"}, Color: "#06B6D4"})
	x := &botBox{a: a, bot: a.BotGet("quill").Bot}
	allowed := map[string]bool{}
	for _, n := range botToolNames(x.bot) {
		allowed[n] = true
	}
	oldHook := pureConfirmHook
	pureConfirmHook = func(string) bool { return true } // the memory card, answered yes
	t.Cleanup(func() { pureConfirmHook = oldHook })
	if out := a.botExec(context.Background(), x, allowed, "remember", `{"kind":"preference","text":"Sam signs emails with just F."}`); !strings.HasPrefix(out, "Saved") {
		t.Fatalf("save: %s", out)
	}
	if out := tools.Run(&tools.Env{}, "memory_search", `{"query":"signs emails"}`); !strings.Contains(out, "just F") {
		t.Fatalf("Argus doesn't see it: %s", out)
	}
	if p := a.botSystemPrompt(a.BotGet("quill").Bot, "", nil); !strings.Contains(p, "WHAT YOU KNOW ABOUT THE USER") {
		t.Fatal("memory bot starts without the basics")
	}
	if p := a.botSystemPrompt(a.BotGet("vega").Bot, "", nil); strings.Contains(p, "WHAT YOU KNOW ABOUT THE USER") || strings.Contains(p, "just F") {
		t.Fatal("a bot without Memory sees the user's memory")
	}
}
