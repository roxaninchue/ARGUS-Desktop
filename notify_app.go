package main

// Native notifications: probe once, cache the working method in ~/.argus/notify.json,
// then every notification is a template fill. Clicks open Argus on the related chat
// (a suggestion opens it with the suggestion's card).

import (
	"context"
	"errors"
	"fmt"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	wr "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/lacksonkapapahue/argus-desktop/internal/notify"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// NotifyPrefs live in desktop.json under "notify". Zero values are the defaults.
type NotifyPrefs struct {
	Off       bool   `json:"off,omitempty"`        // no notifications at all
	NoTasks   bool   `json:"no_tasks,omitempty"`   // don't tell me when a chat or background job finishes
	NoJobs    bool   `json:"no_jobs,omitempty"`    // don't tell me when a scheduled job runs
	Proactive bool   `json:"proactive,omitempty"`  // screen-aware suggestions (opt-in)
	Every     int    `json:"every,omitempty"`      // minutes between suggestion checks (default 10)
	MaxHour   int    `json:"max_hour,omitempty"`   // suggestions per hour at most (default 3)
	QuietFrom string `json:"quiet_from,omitempty"` // quiet hours start, default 22:00
	QuietTo   string `json:"quiet_to,omitempty"`   // quiet hours end, default 08:00
	NoQuiet   bool   `json:"no_quiet,omitempty"`   // no quiet hours
}

func (p NotifyPrefs) every() time.Duration {
	if p.Every <= 0 {
		return 10 * time.Minute
	}
	if p.Every < 5 {
		return 5 * time.Minute
	}
	return time.Duration(p.Every) * time.Minute
}

func (p NotifyPrefs) maxHour() int {
	if p.MaxHour <= 0 {
		return 3
	}
	return p.MaxHour
}

func (p NotifyPrefs) quiet() (string, string) {
	if p.NoQuiet {
		return "", ""
	}
	f, t := p.QuietFrom, p.QuietTo
	if f == "" {
		f = "22:00"
	}
	if t == "" {
		t = "08:00"
	}
	return f, t
}

// NotifyView is what Settings and Doctor show.
type NotifyView struct {
	Prefs    NotifyPrefs    `json:"prefs"`
	Quiet    [2]string      `json:"quiet"`
	Method   string         `json:"method"`   // e.g. "Windows toast"
	Kind     string         `json:"kind"`     // native | exec | ""
	Clicks   bool           `json:"clicks"`   // a click opens Argus
	Fallback string         `json:"fallback"` // the command method scheduled jobs use
	Probed   string         `json:"probed"`
	Missing  []string       `json:"missing,omitempty"`
	LastErr  string         `json:"last_error,omitempty"`
	History  []notify.Entry `json:"history"`
	Watch    string         `json:"watch"` // what the suggestion watcher is doing
}

type notifier struct {
	mu        sync.Mutex
	cache     *notify.Cache
	nativeOK  bool
	nativeErr string
	inited    bool
	tool      []time.Time // recent notify-tool sends (rate limit)
}

var nt = &notifier{}

// theApp is the running app, for tool handlers and callbacks.
var theApp *App

// startNotify runs at the end of startup.
func (a *App) startNotify() {
	theApp = a
	notify.WriteIcon(icon)
	tools.OnJobDone = a.jobDone
	go func() {
		a.initNative()
		nt.mu.Lock()
		c := notify.Load()
		nt.cache = c
		nt.mu.Unlock()
		if c == nil && probeAtStartup(runtime.GOOS) {
			a.probeNotify() // first run: work out the method once and cache it (macOS waits: its probe prompts)
		}
	}()
	a.startVision()
	go a.watchLoop()
}

func (a *App) initNative() {
	nt.mu.Lock()
	defer nt.mu.Unlock()
	if nt.inited || !uiCtx(a.ctx) {
		return
	}
	nt.inited = true
	defer func() {
		if r := recover(); r != nil {
			nt.nativeOK, nt.nativeErr = false, fmt.Sprint("native notifications crashed: ", r)
		}
	}()
	prepareNativeNotify()
	if err := wr.InitializeNotifications(a.ctx); err != nil {
		nt.nativeErr = err.Error()
		return
	}
	watchNotifyActions()
	wr.OnNotificationResponse(a.ctx, a.notificationClicked)
	nt.nativeOK = true
}

// uiCtx: ctx is the context Wails gave the app (runtime calls with any other context end the process).
func uiCtx(ctx context.Context) bool { return ctx != nil && ctx.Value("frontend") != nil }

// nativeName is the in-process method on this OS.
func nativeName() string {
	switch runtime.GOOS {
	case "windows":
		return "Windows toast"
	case "darwin":
		return "macOS Notification Center"
	}
	return "D-Bus notifications"
}

// probeNotify finds the best working method and caches it with its call template.
func (a *App) probeNotify() *notify.Cache {
	a.initNative()
	c := notify.NewCache(time.Now())
	nt.mu.Lock()
	nativeOK, nativeErr := nt.nativeOK, nt.nativeErr
	nt.mu.Unlock()
	name := nativeName()
	if nativeOK {
		switch runtime.GOOS {
		case "linux":
			// Something must own org.freedesktop.Notifications (mako, dunst, swaync, GNOME Shell, KDE…).
			if server, err := notifyServer(); err != nil {
				nativeOK = false
				nativeErr = "no notification daemon is running (GNOME and KDE have one built in; on Hyprland or sway start mako, dunst or swaync)"
			} else if server != "" {
				name += " · " + server
			}
		case "darwin":
			ok, err := wr.CheckNotificationAuthorization(a.ctx)
			if err == nil && !ok {
				ok, err = wr.RequestNotificationAuthorization(a.ctx) // macOS asks once
			}
			if err != nil || !ok {
				nativeOK = false
				nativeErr = "Notifications are off for " + brand.NAME + " in System Settings › Notifications"
				if err != nil {
					nativeErr = err.Error()
				}
			}
		}
	}
	execs, missing := notify.ExecCandidates()
	var native *notify.Method
	if nativeOK {
		native = &notify.Method{Kind: "native", Name: name, Clicks: true}
	} else {
		nativeErr = nativeName() + ": " + orStr(nativeErr, "not available")
	}
	c.Choose(native, nativeErr, execs, missing)
	c.Save()
	nt.mu.Lock()
	nt.cache = c
	nt.mu.Unlock()
	return c
}

func notifyServer() (string, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return "", err
	}
	defer conn.Close()
	var name, vendor, version, spec string
	err = conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications").
		Call("org.freedesktop.Notifications.GetServerInformation", 0).Store(&name, &vendor, &version, &spec)
	if err != nil {
		return "", err
	}
	return name, nil
}

