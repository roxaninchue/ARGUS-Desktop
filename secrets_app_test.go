package main

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/vault"
)

// A test-only token. It is not a real credential.
const fakeGitLab = "glpat-TESTONLY-secureform-0042"

type memKeys struct {
	mu sync.Mutex
	m  map[string]string
}

func (k *memKeys) Get(a string) string { k.mu.Lock(); defer k.mu.Unlock(); return k.m[a] }
func (k *memKeys) Set(a, v string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.m == nil {
		k.m = map[string]string{}
	}
	k.m[a] = v
	return "memory", nil
}
func (k *memKeys) Delete(a string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.m, a)
	return nil
}

// testVault puts a fresh vault (in-memory keychain) behind a.secrets() for one test.
func testVault(t *testing.T) *vault.Vault {
	t.Helper()
	v := vault.Open(t.TempDir(), &memKeys{})
	old := vaultHook
	vaultHook = func() *vault.Vault { return v }
	t.Cleanup(func() { vaultHook = old })
	return v
}

// captureEmit records app events (emit) and lets a test answer them.
func captureEmit(t *testing.T, on func(ev string, d any)) {
	t.Helper()
	old := emit
	emit = func(_ context.Context, ev string, data ...any) {
		if len(data) > 0 {
			on(ev, data[0])
		} else {
			on(ev, nil)
		}
	}
	t.Cleanup(func() { emit = old })
}

func secretCall(id, name string, m map[string]any) llm.ToolCall {
	var c llm.ToolCall
	c.ID, c.Type = id, "function"
	c.Function.Name = name
	b, _ := json.Marshal(m)
	c.Function.Arguments = string(b)
	return c
}

// The whole flow, as a live turn runs it: the model asks for a token, the user saves the card, the model uses the
// token in a command. The value reaches the command's process and nowhere else: not the model's messages, the
// chat history, the tool events, the trace, or the card's events.
func TestSecureFormEndToEnd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("posix shell")
	}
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
		if ev == "secret_form" {
			f := d.(vault.Form)
			if f.Title != "GitLab access token" || len(f.Fields) != 1 || f.Fields[0].Name != "key" || !f.Fields[0].Secret {
				t.Errorf("form %+v", f)
			}
			go func() {
				time.Sleep(20 * time.Millisecond)
				if r := a.SecretFormSubmit(f.ID, map[string]string{"key": ""}); r.OK || r.Fields["key"] == "" {
					t.Errorf("an empty save must come back to the card: %+v", r)
				}
				if r := a.SecretFormSubmit(f.ID, map[string]string{"key": fakeGitLab}); !r.OK {
					t.Errorf("save: %+v", r)
				}
			}()
		}
	})
	idRe := regexp.MustCompile(`as secret ([a-z0-9_]+)\.`)
	var seen []string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		b, _ := json.Marshal(msgs)
		seen = append(seen, string(b))
		last := msgs[len(msgs)-1]
		switch {
		case last.Role == "user":
			return &llm.Result{ToolCalls: []llm.ToolCall{secretCall("c1", "request_secret", map[string]any{"type": "api_key", "title": "GitLab access token", "purpose": "Your GitLab personal access token for work.", "service": "gitlab", "hosts": []string{"gitlab.com"}})}, Finish: "tool_calls"}, nil
		case last.Role == "tool" && last.ToolCallID == "c1":
			m := idRe.FindStringSubmatch(last.Content)
			if m == nil {
				t.Fatalf("no id in %q", last.Content)
			}
			cmd := fmt.Sprintf(`printf '%%s' "{{secret:%s.key}}" | wc -c; echo "token={{secret:%s.key}}"`, m[1], m[1])
			return &llm.Result{ToolCalls: []llm.ToolCall{secretCall("c2", "run_shell", map[string]any{"command": cmd})}, Finish: "tool_calls"}, nil
		}
		return &llm.Result{Text: "Your token works.", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "connect my gitlab"})
	tr := &turnTrace{Turn: "t1"}
	a.runPure(context.Background(), s, tr)

	list := v.List()
	if len(list) != 1 || list[0].Preview != "•••• 0042" || list[0].Service != "gitlab" {
		t.Fatalf("saved %+v", list)
	}
	var res1, res2 string
	for _, m := range s.hist {
		if m.Role == "tool" && m.ToolCallID == "c1" {
			res1 = m.Content
		}
		if m.Role == "tool" && m.ToolCallID == "c2" {
			res2 = m.Content
		}
	}
	if !strings.HasPrefix(res1, "Saved GitLab access token (api_key) as secret "+list[0].ID) || !strings.Contains(res1, "•••• 0042") {
		t.Fatalf("request_secret result: %q", res1)
	}
	if !strings.Contains(res2, "\n30\n") || !strings.Contains(res2, "token=[secret "+list[0].ID+".key]") {
		t.Fatalf("the command didn't get the value, or its output wasn't cleaned: %q", res2)
	}
	hist, _ := json.Marshal(s.hist)
	trace, _ := json.Marshal(tr)
	evMu.Lock()
	all := strings.Join(evs, "\n")
	evMu.Unlock()
	for where, text := range map[string]string{"history": string(hist), "trace": string(trace), "events": all, "tool events": strings.Join(tp.evs, " "), "model": strings.Join(seen, "\n")} {
		if strings.Contains(text, fakeGitLab) || strings.Contains(text, "TESTONLY") {
			t.Fatalf("the value leaked into the %s", where)
		}
	}
	// The history keeps the call as the model wrote it (the placeholder), never the filled command.
	if !strings.Contains(string(hist), "{{secret:"+list[0].ID+".key}}") {
		t.Fatal("history lost the placeholder")
	}
	if !strings.Contains(all, "secret_form_done") {
		t.Fatal("the card wasn't told it was saved")
	}
}

