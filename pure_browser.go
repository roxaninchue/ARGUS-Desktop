package main

// 0.39.0 candidate, Stage 8 (docs/PURE-MODELS.md): the built-in browser comes back to the pure chat as seven tools,
// beside the Stage 7 set, under the Stage 1 rules. The owner (2026-12-04): "Okay let's continue with tools please", then
// (same day) "a small set of plain per-step browser tools (open, read page as text, click, type, screenshot if
// vision, close — smallest useful set). ADD direct API calls only where possible and safe." A batched-steps tool
// was designed and dropped on his word before it was written; nothing of it is on the branch.
//
// They drive the same browser as the old loop's `browser` tool (browser_app.go: the native webview on macOS, Windows
// and Linux, or the headless Chrome-family browser with its live view; desk_cdp.go's numbered-element reader). The
// page comes back as text with numbered elements; a click or a typed field names an element by its number. The user
// watches it in Overview › Browser and can press Take over; a call made then waits until they hand it back (or Stop).
//
//	browser_open:       opens an http(s) address in the browser's current tab and returns the page. A public page
//	                    never asks, Plan included. A page on this computer or its network asks like fetch_page: Ask
//	                    shows a card; Auto opens this computer's own pages (autoLocalPage) and shows a card for
//	                    other hosts on the network; Full access opens it; Plan answers "Not opened: Plan mode." A file path
//	                    is refused with the fact that file_read reads files.
//	browser_read:       the current page as text (full=true for the whole page, not only what is around the screen).
//	                    Never asks.
//	browser_click:      clicks a numbered element. A click that submits a form that sends data (POST), signs in (a
//	                    form with a password field), or whose element reads as buying, paying, posting, sending,
//	                    deleting, subscribing, booking or signing in (browserRiskWords) asks like a command in Ask and
//	                    Auto; Full access clicks; Plan answers "Not clicked: Plan mode." A link to a page on this
//	                    computer or its network asks like browser_open. Every other click (links, tabs, menus,
//	                    checkboxes, a GET form such as a search box) never asks.
//	browser_type:       types into a numbered field (replacing what is there; on a dropdown it picks the option), and
//	                    presses Enter with submit=true. Typing into a password field asks (a sign-in), and so does
//	                    Enter that would submit a POST form or a field outside any form (a chat box sends on Enter);
//	                    Enter in a GET form or a search field doesn't. Plan answers "Not typed: Plan mode." for the
//	                    ones that ask; the rest run. A password is never shown on the card (its length is).
//	browser_screenshot: sent only when the chat's model takes pictures (pureSees; not with pictures off in Settings
//	                    or Private vision). The picture goes to the model right after the result (tools.ImageSink, as
//	                    the old loop's withViews: in the next request only, never saved). No other model is asked to
//	                    describe it; a call made without a picture sink answers "Not taken: …" with the reason.
//	browser_api:        lists the page's recorded XHR/fetch requests to its own site, or calls one of its endpoints
//	                    from the page with the page's session (pure_browser_api.go has the details and the rules).
//	browser_close:      closes the browser's current tab. Never asks.
//
// Whether a click or Enter asks is decided in code from the element itself (browserElJS reads its tag, type, role,
// name, form, form method and link; browserRisk decides), never from what the model says it is doing. Any page these
// tools land on that is on this computer or its network (a redirect, a link) and that the user hasn't said yes to
// this turn is not shown: in Ask and Auto it asks ("Read this page?"), in Plan it is withheld; Full access shows it.
// A yes covers that host for the rest of the turn.
//
// One no holds: a declined browser action is "a browser action" in turnDeclines, so it holds the turn's later changes
// (commands, writes, input, memory) as the owner's 2 Dec decision holds commands and writes, and a decline of any of those
// holds browser actions that would ask. Reads still run. Not here (Stage 9): the selected Linux instance's desktop
// (distro_desktop / computer use), keys other than Enter, scrolling, tabs, and back/forward.
//
// Results are the browser's facts with the old tool's advice taken out (pureBrowserFacts). No prompt text was added
// beyond one clause per tool in the system line, which now ends "Nothing else is connected: you can't see the user's
// screen." Off: pureBrowserOn = false is the 0.38.0 candidate set exactly.

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
	"github.com/lacksonkapapahue/argus-desktop/internal/vault"
)

var pureBrowserOn = true

const (
	pureBOpenName  = "browser_open"
	pureBReadName  = "browser_read"
	pureBClickName = "browser_click"
	pureBTypeName  = "browser_type"
	pureBShotName  = "browser_screenshot"
)

func isPureBrowser(name string) bool {
	switch name {
	case pureBOpenName, pureBReadName, pureBClickName, pureBTypeName, pureBShotName, pureBAPIName, pureBCloseName, pureBMediaName, pureBSwipeName, pureBWatchName, pureBTabsName:
		return true
	}
	return false
}

// pureBrowserSent is true when the turn sends the browser tools.
func pureBrowserSent(sent []llm.Tool) bool { return toolSent(sent, pureBOpenName) }

