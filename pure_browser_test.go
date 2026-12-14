package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

var stage8Browser = []string{"browser_open", "browser_read", "browser_click", "browser_type", "browser_screenshot", "browser_api", "browser_close"}
var stage8Sent = append(append([]string{}, stage7Sent...), stage8Browser...)

// fakeBrowser is the browser the tests drive: one page at a time, its elements by number.
type fakeBrowser struct {
	url   string
	els   map[int]browserEl
	calls []string
}

func (f *fakeBrowser) page() string {
	return fmt.Sprintf("Page: %q · %s\nElements (click or type by number):\n[1] link \"Next\"\n(+3 more off screen: scroll, or read with full=true)\nText: hello", "T", f.url)
}

// pureBrowserApp is pureWebApp with the browser replaced by f, and pureSet (Stage 8) sent.
func pureBrowserApp(t *testing.T, mode string) (*App, *session, *fakeBrowser) {
	t.Helper()
	a, s := pureWebApp(t, mode)
	s.id = "browsertest-1"
	f := &fakeBrowser{url: "about:blank", els: map[int]browserEl{}}
	oldB, oldE, oldA, oldS := pureBrowserHook, pureBrowserElHook, pureAPIHook, deskSeesOverride
	t.Cleanup(func() { pureBrowserHook, pureBrowserElHook, pureAPIHook, deskSeesOverride = oldB, oldE, oldA, oldS })
	pureToolsHook = func() []llm.Tool { return pureSet() }
	pureBrowserHook = func(ctx context.Context, act string, args map[string]any) string {
		f.calls = append(f.calls, act)
		switch act {
		case "open":
			f.url = fmt.Sprint(args["url"])
			return "OK (0.1s) · Opened " + f.url + "\n" + f.page()
		case "click":
			if el := f.els[browserRefOf(args["ref"])]; el.Href != "" {
				f.url = el.Href
			}
			return fmt.Sprintf("OK (0.1s) · Clicked [%v]\n%s", args["ref"], f.page())
		case "type":
			return fmt.Sprintf("OK (0.1s) · Typed %q into [%v]\n%s", args["text"], args["ref"], f.page())
		case "screenshot":
			if sink := tools.SinkOf(ctx); sink != nil {
				p := filepath.Join(t.TempDir(), "shot.jpg")
				_ = os.WriteFile(p, []byte{0xff, 0xd8, 0xff}, 0o644)
				sink.Add(tools.Image{Path: p, Mime: "image/jpeg", Caption: "Screenshot of the page after this browser call."})
				return "OK (0.1s) · " + f.page() + "\n[Screenshot of the page attached: you see it right after this result.]"
			}
			return "no sink"
		case "close":
			return "Closed the tab \"T\". 1 tab(s) open now."
		}
		return "OK (0.1s) · " + f.page()
	}
	pureBrowserElHook = func(ref int) browserEl {
		el, ok := f.els[ref]
		if !ok {
			return browserEl{Page: f.url}
		}
		el.Found, el.Page = true, f.url
		return el
	}
	return a, s, f
}

func brun(a *App, ctx context.Context, s *session, name string, m map[string]any) string {
	out, _ := pureFixCalls([]llm.ToolCall{webCall("1", name, m)}, stage8Sent...)
	return a.pureRun(ctx, s, out[0])
}

// The set: twenty-four tools on (screenshot only for a model that sees); pureBrowserOn = false is the 0.38.0
// candidate set exactly. The schemas give no instruction, and the system line names each tool with one clause.
func TestPureBrowserOffIs038Set(t *testing.T) {
	var n []string
	for _, tl := range pureBrowserSet() {
		n = append(n, tl.Function.Name)
	}
	if strings.Join(n, ",") != strings.Join(stage8Sent, ",") {
		t.Fatalf("on: %v", n)
	}
	s7, _ := json.Marshal(pureMemorySet())
	pureBrowserOn = false
	off, _ := json.Marshal(pureSet())
	pureBrowserOn = true
	if string(off) != string(s7) {
		t.Fatal("off isn't the 0.38.0 set")
	}
	w, _ := json.Marshal(pureBrowserTools())
	if len(w) > 2600 {
		t.Fatalf("browser schemas are %d bytes", len(w))
	}
	for _, tl := range pureBrowserTools() {
		b, _ := json.Marshal(tl)
		d := strings.ToLower(string(b))
		for _, x := range []string{"never", "must", "always", "should", "use this", "when to", "don't", "try", "prefer", "ask the user"} {
			if strings.Contains(d, x) {
				t.Fatalf("%s gives an instruction (%q)", tl.Function.Name, x)
			}
		}
	}
	line := pureToolsLine(pureTerm{Shell: "bash", OS: "Linux"}, stage8Sent...)
	for _, want := range []string{"24 tools are connected",
		"browser_open, which opens a web page in the app's built-in browser (a real browser with its own profile, which the user can watch and take over) and returns the page as text with numbered elements",
		"browser_click, which clicks a numbered element", "browser_screenshot, which takes a picture of the browser's page that you see with its result",
		"browser_api, which lists the XHR and fetch requests", "and browser_close, which closes the browser's current tab. Nothing else is connected: you can't see the user's screen. "} {
		if !strings.Contains(line+" ", want) {
			t.Fatalf("missing %q: %q", want, line)
		}
	}
	if strings.Contains(line, "browser window") {
		t.Fatal("the line still says no browser")
	}
	if old := pureToolsLine(pureTerm{Shell: "bash", OS: "Linux"}, stage7Sent...); !strings.HasSuffix(old, "you can't see the user's screen or open a browser window.") {
		t.Fatalf("0.38.0 line changed: %q", old)
	}
}