func TestRequestSecretCancelAndStop(t *testing.T) {
	a, s, _ := pureToolApp(t, "autopilot")
	testVault(t)
	captureEmit(t, func(ev string, d any) {
		if ev == "secret_form" {
			go func() { time.Sleep(10 * time.Millisecond); a.SecretFormCancel(d.(vault.Form).ID) }()
		}
	})
	c := secretCall("x", "request_secret", map[string]any{"type": "login", "title": "Shop login", "purpose": "Your shop account."})
	if r := a.pureSecretRun(context.Background(), s, c); r != "Not saved: the user closed the form without saving." {
		t.Fatalf("%q", r)
	}
	captureEmit(t, func(string, any) {})
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(10 * time.Millisecond); cancel() }()
	if r := a.pureSecretRun(ctx, s, c); !strings.HasPrefix(r, "Not saved: the turn was stopped") {
		t.Fatalf("%q", r)
	}
	if r := a.pureSecretRun(context.Background(), s, secretCall("y", "request_secret", map[string]any{"type": "nonsense", "title": "x"})); !strings.HasPrefix(r, "Not saved: unknown secret type") {
		t.Fatalf("%q", r)
	}
}

func TestListUpdateRemoveSecret(t *testing.T) {
	a, s, _ := pureToolApp(t, "autopilot")
	v := testVault(t)
	sec, _, err := v.Save(vault.Secret{Kind: vault.KindAPIKey, Title: "Stripe test key", Purpose: "Test-mode Stripe key."}, map[string]string{"key": "sk_test_TESTONLY_1234567890abcd"})
	if err != nil {
		t.Fatal(err)
	}
	l := a.pureSecretRun(context.Background(), s, secretCall("l", "list_secrets", map[string]any{}))
	if !strings.Contains(l, sec.ID) || !strings.Contains(l, "{{secret:") || strings.Contains(l, "TESTONLY") {
		t.Fatalf("list: %q", l)
	}
	if !strings.Contains(l, vault.EnvName(sec.ID, "key")) {
		t.Fatalf("list should name the env var: %q", l)
	}
	u := a.pureSecretRun(context.Background(), s, secretCall("u", "update_secret", map[string]any{"id": sec.ID, "title": "Stripe key", "allow": []string{"bot:nova"}}))
	if !strings.HasPrefix(u, "Updated Stripe key") || !strings.Contains(u, "bot:nova") {
		t.Fatalf("update: %q", u)
	}
	pureConfirmHook = func(string) bool { return false }
	if r := a.pureSecretRun(context.Background(), s, secretCall("r", "remove_secret", map[string]any{"id": sec.ID})); r != "Not removed: the user kept it." {
		t.Fatalf("%q", r)
	}
	pureConfirmHook = func(string) bool { return true }
	if r := a.pureSecretRun(context.Background(), s, secretCall("r", "remove_secret", map[string]any{"id": sec.ID})); !strings.HasPrefix(r, "Deleted Stripe key") || len(v.List()) != 0 {
		t.Fatalf("%q", r)
	}
}

