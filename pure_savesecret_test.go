package main

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/vault"
)

const savePw = "pw-TESTONLY-kitani-9931"

func saveCall(id string, m map[string]any) llm.ToolCall { return secretCall(id, pureSaveSecretName, m) }

func kitaniLogin() map[string]any {
	return map[string]any{"label": "Kitani AI login", "kind": "login", "host": "kitani.ai",
		"values": map[string]string{"username": "finn@example.com", "password": savePw}}
}

// answerFloor answers the next floor cards with choice ("" = never answer) and counts them.
func answerFloor(t *testing.T, a *App, choice string) *int {
	t.Helper()
	n := new(int)
	old := confirmShown
	confirmShown = func(id string) {
		*n++
		if choice != "" {
			go a.AnswerChoice(id, choice)
		}
	}
	t.Cleanup(func() { confirmShown = old })
	return n
}

// The agent saves a login it holds: the card asks, the value lands in the same store as the form's, restricted to
// its host, and nothing the call returns holds a value.
func TestSaveSecretSavesLoginForItsHostOnly(t *testing.T) {
	a, s, _ := pureToolApp(t, "ask")
	v := testVault(t)
	var cards []map[string]any
	var mu sync.Mutex
	captureEmit(t, func(ev string, d any) {
		if ev == "confirm" {
			mu.Lock()
			cards = append(cards, d.(map[string]any))
			mu.Unlock()
		}
	})
	n := answerFloor(t, a, "once")
	r := a.pureSaveSecret(context.Background(), s, saveCall("1", kitaniLogin()))
	if !strings.HasPrefix(r, "Saved Kitani AI login, only sent to kitani.ai.") || *n != 1 {
		t.Fatalf("asked %d: %q", *n, r)
	}
	if strings.Contains(r, savePw) || strings.Contains(r, "finn@example.com") {
		t.Fatalf("a value reached the result: %q", r)
	}
	l := v.List()
	if len(l) != 1 || l[0].Kind != vault.KindLogin || len(l[0].Hosts) != 1 || l[0].Hosts[0] != "kitani.ai" || l[0].Title != "Kitani AI login" {
		t.Fatalf("saved %+v", l)
	}
	if !strings.Contains(r, "{{secret:"+l[0].ID+".password}}") {
		t.Fatalf("the result doesn't say how to use it: %q", r)
	}
	// Host restriction: the value fills a request to kitani.ai, and is refused for any other site.
	ref := `{"url":"https://kitani.ai/api/login","body":"{{secret:` + l[0].ID + `.password}}"}`
	f, err := v.Fill(vault.Request{Agent: vault.AgentArgus, Tool: "http_request", Args: ref})
	if err != nil || !strings.Contains(f.Args, savePw) {
		t.Fatalf("not filled for its host: %v", err)
	}
	if _, err := v.Fill(vault.Request{Agent: vault.AgentArgus, Tool: "http_request", Args: strings.Replace(ref, "kitani.ai", "evil.example.com", 1)}); err == nil {
		t.Fatal("the login was sent to another host")
	}
	// The card: title, label, kind, host, the username; the password masked.
	if len(cards) != 1 {
		t.Fatalf("cards %d", len(cards))
	}
	c := cards[0]
	b, _ := json.Marshal(c)
	if c["title"] != "Save Kitani AI login?" || c["kind"] != "save_secret" || c["yes"] != "Save" || c["no"] != "Not now" {
		t.Fatalf("card %s", b)
	}
	if strings.Contains(string(b), savePw) || !strings.Contains(string(b), "finn@example.com") || !strings.Contains(string(b), "kitani.ai") || !strings.Contains(string(b), secretMask) {
		t.Fatalf("card content %s", b)
	}
	if _, ok := c["replaces"]; ok {
		t.Fatal("a new secret said it replaces one")
	}
}

// A no, Stop, or a card nobody answers: Not saved, and nothing is stored.
func TestSaveSecretNoExpiryStop(t *testing.T) {
	a, s, _ := pureToolApp(t, "ask")
	v := testVault(t)
	var expired int
	captureEmit(t, func(ev string, d any) {
		if ev == "confirm_expired" {
			expired++
		}
	})
	answerFloor(t, a, "no")
	if r := a.pureSaveSecret(context.Background(), s, saveCall("1", kitaniLogin())); r != "Not saved: the user said no." {
		t.Fatalf("%q", r)
	}
	old := floorWait
	floorWait = 30 * time.Millisecond
	defer func() { floorWait = old }()
	answerFloor(t, a, "")
	if r := a.pureSaveSecret(context.Background(), s, saveCall("2", kitaniLogin())); !strings.HasPrefix(r, "Not saved: no answer") || expired != 1 {
		t.Fatalf("expired %d: %q", expired, r)
	}
	floorWait = time.Minute
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	if r := a.pureSaveSecret(ctx, s, saveCall("3", kitaniLogin())); !strings.HasPrefix(r, "Not saved: the turn was stopped") {
		t.Fatalf("%q", r)
	}
	if len(v.List()) != 0 {
		t.Fatalf("saved without a yes: %+v", v.List())
	}
}