// "screenshot if vision": a model that can't see isn't sent browser_screenshot.
func TestPureBrowserScreenshotOnlyForVision(t *testing.T) {
	a, _, _ := pureBrowserApp(t, "ask")
	deskSeesOverride = func() bool { return false }
	set := a.pureSees(pureSet())
	if toolSent(set, pureBShotName) || !toolSent(set, pureBOpenName) || len(set) != len(stage8Sent)-1+len(pureBMediaTools())+len(pureAttachTools())+len(pureExtrasTools())+1+len(pureProgramTools())+len(pureManualTools())+len(pureSecretTools())+len(pureDocTools())+len(pureSkillTools())+len(pureViewTools())+len(pureBGestureTools())+len(pureBTabsTools()) { // browser_media (browser_media.go), attach_file (reply_files.go), +1: argus_status, add_model_program (pure_programs.go), then argus_docs (pure_manual.go); then the secret tools (0.40.0), the document tools and views (pure_views.go)
		t.Fatalf("no vision: %d tools", len(set))
	}
	deskSeesOverride = func() bool { return true }
	if !toolSent(a.pureSees(pureSet()), pureBShotName) {
		t.Fatal("vision: no screenshot")
	}
	// Called anyway with no picture sink, it says why, as a fact.
	a2, s, _ := pureBrowserApp(t, "ask")
	res := brun(a2, withDeclines(context.Background()), s, "browser_screenshot", map[string]any{})
	if !strings.HasPrefix(res, "Not taken: ") || !pureNotRun(res) {
		t.Fatalf("no sink: %q", res)
	}
	noInstruction(t, res)
}

// Other agents' names and argument shapes land on the seven tools.
func TestPureBrowserAliases(t *testing.T) {
	cases := []struct{ name, args, want, wantArgs string }{
		{"browser_navigate", `{"url":"example.com"}`, "browser_open", `{"url":"example.com"}`},
		{"goto", `{"href":"https://a.b"}`, "browser_open", `{"url":"https://a.b"}`},
		{"browser_snapshot", `{}`, "browser_read", `{}`},
		{"browser_get_text", `{"fullPage":true}`, "browser_read", `{"full":true}`},
		{"browser_click", `{"element":"Submit button","ref":"e12"}`, "browser_click", `{"ref":12}`},
		{"click_element", `{"index":"[4]"}`, "browser_click", `{"ref":4}`},
		{"browser_type", `{"ref":"e3","text":"hi","submit":true}`, "browser_type", `{"ref":3,"submit":true,"text":"hi"}`},
		{"fill", `{"element_id":5,"value":"x@y.z"}`, "browser_type", `{"ref":5,"text":"x@y.z"}`},
		{"browser_select_option", `{"ref":7,"values":["Lusaka"]}`, "browser_type", `{"ref":7,"text":"Lusaka"}`},
		{"browser_take_screenshot", `{}`, "browser_screenshot", `{}`},
		{"browser", `{"action":"click","ref":3}`, "browser_click", `{"ref":3}`},
		{"browser", `{"action":"open","url":"x.com"}`, "browser_open", `{"url":"x.com"}`},
		{"browser_network_requests", `{}`, "browser_api", `{}`},
		{"browser_fetch", `{"url":"/api/x","method":"post","data":{"a":1}}`, "browser_api", `{"body":"{\"a\":1}","method":"POST","url":"/api/x"}`},
		{"browser_close", `{}`, "browser_close", `{}`},
		{"close_tab", `{}`, "browser_close", `{}`},
		{"fetch_url", `{"url":"https://a.b"}`, "fetch_page", `{"url":"https://a.b"}`}, // Stage 6's stay Stage 6's
	}
	for _, c := range cases {
		out, _ := pureFixCalls([]llm.ToolCall{fileCall("1", c.name, c.args)}, stage8Sent...)
		if out[0].Function.Name != c.want || out[0].Function.Arguments != c.wantArgs {
			t.Fatalf("%s %s → %s %s", c.name, c.args, out[0].Function.Name, out[0].Function.Arguments)
		}
	}
	// Without the browser sent, its names aren't taken (Stage 7 unchanged).
	if out, _ := pureFixCalls([]llm.ToolCall{fileCall("1", "browser_navigate", `{"url":"x"}`)}, stage7Sent...); isPureBrowser(out[0].Function.Name) {
		t.Fatal("browser name mapped with no browser sent")
	}
}

