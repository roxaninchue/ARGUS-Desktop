package main

// Argus's own OS window buttons and Shut down (2026-12-10). In Desktop mode the window opens full
// screen with no frame on Windows and macOS (desktopmode.go), so there was no way to minimise, close or leave
// full screen with the mouse, and nothing to drag the window by once it left full screen. The page draws the
// buttons and the drag handle (frontend/dist/oswin.js); these are what they call. Linux too since 2026-12-14.
// Shut down quits Argus on every OS, past "keep running in the background".

import (
	"os"
	"runtime"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/oswin"
	wr "github.com/wailsapp/wails/v2/pkg/runtime"
)

// macFullscreenExit is how long macOS takes to leave a full screen space before the window can be minimised.
var macFullscreenExit = 700 * time.Millisecond

// OSWindowState is the OS window as the page draws its buttons: whether to draw them, their order, and
// whether the drag handle can move the window (not while it is full screen).
func (a *App) OSWindowState() oswin.State {
	fs, max := false, false
	if a.ctx != nil {
		fs = wr.WindowIsFullscreen(a.ctx)
		max = wr.WindowIsMaximised(a.ctx)
	}
	return oswin.NewState(runtime.GOOS, launchDesktop, fs, max)
}

// OSMinimise minimises the OS window. On macOS it leaves full screen first: a full screen window can't be
// minimised there (oswin.MinimiseSteps). A Linux desktop with no minimised windows (a tiling compositor such as
// Hyprland or Sway) drops the request, so the button did nothing: there the window goes to the tray, or, with no
// tray, the page is told (oswin.MinimiseOutcome). It returns what happened, as the page shows it.
func (a *App) OSMinimise() string {
	if a.ctx == nil {
		return oswin.Minimised
	}
	a.sh.mu.Lock()
	tray := a.sh.trayOK
	a.sh.mu.Unlock()
	switch out := oswin.MinimiseOutcome(oswin.CanMinimise(runtime.GOOS, os.Getenv), tray); out {
	case oswin.ToTray:
		a.HideWindow()
		return out
	case oswin.NoMinimise:
		return out
	}
	for _, s := range oswin.MinimiseSteps(runtime.GOOS, wr.WindowIsFullscreen(a.ctx)) {
		switch s {
		case oswin.StepUnfullscreen:
			wr.WindowUnfullscreen(a.ctx)
		case oswin.StepWait:
			time.Sleep(macFullscreenExit)
		case oswin.StepMinimise:
			wr.WindowMinimise(a.ctx)
		}
	}
	return oswin.Minimised
}

// OSToggleFullscreen enters or leaves full screen and returns the new state, so the page can turn the drag
// handle on or off at once.
func (a *App) OSToggleFullscreen() oswin.State {
	a.ToggleFullscreen()
	return a.OSWindowState()
}

// OSClose is the close button: like the window's own close, it hides Argus in the tray when "keep running in
// the background" is on, and quits otherwise (CloseWindow).
func (a *App) OSClose() { a.CloseWindow() }

// QuitApp is Shut down: Argus stops completely, tray included, even when it would keep running in the
// background. Running agents are saved as running, so the next launch offers Resume (app.go shutdown).
func (a *App) QuitApp() { a.quit() }