func (a *App) notifyCache() *notify.Cache {
	nt.mu.Lock()
	c := nt.cache
	nt.mu.Unlock()
	if c == nil {
		c = a.probeNotify()
	}
	return c
}

// send shows a notification where the user will see it (notifyRoute, notify_route.go): nothing when what it is about
// is on screen, an in-app toast when the user is in Argus but elsewhere, a system notification when they aren't in
// Argus (or are, but it belongs to another chat, so it stays in the OS list too). Notifications off (Settings, or
// the notify permission denied) stop the system notification only; the in-app toast is part of the window.
func (a *App) send(n notify.Note) (notify.Entry, error) {
	e := notify.Entry{At: time.Now()}
	n.Clean()
	r := notifyRoute(a.screenNow(), n)
	if r.Skip {
		e.Note, e.Method = n, "seen"
		return e, nil
	}
	if dedupes(n.Kind) && !noteDedupe.first(noteKey(n), e.At) {
		e.Note, e.Method = n, "duplicate"
		return e, nil
	}
	n.ID = newID()
	e.Note = n
	var blocked error
	switch {
	case a.prefs.Notify.Off:
		blocked = errors.New("notifications are off in Settings › Notifications")
	case notifyDenied(a.prefs, n.Kind):
		blocked = errors.New("you chose no desktop notifications; it's waiting in Chat")
	case a.prefs.Notify.NoTasks && (n.Kind == "task" || n.Kind == "job"):
		blocked = errors.New("you chose no notifications when a chat or background job finishes")
	}
	if r.InApp && (!r.OS || blocked != nil || launchDesktop) {
		// In Argus: the toast is the notification (the shell's own in Desktop mode, from the "notified" event).
		e.Method, e.InApp = "in-app", true
		if launchDesktop {
			e.Method = "shell"
		}
		notify.Record(e)
		a.emitNotified(e)
		return e, nil
	}
	if blocked != nil {
		return e, blocked
	}
	e.InApp = r.InApp
	c := a.notifyCache()
	err := a.sendWith(c.Primary, n)
	if err != nil {
		// The cached method stopped working: probe again once, then try the command fallback.
		c = a.probeNotify()
		if err = a.sendWith(c.Primary, n); err != nil && c.Fallback != nil && c.Fallback != c.Primary {
			err = a.sendWith(c.Fallback, n)
			e.Method = c.Fallback.Name
		}
		if err != nil {
			c.LastErr = err.Error()
			c.Save()
		}
	}
	if e.Method == "" && c.Primary != nil {
		e.Method = c.Primary.Name
	}
	if err != nil {
		e.Err = err.Error()
		e.InApp = a.screenNow().present() // the system couldn't show it: the toast still can
	}
	notify.Record(e)
	a.emitNotified(e)
	return e, err
}