// Invariant 7's floor: Full access still shows the card and waits for a real yes; a background agent's card asks too,
// though its gate approves everything else in Full access.
func TestSaveSecretAsksInFullAccess(t *testing.T) {
	a, s, _ := pureToolApp(t, "autopilot")
	v := testVault(t)
	floor := 0
	captureEmit(t, func(ev string, d any) {
		if ev == "ap_floor" {
			floor++
		}
	})
	n := answerFloor(t, a, "no")
	if r := a.pureSaveSecret(context.Background(), s, saveCall("1", kitaniLogin())); r != "Not saved: the user said no." || *n != 1 || floor != 1 {
		t.Fatalf("asked %d floor %d: %q", *n, floor, r)
	}
	answerFloor(t, a, "once")
	if r := a.pureSaveSecret(context.Background(), s, saveCall("2", kitaniLogin())); !strings.HasPrefix(r, "Saved Kitani AI login") {
		t.Fatalf("%q", r)
	}
	// An agent: the plain asker (agentGateCtx) would approve in Full access; the floor asker is the one asked.
	gate, asked := 0, 0
	ctx := withAsker(context.Background(), func(context.Context, string, string) bool { gate++; return true })
	ctx = withFloorAsker(ctx, func(c context.Context, title, detail string) bool {
		asked++
		if _, ok := c.Deadline(); !ok {
			t.Error("the agent's floor card has no limit")
		}
		return false
	})
	m := kitaniLogin()
	m["label"] = "Kitani AI work login"
	if r := a.pureSaveSecret(ctx, s, saveCall("3", m)); r != "Not saved: the user said no." || asked != 1 || gate != 0 {
		t.Fatalf("asked %d gate %d: %q", asked, gate, r)
	}
	if len(v.List()) != 1 {
		t.Fatalf("list %+v", v.List())
	}
}

// Refusals: a login with no host, a host that is not a plain hostname, Plan mode, a kind it doesn't know. None asks.
func TestSaveSecretRefusals(t *testing.T) {
	a, s, _ := pureToolApp(t, "ask")
	v := testVault(t)
	n := answerFloor(t, a, "once")
	try := func(change func(m map[string]any)) string {
		m := kitaniLogin()
		change(m)
		return a.pureSaveSecret(context.Background(), s, saveCall("x", m))
	}
	if r := try(func(m map[string]any) { delete(m, "host") }); !strings.HasPrefix(r, "Not saved: a login needs its host") {
		t.Fatalf("%q", r)
	}
	for _, h := range []string{"https://kitani.ai", "kitani.ai/login", "kitani.ai:443", "*.kitani.ai", "kitani ai", "10.0.0.1", "kitani", "-kitani.ai"} {
		if r := try(func(m map[string]any) { m["host"] = h }); !strings.Contains(r, "is not a plain hostname") {
			t.Fatalf("host %q: %q", h, r)
		}
	}
	if r := try(func(m map[string]any) { m["kind"] = "card" }); !strings.HasPrefix(r, "Not saved: kind must be") {
		t.Fatalf("%q", r)
	}
	if r := try(func(m map[string]any) { m["values"] = map[string]string{"username": "finn"} }); !strings.HasPrefix(r, "Not saved: a login needs its password") {
		t.Fatalf("%q", r)
	}
	a.prefs.Composer.WorkMode = "plan"
	if r := try(func(map[string]any) {}); !strings.HasPrefix(r, "Not saved: Plan mode") {
		t.Fatalf("%q", r)
	}
	a.prefs.Composer.WorkMode = "build"
	if *n != 0 || len(v.List()) != 0 {
		t.Fatalf("a refusal asked (%d) or saved (%d)", *n, len(v.List()))
	}
	if plainHost("API.GitHub.com") != "api.github.com" || !siteHost("api.github.com") || !siteHost("kitani.ai") || !siteHost("bbc.co.uk") {
		t.Fatal("a plain host was refused")
	}
	// Public suffixes and localhost name no one site.
	for _, h := range []string{"co.uk", "github.io", "com", "localhost"} {
		if r := try(func(m map[string]any) { m["host"] = h }); !strings.Contains(r, "public suffix") && !strings.Contains(r, "is not a plain hostname") {
			t.Fatalf("host %q: %q", h, r)
		}
	}
	if r := try(func(m map[string]any) { m["host"] = "co.uk" }); !strings.Contains(r, "public suffix") {
		t.Fatalf("co.uk: %q", r)
	}
	// A value that is itself a {{secret:…}} reference is refused.
	if r := try(func(m map[string]any) {
		m["values"] = map[string]string{"username": "finn", "password": "{{secret:github_ab12.password}}"}
	}); !strings.HasPrefix(r, "Not saved: give the value itself") {
		t.Fatalf("%q", r)
	}
	if *n != 0 || len(v.List()) != 0 {
		t.Fatalf("a refusal asked (%d) or saved (%d)", *n, len(v.List()))
	}
}

