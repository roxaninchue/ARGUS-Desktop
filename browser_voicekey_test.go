package main

import (
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// The Browser view's voice shortcut from a native page: Ctrl/Cmd+Shift+M and Escape only.
func TestVoiceKeyKind(t *testing.T) {
	cases := []struct {
		key                 rune
		cmd, shift, alt, up bool
		want                string
	}{
		{'M', true, true, false, false, "down"},
		{'m', true, true, false, true, "up"},
		{'M', true, false, false, false, ""}, // Ctrl+M alone stays the page's
		{'M', false, true, false, false, ""},
		{'M', true, true, true, false, ""}, // Ctrl+Alt+Shift+M is another shortcut
		{'N', true, true, false, false, ""},
		{0x1b, false, false, false, false, "esc"},
		{0x1b, false, false, false, true, ""},
	}
	for _, c := range cases {
		if got := voiceKeyKind(c.key, c.cmd, c.shift, c.alt, c.up); got != c.want {
			t.Errorf("voiceKeyKind(%q, cmd=%v shift=%v alt=%v up=%v) = %q, want %q", c.key, c.cmd, c.shift, c.alt, c.up, got, c.want)
		}
	}
	for k, want := range map[int]string{1: "down", 0: "up", 2: "esc", 7: ""} {
		if got := nativeVoiceKind(k); got != want {
			t.Errorf("nativeVoiceKind(%d) = %q, want %q", k, got, want)
		}
	}
}

// A quick tap's up must reach the view after its down, and nothing but the three kinds is sent.
func TestBrowserVoiceKeyOrder(t *testing.T) {
	oldApp := theApp
	theApp = &App{}
	t.Cleanup(func() { theApp = oldApp })
	var mu sync.Mutex
	var got []string
	old := setTermEmitHook(func(name string, payload any) {
		if name != browserVoiceKeyEvent {
			return
		}
		mu.Lock()
		got = append(got, payload.(string))
		mu.Unlock()
	})
	t.Cleanup(func() { setTermEmitHook(old) })

	for _, k := range []string{"down", "up", "bogus", "esc", "down", "up"} {
		browserVoiceKey(k)
	}
	want := []string{"down", "up", "esc", "down", "up"}
	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n >= len(want) || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

// Each native backend reads the shortcut from its own key events, never from page script (a page could fake that).
func TestVoiceKeyWiredNatively(t *testing.T) {
	need := map[string][]string{
		"browser_native_linux.c":    {`"key-press-event"`, `"key-release-event"`, "argusWKVoiceKey("},
		"browser_native_darwin.m":   {"addLocalMonitorForEventsMatchingMask", "argusMacVoiceKey(", "isDescendantOf:g_macHost"},
		"browser_native_windows.go": {"AcceleratorKeyCallback", "browserVoiceKey(kind)"},
	}
	for f, subs := range need {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range subs {
			if !strings.Contains(string(b), s) {
				t.Errorf("%s: missing %s", f, s)
			}
		}
		if strings.Contains(string(b), "__argusVoice") || strings.Contains(string(b), "argusKey") {
			t.Errorf("%s: the voice shortcut must not come from page script", f)
		}
	}
}