// What asks is read off the element, in code.
func TestBrowserRisk(t *testing.T) {
	cases := []struct {
		el    browserEl
		enter bool
		ask   bool
	}{
		{browserEl{Tag: "a", Name: "Next page", Href: "https://x/2"}, false, false},
		{browserEl{Tag: "button", Name: "Show more"}, false, false},
		{browserEl{Tag: "input", Type: "checkbox", Name: "Remember me", InForm: true, Method: "post"}, false, false},
		{browserEl{Tag: "button", Name: "Search", InForm: true, Method: "get", Submits: true}, false, false},
		{browserEl{Tag: "button", Name: "Continue", InForm: true, Method: "post", Submits: true}, false, true},
		{browserEl{Tag: "button", Name: "Next", InForm: true, Method: "get", Submits: true, Password: true}, false, true},
		{browserEl{Tag: "button", Name: "Place order"}, false, true},
		{browserEl{Tag: "a", Name: "Sign in", Href: "https://x/login"}, false, true},
		{browserEl{Tag: "button", Name: "Buy now"}, false, true},
		{browserEl{Tag: "div", Role: "button", Name: "Post"}, false, true},
		{browserEl{Tag: "button", Name: "Delete repository"}, false, true},
		{browserEl{Tag: "input", Type: "search", Name: "q", Search: true}, true, false},
		{browserEl{Tag: "input", Type: "text", Name: "q", InForm: true, Method: "get"}, true, false},
		{browserEl{Tag: "input", Type: "text", Name: "Email", InForm: true, Method: "post"}, true, true},
		{browserEl{Tag: "input", Type: "password", Name: "Password", InForm: true, Method: "get", Password: true}, true, true},
		{browserEl{Tag: "textarea", Name: "Message"}, true, true},
		{browserEl{Tag: "div", Role: "textbox", Name: "Write a reply"}, true, true},
	}
	for _, c := range cases {
		if got := browserRisk(c.el, c.enter) != ""; got != c.ask {
			t.Fatalf("%+v enter=%v: ask=%v (%q)", c.el, c.enter, got, browserRisk(c.el, c.enter))
		}
	}
}

