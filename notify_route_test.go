package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/lacksonkapapahue/argus-desktop/internal/bgrun"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/notify"
)

// ---------------- the decision ----------------

// Every situation a notification can meet: the user in the chat it is about, in Argus elsewhere, or not in Argus
// at all (another app in front, minimised, hidden to the tray), for answers, approvals, failures, jobs, bots and
// background agents, in a normal window and in Desktop mode.
func TestNotifyRouteEverySituation(t *testing.T) {
	inChat := screenState{Visible: true, Focused: true, View: "work", Chat: "c1"}
	with := func(f func(*screenState)) screenState { s := inChat; f(&s); return s }
	note := func(kind, chat string) notify.Note { return notify.Note{Kind: kind, Chat: chat, Title: "t"} }
	type want struct{ skip, os, inApp bool }
	cases := []struct {
		name string
		st   screenState
		n    notify.Note
		w    want
	}{
		// in the chat it is about
		{"answer in the chat on screen", inChat, note("task", "c1"), want{skip: true}},
		{"approval card in the chat on screen", inChat, note("approval", "c1"), want{skip: true}},
		{"failure in the chat on screen", inChat, note("error", "c1"), want{skip: true}},
		{"job that chat started (not shown in the chat)", inChat, note("job", "c1"), want{inApp: true}},
		{"notify tool for the chat on screen", inChat, note("tool", "c1"), want{inApp: true}},
		{"suggestion while in Argus", inChat, note("suggest", ""), want{inApp: true}},
		{"job with no chat while in Argus", inChat, note("job", ""), want{inApp: true}},
		// in Argus, elsewhere
		{"answer in another chat", inChat, note("task", "c2"), want{os: true, inApp: true}},
		{"background agent in another chat", inChat, note("task", "c9"), want{os: true, inApp: true}},
		{"approval in another chat", inChat, note("approval", "c2"), want{os: true, inApp: true}},
		{"the chat is loaded but Settings is on screen", with(func(s *screenState) { s.View = "settings" }), note("task", "c1"), want{os: true, inApp: true}},
		{"bot finished, its thread on screen", with(func(s *screenState) { s.View = "bots"; s.Bot = "juno" }), note("task", "bot:juno"), want{skip: true}},
		{"bot finished, another bot on screen", with(func(s *screenState) { s.View = "bots"; s.Bot = "nova" }), note("task", "bot:juno"), want{os: true, inApp: true}},
		{"bot finished, a chat on screen", inChat, note("task", "bot:juno"), want{os: true, inApp: true}},
		{"bot asks for an OK, its thread on screen", with(func(s *screenState) { s.Bot = "juno" }), note("approval", "bot:juno"), want{skip: true}},
		{"view not reported yet counts as the chat", with(func(s *screenState) { s.View = "" }), note("task", "c1"), want{skip: true}},
		// not in Argus
		{"another app in front", with(func(s *screenState) { s.Focused = false }), note("task", "c1"), want{os: true}},
		{"minimised", with(func(s *screenState) { s.Minimised = true }), note("task", "c1"), want{os: true}},
		{"hidden to the tray", with(func(s *screenState) { s.Visible = false }), note("task", "c1"), want{os: true}},
		{"hidden, a bot's question", with(func(s *screenState) { s.Visible = false }), note("approval", "bot:juno"), want{os: true}},
		{"unfocused, a job", with(func(s *screenState) { s.Focused = false }), note("job", ""), want{os: true}},
		// Desktop mode: the shell's toast is the notification while the user is in it
		{"desktop mode, another chat", with(func(s *screenState) { s.Desktop = true }), note("task", "c2"), want{inApp: true}},
		{"desktop mode, the chat on screen", with(func(s *screenState) { s.Desktop = true }), note("task", "c1"), want{skip: true}},
		{"desktop mode, another app in front", with(func(s *screenState) { s.Desktop = true; s.Focused = false }), note("task", "c2"), want{os: true}},
		// a test always reaches the system
		{"Send a test while in Argus", inChat, note("test", ""), want{os: true}},
	}
	for _, c := range cases {
		r := notifyRoute(c.st, c.n)
		if r.Skip != c.w.skip || r.OS != c.w.os || r.InApp != c.w.inApp {
			t.Errorf("%s: got skip=%v os=%v inApp=%v (%s), want %+v", c.name, r.Skip, r.OS, r.InApp, r.Why, c.w)
		}
		if !r.Skip && !r.OS && !r.InApp {
			t.Errorf("%s: dropped without a reason", c.name)
		}
	}
}

