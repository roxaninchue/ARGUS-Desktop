package main

// Unreleased (Finn, 2026-12-12: "if I say please clean up all the tabs, Argus looks at them all before closing and
// safely closes what's not needed, then asks for what is"). browser_tabs:
//
//   - list: every tab of the built-in browser with what tells whether it is still needed: its title and address,
//     who opened it (the user, Argus, or a browser task and whether that task is still working), whether it is the
//     tab in front, asleep (restored, not loaded), loading, playing sound or video, or holding text typed into a
//     field that hasn't been sent, and the start of its text. The look inside a tab is read from that tab without
//     bringing it to the front (engines with tabAddresser: WebView2, WebKitGTK); elsewhere a tab shows its title and
//     address only.
//   - list with brief=true (or action brief): one line per tab, its id, title, address, profile and a one-line status
//     (in front, who opened it, a task still in it, asleep), with no look inside it: quick on every engine.
//   - close {ids}: closes those tabs. A tab a browser task is still working in is not closed (its report would lose
//     its page); the result says which. The view's own rule holds: the last tab closed leaves a blank one.
//
// The model decides what is safe from the list; the schema and the result give it the facts, and asking the user
// about the rest is the chat's own way (no card here: closing a tab loses only that page).

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

const pureBTabsName = "browser_tabs"

// pureBTabsOn sends browser_tabs beside the browser tools.
var pureBTabsOn = true

func pureBTabsTools() []llm.Tool {
	if !pureBTabsOn {
		return nil
	}
	return []llm.Tool{pureTool(pureBTabsName, "List every tab of the built-in browser with who opened it, its browser profile, whether a task still works in it, typed text not yet sent, sound or video playing, and the start of its text; or close tabs by id; or list the browser profiles and which tabs use each; or delete a named profile with no open tabs and its sign-ins, after a yes from the user.",
		map[string]any{
			"action":  map[string]any{"type": "string", "enum": []string{"list", "close", "profiles", "forget_profile"}, "description": "list (default), close, profiles, or forget_profile"},
			"ids":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "close: the tab ids from list"},
			"profile": map[string]any{"type": "string", "description": "forget_profile: the named profile to delete, as profiles lists it"},
			"brief":   boolSchema("list: only each tab's id, title, address, profile and a one-line status, no text"),
		})}
}

// tabLook is what a tab's page says about itself (browserTabLookJS).
type tabLook struct {
	Text    string `json:"text"`
	Typed   int    `json:"typed"`   // fields holding text the user or Argus typed (not passwords' values: only that they're filled)
	Playing bool   `json:"playing"` // a video or audio element is playing
	Forms   int    `json:"forms"`
}

// browserTabLookJS reads one tab without changing it: the start of its text, filled fields, playing media.
const browserTabLookJS = `(function(){
var t = ((document.body && document.body.innerText) || '').replace(/\s+/g, ' ').trim().slice(0, 240);
var typed = 0;
document.querySelectorAll('input, textarea, [contenteditable=""], [contenteditable="true"]').forEach(function(e){
  var ty = (e.type || '').toLowerCase();
  if (['hidden','submit','button','checkbox','radio','image','reset','file','range','color'].indexOf(ty) >= 0) return;
  var v = e.isContentEditable ? (e.innerText || '').trim() : (e.value || '');
  if (v && v !== e.defaultValue && !(e.getAttribute('aria-hidden') === 'true')) typed++;
});
var playing = false;
document.querySelectorAll('video, audio').forEach(function(m){ if (!m.paused && !m.ended && m.currentTime > 0) playing = true; });
return {text: t, typed: typed, playing: playing, forms: document.forms.length};
})()`

// Test hooks (nil = the browser in use).
var (
	tabsViewHook  func() BrowserView
	tabLookHook   func(ctx context.Context, id string) (tabLook, bool)
	tabsCloseHook func(id string)
)

func tabsView() BrowserView {
	if tabsViewHook != nil {
		return tabsViewHook()
	}
	return hostBrowser.view()
}

// lookTab reads tab id from behind (false = this engine can't, or the tab is asleep or didn't answer in time).
func lookTab(ctx context.Context, id string) (tabLook, bool) {
	if tabLookHook != nil {
		return tabLookHook(ctx, id)
	}
	var l tabLook
	nb := activeNativeBrowser()
	if nb == nil {
		return l, false
	}
	ta, ok := nb.(tabAddresser)
	if !ok {
		return l, false
	}
	if _, ok := ta.TabLoading(id); !ok {
		return l, false // asleep, or gone
	}
	c, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	raw, err := ta.EvalJSTab(c, id, browserTabLookJS)
	if err != nil || raw == "" || raw == "null" {
		return l, false
	}
	if json.Unmarshal([]byte(raw), &l) != nil {
		return l, false
	}
	return l, true
}

