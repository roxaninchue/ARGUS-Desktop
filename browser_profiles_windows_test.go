//go:build windows

package main

import (
	"path/filepath"
	"testing"
)

// Each profile gets a WebView2 user data folder of its own; the default keeps the one it always had.
func TestWV2DataDirPerProfile(t *testing.T) {
	home := profHome(t)
	if d, err := wv2DataDir(profMain); err != nil || d != filepath.Join(home, "browser-webview2") {
		t.Fatalf("default: %q %v", d, err)
	}
	if d, err := wv2DataDir("work-2"); err != nil || d != filepath.Join(home, "browser-profiles", "webview2", "work-2") {
		t.Fatalf("named: %q %v", d, err)
	}
	k := newEphemeralKey()
	if d, err := wv2DataDir(k); err != nil || d != filepath.Join(home, "browser-profiles", "webview2-ephemeral", k) {
		t.Fatalf("throwaway: %q %v", d, err)
	}
	for _, bad := range []string{"..", `..\x`, "a/b", "con", "Work-2"} {
		if d, err := wv2DataDir(bad); err == nil {
			t.Errorf("wv2DataDir(%q) = %q", bad, d)
		}
	}
	a, _ := wv2DataDir("acct-a")
	b, _ := wv2DataDir("acct-b")
	if a == b {
		t.Fatal("two profiles share a user data folder")
	}
}
