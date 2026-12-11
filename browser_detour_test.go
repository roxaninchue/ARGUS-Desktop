package main

import (
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

const googlePage = `OK (0.4s) · Page: "Sign in - Google Accounts" · https://accounts.google.com/v3/signin/identifier?continue=x`

func withDetourHooks(t *testing.T, inst bool, web func(map[string]any) string) *[]map[string]any {
	t.Helper()
	var calls []map[string]any
	detourInstHook = func() (string, string, bool) { return "ubuntu-1", "Ubuntu #1", inst }
	detourWebHook = func(a map[string]any) string { calls = append(calls, a); return web(a) }
	t.Cleanup(func() { detourInstHook, detourWebHook = nil, nil; clearDetour() })
	clearDetour()
	return &calls
}

func TestGoogleSignInMovesToVirtualDesktop(t *testing.T) {
	calls := withDetourHooks(t, true, func(a map[string]any) string {
		return `OK (1.1s) · Page: "Sign in - Google Accounts" · https://accounts.google.com/v3/signin/identifier`
	})
	out := googleDetour(&tools.Env{}, "https://accounts.google.com/v3/signin/identifier?continue=x", googlePage)
	if !strings.Contains(out, "virtual desktop browser on Ubuntu #1") {
		t.Fatalf("not moved: %s", out)
	}
	if len(*calls) != 1 || (*calls)[0]["instance_id"] != "ubuntu-1" || (*calls)[0]["action"] != "open" {
		t.Fatalf("instance browser not opened: %+v", *calls)
	}
	if id, _ := detourInstance(); id != "ubuntu-1" {
		t.Fatal("detour not on")
	}
	if h := detourHost(); h != "accounts.google.com" {
		t.Fatalf("host for the secret check = %q", h)
	}
	// Later calls go to the instance browser, with its instance id.
	out, ok := detourRun(&tools.Env{}, map[string]any{"action": "type", "ref": 3, "text": "x"})
	if !ok || len(*calls) != 2 || (*calls)[1]["instance_id"] != "ubuntu-1" || (*calls)[1]["action"] != "type" {
		t.Fatalf("type not routed: %v %+v", ok, *calls)
	}
	_ = out
	// eval and media stay with the built-in browser.
	if _, ok := detourRun(&tools.Env{}, map[string]any{"action": "eval"}); ok {
		t.Fatal("eval routed to the instance")
	}
}

func TestDetourEndsWhenInstanceBrowserIsGone(t *testing.T) {
	withDetourHooks(t, true, func(a map[string]any) string { return "Error: the browser didn't start: no instance" })
	setDetour("ubuntu-1", "Ubuntu #1")
	if _, ok := detourRun(&tools.Env{}, map[string]any{"action": "read"}); ok {
		t.Fatal("should fall back to the built-in browser")
	}
	if id, _ := detourInstance(); id != "" {
		t.Fatal("detour still on")
	}
}

func TestGoogleSignInWithoutInstanceExplains(t *testing.T) {
	calls := withDetourHooks(t, false, func(a map[string]any) string { return "" })
	out := googleDetour(&tools.Env{}, "https://accounts.google.com/", googlePage)
	if !strings.HasPrefix(out, googlePage) || !strings.Contains(out, "creating a Linux instance") || !strings.Contains(out, "starting its desktop") {
		t.Fatalf("no setup note: %s", out)
	}
	if len(*calls) != 0 {
		t.Fatal("nothing should run without an instance")
	}
	if id, _ := detourInstance(); id != "" {
		t.Fatal("detour on without an instance")
	}
}

func TestGoogleRefusesVirtualDesktopToo(t *testing.T) {
	withDetourHooks(t, true, func(a map[string]any) string {
		return `OK · Page: "Sign in" · https://accounts.google.com/v3/signin/rejected · Couldn't sign you in. This browser or app may not be secure.`
	})
	out := googleDetour(&tools.Env{}, "https://accounts.google.com/", googlePage)
	if !strings.Contains(out, "Google refused this browser too") || !strings.Contains(out, "Google connector") {
		t.Fatalf("no connector fallback: %s", out)
	}
}

func TestDetourOpenFailureFallsBack(t *testing.T) {
	withDetourHooks(t, true, func(a map[string]any) string { return "Error: no Chromium in this instance" })
	out := googleDetour(&tools.Env{}, "https://accounts.google.com/", googlePage)
	if !strings.Contains(out, "didn't open (no Chromium in this instance)") {
		t.Fatalf("got %s", out)
	}
	if id, _ := detourInstance(); id != "" {
		t.Fatal("detour left on after a failed open")
	}
}