// pureBrowserTools are the seven schemas, in the order they are sent. They say what each returns, nothing about when.
func pureBrowserTools() []llm.Tool {
	ref := num("Element number from the page text")
	return []llm.Tool{
		pureTool(pureBOpenName, "Open a web page in the built-in browser. Returns the page as text with numbered elements. For a task that names no site, a search page (https://duckduckgo.com/?q=words) is a starting point.",
			map[string]any{"url": str("http or https address"), "profile": str(pureBProfileShort)}, "url"),
		pureTool(pureBReadName, "Return the browser's current page as text with numbered elements.",
			map[string]any{"full": boolSchema("The whole page, not only what is around the screen")}),
		pureTool(pureBClickName, "Click a numbered element on the browser's page. Returns the page after the click.",
			map[string]any{"ref": ref}, "ref"),
		pureTool(pureBTypeName, "Type text into a numbered field on the browser's page, replacing what is in it (on a dropdown, pick the option with that text). Returns the page after.",
			map[string]any{"ref": ref, "text": str("Text to type"), "submit": boolSchema("Press Enter after typing")}, "ref", "text"),
		pureTool(pureBShotName, "Take a picture of the browser's page.", map[string]any{}),
		pureAPITool(),
		pureCloseTool(),
	}
}

// pureBProfileDesc describes browser_open's and browser_task's profile argument (browser_profiles.go).
const pureBProfileDesc = "Browser profile of the tab (cookies, storage, sign-ins). Omit to keep working as before: the tab you are in, " +
	"else a new tab in the shared default profile. default: the shared main profile. A name such as work-2: an isolated profile kept " +
	"across restarts; every tab opened with that name shares its session. new: a fresh throwaway isolated profile, deleted when its last " +
	"tab closes; the result gives its id (tmp-…) to open another tab in it. Different profiles share no cookies or sign-ins, so two " +
	"profiles hold two independent sessions of the same site side by side."

// pureBProfileShort is browser_open's profile argument, short: the browser tools' schemas stay inside their budget
// (TestPureBrowserOffIs038Set). browser_tabs profiles and the open's result say the rest.
const pureBProfileShort = "Omit: as before. default (shared), a name like work-2 (isolated, kept), or new (throwaway, gone on close)"

// bProfileKeys are other agents' names for the profile argument.
var bProfileKeys = []string{"profile", "profile_name", "profileName", "browser_profile", "browserProfile", "container"}

// ---------------- names and arguments ----------------

// pureBrowserAliases are other agents' names for the seven tools (normalised). open_url, browse and visit stay
// fetch_page's (0.37.0), and screenshot/click/type are the old computer-use names: here they mean the browser.
var pureBrowserAliases = map[string]string{
	"browseropen": pureBOpenName, "browsernavigate": pureBOpenName, "navigate": pureBOpenName, "browsergoto": pureBOpenName,
	"goto": pureBOpenName, "navigateto": pureBOpenName, "openinbrowser": pureBOpenName, "browseropenurl": pureBOpenName,
	"browsergo": pureBOpenName, "browservisit": pureBOpenName, "pagegoto": pureBOpenName, "browsernewtab": pureBOpenName,
	"browserread": pureBReadName, "browsersnapshot": pureBReadName, "snapshot": pureBReadName, "browsergettext": pureBReadName,
	"browsergetcontent": pureBReadName, "browsercontent": pureBReadName, "getpagetext": pureBReadName, "readbrowser": pureBReadName,
	"pagecontent": pureBReadName, "browserextract": pureBReadName, "browserstate": pureBReadName, "getbrowserstate": pureBReadName,
	"browserclick": pureBClickName, "click": pureBClickName, "clickelement": pureBClickName, "browserclickelement": pureBClickName,
	"pageclick": pureBClickName, "tap": pureBClickName,
	"browsertype": pureBTypeName, "browserfill": pureBTypeName, "fill": pureBTypeName, "type": pureBTypeName, "typetext": pureBTypeName,
	"inputtext": pureBTypeName, "browserinput": pureBTypeName, "entertext": pureBTypeName, "browserinputtext": pureBTypeName,
	"filltext": pureBTypeName, "pagefill": pureBTypeName, "pagetype": pureBTypeName, "browserselectoption": pureBTypeName,
	"selectoption":      pureBTypeName,
	"browserscreenshot": pureBShotName, "browsertakescreenshot": pureBShotName, "takescreenshot": pureBShotName,
	"screenshot": pureBShotName, "capturescreenshot": pureBShotName, "browsercapture": pureBShotName, "pagescreenshot": pureBShotName,
	"browsernetworkrequests": pureBAPIName, "networkrequests": pureBAPIName, "browserrequests": pureBAPIName, "listrequests": pureBAPIName,
	"browserfetch": pureBAPIName, "pagefetch": pureBAPIName, "browserapicall": pureBAPIName, "callapi": pureBAPIName, "pageapi": pureBAPIName,
	"browsermedia": pureBMediaName, "browserimages": pureBMediaName, "pageimages": pureBMediaName, "getimages": pureBMediaName,
	"extractimages": pureBMediaName, "pagemedia": pureBMediaName, "browsergetimages": pureBMediaName, "listimages": pureBMediaName,
	"browserswipe": pureBSwipeName, "swipe": pureBSwipeName, "pageswipe": pureBSwipeName, "browserfling": pureBSwipeName,
	"browserwatch": pureBWatchName, "watchpage": pureBWatchName, "pagewatch": pureBWatchName, "browsermonitor": pureBWatchName,
	"monitorpage": pureBWatchName, "browserobserve": pureBWatchName,
	"browsertabs": pureBTabsName, "listtabs": pureBTabsName, "tabs": pureBTabsName, "browserlisttabs": pureBTabsName,
	"closetabs": pureBTabsName, "cleanuptabs": pureBTabsName, "browsercleanup": pureBTabsName,
	"browserclose": pureBCloseName, "closetab": pureBCloseName, "browserclosetab": pureBCloseName, "closebrowser": pureBCloseName, "pageclose": pureBCloseName,
}

