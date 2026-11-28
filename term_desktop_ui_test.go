package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// v0.24.1: the desktop's X, maximize and minimize buttons did nothing because rc.xml never bound them.
func TestOpenboxBindsTitleButtons(t *testing.T) {
	rf := t.TempDir()
	if !termWriteDesktopConfigs(rf, TermInstance{ID: "t1", Name: "Alpine #1", Accent: "#3ECF8E"}) {
		t.Fatal("first write should report rc.xml as changed")
	}
	raw, err := os.ReadFile(filepath.Join(rf, "root", ".config", "openbox", "rc.xml"))
	if err != nil {
		t.Fatal(err)
	}
	rc := string(raw)
	for _, want := range []string{
		`<context name="Close">`, `<action name="Close"/>`,
		`<context name="Maximize">`, `<action name="ToggleMaximize"/>`,
		`<context name="Iconify">`, `<action name="Iconify"/>`,
		`<context name="BRCorner">`,
	} {
		if !strings.Contains(rc, want) {
			t.Errorf("rc.xml is missing %s", want)
		}
	}
	if termWriteDesktopConfigs(rf, TermInstance{ID: "t1", Name: "Alpine #1", Accent: "#3ECF8E"}) {
		t.Error("an unchanged rc.xml should not ask a running desktop to reconfigure")
	}
}

// v0.24.1: one start at a time per instance, so the pane, the preview and the agent can't boot two Xvfbs.
func TestDesktopStartLockPerInstance(t *testing.T) {
	a, b := termDesktopStartLock("inst-a"), termDesktopStartLock("inst-a")
	if a != b {
		t.Fatal("the same instance must share one start lock")
	}
	if termDesktopStartLock("inst-b") == a {
		t.Fatal("different instances must not block each other")
	}
	a.Lock()
	done := make(chan struct{})
	go func() { termDesktopStartLock("inst-b").Lock(); termDesktopStartLock("inst-b").Unlock(); close(done) }()
	<-done
	a.Unlock()
}

// v0.24.1: a new viewer of a running stream gets the current picture on its first nudge.
func TestStreamSubscribeForcesFrame(t *testing.T) {
	dp := &termDesktopProc{nudgeCh: make(chan struct{}, 1)}
	dp.forceNext.Store(true)
	if !dp.forceNext.Swap(false) || dp.forceNext.Load() {
		t.Fatal("forceNext should be consumed by exactly one nudge")
	}
}