// emitNotified tells the window (history, the shell's bell, the in-app toast).
func (a *App) emitNotified(e notify.Entry) {
	if notifiedTap != nil {
		notifiedTap(e)
	}
	if uiCtx(a.ctx) {
		wr.EventsEmit(a.ctx, "notified", e)
	}
}

// notifiedTap lets tests see what reached the window.
var notifiedTap func(notify.Entry)

// inShellNotify: this launch is the desktop shell and the user is in it, so the shell's own toast is the
// notification. "Send a test" in Settings still goes to the system, since that is what it tests.
func (a *App) inShellNotify(n notify.Note) bool {
	if !launchDesktop {
		return false
	}
	return notifyRoute(a.screenNow(), n).InApp
}

func (a *App) sendWith(m *notify.Method, n notify.Note) error {
	if m == nil {
		return errors.New("no way to show notifications was found on this computer")
	}
	if m.Kind == "native" {
		if !uiCtx(a.ctx) {
			return errors.New("the app isn't ready")
		}
		data := map[string]any{"kind": n.Kind, "note": n.ID}
		if n.Chat != "" {
			data["chat"] = n.Chat
		}
		return wr.SendNotification(a.ctx, wr.NotificationOptions{ID: n.ID, Title: n.Title, Body: n.Body, Data: data})
	}
	return notify.RunExec(*m, n)
}

// notificationClicked: open Argus on the related chat or bot thread, or with the suggestion's card.
func (a *App) notificationClicked(res wr.NotificationResult) {
	t := clickTarget(res)
	if !uiCtx(a.ctx) {
		return
	}
	if !notificationWasClicked() {
		return // dismissed, not clicked (Linux reports both the same way): leave the user where they are
	}
	if t.suggest {
		a.ShowMain()
		if t.found {
			wr.EventsEmit(a.ctx, "suggest", t.entry)
		}
		return
	}
	a.ShowMain()
	if t.chat != "" {
		wr.EventsEmit(a.ctx, "open_chat", t.chat)
	}
}

// noteClick is what a click on a notification opens.
type noteClick struct {
	suggest bool         // a suggestion: the window, with its card
	chat    string       // the chat ("bot:<id>" a bot's thread) to open; "" = just the window
	entry   notify.Entry // the history entry, when found
	found   bool
}

// clickTarget reads a click: the chat from the notification's data, else from the history entry. A click whose
// payload couldn't be read (a toast from an older build, one a command sent) still opens the window.
func clickTarget(res wr.NotificationResult) noteClick {
	if res.Error != nil {
		return noteClick{}
	}
	r := res.Response
	id := r.ID
	if s, _ := r.UserInfo["note"].(string); s != "" {
		id = s
	}
	var t noteClick
	t.entry, t.found = notify.Mark(id, true)
	t.chat, _ = r.UserInfo["chat"].(string)
	kind, _ := r.UserInfo["kind"].(string)
	if t.found && t.chat == "" {
		t.chat = t.entry.Chat
	}
	t.suggest = kind == "suggest" || (t.found && t.entry.Kind == "suggest")
	return t
}

// ---------------- events that notify ----------------

var mdRe = regexp.MustCompile("(?s)```.*?```|:::card[^\n]*|:::|[*_`#>]+")

// afterTurn tells the user an answer is ready, or that the turn failed, when they aren't looking at that chat:
// another app in front, Argus minimised or hidden, or another chat or view on screen (notifyRoute). A turn that
// took under three seconds was watched, or close enough.
func (a *App) afterTurn(s *session, started time.Time) {
	if !uiCtx(a.ctx) && afterTurnTap == nil {
		return
	}
	if time.Since(started) < 3*time.Second {
		return
	}
	a.mu.Lock()
	conv, text, failed := s.id, "", ""
	if !s.errAt.Before(started) {
		failed = s.err
	}
	for i := len(s.hist) - 1; i >= 0; i-- {
		if s.hist[i].Role == "assistant" && strings.TrimSpace(s.hist[i].Content) != "" {
			text = s.hist[i].Content
			break
		}
	}
	a.mu.Unlock()
	n := turnNote(conv, text, failed)
	if afterTurnTap != nil {
		afterTurnTap(n)
		return
	}
	_, _ = a.send(n)
}

