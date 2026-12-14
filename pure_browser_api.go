package main

// 0.39.0 candidate, Stage 8 (pure_browser.go's header): browser_api, direct calls to the open page's own API.
// The owner (2026-12-04): "ADD direct API calls only where possible and safe: record the page's XHR/fetch requests via
// CDP, let the model list them and call a same-origin endpoint with the page's session."
//
//	Recording:  with the Chrome-family backend (DevTools), a second DevTools connection to the browser's current tab
//	            (cdpDialEv, so the live view and the tool's own connection are untouched) runs Network.enable and
//	            keeps the tab's XHR and fetch requests: method, address, status, content type, the names of the
//	            headers the page sent, and the shape of a JSON response (keys and types, never values). At most
//	            apiRecMax requests, newest kept; it follows the tab the browser tools are on. The native webviews
//	            (WKWebView, WebView2, WebKitGTK) have no DevTools, so there nothing is recorded and browser_api says so
//	            as a fact.
//	list:       browser_api with no url lists what was recorded on the current page's site.
//	call:       browser_api with a url (relative to the page, or absolute on the same origin) runs fetch() inside the
//	            page, so the page's own cookies and sign-in go with it (credentials: same-origin). Another origin is
//	            refused. The response comes back as JSON (or text), cut at apiBodyMax characters.
//	Safety:     GET and HEAD never ask, Plan included; any other method asks like a command in Ask and Auto (a card
//	            with the method, address and body), Full access calls, Plan answers "Not called: Plan mode." A site
//	            on this computer or its network asks like fetch_page. When the page itself sends that endpoint a
//	            CSRF, XSRF, signature or Authorization header (apiGuardHeader), the call isn't made: the result says
//	            which header and that the page's own controls do it. A 401, 403, 419 or 422 answer is returned with
//	            the same fact. Header values are never shown or replayed.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

const (
	pureBAPIName   = "browser_api"
	pureBCloseName = "browser_close"
	apiRecMax      = 200
	apiBodyMax     = 12000
	apiListMax     = 40
)

// apiReq is one recorded XHR or fetch request.
type apiReq struct {
	ID      string
	Method  string
	URL     string
	Status  int
	Mime    string
	Headers []string // names the page sent (lower case)
	Shape   string   // JSON response shape, "" when not JSON or not read
	At      time.Time
}

type apiRecorder struct {
	mu     sync.Mutex
	target string
	conn   *cdpConn
	reqs   []*apiReq
	byID   map[string]*apiReq
}

var apiRec = &apiRecorder{byID: map[string]*apiReq{}}

// pureAPIHook replaces the browser in tests: the recorded requests, the page's address, and a call's answer.
var pureAPIHook *apiFake

type apiFake struct {
	Native bool
	Page   string
	Reqs   []apiReq
	Call   func(method, u, body string) (status int, mime, text string, err error)
}