// A plain click never asks, in any mode, Plan included. A click that submits, signs in, buys, posts or sends asks in
// Ask and Auto, asks in Full access only when it buys, posts, sends or deletes (Push B), and doesn't run in Plan. A no holds the rest of the turn, commands included.
func TestPureBrowserClickApproval(t *testing.T) {
	a, s, f := pureBrowserApp(t, "ask")
	f.url = "https://shop.example.com/cart"
	f.els[1] = browserEl{Tag: "a", Name: "Next", Href: "https://shop.example.com/2"}
	f.els[2] = browserEl{Tag: "button", Name: "Place order", InForm: true, Method: "post", Submits: true}
	var cards []string
	answer := false
	pureConfirmHook = func(d string) bool { cards = append(cards, d); return answer }
	for _, mode := range []string{"ask", "auto", "autopilot"} {
		for _, wm := range []string{"build", "plan"} {
			a.prefs.Composer.Approval, a.prefs.Composer.WorkMode = mode, wm
			f.url = "https://shop.example.com/cart"
			if res := brun(a, withDeclines(context.Background()), s, "browser_click", map[string]any{"ref": 1}); !strings.HasPrefix(res, "OK (0.1s) · Clicked [1]\nPage: ") {
				t.Fatalf("%s/%s plain click: %q", mode, wm, res)
			}
		}
	}
	if len(cards) != 0 {
		t.Fatalf("a plain click asked: %v", cards)
	}
	a.prefs.Composer.WorkMode = "build"
	for _, mode := range []string{"ask", "auto"} {
		a.prefs.Composer.Approval = mode
		cards = nil
		ctx := withDeclines(context.Background())
		f.url = "https://shop.example.com/cart"
		res := brun(a, ctx, s, "browser_click", map[string]any{"ref": 2})
		if res != "Not clicked: the user declined this click." || len(cards) != 1 || cards[0] != `button "Place order" · shop.example.com/cart` {
			t.Fatalf("%s declined: %q %v", mode, res, cards)
		}
		// The no holds: the same click, and a command that would ask, get no card.
		if res := brun(a, ctx, s, "browser_click", map[string]any{"ref": 2}); !strings.HasPrefix(res, "Not clicked: the user declined a browser action earlier in this turn") || len(cards) != 1 {
			t.Fatalf("%s held: %q", mode, res)
		}
		if res := a.pureRun(ctx, s, fileCall("2", "run_shell", `{"command":"touch x"}`)); !strings.HasPrefix(res, "Not run: the user declined a browser action earlier in this turn") || len(cards) != 1 {
			t.Fatalf("%s command held: %q", mode, res)
		}
		// A read still runs after the no.
		if res := brun(a, ctx, s, "browser_read", map[string]any{}); !strings.Contains(res, "Page: ") {
			t.Fatalf("read after no: %q", res)
		}
	}
	answer = true
	a.prefs.Composer.Approval = "ask"
	if res := brun(a, withDeclines(context.Background()), s, "browser_click", map[string]any{"ref": 2}); !strings.HasPrefix(res, "OK (0.1s) · Clicked [2]") {
		t.Fatalf("yes: %q", res)
	}
	// Push B (Argus_Loop.md Invariant 7): Full access still asks before a click that buys; a yes clicks.
	cards = nil
	a.prefs.Composer.Approval = "autopilot"
	if res := brun(a, withDeclines(context.Background()), s, "browser_click", map[string]any{"ref": 2}); !strings.HasPrefix(res, "OK (0.1s) · Clicked [2]") || len(cards) != 1 || cards[0] != `button "Place order" · shop.example.com/cart` {
		t.Fatalf("full access: %q %v", res, cards)
	}
	a.prefs.Composer.WorkMode = "plan"
	n := len(f.calls)
	if res := brun(a, withDeclines(context.Background()), s, "browser_click", map[string]any{"ref": 2}); res != "Not clicked: Plan mode. It submits a form that sends data." || len(f.calls) != n {
		t.Fatalf("plan: %q", res)
	}
	a.prefs.Composer.WorkMode = "build"
	if res := brun(a, withDeclines(context.Background()), s, "browser_click", map[string]any{"ref": 9}); res != "Not clicked: no element [9] on the page now (shop.example.com/cart). browser_read numbers the page's elements." {
		t.Fatalf("missing: %q", res)
	}
	if res := brun(a, withDeclines(context.Background()), s, "browser_click", map[string]any{}); !strings.HasPrefix(res, "Not clicked: the call had no element number.") {
		t.Fatalf("no ref: %q", res)
	}
}

// Typing asks for a password field and for Enter that sends; a password never shows on the card.
func TestPureBrowserTypeApproval(t *testing.T) {
	a, s, f := pureBrowserApp(t, "auto")
	f.url = "https://accounts.example.com/login"
	f.els[1] = browserEl{Tag: "input", Type: "search", Name: "Search", Search: true}
	f.els[2] = browserEl{Tag: "input", Type: "password", Name: "Password", InForm: true, Method: "post", Password: true}
	f.els[3] = browserEl{Tag: "textarea", Name: "Message"}
	var cards []string
	pureConfirmHook = func(d string) bool { cards = append(cards, d); return true }
	if res := brun(a, withDeclines(context.Background()), s, "browser_type", map[string]any{"ref": 1, "text": "shoes", "submit": true}); !strings.HasPrefix(res, `OK (0.1s) · Typed "shoes" into [1]`) || len(cards) != 0 {
		t.Fatalf("search: %q %v", res, cards)
	}
	if res := brun(a, withDeclines(context.Background()), s, "browser_type", map[string]any{"ref": 3, "text": "hello"}); !strings.HasPrefix(res, "OK") || len(cards) != 0 {
		t.Fatalf("typing without Enter: %q %v", res, cards)
	}
	if res := brun(a, withDeclines(context.Background()), s, "browser_type", map[string]any{"ref": 3, "text": "hello", "submit": true}); !strings.HasPrefix(res, "OK") || len(cards) != 1 || cards[0] != `"hello" into text box "Message", then Enter · accounts.example.com/login` {
		t.Fatalf("send: %q %v", res, cards)
	}
	if res := brun(a, withDeclines(context.Background()), s, "browser_type", map[string]any{"ref": 2, "text": "s3cret!"}); !strings.HasPrefix(res, "OK") || len(cards) != 2 || cards[1] != `7 hidden characters into password field "Password" · accounts.example.com/login` {
		t.Fatalf("password: %q %v", res, cards)
	}
	a.prefs.Composer.WorkMode = "plan"
	if res := brun(a, withDeclines(context.Background()), s, "browser_type", map[string]any{"ref": 2, "text": "x"}); res != "Not typed: Plan mode. It types into a password field." {
		t.Fatalf("plan: %q", res)
	}
	if res := brun(a, withDeclines(context.Background()), s, "browser_type", map[string]any{"ref": 1, "text": "x"}); !strings.HasPrefix(res, "OK") {
		t.Fatalf("plan search: %q", res)
	}
	if res := brun(a, withDeclines(context.Background()), s, "browser_type", map[string]any{"ref": 1}); !strings.HasPrefix(res, "Not typed: the call had no text.") {
		t.Fatalf("no text: %q", res)
	}
}

