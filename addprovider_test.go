package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// A fake OpenAI-compatible service: /models needs "Bearer good" and the X-Team header.
func fakeService(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/models") {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"error":{"message":"invalid api key"}}`))
			return
		}
		if r.Header.Get("X-Team") != "blue" {
			w.WriteHeader(403)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"my-coder-32b"},{"id":"gemma-2-9b"},{"id":"text-embedding-3-small"}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAddCustomServiceFlow(t *testing.T) {
	a := pickApp(t)
	srv := fakeService(t)
	d := ProviderDraft{ID: config.Custom, Name: "Lab box", Base: srv.URL + "/v1", Key: "bad", Headers: map[string]string{"X-Team": "blue"}}
	if c := a.CheckProvider(d); c.OK || c.Error != "That key didn't work." || c.Hint == "" {
		t.Fatalf("bad key: %+v", c)
	}
	d.Key = "good"
	c := a.CheckProvider(d)
	if !c.OK || len(c.Models) != 2 {
		t.Fatalf("check: %+v", c)
	}
	if c.Models[0].ID != "my-coder-32b" || !c.Models[0].Tools || !c.Models[0].Suggest {
		t.Fatalf("tool model first and ticked: %+v", c.Models)
	}
	if c.Models[1].Tools || c.Models[1].Why == "" {
		t.Fatalf("gemma can't use tools: %+v", c.Models[1])
	}
	if len(a.cfg.Services) != 0 {
		t.Fatal("a check must not save anything")
	}
	if r := a.SaveProvider(d, []string{"gemma-2-9b"}); r.OK {
		t.Fatal("a non-tool model alone must be refused")
	}
	r := a.SaveProvider(d, []string{"my-coder-32b"})
	if !r.OK || r.Model != "my-coder-32b" {
		t.Fatalf("save: %+v", r)
	}
	if len(a.cfg.Services) != 1 || a.cfg.Services[0].ID != "custom-lab-box" || a.cfg.Services[0].Headers["X-Team"] != "blue" {
		t.Fatalf("service: %+v", a.cfg.Services)
	}
	if k := a.cfg.Key("custom-lab-box"); k != "good" {
		t.Fatalf("key ring: %q", k)
	}
	// The saved service answers with its own headers, shows as ready, and is in the chat's menu.
	p, ok := config.ProviderByID("custom-lab-box")
	if !ok || p.BaseURL != srv.URL+"/v1" || llm.AuthHeaders(p.ID, "good")["X-Team"] != "blue" {
		t.Fatalf("provider: %+v", p)
	}
	ready := false
	for _, pv := range a.providerViews() {
		ready = ready || pv.ID == "custom-lab-box" && pv.Ready && pv.Short == "Lab box"
	}
	if !ready {
		t.Fatal("service not ready in Providers")
	}
	m := a.ModelMenu()
	found := false
	for _, g := range m.Groups {
		if g.Provider == "custom-lab-box" {
			found = len(g.Models) == 1 && g.Models[0].ID == "my-coder-32b" && g.Short == "Lab box"
		}
	}
	if !found {
		t.Fatalf("menu: %+v", m.Groups)
	}
	if v := a.SetChatModel("custom-lab-box", "my-coder-32b"); v.Error != "" || v.Label != "Lab box · my-coder-32b" {
		t.Fatalf("pick the service: %+v", v)
	}
	// A second service with the same name gets its own id; removing one forgets it.
	if r := a.SaveProvider(d, []string{"my-coder-32b"}); !r.OK || len(a.cfg.Services) != 2 || a.cfg.Services[1].ID != "custom-lab-box-2" {
		t.Fatalf("second: %+v %+v", r, a.cfg.Services)
	}
	a.RemoveProvider("custom-lab-box-2")
	if len(a.cfg.Services) != 1 {
		t.Fatalf("remove: %+v", a.cfg.Services)
	}
	if _, ok := config.ProviderByID("custom-lab-box-2"); ok {
		t.Fatal("removed service still known")
	}
}

func TestCheckProviderPlainErrors(t *testing.T) {
	a := pickApp(t)
	if c := a.CheckProvider(ProviderDraft{ID: config.Custom}); c.OK || !strings.Contains(c.Error, "address") {
		t.Fatalf("no address: %+v", c)
	}
	if c := a.CheckProvider(ProviderDraft{ID: config.Custom, Base: "http://127.0.0.1:1/v1", Key: "x"}); c.OK || c.Error != "Couldn't reach that address." {
		t.Fatalf("unreachable: %+v", c)
	}
	if c := a.CheckProvider(ProviderDraft{ID: "openai"}); c.OK || c.Error != "Paste a key first." {
		t.Fatalf("no key: %+v", c)
	}
	if c := a.CheckProvider(ProviderDraft{ID: "groq", Key: "sk-ant-api03-abcdefghijklmnop"}); c.OK || !strings.Contains(c.Error, "Claude") {
		t.Fatalf("wrong provider's key: %+v", c)
	}
	if c := a.CheckProvider(ProviderDraft{ID: config.KeylessID}); c.OK {
		t.Fatal("keyless can't be added")
	}
}

// A service that doesn't list its models still works with a model typed under More options.
func TestCustomServiceWithoutList(t *testing.T) {
	a := pickApp(t)
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	c := a.CheckProvider(ProviderDraft{ID: config.Custom, Base: srv.URL + "/v1", Extra: []string{"house-model"}})
	if !c.OK || c.Note == "" || len(c.Models) != 1 || !c.Models[0].Suggest {
		t.Fatalf("listless: %+v", c)
	}
}

func TestCleanBase(t *testing.T) {
	for in, want := range map[string]string{
		"api.example.com/v1":   "https://api.example.com/v1",
		"localhost:1234/v1":    "http://localhost:1234/v1",
		" http://10.0.0.2/v1 ": "http://10.0.0.2/v1",
		"127.0.0.1:8080/v1":    "http://127.0.0.1:8080/v1",
	} {
		if got := cleanBase(in); got != want {
			t.Fatalf("%q -> %q, want %q", in, got, want)
		}
	}
}

func TestWithV1(t *testing.T) {
	cases := map[string]string{
		"http://localhost:11434":              "http://localhost:11434/v1",
		"https://api.example.com/":            "https://api.example.com/v1",
		"https://api.example.com/v1":          "",
		"https://x.ai/api/v1beta":             "",
		"https://api.deepinfra.com/v1/openai": "",
		"":                                    "",
	}
	for in, want := range cases {
		if got := withV1(in); got != want {
			t.Errorf("withV1(%q) = %q, want %q", in, got, want)
		}
	}
}