func pureBrowserResolve(n string) string { return pureBrowserAliases[n] }

// pureBrowserAction maps a bare "browser" tool with an action (the old loop's own shape, browser-use, puppeteer)
// onto one of the seven; "" when the action isn't one of theirs.
func pureBrowserAction(raw string) string {
	m := parseArgsMap(raw)
	switch strings.ToLower(firstStr(m, []string{"action", "command", "op", "operation", "type"})) {
	case "open", "navigate", "goto", "go", "visit", "open_url", "new_tab":
		return pureBOpenName
	case "read", "snapshot", "get_text", "text", "extract", "content", "get_content", "state":
		return pureBReadName
	case "click", "tap", "press":
		return pureBClickName
	case "type", "fill", "input", "input_text", "select":
		return pureBTypeName
	case "screenshot", "capture", "look", "see":
		return pureBShotName
	case "close", "close_tab":
		return pureBCloseName
	case "requests", "network", "api", "fetch":
		return pureBAPIName
	case "media", "images", "get_images", "extract_images":
		return pureBMediaName
	case "swipe", "swipe_up", "swipe_down", "swipe_left", "swipe_right", "drag_scroll", "fling":
		return pureBSwipeName
	case "watch", "monitor", "observe", "wait_and_watch":
		return pureBWatchName
	}
	return ""
}

var (
	bRefKeys    = []string{"ref", "element_ref", "elementRef", "ref_id", "element_id", "elementId", "element", "index", "idx", "id", "number", "n", "target"}
	bTextKeys   = []string{"text", "value", "content", "input", "keys", "string", "query", "option", "values"}
	bSubmitKeys = []string{"submit", "press_enter", "pressEnter", "enter", "submit_form", "submitForm"}
	bFullKeys   = []string{"full", "whole", "all", "entire", "full_page", "fullPage"}
	bRefDigits  = regexp.MustCompile(`\d+`)
)

// browserRefOf reads an element number from 5, "5", "[5]", "e5" or "ref=5" (0 = none).
func browserRefOf(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case string:
		if d := bRefDigits.FindString(x); d != "" {
			n, _ := anyInt(d)
			return n
		}
	}
	return 0
}

func anyBool(v any) (bool, bool) {
	switch x := v.(type) {
	case bool:
		return x, true
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "true", "yes", "1":
			return true, true
		case "false", "no", "0", "":
			return false, true
		}
	case float64:
		return x != 0, true
	}
	return false, false
}

// pureBrowserArgsFor maps other agents' argument shapes onto the seven schemas.
func pureBrowserArgsFor(tool, raw string) string {
	m := parseArgsMap(raw)
	out := map[string]any{}
	switch tool {
	case pureBOpenName:
		if v, ok := firstVal(m, webURLKeys); ok {
			out["url"] = strings.TrimSpace(fmt.Sprint(v))
		} else if r, ok := m["_raw"].(string); ok {
			out["url"] = r
		}
		if v := strings.TrimSpace(firstStr(m, bProfileKeys)); v != "" {
			out["profile"] = v
		}
	case pureBReadName:
		if v, ok := firstVal(m, bFullKeys); ok {
			if b, ok := anyBool(v); ok && b {
				out["full"] = true
			}
		}
	case pureBMediaName:
		if v := strings.ToLower(firstStr(m, []string{"kind", "type", "media_type", "mediaType", "only"})); v != "" {
			switch strings.TrimSuffix(v, "s") {
			case "image", "picture", "photo", "img":
				out["kind"] = "image"
			case "video":
				out["kind"] = "video"
			case "audio", "sound":
				out["kind"] = "audio"
			default:
				out["kind"] = "all"
			}
		}
		if n, ok := firstInt(m, []string{"limit", "max", "count", "max_items", "maxItems"}); ok && n > 0 {
			out["limit"] = n
		}
		var save []any
		for _, k := range []string{"save", "download", "items", "indexes", "refs"} {
			switch v := m[k].(type) {
			case []any:
				save = v
			case float64, string:
				save = []any{v}
			}
			if save != nil {
				break
			}
		}
		if len(save) > 0 {
			out["save"] = save
		}
	case pureBAPIName:
		if v, ok := firstVal(m, webURLKeys); ok {
			out["url"] = strings.TrimSpace(fmt.Sprint(v))
		}
		if v := firstStr(m, []string{"method", "http_method", "httpMethod", "verb"}); v != "" {
			out["method"] = strings.ToUpper(v)
		}
		for _, k := range []string{"body", "data", "json", "payload"} {
			if v, ok := m[k]; ok && v != nil {
				if s, ok := v.(string); ok {
					out["body"] = s
				} else {
					out["body"] = mustJSON(v)
				}
				break
			}
		}
	case pureBClickName, pureBTypeName:
		for _, k := range bRefKeys {
			if n := browserRefOf(m[k]); n > 0 {
				out["ref"] = n
				break
			}
		}
		if tool == pureBTypeName {
			if v, ok := firstVal(m, bTextKeys); ok {
				out["text"] = fmt.Sprint(v)
			}
			if v, ok := firstVal(m, bSubmitKeys); ok {
				if b, ok := anyBool(v); ok && b {
					out["submit"] = true
				}
			}
		}
	case pureBShotName, pureBCloseName: // no arguments
	default:
		// browser_tabs, browser_swipe, browser_watch and any later browser tool read their own arguments (with their
		// own aliases). Rebuilding them here from an empty map sent every call as {}: "close these tabs" ran as a
		// list ten times over (Finn, 13 Dec 2026), and a swipe had no direction.
		return raw
	}
	return canonJSON(out, raw)
}