func TestNotifyDedupe(t *testing.T) {
	d := &dedupe{}
	t0 := time.Now()
	k := noteKey(notify.Note{Kind: "task", Chat: "c1", Title: "Argus finished", Body: "Done."})
	if !d.first(k, t0) || d.first(k, t0.Add(2*time.Second)) {
		t.Fatal("the same note within the window must show once")
	}
	if !d.first(noteKey(notify.Note{Kind: "task", Chat: "c2", Title: "Argus finished", Body: "Done."}), t0) {
		t.Fatal("the same words for another chat are another notification")
	}
	if !d.first(k, t0.Add(dedupeWindow+time.Second)) {
		t.Fatal("after the window it may show again")
	}
}

// ---------------- send, end to end, with a command method ----------------

type notifyRig struct {
	a      *App
	ran    string // file the command method appends each shown title to
	shown  []notify.Entry
	mu     sync.Mutex
	minimd bool
}

// notifyRig is an App with a cached command method (a shell line that records what it shows) and the window in
// front of the user on chat c1.
func newNotifyRig(t *testing.T) *notifyRig {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the recording method is a sh line")
	}
	home := t.TempDir()
	t.Setenv("ARGUS_HOME", home)
	r := &notifyRig{a: &App{}, ran: filepath.Join(home, "ran.txt")}
	c := notify.NewCache(time.Now())
	c.Choose(nil, "", []notify.Method{{Kind: "exec", Name: "rec", Argv: []string{"sh", "-c", `printf '%s\n' "$1" >> ` + r.ran, "sh", "{title}"}}}, nil)
	c.Save()
	nt.mu.Lock()
	oldCache := nt.cache
	nt.cache = c // what startNotify loads from notify.json
	nt.mu.Unlock()
	oldFocus, oldScreen, oldMin, oldTap, oldDedupe, oldDesk := winFocused.Load(), screenSeen.Load(), minimisedProbe, notifiedTap, noteDedupe, launchDesktop
	t.Cleanup(func() {
		nt.mu.Lock()
		nt.cache = oldCache
		nt.mu.Unlock()
		winFocused.Store(oldFocus)
		if oldScreen != nil {
			screenSeen.Store(oldScreen)
		} else {
			screenSeen.Store(screenReport{})
		}
		minimisedProbe, notifiedTap, noteDedupe, launchDesktop = oldMin, oldTap, oldDedupe, oldDesk
	})
	launchDesktop = false
	noteDedupe = &dedupe{}
	minimisedProbe = func(context.Context) bool { return r.minimd }
	notifiedTap = func(e notify.Entry) { r.mu.Lock(); r.shown = append(r.shown, e); r.mu.Unlock() }
	r.a.cur = &session{id: "c1"}
	r.a.sh.visible = true
	winFocused.Store(true)
	r.a.SetScreen("work", "")
	return r
}

func (r *notifyRig) ranTitles() []string {
	b, _ := os.ReadFile(r.ran)
	return strings.Fields(strings.ReplaceAll(string(b), " ", "_"))
}

func (r *notifyRig) last() notify.Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.shown) == 0 {
		return notify.Entry{}
	}
	return r.shown[len(r.shown)-1]
}