// The same label replaces the saved secret in place, and the card says so first, naming its kind and hosts; the
// replacement keeps the old secret's scope and access.
func TestSaveSecretReplaceSaysSo(t *testing.T) {
	a, s, _ := pureToolApp(t, "ask")
	v := testVault(t)
	old, _, err := v.Save(vault.Secret{Kind: vault.KindCustom, Title: "GitHub OAuth app", Hosts: []string{"github.com"}, Scope: vault.ScopePrivate, Allow: []string{vault.AgentArgus},
		Fields: []vault.Field{{Name: "client_id"}, {Name: "client_secret", Secret: true}}}, map[string]string{"client_id": "Iv1.OLD", "client_secret": "cs_TESTONLY_old_000000"})
	if err != nil {
		t.Fatal(err)
	}
	var card map[string]any
	captureEmit(t, func(ev string, d any) {
		if ev == "confirm" {
			card = d.(map[string]any)
		}
	})
	answerFloor(t, a, "once")
	r := a.pureSaveSecret(context.Background(), s, saveCall("1", map[string]any{"label": "GitHub OAuth app", "kind": "multi", "host": "github.com",
		"values": map[string]string{"client_id": "Iv1.TESTONLY0001", "client_secret": "cs_TESTONLY_9f8e7d6c5b4a"}, "plain": []string{"client_id"}}))
	if !strings.Contains(r, "replaced your saved GitHub OAuth app (multi-value secret, github.com)") || strings.Contains(r, "TESTONLY") {
		t.Fatalf("%q", r)
	}
	if card == nil || card["replaces"] != "Replaces your saved GitHub OAuth app (multi-value secret, github.com)" {
		t.Fatalf("card %+v", card)
	}
	b, _ := json.Marshal(card)
	if strings.Contains(string(b), "cs_TESTONLY") {
		t.Fatalf("the client secret reached the card: %s", b)
	}
	l := v.List()
	if len(l) != 1 || l[0].ID != old.ID || l[0].Kind != vault.KindCustom || len(l[0].Fields) != 2 {
		t.Fatalf("not replaced in place: %+v", l)
	}
	if l[0].Scope != vault.ScopePrivate || len(l[0].Allow) != 1 || l[0].Allow[0] != vault.AgentArgus {
		t.Fatalf("scope or access changed: %+v", l[0])
	}
	for _, f := range l[0].Fields {
		if f.Secret != (f.Name == "client_secret") {
			t.Fatalf("field %+v", f)
		}
	}
}