// ---------------- what asks first ----------------

// browserEl is what browserElJS reads about one numbered element before it is clicked or typed into.
type browserEl struct {
	Found    bool   `json:"found"`
	Tag      string `json:"tag"`
	Type     string `json:"type"`
	Role     string `json:"role"`
	Name     string `json:"name"`
	Hint     string `json:"hint"`
	Href     string `json:"href"`
	InForm   bool   `json:"form"`
	Method   string `json:"method"`
	Submits  bool   `json:"submits"`
	Password bool   `json:"password"` // the element is a password field, or its form has one
	Search   bool   `json:"search"`   // a search field (type=search, role=search(box), or "search" in its name or hint)
	Page     string `json:"page"`
}

// browserElJS reads element %d (data-argus-ref, numbered by the last read). No change is made to the page.
const browserElJS = `(() => { const el = document.querySelector('[data-argus-ref="%d"]');
 if (!el) return { found: false, page: location.href };
 const clean = s => String(s || "").replace(/\s+/g, " ").trim().slice(0, 80);
 const tag = el.tagName.toLowerCase(), type = (el.getAttribute("type") || "").toLowerCase(), role = (el.getAttribute("role") || "").toLowerCase();
 const form = el.form || el.closest("form");
 const name = clean(el.getAttribute("aria-label") || el.innerText || (tag === "input" ? el.value : "") || el.title || el.alt || el.getAttribute("name") || "");
 const a = el.closest("a[href]");
 const submits = !!form && ((tag === "button" && (type === "" || type === "submit")) || (tag === "input" && (type === "submit" || type === "image")));
 const pw = type === "password" || (!!form && !!form.querySelector("input[type=password]"));
 const hint = clean(el.getAttribute("placeholder") || "");
 const search = type === "search" || role === "searchbox" || role === "search" || !!el.closest("[role=search]") || /search/i.test(name + " " + hint + " " + (el.getAttribute("name") || ""));
 return { found: true, tag, type, role, name, hint, href: a ? a.href : "", form: !!form, method: form ? String(form.getAttribute("method") || "get").toLowerCase() : "",
   submits, password: pw, search, page: location.href };
})()`

// browserRiskWords are what an element's name says when clicking it buys, pays, posts, sends, deletes, subscribes,
// books, signs in or submits (matched as whole words, any case).
var browserRiskWords = regexp.MustCompile(`(?i)\b(sign ?in|log ?in|sign ?up|register|create (an )?account|submit|send|post|publish|share|tweet|reply|comment|buy|purchase|pay|checkout|check ?out|place (your )?order|order now|book|reserve|subscribe|donate|confirm|delete|remove|transfer|withdraw|follow|like|upvote|vote|apply|save|authori[sz]e|allow|grant|accept (and|&) (continue|pay)|unsubscribe|cancel (my |your )?(order|subscription|account|booking))\b`)

// browserRisk says why clicking el (or pressing Enter in it, enter=true) asks first, or "" when it doesn't. It reads
// the element only; what the model said it was doing plays no part.
func browserRisk(el browserEl, enter bool) string {
	post := el.InForm && el.Method != "" && el.Method != "get" && el.Method != "dialog"
	if enter {
		switch {
		case el.Password:
			return "Enter here submits a sign-in form."
		case post:
			return "Enter here submits a form that sends what was typed."
		case el.InForm || el.Search:
			return ""
		case el.Tag == "textarea" || el.Role == "textbox" || el.Tag == "div" || el.Tag == "p" || el.Tag == "span":
			return "Enter in this box can send what was typed."
		}
		return "Enter in a field outside a form can send what was typed."
	}
	if el.Submits && el.Password {
		return "It submits a sign-in form."
	}
	if el.Submits && post {
		return "It submits a form that sends data."
	}
	if w := browserRiskWords.FindString(el.Name); w != "" {
		return "It reads as \"" + strings.ToLower(w) + "\"."
	}
	return ""
}

// pureBrowserElHook replaces the page in tests: what element ref is (nil = ask the browser).
var pureBrowserElHook func(ref int) browserEl

// pureBrowserHook replaces the browser in tests: one action's result text (nil = the real browser tool).
var pureBrowserHook func(ctx context.Context, act string, args map[string]any) string

