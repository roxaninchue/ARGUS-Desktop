// Package oswin decides how Argus's own OS window buttons behave: which systems get them, the order they sit
// in, and what minimise does from full screen. It is pure (no Wails, no cgo) so it is tested on every OS.
//
// Why (2026-12-10): in Desktop mode the Argus window opens full screen with no frame on Windows and
// macOS, so there was no minimise, close or full screen button and nothing to drag the window by. Linux was left
// out at first (Argus as the desktop itself); since 2026-12-14 it gets them too, because Desktop mode is frameless
// full screen there as well and the owner felt trapped without a way to minimise or close.
package oswin

import "strings"

// Button ids, as the page's buttons carry them in data-os.
const (
	Minimise   = "min"
	Fullscreen = "full"
	Close      = "close"
)

// Controls reports whether this launch draws Argus's own OS window buttons and drag handle:
// Windows and macOS, in Desktop mode (the frameless, full screen launch). A normal window already has the
// system's buttons (macOS) or the top bar's own (Windows, app.js setupFrame).
func Controls(goos string, desktop bool) bool {
	return desktop && (goos == "windows" || goos == "darwin" || goos == "linux") // Linux too since 2026-12-14: the owner felt trapped with no way to minimise or close
}

// Order is the order the buttons sit in, the way each system draws its own: macOS close, minimise, full
// screen (the traffic lights); Windows minimise, full screen, close (close last, at the edge).
func Order(goos string) []string {
	if goos == "darwin" {
		return []string{Close, Minimise, Fullscreen}
	}
	return []string{Minimise, Fullscreen, Close}
}

// Step is one thing the minimise button asks of the window.
type Step string

const (
	StepUnfullscreen Step = "unfullscreen"
	StepWait         Step = "wait" // let macOS finish leaving its full screen space
	StepMinimise     Step = "minimise"
)

// MinimiseSteps is what minimise does. macOS can't minimise a window that is in full screen (the request is
// dropped), so there it leaves full screen first and waits for the animation. Windows minimises a full
// screen window as it is.
func MinimiseSteps(goos string, fullscreen bool) []Step {
	if goos == "darwin" && fullscreen {
		return []Step{StepUnfullscreen, StepWait, StepMinimise}
	}
	return []Step{StepMinimise}
}

// What the minimise button did, for the page.
const (
	Minimised  = ""            // the system minimised the window
	ToTray     = "tray"        // the system has no minimised windows, so the window went to the tray
	NoMinimise = "unsupported" // no minimised windows and no tray: the page says why nothing happened
)

// noIconify are the desktops with no minimised state: tiling compositors drop the request, so the button did
// nothing at all. Matched against XDG_CURRENT_DESKTOP / XDG_SESSION_DESKTOP (lower case, any of its ":" parts).
var noIconify = map[string]bool{"hyprland": true, "sway": true, "niri": true, "river": true, "i3": true, "bspwm": true, "dwm": true, "qtile": true, "awesome": true}

// CanMinimise says whether the desktop has minimised windows at all. getenv is os.Getenv (a stub in tests).
func CanMinimise(goos string, getenv func(string) string) bool {
	if goos != "linux" {
		return true
	}
	if getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" || getenv("SWAYSOCK") != "" || getenv("NIRI_SOCKET") != "" {
		return false
	}
	for _, k := range []string{"XDG_CURRENT_DESKTOP", "XDG_SESSION_DESKTOP", "DESKTOP_SESSION"} {
		for _, d := range strings.Split(strings.ToLower(getenv(k)), ":") {
			if noIconify[strings.TrimSpace(d)] {
				return false
			}
		}
	}
	return true
}

// MinimiseOutcome is what the minimise button does on a desktop that may have no minimised windows: minimise as
// usual, else go to the tray when there is one, else say so (never leave a button that does nothing).
func MinimiseOutcome(canMinimise, tray bool) string {
	switch {
	case canMinimise:
		return Minimised
	case tray:
		return ToTray
	}
	return NoMinimise
}

// The smallest the window may get. A floating window keeps the full cap (the layout is built for it). A tiling
// desktop forces windows into its tiles whatever they ask: when a tile was narrower than the cap, the compositor
// squeezed the bigger window into it, so what lit up under the mouse was not what the mouse was on (pointing at
// close lit minimise). There the cap is one a half-screen tile always meets, so the window is drawn at its real size.
const (
	MinWidth, MinHeight           = 760, 520
	TiledMinWidth, TiledMinHeight = 560, 400
)

// MinSize is the window's minimum for this desktop.
func MinSize(goos string, getenv func(string) string) (int, int) {
	if !CanMinimise(goos, getenv) { // the desktops with no minimised windows are the tiling ones
		return TiledMinWidth, TiledMinHeight
	}
	return MinWidth, MinHeight
}

// State is the OS window as the page sees it.
type State struct {
	Controls   bool     `json:"controls"`   // draw the buttons and the drag handle
	OS         string   `json:"os"`         // runtime.GOOS
	Order      []string `json:"order"`      // button order for this OS
	Fullscreen bool     `json:"fullscreen"` // full screen now: nothing to drag
	Maximised  bool     `json:"maximised"`
	Draggable  bool     `json:"draggable"` // the drag handle moves the window (buttons on, not full screen)
}

// NewState fills in the derived fields.
func NewState(goos string, desktop, fullscreen, maximised bool) State {
	c := Controls(goos, desktop)
	return State{Controls: c, OS: goos, Order: Order(goos), Fullscreen: fullscreen, Maximised: maximised, Draggable: c && !fullscreen}
}