// arm makes sure the recorder watches the tab the browser tools are on (Chrome-family backend only).
func (r *apiRecorder) arm(ctx context.Context) error {
	s, err := webSessionFor(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	target, base := s.target, s.base
	s.mu.Unlock()
	r.mu.Lock()
	if r.conn != nil && !r.conn.closed.Load() && r.target == target {
		r.mu.Unlock()
		return nil
	}
	if r.conn != nil {
		r.conn.Close()
	}
	r.conn, r.target, r.reqs, r.byID = nil, target, nil, map[string]*apiReq{}
	r.mu.Unlock()
	pages, err := webTargets(base)
	if err != nil {
		return err
	}
	ws := ""
	for _, p := range pages {
		if p.ID == target {
			ws = p.WS
		}
	}
	if ws == "" {
		return fmt.Errorf("the browser's tab isn't listed")
	}
	c, err := cdpDialEv(ctx, ws, r.event)
	if err != nil {
		return err
	}
	if _, err := c.Call(ctx, "Network.enable", map[string]any{"maxTotalBufferSize": 8 << 20}); err != nil {
		c.Close()
		return err
	}
	r.mu.Lock()
	r.conn = c
	r.mu.Unlock()
	return nil
}

// event runs on the recorder connection's read goroutine: it never blocks and never Calls there.
func (r *apiRecorder) event(method string, raw json.RawMessage) {
	switch method {
	case "Network.requestWillBeSent":
		var e struct {
			RequestID string `json:"requestId"`
			Type      string `json:"type"`
			Request   struct {
				URL     string            `json:"url"`
				Method  string            `json:"method"`
				Headers map[string]string `json:"headers"`
			} `json:"request"`
		}
		if json.Unmarshal(raw, &e) != nil || (e.Type != "XHR" && e.Type != "Fetch") {
			return
		}
		var names []string
		for k := range e.Request.Headers {
			names = append(names, strings.ToLower(k))
		}
		sort.Strings(names)
		q := &apiReq{ID: e.RequestID, Method: strings.ToUpper(e.Request.Method), URL: e.Request.URL, Headers: names, At: time.Now()}
		r.mu.Lock()
		r.reqs = append(r.reqs, q)
		r.byID[q.ID] = q
		if len(r.reqs) > apiRecMax {
			delete(r.byID, r.reqs[0].ID)
			r.reqs = r.reqs[1:]
		}
		r.mu.Unlock()
	case "Network.responseReceived":
		var e struct {
			RequestID string `json:"requestId"`
			Response  struct {
				Status   int    `json:"status"`
				MimeType string `json:"mimeType"`
			} `json:"response"`
		}
		if json.Unmarshal(raw, &e) != nil {
			return
		}
		r.mu.Lock()
		if q := r.byID[e.RequestID]; q != nil {
			q.Status, q.Mime = e.Response.Status, e.Response.MimeType
		}
		r.mu.Unlock()
	case "Network.loadingFinished":
		var e struct {
			RequestID string `json:"requestId"`
		}
		if json.Unmarshal(raw, &e) != nil {
			return
		}
		r.mu.Lock()
		q, c := r.byID[e.RequestID], r.conn
		r.mu.Unlock()
		if q == nil || c == nil || !strings.Contains(q.Mime, "json") {
			return
		}
		go func() { // the body is read off the read goroutine
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			res, err := c.Call(ctx, "Network.getResponseBody", map[string]any{"requestId": e.RequestID})
			if err != nil {
				return
			}
			var b struct {
				Body   string `json:"body"`
				Base64 bool   `json:"base64Encoded"`
			}
			if json.Unmarshal(res, &b) != nil || b.Base64 || len(b.Body) > 4<<20 {
				return
			}
			sh := jsonShape(b.Body)
			r.mu.Lock()
			q.Shape = sh
			r.mu.Unlock()
		}()
	}
}

// jsonShape is a JSON value's keys and types, two levels deep, never its values: {items: [{id: number, name:
// string}], total: number}. "" when it isn't JSON.
func jsonShape(body string) string {
	var v any
	if json.Unmarshal([]byte(body), &v) != nil {
		return ""
	}
	return clipShortCU(shapeOf(v, 0), 200)
}

func shapeOf(v any, depth int) string {
	switch x := v.(type) {
	case map[string]any:
		if depth >= 2 {
			return "{…}"
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		more := ""
		if len(keys) > 8 {
			more = fmt.Sprintf(", +%d more", len(keys)-8)
			keys = keys[:8]
		}
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = k + ": " + shapeOf(x[k], depth+1)
		}
		return "{" + strings.Join(parts, ", ") + more + "}"
	case []any:
		if len(x) == 0 {
			return "[]"
		}
		if depth >= 2 {
			return "[…]"
		}
		return "[" + shapeOf(x[0], depth) + "]" // a list's items are at the list's own depth
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "boolean"
	case nil:
		return "null"
	}
	return "?"
}

// apiGuardHeader is a header that means the endpoint needs more than the page's cookies: an anti-forgery token, a
// signature or a bearer token the page holds in script.
var apiGuardHeader = regexp.MustCompile(`^(authorization|x-(csrf|xsrf)[-a-z]*|(x-)?csrf[-a-z]*|x-[-a-z]*(signature|sign|token|nonce)[-a-z]*|signature)$`)

// apiNeedsGuard names the guard header the page sent this endpoint with this method ("" = none seen).
func apiNeedsGuard(reqs []apiReq, method, u string) string {
	pu, err := url.Parse(u)
	if err != nil {
		return ""
	}
	for _, q := range reqs {
		ru, err := url.Parse(q.URL)
		if err != nil || ru.Host != pu.Host || ru.Path != pu.Path || q.Method != method {
			continue
		}
		for _, h := range q.Headers {
			if apiGuardHeader.MatchString(h) {
				return h
			}
		}
	}
	return ""
}

// apiSnapshot is the recorder's requests and the page's address (pureAPIHook in tests). native says no DevTools.
func apiSnapshot(ctx context.Context) (reqs []apiReq, page string, native bool, err error) {
	if pureAPIHook != nil {
		return pureAPIHook.Reqs, pureAPIHook.Page, pureAPIHook.Native, nil
	}
	if nb := activeNativeBrowser(); nb != nil {
		return nil, pageURLFor(ctx), true, nil
	}
	if err := apiRec.arm(ctx); err != nil {
		return nil, "", false, err
	}
	var p string
	if s, err := webSessionFor(ctx); err == nil {
		_ = s.conn.eval(ctx, "location.href", &p)
	}
	apiRec.mu.Lock()
	for _, q := range apiRec.reqs {
		reqs = append(reqs, *q)
	}
	apiRec.mu.Unlock()
	return reqs, p, false, nil
}

const apiFetchJS = `(async () => { try {
 const o = { method: %s, credentials: "same-origin", headers: {} };
 const b = %s; if (b !== "") { o.body = b; o.headers["Content-Type"] = %s; }
 const r = await fetch(%s, o); const t = await r.text();
 return { status: r.status, mime: r.headers.get("content-type") || "", text: t.slice(0, %d), len: t.length };
} catch (e) { return { status: 0, err: String(e && e.message || e) }; } })()`

// apiCall runs one fetch inside the page.
func apiCall(ctx context.Context, method, u, body string) (int, string, string, error) {
	if pureAPIHook != nil {
		return pureAPIHook.Call(method, u, body)
	}
	s, err := webSessionFor(ctx)
	if err != nil {
		return 0, "", "", err
	}
	ct := "application/json"
	if t := strings.TrimSpace(body); t != "" && !strings.HasPrefix(t, "{") && !strings.HasPrefix(t, "[") {
		ct = "application/x-www-form-urlencoded"
	}
	js := fmt.Sprintf(apiFetchJS, strconvQuote(method), strconvQuote(body), strconvQuote(ct), strconvQuote(u), apiBodyMax+1)
	var r struct {
		Status int    `json:"status"`
		Mime   string `json:"mime"`
		Text   string `json:"text"`
		Err    string `json:"err"`
	}
	if err := s.conn.eval(ctx, js, &r); err != nil {
		return 0, "", "", err
	}
	if r.Status == 0 {
		return 0, "", "", fmt.Errorf("%s", firstNonEmpty(r.Err, "the request failed"))
	}
	return r.Status, r.Mime, r.Text, nil
}

func pureAPITool() llm.Tool {
	return pureTool(pureBAPIName, "With no url, list the XHR and fetch requests the browser's current page made to its site (method, address, status, response shape). With a url on the page's site, call it from the page with the page's own sign-in and return the response.",
		map[string]any{"url": str("Address, relative to the page or on the same site (none = list)"), "method": str("GET (default), POST, PUT, PATCH or DELETE"), "body": str("Request body (JSON or form text)")})
}

func pureCloseTool() llm.Tool {
	return pureTool(pureBCloseName, "Close the browser's current tab.", map[string]any{})
}

func (a *App) pureAPIRun(ctx context.Context, m map[string]any) string {
	const not = "Not called:"
	reqs, page, native, err := apiSnapshot(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return not + " the turn was stopped."
		}
		return not + " the browser didn't answer: " + pureBrowserErr(err.Error())
	}
	if native {
		return not + " the built-in browser here is this computer's own web view, which has no DevTools, so its requests aren't recorded and the page's API can't be called directly. " + pureBClickName + " and " + pureBTypeName + " use the page itself."
	}
	pu, err := url.Parse(page)
	if err != nil || (pu.Scheme != "http" && pu.Scheme != "https") || pu.Host == "" {
		return not + " the browser has no web page open (" + firstNonEmpty(page, "nothing") + "). " + pureBOpenName + " opens one."
	}
	origin := pu.Scheme + "://" + pu.Host
	raw := strings.TrimSpace(fmt.Sprint(firstNonNil(m["url"])))
	if raw == "" {
		return apiList(reqs, origin)
	}
	ru, err := pu.Parse(raw)
	if err != nil || ru.Host == "" {
		return not + " " + raw + " isn't an address."
	}
	if ru.Scheme+"://"+ru.Host != origin {
		return not + " " + ru.Scheme + "://" + ru.Host + " isn't the page's site (" + origin + "); only the page's own site is called."
	}
	method := strings.ToUpper(strings.TrimSpace(fmt.Sprint(firstNonNil(m["method"]))))
	if method == "" {
		method = "GET"
	}
	switch method {
	case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE":
	default:
		return not + " " + method + " isn't one of GET, HEAD, POST, PUT, PATCH, DELETE."
	}
	body := fmt.Sprint(firstNonNil(m["body"]))
	if b, ok := m["body"].(map[string]any); ok {
		body = mustJSON(b)
	}
	if (method == "GET" || method == "HEAD") && body != "" {
		return not + " a " + method + " request has no body."
	}
	if h := apiNeedsGuard(reqs, method, ru.String()); h != "" {
		return fmt.Sprintf("%s when the page calls %s %s it sends a %s header, which a direct call doesn't have. %s and %s use the page itself.", not, method, ru.Path, h, pureBClickName, pureBTypeName)
	}
	if pureIsPrivate(ctx, ru.Hostname()) && !pureHostOK(ctx, ru.Hostname()) {
		if h := a.pureBrowserPrivate(ctx, not, ru, "Read from this site?"); h != "" {
			return h
		}
	}
	if method != "GET" && method != "HEAD" {
		if a.workMode() == "plan" {
			return not + " Plan mode. " + method + " can change something on " + ru.Host + "."
		}
		detail := method + " " + ru.String()
		if body != "" {
			detail += "\n" + clipShortCU(body, 400)
		}
		if a.approval() == "autopilot" {
			// Push B review B5 (Argus_Loop.md Invariant 7): a write through the page's API acts as the user on the
			// site like a click that posts or buys, so Full access asks on the same floor card (no Always allow,
			// floorWait, a no holds for the turn).
			if h := pureHeld(ctx, not); h != "" {
				return h
			}
			if h := a.pureFloorWhy(ctx, "Call this site's API?", detail, browserAPIFloor(method, ru.Host), not, "a browser action", map[string]any{"browser": true}); h != "" {
				return h
			}
		} else {
			if h := pureHeld(ctx, not); h != "" {
				return h
			}
			why := "It sends a " + method + " request to " + ru.Host + " with the page's sign-in, which can change something there."
			if a.pureChoiceWith(ctx, "Call this site's API?", detail, why, "", map[string]any{"kind": "browser"}) == 0 {
				if ctx.Err() != nil {
					return not + " the turn was stopped."
				}
				pureDeclinedAs(ctx, method+" "+ru.Path, "a browser action")
				return not + " the user declined this request."
			}
		}
	}
	status, mime, text, err := apiCall(ctx, method, ru.String(), body)
	if err != nil {
		if ctx.Err() != nil {
			return not + " the turn was stopped."
		}
		return fmt.Sprintf("%s %s %s failed in the page: %s. %s and %s use the page itself.", not, method, ru.Path, pureBrowserErr(err.Error()), pureBClickName, pureBTypeName)
	}
	head := fmt.Sprintf("HTTP %d · %s %s", status, method, ru.String())
	if mime != "" {
		head += " · " + strings.SplitN(mime, ";", 2)[0]
	}
	cut := ""
	if len([]rune(text)) > apiBodyMax {
		text = string([]rune(text)[:apiBodyMax])
		cut = "\n…cut here."
	}
	if strings.Contains(mime, "json") {
		var v any
		if json.Unmarshal([]byte(text), &v) == nil {
			if b, err := json.MarshalIndent(v, "", " "); err == nil && len(b) <= apiBodyMax {
				text = string(b)
			}
		}
	}
	out := head + "\n\n" + strings.TrimSpace(text) + cut
	switch status {
	case 401, 403, 419, 422:
		out += fmt.Sprintf("\nThe site refused the direct call (HTTP %d): it may need a token the page holds. %s and %s use the page itself.", status, pureBClickName, pureBTypeName)
	}
	return out
}

