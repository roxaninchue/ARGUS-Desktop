package connect

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeHub is argus-connect's /v1/me/* for one user.
type fakeHub struct {
	mu        sync.Mutex
	connected map[string]bool
	enabled   map[string]bool
	executed  []string
	saved     map[string]any
	returnTo  string
}

func (f *fakeHub) apps() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	app := func(id, name string, auth map[string]any, tools []map[string]any) map[string]any {
		return map[string]any{"id": id, "name": name, "category": "Dev", "description": name + " tools", "setup": "", "free": "free",
			"auth": auth, "test": nil, "tools": tools, "enabled": f.enabled[id], "disabled_tools": []string{}, "connected": f.connected[id],
			"connection": map[string]any{"mode": "oauth", "meta": map[string]any{"label": "sam"}}}
	}
	return []map[string]any{
		app("github", "GitHub", map[string]any{"oauth": map[string]any{"provider": "github", "scopes": []string{"repo"}, "ready": true}, "fields": []any{}, "none": false},
			[]map[string]any{{"name": "list_repos", "full": "github_list_repos", "description": "List repos", "readOnly": true}, {"name": "create_issue", "full": "github_create_issue", "description": "Open an issue", "readOnly": false}}),
		app("tavily", "Tavily", map[string]any{"oauth": nil, "token": map[string]any{"label": "API key"}, "fields": []any{}, "none": false},
			[]map[string]any{{"name": "search", "full": "tavily_search", "description": "Search", "readOnly": false}}),
		app("wikipedia", "Wikipedia", map[string]any{"oauth": nil, "token": nil, "fields": []any{}, "none": true},
			[]map[string]any{{"name": "search", "full": "wikipedia_search", "description": "Search Wikipedia", "readOnly": true}}),
	}
}

