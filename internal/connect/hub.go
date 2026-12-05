package connect

// 0.34.0 Apps from the gateway (the owner, 2026-12-04: "add the connectors from the gateway to the app. Focus on ease of
// use and oauth for supported ones. Then add the tools for Argus to use").
//
// argus-connect (blazeinchue/argus-connect, Worker argus-connect) holds the catalog the gateway admin offers: 70
// apps, 434 tools. Every ARGUS account has its own connections there (/v1/me/*), checked against the same session
// token Desktop already keeps for Account (bz_…). Desktop never sees those credentials: it lists the apps, starts
// OAuth (the provider comes back to argus-connect, which then sends the browser to Argus's loopback), saves a pasted
// key or the fields an app needs, and runs a tool through POST /v1/me/execute. Approval stays on this computer:
// reading tools run, anything else shows the approval card unless the user chose Always allow.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// HubDefault is the deployed argus-connect Worker.
const HubDefault = "https://argus-connect.blaze-app.workers.dev"

// HubBase is ARGUS_CONNECT_URL, else HubDefault.
func HubBase() string {
	if v := strings.TrimSpace(os.Getenv("ARGUS_CONNECT_URL")); v != "" {
		return strings.TrimRight(v, "/")
	}
	return HubDefault
}

// hubPrefix starts every gateway app tool name the model sees (app_gmail_list_messages), so none can clash with a
// built-in connector tool (github_issues) or a core tool.
const hubPrefix = "app_"

// ---------------- what argus-connect sends ----------------

type HubOAuth struct {
	Provider string   `json:"provider"`
	Scopes   []string `json:"scopes"`
	Ready    bool     `json:"ready"` // the admin set up this provider's OAuth client
}

type HubTokenAuth struct {
	Label    string `json:"label"`
	Optional bool   `json:"optional"`
}

type HubField struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Secret   bool   `json:"secret"`
	Optional bool   `json:"optional"`
}

type HubAuth struct {
	OAuth  *HubOAuth     `json:"oauth"`
	Token  *HubTokenAuth `json:"token"`
	Fields []HubField    `json:"fields"`
	None   bool          `json:"none"`
}

type HubToolInfo struct {
	Name        string `json:"name"`
	Full        string `json:"full"`
	Description string `json:"description"`
	ReadOnly    bool   `json:"readOnly"`
}

type HubConnInfo struct {
	Mode string         `json:"mode"`
	Meta map[string]any `json:"meta"`
}

type HubApp struct {
	ID            string        `json:"id"`
	Name          string        `json:"name"`
	Category      string        `json:"category"`
	Description   string        `json:"description"`
	Setup         string        `json:"setup"`
	Free          string        `json:"free"`
	Auth          HubAuth       `json:"auth"`
	Test          *string       `json:"test"`
	Tools         []HubToolInfo `json:"tools"`
	Enabled       bool          `json:"enabled"`
	DisabledTools []string      `json:"disabled_tools"`
	Connected     bool          `json:"connected"`
	Connection    *HubConnInfo  `json:"connection"`
}

// needsKey is whether the app does nothing until it is connected.
func (a HubApp) needsKey() bool {
	if a.Auth.None || (a.Auth.Token != nil && a.Auth.Token.Optional) {
		return false
	}
	return a.Auth.OAuth != nil || a.Auth.Token != nil || len(a.Auth.Fields) > 0
}

// ready is whether Argus can use the app's tools now.
func (a HubApp) ready() bool { return a.Enabled && (a.Connected || !a.needsKey()) }

func (a HubApp) kind() string {
	switch {
	case a.Auth.OAuth != nil && a.Auth.OAuth.Ready:
		return "oauth"
	case a.Auth.Token != nil || len(a.Auth.Fields) > 0:
		return "key"
	case a.Auth.OAuth != nil:
		return "oauth_soon" // OAuth only, and the admin hasn't added the provider's client yet
	}
	return "none"
}

