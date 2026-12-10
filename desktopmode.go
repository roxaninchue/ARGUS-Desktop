package main

// Desktop mode (OS shell plan step 1, docs/design/OS-SHELL-PLAN.md): Argus opens like a desktop operating
// system. The Wails window starts fullscreen and frameless on Windows, macOS and Linux, so no OS title bar shows,
// and the page draws the wallpaper and the frosted border (frontend/dist/os.js, os.css). On by default; turning it
// off brings back today's windowed app at the next launch. --windowed skips it for one launch.

import (
	"encoding/json"
	"os"
	"runtime"

	"github.com/wailsapp/wails/v2/pkg/options"
	wr "github.com/wailsapp/wails/v2/pkg/runtime"
)

// launchDesktop is whether this launch runs as the desktop shell. main sets it once, before wails.Run.
var launchDesktop bool

// desktopModeSaved reads the setting from the user's desktop.json (chooseHome has picked the user by now).
// No file or no key means on.
func desktopModeSaved() bool {
	var p struct {
		DesktopMode *bool `json:"desktop_mode"`
	}
	if b, err := os.ReadFile(prefsFile()); err == nil {
		_ = json.Unmarshal(b, &p)
	}
	return p.DesktopMode == nil || *p.DesktopMode
}

// desktopModeAtLaunch: the saved setting, unless this launch asked for a window (--windowed) or starts hidden
// in the tray (--background), where a fullscreen window would cover the screen the moment it is shown.
func desktopModeAtLaunch(f startFlags) bool {
	if f.windowed || f.background || os.Getenv("ARGUS_WINDOWED") == "1" {
		return false
	}
	return desktopModeSaved()
}

func launchFrameless() bool { return runtime.GOOS == "windows" || launchDesktop }

// launchBackground is what shows before the page paints: near-black under the desktop's wallpaper, so a
// fullscreen launch doesn't flash white.
func launchBackground() *options.RGBA {
	if launchDesktop {
		return &options.RGBA{R: 12, G: 13, B: 16, A: 255}
	}
	return &options.RGBA{R: 252, G: 252, B: 252, A: 255}
}

func launchWindowState() options.WindowStartState {
	if launchDesktop {
		return options.Fullscreen
	}
	return options.Normal
}

// desktopModeOn is the saved setting (default on).
func (a *App) desktopModeOn() bool { return a.prefs.DesktopMode == nil || *a.prefs.DesktopMode }

// SetDesktopMode saves the setting. The frame can only change at the next launch; fullscreen follows at once.
func (a *App) SetDesktopMode(on bool) DesktopView {
	a.setPrefs(func(pr *Prefs) { pr.DesktopMode = &on })
	if a.ctx != nil && launchDesktop {
		if on {
			wr.WindowFullscreen(a.ctx)
		} else {
			wr.WindowUnfullscreen(a.ctx)
		}
	}
	return a.desktopView()
}

// ToggleFullscreen is F11 in the desktop shell: a way out of fullscreen (and back) without opening Settings.
func (a *App) ToggleFullscreen() bool {
	if a.ctx == nil {
		return false
	}
	if wr.WindowIsFullscreen(a.ctx) {
		wr.WindowUnfullscreen(a.ctx)
		return false
	}
	wr.WindowFullscreen(a.ctx)
	return true
}
