package cloudai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

const goodToken = "bz_abcdefghijklmnopqrstuvwxyz0123"

// fakeGateway is the Argus gateway's API surface: POST /v1/chat/completions, GET /v1/models.
type fakeGateway struct {
	mu     sync.Mutex
	bodies []map[string]any
	auth   []string
	prefer []string // X-Blaze-Prefer of each chat request
	reply  func(n int, w http.ResponseWriter, body map[string]any)
}

func (f *fakeGateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/v1/models" && r.Method == "GET":
		if r.Header.Get("Authorization") != "Bearer "+goodToken {
			w.WriteHeader(403)
			io.WriteString(w, `{"error":{"message":"You're on the Argus waiting list.","type":"permission_error","code":"waitlisted"}}`)
			return
		}
		io.WriteString(w, `{"object":"list","data":[{"id":"blaze-auto"}]}`)
	case r.URL.Path == "/v1/chat/completions" && r.Method == "POST":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		n := len(f.bodies)
		f.bodies = append(f.bodies, body)
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		f.prefer = append(f.prefer, r.Header.Get(PreferHeader))
		f.mu.Unlock()
		f.reply(n, w, body)
	default:
		http.NotFound(w, r)
	}
}

func noSleep(context.Context, time.Duration) error { return nil }

func newGW(t *testing.T, f *fakeGateway, token string) (*Gateway, func()) {
	srv := httptest.NewServer(f)
	g := NewGateway(BaseFrom(srv.URL), func() string { return token })
	g.Sleep = noSleep
	return g, srv.Close
}

func TestBaseFrom(t *testing.T) {
	t.Setenv("ARGUS_GATEWAY_URL", "")
	if BaseFrom("") != DefaultBase || BaseFrom("https://x.dev/") != "https://x.dev/v1" || BaseFrom("https://x.dev/v1") != "https://x.dev/v1" {
		t.Error("base")
	}
	t.Setenv("ARGUS_GATEWAY_URL", "http://127.0.0.1:9")
	if BaseFrom("https://x.dev") != "http://127.0.0.1:9/v1" {
		t.Error("env wins")
	}
}

func TestCheckWaitlisted(t *testing.T) {
	f := &fakeGateway{}
	g, stop := newGW(t, f, "bz_someone_else_waiting_1234567")
	defer stop()
	if s := g.Check(context.Background()); s.Ready || s.Line != Waitlisted {
		t.Errorf("waitlisted: %+v", s)
	}
	g.Token = func() string { return goodToken }
	if s := g.Check(context.Background()); !s.Ready {
		t.Errorf("ready: %+v", s)
	}
}

func TestChoiceLoadSave(t *testing.T) {
	dir := t.TempDir()
	if c := LoadChoice(dir, false); !c.Cloud() {
		t.Error("new users start on Argus Cloud")
	}
	if c := LoadChoice(dir, true); c.Cloud() {
		t.Error("a person who picked their own model keeps Custom")
	}
	c := LoadChoice(dir, false)
	c.Mode = ModeCustom
	c.FallbackToCloud = true
	if !c.SetOverride("code", "groq", "qwen-coder") || !c.SetOverride("vision", "gemini", "gemini-3.8-flash") || c.SetOverride("long", "x", "y") {
		t.Fatal("overrides")
	}
	_ = os.MkdirAll(filepath.Join(dir, "desktop"), 0o700)
	_ = os.WriteFile(Path(dir), []byte(`{"mode":"cloud","future_key":42}`), 0o600)
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(Path(dir))
	if !strings.Contains(string(raw), `"future_key": 42`) {
		t.Errorf("unknown key dropped: %s", raw)
	}
	// Windows has no Unix mode bits: Go reports a writable file as 0666 whatever
	// Chmod asked for, so the owner-only check is for macOS and Linux.
	if st, _ := os.Stat(Path(dir)); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", st.Mode().Perm())
	}
	d := LoadChoice(dir, false)
	if d.Cloud() || !d.FallbackToCloud || d.Overrides["code"].Model != "qwen-coder" || len(d.Overrides) != 2 {
		t.Fatalf("reload %+v", d)
	}
	d.SetOverride("code", "", "")
	_ = d.Save()
	if e := LoadChoice(dir, false); len(e.Overrides) != 1 {
		t.Error("clearing an override")
	}
	_ = os.WriteFile(Path(dir), []byte(`{"mode":"weird","overrides":{"chat":{"provider":"","model":"m"}}}`), 0o600)
	if e := LoadChoice(dir, true); !e.Cloud() || len(e.Overrides) != 0 {
		t.Errorf("normalize %+v", e)
	}
}