// afterTurnTap lets tests see the note afterTurn sends.
var afterTurnTap func(notify.Note)

// turnNote is the notification for a turn that ended in chat conv with answer text, or with the error failed.
func turnNote(conv, text, failed string) notify.Note {
	if failed != "" {
		body := clipStr(strings.Join(strings.Fields(failed), " "), 200)
		if isPrivate(conv) {
			body = "Open your private chat to see what went wrong."
		}
		return notify.Note{Title: brand.NAME + " couldn't finish", Body: body, Kind: "error", Chat: conv, Urgency: "critical"}
	}
	body := strings.Join(strings.Fields(mdRe.ReplaceAllString(text, " ")), " ")
	if isPrivate(conv) {
		body = brand.NAME + " answered in your private chat." // never the words themselves
	}
	if body == "" {
		body = "Your answer is ready."
	}
	return notify.Note{Title: brand.NAME + " finished", Body: body, Kind: "task", Chat: conv}
}

// agentElsewhere: a background agent finished in a chat that isn't open. In Argus it's a toast that opens that
// chat; outside Argus a system notification that does the same.
func (a *App) agentElsewhere(handle, conv string) {
	_, _ = a.send(notify.Note{Title: "Background agent finished", Body: "Agent " + handle + " finished its task. Open the chat for its report.", Kind: "task", Chat: conv})
}

// needsYou: an approval card or a question is waiting on the user (main chat, a background agent, a bot). The turn
// or agent is blocked until they answer, so this always tells them unless the card is in front of them.
func (a *App) needsYou(chat, title, body string) {
	if !uiCtx(a.ctx) && needsYouTap == nil {
		return
	}
	n := notify.Note{Title: title, Body: body, Kind: "approval", Chat: chat, Urgency: "critical"}
	if isPrivate(chat) {
		n.Body = "Open your private chat to answer."
	}
	if needsYouTap != nil {
		needsYouTap(n)
		return
	}
	go func() { _, _ = a.send(n) }() // never hold the card up: the system notification can take a moment
}

// cardLine is an approval card as one notification line: its title, then what it is about.
func cardLine(title, detail string) string {
	title = strings.TrimSpace(title)
	detail = strings.Join(strings.Fields(detail), " ")
	switch {
	case title == "":
		return clipStr(detail, 200)
	case detail == "":
		return title
	}
	return clipStr(strings.TrimRight(title, " ?:")+": "+detail, 200)
}

// agentConv is the chat a background agent belongs to ("" when it's gone).
func (a *App) agentConv(handle string) string {
	if a.agents == nil {
		return ""
	}
	v, _ := a.agents.Get(handle)
	return v.Conv
}

// needsYouTap lets tests see approval notifications.
var needsYouTap func(notify.Note)

// jobDone: a background job (server, build, watcher) ended after a while. A bot's job opens its thread, a job
// tagged with its chat ("chat:<id>") that chat; any other opens the chat that was open when it ended.
func (a *App) jobDone(id int, cmd, owner string, code int, took float64) {
	a.jobBackToChat(id, owner) // the chat that started it hears how it ended (job_result.go)
	if took < 30 {
		return
	}
	conv := owner
	if c, ok := strings.CutPrefix(owner, "chat:"); ok {
		conv = c // a job the pure-mode tools started keeps its chat (pureJobOwner)
	} else if !strings.HasPrefix(conv, "bot:") {
		a.mu.Lock()
		conv = a.convID
		a.mu.Unlock()
	}
	title := "Background job finished"
	if code != 0 {
		title = fmt.Sprintf("Background job failed (exit %d)", code)
	}
	cmd = strings.Join(strings.Fields(cmd), " ")
	_, _ = a.send(notify.Note{Title: title, Body: fmt.Sprintf("%s · %s", clipStr(cmd, 120), (time.Duration(took) * time.Second).String()), Kind: "job", Chat: conv, Urgency: map[bool]string{true: "normal", false: "critical"}[code == 0]})
}

