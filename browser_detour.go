package main

// Google sign-in through the virtual desktop browser (11 Dec 2026).
//
// Google refuses sign-in inside embedded browsers ("This browser or app may not be secure"): the built-in browser is
// a native webview (WebKitGTK, WebView2, WKWebView) or a headless Chrome-family browser, and Google's sign-in turns
// both away. A Linux instance's virtual desktop runs a full, windowed Chromium (desk_cdp.go, the distro_browser
// engine), which Google treats as an ordinary browser far more often.
//
// So when the built-in browser lands on Google's sign-in (vault.IsGoogleSignIn), browserTool moves the browsing to
// that Chromium: the same page is opened there, and every browser action after it (open, read, click, type, …) runs
// there too, since the sign-in's cookies live in that browser. The user watches it on the instance's desktop card
// and can Take over as usual. The detour ends when the instance's browser stops answering; the next call then goes
// back to the built-in browser.
//
// With no Linux instance, nothing moves: the result tells Argus to explain, politely and in a sentence or two, how
// to add one (New instance, then start its desktop) and that the Google connector covers Gmail and YouTube
// meanwhile. If Google still refuses the virtual desktop browser, the result says so and points to the connector.

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"sync"

	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
	"github.com/lacksonkapapahue/argus-desktop/internal/vault"
)

var browserDetour struct {
	mu        sync.Mutex
	inst, url string
	name      string
}

// detourHooks stand in for the instance browser and the instance list in tests.
var (
	detourWebHook  func(args map[string]any) string
	detourInstHook func() (id, name string, ok bool)
)

// detourInstance is the instance whose browser the built-in browser's calls go to, "" for none.
func detourInstance() (id, name string) {
	browserDetour.mu.Lock()
	defer browserDetour.mu.Unlock()
	return browserDetour.inst, browserDetour.name
}

func setDetour(id, name string) {
	browserDetour.mu.Lock()
	browserDetour.inst, browserDetour.name, browserDetour.url = id, name, ""
	browserDetour.mu.Unlock()
}

func clearDetour() { setDetour("", "") }

// detourHost is the host of the page the instance browser is on ("" for none): Fill's host check for browser_type.
func detourHost() string {
	browserDetour.mu.Lock()
	defer browserDetour.mu.Unlock()
	if browserDetour.inst == "" {
		return ""
	}
	u, err := url.Parse(browserDetour.url)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func noteDetourPage(out string) {
	if mm := pagePrefix.FindStringSubmatch(out); mm != nil {
		browserDetour.mu.Lock()
		if browserDetour.inst != "" {
			browserDetour.url = mm[1]
		}
		browserDetour.mu.Unlock()
	}
}

// detourInstanceFor picks the instance for a detour: the chat's workspace when it is one, else the first of the
// user's own instances (a bot's computer is its own). ok=false when there is none.
func (a *App) detourInstanceFor() (id, name string, ok bool) {
	if detourInstHook != nil {
		return detourInstHook()
	}
	if a == nil {
		return "", "", false
	}
	if ws := a.activeWorkspace(); ws != "" && ws != "host" {
		if inst, ok := a.termReadInstanceMeta(ws); ok {
			return inst.ID, inst.Name, true
		}
	}
	for _, inst := range a.TermInstances() {
		if inst.Owner == "" {
			return inst.ID, inst.Name, true
		}
	}
	return "", "", false
}

// browserTool is the built-in browser's tool, with Google's sign-in moved to the virtual desktop browser.
func browserTool(e *tools.Env, args map[string]any) string {
	if out, ok := detourRun(e, args); ok {
		return out
	}
	out := browserToolHost(e, args)
	if mm := pagePrefix.FindStringSubmatch(out); mm != nil && vault.IsGoogleSignIn(mm[1]) {
		return googleDetour(e, mm[1], out)
	}
	return out
}

// detourRun runs a call in the instance browser while a detour is on. ok=false: no detour (or it just ended), run
// it in the built-in browser.
func detourRun(e *tools.Env, args map[string]any) (string, bool) {
	id, _ := detourInstance()
	if id == "" {
		return "", false
	}
	act := strings.ToLower(strings.TrimSpace(tools.ArgS(args, "action")))
	if act == "eval" || act == "js" || act == "evaluate" || act == "media" || act == "images" {
		return "", false // the instance browser takes page actions only; these read the built-in browser's page
	}
	out := detourWeb(e, id, args)
	if strings.HasPrefix(out, "Error: the browser didn't start") {
		clearDetour() // the instance is gone or stopped: back to the built-in browser
		return "", false
	}
	noteDetourPage(out)
	return out + googleRefusedNote(out), true
}

func detourWeb(e *tools.Env, id string, args map[string]any) string {
	in := map[string]any{}
	for k, v := range args {
		in[k] = v
	}
	in["instance_id"] = id
	if detourWebHook != nil {
		return detourWebHook(in)
	}
	return webTool(e, in)
}

// googleDetour answers a built-in browser result that is on Google's sign-in.
func googleDetour(e *tools.Env, page, out string) string {
	id, name, ok := theApp.detourInstanceFor()
	if !ok {
		return out + googleNoInstanceNote
	}
	setDetour(id, name)
	moved := detourWeb(e, id, map[string]any{"action": "open", "url": page})
	if strings.HasPrefix(moved, "Error: ") || strings.HasPrefix(moved, "Stopped: ") {
		clearDetour()
		return out + "\nGoogle refuses sign-in in the built-in browser, and the virtual desktop browser on " + name + " didn't open (" +
			strings.TrimPrefix(moved, "Error: ") + "). " + googleConnectorLine
	}
	noteDetourPage(moved)
	return "Google refuses sign-in in the built-in browser, so the page moved to the virtual desktop browser on " + name +
		" (a full Chromium the user can watch on its desktop card). Browser actions now run there, and the sign-in stays there.\n" +
		moved + googleRefusedNote(moved)
}

// googleRefused: Google's page when it turns a browser away.
var googleRefused = regexp.MustCompile(`(?i)this browser or app may not be secure|couldn['’]t sign you in|try using a different browser`)

func googleRefusedNote(out string) string {
	if !googleRefused.MatchString(out) {
		return ""
	}
	return "\nGoogle refused this browser too. Don't try again or type the password elsewhere. " + googleConnectorLine
}

const googleConnectorLine = "For Gmail or YouTube use the Google connector (connector_tools, group gmail or youtube; suggest_connector google if it isn't connected): it signs in in the user's own browser and Argus never sees the password."

// googleNoInstanceNote: no Linux instance to move the sign-in to. Argus says it to the user in its own words.
const googleNoInstanceNote = "\nGoogle doesn't allow sign-in inside embedded browsers, and there is no virtual desktop to move this sign-in to. " +
	"Don't type a Google password here. Tell the user, warmly and in one or two sentences, that Google sign-in needs Argus's virtual desktop: " +
	"they can add one by creating a Linux instance (New instance in the workspace picker; Ubuntu or Debian) and starting its desktop, and Argus will continue there. " +
	"Mention that for Gmail or YouTube the Google connector works right away without a password (suggest_connector google)."

// detourEval runs JavaScript in the instance browser's page, for browserInspect during a detour.
func detourEval(ctx context.Context, js string, out any) (bool, error) {
	id, _ := detourInstance()
	if id == "" || detourWebHook != nil {
		return false, nil
	}
	s, err := webSession(ctx, id)
	if err != nil {
		return true, err
	}
	return true, s.conn.eval(ctx, js, out)
}