func TestNotifySendFollowsTheWindow(t *testing.T) {
	r := newNotifyRig(t)
	a := r.a
	send := func(kind, chat, title string) notify.Entry {
		t.Helper()
		e, err := a.send(notify.Note{Kind: kind, Chat: chat, Title: title, Body: "body " + title})
		if err != nil {
			t.Fatalf("%s: %v", title, err)
		}
		return e
	}

	// Looking at the chat: nothing anywhere.
	if e := send("task", "c1", "watched"); e.Method != "seen" || len(r.ranTitles()) != 0 || len(r.shown) != 0 {
		t.Fatalf("in front of the user: nothing should show, got %+v ran %v", e, r.ranTitles())
	}
	// Another app in front.
	winFocused.Store(false)
	if e := send("task", "c1", "away"); e.Method != "rec" || e.InApp || strings.Join(r.ranTitles(), ",") != "away" {
		t.Fatalf("unfocused: the system notification, got %+v ran %v", e, r.ranTitles())
	}
	if h := notify.History(); len(h) != 1 || h[0].Title != "away" {
		t.Fatalf("history: %+v", h)
	}
	winFocused.Store(true)
	// Minimised (focus can stay with a minimised window on some systems).
	r.minimd = true
	if e := send("task", "c1", "minimised"); e.Method != "rec" || e.InApp {
		t.Fatalf("minimised: the system notification, got %+v", e)
	}
	r.minimd = false
	// Hidden to the tray.
	a.sh.visible = false // HideWindow without a window: what it records
	if e := send("approval", "c1", "tray"); e.Method != "rec" {
		t.Fatalf("hidden: the system notification, got %+v", e)
	}
	a.sh.visible = true
	// In Argus, another chat: the system notification and the in-app toast.
	if e := send("task", "c2", "elsewhere"); e.Method != "rec" || !e.InApp || !r.last().InApp || r.last().Chat != "c2" {
		t.Fatalf("another chat: system + toast, got %+v / %+v", e, r.last())
	}
	// In Argus, a job: the toast only.
	before := len(r.ranTitles())
	if e := send("job", "", "jobdone"); e.Method != "in-app" || !e.InApp || len(r.ranTitles()) != before {
		t.Fatalf("a job while in Argus: toast only, got %+v", e)
	}
	// Settings on screen: the chat's answer isn't in front of the user.
	a.SetScreen("settings", "")
	if e := send("task", "c1", "settings"); e.Method != "rec" || !e.InApp {
		t.Fatalf("settings: system + toast, got %+v", e)
	}
	a.SetScreen("work", "")
	// The same notification twice.
	before = len(r.ranTitles())
	winFocused.Store(false)
	send("task", "c1", "twice")
	if e := send("task", "c1", "twice"); e.Method != "duplicate" || len(r.ranTitles()) != before+1 {
		t.Fatalf("the same note twice: once, got %+v ran %v", e, r.ranTitles())
	}
	want := "away,minimised,tray,elsewhere,settings,twice"
	if got := strings.Join(r.ranTitles(), ","); got != want {
		t.Fatalf("system notifications: %s, want %s", got, want)
	}
}

func TestNotifySendRespectsSettings(t *testing.T) {
	r := newNotifyRig(t)
	a := r.a
	a.prefs.Notify.Off = true
	winFocused.Store(false)
	if _, err := a.send(notify.Note{Kind: "task", Chat: "c1", Title: "off"}); err == nil || len(r.ranTitles()) != 0 {
		t.Fatal("notifications off: no system notification, and the caller is told")
	}
	winFocused.Store(true)
	if e, err := a.send(notify.Note{Kind: "task", Chat: "c2", Title: "offin"}); err != nil || e.Method != "in-app" || len(r.ranTitles()) != 0 {
		t.Fatalf("off, but the user is in Argus: the window's own toast still shows, got %+v %v", e, err)
	}
	a.prefs.Notify.Off = false
	a.prefs.Notify.NoTasks = true
	winFocused.Store(false)
	if _, err := a.send(notify.Note{Kind: "task", Chat: "c1", Title: "notask"}); err == nil {
		t.Fatal("no task notifications: a finished chat stays quiet")
	}
	if _, err := a.send(notify.Note{Kind: "approval", Chat: "c1", Title: "approve"}); err != nil {
		t.Fatalf("an approval still notifies: %v", err)
	}
	if _, err := a.send(notify.Note{Kind: "test", Title: "test"}); err != nil {
		t.Fatalf("a test still notifies: %v", err)
	}
	if got := strings.Join(r.ranTitles(), ","); got != "approve,test" {
		t.Fatalf("shown: %s", got)
	}
}