// busyTaskTabs maps the tab id of each browser task still working to its task's handle.
func (a *App) busyTaskTabs() map[string]string {
	out := map[string]string{}
	if a.agents == nil {
		return out
	}
	for _, v := range a.agents.List("") {
		if v.Session == "" || !agents.Active(v.Status) {
			continue
		}
		if id := taskTabOf(v.Session); id != "" {
			out[id] = v.Handle
		}
	}
	return out
}

func (a *App) pureTabsRun(ctx context.Context, m map[string]any) string {
	act := strings.ToLower(strings.TrimSpace(firstStr(m, []string{"action", "op", "do"})))
	var ids []string
	switch v := m["ids"].(type) {
	case []any:
		for _, x := range v {
			if s := strings.TrimSpace(fmt.Sprint(x)); s != "" {
				ids = append(ids, s)
			}
		}
	case string:
		for _, s := range strings.Split(v, ",") {
			if s = strings.TrimSpace(s); s != "" {
				ids = append(ids, s)
			}
		}
	}
	if s := strings.TrimSpace(firstStr(m, []string{"id", "tab", "tab_id"})); s != "" {
		ids = append(ids, s)
	}
	brief := false
	if v, ok := firstVal(m, []string{"brief", "short", "compact", "summary", "terse"}); ok {
		brief, _ = anyBool(v)
	}
	switch act {
	case "brief", "list_brief", "brief_list", "short":
		return a.tabsListBrief()
	case "", "list", "ls", "show", "look":
		if act == "" && len(ids) > 0 {
			return "Not done: ids were given without an action. " + pureBTabsName + " takes {\"action\": \"close\", \"ids\": [\"…\"]}."
		}
		if brief {
			return a.tabsListBrief()
		}
		return a.tabsList(ctx)
	case "profiles", "list_profiles", "profile":
		return a.tabsProfiles()
	case "forget_profile", "delete_profile", "remove_profile", "forget":
		return a.tabsForgetProfile(firstStr(m, []string{"profile", "name"}))
	case "close", "close_tabs", "remove":
		if len(ids) == 0 {
			return "Not closed: the call had no ids. " + pureBTabsName + " list gives each tab's id."
		}
		return a.tabsClose(ids)
	}
	return "Not done: " + pureBTabsName + " does list, close, profiles or forget_profile (it had " + act + ")."
}