// A tool the vault doesn't fill (file_write, remember, app_run) refuses a reference instead of writing it anywhere.
func TestPureCallRefusesSecretsInFiles(t *testing.T) {
	a, s, _ := pureToolApp(t, "autopilot")
	pureToolsHook = func() []llm.Tool { return pureSet() }
	v := testVault(t)
	sec, _, _ := v.Save(vault.Secret{Kind: vault.KindAPIKey, Title: "K"}, map[string]string{"key": fakeGitLab})
	r := a.pureCall(context.Background(), s, secretCall("w", "file_write", map[string]any{"path": "x.env", "content": "TOKEN={{secret:" + sec.ID + "}}"}))
	if !strings.HasPrefix(r, "Not run: saved secrets can't be used in file_write") {
		t.Fatalf("%q", r)
	}
}

// Bots see the secrets shared with them (names and ids, never values), and list_secrets is one of their tools.
func TestBotSeesSharedSecretsOnly(t *testing.T) {
	testApp(t)
	v := testVault(t)
	team, _, _ := v.Save(vault.Secret{Kind: vault.KindAPIKey, Title: "Team key", Purpose: "Shared key."}, map[string]string{"key": fakeGitLab})
	_, _, _ = v.Save(vault.Secret{Kind: vault.KindAPIKey, Title: "Mine only", Scope: vault.ScopePrivate}, map[string]string{"key": "glpat-TESTONLY-private-99"})
	_, _, _ = v.Save(vault.Secret{Kind: vault.KindAPIKey, Title: "Other bot", Allow: []string{"bot:other"}}, map[string]string{"key": "glpat-TESTONLY-other-77"})
	blk := botSecretsBlock(Bot{ID: "nova", Name: "Nova"})
	if !strings.Contains(blk, "Team key") || strings.Contains(blk, "Mine only") || strings.Contains(blk, "Other bot") || strings.Contains(blk, "TESTONLY") {
		t.Fatalf("block: %q", blk)
	}
	if !strings.Contains(blk, team.ID) {
		t.Fatalf("block lacks the id: %q", blk)
	}
	found := false
	for _, tl := range botTools(Bot{ID: "nova"}) {
		found = found || tl.Function.Name == "list_secrets"
	}
	if !found {
		t.Fatal("bots need list_secrets")
	}
	if l := secretList(v.ListFor("bot:other")); !strings.Contains(l, "Other bot") || strings.Contains(l, "Mine only") {
		t.Fatalf("%q", l)
	}
}

// Every env the app makes carries the secret filler, with the right agent.
func TestEnvsCarrySecrets(t *testing.T) {
	a := testApp(t)
	a.prefs.Folder = t.TempDir()
	a.newEnv()
	if a.env.Secrets == nil || a.env.Agent != "argus" {
		t.Fatal("main env")
	}
	x := &botBox{a: a, bot: Bot{ID: "nova"}}
	if e := x.envFor(context.Background()); e.Secrets == nil || e.Agent != "bot:nova" {
		t.Fatalf("bot env %+v", e.Agent)
	}
}

// The trace's tool error line comes from the scrubbed result.
func TestTraceToolLineIsScrubbed(t *testing.T) {
	a := testApp(t)
	v := testVault(t)
	_, _, _ = v.Save(vault.Secret{Kind: vault.KindAPIKey, Title: "K"}, map[string]string{"key": fakeGitLab})
	tr := &turnTrace{}
	tr.tool(1, "run_shell", time.Now(), a.scrubSecrets("Error: auth failed for "+fakeGitLab), false)
	b, _ := json.Marshal(tr)
	if strings.Contains(string(b), fakeGitLab) {
		t.Fatal(string(b))
	}
}