func (a HubApp) account() string {
	if a.Connection == nil || a.Connection.Meta == nil {
		return ""
	}
	for _, k := range []string{"label", "token_hint"} {
		if s, ok := a.Connection.Meta[k].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// ---------------- state ----------------

type hubPending struct {
	URL    string
	cancel context.CancelFunc
}

type hubState struct {
	mu      sync.Mutex
	base    string
	token   func() string
	apps    []HubApp
	schemas map[string]map[string]any // full tool name (gmail_list_messages) → JSON schema
	fetched time.Time
	err     string
	pending map[string]*hubPending
	busy    bool
}

// SetHub plugs in the gateway apps: base is argus-connect, token the ARGUS session (bz_…, "" when signed out).
func (m *Manager) SetHub(base string, token func() string) {
	m.mu.Lock()
	if m.hub == nil {
		m.hub = &hubState{pending: map[string]*hubPending{}}
	}
	h := m.hub
	m.mu.Unlock()
	h.mu.Lock()
	h.base, h.token = strings.TrimRight(base, "/"), token
	h.mu.Unlock()
}

func (m *Manager) hubS() *hubState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.hub
}

func (h *hubState) bearer() string {
	if h == nil || h.token == nil {
		return ""
	}
	return strings.TrimSpace(h.token())
}

// HubError is argus-connect's {"error":{"code","message"}}.
type HubError struct {
	Status  int
	Code    string
	Message string
}

func (e *HubError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("%s (%d)", e.Code, e.Status)
}

var errHubSignedOut = errors.New("Sign in to your " + brand.NAME + " account (Settings › Account) to use apps from " + brand.NAME + " Connect.")

func (m *Manager) hubDo(ctx context.Context, method, path string, body, out any) error {
	h := m.hubS()
	if h == nil {
		return errHubSignedOut
	}
	tok := h.bearer()
	if tok == "" {
		return errHubSignedOut
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, h.base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", brand.NAME+"-Desktop/"+m.host.Version)
	res, err := m.hc.Do(req)
	if err != nil {
		return fmt.Errorf("%s Connect can't be reached right now (%v)", brand.NAME, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if res.StatusCode >= 400 {
		var e struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		he := &HubError{Status: res.StatusCode, Code: e.Error.Code, Message: e.Error.Message}
		if res.StatusCode == 401 && he.Code == "unauthorized" {
			he.Message = "Your " + brand.NAME + " sign-in has ended. Sign in again in Settings › Account."
		}
		// /v1/me/execute answers a failed call as {ok:false, error} with 400/401: hand it to the caller as is.
		if out != nil && strings.HasSuffix(path, "/execute") && json.Unmarshal(raw, out) == nil {
			return nil
		}
		return he
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// HubRefresh reloads the apps and their tools. Signed out, the list empties.
func (m *Manager) HubRefresh(ctx context.Context) error {
	h := m.hubS()
	if h == nil {
		return errHubSignedOut
	}
	defer m.changed()
	if h.bearer() == "" {
		h.mu.Lock()
		h.apps, h.schemas, h.err = nil, nil, ""
		h.mu.Unlock()
		return errHubSignedOut
	}
	var a struct {
		Apps []HubApp `json:"apps"`
	}
	err := m.hubDo(ctx, "GET", "/v1/me/apps", nil, &a)
	var t struct {
		Tools []llm.Tool `json:"tools"`
	}
	if err == nil {
		err = m.hubDo(ctx, "GET", "/v1/me/tools", nil, &t)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if err != nil {
		h.err = err.Error()
		return err
	}
	h.apps, h.err, h.fetched = a.Apps, "", time.Now()
	h.schemas = map[string]map[string]any{}
	for _, tl := range t.Tools {
		h.schemas[tl.Function.Name] = tl.Function.Parameters
	}
	return nil
}

// hubFresh refreshes when the list is older than max (the agent side calls it before a turn's tool list).
func (m *Manager) hubFresh(max time.Duration) {
	h := m.hubS()
	if h == nil || h.bearer() == "" {
		return
	}
	h.mu.Lock()
	stale := time.Since(h.fetched) > max && !h.busy
	if stale {
		h.busy = true
	}
	h.mu.Unlock()
	if !stale {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = m.HubRefresh(ctx)
		h.mu.Lock()
		h.busy = false
		h.mu.Unlock()
	}()
}

func (m *Manager) hubApps() []HubApp {
	h := m.hubS()
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]HubApp(nil), h.apps...)
}

func (m *Manager) hubApp(id string) (HubApp, bool) {
	for _, a := range m.hubApps() {
		if a.ID == id {
			return a, true
		}
	}
	return HubApp{}, false
}

// ---------------- views ----------------

type HubAppView struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Category    string            `json:"category"`
	Description string            `json:"description"`
	Setup       string            `json:"setup"`
	Free        string            `json:"free"`
	Kind        string            `json:"kind"`   // oauth | key | oauth_soon | none
	Status      string            `json:"status"` // connected | connecting | not_connected | ready (no key needed) | off
	Enabled     bool              `json:"enabled"`
	Connected   bool              `json:"connected"`
	Account     string            `json:"account"`
	Via         string            `json:"via"` // oauth | pasted
	TokenLabel  string            `json:"token_label,omitempty"`
	TokenOpt    bool              `json:"token_optional,omitempty"`
	Fields      []HubField        `json:"fields"`
	FieldValues map[string]string `json:"field_values,omitempty"` // non-secret fields already saved
	OAuthReady  bool              `json:"oauth_ready"`
	Provider    string            `json:"provider,omitempty"`
	CanTest     bool              `json:"can_test"`
	Pending     string            `json:"pending,omitempty"` // the sign-in page while OAuth runs
	Tools       []ToolView        `json:"tools"`
}

type HubView struct {
	SignedIn bool         `json:"signed_in"`
	Loaded   bool         `json:"loaded"`
	Error    string       `json:"error,omitempty"`
	Apps     []HubAppView `json:"apps"`
	Ready    int          `json:"ready"` // apps Argus can use now
}

func hubRisk(t HubToolInfo) Risk {
	if t.ReadOnly {
		return Read
	}
	return Write
}

func (m *Manager) hubAppView(a HubApp) HubAppView {
	h := m.hubS()
	v := HubAppView{ID: a.ID, Name: a.Name, Category: a.Category, Description: a.Description, Setup: a.Setup, Free: a.Free,
		Kind: a.kind(), Enabled: a.Enabled, Connected: a.Connected, Account: a.account(), Fields: a.Auth.Fields,
		CanTest: a.Test != nil || hasArgFreeRead(a)}
	if v.Fields == nil {
		v.Fields = []HubField{}
	}
	if a.Auth.Token != nil {
		v.TokenLabel, v.TokenOpt = a.Auth.Token.Label, a.Auth.Token.Optional
	}
	if a.Auth.OAuth != nil {
		v.OAuthReady, v.Provider = a.Auth.OAuth.Ready, a.Auth.OAuth.Provider
	}
	if a.Connection != nil {
		if s, ok := a.Connection.Meta["via"].(string); ok {
			v.Via = s
		}
		if f, ok := a.Connection.Meta["fields"].(map[string]any); ok {
			v.FieldValues = map[string]string{}
			for k, x := range f {
				if s, ok := x.(string); ok {
					v.FieldValues[k] = s
				}
			}
		}
	}
	h.mu.Lock()
	p := h.pending[a.ID]
	h.mu.Unlock()
	switch {
	case p != nil:
		v.Status, v.Pending = "connecting", p.URL
	case a.Connected && !a.Enabled:
		v.Status = "off"
	case a.Connected:
		v.Status = "connected"
	case !a.needsKey() && a.Enabled:
		v.Status = "ready"
	case !a.needsKey():
		v.Status = "off"
	default:
		v.Status = "not_connected"
	}
	st := m.store.Conn("hub:" + a.ID)
	off := map[string]bool{}
	for _, n := range a.DisabledTools {
		off[n] = true
	}
	for _, t := range a.Tools {
		r := hubRisk(t)
		mode := effMode(st.Modes[t.Name], r)
		if off[t.Name] {
			mode = "off"
		}
		v.Tools = append(v.Tools, ToolView{Name: t.Name, Desc: t.Description, Group: "app:" + a.ID, Risk: r, Mode: mode, Default: defMode(r)})
	}
	return v
}

func hasArgFreeRead(a HubApp) bool {
	for _, t := range a.Tools {
		if t.ReadOnly {
			return true
		}
	}
	return false
}

// HubView is the Apps section of Accounts.
func (m *Manager) HubView() HubView {
	h := m.hubS()
	v := HubView{Apps: []HubAppView{}}
	if h == nil {
		return v
	}
	v.SignedIn = h.bearer() != ""
	h.mu.Lock()
	v.Error, v.Loaded = h.err, !h.fetched.IsZero()
	h.mu.Unlock()
	if !v.SignedIn {
		return v
	}
	for _, a := range m.hubApps() {
		av := m.hubAppView(a)
		if a.ready() {
			v.Ready++
		}
		v.Apps = append(v.Apps, av)
	}
	return v
}

// ---------------- changes ----------------

// HubSetEnabled turns an app on or off for Argus (stored on the account, so every Argus app agrees).
func (m *Manager) HubSetEnabled(id string, on bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := m.hubDo(ctx, "PUT", "/v1/me/apps/"+id, map[string]any{"enabled": on}, nil); err != nil {
		return err
	}
	return m.HubRefresh(ctx)
}

// HubTestResult is what Test says.
type HubTestResult struct {
	OK    bool   `json:"ok"`
	Tool  string `json:"tool,omitempty"`
	Error string `json:"error,omitempty"`
	Data  string `json:"data,omitempty"`
}

// HubSave stores a pasted key and/or the fields an app needs, turns the app on and checks it with a test call.
func (m *Manager) HubSave(id, token string, fields map[string]string) HubTestResult {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	body := map[string]any{}
	if t := strings.TrimSpace(token); t != "" {
		body["token"] = t
	}
	clean := map[string]string{}
	for k, v := range fields {
		if v = strings.TrimSpace(v); v != "" {
			clean[k] = v
		}
	}
	if len(clean) > 0 {
		body["fields"] = clean
	}
	if err := m.hubDo(ctx, "PUT", "/v1/me/apps/"+id+"/connection", body, nil); err != nil {
		return HubTestResult{Error: err.Error()}
	}
	_ = m.hubDo(ctx, "PUT", "/v1/me/apps/"+id, map[string]any{"enabled": true}, nil)
	_ = m.HubRefresh(ctx)
	r := m.hubTest(ctx, id)
	if r.Error != "" && strings.Contains(r.Error, "no argument-free test") {
		return HubTestResult{OK: true}
	}
	return r
}

// HubDisconnect removes this account's connection to the app.
func (m *Manager) HubDisconnect(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	m.HubCancel(id)
	if err := m.hubDo(ctx, "DELETE", "/v1/me/apps/"+id+"/connection", nil, nil); err != nil {
		return err
	}
	return m.HubRefresh(ctx)
}

// HubTest runs the app's own check call.
func (m *Manager) HubTest(id string) HubTestResult {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	return m.hubTest(ctx, id)
}

func (m *Manager) hubTest(ctx context.Context, id string) HubTestResult {
	var r struct {
		OK    bool   `json:"ok"`
		Tool  string `json:"tool"`
		Data  string `json:"data"`
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := m.hubDo(ctx, "POST", "/v1/me/apps/"+id+"/test", map[string]any{}, &r); err != nil {
		return HubTestResult{Error: err.Error()}
	}
	out := HubTestResult{OK: r.OK, Tool: r.Tool, Data: clip(r.Data, 400)}
	if !r.OK && r.Error != nil {
		out.Error = r.Error.Message
		if r.Error.Code == "no_test" {
			out.Error = "no argument-free test call"
		}
	}
	return out
}

// HubToolMode sets ask / always / off for one app tool. Off also hides it on the account.
func (m *Manager) HubToolMode(id, tool, mode string) error {
	switch mode {
	case "ask", "always", "off", "":
	default:
		return errors.New("mode must be ask, always or off")
	}
	a, ok := m.hubApp(id)
	if !ok {
		return errors.New("no app " + id)
	}
	if err := m.store.Update("hub:"+id, func(s *ConnState) {
		if s.Modes == nil {
			s.Modes = map[string]string{}
		}
		if mode == "" || mode == "off" {
			delete(s.Modes, tool)
		} else {
			s.Modes[tool] = mode
		}
	}); err != nil {
		return err
	}
	off := map[string]bool{}
	for _, n := range a.DisabledTools {
		off[n] = true
	}
	was := off[tool]
	if mode == "off" {
		off[tool] = true
	} else {
		delete(off, tool)
	}
	if was != off[tool] {
		list := []string{}
		for n := range off {
			list = append(list, n)
		}
		sort.Strings(list)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := m.hubDo(ctx, "PUT", "/v1/me/apps/"+id, map[string]any{"disabled_tools": list}, nil); err != nil {
			return err
		}
		return m.HubRefresh(ctx)
	}
	m.changed()
	return nil
}

// ---------------- OAuth ----------------

// HubConnect signs in to an OAuth app in the browser. The provider returns to argus-connect, which saves the tokens
// to this account and sends the browser on to a one-time page on 127.0.0.1; Argus also checks the account every few
// seconds, so a browser that never comes back still finishes.
func (m *Manager) HubConnect(id string) ConnectResult {
	h := m.hubS()
	if h == nil || h.bearer() == "" {
		return fail(errHubSignedOut)
	}
	a, ok := m.hubApp(id)
	if !ok {
		return fail(errors.New("no app " + id))
	}
	if a.Auth.OAuth == nil {
		return fail(errors.New(a.Name + " connects with a key, not a sign-in"))
	}
	if !a.Auth.OAuth.Ready {
		return fail(errors.New("One-click sign-in for " + a.Name + " isn't switched on yet"))
	}
	m.HubCancel(id)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fail(fmt.Errorf("%s couldn't open a local port for the sign-in: %v", brand.NAME, err))
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	var start struct {
		URL string `json:"url"`
	}
	sctx, scancel := context.WithTimeout(ctx, 20*time.Second)
	err = m.hubDo(sctx, "POST", "/v1/me/apps/"+id+"/oauth/start", map[string]any{"return_to": fmt.Sprintf("http://127.0.0.1:%d/connected", port)}, &start)
	scancel()
	if err != nil || start.URL == "" {
		cancel()
		ln.Close()
		if err == nil {
			err = errors.New("no sign-in page came back")
		}
		return fail(err)
	}
	back := make(chan bool, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/connected", func(w http.ResponseWriter, r *http.Request) {
		ok := r.URL.Query().Get("status") == "ok"
		title, msg := "Connected", "You can close this tab and go back to "+brand.NAME+"."
		if !ok {
			title, msg = "That didn't connect", "Go back to "+brand.NAME+" and try again."
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		mark := "#1F4BD8"
		if !ok {
			mark = "#111110"
		}
		fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>`+brand.NAME+`</title><body style="font:15px/1.5 system-ui,sans-serif;background:#FBFBFA;color:#111110;display:grid;place-items:center;height:100vh;margin:0"><div style="max-width:440px;padding:32px;border:1px solid rgba(17,17,16,.18);background:#fff;box-shadow:inset 3px 0 0 %s"><div style="font:500 11px monospace;letter-spacing:.12em;text-transform:uppercase;color:%s">`+brand.NAME+`</div><h2 style="margin:8px 0 6px;font-weight:600">%s · %s</h2><p style="margin:0;color:rgba(17,17,16,.6)">%s</p></div></body>`,
			mark, mark, htmlEsc(a.Name), htmlEsc(title), htmlEsc(msg))
		select {
		case back <- ok:
		default:
		}
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	h.mu.Lock()
	h.pending[id] = &hubPending{URL: start.URL, cancel: cancel}
	h.mu.Unlock()
	m.changed()
	m.host.OpenURL(start.URL)
	go func() {
		defer func() {
			go func() {
				time.Sleep(1500 * time.Millisecond)
				c, cc := context.WithTimeout(context.Background(), 2*time.Second)
				defer cc()
				_ = srv.Shutdown(c)
			}()
			cancel()
			h.mu.Lock()
			if p := h.pending[id]; p != nil && p.URL == start.URL {
				delete(h.pending, id)
			}
			h.mu.Unlock()
			m.changed()
		}()
		tick := time.NewTicker(3 * time.Second)
		defer tick.Stop()
		connected := func() bool {
			c, cc := context.WithTimeout(context.Background(), 15*time.Second)
			defer cc()
			if m.HubRefresh(c) != nil {
				return false
			}
			x, _ := m.hubApp(id)
			return x.Connected
		}
		for {
			select {
			case <-ctx.Done():
				return
			case ok := <-back:
				if ok && connected() {
					m.host.Focus()
					m.toast(a.Name+" is connected", "ok")
				} else {
					m.toast(a.Name+" didn't connect. Try again from Accounts › Apps.", "error")
				}
				return
			case <-tick.C:
				if connected() {
					m.host.Focus()
					m.toast(a.Name+" is connected", "ok")
					return
				}
			}
		}
	}()
	return ConnectResult{Status: "waiting", URL: start.URL}
}

// HubCancel stops a sign-in that is waiting.
func (m *Manager) HubCancel(id string) {
	h := m.hubS()
	if h == nil {
		return
	}
	h.mu.Lock()
	p := h.pending[id]
	delete(h.pending, id)
	h.mu.Unlock()
	if p != nil && p.cancel != nil {
		p.cancel()
		m.changed()
	}
}

// ---------------- the agent side ----------------

func hubGroup(id string) string { return "app:" + id }

// hubReadyGroups are the gateway apps Argus can use now.
func (m *Manager) hubReadyGroups() []string {
	var out []string
	for _, a := range m.hubApps() {
		if a.ready() {
			out = append(out, hubGroup(a.ID))
		}
	}
	return out
}

// hubTool finds an app tool by the name the model sees (app_gmail_send) or argus-connect's (gmail_send).
func (m *Manager) hubTool(name string) (HubApp, HubToolInfo, bool) {
	full := strings.TrimPrefix(name, hubPrefix)
	for _, a := range m.hubApps() {
		for _, t := range a.Tools {
			if t.Full == full {
				return a, t, true
			}
		}
	}
	return HubApp{}, HubToolInfo{}, false
}

func (m *Manager) hubMode(a HubApp, t HubToolInfo) string {
	for _, n := range a.DisabledTools {
		if n == t.Name {
			return "off"
		}
	}
	return effMode(m.store.Conn("hub:" + a.ID).Modes[t.Name], hubRisk(t))
}

func (m *Manager) hubSchema(full string) map[string]any {
	h := m.hubS()
	if h != nil {
		h.mu.Lock()
		s := h.schemas[full]
		h.mu.Unlock()
		if s != nil {
			return s
		}
	}
	return map[string]any{"type": "object", "properties": map[string]any{}}
}

// hubGroupTools is one app's tools as the model sees them.
func (m *Manager) hubGroupTools(id string) []llm.Tool {
	a, ok := m.hubApp(id)
	if !ok || !a.ready() {
		return nil
	}
	var out []llm.Tool
	for _, t := range a.Tools {
		if m.hubMode(a, t) == "off" {
			continue
		}
		name := hubPrefix + t.Full
		if len(name) > 64 {
			continue
		}
		lt := llm.Tool{Type: "function"}
		lt.Function.Name = name
		lt.Function.Description = clip("["+a.Name+"] "+t.Description, 900)
		lt.Function.Parameters = m.hubSchema(t.Full)
		out = append(out, lt)
	}
	return out
}

// HubReadyNames are the names of the apps Argus can use now (for the chat's one system line).
func (m *Manager) HubReadyNames() []string {
	var out []string
	for _, a := range m.hubApps() {
		if a.ready() && a.needsKey() {
			out = append(out, a.Name)
		}
	}
	return out
}

// HubAny is whether the account has any app Argus can use now.
func (m *Manager) HubAny() bool {
	m.hubFresh(5 * time.Minute)
	return len(m.hubReadyGroups()) > 0
}

// runHub runs one app tool through the approval gate and argus-connect.
func (m *Manager) runHub(ctx context.Context, name string, a args) string {
	app, t, ok := m.hubTool(name)
	if !ok {
		return "Error: there is no app tool called " + name + "."
	}
	if app.needsKey() && !app.Connected {
		m.emit("hub_suggest", map[string]string{"id": app.ID, "name": app.Name, "action": "connect", "reason": brand.NAME + " needs " + app.Name + " for this (" + strings.ReplaceAll(t.Name, "_", " ") + ")."})
		return "Error: " + app.Name + " isn't connected. " + brand.NAME + " showed the user a Connect button; continue after they connect it, or do the task another way."
	}
	if !app.Enabled {
		m.emit("hub_suggest", map[string]string{"id": app.ID, "name": app.Name, "action": "enable", "reason": app.Name + " is turned off for " + brand.NAME + "."})
		return "Error: the user turned " + app.Name + " off for " + brand.NAME + ". " + brand.NAME + " showed them a Turn on button."
	}
	mode := m.hubMode(app, t)
	if mode == "off" {
		return "Error: the user turned " + t.Name + " off for " + app.Name + ". Don't use it; say so if it's needed."
	}
	m.markLoaded(hubGroup(app.ID))
	st := m.store.Conn("hub:" + app.ID)
	if !m.approve("hub:"+app.ID, app.Name, t.Name, hubRisk(t), mode, st.Modes[t.Name] == "", nil, a) {
		return "The user declined " + app.Name + " · " + t.Name + ". Nothing was done."
	}
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	var r struct {
		OK    bool            `json:"ok"`
		Data  json.RawMessage `json:"data"`
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := m.hubDo(cctx, "POST", "/v1/me/execute", map[string]any{"name": t.Full, "arguments": map[string]any(a)}, &r); err != nil {
		return "Error in " + app.Name + " · " + t.Name + ": " + err.Error()
	}
	if !r.OK {
		msg := "the call failed"
		if r.Error != nil {
			msg = r.Error.Message
			switch r.Error.Code {
			case "not_connected", "expired":
				m.emit("hub_suggest", map[string]string{"id": app.ID, "name": app.Name, "action": "connect", "reason": "Reconnect " + app.Name + " so " + brand.NAME + " can use it."})
				go func() {
					c, cc := context.WithTimeout(context.Background(), 15*time.Second)
					defer cc()
					_ = m.HubRefresh(c)
				}()
			}
		}
		return "Error in " + app.Name + " · " + t.Name + ": " + msg
	}
	out := string(r.Data)
	var s string
	if json.Unmarshal(r.Data, &s) == nil {
		out = s
	}
	return clipTail(out, 12000)
}

func clipTail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + fmt.Sprintf("\n[%d more characters cut]", len(s)-n)
}

// ---------------- two tools for the pure chat ----------------

const (
	AppToolsName = "app_tools"
	AppRunName   = "app_run"
)

// AppTools lists the tools of the user's connected apps: app_tools finds them, app_run runs one. The chat keeps two
// fixed tools instead of hundreds, the way argus-connect's lean MCP mode does.
func (m *Manager) AppTools() []llm.Tool {
	if !m.HubAny() {
		return nil
	}
	var names []string
	for _, a := range m.hubApps() {
		if a.ready() {
			names = append(names, a.ID)
		}
	}
	return []llm.Tool{
		toolDef(AppToolsName, "List the tools of the user's connected apps, with each tool's arguments. Give an app id to see only its tools, or words to search by.",
			map[string]any{"app": str("App id, one of: " + strings.Join(names, ", ")), "query": str("Words to search tool names and descriptions by")}, nil),
		toolDef(AppRunName, "Run one tool of the user's connected apps by its name from app_tools, with its arguments.",
			map[string]any{"name": str("Tool name from app_tools, e.g. gmail_list_messages"), "arguments": map[string]any{"type": "object", "description": "The tool's arguments", "additionalProperties": true}}, []string{"name"}),
	}
}

// IsAppTool says whether a name is one of the two pure-chat app tools.
func IsAppTool(name string) bool { return name == AppToolsName || name == AppRunName }

// RunAppTool answers app_tools or app_run.
func (m *Manager) RunAppTool(ctx context.Context, name, raw string) string {
	a := args{}
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &a); err != nil {
			return "Not run: the arguments weren't valid JSON."
		}
	}
	if name == AppToolsName {
		return m.listAppTools(a.s("app"), a.s("query"))
	}
	tool := strings.TrimPrefix(a.s("name"), hubPrefix)
	if tool == "" {
		return "Not run: name the tool to run (from app_tools)."
	}
	inner := args{}
	switch v := a["arguments"].(type) {
	case map[string]any:
		inner = v
	case string:
		_ = json.Unmarshal([]byte(v), &inner)
	case nil:
		for k, x := range a { // arguments written beside name
			if k != "name" {
				inner[k] = x
			}
		}
	}
	if _, _, ok := m.hubTool(tool); !ok {
		return "Not run: there is no app tool called " + tool + ". Call app_tools to see the tools of the connected apps."
	}
	return m.runHub(ctx, hubPrefix+tool, inner)
}

func (m *Manager) listAppTools(app, query string) string {
	q := strings.Fields(strings.ToLower(query))
	var b strings.Builder
	n := 0
	for _, a := range m.hubApps() {
		if !a.ready() || (app != "" && a.ID != app) {
			continue
		}
		head := false
		for _, t := range a.Tools {
			if m.hubMode(a, t) == "off" {
				continue
			}
			hay := strings.ToLower(t.Full + " " + t.Description + " " + a.Name)
			match := true
			for _, w := range q {
				if !strings.Contains(hay, w) {
					match = false
				}
			}
			if !match {
				continue
			}
			if !head {
				who := ""
				if acct := a.account(); acct != "" && !strings.HasPrefix(acct, "…") {
					who = " (" + acct + ")"
				}
				fmt.Fprintf(&b, "%s%s:\n", a.Name, who)
				head = true
			}
			sch, _ := json.Marshal(m.hubSchema(t.Full)["properties"])
			kind := "reads"
			if !t.ReadOnly {
				kind = "changes things, asks the user first"
			}
			fmt.Fprintf(&b, "- %s (%s): %s Arguments: %s\n", t.Full, kind, clip(t.Description, 200), clip(string(sch), 600))
			n++
			if n >= 60 {
				b.WriteString("[more tools: narrow it with app or query]\n")
				return b.String()
			}
		}
	}
	if n == 0 {
		if app != "" {
			if a, ok := m.hubApp(app); ok && !a.ready() {
				return a.Name + " isn't connected or is turned off."
			}
		}
		return "No tool matched. Connected apps: " + strings.Join(m.hubReadyIDs(), ", ") + "."
	}
	return b.String()
}

func (m *Manager) hubReadyIDs() []string {
	var out []string
	for _, a := range m.hubApps() {
		if a.ready() {
			out = append(out, a.ID)
		}
	}
	return out
}