// browserInspect reads one element of the current page.
func browserInspect(ctx context.Context, ref int) (browserEl, error) {
	if pureBrowserElHook != nil {
		return pureBrowserElHook(ref), nil
	}
	var el browserEl
	js := fmt.Sprintf(browserElJS, ref)
	if ok, err := detourEval(ctx, js, &el); ok { // Google's sign-in moved to the virtual desktop browser (browser_detour.go)
		return el, err
	}
	nb, err := nativeFor(ctx)
	if err != nil {
		return el, err
	}
	if nb != nil {
		if err := nb.Ensure(hostBrowser.emitState); err != nil {
			return el, err
		}
		err := nativeEvalJSON(ctx, nb, js, &el)
		return el, err
	}
	s, err := webSessionFor(ctx)
	if err != nil {
		return el, err
	}
	err = s.conn.eval(ctx, js, &el)
	return el, err
}

// ---------------- running a call ----------------

// pureOKHosts are the hosts on this computer or its network the user said yes to this turn (kept with the turn's
// declines, so they end with the turn).
func pureHostOK(ctx context.Context, host string) bool {
	d := turnDeclines(ctx)
	return d != nil && d.hosts[strings.ToLower(host)]
}

func pureHostYes(ctx context.Context, host string) {
	if d := turnDeclines(ctx); d != nil {
		if d.hosts == nil {
			d.hosts = map[string]bool{}
		}
		d.hosts[strings.ToLower(host)] = true
	}
}

func pureIsPrivate(ctx context.Context, host string) bool {
	if pureHostHook != nil {
		return pureHostHook(host)
	}
	return tools.PrivateHost(ctx, host)
}

var notVerb = map[string]string{pureBOpenName: "Not opened:", pureBReadName: "Not read:", pureBClickName: "Not clicked:", pureBTypeName: "Not typed:", pureBShotName: "Not taken:"}

func (a *App) pureBrowserRun(ctx context.Context, s *session, c llm.ToolCall) string {
	name := c.Function.Name
	m := parseArgsMap(c.Function.Arguments)
	switch name {
	case pureBAPIName:
		return a.pureAPIRun(ctx, m)
	case pureBCloseName:
		return a.pureCloseRun(ctx)
	case pureBMediaName:
		return a.pureMediaRun(ctx, s, m)
	case pureBTabsName: // Unreleased (pure_browser_tabs.go)
		return a.pureTabsRun(ctx, m)
	case pureBSwipeName: // Unreleased (pure_browser_gestures.go)
		return a.pureSwipeRun(ctx, m)
	case pureBWatchName:
		return a.pureWatchRun(ctx, m)
	}
	defer armRecorder(ctx) // browser_api: the tab the browser is on now (a click may have opened a new one)
	armRecorder(ctx)
	not := notVerb[name]
	args := map[string]any{}
	switch name {
	case pureBOpenName:
		raw, _ := m["url"].(string)
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return not + " the call had no url. " + pureBOpenName + " takes {\"url\": \"https://…\"}."
		}
		low := strings.ToLower(raw)
		if strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "~") || strings.HasPrefix(low, "file:") ||
			(len(raw) > 2 && raw[1] == ':' && (raw[2] == '\\' || raw[2] == '/')) {
			return not + " " + raw + " is a file on this computer, not a web address. " + pureReadName + " reads files."
		}
		if strings.ContainsAny(raw, " \t\n") {
			return not + " \"" + raw + "\" isn't a web address (it has spaces). " + pureWebName + " searches the web."
		}
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
			if strings.HasPrefix(low, "localhost") || strings.HasPrefix(low, "127.") {
				raw = "http://" + strings.TrimPrefix(raw, "https://")
			}
		}
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			return not + " " + raw + " isn't a web address."
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			return not + " only http and https addresses are opened (this one is " + u.Scheme + ")."
		}
		if pureIsPrivate(ctx, u.Hostname()) && !pureHostOK(ctx, u.Hostname()) {
			if h := a.pureBrowserPrivate(ctx, not, u, "Open this page?"); h != "" {
				return h
			}
		}
		args = map[string]any{"action": "open", "url": u.String()}
		if p, _ := m["profile"].(string); strings.TrimSpace(p) != "" {
			if _, err := parseProfileArg(p); err != nil { // a bad name is refused before anything opens
				return not + " profile: " + err.Error() + "."
			}
			args["profile"] = strings.TrimSpace(p)
		}
	case pureBReadName:
		args = map[string]any{"action": "read"}
		if b, _ := anyBool(m["full"]); b {
			args["full"] = true
		}
	case pureBShotName:
		if tools.SinkOf(ctx) == nil {
			return not + " " + a.pureNoPictures() + " " + pureBReadName + " returns the page as text."
		}
		args = map[string]any{"action": "screenshot"}
	case pureBClickName, pureBTypeName:
		ref := browserRefOf(m["ref"])
		if ref <= 0 {
			return not + " the call had no element number. " + name + " takes {\"ref\": 5} from the page text."
		}
		text, _ := m["text"].(string)
		_, hasText := m["text"]
		if name == pureBTypeName && !hasText {
			return not + " the call had no text. " + pureBTypeName + " takes {\"ref\": 5, \"text\": \"…\"}."
		}
		submit, _ := anyBool(m["submit"])
		if err := hostBrowser.waitTurn(ctx); err != nil {
			return not + " the turn was stopped."
		}
		el, err := browserInspect(ctx, ref)
		if err != nil {
			if ctx.Err() != nil {
				return not + " the turn was stopped."
			}
			return not + " the browser didn't answer: " + pureBrowserErr(err.Error())
		}
		if !el.Found {
			return fmt.Sprintf("%s no element [%d] on the page now (%s). %s numbers the page's elements.", not, ref, browserShortURL(el.Page), pureBReadName)
		}
		why := ""
		if name == pureBClickName {
			why = browserRisk(el, false)
		} else {
			if el.Password {
				why = "It types into a sign-in form."
				if el.Type == "password" {
					why = "It types into a password field."
				}
			}
			if submit {
				if w := browserRisk(el, true); w != "" {
					why = strings.TrimSpace(why + " " + w)
				}
			}
		}
		if why != "" {
			if h := a.pureBrowserAsk(ctx, not, name, el, text, submit, why); h != "" {
				return h
			}
		} else if el.Href != "" && name == pureBClickName {
			if lu, err := url.Parse(el.Href); err == nil && (lu.Scheme == "http" || lu.Scheme == "https") && pureIsPrivate(ctx, lu.Hostname()) && !pureHostOK(ctx, lu.Hostname()) {
				if h := a.pureBrowserPrivate(ctx, not, lu, "Open this page?"); h != "" {
					return h
				}
			}
		}
		args = map[string]any{"action": "click", "ref": float64(ref)} // as JSON decodes it (tools.ArgI)
		if name == pureBTypeName {
			args = map[string]any{"action": "type", "ref": float64(ref), "text": text}
			if submit {
				args["submit"] = true
			}
		}
	default:
		return "Not run: there is no tool called " + name + " in this chat."
	}
	out := pureBrowserFacts(a.pureBrowserDo(ctx, args))
	if strings.HasPrefix(out, "Error: ") {
		if ctx.Err() != nil {
			return not + " the turn was stopped."
		}
		return not + " " + strings.TrimPrefix(out, "Error: ")
	}
	if strings.HasPrefix(out, "Stopped: ") {
		return not + " the turn was stopped."
	}
	shown := a.pureBrowserShown(ctx, out)
	if mm := pagePrefix.FindStringSubmatch(shown); mm != nil && vault.IsSignInPage(mm[1]) {
		shown += signInHint(mm[1], a.secrets().ListFor(vault.AgentArgus))
	}
	return shown
}

