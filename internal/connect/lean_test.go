package connect

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// leanRig is a manager with one built-in connector ("github", the same id as the gateway's GitHub app, and a tool
// named like one of that app's tools) and the fake gateway from hub_test.go: the case where names collide.
type leanRig struct {
	m       *Manager
	hub     *fakeHub
	mu      sync.Mutex
	events  []string
	asks    []string
	answer  bool
	ran     []string
	connect func() // sign the built-in connector in
}

func newLeanRig(t *testing.T, withHub bool) *leanRig {
	r := &leanRig{}
	conn := &Connector{ID: "github", Name: "GitHub", Auth: AuthToken, Groups: []string{"github"}}
	run := func(n string) func(c *call) (string, error) {
		return func(c *call) (string, error) {
			r.mu.Lock()
			r.ran = append(r.ran, n+" token="+c.token+" q="+c.a.s("q"))
			r.mu.Unlock()
			return n + " ran with " + c.a.s("q"), nil
		}
	}
	tools := []*Tool{
		{Name: "github_list_repos", Desc: "List your repositories.", Connector: "github", Group: "github", Risk: Read, Run: run("github_list_repos"),
			Props: map[string]any{"q": str("filter")}},
		{Name: "github_comment", Desc: "Comment on an issue.", Connector: "github", Group: "github", Risk: Write, Run: run("github_comment"),
			Props: map[string]any{"q": str("text")}, Required: []string{"q"}},
	}
	host := Host{
		Emit: func(ev string, d any) {
			r.mu.Lock()
			defer r.mu.Unlock()
			if mm, ok := d.(map[string]string); ok {
				ev += ":" + mm["id"] + ":" + mm["action"]
			}
			r.events = append(r.events, ev)
		},
		Confirm: func(title, detail string, _ bool) (bool, bool) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.asks = append(r.asks, title)
			return r.answer, false
		},
	}
	r.m = NewWith(t.TempDir(), &MemSecrets{}, host, []*Connector{conn}, tools)
	r.m.Port = 0
	t.Cleanup(r.m.Close)
	if withHub {
		r.hub = &fakeHub{connected: map[string]bool{"github": true}, enabled: map[string]bool{"github": true, "wikipedia": true}}
		srv := httptest.NewServer(r.hub.handler(t))
		t.Cleanup(srv.Close)
		r.m.SetHub(srv.URL, func() string { return "bz_test" })
		if err := r.m.HubRefresh(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	r.connect = func() {
		if err := r.m.store.SetToken("github", &Token{AccessToken: "ghp_real"}); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func (r *leanRig) run(name, raw string) string {
	return r.m.RunAppTool(context.Background(), name, raw)
}

func (r *leanRig) has(ev string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.events {
		if e == ev {
			return true
		}
	}
	return false
}

func names(m *Manager) string {
	var n []string
	for _, t := range m.AppTools() {
		n = append(n, t.Function.Name)
	}
	return strings.Join(n, ",")
}

// Nothing connected: the only tool is app_connect, and it shows the real Connect card.
func TestLeanNothingConnected(t *testing.T) {
	r := newLeanRig(t, false)
	if got := names(r.m); got != AppConnectName {
		t.Fatalf("tools with nothing connected: %q", got)
	}
	if out := r.run(AppRunName, `{"name":"github_list_repos"}`); !strings.Contains(out, "no app tool") || len(r.ran) != 0 {
		t.Fatalf("a tool of an account that isn't connected must not run: %q %v", out, r.ran)
	}
	if out := r.run(AppToolsName, `{}`); !strings.Contains(out, "Nothing is connected") {
		t.Fatalf("list: %q", out)
	}
	out := r.run(AppConnectName, `{"app":"github","reason":"to list your repos"}`)
	if !strings.Contains(out, "showed the user a card to connect GitHub") || !r.has("connector_suggest:github:connect") {
		t.Fatalf("connect card: %q %v", out, r.events)
	}
	if out := r.run(AppConnectName, `{"app":"myspace"}`); !strings.HasPrefix(out, "Not run: there is no account or app called myspace") || !strings.Contains(out, "github") {
		t.Fatalf("unknown app: %q", out)
	}
	if out := r.run(AppConnectName, `{}`); !strings.HasPrefix(out, "Not run") {
		t.Fatalf("no app: %q", out)
	}
	if names := r.m.ReadyNames(); len(names) != 0 {
		t.Fatalf("ready names with nothing connected: %v", names)
	}
}

// Connected: listed with the account and what asks; reading runs with the stored token; a write asks and a no
// runs nothing.
func TestLeanBuiltinConnected(t *testing.T) {
	r := newLeanRig(t, false)
	r.connect()
	if got := names(r.m); got != AppToolsName+","+AppRunName {
		t.Fatalf("tools once connected (nothing left to connect): %q", got)
	}
	list := r.run(AppToolsName, `{"app":"github"}`)
	if !strings.Contains(list, "GitHub:\n") || !strings.Contains(list, "- github_list_repos (reads)") || !strings.Contains(list, "- github_comment (changes things, asks the user first)") || !strings.Contains(list, `"q"`) {
		t.Fatalf("list: %s", list)
	}
	if q := r.run(AppToolsName, `{"query":"comment"}`); !strings.Contains(q, "github_comment") || strings.Contains(q, "github_list_repos") {
		t.Fatalf("query: %s", q)
	}
	out := r.run(AppRunName, `{"name":"github_list_repos","arguments":{"q":"argus"}}`)
	if out != "github_list_repos ran with argus" || len(r.asks) != 0 || r.ran[0] != "github_list_repos token=ghp_real q=argus" {
		t.Fatalf("read: %q asks=%v ran=%v", out, r.asks, r.ran)
	}
	r.answer = false
	out = r.run(AppRunName, `{"name":"github_comment","arguments":{"q":"hello"}}`)
	if !strings.Contains(out, "declined") || len(r.asks) != 1 || len(r.ran) != 1 {
		t.Fatalf("declined write ran: %q asks=%v ran=%v", out, r.asks, r.ran)
	}
	r.answer = true
	out = r.run(AppRunName, `{"name":"github_comment","q":"beside"}`) // arguments written beside name
	if out != "github_comment ran with beside" || len(r.asks) != 2 {
		t.Fatalf("approved write: %q asks=%v", out, r.asks)
	}
	if out := r.run(AppRunName, `{"name":"github_comment","arguments":"{not json"}`); !strings.HasPrefix(out, "Not run") || len(r.ran) != 2 {
		t.Fatalf("bad arguments ran: %q %v", out, r.ran)
	}
	if out := r.run(AppRunName, `{"name":"github_comment","arguments":[1]}`); !strings.HasPrefix(out, "Not run") || len(r.ran) != 2 {
		t.Fatalf("array arguments ran: %q %v", out, r.ran)
	}
	if out := r.run(AppRunName, `{"name":""}`); !strings.HasPrefix(out, "Not run") {
		t.Fatalf("no name: %q", out)
	}
	if out := r.run(AppRunName, `not json`); !strings.HasPrefix(out, "Not run") {
		t.Fatalf("bad json: %q", out)
	}
	if out := r.run(AppConnectName, `{"app":"github","reason":"x"}`); !strings.Contains(out, "already connected") || r.has("connector_suggest:github:connect") {
		t.Fatalf("connect what's connected: %q %v", out, r.events)
	}
	if n := r.m.ReadyNames(); len(n) != 1 || n[0] != "GitHub" {
		t.Fatalf("ready names: %v", n)
	}
}

// Turned off, a tool turned off, and an expired sign-in each take the tool away or show the right card.
func TestLeanOffAndExpired(t *testing.T) {
	r := newLeanRig(t, false)
	r.connect()
	if err := r.m.SetToolMode("github", "github_comment", "off"); err != nil {
		t.Fatal(err)
	}
	if list := r.run(AppToolsName, `{}`); strings.Contains(list, "github_comment") {
		t.Fatalf("a tool turned off is listed: %s", list)
	}
	if out := r.run(AppRunName, `{"name":"github_comment","arguments":{"q":"x"}}`); !strings.Contains(out, "no app tool") || len(r.ran) != 0 {
		t.Fatalf("a tool turned off ran: %q %v", out, r.ran)
	}
	if err := r.m.SetEnabled("github", false); err != nil {
		t.Fatal(err)
	}
	if got := names(r.m); got != AppConnectName {
		t.Fatalf("turned off: %q", got)
	}
	if out := r.run(AppConnectName, `{"app":"github","reason":"x"}`); !strings.Contains(out, "card to enable GitHub") || !r.has("connector_suggest:github:enable") {
		t.Fatalf("enable card: %q %v", out, r.events)
	}
	if err := r.m.SetEnabled("github", true); err != nil {
		t.Fatal(err)
	}
	r.m.markExpired("github")
	// Expired still lists (so a call shows Reconnect) and is offered by app_connect.
	if got := names(r.m); got != AppToolsName+","+AppRunName+","+AppConnectName {
		t.Fatalf("expired: %q", got)
	}
	if out := r.run(AppRunName, `{"name":"github_list_repos"}`); !strings.Contains(out, "expired") || len(r.ran) != 0 || !r.hasPrefix("connector_reauth:github") {
		t.Fatalf("expired ran: %q %v %v", out, r.ran, r.events)
	}
	if out := r.run(AppConnectName, `{"app":"github"}`); !strings.Contains(out, "expired") {
		t.Fatalf("connect expired: %q", out)
	}
}

// The built-in connector and the gateway app share the id github and a tool name: neither shadows the other.
func TestLeanCollisionWithGateway(t *testing.T) {
	r := newLeanRig(t, true)
	r.connect()
	list := r.run(AppToolsName, `{"app":"github"}`)
	if !strings.Contains(list, "- github_list_repos (reads)") || !strings.Contains(list, "- app_github_list_repos (") {
		t.Fatalf("both tools listed under their own names: %s", list)
	}
	out := r.run(AppRunName, `{"name":"github_list_repos","arguments":{"q":"x"}}`)
	if out != "github_list_repos ran with x" || len(r.hub.executed) != 0 {
		t.Fatalf("the plain name is the built-in's: %q %v", out, r.hub.executed)
	}
	out = r.run(AppRunName, `{"name":"app_github_list_repos","arguments":{}}`)
	if !strings.Contains(out, "argus-desktop") || len(r.hub.executed) != 1 || r.hub.executed[0] != "github_list_repos" || len(r.ran) != 1 {
		t.Fatalf("app_ is the gateway's: %q %v %v", out, r.hub.executed, r.ran)
	}
	// A gateway tool with no clash keeps its plain name, and an app that needs no account isn't named as connected.
	if out := r.run(AppRunName, `{"name":"wikipedia_search","q":"Kitwe"}`); !strings.Contains(out, "argus-desktop") || r.hub.executed[1] != "wikipedia_search" {
		t.Fatalf("plain gateway name: %q %v", out, r.hub.executed)
	}
	if n := strings.Join(r.m.ReadyNames(), ","); n != "GitHub" {
		t.Fatalf("ready names: %s", n)
	}
	// tavily needs a key and has none: app_connect is sent, with a fixed schema (no list of ids that would change
	// every time something is connected), and offers it under its own id.
	var schema string
	for _, tl := range r.m.AppTools() {
		if tl.Function.Name == AppConnectName {
			b, _ := json.Marshal(tl)
			schema = string(b)
		}
	}
	if schema == "" || strings.Contains(schema, "enum") || strings.Contains(schema, "tavily") || len(schema) > 600 {
		t.Fatalf("app_connect schema: %d bytes %s", len(schema), schema)
	}
	if out := r.run(AppConnectName, `{"app":"nope"}`); !strings.Contains(out, "One of: tavily.") {
		t.Fatalf("a wrong id gets the list: %q", out)
	}
	if out := r.run(AppConnectName, `{"app":"tavily","reason":"search"}`); !strings.Contains(out, "card to connect Tavily") || !r.hasPrefix("hub_suggest") {
		t.Fatalf("gateway connect card: %q %v", out, r.events)
	}
}

func (r *leanRig) hasPrefix(p string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.events {
		if strings.HasPrefix(e, p) {
			return true
		}
	}
	return false
}

// A group name works where the connector id does: "gmail" connects Google.
func TestLeanConnectByGroup(t *testing.T) {
	r := newLeanRig(t, false)
	r.m.conns[0].Groups = []string{"github", "gists"}
	if out := r.run(AppConnectName, `{"app":"gists","reason":"x"}`); !strings.Contains(out, "card to connect GitHub") {
		t.Fatalf("by group: %q", out)
	}
	r.connect()
	if out := r.run(AppToolsName, `{"app":"gists"}`); !strings.Contains(out, "No tool matched") {
		t.Fatalf("a group with no tools lists none: %q", out)
	}
	if out := r.run(AppToolsName, `{"app":"github"}`); !strings.Contains(out, "github_list_repos") {
		t.Fatalf("by id: %q", out)
	}
}

// Plan mode: a read runs, a write (built-in, gateway, under either name) is refused before anything runs or asks.
func TestLeanPlanMode(t *testing.T) {
	r := newLeanRig(t, false)
	r.connect()
	r.answer = true
	plan := WithPlan(context.Background())
	if out := r.m.RunAppTool(plan, AppRunName, `{"name":"github_list_repos","arguments":{"q":"x"}}`); !strings.Contains(out, "ran with x") {
		t.Fatalf("plan read: %q", out)
	}
	n := len(r.ran)
	out := r.m.RunAppTool(plan, AppRunName, `{"name":"github_comment","arguments":{"q":"hi"}}`)
	if !strings.HasPrefix(out, "Not run: the chat is in Plan mode") || len(r.ran) != n || len(r.asks) != 0 {
		t.Fatalf("plan write: %q ran=%v asks=%v", out, r.ran, r.asks)
	}
	if InPlan(context.Background()) || !InPlan(plan) {
		t.Fatal("InPlan")
	}
	// Out of Plan mode the same write asks and runs.
	if out := r.run(AppRunName, `{"name":"github_comment","arguments":{"q":"hi"}}`); !strings.Contains(out, "ran with hi") || len(r.asks) != 1 {
		t.Fatalf("write outside plan: %q asks=%v", out, r.asks)
	}
}

// app_run's summary is the line the user's row shows, never an argument of the tool it runs: written beside name
// or beside arguments, the tool gets only its own arguments, and the schema offers it.
func TestLeanRunSummaryIsNotAnArgument(t *testing.T) {
	r := newLeanRig(t, false)
	r.connect()
	var schema string
	for _, tl := range r.m.AppTools() {
		if tl.Function.Name == AppRunName {
			b, _ := json.Marshal(tl.Function.Parameters)
			schema = string(b)
		}
	}
	if !strings.Contains(schema, `"summary"`) {
		t.Fatalf("app_run schema has no summary: %s", schema)
	}
	r.answer = true
	if out := r.run(AppRunName, `{"name":"github_list_repos","summary":"Checking your repos","q":"beside"}`); out != "github_list_repos ran with beside" {
		t.Fatalf("summary beside name: %q", out)
	}
	if out := r.run(AppRunName, `{"name":"github_list_repos","summary":"Checking your repos","arguments":{"q":"inside"}}`); out != "github_list_repos ran with inside" {
		t.Fatalf("summary beside arguments: %q", out)
	}
}

// An expired result says it can change, and once the user reconnects the very next call runs: an old "expired" in
// the chat is never the answer to a new request.
func TestLeanExpiredThenReconnectedRunsAgain(t *testing.T) {
	r := newLeanRig(t, false)
	r.connect()
	r.m.markExpired("github")
	out := r.run(AppRunName, `{"name":"github_list_repos"}`)
	if !strings.Contains(out, "expired (as of this call)") || !strings.Contains(out, "call it again before saying it's expired") || strings.Contains(out, "Don't retry until") {
		t.Fatalf("the expired note must say it can change and to call again later: %q", out)
	}
	r.connect()
	_ = r.m.store.Update("github", func(s *ConnState) { s.Connected, s.Expired = true, false })
	if out := r.run(AppRunName, `{"name":"github_list_repos","arguments":{"q":"argus"}}`); out != "github_list_repos ran with argus" {
		t.Fatalf("after reconnecting the call must run: %q", out)
	}
}

// Every note that says a card was shown also says the user can dismiss it, so the reply never points at a card that
// may be gone ("there's a Reconnect button on screen" after the user closed it; 2026-12-15 review, item 9).
func TestCardNotesNeverPointAtTheCard(t *testing.T) {
	r := newLeanRig(t, false)
	check := func(what, out string) {
		t.Helper()
		if !strings.Contains(out, CardNote) {
			t.Fatalf("%s: the note must say the card can be dismissed and not to point at it: %q", what, out)
		}
		if strings.Contains(strings.ToLower(out), "button") && !strings.Contains(out, "\"the button on screen\"") {
			t.Fatalf("%s: the note must not describe an on-screen button: %q", what, out)
		}
	}
	check("connect", r.run(AppConnectName, `{"app":"github","reason":"x"}`))
	r.connect()
	if err := r.m.SetEnabled("github", false); err != nil {
		t.Fatal(err)
	}
	check("enable", r.run(AppConnectName, `{"app":"github","reason":"x"}`))
	if err := r.m.SetEnabled("github", true); err != nil {
		t.Fatal(err)
	}
	r.m.markExpired("github")
	out := r.run(AppRunName, `{"name":"github_list_repos"}`)
	check("expired", out)
	if !strings.Contains(out, "expired (as of this call)") || !strings.Contains(out, "GitHub needs reconnecting") {
		t.Fatalf("the expired note keeps its timing and names the account: %q", out)
	}
}

// A common read is one call (2026-12-15 review, item 12: the mail fetch was app_tools then app_run, 11 s): app_run's
// description names the connected accounts' read tools with their arguments, and one runs with no app_tools first.
func TestLeanRunNamesReadToolsForOneCall(t *testing.T) {
	r := newLeanRig(t, false)
	r.connect()
	var desc string
	for _, tl := range r.m.AppTools() {
		if tl.Function.Name == AppRunName {
			desc = tl.Function.Description
		}
	}
	if !strings.Contains(desc, "run directly, with no app_tools call first: github_list_repos(q).") {
		t.Fatalf("app_run should name the read tool and its arguments: %q", desc)
	}
	if strings.Contains(desc, "github_comment") {
		t.Fatalf("a write tool is never offered to run blind: %q", desc)
	}
	if out := r.run(AppRunName, `{"name":"github_list_repos","arguments":{"q":"argus"}}`); !strings.Contains(out, "ran with argus") || len(r.ran) != 1 {
		t.Fatalf("one call, no app_tools first: %q %v", out, r.ran)
	}
	many := make([]leanTool, 15)
	for i := range many {
		many[i] = leanTool{name: fmt.Sprintf("t%d", i), reads: true}
	}
	if n := strings.Count(leanQuick(many), "("); n != leanQuickMax {
		t.Fatalf("capped at %d, got %d", leanQuickMax, n)
	}
}