// Opening a public page never asks; a page on this computer or its network asks like fetch_page, and a yes covers
// that host for the rest of the turn. A file path is refused with a fact.
func TestPureBrowserOpenPrivate(t *testing.T) {
	a, s, f := pureBrowserApp(t, "ask")
	var cards []string
	answer := false
	pureConfirmHook = func(d string) bool { cards = append(cards, d); return answer }
	for _, wm := range []string{"build", "plan"} {
		a.prefs.Composer.WorkMode = wm
		if res := brun(a, withDeclines(context.Background()), s, "browser_open", map[string]any{"url": "example.com"}); !strings.HasPrefix(res, "OK (0.1s) · Opened https://example.com\nPage: ") {
			t.Fatalf("%s public: %q", wm, res)
		}
	}
	if len(cards) != 0 {
		t.Fatal("public page asked")
	}
	if res := brun(a, withDeclines(context.Background()), s, "browser_open", map[string]any{"url": "localhost:3000"}); res != "Not opened: Plan mode. localhost:3000 is on this computer or its network." {
		t.Fatalf("plan private: %q", res)
	}
	a.prefs.Composer.WorkMode = "build"
	ctx := withDeclines(context.Background())
	if res := brun(a, ctx, s, "browser_open", map[string]any{"url": "localhost:3000"}); res != "Not opened: the user declined opening this page." || len(cards) != 1 || cards[0] != "http://localhost:3000" {
		t.Fatalf("declined: %q %v", res, cards)
	}
	answer = true
	ctx = withDeclines(context.Background())
	if res := brun(a, ctx, s, "browser_open", map[string]any{"url": "http://localhost:3000/app"}); !strings.HasPrefix(res, "OK") || f.url != "http://localhost:3000/app" || len(cards) != 2 {
		t.Fatalf("yes: %q", res)
	}
	if res := brun(a, ctx, s, "browser_read", map[string]any{}); !strings.Contains(res, "Text: hello") || len(cards) != 2 {
		t.Fatalf("read after yes asked again: %q %v", res, cards)
	}
	// A new turn, the browser still on localhost: reading it asks, and a no withholds the text.
	answer = false
	res := brun(a, withDeclines(context.Background()), s, "browser_read", map[string]any{})
	if res != "The browser is now on http://localhost:3000/app, which is on this computer or its network. Its text isn't shown: the user declined reading it." || len(cards) != 3 {
		t.Fatalf("withheld: %q", res)
	}
	noInstruction(t, res)
	for _, p := range []string{"/etc/passwd", "~/x.html", "file:///tmp/a.html", `C:\x.html`} {
		if res := brun(a, withDeclines(context.Background()), s, "browser_open", map[string]any{"url": p}); !strings.HasPrefix(res, "Not opened: "+p+" is a file on this computer") {
			t.Fatalf("%s: %q", p, res)
		}
	}
	if res := brun(a, withDeclines(context.Background()), s, "browser_open", map[string]any{"url": "ftp://x.org"}); res != "Not opened: only http and https addresses are opened (this one is ftp)." {
		t.Fatalf("ftp: %q", res)
	}
}