// armRecorder starts browser_api's recorder on the browser's tab before and after an action, so a page's requests
// are recorded from its load (Chrome-family backend only; pure_browser_api.go).
func armRecorder(ctx context.Context) {
	if pureBrowserHook != nil || activeNativeBrowser() != nil || ctx.Err() != nil {
		return
	}
	_ = apiRec.arm(ctx)
}

// pureBrowserDo runs one action of the old loop's browser tool (browser_app.go), with this turn's context, so Stop
// ends it and a screenshot reaches this turn's picture sink.
func (a *App) pureBrowserDo(ctx context.Context, args map[string]any) string {
	if pureBrowserHook != nil {
		return pureBrowserHook(ctx, fmt.Sprint(args["action"]), args)
	}
	return browserTool(&tools.Env{Ctx: ctx}, args)
}

// pureBrowserPrivate asks before a page on this computer or its network ("" = go on: Full access, or a yes).
func (a *App) pureBrowserPrivate(ctx context.Context, not string, u *url.URL, title string) string {
	if a.workMode() == "plan" {
		return not + " Plan mode. " + u.Host + " is on this computer or its network."
	}
	if a.approval() == "autopilot" {
		pureHostYes(ctx, u.Hostname())
		return ""
	}
	if h := pureHeld(ctx, not); h != "" {
		return h
	}
	if a.autoLocalPage(u) { // Auto opens a page on this computer itself; another machine on the network still asks
		pureHostYes(ctx, u.Hostname())
		return ""
	}
	why := u.Host + " is on this computer or its network, not the public web."
	if a.pureChoiceWith(ctx, title, u.String(), why, "", map[string]any{"kind": "fetch"}) == 0 {
		if ctx.Err() != nil {
			return not + " the turn was stopped."
		}
		pureDeclinedAs(ctx, u.String(), "a page on this network")
		return not + " the user declined opening this page."
	}
	pureHostYes(ctx, u.Hostname())
	return ""
}

