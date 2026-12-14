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