// The system method fails and has no fallback: the error is recorded, and a user who is in Argus still sees it.
func TestNotifySendFailureStillToasts(t *testing.T) {
	r := newNotifyRig(t)
	c := notify.NewCache(time.Now())
	c.Choose(nil, "", []notify.Method{{Kind: "exec", Name: "broken", Argv: []string{"false"}}}, nil)
	c.Save()
	nt.mu.Lock()
	nt.cache = c
	nt.mu.Unlock()
	e, err := r.a.send(notify.Note{Kind: "task", Chat: "c2", Title: "lost"})
	if err == nil || e.Err == "" || !e.InApp || !r.last().InApp {
		t.Fatalf("a failing method: error recorded and the toast shows, got %+v %v", e, err)
	}
}

// ---------------- the events that notify ----------------

func TestAfterTurnNotes(t *testing.T) {
	var got []notify.Note
	old := afterTurnTap
	afterTurnTap = func(n notify.Note) { got = append(got, n) }
	t.Cleanup(func() { afterTurnTap = old })
	a := &App{}
	started := time.Now().Add(-10 * time.Second)

	s := &session{id: "c1", hist: []llm.Message{{Role: "user", Content: "deploy"}, {Role: "assistant", Content: "**Deployed** to `staging`."}}}
	a.afterTurn(s, started)
	if len(got) != 1 || got[0].Kind != "task" || got[0].Title != "Argus finished" || got[0].Body != "Deployed to staging ." || got[0].Chat != "c1" {
		t.Fatalf("finished: %+v", got)
	}
	a.afterTurn(s, time.Now())
	if len(got) != 1 {
		t.Fatal("a turn under three seconds was watched: no note")
	}
	// The turn failed: say so, not the previous answer.
	a.temit(s, "error", map[string]any{"message": "Argus Cloud is unreachable.", "kind": "model"})
	a.afterTurn(s, started)
	if len(got) != 2 || got[1].Kind != "error" || !strings.Contains(got[1].Title, "couldn't finish") || got[1].Body != "Argus Cloud is unreachable." || got[1].Urgency != "critical" {
		t.Fatalf("failed: %+v", got[1:])
	}
	// An error from an earlier turn doesn't mark the next one.
	a.mu.Lock()
	s.errAt = time.Now().Add(-time.Minute)
	a.mu.Unlock()
	a.afterTurn(s, time.Now().Add(-4*time.Second))
	if got[len(got)-1].Kind != "task" {
		t.Fatalf("an old error leaked into a later turn: %+v", got[len(got)-1])
	}
	// A private chat never shows its words.
	p := &session{id: privatePrefix + "x", hist: []llm.Message{{Role: "assistant", Content: "the secret plan"}}}
	a.afterTurn(p, started)
	if b := got[len(got)-1].Body; strings.Contains(b, "secret") {
		t.Fatalf("private words in a notification: %q", b)
	}
	p.err, p.errAt = "the secret plan failed", time.Now()
	a.afterTurn(p, started)
	if b := got[len(got)-1].Body; strings.Contains(b, "secret") {
		t.Fatalf("private words in a failure notification: %q", b)
	}
}

func TestNeedsYouNotes(t *testing.T) {
	var got []notify.Note
	old := needsYouTap
	needsYouTap = func(n notify.Note) { got = append(got, n) }
	t.Cleanup(func() { needsYouTap = old })
	a := &App{}
	a.needsYou("c1", "Argus needs your OK", cardLine("Run this command?", "rm -rf build\n  && make"))
	a.needsYou(privatePrefix+"p", "Argus needs your OK", cardLine("Delete notes.txt?", "notes.txt"))
	if len(got) != 2 || got[0].Kind != "approval" || got[0].Urgency != "critical" || got[0].Body != "Run this command: rm -rf build && make" || got[0].Chat != "c1" {
		t.Fatalf("approval: %+v", got)
	}
	if strings.Contains(got[1].Body, "notes") {
		t.Fatalf("a private chat's card in a notification: %q", got[1].Body)
	}
	if cardLine("", "") != "" || cardLine("Install ffmpeg?", "") != "Install ffmpeg?" || cardLine("", "x") != "x" {
		t.Fatal("cardLine edges")
	}
}