// pureBrowserAsk shows the card for a click or Enter that submits, signs in, buys, posts or sends ("" = go on).
func (a *App) pureBrowserAsk(ctx context.Context, not, name string, el browserEl, text string, submit bool, why string) string {
	if a.workMode() == "plan" {
		return not + " Plan mode. " + why
	}
	floor := ""
	if a.approval() == "autopilot" {
		// Argus_Loop.md Invariant 7 (Push B): Full access clicks and types on its own, but a click or Enter that pays,
		// buys, posts, sends or deletes still needs the user's yes; signing in doesn't.
		if floor = browserFloor(el, name == pureBTypeName, submit); floor == "" {
			return ""
		}
	}
	if h := pureHeld(ctx, not); h != "" {
		return h
	}
	what := browserElWords(el)
	title, detail := "Click this in the browser?", what
	if name == pureBTypeName {
		shown := fmt.Sprintf("%q", clipShortCU(text, 80))
		if el.Password || el.Type == "password" {
			shown = fmt.Sprintf("%d hidden characters", len([]rune(text)))
		}
		title, detail = "Type this in the browser?", shown+" into "+what
		if submit {
			title, detail = "Type and press Enter in the browser?", detail+", then Enter"
		}
	}
	if p := browserShortURL(el.Page); p != "" {
		detail += " · " + p
	}
	if floor != "" { // no "Always allow", floorWait, and a no holds for the turn
		return a.pureFloorWhy(ctx, title, detail, floor, not, "a browser action", map[string]any{"browser": true})
	}
	if a.pureChoiceWith(ctx, title, detail, why, "", map[string]any{"kind": "browser"}) == 0 {
		if ctx.Err() != nil {
			return not + " the turn was stopped."
		}
		pureDeclinedAs(ctx, what, "a browser action")
		if name == pureBTypeName {
			return not + " the user declined this typing."
		}
		return not + " the user declined this click."
	}
	return ""
}

// browserFloorWords are what an element's name says when clicking it pays, buys, posts, sends as the user, shares or
// deletes: the part of browserRiskWords that is on the floor (Argus_Loop.md Invariant 7). Signing in, following,
// saving or allowing isn't.
var browserFloorWords = regexp.MustCompile(`(?i)\b(submit|send|post|publish|share|tweet|reply|comment|buy|purchase|pay|checkout|check ?out|place (your )?order|order now|book|reserve|subscribe|donate|delete|remove|transfer|withdraw|accept (and|&) (continue|pay)|cancel (my |your )?(order|subscription|account|booking))\b`)

// browserFloor is why a click (or typing that presses Enter) needs a yes in Full access ("" = it doesn't): a form
// that sends data (not a sign-in form), Enter in a box that sends what was typed, or a button that reads as
// paying, buying, posting, sending or deleting.
func browserFloor(el browserEl, typing, enter bool) string {
	post := el.InForm && el.Method != "" && el.Method != "get" && el.Method != "dialog"
	if typing {
		if !enter || el.Password {
			return ""
		}
		switch {
		case post:
			return "Enter here submits a form that sends what was typed"
		case el.InForm || el.Search:
			return ""
		}
		return "Enter in this box can send what was typed"
	}
	if el.Submits && el.Password {
		return "" // a sign-in form
	}
	if el.Submits && post {
		return "it submits a form that sends data"
	}
	if w := browserFloorWords.FindString(el.Name); w != "" {
		return "it reads as \"" + strings.ToLower(w) + "\""
	}
	return ""
}

// browserAPIFloor is why a browser_api call needs a yes in Full access: every method but GET and HEAD sends a request
// with the page's sign-in that can post, buy, send or delete as the user ("" for GET and HEAD).
func browserAPIFloor(method, host string) string {
	if method == "GET" || method == "HEAD" {
		return ""
	}
	return "it sends a " + method + " request to " + host + " with the page's sign-in, which can post, buy, send or delete as you"
}

// browserElWords is `button "Place order"` or `password field "Password"`.
func browserElWords(el browserEl) string {
	kind := el.Role
	switch {
	case kind != "" && kind != "presentation" && kind != "none":
	case el.Tag == "a":
		kind = "link"
	case el.Tag == "input":
		kind = firstNonEmpty(el.Type, "text") + " field"
		if el.Type == "submit" || el.Type == "button" || el.Type == "image" {
			kind = "button"
		}
	case el.Tag == "textarea":
		kind = "text box"
	case el.Tag == "select":
		kind = "dropdown"
	default:
		kind = firstNonEmpty(el.Tag, "element")
	}
	if n := firstNonEmpty(el.Name, el.Hint); n != "" {
		return kind + " \"" + n + "\""
	}
	return kind
}

// browserShortURL is host and path, no query ("shop.example.com/checkout").
func browserShortURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return clipShortCU(raw, 80)
	}
	return clipShortCU(strings.TrimPrefix(u.Host, "www.")+strings.TrimRight(u.EscapedPath(), "/"), 80)
}

var (
	pagePrefix = regexp.MustCompile(`(?m)(?:^|· )Page: "(?:[^"\\]|\\.)*" · (\S+)`)
	okPrefix   = regexp.MustCompile(`^OK \([^)]*\) ·\s*`)
	okOnly     = regexp.MustCompile(`^OK \([^)]*\)$`)
)

// pureBrowserShown is the result as the model gets it: a page on this computer or its network that the user hasn't
// said yes to this turn is withheld, or asked for (the action has already happened; only the reading asks).
func (a *App) pureBrowserShown(ctx context.Context, out string) string {
	mm := pagePrefix.FindStringSubmatch(out)
	if mm == nil {
		return out
	}
	u, err := url.Parse(mm[1])
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return out
	}
	if !pureIsPrivate(ctx, u.Hostname()) || pureHostOK(ctx, u.Hostname()) || (a.approval() == "autopilot" && a.workMode() != "plan") || (a.workMode() != "plan" && a.autoLocalPage(u) && pureHeld(ctx, "") == "") {
		return out
	}
	did := strings.TrimSpace(okPrefix.ReplaceAllString(out[:strings.Index(out, mm[0])], ""))
	if okOnly.MatchString(did) {
		did = ""
	}
	head := "The browser is now on " + u.String() + ", which is on this computer or its network."
	if did != "" {
		head = did + "\n" + head
	}
	if a.workMode() == "plan" {
		return head + " Its text isn't shown: Plan mode."
	}
	if h := pureHeld(ctx, ""); h != "" {
		return head + " Its text isn't shown: " + strings.TrimSpace(h)
	}
	why := u.Host + " is on this computer or its network, not the public web."
	if a.pureChoiceWith(ctx, "Read this page?", u.String(), why, "", map[string]any{"kind": "fetch"}) == 0 {
		if ctx.Err() != nil {
			return head + " Its text isn't shown: the turn was stopped."
		}
		pureDeclinedAs(ctx, u.String(), "a page on this network")
		return head + " Its text isn't shown: the user declined reading it."
	}
	pureHostYes(ctx, u.Hostname())
	return out
}

