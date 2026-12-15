package main

// distro_browser (0.24.3): the web, driven like a person would read it, not by looking at pixels.
//
// Live 29 Nov 2026: "open pizzahut.com and order" on the isolated desktop took ~15 s a step, each step
// a model call carrying a fresh screenshot; clicks on the address bar and the + tab button missed;
// the page said Access Denied and the model went round in circles. The capture was never the slow
// part (it reads Xvfb's framebuffer): the model calls were, and guessing pixels made more of them.
//
// Now Chromium in the instance runs with its DevTools port open on 127.0.0.1 (per instance, its own
// profile), and Argus talks to it directly:
//   - open:  Page.navigate and wait for the load (one step, no address bar to click).
//   - read:  the page as text: title, address, numbered elements ([12] link "Order now"), the
//            visible text, capped so the result stays small.
//   - click: by number. The element is scrolled into view and gets a real mouse click at its centre,
//            so nothing misses. type: by number (focus, replace, optional Enter). key, scroll, back.
//   - screenshot: only when asked (Page.captureScreenshot, ~0.1 s), and then only one picture.
// The user still watches it live on the desktop card (the frame comes from Xvfb, never sent to a
// model), can Take over or Stop as before.
//
// A refused page (Access Denied, a captcha, "not available in your region") is called out as BLOCKED
// with what to do next: the browser was refused, which is not proof that the site or the business
// doesn't exist; find the official site for the user's country before saying anything isn't there.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/lacksonkapapahue/argus-desktop/internal/pagesense"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

const (
	webTextCap     = 1500 // visible text in a normal read
	webTextCapFull = 6000 // read with full=true
	webMaxEls      = 60   // numbered elements in a normal read
	webMaxElsFull  = 200
	webLoadWait    = 15 * time.Second
	webProfileDir  = "/root/.argus-browser"
)

// ---------- A small DevTools client ----------

type cdpConn struct {
	ws     *websocket.Conn
	wmu    sync.Mutex
	next   atomic.Int64
	pmu    sync.Mutex
	pend   map[int64]chan cdpReply
	done   chan struct{}
	closed atomic.Bool
	// onEvent (0.24.4, the built-in browser's live view) gets DevTools events, in order, on the
	// read goroutine: it must not block or Call synchronously.
	onEvent func(method string, params json.RawMessage)
	// A page's alert, confirm, prompt or leave-page dialog blocks every input and script call until it is
	// answered, so read() answers it at once (browser_dialogs.go) and keeps a note for the action's result.
	dmu     sync.Mutex
	dAnswer *string  // the text the next prompt gets (browser_type on the button that opens it)
	dNotes  []string // what was answered since the last action
}

type cdpReply struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func cdpDial(ctx context.Context, wsURL string) (*cdpConn, error) { return cdpDialEv(ctx, wsURL, nil) }

// cdpDialEv is cdpDial with an event handler (see cdpConn.onEvent).
func cdpDialEv(ctx context.Context, wsURL string, onEvent func(string, json.RawMessage)) (*cdpConn, error) {
	d := websocket.Dialer{HandshakeTimeout: 5 * time.Second, NetDialContext: deskDialContext}
	ws, _, err := d.DialContext(ctx, wsURL, nil)
	if err != nil {
		return nil, err
	}
	ws.SetReadLimit(64 << 20)
	c := &cdpConn{ws: ws, pend: map[int64]chan cdpReply{}, done: make(chan struct{}), onEvent: onEvent}
	go c.read()
	return c, nil
}