// Auto opens and reads a page on this computer without a card; another machine on the network still asks.
func TestPureBrowserAutoLocal(t *testing.T) {
	a, s, f := pureBrowserApp(t, "auto")
	oldH := pureHostHook
	t.Cleanup(func() { pureHostHook = oldH })
	pureHostHook = func(h string) bool { return h != "example.com" }
	var cards []string
	pureConfirmHook = func(d string) bool { cards = append(cards, d); return false }
	a.prefs.Composer.WorkMode = "build"
	for _, u := range []string{"http://localhost:8765/", "127.0.0.1:3000", "http://0.0.0.0:8877/"} {
		if res := brun(a, withDeclines(context.Background()), s, "browser_open", map[string]any{"url": u}); !strings.HasPrefix(res, "OK") {
			t.Fatalf("%s: %q", u, res)
		}
		if res := brun(a, withDeclines(context.Background()), s, "browser_read", map[string]any{}); !strings.Contains(res, "Text: hello") {
			t.Fatalf("read %s: %q", u, res)
		}
	}
	if len(cards) != 0 {
		t.Fatalf("asked: %v", cards)
	}
	if res := brun(a, withDeclines(context.Background()), s, "browser_open", map[string]any{"url": "http://192.168.1.20:8000/"}); res != "Not opened: the user declined opening this page." || len(cards) != 1 {
		t.Fatalf("LAN: %q %v %s", res, cards, f.url)
	}
	a.prefs.Composer.WorkMode = "plan"
	if res := brun(a, withDeclines(context.Background()), s, "browser_open", map[string]any{"url": "localhost:3000"}); !strings.HasPrefix(res, "Not opened: Plan mode.") {
		t.Fatalf("plan: %q", res)
	}
}

// The old tool's advice is taken out of a result; what happened stays.
func TestPureBrowserFacts(t *testing.T) {
	p := webFormat(webPage{URL: "https://x.com", Title: "Just a moment...", Text: "Verify you are human", Els: []string{`[1] button "Go"`}, More: 4}, "Opened https://x.com")
	out := pureBrowserFacts("OK (1.0s) · " + p)
	for _, bad := range []string{"Don't retry", "Next: find", "scroll, or read"} {
		if strings.Contains(out, bad) {
			t.Fatalf("advice left (%q): %q", bad, out)
		}
	}
	for _, want := range []string{"Opened https://x.com", "The page looks like it refused this browser (the page says", "Elements:\n[1] button \"Go\"", "(+4 more elements off screen; full=true lists the whole page)"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q: %q", want, out)
		}
	}
	nav := pureBrowserFacts("Couldn't load https://nope.zz: net::ERR_NAME_NOT_RESOLVED" + webNavHint("NAME_NOT_RESOLVED"))
	if nav != "Couldn't load https://nope.zz: net::ERR_NAME_NOT_RESOLVED" {
		t.Fatalf("nav: %q", nav)
	}
	noInstruction(t, out)
}

func TestJSONShape(t *testing.T) {
	got := jsonShape(`{"total":3,"items":[{"id":1,"name":"a","tags":["x"],"meta":{"k":1}}],"ok":true,"next":null}`)
	want := "{items: [{id: number, meta: {…}, name: string, tags: […]}], next: null, ok: boolean, total: number}"
	if got != want {
		t.Fatalf("shape: %q", got)
	}
	if jsonShape("<html>") != "" || jsonShape(`[]`) != "[]" {
		t.Fatal("not json")
	}
}