// pureNoPictures says why this chat's model gets no picture.
func (a *App) pureNoPictures() string {
	switch {
	case a.cfg == nil:
		return "this chat's model doesn't take pictures."
	case a.prefs.Vision.Off || a.prefs.Vision.NoPixels:
		return "pictures are off in Settings."
	case a.cfg.PrivateVision:
		return "Private vision is on, so pictures stay on this computer and aren't sent to the model."
	}
	return "this chat's model doesn't take pictures."
}

// pureBrowserFacts takes the old tool's advice out of a result, leaving what happened and what the page says.
func pureBrowserFacts(out string) string {
	if i := strings.Index(out, webBlockedNext); i >= 0 {
		out = out[:i] + "The page looks like it refused this browser" + out[i+len(webBlockedNext):]
	}
	for _, h := range []string{"NAME_NOT_RESOLVED", "INTERNET_DISCONNECTED", "CONNECTION_REFUSED"} {
		if hint := webNavHint(h); hint != "" {
			out = strings.ReplaceAll(out, hint, "")
		}
	}
	out = strings.ReplaceAll(out, ". Tell the user, in one line, which browser to install; don't try another way to browse.", ".")
	out = strings.ReplaceAll(out, " and open Browser again", "")
	out = strings.ReplaceAll(out, ": read the page again", "")
	out = strings.ReplaceAll(out, "\nElements (click or type by number):\n", "\nElements:\n")
	out = moreOff.ReplaceAllString(out, "(+$1 more elements off screen; full=true lists the whole page)")
	return out
}

var moreOff = regexp.MustCompile(`\(\+(\d+) more off screen: scroll, or read with full=true\)`)

func pureBrowserErr(e string) string {
	if strings.Contains(e, context.DeadlineExceeded.Error()) {
		return "it timed out"
	}
	return pureBrowserFacts(e)
}

// pureBrowserState is the loop guard's state for a read or a picture: the turn's changes so far and the page's
// address, so a read after a click, a typed field or an open isn't a repeat of the read before it.
func pureBrowserState(changed int) string {
	return fmt.Sprint(changed, "|", hostBrowserURL())
}

func hostBrowserURL() string {
	if pureBrowserHook != nil {
		return ""
	}
	if id, _ := detourInstance(); id != "" {
		browserDetour.mu.Lock()
		defer browserDetour.mu.Unlock()
		return browserDetour.url
	}
	if nb := activeNativeBrowser(); nb != nil {
		tabs, cur, _ := nb.Tabs()
		for _, t := range tabs {
			if t.ID == cur {
				return t.URL
			}
		}
		return ""
	}
	hostBrowser.mu.Lock()
	defer hostBrowser.mu.Unlock()
	return hostBrowser.lastURL
}

// pureBrowserSink is this step's picture sink: one when the browser tools are sent and the chat's model sees
// pictures (desk_fast.go's chatModelSees), else nil (a screenshot then answers "Not taken: …").
func (a *App) pureBrowserSink(sent []llm.Tool) *tools.ImageSink {
	if !(pureBrowserSent(sent) || pureScreenSent(sent)) || !a.chatModelSees() {
		return nil
	}
	return &tools.ImageSink{}
}

// browserBare are the names of one browser tool with an action argument (normalised).
var browserBare = map[string]bool{"browser": true, "browseruse": true, "browseraction": true, "webbrowser": true, "puppeteer": true, "playwright": true, "browsertool": true}

// pureSees drops browser_screenshot from the set when the chat's model doesn't take pictures (or pictures are off, or
// Private vision is on): The owner, 2026-12-04, "screenshot if vision". The system line then doesn't name it.
func (a *App) pureSees(set []llm.Tool) []llm.Tool {
	if !toolSent(set, pureBShotName) || a.chatModelSees() {
		return set
	}
	out := make([]llm.Tool, 0, len(set)-1)
	for _, t := range set {
		if t.Function.Name != pureBShotName {
			out = append(out, t)
		}
	}
	return out
}

// autoLocalPage is true in Auto for a page on this computer itself (localhost, 127.x, 0.0.0.0, ::1): opening, reading
// and fetching it runs without a card, like a read-only command. Another machine on the network still asks.
// The owner's screenshot (5 Dec 2026): checking a dev server on localhost:8765 asked every time in Auto.
func (a *App) autoLocalPage(u *url.URL) bool {
	return a.approval() == "auto" && loopbackURL(u.String())
}