// The main chat's approval card notifies as it shows (the turn waits on the user).
func TestApprovalCardNotifies(t *testing.T) {
	var got []notify.Note
	old, oldHook := needsYouTap, pureConfirmHook
	needsYouTap = func(n notify.Note) { got = append(got, n) }
	pureConfirmHook = nil
	t.Cleanup(func() { needsYouTap, pureConfirmHook = old, oldHook })
	a := &App{pending: map[string]chan int{}}
	a.cur = &session{id: "c4"}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // the card folds at once: only the notification is checked here
	if v := a.pureChoiceWith(ctx, "Run this command?", "make deploy", "", "", nil); v != 0 {
		t.Fatalf("a cancelled card answers no, got %d", v)
	}
	if len(got) != 1 || got[0].Chat != "c4" || !strings.Contains(got[0].Body, "make deploy") || got[0].Kind != "approval" {
		t.Fatalf("approval notification: %+v", got)
	}
}

// A Cloud or background final that lands in another chat while the user is in Argus is not lost: Seen is per chat.
func TestFinalSeenPerChat(t *testing.T) {
	r := newNotifyRig(t)
	var sent []string
	n := &bgrun.Notifier{Focused: r.a.windowFocused, Seen: r.a.seenNow, Send: func(chat, _ string) { sent = append(sent, chat) }}
	n.Land("run1", "c1", bgrun.Final{})
	n.Land("run2", "c2", bgrun.Final{})
	n.Land("run2", "c2", bgrun.Final{})
	if strings.Join(sent, ",") != "c2" {
		t.Fatalf("the chat on screen: no note; another chat: one note, once; got %v", sent)
	}
	winFocused.Store(false)
	n.Land("run3", "c1", bgrun.Final{})
	if strings.Join(sent, ",") != "c2,c1" {
		t.Fatalf("unfocused: the chat on screen notifies too; got %v", sent)
	}
}

// A bot's thread on screen, focused: its finished task doesn't notify; another view does.
func TestBotAwayIsPerThread(t *testing.T) {
	r := newNotifyRig(t)
	a := r.a
	a.SetScreen("bots", "juno")
	if botAppHidden(a, "juno") {
		t.Fatal("juno's thread is on screen")
	}
	if !botAppHidden(a, "nova") {
		t.Fatal("nova's thread isn't")
	}
	a.SetScreen("work", "")
	if !botAppHidden(a, "juno") {
		t.Fatal("a chat is on screen, not juno")
	}
}

// A background job: a bot's opens its thread, Argus's the chat that is open; short ones don't notify.
func TestJobDoneNotes(t *testing.T) {
	r := newNotifyRig(t)
	a := r.a
	winFocused.Store(false)
	a.convID = "c1"
	a.jobDone(1, "npm run dev", "", 0, 5)
	if len(r.shown) != 0 {
		t.Fatal("a job under 30 s: no note")
	}
	a.jobDone(2, "npm   run build", "", 2, 95)
	a.jobDone(3, "python serve.py", "bot:juno", 0, 120)
	if len(r.shown) != 2 {
		t.Fatalf("notes: %+v", r.shown)
	}
	if e := r.shown[0]; e.Chat != "c1" || e.Kind != "job" || e.Urgency != "critical" || !strings.Contains(e.Title, "failed (exit 2)") || !strings.HasPrefix(e.Body, "npm run build · 1m35s") {
		t.Fatalf("Argus's job: %+v", e)
	}
	if e := r.shown[1]; e.Chat != "bot:juno" || e.Urgency != "normal" {
		t.Fatalf("a bot's job: %+v", e)
	}
	// A job tagged with the chat it started in (pure-mode tools) opens that chat, not the one open now.
	a.jobDone(4, "go test ./...", pureJobOwner(&session{id: "c9"}), 0, 60)
	if len(r.shown) != 3 || r.shown[2].Chat != "c9" {
		t.Fatalf("a chat's job: %+v", r.shown)
	}
}

