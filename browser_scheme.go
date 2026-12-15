package main

import (
	"os"
	"strings"
	"sync/atomic"
)

// browserColorScheme is the colour scheme pages in Argus's browser are told the user prefers (Finn, 12 Dec 2026:
// a chat app loaded black in Argus's browser and grey-and-white in his Chrome). The engine had followed the app's dark
// theme, so every site that honours prefers-color-scheme turned dark. Pages now load light, as a browser does by
// default, unless ARGUS_BROWSER_SCHEME is "dark" or "auto" (follow the system).
func browserColorScheme() string {
	switch v := strings.ToLower(strings.TrimSpace(os.Getenv("ARGUS_BROWSER_SCHEME"))); v {
	case "dark", "auto":
		return v
	}
	return "light"
}

// systemDark is what the desktop asked for before Argus told its pages to load light (Linux only, where that
// setting is shared with the app's own window): -1 unknown, 0 light, 1 dark.
var systemDark = func() *atomic.Int32 { v := &atomic.Int32{}; v.Store(-1); return v }()

// SystemDark tells the app's System theme what the desktop prefers when its own media query can no longer say.
// known is false where the query still works (macOS, Windows) or before Argus has looked.
func (a *App) SystemDark() (r struct {
	Known bool `json:"known"`
	Dark  bool `json:"dark"`
}) {
	v := systemDark.Load()
	r.Known, r.Dark = v >= 0, v == 1
	return r
}