// browser_api: list what the page called on its own site, GET without asking, anything else like a command, other
// sites refused, and guarded endpoints or refusals answered with the fact that the page itself does it.
func TestPureBrowserAPI(t *testing.T) {
	a, s, _ := pureBrowserApp(t, "ask")
	var calls []string
	pureAPIHook = &apiFake{Page: "https://shop.example.com/cart", Reqs: []apiReq{
		{Method: "GET", URL: "https://shop.example.com/api/cart", Status: 200, Mime: "application/json", Shape: "{items: [{id: number}]}", Headers: []string{"accept"}},
		{Method: "POST", URL: "https://shop.example.com/api/order", Status: 200, Mime: "application/json", Headers: []string{"content-type", "x-csrf-token"}},
		{Method: "GET", URL: "https://cdn.other.com/x.json", Status: 200},
	}, Call: func(method, u, body string) (int, string, string, error) {
		calls = append(calls, method+" "+u+" "+body)
		if strings.HasSuffix(u, "/api/admin") {
			return 403, "application/json", `{"error":"forbidden"}`, nil
		}
		return 200, "application/json; charset=utf-8", `{"items":[{"id":1}]}`, nil
	}}
	var cards []string
	answer := false
	pureConfirmHook = func(d string) bool { cards = append(cards, d); return answer }
	ctx := withDeclines(context.Background())
	list := brun(a, ctx, s, "browser_api", map[string]any{})
	if !strings.HasPrefix(list, "Requests the page made to https://shop.example.com, newest first (2):\nPOST /api/order · 200 · application/json · sends x-csrf-token\nGET /api/cart · 200 · application/json · {items: [{id: number}]}") || strings.Contains(list, "cdn.other") {
		t.Fatalf("list: %q", list)
	}
	for _, wm := range []string{"build", "plan"} {
		a.prefs.Composer.WorkMode = wm
		res := brun(a, ctx, s, "browser_api", map[string]any{"url": "/api/cart"})
		if !strings.HasPrefix(res, "HTTP 200 · GET https://shop.example.com/api/cart · application/json\n\n{\n \"items\"") {
			t.Fatalf("%s get: %q", wm, res)
		}
		noInstruction(t, res)
	}
	if len(cards) != 0 {
		t.Fatal("a GET asked")
	}
	if res := brun(a, ctx, s, "browser_api", map[string]any{"url": "/api/order", "method": "POST", "body": "{}"}); res != "Not called: when the page calls POST /api/order it sends a x-csrf-token header, which a direct call doesn't have. browser_click and browser_type use the page itself." {
		t.Fatalf("guarded: %q", res)
	}
	if res := brun(a, ctx, s, "browser_api", map[string]any{"url": "/api/wishlist", "method": "POST", "body": `{"id":1}`}); res != "Not called: Plan mode. POST can change something on shop.example.com." {
		t.Fatalf("plan post: %q", res)
	}
	a.prefs.Composer.WorkMode = "build"
	n := len(calls)
	if res := brun(a, ctx, s, "browser_api", map[string]any{"url": "/api/wishlist", "method": "POST", "body": `{"id":1}`}); res != "Not called: the user declined this request." || len(cards) != 1 || cards[0] != "POST https://shop.example.com/api/wishlist\n{\"id\":1}" || len(calls) != n {
		t.Fatalf("declined: %q %v", res, cards)
	}
	if res := a.pureRun(ctx, s, fileCall("2", "file_write", `{"path":"a.txt","content":"x"}`)); !strings.HasPrefix(res, "Not written: the user declined a browser action earlier in this turn") {
		t.Fatalf("write held: %q", res)
	}
	answer = true
	if res := brun(a, withDeclines(context.Background()), s, "browser_api", map[string]any{"url": "/api/wishlist", "method": "POST", "body": `{"id":1}`}); !strings.HasPrefix(res, "HTTP 200 · POST") || len(calls) != n+1 {
		t.Fatalf("yes: %q", res)
	}
	if res := brun(a, ctx, s, "browser_api", map[string]any{"url": "https://evil.example.org/api"}); res != "Not called: https://evil.example.org isn't the page's site (https://shop.example.com); only the page's own site is called." {
		t.Fatalf("other site: %q", res)
	}
	if res := brun(a, ctx, s, "browser_api", map[string]any{"url": "/api/admin"}); !strings.HasSuffix(res, "The site refused the direct call (HTTP 403): it may need a token the page holds. browser_click and browser_type use the page itself.") {
		t.Fatalf("403: %q", res)
	}
	pureAPIHook.Native = true
	if res := brun(a, ctx, s, "browser_api", map[string]any{}); !strings.HasPrefix(res, "Not called: the built-in browser here is this computer's own web view, which has no DevTools") {
		t.Fatalf("native: %q", res)
	}
	pureAPIHook.Native, pureAPIHook.Page = false, "about:blank"
	if res := brun(a, ctx, s, "browser_api", map[string]any{}); res != "Not called: the browser has no web page open (about:blank). browser_open opens one." {
		t.Fatalf("no page: %q", res)
	}
	if pureChanges(pureBAPIName, `{"url":"/x"}`) || !pureChanges(pureBAPIName, `{"url":"/x","method":"POST"}`) || pureChanges(pureBReadName, `{}`) || !pureChanges(pureBClickName, `{"ref":1}`) {
		t.Fatal("pureChanges")
	}
	if res := brun(a, ctx, s, "browser_close", map[string]any{}); res != "Closed the tab \"T\". 1 tab(s) open now." {
		t.Fatalf("close: %q", res)
	}
}