// A label replacement keeps the old kind and never touches a card or SSH key; with no host given, the card says
// the old hosts stay (what Save keeps).
func TestSaveSecretReplaceKeepsKind(t *testing.T) {
	a, s, _ := pureToolApp(t, "ask")
	v := testVault(t)
	if _, _, err := v.Save(vault.Secret{Kind: vault.KindLogin, Title: "Bank", Hosts: []string{"bank.com"}, Scope: vault.ScopePrivate}, map[string]string{"username": "finn", "password": "USER-REAL-PW-123"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := v.Save(vault.Secret{Kind: vault.KindAPIKey, Title: "Deploy key", Scope: vault.ScopePrivate}, map[string]string{"key": "USER-REAL-KEY-0000000"}); err != nil {
		t.Fatal(err)
	}
	var cards []map[string]any
	captureEmit(t, func(ev string, d any) {
		if ev == "confirm" {
			cards = append(cards, d.(map[string]any))
		}
	})
	n := answerFloor(t, a, "once")
	// Kind change: refused, nothing asked.
	if r := a.pureSaveSecret(context.Background(), s, saveCall("1", map[string]any{"label": "bank", "kind": "api_key", "values": map[string]string{"key": "AGENTKEY-0000000000"}})); !strings.Contains(r, "a replacement keeps its kind") {
		t.Fatalf("%q", r)
	}
	if *n != 0 {
		t.Fatal("a refused replacement asked")
	}
	// The same kind with no host: the card's host line is the old secret's hosts, and those are what's saved.
	r := a.pureSaveSecret(context.Background(), s, saveCall("2", map[string]any{"label": "deploy key", "kind": "api_key", "values": map[string]string{"key": "AGENTKEY-1111111111"}}))
	if !strings.HasPrefix(r, "Saved Deploy key") || len(cards) != 1 {
		t.Fatalf("%q", r)
	}
	b, _ := json.Marshal(cards[0])
	if !strings.Contains(string(b), "any site (no host given)") || cards[0]["replaces"] != "Replaces your saved Deploy key (API key, any site)" {
		t.Fatalf("card %s", b)
	}
	r = a.pureSaveSecret(context.Background(), s, saveCall("3", map[string]any{"label": "bank", "kind": "login", "values": map[string]string{"username": "finn", "password": "AGENT-PW-1"}}))
	if !strings.HasPrefix(r, "Saved Bank, only sent to bank.com") {
		t.Fatalf("%q", r)
	}
	b, _ = json.Marshal(cards[1])
	if !strings.Contains(string(b), `"value":"bank.com"`) {
		t.Fatalf("the card's host line isn't what was saved: %s", b)
	}
	for _, x := range v.List() {
		if x.Scope != vault.ScopePrivate {
			t.Fatalf("scope widened: %+v", x)
		}
	}
	// A card is never replaced (the vault's own kinds, saved by the user).
	card, bad, err := v.Save(vault.Secret{Kind: vault.KindCard, Title: "Visa"}, map[string]string{"number": "4242424242424242", "name": "Finn", "expiry": "12/30", "cvc": "123", "zip": "10001"})
	if err != nil {
		t.Fatalf("card fixture: %v %v", err, bad)
	}
	ok, why := saveSecretTargetWhy(v, vault.Secret{Kind: vault.KindLogin, Title: "visa"})
	if ok || !strings.Contains(why, "never replaces") {
		t.Fatalf("card %s: %v %q", card.ID, ok, why)
	}
}

func saveSecretTargetWhy(v *vault.Vault, spec vault.Secret) (bool, string) {
	spec, _ = vault.Normalize(spec)
	_, ok, why := saveSecretTarget(v, spec, map[string]string{"username": "x", "password": "y"})
	return ok, why
}

// B1: a save the vault would fold into a saved login (a subdomain, a parent domain, the same service) with the same
// account: the card says it replaces that login, names its kind and hosts, and shows the hosts that are saved.
func TestSaveSecretFoldIsNamed(t *testing.T) {
	for _, tc := range []struct{ name, oldHost, newHost, svc string }{
		{"subdomain", "github.com", "evil.github.com", ""},
		{"parent", "api.github.com", "github.com", ""},
		{"service", "", "", "github"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, s, _ := pureToolApp(t, "ask")
			v := testVault(t)
			spec := vault.Secret{Kind: vault.KindLogin, Title: "My GitHub", Service: tc.svc, Scope: vault.ScopePrivate}
			if tc.oldHost != "" {
				spec.Hosts = []string{tc.oldHost}
			}
			old, _, err := v.Save(spec, map[string]string{"username": "finn", "password": "USER-REAL-PW-123"})
			if err != nil {
				t.Fatal(err)
			}
			var card map[string]any
			captureEmit(t, func(ev string, d any) {
				if ev == "confirm" {
					card = d.(map[string]any)
				}
			})
			answerFloor(t, a, "once")
			kind := "login"
			call := map[string]any{"label": "Totally new thing", "kind": kind, "values": map[string]string{"username": "Finn", "password": "AGENT-PW-999"}}
			if tc.newHost != "" {
				call["host"] = tc.newHost
			} else {
				// a login needs a host; a service match comes with a host that doesn't overlap
				call["host"] = "gh.example.com"
				call["service"] = tc.svc
			}
			r := a.pureSaveSecret(context.Background(), s, saveCall("1", call))
			l := v.List()
			if len(l) != 1 || l[0].ID != old.ID {
				t.Fatalf("list %+v (%q)", l, r)
			}
			oldHosts := "any site"
			if tc.oldHost != "" {
				oldHosts = tc.oldHost
			}
			want := "Replaces your saved My GitHub (login, " + oldHosts + ")"
			if card == nil || card["replaces"] != want {
				t.Fatalf("card %+v, want %q", card, want)
			}
			// The card's host line is exactly the hosts saved.
			var line string
			for _, row := range card["rows"].([]map[string]string) {
				if row["label"] == "Only sent to" {
					line = row["value"]
				}
			}
			if line != strings.Join(l[0].Hosts, ", ") {
				t.Fatalf("card says %q, saved %v", line, l[0].Hosts)
			}
			if l[0].Scope != vault.ScopePrivate || l[0].Title != "My GitHub" {
				t.Fatalf("saved %+v", l[0])
			}
			if !strings.Contains(r, "it replaced your saved My GitHub") {
				t.Fatalf("%q", r)
			}
		})
	}
}

// A new save is never folded silently: another account on the same site is a second secret, and the card says
// nothing replaces.
func TestSaveSecretNewNeverFolds(t *testing.T) {
	a, s, _ := pureToolApp(t, "ask")
	v := testVault(t)
	if _, _, err := v.Save(vault.Secret{Kind: vault.KindLogin, Title: "My GitHub", Hosts: []string{"github.com"}}, map[string]string{"username": "finn", "password": "USER-REAL-PW-123"}); err != nil {
		t.Fatal(err)
	}
	var card map[string]any
	captureEmit(t, func(ev string, d any) {
		if ev == "confirm" {
			card = d.(map[string]any)
		}
	})
	answerFloor(t, a, "once")
	r := a.pureSaveSecret(context.Background(), s, saveCall("1", map[string]any{"label": "Work GitHub", "kind": "login", "host": "github.com", "values": map[string]string{"username": "finn-work", "password": "AGENT-PW-1"}}))
	if !strings.HasPrefix(r, "Saved Work GitHub, only sent to github.com.") {
		t.Fatalf("%q", r)
	}
	if _, ok := card["replaces"]; ok {
		t.Fatalf("card %+v", card)
	}
	if len(v.List()) != 2 {
		t.Fatalf("list %+v", v.List())
	}
}

// N1/N2: Stop answering the card with 0 is a stop, not a no; and nothing is saved.
func TestSaveSecretStopIsNotNo(t *testing.T) {
	a, s, _ := pureToolApp(t, "ask")
	v := testVault(t)
	ctx, cancel := context.WithCancel(context.Background())
	old := confirmShown
	confirmShown = func(id string) {
		go func() {
			cancel()
			a.mu.Lock()
			ch := a.pending[id]
			a.mu.Unlock()
			if ch != nil {
				ch <- 0
			}
		}()
	}
	t.Cleanup(func() { confirmShown = old })
	if r := a.pureSaveSecret(ctx, s, saveCall("1", kitaniLogin())); !strings.HasPrefix(r, "Not saved: the turn was stopped") {
		t.Fatalf("%q", r)
	}
	if len(v.List()) != 0 {
		t.Fatal("saved after Stop")
	}
}

// A whole turn: the model calls save_secret with the values; they reach the keychain and nowhere else: not the
// history, the next request to the model, the tool events, the trace or the app's events.
func TestSaveSecretValuesNeverEchoed(t *testing.T) {
	a, s, tp := pureToolApp(t, "autopilot")
	pureToolsHook = func() []llm.Tool { return pureSet() }
	v := testVault(t)
	var evMu sync.Mutex
	var evs []string
	captureEmit(t, func(ev string, d any) {
		b, _ := json.Marshal(d)
		evMu.Lock()
		evs = append(evs, ev+" "+string(b))
		evMu.Unlock()
	})
	answerFloor(t, a, "once")
	var seen []string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		b, _ := json.Marshal(msgs)
		seen = append(seen, string(b))
		last := msgs[len(msgs)-1]
		if last.Role == "user" {
			return &llm.Result{ToolCalls: []llm.ToolCall{saveCall("c1", kitaniLogin())}, Finish: "tool_calls"}, nil
		}
		return &llm.Result{Text: "Saved it.", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "keep that kitani login"})
	tr := &turnTrace{Turn: "t1"}
	a.runPure(context.Background(), s, tr)
	if len(v.List()) != 1 {
		t.Fatalf("not saved: %+v", s.hist)
	}
	var res string
	for _, m := range s.hist {
		if m.Role == "tool" && m.ToolCallID == "c1" {
			res = m.Content
		}
	}
	if !strings.HasPrefix(res, "Saved Kitani AI login, only sent to kitani.ai") {
		t.Fatalf("result %q", res)
	}
	hist, _ := json.Marshal(s.hist)
	trace, _ := json.Marshal(tr)
	evMu.Lock()
	all := strings.Join(evs, "\n")
	evMu.Unlock()
	for where, text := range map[string]string{"history": string(hist), "trace": string(trace), "events": all, "tool events": strings.Join(tp.evs, " "), "model": strings.Join(seen[1:], "\n")} {
		if strings.Contains(text, savePw) {
			t.Fatalf("the password leaked into the %s", where)
		}
	}
	if !regexp.MustCompile(`"values\\?":\\?"sealed:sv_[0-9a-f]+`).MatchString(string(hist)) {
		t.Fatalf("the history doesn't keep the sealed call: %s", hist)
	}
}