func clipStr(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// ---------------- the notify tool ----------------

func init() {
	tools.Register("notify", "Show a native notification on this computer (instant; the method is cached). Only for something the user needs to know when they're not looking at "+brand.NAME+": a long task finished, something failed, a reminder they asked for. Never for greetings or small talk.",
		[][3]string{{"title", "string", "Short title (max ~60 chars)"}, {"body", "string", "One or two sentences"}},
		[]string{"title", "body"}, func(e *tools.Env, args map[string]any) string {
			a := theApp
			if a == nil {
				return "Error: notifications aren't available here."
			}
			nt.mu.Lock()
			var recent []time.Time
			for _, t := range nt.tool {
				if time.Since(t) < time.Hour {
					recent = append(recent, t)
				}
			}
			if len(recent) >= 10 {
				nt.tool = recent
				nt.mu.Unlock()
				return "Not sent: already 10 notifications this hour. Tell the user in the chat instead."
			}
			nt.tool = append(recent, time.Now())
			nt.mu.Unlock()
			a.mu.Lock()
			conv := a.convID
			a.mu.Unlock()
			en, err := a.send(notify.Note{Title: tools.ArgS(args, "title"), Body: tools.ArgS(args, "body"), Kind: "tool", Chat: conv})
			if err != nil {
				return "Error: the notification couldn't be shown: " + err.Error()
			}
			return "Notification shown via " + en.Method + "."
		})
}

// ---------------- UI ----------------

func (a *App) notifyView(withHistory bool) NotifyView {
	v := NotifyView{Prefs: a.prefs.Notify}
	f, t := a.prefs.Notify.quiet()
	v.Quiet = [2]string{f, t}
	nt.mu.Lock()
	c := nt.cache
	nt.mu.Unlock()
	if c != nil {
		if c.Primary != nil {
			v.Method, v.Kind, v.Clicks = c.Primary.Name, c.Primary.Kind, c.Primary.Clicks
		}
		if c.Fallback != nil {
			v.Fallback = c.Fallback.Name
		}
		v.Probed = c.Probed.Format("Jan 2 15:04")
		v.Missing = c.Tried
		v.LastErr = c.LastErr
	}
	if withHistory {
		v.History = notify.History()
		if len(v.History) > 40 {
			v.History = v.History[:40]
		}
	}
	v.Watch = watchState()
	return v
}

// NotifyStatus is Settings › Notifications.
func (a *App) NotifyStatus() NotifyView { a.waitReady(); return a.notifyView(true) }

// ProbeNotify works out the notification method again (Detect again / onboarding).
func (a *App) ProbeNotify() NotifyView { a.probeNotify(); return a.notifyView(true) }

// TestNotify sends a test notification; "" or the error.
func (a *App) TestNotify() string {
	_, err := a.send(notify.Note{Title: brand.NAME + " notifications work", Body: "This is how " + brand.NAME + " will tell you when something needs you.", Kind: "test"})
	if err != nil {
		return err.Error()
	}
	return ""
}

// SetNotifyPrefs saves Settings › Notifications.
func (a *App) SetNotifyPrefs(p NotifyPrefs) NotifyView {
	if p.MaxHour > 10 {
		p.MaxHour = 10
	}
	if p.Every > 120 {
		p.Every = 120
	}
	a.setPrefs(func(pr *Prefs) { pr.Notify = p })
	kickWatch()
	return a.notifyView(true)
}

func (a *App) NotifyHistory() []notify.Entry { return notify.History() }
func (a *App) ClearNotifyHistory()           { notify.ClearHistory() }

// SuggestionAction: the user accepted (true) or dismissed a suggestion. Dismissals back off.
func (a *App) SuggestionAction(id string, accept bool) {
	notify.Mark(id, accept)
}

// notifyCheck is Doctor's line.
func (a *App) notifyCheck() Check {
	if a.prefs.Notify.Off {
		return Check{Name: "Notifications", OK: true, Detail: "Off (Settings › Notifications)"}
	}
	c := a.probeNotify()
	if c.Primary == nil {
		return Check{Name: "Notifications", OK: false, Detail: "No way to show notifications was found: " + strings.Join(c.Tried, "; ")}
	}
	d := c.Primary.Name + " · cached in ~/.argus/notify.json"
	if !c.Primary.Clicks {
		d += " · clicks don't open " + brand.NAME
	}
	if c.Primary.Kind != "native" && len(c.Tried) > 0 {
		d += " (" + c.Tried[0] + ")"
	}
	return Check{Name: "Notifications", OK: true, Detail: d}
}
