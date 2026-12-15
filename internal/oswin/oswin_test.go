package oswin

import (
	"reflect"
	"testing"
)

func TestControlsInDesktopModeOnWindowsMacAndLinux(t *testing.T) {
	cases := []struct {
		goos    string
		desktop bool
		want    bool
	}{
		{"windows", true, true},
		{"darwin", true, true},
		{"linux", true, true}, // Desktop mode is frameless full screen on Linux too: it needs its own buttons
		{"windows", false, false},
		{"darwin", false, false},
		{"linux", false, false},
		{"freebsd", true, false},
		{"", true, false},
	}
	for _, c := range cases {
		if got := Controls(c.goos, c.desktop); got != c.want {
			t.Errorf("Controls(%q, %v) = %v, want %v", c.goos, c.desktop, got, c.want)
		}
	}
}

func TestOrderFollowsTheSystem(t *testing.T) {
	if got := Order("darwin"); !reflect.DeepEqual(got, []string{Close, Minimise, Fullscreen}) {
		t.Errorf("macOS order = %v", got)
	}
	if got := Order("windows"); !reflect.DeepEqual(got, []string{Minimise, Fullscreen, Close}) {
		t.Errorf("Windows order = %v", got)
	}
	for _, g := range []string{"darwin", "windows", "linux"} {
		o := Order(g)
		if len(o) != 3 {
			t.Fatalf("%s: %d buttons, want 3", g, len(o))
		}
		seen := map[string]bool{}
		for _, b := range o {
			seen[b] = true
		}
		if !seen[Minimise] || !seen[Fullscreen] || !seen[Close] {
			t.Errorf("%s: order %v is missing a button", g, o)
		}
	}
}

func TestOrderIsACopy(t *testing.T) {
	a := Order("darwin")
	a[0] = "x"
	if Order("darwin")[0] != Close {
		t.Error("Order hands out a shared slice")
	}
}

func TestMinimiseSteps(t *testing.T) {
	if got := MinimiseSteps("darwin", true); !reflect.DeepEqual(got, []Step{StepUnfullscreen, StepWait, StepMinimise}) {
		t.Errorf("macOS full screen: %v", got)
	}
	for _, c := range []struct {
		goos string
		fs   bool
	}{{"darwin", false}, {"windows", true}, {"windows", false}, {"linux", true}} {
		if got := MinimiseSteps(c.goos, c.fs); !reflect.DeepEqual(got, []Step{StepMinimise}) {
			t.Errorf("%s fullscreen=%v: %v, want just minimise", c.goos, c.fs, got)
		}
	}
	// Every path ends minimised.
	for _, g := range []string{"darwin", "windows"} {
		for _, fs := range []bool{true, false} {
			s := MinimiseSteps(g, fs)
			if s[len(s)-1] != StepMinimise {
				t.Errorf("%s fs=%v doesn't end in minimise: %v", g, fs, s)
			}
		}
	}
}

func TestNewStateDraggable(t *testing.T) {
	if s := NewState("windows", true, true, false); s.Draggable || !s.Controls || !s.Fullscreen {
		t.Errorf("full screen: nothing to drag, buttons on: %+v", s)
	}
	if s := NewState("darwin", true, false, false); !s.Draggable || !s.Controls {
		t.Errorf("windowed desktop mode on macOS drags: %+v", s)
	}
	if s := NewState("linux", true, false, false); !s.Draggable || !s.Controls {
		t.Errorf("windowed desktop mode on Linux has its buttons and drags: %+v", s)
	}
	if s := NewState("windows", false, false, true); s.Draggable || s.Controls || !s.Maximised {
		t.Errorf("normal window keeps the top bar's own: %+v", s)
	}
	if s := NewState("darwin", true, false, false); !reflect.DeepEqual(s.Order, Order("darwin")) || s.OS != "darwin" {
		t.Errorf("order/os: %+v", s)
	}
}

// A tiling desktop (Hyprland, Sway…) has no minimised windows and drops the request, so the minimise button did
// nothing at all. Those desktops are told apart, and the button goes to the tray or says why instead.
func TestMinimiseOnADesktopWithNoMinimisedWindows(t *testing.T) {
	env := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	cases := []struct {
		name string
		goos string
		get  func(string) string
		want bool
	}{
		{"hyprland socket", "linux", env("HYPRLAND_INSTANCE_SIGNATURE", "abc"), false},
		{"sway socket", "linux", env("SWAYSOCK", "/run/sway.sock"), false},
		{"niri socket", "linux", env("NIRI_SOCKET", "/run/niri.sock"), false},
		{"hyprland by name", "linux", env("XDG_CURRENT_DESKTOP", "Hyprland"), false},
		{"i3 in a list", "linux", env("XDG_CURRENT_DESKTOP", "foo:i3"), false},
		{"gnome", "linux", env("XDG_CURRENT_DESKTOP", "ubuntu:GNOME"), true},
		{"kde", "linux", env("XDG_CURRENT_DESKTOP", "KDE"), true},
		{"unknown linux", "linux", env(), true},
		{"windows ignores the env", "windows", env("XDG_CURRENT_DESKTOP", "sway"), true},
		{"macOS", "darwin", env("HYPRLAND_INSTANCE_SIGNATURE", "x"), true},
	}
	for _, c := range cases {
		if got := CanMinimise(c.goos, c.get); got != c.want {
			t.Errorf("%s: CanMinimise = %v, want %v", c.name, got, c.want)
		}
	}
	if MinimiseOutcome(true, false) != Minimised || MinimiseOutcome(true, true) != Minimised {
		t.Error("a desktop that minimises just minimises")
	}
	if MinimiseOutcome(false, true) != ToTray {
		t.Error("no minimised windows but a tray: the window goes to the tray")
	}
	if MinimiseOutcome(false, false) != NoMinimise {
		t.Error("no minimised windows and no tray: the page is told")
	}
}

// A tiling desktop squeezed a window bigger than its tile, and the mouse lit the wrong button. There the minimum is
// one a half-screen tile meets; a floating window keeps the full cap.
func TestMinSizeFitsATile(t *testing.T) {
	tiled := func(k string) string { return map[string]string{"XDG_CURRENT_DESKTOP": "Hyprland"}[k] }
	none := func(string) string { return "" }
	if w, h := MinSize("linux", tiled); w != TiledMinWidth || h != TiledMinHeight {
		t.Errorf("tiling: %dx%d", w, h)
	}
	if w, _ := MinSize("linux", tiled); w > 640 {
		t.Errorf("tiling minimum %d is wider than half of a 1280 screen", w)
	}
	for _, goos := range []string{"linux", "windows", "darwin"} {
		if w, h := MinSize(goos, none); w != MinWidth || h != MinHeight {
			t.Errorf("%s floating: %dx%d, want the full cap", goos, w, h)
		}
	}
	if TiledMinWidth < 420 || TiledMinHeight < 320 {
		t.Error("the tiled minimum must still fit the composer and the top bar")
	}
}