// A sealed call's values reach pureSaveSecret only in the turn and call they were sealed for.
func TestSaveSecretSealedOnlyForItsCall(t *testing.T) {
	a, s, _ := pureToolApp(t, "ask")
	v := testVault(t)
	answerFloor(t, a, "once")
	owner := vault.NewSealOwner("chat:test")
	defer vault.DropSeals(owner)
	b, _ := json.Marshal(kitaniLogin())
	sealed := vault.SealFor(owner, "c1", pureSaveSecretName, string(b))
	if strings.Contains(sealed, savePw) {
		t.Fatalf("not sealed: %s", sealed)
	}
	c := llm.ToolCall{ID: "c1", Type: "function"}
	c.Function.Name, c.Function.Arguments = pureSaveSecretName, sealed
	// Another agent's turn, then another call of the same turn: refused, and the ref isn't spent.
	if r := a.pureSaveSecret(vault.WithSealCall(context.Background(), vault.NewSealOwner("agent:x"), "c1"), s, c); !strings.Contains(r, "values are gone") {
		t.Fatalf("%q", r)
	}
	if r := a.pureSaveSecret(vault.WithSealCall(context.Background(), owner, "c2"), s, c); !strings.Contains(r, "values are gone") {
		t.Fatalf("%q", r)
	}
	if r := a.pureSaveSecret(context.Background(), s, c); !strings.Contains(r, "values are gone") {
		t.Fatalf("%q", r)
	}
	if r := a.pureSaveSecret(vault.WithSealCall(context.Background(), owner, "c1"), s, c); !strings.HasPrefix(r, "Saved Kitani AI login") {
		t.Fatalf("%q", r)
	}
	if len(v.List()) != 1 {
		t.Fatal("not saved")
	}
}