// A turn with a picture: a model that sees gets browser_screenshot's picture right after the result, in that request
// only; the saved history keeps the result text and no picture.
func TestPureBrowserScreenshotTurn(t *testing.T) {
	a, s, _ := pureBrowserApp(t, "ask")
	deskSeesOverride = func() bool { return true }
	pureToolsHook = func() []llm.Tool { return a.pureSees(pureSet()) }
	var reqs [][]llm.Message
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		reqs = append(reqs, msgs)
		switch len(reqs) {
		case 1:
			return &llm.Result{ToolCalls: []llm.ToolCall{webCall("o1", "browser_navigate", map[string]any{"url": "example.com"})}, Finish: "tool_calls"}, nil
		case 2:
			return &llm.Result{ToolCalls: []llm.ToolCall{webCall("s1", "take_screenshot", map[string]any{})}, Finish: "tool_calls"}, nil
		}
		return &llm.Result{Text: "It shows a page.", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "open example.com and look"})
	a.runPure(context.Background(), s, &turnTrace{})
	if len(reqs) != 3 {
		t.Fatalf("%d requests", len(reqs))
	}
	if !strings.Contains(reqs[0][0].Content, "browser_screenshot, which takes a picture") {
		t.Fatal("line doesn't name the screenshot")
	}
	last := reqs[2][len(reqs[2])-1]
	if last.Role != "user" || len(last.Attach) != 1 || !strings.HasPrefix(last.Content, "[Tool picture, not a message from the user]") {
		t.Fatalf("no picture after the result: %+v", last)
	}
	if prev := reqs[2][len(reqs[2])-2]; prev.Role != "tool" || !strings.Contains(prev.Content, "[Screenshot of the page attached") {
		t.Fatalf("result: %+v", prev)
	}
	for _, m := range reqs[1] {
		if len(m.Attach) > 0 {
			t.Fatal("a picture before the screenshot")
		}
	}
	for _, m := range s.hist {
		if len(m.Attach) > 0 || strings.HasPrefix(m.Content, "[Tool picture") {
			t.Fatal("the picture was saved")
		}
	}
	if _, err := os.Stat(last.Attach[0].Path); err == nil {
		t.Fatal("the picture file is still there")
	}
}

// B5 (Push B review, 2026-12-14): in Full access a browser_api write (POST/PUT/PATCH/DELETE) went out with no card
// (pure_browser_api.go). It now goes through the same floor card as a click that buys or posts (pureFloorWhy: no
// Always allow, floorWait, a no holds for the turn); GET and HEAD still run on their own.
func TestPureBrowserAPIFullAccessFloor(t *testing.T) {
	a, s, _ := pureBrowserApp(t, "autopilot")
	a.prefs.Composer.WorkMode = "build"
	var calls []string
	pureAPIHook = &apiFake{Page: "https://shop.example.com/cart", Call: func(method, u, body string) (int, string, string, error) {
		calls = append(calls, method+" "+u)
		return 200, "application/json", `{"ok":true}`, nil
	}}
	var cards []string
	answer := false
	pureConfirmHook = func(d string) bool { cards = append(cards, d); return answer }
	ctx := withDeclines(context.Background())
	for _, m := range []string{"GET", "HEAD"} {
		if res := brun(a, ctx, s, "browser_api", map[string]any{"url": "/api/cart", "method": m}); !strings.HasPrefix(res, "HTTP 200 · "+m) {
			t.Fatalf("%s: %q", m, res)
		}
	}
	if len(cards) != 0 {
		t.Fatalf("a read asked: %v", cards)
	}
	n := len(calls)
	res := brun(a, ctx, s, "browser_api", map[string]any{"url": "/api/order", "method": "POST", "body": `{"id":1}`})
	if len(cards) != 1 || cards[0] != "POST https://shop.example.com/api/order\n{\"id\":1}" || len(calls) != n {
		t.Fatalf("full access POST: no floor card (cards=%v calls=%d→%d) result %q", cards, n, len(calls), res)
	}
	if !strings.HasPrefix(res, "Not called: the user declined this (") || !strings.Contains(res, "Full access still asks before this") {
		t.Fatalf("declined: %q", res)
	}
	// The no holds for the turn, for every write method and for a command that would ask.
	for _, m := range []string{"PUT", "PATCH", "DELETE", "POST"} {
		if res := brun(a, ctx, s, "browser_api", map[string]any{"url": "/api/order/1", "method": m}); !strings.HasPrefix(res, "Not called: the user declined") || len(cards) != 1 || len(calls) != n {
			t.Fatalf("held %s: %q %v", m, res, cards)
		}
	}
	if res := a.pureRun(ctx, s, fileCall("2", "run_shell", `{"command":"git push"}`)); !strings.HasPrefix(res, "Not run: the user declined") || len(cards) != 1 {
		t.Fatalf("command held: %q", res)
	}
	// A new turn: each write method asks once; a yes sends it.
	answer = true
	for i, m := range []string{"PUT", "PATCH", "DELETE", "POST"} {
		res := brun(a, withDeclines(context.Background()), s, "browser_api", map[string]any{"url": "/api/order/1", "method": m})
		if !strings.HasPrefix(res, "HTTP 200 · "+m) || len(cards) != 2+i || len(calls) != n+1+i {
			t.Fatalf("yes %s: %q cards=%d calls=%d", m, res, len(cards), len(calls))
		}
	}
}
