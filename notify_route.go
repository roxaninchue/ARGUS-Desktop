package main

// Where a notification goes. One pure decision (notifyRoute) for every event that tells the user something:
// a finished answer, a background agent, a bot, a job, an approval or question waiting on them, a failure.
//
//   - The user is looking at it (Argus focused, not minimised, the chat or bot it belongs to on screen): nothing.
//     The answer or the card is already in front of them.
//   - The user is in Argus but somewhere else (another chat, another bot, Settings): an in-app toast that opens
//     where it came from, and a system notification too, so it is still in the OS notification list later.
//     In Desktop mode the shell's own toast is the notification (a system banner on top would show it twice).
//   - The user is not in Argus (another app in front, minimised, hidden in the tray, closed to the menu bar):
//     a system notification (Windows toast, macOS Notification Center, Linux D-Bus or notify-send).
//
// The window state comes from two places: the shell's own bookkeeping (shown or hidden to the tray) and what the
// frontend reports on focus, blur and visibility changes (SetFocused) and on view changes (SetScreen).

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/lacksonkapapahue/argus-desktop/internal/notify"
)

// screenState is the window as the user sees it when a notification is decided.
type screenState struct {
	Desktop   bool   // this launch is the desktop shell (Desktop mode)
	Visible   bool   // the window is shown (not hidden to the tray)
	Focused   bool   // the window has focus and its page isn't hidden (frontend focus / blur / visibility)
	Minimised bool   // the window is minimised
	View      string // the main window's view ("work", "design", "bots", "settings"…; "" = not reported yet)
	Chat      string // the chat loaded in the main window
	Bot       string // the bot whose thread is shown (the Bots view, or its window in Desktop mode)
}

// present: the user is in Argus right now.
func (s screenState) present() bool { return s.Visible && s.Focused && !s.Minimised }

// chatViews are the views that show the loaded chat.
var chatViews = map[string]bool{"": true, "work": true, "chat": true, "design": true, "main": true}

// showing: the thing a notification is about is on screen (its chat in a chat view, its bot's thread).
func (s screenState) showing(chat string) bool {
	if chat == "" {
		return false
	}
	if id, ok := strings.CutPrefix(chat, "bot:"); ok {
		return s.Bot == id // the frontend reports a bot only while its thread is shown
	}
	return chatViews[s.View] && s.Chat == chat
}

// noteRoute is what a notification does.
type noteRoute struct {
	Skip  bool   // the user is looking at it: nothing to show
	OS    bool   // a system notification
	InApp bool   // a toast inside Argus (the shell's in Desktop mode) that opens where it came from
	Why   string // for tests and the history
}

// shownInChat: the kinds whose content lands in the chat or thread itself (an answer, an approval card, a
// question). Anything else (a job, a tool's message, a suggestion) isn't in the chat, so it toasts even there.
func shownInChat(kind string) bool { return kind == "task" || kind == "approval" || kind == "error" }

// notifyRoute decides where n goes for the screen st.
func notifyRoute(st screenState, n notify.Note) noteRoute {
	if n.Kind == "test" { // "Send a test" checks the system notification itself
		return noteRoute{OS: true, Why: "test"}
	}
	if !st.present() {
		why := "away"
		switch {
		case !st.Visible:
			why = "hidden"
		case st.Minimised:
			why = "minimised"
		case !st.Focused:
			why = "unfocused"
		}
		return noteRoute{OS: true, Why: why}
	}
	if shownInChat(n.Kind) && st.showing(n.Chat) {
		return noteRoute{Skip: true, Why: "on screen"}
	}
	if st.Desktop {
		return noteRoute{InApp: true, Why: "shell"}
	}
	if n.Chat == "" || st.showing(n.Chat) {
		// Nothing elsewhere to point at (a job or the notify tool while the user is in Argus): the toast is enough.
		return noteRoute{InApp: true, Why: "in app"}
	}
	return noteRoute{InApp: true, OS: true, Why: "elsewhere"}
}

// ---------------- what the frontend reports ----------------

type screenReport struct {
	view, bot string
}

var screenSeen atomic.Value // screenReport

// SetScreen is called by the frontend when the main window's view changes (show) or a bot thread opens.
func (a *App) SetScreen(view, bot string) {
	screenSeen.Store(screenReport{view: strings.TrimSpace(view), bot: strings.TrimSpace(bot)})
}

// minimisedProbe reads whether the window is minimised; a test can replace it.
var minimisedProbe = func(ctx context.Context) bool {
	if !uiCtx(ctx) {
		return false
	}
	// The runtime call goes through the UI thread; never let a busy UI thread hold a notification up.
	ch := make(chan bool, 1)
	go func() {
		defer func() { _ = recover() }()
		ch <- wr.WindowIsMinimised(ctx)
	}()
	select {
	case m := <-ch:
		return m
	case <-time.After(300 * time.Millisecond):
		return false
	}
}

// screenNow is the window state right now.
func (a *App) screenNow() screenState {
	a.sh.mu.Lock()
	vis := a.sh.visible
	a.sh.mu.Unlock()
	st := screenState{Desktop: launchDesktop, Visible: vis, Focused: winFocused.Load(), Chat: a.curID()}
	if r, ok := screenSeen.Load().(screenReport); ok {
		st.View, st.Bot = r.view, r.bot
	}
	if vis && st.Focused {
		st.Minimised = minimisedProbe(a.ctx)
	}
	return st
}

// seenNow: the user is in Argus looking at chat (a bot thread as "bot:<id>").
func (a *App) seenNow(chat string) bool {
	st := a.screenNow()
	return st.present() && st.showing(chat)
}

// ---------------- the same notification twice ----------------

// dedupe drops a notification identical to one sent moments ago (two paths reporting the same final, a retried
// event): same kind, chat, title and body within the window.
type dedupe struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

const dedupeWindow = 10 * time.Second

var noteDedupe = &dedupe{}

func noteKey(n notify.Note) string {
	return n.Kind + "\x00" + n.Chat + "\x00" + n.Title + "\x00" + n.Body
}

// dedupes: kinds the same-note window applies to. "Send a test" is pressed on purpose, and each approval or
// question is its own card the work waits on, so those always go out.
func dedupes(kind string) bool { return kind != "test" && kind != "approval" }

// first is true the first time key is seen within the window.
func (d *dedupe) first(key string, now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.seen == nil {
		d.seen = map[string]time.Time{}
	}
	for k, t := range d.seen {
		if now.Sub(t) > dedupeWindow {
			delete(d.seen, k)
		}
	}
	if t, ok := d.seen[key]; ok && now.Sub(t) <= dedupeWindow {
		return false
	}
	d.seen[key] = now
	return true
}