func (c *cdpConn) read() {
	defer func() {
		c.closed.Store(true)
		close(c.done)
	}()
	for {
		_, data, err := c.ws.ReadMessage()
		if err != nil {
			return
		}
		var m struct {
			ID     int64           `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			cdpReply
		}
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		if m.ID == 0 {
			if m.Method == "Page.javascriptDialogOpening" {
				c.answerDialog(m.Params)
			}
			if f := c.onEvent; f != nil && m.Method != "" {
				f(m.Method, m.Params)
			}
			continue
		}
		c.pmu.Lock()
		ch := c.pend[m.ID]
		delete(c.pend, m.ID)
		c.pmu.Unlock()
		if ch != nil {
			ch <- m.cdpReply
		}
	}
}

// cdpCallTimeout: one DevTools call never waits longer than this. A browser that stops answering
// (a hung renderer) gives an error the model can act on instead of holding the run until it times out.
var cdpCallTimeout = 45 * time.Second

func (c *cdpConn) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if c.closed.Load() {
		return nil, errors.New("browser connection closed")
	}
	id := c.next.Add(1)
	ch := make(chan cdpReply, 1)
	c.pmu.Lock()
	c.pend[id] = ch
	c.pmu.Unlock()
	if params == nil {
		params = map[string]any{}
	}
	msg, _ := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	c.wmu.Lock()
	err := c.ws.WriteMessage(websocket.TextMessage, msg)
	c.wmu.Unlock()
	if err != nil {
		return nil, err
	}
	tm := time.NewTimer(cdpCallTimeout)
	defer tm.Stop()
	select {
	case r := <-ch:
		if r.Error != nil {
			return nil, fmt.Errorf("%s: %s", method, r.Error.Message)
		}
		return r.Result, nil
	case <-c.done:
		return nil, errors.New("browser connection closed")
	case <-tm.C:
		c.pmu.Lock()
		delete(c.pend, id)
		c.pmu.Unlock()
		return nil, fmt.Errorf("the browser didn't answer %s in %s (it may be stuck): try again, or reload the page", method, cdpCallTimeout)
	case <-ctx.Done():
		c.pmu.Lock()
		delete(c.pend, id)
		c.pmu.Unlock()
		return nil, ctx.Err()
	}
}

// Send writes a DevTools command without waiting for its reply. Strict WebSocket FIFO order is
// preserved and read() discards replies for ids not in pend. Used for high-frequency stream acks
// and mousemove updates so compositor RTTs never stall the input stream.
func (c *cdpConn) Send(method string, params any) error {
	if c.closed.Load() {
		return errors.New("browser connection closed")
	}
	id := c.next.Add(1)
	if params == nil {
		params = map[string]any{}
	}
	msg, _ := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	c.wmu.Lock()
	err := c.ws.WriteMessage(websocket.TextMessage, msg)
	c.wmu.Unlock()
	return err
}

func (c *cdpConn) Close() { _ = c.ws.Close() }

// eval runs JavaScript in the page and decodes its (JSON-able) value into out.
func (c *cdpConn) eval(ctx context.Context, js string, out any) error {
	raw, err := c.Call(ctx, "Runtime.evaluate", map[string]any{"expression": js, "returnByValue": true, "awaitPromise": true, "userGesture": true})
	if err != nil {
		return err
	}
	var r struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return err
	}
	if r.ExceptionDetails != nil {
		return errors.New(firstNonEmpty(r.ExceptionDetails.Exception.Description, r.ExceptionDetails.Text))
	}
	if out == nil || len(r.Result.Value) == 0 {
		return nil
	}
	return json.Unmarshal(r.Result.Value, out)
}

// ---------- The browser in an instance ----------

type webTarget struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	URL   string `json:"url"`
	Title string `json:"title"`
	WS    string `json:"webSocketDebuggerUrl"`
	// Favicon is the page's icon as the browser found it (DevTools /json/list "faviconUrl"; empty until it has one).
	Favicon string `json:"faviconUrl,omitempty"`
}

type webSess struct {
	mu     sync.Mutex
	base   string // http://127.0.0.1:port
	conn   *cdpConn
	target string
}

var (
	webMu    sync.Mutex
	webSessM = map[string]*webSess{}
	// webEnsure makes sure the instance's browser is up with its DevTools port and returns its base
	// address. Tests point it at a local Chromium.
	webEnsure = appWebEnsure
	webHTTP   = &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DialContext: deskDialContext}} // on the Mac, loopback is the Linux box's
)

// webPort: one DevTools port per instance, stable across restarts.
func webPort(id string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	return 9300 + int(h.Sum32()%500)
}

func webAlive(base string) bool {
	resp, err := webHTTP.Get(base + "/json/version")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == 200
}

// webChromium finds a DevTools-capable browser in the instance's rootfs and the command that starts
// it with its port open (Chromium or Chrome; Falkon through QtWebEngine's own switch).
func webChromium(rf string, port int) (name, cmd string) {
	// 0.25.1: --disable-gpu. An instance's desktop is Xvfb with no GPU; without it Chromium 136 (Alpine,
	// arm64 and x86) fails GPU init and its renderer spins at 100% CPU, so DevTools never answers Page.enable
	// and a bot's distro_browser hung until its run timed out (live in TestBotSandboxDesktopBrowser).
	flags := fmt.Sprintf("--no-sandbox --disable-gpu --test-type --no-first-run --no-default-browser-check --disable-dev-shm-usage --hide-crash-restore-bubble --disable-session-crashed-bubble --noerrdialogs --disable-features=Translate --password-store=basic --remote-debugging-address=127.0.0.1 --remote-debugging-port=%d --user-data-dir=%s --window-position=0,0 --window-size=1280,690 about:blank", port, webProfileDir)
	for _, c := range []struct{ name, bin string }{
		{"Chromium", "usr/bin/chromium"}, {"Chromium", "usr/bin/chromium-browser"}, {"Chromium", "usr/lib/chromium/chromium"},
		{"Chrome", "usr/bin/google-chrome"}, {"Chrome", "usr/bin/google-chrome-stable"},
	} {
		if st, err := os.Stat(filepath.Join(rf, c.bin)); err == nil && !st.IsDir() {
			return c.name, "/" + c.bin + " " + flags
		}
	}
	if st, err := os.Stat(filepath.Join(rf, "usr/bin/falkon")); err == nil && !st.IsDir() {
		return "Falkon", fmt.Sprintf("QTWEBENGINE_DISABLE_SANDBOX=1 QTWEBENGINE_REMOTE_DEBUGGING=127.0.0.1:%d falkon about:blank", port)
	}
	return "", ""
}

func appWebEnsure(ctx context.Context, id string) (string, error) {
	if isHostWebID(id) { // the built-in browser on This Computer (browser_app.go), and its browser tasks' tabs
		return hostBrowser.ensure(ctx)
	}
	a := theApp
	base := fmt.Sprintf("http://127.0.0.1:%d", webPort(id))
	if webAlive(base) {
		return base, nil
	}
	if fr := a.TermDesktopFrame(id); !fr.OK {
		if fr = a.TermDesktopStart(id); !fr.OK {
			return "", errors.New(fr.Error)
		}
	}
	rf, tmp := termInstanceRootfs(id), termInstanceTmp(id)
	name, cmd := webChromium(rf, webPort(id))
	if cmd == "" {
		inst, _ := a.termReadInstanceMeta(id)
		ictx, cancel := context.WithTimeout(ctx, 6*time.Minute)
		ierr := a.deskEnsureApps(ictx, inst)
		cancel()
		if name, cmd = webChromium(rf, webPort(id)); cmd == "" {
			if ierr != nil { // 0.25.1: say why (a failed install read as "Ubuntu ships it as a snap")
				return "", fmt.Errorf("couldn't install Chromium in this instance (%v): use distro_desktop with open_url and actions instead", ierr)
			}
			return "", errors.New("no Chromium in this instance (Ubuntu ships it as a snap): use distro_desktop with open_url and actions instead")
		}
	}
	if err := termLaunchDesktopApp(rf, tmp, id, cmd); err != nil {
		return "", err
	}
	deadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if webAlive(base) {
			return base, nil
		}
		deskPause(250 * time.Millisecond)
	}
	return "", fmt.Errorf("%s started but its DevTools port didn't open", name)
}

func webTargets(base string) ([]webTarget, error) {
	resp, err := webHTTP.Get(base + "/json/list")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var all []webTarget
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&all); err != nil {
		return nil, err
	}
	var pages []webTarget
	for _, t := range all {
		if t.Type == "page" && !strings.HasPrefix(t.URL, "devtools://") && !strings.HasPrefix(t.URL, "chrome-extension://") && t.WS != "" {
			pages = append(pages, t)
		}
	}
	return pages, nil
}

func webNewTarget(base string) (webTarget, error) {
	req, _ := http.NewRequest(http.MethodPut, base+"/json/new?about:blank", nil)
	resp, err := webHTTP.Do(req)
	if err != nil {
		return webTarget{}, err
	}
	defer resp.Body.Close()
	var t webTarget
	err = json.NewDecoder(resp.Body).Decode(&t)
	return t, err
}

// webSession returns a live connection to the instance's current tab.
func webSession(ctx context.Context, id string) (*webSess, error) {
	webMu.Lock()
	s := webSessM[id]
	if s == nil {
		s = &webSess{}
		webSessM[id] = s
	}
	webMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn != nil && !s.conn.closed.Load() && webAlive(s.base) {
		return s, nil
	}
	if s.conn != nil {
		s.conn.Close()
		s.conn = nil
	}
	base, err := webEnsure(ctx, id)
	if err != nil {
		return nil, err
	}
	s.base = base
	pages, err := webTargets(base)
	if err != nil {
		return nil, err
	}
	var t webTarget
	if len(pages) > 0 {
		t = pages[0]
		for _, p := range pages {
			if p.ID == s.target {
				t = p
			}
		}
	} else if t, err = webNewTarget(base); err != nil {
		return nil, err
	}
	err = s.attach(ctx, t)
	if err != nil && strings.Contains(err.Error(), "didn't answer") && webKill != nil && webKill(id) {
		// 0.25.1: a browser started before --disable-gpu (or otherwise wedged) never answers: end it and
		// start a fresh one, once.
		if base, err = webEnsure(ctx, id); err != nil {
			return nil, err
		}
		s.base = base
		if pages, err = webTargets(base); err != nil {
			return nil, err
		}
		if len(pages) == 0 {
			if t, err = webNewTarget(base); err != nil {
				return nil, err
			}
		} else {
			t = pages[0]
		}
		err = s.attach(ctx, t)
	}
	return s, err
}

// webKill ends an instance's DevTools browser (found by its port in /proc) so the next webEnsure starts a
// fresh one. Says whether it ended anything.
var webKill = func(id string) bool {
	if isHostWebID(id) {
		return false
	}
	return killByCmdline(fmt.Sprintf("--remote-debugging-port=%d", webPort(id)))
}

func killByCmdline(mark string) bool {
	ents, err := os.ReadDir("/proc")
	if err != nil {
		return false
	}
	n := 0
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/cmdline")
		if err != nil || !strings.Contains(string(b), mark) {
			continue
		}
		if p, err := os.FindProcess(pid); err == nil && p.Kill() == nil {
			n++
		}
	}
	if n > 0 {
		time.Sleep(500 * time.Millisecond)
	}
	return n > 0
}

func (s *webSess) attach(ctx context.Context, t webTarget) error {
	c, err := cdpDial(ctx, t.WS)
	if err != nil {
		return err
	}
	if s.conn != nil {
		s.conn.Close()
	}
	s.conn, s.target = c, t.ID
	if _, err := c.Call(ctx, "Page.enable", nil); err != nil && ctx.Err() == nil && !strings.Contains(err.Error(), "Page.enable:") {
		return err // no answer at all: say so now rather than on every later call
	}
	_, _ = c.Call(ctx, "Page.bringToFront", nil)
	return nil
}

// followNewTab: a click that opened a new tab moves Argus to it. A new tab on an ad network (a pop-under) is
// closed again and Argus stays where it was: adHost is its host then, and followed is false.
func (s *webSess) followNewTab(ctx context.Context, before map[string]bool) (followed bool, adHost string) {
	// Under tabBirth, and never a tab Argus opened itself (another task's or the chat's new tab), and only one this
	// tab opened when DevTools says (browser_tabguard.go).
	tabBirth.Lock()
	pages, err := webTargets(s.base)
	if err != nil {
		tabBirth.Unlock()
		return false, ""
	}
	s.mu.Lock()
	from := s.target
	s.mu.Unlock()
	var found *webTarget
	for i, p := range pages {
		if before[p.ID] || isAgentTab(p.ID) || taskOfTab(p.ID) != "" {
			continue
		}
		if o := s.openerOf(ctx, p.ID); o != "" && from != "" && o != from {
			continue // another tab's pop-up
		}
		found = &pages[i]
		if !webIsAdURL(p.URL) {
			markAgentTab(p.ID)
		}
		break
	}
	tabBirth.Unlock()
	if found != nil {
		p := *found
		{
			if webIsAdURL(p.URL) {
				if resp, err := webHTTP.Get(s.base + "/json/close/" + url.PathEscape(p.ID)); err == nil {
					resp.Body.Close()
				}
				u, _ := url.Parse(p.URL)
				return false, u.Hostname()
			}
			s.mu.Lock()
			err := s.attach(ctx, p)
			s.mu.Unlock()
			return err == nil, ""
		}
	}
	return false, ""
}

// openerOf is the target that opened target id, as DevTools reports it ("" = unknown or none).
func (s *webSess) openerOf(ctx context.Context, id string) string {
	s.mu.Lock()
	c := s.conn
	s.mu.Unlock()
	if c == nil {
		return ""
	}
	cctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	raw, err := c.Call(cctx, "Target.getTargetInfo", map[string]any{"targetId": id})
	if err != nil {
		return ""
	}
	var r struct {
		TargetInfo struct {
			OpenerID string `json:"openerId"`
		} `json:"targetInfo"`
	}
	if json.Unmarshal(raw, &r) != nil {
		return ""
	}
	return r.TargetInfo.OpenerID
}

func (s *webSess) pageIDs() map[string]bool {
	m := map[string]bool{}
	if pages, err := webTargets(s.base); err == nil {
		for _, p := range pages {
			m[p.ID] = true
		}
	}
	return m
}

func webForget(id string) {
	webMu.Lock()
	s := webSessM[id]
	delete(webSessM, id)
	webMu.Unlock()
	if s != nil && s.conn != nil {
		s.conn.Close()
	}
}

// ---------- Reading a page ----------

type webPage struct {
	URL     string   `json:"url"`
	Title   string   `json:"title"`
	Text    string   `json:"text"`
	Els     []string `json:"els"`
	More    int      `json:"more"`
	ScrollY int      `json:"y"`
	ScrollH int      `json:"h"`
	ViewH   int      `json:"vh"`
	Ready   string   `json:"ready"`
	// Imgs: pictures on screen that didn't load or are all one picture (benchmark 2026-12-15 #7, internal/pagesense).
	Imgs pagesense.Images `json:"imgs"`
}

// webSnapshotJS numbers the visible, usable elements near the viewport (data-argus-ref) and returns
// the page as text. %d, %d, %t: max elements, text cap, whole page. An element keeps its number for as long as the
// document lives (Dec 2026): new elements get the next unused numbers, so a banner closed or a list grown between two
// reads never shifts [12] to [9]. Links and buttons inside ads (browser_popups.go) aren't numbered.
const webSnapshotJS = `(() => {
 const MAX = %d, TEXT = %d, ALL = %t;
 const clean = s => String(s || "").replace(/\s+/g, " ").trim();
` + webAdJS + pagesense.ImagesJS + `
 const q = s => clean(s).slice(0, 80).replace(/"/g, "'");
 const vis = el => { const r = el.getBoundingClientRect(); if (r.width < 2 || r.height < 2) return null;
   const s = getComputedStyle(el); if (s.visibility === "hidden" || s.display === "none" || +s.opacity === 0) return null; return r; };
 const near = r => ALL || (r.bottom > -innerHeight * 0.25 && r.top < innerHeight * 1.25);
 const SEL = 'a[href],button,input:not([type=hidden]),textarea,select,summary,[role=button],[role=link],[role=tab],[role=menuitem],[role=checkbox],[role=radio],[role=option],[role=combobox],[role=searchbox],[role=switch],[contenteditable=""],[contenteditable=true],[onclick]';
 const label = el => { if (el.labels && el.labels[0]) { const l = el.labels[0]; return el.tagName === "SELECT" && l.contains(el) ? l.innerText.replace(el.innerText, "") : l.innerText; } const id = el.getAttribute("aria-labelledby"); const l = id && document.getElementById(id); return l ? l.innerText : ""; };
 const name = el => q(el.getAttribute("aria-label") || (el.tagName === "INPUT" || el.tagName === "TEXTAREA" || el.tagName === "SELECT" ? label(el) : el.innerText) || el.title || el.alt || ((el.querySelector && el.querySelector("img[alt]")) || {}).alt || el.getAttribute("name") || "");
 let n = 0, more = 0, last = +window.__argusRefN || 0; const els = [], seen = new Set(), used = new Set();
 const firstOf = new Set(); // a copied element (cloneNode keeps attributes) gets a number of its own
 document.querySelectorAll("[data-argus-ref]").forEach(e => { const v = e.getAttribute("data-argus-ref"); if (firstOf.has(v)) e.removeAttribute("data-argus-ref"); else firstOf.add(v); });
 const inSeen = el => { for (let p = el.parentElement; p; p = p.parentElement) if (seen.has(p)) return true; return false; };
 for (const el of document.querySelectorAll(SEL)) {
   if (seen.has(el) || (el.tagName !== "INPUT" && inSeen(el)) || isAd(el)) continue;
   const r = vis(el); if (!r) continue;
   if (!near(r) || n >= MAX) { more++; continue; }
   let id = +el.getAttribute("data-argus-ref") || 0;
   if (!id || used.has(id)) { id = ++last; el.setAttribute("data-argus-ref", String(id)); }
   if (id > last) last = id;
   used.add(id); seen.add(el); n++;
   const tag = el.tagName.toLowerCase(), type = (el.getAttribute("type") || "").toLowerCase();
   let kind = el.getAttribute("role") || (tag === "a" ? "link" : tag === "input" ? (type || "text") + " field" : tag === "textarea" ? "text box" : tag);
   let line = "[" + id + "] " + kind + ' "' + name(el) + '"';
   if ((tag === "input" || tag === "textarea") && type !== "password" && el.value && !/checkbox|radio|submit|button/.test(type)) line += ' value="' + q(el.value) + '"';
   if ((tag === "input" || tag === "textarea") && el.placeholder) line += ' hint="' + q(el.placeholder) + '"';
   if (type === "checkbox" || type === "radio") line += el.checked ? " checked" : " unchecked";
   if (tag === "select") line += ' selected="' + q(el.selectedOptions[0] ? el.selectedOptions[0].text : "") + '" options: ' + [...el.options].slice(0, 12).map(o => q(o.text)).join(" | ");
   if (tag === "a") { try { const h = new URL(el.href, location.href); if (h.host && h.host !== location.host) line += " -> " + h.host; } catch (e) {} }
   if (el.disabled || el.getAttribute("aria-disabled") === "true") line += " (disabled)";
   els.push(line);
 }
 window.__argusRefN = last;
 let text = clean(document.body ? document.body.innerText : "");
 if (text.length > TEXT) text = text.slice(0, TEXT) + " …";
 return { url: location.href, title: document.title, text, els, more, y: Math.round(scrollY), h: Math.round((document.documentElement || document.body || {}).scrollHeight || 0), vh: innerHeight, ready: document.readyState, imgs: imgSurvey() };
})()`

func (s *webSess) read(ctx context.Context, full bool) (webPage, error) {
	maxEls, textCap := webMaxEls, webTextCap
	if full {
		maxEls, textCap = webMaxElsFull, webTextCapFull
	}
	var p webPage
	err := s.conn.eval(ctx, fmt.Sprintf(webSnapshotJS, maxEls, textCap, full), &p)
	return p, err
}

// mark tags the current document and starts watching it (browser_settle.go), so settle can tell when a new one has
// replaced it or when the page has gone quiet.
func (s *webSess) mark(ctx context.Context) string {
	tok := fmt.Sprintf("%d", time.Now().UnixNano())
	_ = s.conn.eval(ctx, fmt.Sprintf(settleMarkJS, strconvQuote(tok)), nil)
	return tok
}

func strconvQuote(s string) string { b, _ := json.Marshal(s); return string(b) }

// settle waits after an action that may load a page: if a new document replaces the marked one it waits for that one
// to finish loading (up to maxWait); if none comes (the page changed in place), it returns once the page has been
// quiet for a moment (settleDone, browser_settle.go).
func (s *webSess) settle(ctx context.Context, tok string, maxWait time.Duration) {
	start := time.Now()
	deadline := start.Add(maxWait)
	js := fmt.Sprintf(settleStateJS, strconvQuote(tok))
	for time.Now().Before(deadline) && ctx.Err() == nil {
		var raw string
		if err := s.conn.eval(ctx, js, &raw); err == nil {
			if st, ok := parseSettleState(raw); ok && settleDone(st, time.Since(start), false, false) {
				break
			}
		}
		deskPause(settlePoll)
	}
	deskPause(settleTail)
}

// ---------- Blocked pages ----------

var webBlockedSigns = []string{
	"access denied", "you don't have permission to access", "403 forbidden", "error 403", "request blocked",
	"attention required", "verify you are human", "verifying you are human", "are you a robot", "not a robot",
	"captcha", "unusual traffic", "pardon our interruption", "error 1020", "bot protection", "just a moment...",
	"not available in your country", "not available in your region", "not available in your location",
	"isn't available in your country", "is not available in your area",
}

// webBlocked says why a page looks like it refused the browser, or "".
func webBlocked(p webPage) string {
	if strings.HasPrefix(p.URL, "chrome-error://") { // a load failure, said with its reason by open
		return ""
	}
	head := strings.ToLower(p.Title + " " + firstN(p.Text, 700))
	for _, s := range webBlockedSigns {
		if strings.Contains(head, s) {
			return "the page says \"" + s + "\""
		}
	}
	return ""
}

func firstN(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

const webBlockedNext = "BLOCKED: this site refused THIS browser (bot protection, or the region the instance's internet comes from). " +
	"That is not proof the site or the business doesn't exist or doesn't serve the user. Don't retry the same page. " +
	"Next: find the official site for the user's country (search \"<brand> <country> official site\" or \"<brand> order online <city>\" with web search, or open a search page here), try that once; " +
	"then tell the user exactly what you found, quoting the source. Only say something isn't offered when an official source says so."

// ---------- Result text ----------

func webFormat(p webPage, did string) string {
	var b strings.Builder
	if did != "" {
		b.WriteString(did + "\n")
	}
	title := firstNonEmpty(clean1(p.Title), "(no title)")
	fmt.Fprintf(&b, "Page: %q · %s", title, p.URL)
	if p.ScrollH > p.ViewH && p.ViewH > 0 {
		fmt.Fprintf(&b, " · scrolled %d of %d px", p.ScrollY, p.ScrollH-p.ViewH)
	}
	if p.Ready != "" && p.Ready != "complete" {
		b.WriteString(" · still loading")
	}
	if why := webBlocked(p); why != "" {
		b.WriteString("\n" + webBlockedNext + " (" + why + ")")
	}
	if l := p.Imgs.Line(); l != "" {
		b.WriteString("\n" + l)
	}
	if len(p.Els) > 0 {
		b.WriteString("\nElements (click or type by number):\n" + strings.Join(p.Els, "\n"))
	}
	if p.More > 0 {
		fmt.Fprintf(&b, "\n(+%d more off screen: scroll, or read with full=true)", p.More)
	}
	if p.Text != "" {
		b.WriteString("\nText: " + p.Text)
	}
	return b.String()
}

func clean1(s string) string { return strings.Join(strings.Fields(s), " ") }

// ---------- Actions ----------

type webPoint struct {
	X, Y float64
	OK   bool
	Why  string
}

const webPointJS = `(() => { const el = document.querySelector('[data-argus-ref="%d"]');
 if (!el) return { OK: false, Why: "no element %d on this page now: read the page again" };
 el.scrollIntoView({ block: "center", inline: "center" });
 const r = el.getBoundingClientRect();
 if (r.width < 1 || r.height < 1) return { OK: false, Why: "element %d is hidden" };
 const x = r.left + Math.min(r.width / 2, 40), y = r.top + r.height / 2;
 const top = document.elementFromPoint(x, y);
 if (top && top !== el && !el.contains(top) && !top.contains(el)) return { OK: true, X: x, Y: y, Why: "covered by " + (top.innerText || top.tagName).trim().slice(0, 40) };
 return { OK: true, X: x, Y: y };
})()`

func (s *webSess) point(ctx context.Context, ref int) (webPoint, error) {
	var p webPoint
	if err := s.conn.eval(ctx, fmt.Sprintf(webPointJS, ref, ref, ref), &p); err != nil {
		return p, err
	}
	if !p.OK {
		return p, errors.New(p.Why)
	}
	return p, nil
}

func (s *webSess) mouseClick(ctx context.Context, x, y float64, count int) error {
	for _, t := range []string{"mouseMoved", "mousePressed", "mouseReleased"} {
		ev := map[string]any{"type": t, "x": x, "y": y, "button": "left", "clickCount": count}
		if t == "mouseMoved" {
			ev["button"] = "none"
			delete(ev, "clickCount")
		}
		if _, err := s.conn.Call(ctx, "Input.dispatchMouseEvent", ev); err != nil {
			return err
		}
	}
	return nil
}

var webKeys = map[string][3]any{ // name: key, code, keyCode
	"enter": {"Enter", "Enter", 13}, "return": {"Enter", "Enter", 13}, "tab": {"Tab", "Tab", 9},
	"escape": {"Escape", "Escape", 27}, "esc": {"Escape", "Escape", 27}, "backspace": {"Backspace", "Backspace", 8},
	"delete": {"Delete", "Delete", 46}, "arrowdown": {"ArrowDown", "ArrowDown", 40}, "down": {"ArrowDown", "ArrowDown", 40},
	"arrowup": {"ArrowUp", "ArrowUp", 38}, "up": {"ArrowUp", "ArrowUp", 38}, "arrowleft": {"ArrowLeft", "ArrowLeft", 37},
	"left": {"ArrowLeft", "ArrowLeft", 37}, "arrowright": {"ArrowRight", "ArrowRight", 39}, "right": {"ArrowRight", "ArrowRight", 39},
	"pagedown": {"PageDown", "PageDown", 34}, "pageup": {"PageUp", "PageUp", 33}, "home": {"Home", "Home", 36},
	"end": {"End", "End", 35}, "space": {" ", "Space", 32},
}

func (s *webSess) key(ctx context.Context, name string) error {
	k, ok := webKeys[strings.ToLower(strings.TrimSpace(name))]
	if !ok {
		return fmt.Errorf("unknown key %q (Enter, Tab, Escape, Backspace, Delete, ArrowUp/Down/Left/Right, PageUp/Down, Home, End, Space)", name)
	}
	down := map[string]any{"type": "rawKeyDown", "key": k[0], "code": k[1], "windowsVirtualKeyCode": k[2], "nativeVirtualKeyCode": k[2]}
	if k[0] == "Enter" {
		down["type"], down["text"] = "keyDown", "\r"
	}
	if k[0] == " " {
		down["type"], down["text"] = "keyDown", " "
	}
	if _, err := s.conn.Call(ctx, "Input.dispatchKeyEvent", down); err != nil {
		return err
	}
	_, err := s.conn.Call(ctx, "Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": k[0], "code": k[1], "windowsVirtualKeyCode": k[2], "nativeVirtualKeyCode": k[2]})
	return err
}

// webFocusJS focuses element n and selects what's in it, so typing replaces it. A <select> gets the
// option whose text matches instead (returned as "selected").
const webFocusJS = `((n, text) => { const el = document.querySelector('[data-argus-ref="' + n + '"]');
 if (!el) return "no element " + n + " on this page now: read the page again";
 el.scrollIntoView({ block: "center" });
 if (el.tagName === "SELECT") { const t = text.toLowerCase().trim();
   const o = [...el.options].find(o => o.text.toLowerCase().trim() === t) || [...el.options].find(o => o.text.toLowerCase().includes(t));
   if (!o) return "no option like " + JSON.stringify(text);
   el.value = o.value; el.dispatchEvent(new Event("input", { bubbles: true })); el.dispatchEvent(new Event("change", { bubbles: true })); return "selected"; }
 el.focus();
 if (el.select) el.select(); else if (el.isContentEditable) { const r = document.createRange(); r.selectNodeContents(el); const s = getSelection(); s.removeAllRanges(); s.addRange(r); }
 return document.activeElement === el || el.contains(document.activeElement) ? "ok" : "could not focus element " + n;
})(%d, %s)`

func (s *webSess) typeInto(ctx context.Context, ref int, text string) (string, error) {
	q, _ := json.Marshal(text)
	var r string
	if err := s.conn.eval(ctx, fmt.Sprintf(webFocusJS, ref, string(q)), &r); err != nil {
		return "", err
	}
	switch r {
	case "selected":
		return "selected", nil
	case "ok":
	default:
		return "", errors.New(r)
	}
	if text == "" {
		return "cleared", s.key(ctx, "Backspace")
	}
	_, err := s.conn.Call(ctx, "Input.insertText", map[string]any{"text": text})
	return "typed", err
}

func (s *webSess) screenshot(ctx context.Context) ([]byte, error) {
	raw, err := s.conn.Call(ctx, "Page.captureScreenshot", map[string]any{"format": "jpeg", "quality": deskVisionQ})
	if err != nil {
		return nil, err
	}
	var r struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(r.Data)
}

// ---------- The tool ----------

var webActions = map[string]bool{"open": true, "read": true, "click": true, "type": true, "key": true, "scroll": true, "back": true, "forward": true, "reload": true, "screenshot": true, "tabs": true}

func webTool(e *tools.Env, args map[string]any) string {
	a := theApp
	if a == nil {
		return "Error: Argus Desktop is not ready."
	}
	instID := strings.TrimSpace(tools.ArgS(args, "instance_id"))
	if cuHaltedFor(instID) {
		return cuHaltedMsg
	}
	if err := deskOps.Check(instID); err != nil {
		return "Error: " + err.Error()
	}
	act := strings.ToLower(strings.TrimSpace(tools.ArgS(args, "action")))
	if act == "" {
		if tools.ArgS(args, "url") != "" {
			act = "open"
		} else {
			act = "read"
		}
	}
	if !webActions[act] {
		return "Error: unknown action " + act + " (open, read, click, type, key, scroll, back, forward, reload, screenshot, tabs)."
	}
	ctx := e.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if err := a.waitWhileTakenOver(ctx, instID); err != nil {
		return "Stopped: " + err.Error()
	}
	cuStateMu.Lock()
	cuActive[instID] = time.Now().UnixMilli()
	cuStateMu.Unlock()

	started := time.Now()
	s, err := webSession(ctx, instID)
	if err != nil {
		return "Error: the browser didn't start: " + err.Error()
	}
	out, detail, err := webDo(ctx, s, act, args)
	if n := s.conn.takeDialogNotes(); n != "" && err == nil {
		out = n + " " + out
	}
	if err != nil {
		if strings.Contains(err.Error(), "connection closed") { // the tab went away: once more on a fresh one
			webForget(instID)
			if s, err = webSession(ctx, instID); err == nil {
				out, detail, err = webDo(ctx, s, act, args)
			}
		}
		if err != nil {
			webEmit(a, instID, act, "browser: "+err.Error())
			return "Error: " + err.Error()
		}
	}
	webEmit(a, instID, act, detail)
	if act == "screenshot" {
		return out + webLookImage(ctx, a, s, strings.TrimSpace(tools.ArgS(args, "question")))
	}
	if q := strings.TrimSpace(tools.ArgS(args, "question")); q != "" {
		out += webLookImage(ctx, a, s, q)
	}
	return fmt.Sprintf("OK (%.1fs) · %s", time.Since(started).Seconds(), out)
}

// webDo runs one action and returns the page as text afterwards.
func webDo(ctx context.Context, s *webSess, act string, args map[string]any) (string, string, error) {
	ref := tools.ArgI(args, "ref", 0)
	full := tools.ArgB(args, "full")
	did, detail := "", act
	switch act {
	case "open":
		u, err := deskNormalizeURL(firstNonEmpty(tools.ArgS(args, "url"), tools.ArgS(args, "text")))
		if err != nil {
			return "", "", err
		}
		tok := s.mark(ctx)
		raw, err := s.conn.Call(ctx, "Page.navigate", map[string]any{"url": u})
		if err != nil {
			return "", "", err
		}
		var nav struct {
			ErrorText string `json:"errorText"`
		}
		_ = json.Unmarshal(raw, &nav)
		if nav.ErrorText != "" {
			did = "Couldn't load " + u + ": " + nav.ErrorText + webNavHint(nav.ErrorText)
		} else {
			did = "Opened " + u
		}
		if nav.ErrorText == "" {
			s.settle(ctx, tok, webLoadWait)
			did = joinNote(did, webDismissPopups(ctx, s.conn.eval))
		} else { // nothing will load: the error page is up at once, so don't wait out the load bar
			deskPause(settleTail)
		}
		detail = "opened " + clipShortCU(u, 60)
	case "read", "screenshot":
		if act == "screenshot" {
			detail = "Captured page"
		} else {
			detail = "Read the page"
			if tools.ArgS(args, "after") == "swipe" { // the read after a swipe: let a list load its next rows first
				s.scrollSettle(ctx, s.mark(ctx), time.Now())
			}
			did = webDismissPopups(ctx, s.conn.eval)
		}
	case "click":
		if ref <= 0 {
			return "", "", errors.New("click needs ref: the element's number from the page text")
		}
		// A cover over the target (a banner, a modal's backdrop) would take a click at the target's point: wait for
		// it, let the pop-up handling close it, and click the element itself if it stays (browser_clickcover.go).
		coverNote, covered := webClickClear(ctx, s.conn.eval, ref)
		clickNoteBefore(ctx, s.conn.eval, ref) // what the click changes, said in its result (browser_clickresult.go)
		before := s.pageIDs()
		var p webPoint
		if covered {
			if err := s.conn.eval(ctx, fmt.Sprintf(webNativeClickJS, ref, tools.ArgB(args, "double")), &p); err != nil {
				return "", "", err
			}
			if !p.OK {
				return "", "", errors.New(firstNonEmpty(p.Why, fmt.Sprintf("could not click [%d]", ref)))
			}
		} else {
			var err error
			if p, err = s.point(ctx, ref); err != nil {
				return "", "", err
			}
		}
		showAgentCursor(ctx, s.conn.eval, ref, true, agentCursorDefault) // browser_cursor.go: never waits
		tok := s.mark(ctx)
		if !covered {
			count := 1
			if tools.ArgB(args, "double") {
				count = 2
			}
			if err := s.mouseClick(ctx, p.X, p.Y, count); err != nil {
				return "", "", err
			}
		}
		did = fmt.Sprintf("Clicked [%d]", ref)
		if coverNote != "" {
			did += " (" + coverNote + ")"
		} else if p.Why != "" {
			did += " (note: it was " + p.Why + ")"
		}
		deskPause(250 * time.Millisecond)
		if followed, ad := s.followNewTab(ctx, before); followed {
			did += "; it opened a new tab, now reading that tab"
			tok = ""
		} else if ad != "" {
			did += "; it opened an ad (" + ad + ") in a new tab, which was closed"
		}
		s.settle(ctx, tok, webLoadWait)
		did = joinNote(did, webDismissPopups(ctx, s.conn.eval))
		did = joinNote(did, clickNoteAfter(ctx, s.conn.eval))
		detail = fmt.Sprintf("clicked [%d]", ref)
	case "type":
		if ref <= 0 {
			return "", "", errors.New("type needs ref: the field's number from the page text")
		}
		text := tools.ArgS(args, "text")
		var press bool
		if s.conn.eval(ctx, fmt.Sprintf(webPressJS, ref), &press) == nil && press { // a button: press it, its prompt gets the text
			s.conn.setDialogAnswer(text)
			out, detail, err := webDo(ctx, s, "click", map[string]any{"ref": float64(ref)}) // as JSON decodes it (tools.ArgI)
			s.conn.clearDialogAnswer()
			return out, detail, err
		}
		showAgentCursor(ctx, s.conn.eval, ref, false, agentCursorDefault)
		how, err := s.typeInto(ctx, ref, text)
		if err != nil {
			return "", "", err
		}
		did = fmt.Sprintf("%s %q into [%d]", strings.ToUpper(how[:1])+how[1:], clipShortCU(text, 40), ref)
		if tools.ArgB(args, "submit") {
			tok := s.mark(ctx)
			if err := s.key(ctx, "Enter"); err != nil {
				return "", "", err
			}
			did += " and pressed Enter"
			s.settle(ctx, tok, webLoadWait)
		}
		detail = "typing " + fmt.Sprintf("%q", clipShortCU(text, 32))
	case "key":
		k := tools.ArgS(args, "key")
		tok := s.mark(ctx)
		if err := s.key(ctx, k); err != nil {
			return "", "", err
		}
		did = "Pressed " + k
		if strings.EqualFold(k, "enter") || strings.EqualFold(k, "return") {
			s.settle(ctx, tok, webLoadWait)
		}
		detail = "key " + k
	case "scroll":
		dir := strings.ToLower(tools.ArgS(args, "direction"))
		js := "window.scrollBy(0, innerHeight*0.8)"
		switch dir {
		case "up":
			js = "window.scrollBy(0, -innerHeight*0.8)"
		case "top":
			js = "window.scrollTo(0, 0)"
		case "bottom":
			js = "window.scrollTo(0, document.documentElement.scrollHeight)"
		default:
			dir = "down"
		}
		if ref > 0 {
			js = fmt.Sprintf(`(document.querySelector('[data-argus-ref="%d"]')||document.body).scrollIntoView({block:"center"})`, ref)
			dir = fmt.Sprintf("to [%d]", ref)
		}
		tok, marked := s.mark(ctx), time.Now()
		if err := s.conn.eval(ctx, js, nil); err != nil {
			return "", "", err
		}
		s.scrollSettle(ctx, tok, marked) // near the end: wait for the rows a list loads there (browser_scrollsettle.go)
		did, detail = "Scrolled "+dir, "scroll "+dir
	case "back", "forward", "reload":
		js := map[string]string{"back": "history.back()", "forward": "history.forward()", "reload": "location.reload()"}[act]
		tok := s.mark(ctx)
		if err := s.conn.eval(ctx, js, nil); err != nil {
			return "", "", err
		}
		s.settle(ctx, tok, webLoadWait)
		did = strings.ToUpper(act[:1]) + act[1:]
	case "tabs":
		pages, err := webTargets(s.base)
		if err != nil {
			return "", "", err
		}
		if n := ref; n > 0 {
			if n > len(pages) {
				return "", "", fmt.Errorf("there are %d tabs", len(pages))
			}
			s.mu.Lock()
			err := s.attach(ctx, pages[n-1])
			s.mu.Unlock()
			if err != nil {
				return "", "", err
			}
			did = fmt.Sprintf("Switched to tab %d", n)
			break
		}
		var lines []string
		for i, p := range pages {
			mark := ""
			if p.ID == s.target {
				mark = " (current)"
			}
			lines = append(lines, fmt.Sprintf("tab %d: %q %s%s", i+1, clean1(p.Title), p.URL, mark))
		}
		return "Tabs (switch with action=tabs, ref=N):\n" + strings.Join(lines, "\n"), "tabs", nil
	}
	p, err := s.read(ctx, full)
	if err != nil {
		return "", "", err
	}
	return webFormat(p, did), detail, nil
}

func webNavHint(errText string) string {
	switch {
	case strings.Contains(errText, "NAME_NOT_RESOLVED"):
		return " (that address doesn't exist as typed: check the spelling or search for the official site; it doesn't mean the business doesn't exist)"
	case strings.Contains(errText, "INTERNET_DISCONNECTED"), strings.Contains(errText, "NETWORK"):
		return " (no internet in the instance right now)"
	case strings.Contains(errText, "CONNECTION_REFUSED"), strings.Contains(errText, "TIMED_OUT"):
		return " (the server didn't answer: try again once, then search for the official site; it doesn't mean the business doesn't exist)"
	}
	return ""
}

// webEmit updates the live desktop card: the frame comes from Xvfb and never goes to a model.
func webEmit(a *App, id, act, detail string) {
	frame := deskOps.Frame(id)
	if !frame.OK {
		return
	}
	cuStateMu.Lock()
	cuActive[id] = time.Now().UnixMilli()
	cuStateMu.Unlock()
	a.termEmit("computer_use", map[string]any{
		"instance_id": id, "instance_name": frame.Name, "distro_id": frame.DistroID, "accent": frame.Accent,
		"action": act, "detail": detail, "img_b64": frame.ImgB64,
		"width": frame.Width, "height": frame.Height, "state": frame.State, "ram_kb": frame.RAMKB,
		"active": true, "taken_over": false,
	})
}

// webLookImage: a picture of the page only when asked (screenshot or question). A chat model that
// can see gets it attached; otherwise a vision model answers the question.
func webLookImage(ctx context.Context, a *App, s *webSess, question string) string {
	if a.cfg == nil || a.prefs.Vision.Off || a.prefs.Vision.NoPixels {
		return "\n(Pictures are off in settings: the page text is what there is.)"
	}
	jpg, err := s.screenshot(ctx)
	if err != nil {
		return "\n[Note: no screenshot: " + err.Error() + "]"
	}
	if _, err := jpeg.Decode(bytes.NewReader(jpg)); err != nil {
		return "\n[Note: no screenshot: " + err.Error() + "]"
	}
	if sink := tools.SinkOf(ctx); sink != nil {
		if f, err := os.CreateTemp("", "argus-web-*.jpg"); err == nil {
			_, werr := f.Write(jpg)
			f.Close()
			if werr == nil {
				sink.Add(tools.Image{Path: f.Name(), Mime: "image/jpeg", Caption: "Screenshot of the page after this distro_browser call."})
				line := "\n[Screenshot of the page attached: you see it right after this result.]"
				if question != "" {
					line += "\nLook for: " + question
				}
				return line
			}
			os.Remove(f.Name())
		}
	}
	q := firstNonEmpty(question, "Describe what this web page shows, briefly.")
	vctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	ans, model, verr := deskDescribe(vctx, a.cfg, jpg, "This is a web page in a browser. "+q)
	if verr != nil {
		return fmt.Sprintf("\n[Note: visual description unavailable: %v]", verr)
	}
	return fmt.Sprintf("\n[Page view (%s)]:\n%s", model, ans)
}
