// Package oswin decides how Argus's own OS window buttons behave: which systems get them, the order they sit
// in, and what minimise does from full screen. It is pure (no Wails, no cgo) so it is tested on every OS.
//
// Why (Finn, 2026-12-10): in Desktop mode the Argus window opens full screen with no frame on Windows and
// macOS, so there was no minimise, close or full screen button and nothing to drag the window by. Linux was left
// out at first (Argus as the desktop itself); since 2026-12-14 it gets them too, because Desktop mode is frameless
// full screen there as well and Finn felt trapped without a way to minimise or close.
package oswin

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
	return desktop && (goos == "windows" || goos == "darwin" || goos == "linux") // Linux too since 2026-12-14: Finn felt trapped with no way to minimise or close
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