// ---------------- clicks ----------------

func TestNotificationClickTarget(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	notify.Record(notify.Entry{Note: notify.Note{ID: "n1", Kind: "task", Chat: "c5"}, At: time.Now()})
	notify.Record(notify.Entry{Note: notify.Note{ID: "n2", Kind: "suggest", Title: "Build failed"}, At: time.Now()})
	click := func(info map[string]any) noteClick {
		return clickTarget(wr.NotificationResult{Response: wr.NotificationResponse{ID: "x", ActionIdentifier: "DEFAULT_ACTION", UserInfo: info}})
	}
	if c := click(map[string]any{"note": "n1", "kind": "task", "chat": "c5"}); c.chat != "c5" || c.suggest || !c.found {
		t.Fatalf("a chat's notification opens that chat: %+v", c)
	}
	if h := notify.History(); !h[1].Clicked {
		t.Fatal("the click is recorded")
	}
	if c := click(map[string]any{"note": "n1"}); c.chat != "c5" {
		t.Fatalf("no chat in the payload: from the history, got %+v", c)
	}
	if c := click(map[string]any{"note": "n9", "chat": "bot:juno"}); c.chat != "bot:juno" || c.found {
		t.Fatalf("a bot's notification opens its thread, even when the history was cleared: %+v", c)
	}
	if c := click(map[string]any{"note": "n2"}); !c.suggest {
		t.Fatal("a suggestion opens the orb")
	}
	if c := clickTarget(wr.NotificationResult{Error: os.ErrInvalid}); c.chat != "" || c.suggest {
		t.Fatalf("an unreadable click opens just the window: %+v", c)
	}
}

// The Windows command toast carries the same click payload the native toasts do, so Wails decodes a click on it into
// the right chat; nothing but base64 goes into the XML and the PowerShell string.
func TestWindowsCommandToastPayload(t *testing.T) {
	n := notify.Note{ID: "n7", Kind: "job", Chat: "c3", Title: "It's <done>", Body: `"ok" & 'fine'`}
	raw := notify.LaunchArg(n)
	if strings.ContainsAny(raw, `<>&"' `) {
		t.Fatalf("launch arg must be plain base64: %q", raw)
	}
	b, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		t.Fatal(err)
	}
	var p struct {
		Action  string `json:"action"`
		Payload struct {
			ID   string         `json:"id"`
			Data map[string]any `json:"data"`
		} `json:"payload"`
	}
	if json.Unmarshal(b, &p) != nil || p.Action != "DEFAULT_ACTION" || p.Payload.ID != "n7" || p.Payload.Data["chat"] != "c3" || p.Payload.Data["note"] != "n7" {
		t.Fatalf("payload: %s", b)
	}
}

// The same-note window never swallows "Send a test" pressed twice, or a second identical approval: each is a new
// card the work is blocked on.
func TestNotifyDedupeSparesTestsAndApprovals(t *testing.T) {
	r := newNotifyRig(t)
	a := r.a
	winFocused.Store(false)
	for i := 0; i < 2; i++ {
		if e, err := a.send(notify.Note{Kind: "test", Title: "test"}); err != nil || e.Method != "rec" {
			t.Fatalf("test %d: %+v %v", i, e, err)
		}
		if e, err := a.send(notify.Note{Kind: "approval", Chat: "c1", Title: "approve", Body: "Run this command?: npm test"}); err != nil || e.Method != "rec" {
			t.Fatalf("approval %d: %+v %v", i, e, err)
		}
	}
	if got := strings.Join(r.ranTitles(), ","); got != "test,approve,test,approve" {
		t.Fatalf("shown: %s", got)
	}
	if e, _ := a.send(notify.Note{Kind: "task", Chat: "c1", Title: "done"}); e.Method != "rec" {
		t.Fatalf("first task: %+v", e)
	}
	if e, _ := a.send(notify.Note{Kind: "task", Chat: "c1", Title: "done"}); e.Method != "duplicate" {
		t.Fatalf("other kinds still show once: %+v", e)
	}
}