func apiList(reqs []apiReq, origin string) string {
	var lines []string
	seen := map[string]bool{}
	for i := len(reqs) - 1; i >= 0 && len(lines) < apiListMax; i-- {
		q := reqs[i]
		u, err := url.Parse(q.URL)
		if err != nil || u.Scheme+"://"+u.Host != origin {
			continue
		}
		key := q.Method + " " + u.Path + "?" + u.RawQuery
		if seen[key] {
			continue
		}
		seen[key] = true
		addr := u.Path
		if u.RawQuery != "" {
			addr += "?" + clipShortCU(u.RawQuery, 80)
		}
		l := q.Method + " " + addr
		if q.Status > 0 {
			l += fmt.Sprintf(" · %d", q.Status)
		}
		if q.Mime != "" {
			l += " · " + q.Mime
		}
		if q.Shape != "" {
			l += " · " + q.Shape
		}
		for _, h := range q.Headers {
			if apiGuardHeader.MatchString(h) {
				l += " · sends " + h
				break
			}
		}
		lines = append(lines, l)
	}
	if len(lines) == 0 {
		return "No XHR or fetch requests to " + origin + " were recorded since the browser tools started watching this tab."
	}
	return fmt.Sprintf("Requests the page made to %s, newest first (%d):\n%s", origin, len(lines), strings.Join(lines, "\n"))
}

func firstNonNil(v any) any {
	if v == nil {
		return ""
	}
	return v
}

// pureCloseRun closes the browser's current tab. It ends nothing outside the browser, so it never asks.
func (a *App) pureCloseRun(ctx context.Context) string {
	if pureBrowserHook != nil {
		return pureBrowserHook(ctx, "close", nil)
	}
	if ownTaskTab(ctx) { // a browser task closes its own tab, never the one in front
		u := closeTaskTab(browserTaskOf(ctx))
		if u == "" {
			return "Not closed: this task has no tab open."
		}
		return "Closed this task's tab (" + clipShortCU(u, 80) + "). Its next browser call opens a new one."
	}
	v := hostBrowser.view()
	if !v.OK || v.Current == "" {
		return "Not closed: the browser has no tab open."
	}
	title := firstNonEmpty(v.Title, v.URL)
	nv := a.BrowserCloseTab(v.Current)
	return fmt.Sprintf("Closed the tab %q. %d tab(s) open now.", clipShortCU(title, 80), len(nv.Tabs))
}