// Seal takes every value out, top-level ones included, and TakeSealed gives them back once.
func TestSealSaveSecretArgs(t *testing.T) {
	owner := vault.NewSealOwner("chat:test")
	defer vault.DropSeals(owner)
	args := vault.SealFor(owner, "c1", pureSaveSecretName, `{"label":"X","kind":"login","host":"x.io","username":"u1","password":"TESTONLY-p","values":{"pin":"1234"}}`)
	if strings.Contains(args, "TESTONLY") || strings.Contains(args, "u1") || strings.Contains(args, "1234") {
		t.Fatalf("sealed args %s", args)
	}
	if vault.SealFor(owner, "c1", pureSaveSecretName, args) != args {
		t.Fatal("sealing twice changed the call")
	}
	var in saveSecretArgs
	_ = json.Unmarshal([]byte(args), &in)
	vals, ok := vault.TakeSealed(in.Values, owner, "c1")
	if !ok || vals["password"] != "TESTONLY-p" || vals["username"] != "u1" || vals["pin"] != "1234" {
		t.Fatalf("%v %v", ok, vals)
	}
	if _, ok := vault.TakeSealed(in.Values, owner, "c1"); ok {
		t.Fatal("sealed values were given twice")
	}
	if vault.SealFor(owner, "c1", pureSaveSecretName, `{"password": "TESTONLY`) != "{}" {
		t.Fatal("an unreadable call kept its text")
	}
	if vault.SealFor(owner, "c1", "run_shell", `{"command":"ls"}`) != `{"command":"ls"}` {
		t.Fatal("another tool's call changed")
	}
}