func (f *fakeHub) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer bz_test" {
			w.WriteHeader(401)
			io.WriteString(w, `{"error":{"code":"unauthorized","message":"Sign in"}}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		var b map[string]any
		_ = json.Unmarshal(body, &b)
		w.Header().Set("Content-Type", "application/json")
		p := r.URL.Path
		switch {
		case p == "/v1/me/apps" && r.Method == "GET":
			json.NewEncoder(w).Encode(map[string]any{"apps": f.apps()})
		case p == "/v1/me/tools":
			var tools []map[string]any
			for _, a := range f.apps() {
				if !a["enabled"].(bool) {
					continue
				}
				for _, tl := range a["tools"].([]map[string]any) {
					tools = append(tools, map[string]any{"type": "function", "function": map[string]any{"name": tl["full"], "description": tl["description"],
						"parameters": map[string]any{"type": "object", "properties": map[string]any{"q": map[string]any{"type": "string"}}}}})
				}
			}
			json.NewEncoder(w).Encode(map[string]any{"tools": tools})
		case strings.HasSuffix(p, "/oauth/start"):
			f.mu.Lock()
			f.returnTo, _ = b["return_to"].(string)
			f.mu.Unlock()
			json.NewEncoder(w).Encode(map[string]any{"url": "https://github.com/login/oauth/authorize?state=x"})
		case strings.HasSuffix(p, "/connection") && r.Method == "PUT":
			id := strings.Split(p, "/")[4]
			f.mu.Lock()
			f.connected[id] = true
			f.saved = b
			f.mu.Unlock()
			io.WriteString(w, `{"ok":true}`)
		case strings.HasSuffix(p, "/connection") && r.Method == "DELETE":
			id := strings.Split(p, "/")[4]
			f.mu.Lock()
			delete(f.connected, id)
			f.mu.Unlock()
			io.WriteString(w, `{"ok":true}`)
		case strings.HasSuffix(p, "/test"):
			io.WriteString(w, `{"ok":true,"tool":"x","data":"{}"}`)
		case strings.HasPrefix(p, "/v1/me/apps/") && r.Method == "PUT":
			id := strings.Split(p, "/")[4]
			if on, ok := b["enabled"].(bool); ok {
				f.mu.Lock()
				f.enabled[id] = on
				f.mu.Unlock()
			}
			io.WriteString(w, `{}`)
		case p == "/v1/me/execute":
			f.mu.Lock()
			f.executed = append(f.executed, b["name"].(string))
			f.mu.Unlock()
			if b["name"] == "tavily_search" {
				w.WriteHeader(401)
				io.WriteString(w, `{"ok":false,"error":{"code":"not_connected","message":"Tavily is not connected"}}`)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": map[string]any{"items": []string{"argus-desktop"}}})
		default:
			t.Errorf("unexpected %s %s", r.Method, p)
			w.WriteHeader(404)
		}
	})
}

func newHubManager(t *testing.T, confirm bool) (*Manager, *fakeHub, *[]string) {
	f := &fakeHub{connected: map[string]bool{"github": true}, enabled: map[string]bool{"github": true, "wikipedia": true}}
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	var events []string
	var mu sync.Mutex
	m := NewWith(t.TempDir(), &MemSecrets{}, Host{
		Emit:    func(ev string, d any) { mu.Lock(); events = append(events, ev); mu.Unlock() },
		Confirm: func(title, detail string, _ bool) (bool, bool) { return confirm, false },
	}, nil, nil)
	m.SetHub(srv.URL, func() string { return "bz_test" })
	if err := m.HubRefresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	return m, f, &events
}

func TestHubViewAndGroups(t *testing.T) {
	m, _, _ := newHubManager(t, true)
	v := m.HubView()
	if !v.SignedIn || len(v.Apps) != 3 || v.Ready != 2 {
		t.Fatalf("view: %+v", v)
	}
	st := map[string]string{}
	for _, a := range v.Apps {
		st[a.ID] = a.Status + "/" + a.Kind
	}
	if st["github"] != "connected/oauth" || st["tavily"] != "not_connected/key" || st["wikipedia"] != "ready/none" {
		t.Fatalf("statuses: %v", st)
	}
	g := strings.Join(m.readyGroups(), ",")
	if g != "app:github,app:wikipedia" {
		t.Fatalf("groups: %s", g)
	}
	tools := m.groupTools("app:github")
	if len(tools) != 2 || tools[0].Function.Name != "app_github_list_repos" {
		t.Fatalf("tools: %+v", tools)
	}
	if !m.Handles("app_github_create_issue") || m.Handles("app_nope") {
		t.Fatal("Handles")
	}
	if !strings.Contains(m.PromptBlock(), "GitHub as sam: group app:github") {
		t.Fatalf("prompt: %s", m.PromptBlock())
	}
	if names := m.HubReadyNames(); len(names) != 1 || names[0] != "GitHub" {
		t.Fatalf("ready names: %v", names)
	}
}

func TestHubRunApproval(t *testing.T) {
	m, f, events := newHubManager(t, false)
	// reading runs without a card
	out := m.Run(context.Background(), "app_github_list_repos", `{}`)
	if !strings.Contains(out, "argus-desktop") {
		t.Fatalf("read: %s", out)
	}
	// a write asks; declined, nothing runs
	out = m.Run(context.Background(), "app_github_create_issue", `{"q":"x"}`)
	if !strings.Contains(out, "declined") || len(f.executed) != 1 {
		t.Fatalf("write declined: %s %v", out, f.executed)
	}
	// not connected: a Connect card
	out = m.Run(context.Background(), "app_tavily_search", `{}`)
	if !strings.Contains(out, "isn't connected") || !strings.Contains(strings.Join(*events, ","), "hub_suggest") {
		t.Fatalf("not connected: %s %v", out, *events)
	}
	// Always allow persists locally
	if err := m.HubToolMode("github", "create_issue", "always"); err != nil {
		t.Fatal(err)
	}
	out = m.Run(context.Background(), "app_github_create_issue", `{"q":"x"}`)
	if !strings.Contains(out, "argus-desktop") {
		t.Fatalf("always: %s", out)
	}
}

func TestHubPureTools(t *testing.T) {
	m, f, _ := newHubManager(t, true)
	ts := m.AppTools()
	// tavily needs a key and has none, so app_connect is sent beside the two (lean.go).
	if len(ts) != 3 || ts[0].Function.Name != AppToolsName || ts[1].Function.Name != AppRunName || ts[2].Function.Name != AppConnectName {
		t.Fatalf("app tools: %+v", ts)
	}
	list := m.RunAppTool(context.Background(), AppToolsName, `{"query":"issue"}`)
	if !strings.Contains(list, "github_create_issue") || strings.Contains(list, "github_list_repos") {
		t.Fatalf("list: %s", list)
	}
	out := m.RunAppTool(context.Background(), AppRunName, `{"name":"github_list_repos","arguments":{}}`)
	if !strings.Contains(out, "argus-desktop") {
		t.Fatalf("run: %s", out)
	}
	out = m.RunAppTool(context.Background(), AppRunName, `{"name":"app_wikipedia_search","q":"Kitwe"}`)
	if !strings.Contains(out, "argus-desktop") || f.executed[len(f.executed)-1] != "wikipedia_search" {
		t.Fatalf("run beside: %s %v", out, f.executed)
	}
	if out := m.RunAppTool(context.Background(), AppRunName, `{"name":"nope_x"}`); !strings.Contains(out, "no app tool") {
		t.Fatalf("unknown: %s", out)
	}
}

func TestHubSaveKeyAndDisconnect(t *testing.T) {
	m, f, _ := newHubManager(t, true)
	r := m.HubSave("tavily", " tvly-123 ", nil)
	if !r.OK {
		t.Fatalf("save: %+v", r)
	}
	if f.saved["token"] != "tvly-123" || !f.enabled["tavily"] {
		t.Fatalf("saved %v enabled %v", f.saved, f.enabled)
	}
	if err := m.HubDisconnect("tavily"); err != nil {
		t.Fatal(err)
	}
	a, _ := m.hubApp("tavily")
	if a.Connected {
		t.Fatal("still connected")
	}
}

func TestHubOAuthReturn(t *testing.T) {
	m, f, _ := newHubManager(t, true)
	var opened string
	m.host.OpenURL = func(u string) { opened = u }
	f.mu.Lock()
	delete(f.connected, "github")
	f.mu.Unlock()
	_ = m.HubRefresh(context.Background())
	r := m.HubConnect("github")
	if r.Status != "waiting" || !strings.HasPrefix(opened, "https://github.com/") {
		t.Fatalf("start: %+v %s", r, opened)
	}
	f.mu.Lock()
	rt := f.returnTo
	f.connected["github"] = true // the provider came back to argus-connect
	f.mu.Unlock()
	if !strings.HasPrefix(rt, "http://127.0.0.1:") {
		t.Fatalf("return_to: %s", rt)
	}
	if v := m.HubView(); v.Apps[0].Status != "connecting" {
		t.Fatalf("pending: %s", v.Apps[0].Status)
	}
	u, _ := url.Parse(rt)
	q := u.Query()
	q.Set("app", "github")
	q.Set("status", "ok")
	u.RawQuery = q.Encode()
	res, err := http.Get(u.String())
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("loopback: %v %v", err, res)
	}
	res.Body.Close()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if v := m.HubView(); v.Apps[0].Status == "connected" {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("never connected: %+v", m.HubView().Apps[0])
}

func TestHubSignedOut(t *testing.T) {
	m := NewWith(t.TempDir(), &MemSecrets{}, Host{}, nil, nil)
	m.SetHub("http://127.0.0.1:1", func() string { return "" })
	if v := m.HubView(); v.SignedIn || len(v.Apps) != 0 {
		t.Fatalf("signed out view: %+v", v)
	}
	if m.AppTools() != nil || len(m.readyGroups()) != 0 {
		t.Fatal("signed out still has tools")
	}
	if r := m.HubConnect("github"); r.Status != "error" {
		t.Fatalf("connect signed out: %+v", r)
	}
}
