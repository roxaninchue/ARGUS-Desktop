package main

import (
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

// Linux notification clicks (Dec 2026). Wails reports a notification the user dismissed (NotificationClosed, reason
// 2: its X, a swipe, or a daemon's dismiss key) exactly as it reports a click on it (ActionInvoked "default"), so
// clearing a notification pulled Argus to the front. This listens for ActionInvoked on the session bus too: only a
// response that follows a real action within a moment opens the window.

var linuxClicks struct {
	once sync.Once
	mu   sync.Mutex
	last time.Time
	ok   bool // the listener is running; without it every response counts as a click, as before
}

func watchNotifyActions() {
	linuxClicks.once.Do(func() {
		conn, err := dbus.ConnectSessionBus()
		if err != nil {
			return
		}
		if err := conn.AddMatchSignal(dbus.WithMatchInterface("org.freedesktop.Notifications"), dbus.WithMatchMember("ActionInvoked")); err != nil {
			conn.Close()
			return
		}
		ch := make(chan *dbus.Signal, 16)
		conn.Signal(ch)
		linuxClicks.mu.Lock()
		linuxClicks.ok = true
		linuxClicks.mu.Unlock()
		go func() {
			for s := range ch {
				if s != nil && s.Name == "org.freedesktop.Notifications.ActionInvoked" {
					linuxClicks.mu.Lock()
					linuxClicks.last = time.Now()
					linuxClicks.mu.Unlock()
				}
			}
		}()
	})
}

// notificationWasClicked: a response is a click when an ActionInvoked signal arrived just before it (or arrives
// within a short wait, since both listeners hear the same signal in no fixed order).
func notificationWasClicked() bool {
	for i := 0; i < 8; i++ {
		linuxClicks.mu.Lock()
		ok, last := linuxClicks.ok, linuxClicks.last
		linuxClicks.mu.Unlock()
		if !ok {
			return true
		}
		if !last.IsZero() && time.Since(last) < 2*time.Second {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}