func (a *App) tabsList(ctx context.Context) string {
	v := tabsView()
	if !v.OK && len(v.Tabs) == 0 {
		return "The browser isn't open: no tabs."
	}
	if len(v.Tabs) == 0 {
		return "The browser has no tabs open."
	}
	busy := a.busyTaskTabs()
	var b strings.Builder
	fmt.Fprintf(&b, "%d tab(s):\n", len(v.Tabs))
	looked := 0
	for i, t := range v.Tabs {
		if ctx.Err() != nil {
			b.WriteString("(stopped before the rest)\n")
			break
		}
		title := firstNonEmpty(strings.TrimSpace(t.Title), "untitled")
		addr := t.URL
		if addr == "" || addr == "about:blank" {
			addr = "blank"
		}
		facts := tabFacts(t, v.Current, busy, true)
		look, ok := lookTab(ctx, t.ID)
		if ok {
			looked++
			if look.Typed > 0 {
				facts = append(facts, fmt.Sprintf("%d field(s) with typed text not sent", look.Typed))
			}
			if look.Playing {
				facts = append(facts, "playing sound or video")
			}
		}
		fmt.Fprintf(&b, "%d. id %s · %q · %s · %s", i+1, t.ID, clipShortCU(title, 80), clipShortCU(addr, 120), strings.Join(facts, ", "))
		if ok && look.Text != "" {
			fmt.Fprintf(&b, "\n   text: %s", clipShortCU(look.Text, 240))
		}
		b.WriteString("\n")
	}
	if looked < len(v.Tabs) {
		b.WriteString("Tabs without a text line couldn't be read from behind (asleep, or this browser reads only the tab in front): title and address only.\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// tabFacts is what is known of tab t without reading it: in front, who opened it (and whether a task still works in
// it), its profile when it isn't the default one (withProfile), asleep.
func tabFacts(t BrowserTab, current string, busy map[string]string, withProfile bool) []string {
	var facts []string
	if t.ID == current {
		facts = append(facts, "in front")
	}
	switch sess := taskOfTab(t.ID); {
	case busy[t.ID] != "":
		facts = append(facts, fmt.Sprintf("browser task %q is still working in it", busy[t.ID]))
	case sess == coopChatSess:
		facts = append(facts, "opened by "+brand.NAME)
	case sess != "":
		facts = append(facts, fmt.Sprintf("opened by browser task session %q (finished)", sess))
	case isAgentTab(t.ID):
		facts = append(facts, "opened by "+brand.NAME)
	default:
		facts = append(facts, "the user's")
	}
	if withProfile && t.Profile != profMain {
		facts = append(facts, "profile "+profileLabel(t.Profile))
	}
	if isSleepingTab(t.ID) {
		facts = append(facts, "asleep")
	}
	switch in, until := coopUserIn(t.ID); {
	case in && until.IsZero():
		facts = append(facts, "the user took it over")
	case in:
		facts = append(facts, "the user is using it")
	}
	return facts
}

// tabsListBrief is browser_tabs list with brief=true: one line per tab with its id, title, address, profile and a
// one-line status. No tab is read (no text, typed fields or media), so it is quick whatever the engine.
func (a *App) tabsListBrief() string {
	v := tabsView()
	if !v.OK && len(v.Tabs) == 0 {
		return "The browser isn't open: no tabs."
	}
	if len(v.Tabs) == 0 {
		return "The browser has no tabs open."
	}
	busy := a.busyTaskTabs()
	var b strings.Builder
	fmt.Fprintf(&b, "%d tab(s):\n", len(v.Tabs))
	for _, t := range v.Tabs {
		title := firstNonEmpty(strings.TrimSpace(t.Title), "untitled")
		addr := t.URL
		if addr == "" || addr == "about:blank" {
			addr = "blank"
		}
		fmt.Fprintf(&b, "- id %s · %q · %s · profile %s · %s\n", t.ID, clipShortCU(title, 80), clipShortCU(addr, 120),
			profileLabel(t.Profile), strings.Join(tabFacts(t, v.Current, busy, false), ", "))
	}
	return strings.TrimRight(b.String(), "\n")
}

func (a *App) tabsClose(ids []string) string {
	v := tabsView()
	have := map[string]BrowserTab{}
	for _, t := range v.Tabs {
		have[t.ID] = t
	}
	busy := a.busyTaskTabs()
	var closed, kept, missing []string
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		t, ok := have[id]
		if !ok {
			missing = append(missing, id)
			continue
		}
		name := fmt.Sprintf("%q", clipShortCU(firstNonEmpty(firstNonEmpty(t.Title, t.URL), "untitled"), 60))
		if h := busy[id]; h != "" {
			kept = append(kept, fmt.Sprintf("%s (browser task %q is working in it)", name, h))
			continue
		}
		if why := coopRefuseClose(id); why != "" { // dual access (browser_coop.go)
			kept = append(kept, fmt.Sprintf("%s (%s)", name, why))
			continue
		}
		if tabsCloseHook != nil {
			tabsCloseHook(id)
		} else {
			theApp.BrowserCloseTab(id)
		}
		closed = append(closed, name)
	}
	var parts []string
	if len(closed) > 0 {
		parts = append(parts, fmt.Sprintf("Closed %d tab(s): %s.", len(closed), strings.Join(closed, ", ")))
	} else {
		parts = append(parts, "Closed no tabs.")
	}
	if len(kept) > 0 {
		parts = append(parts, "Not closed: "+strings.Join(kept, ", ")+".")
	}
	if len(missing) > 0 {
		parts = append(parts, "No tab with id "+strings.Join(missing, ", ")+" (closed already?).")
	}
	left := len(tabsView().Tabs)
	parts = append(parts, fmt.Sprintf("%d tab(s) open now.", left))
	return strings.Join(parts, " ")
}

// isSleepingTab says the tab was restored asleep (shown, not loaded; browser_session.go).
func isSleepingTab(id string) bool { return isSleepTab(id) }

// tabsProfiles answers browser_tabs profiles: every profile, what kind it is and which tabs are in it.
func (a *App) tabsProfiles() string {
	v := tabsView()
	var b strings.Builder
	b.WriteString("Browser profiles (browser_open profile=… opens a tab in one; different profiles share no cookies or sign-ins):\n")
	for _, p := range listProfiles(v.Tabs) {
		var kind string
		switch p.Kind {
		case "default":
			kind = "the shared main profile (every tab the user opens)"
		case "named":
			kind = "isolated, kept across restarts"
		default:
			kind = "isolated, throwaway: deleted when its last tab closes"
		}
		tabs := "no tabs open"
		if len(p.Tabs) > 0 {
			tabs = "tabs " + strings.Join(p.Tabs, ", ")
		}
		fmt.Fprintf(&b, "- %s · %s · %s\n", p.Name, kind, tabs)
	}
	if ok, why := profilesSupported(activeNativeBrowser()); !ok && tabsViewHook == nil {
		b.WriteString("This browser can't open tabs in other profiles: " + why + ".\n")
	}
	return strings.TrimRight(b.String(), "\n")
}
