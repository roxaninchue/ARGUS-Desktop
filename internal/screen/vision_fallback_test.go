package screen

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/keystore"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

type emptyKeychain struct{}

func (emptyKeychain) Get(string) (string, error) { return "", errors.New("not found") }
func (emptyKeychain) Set(string, string) error   { return nil }
func (emptyKeychain) Delete(string) error        { return nil }

// 0.24.3: seeing never depends on the chat model. Live 29 Nov 2026: desktop control with a model
// that couldn't see ended in "vision models are down".

// cleanKeys gives the test an empty key store and only the keys it names.
func cleanKeys(t *testing.T, keys map[string]string) {
	t.Helper()
	t.Setenv("ARGUS_HOME", t.TempDir())
	prevKC := keystore.Keychain
	keystore.Keychain = emptyKeychain{}
	t.Cleanup(func() { keystore.Keychain = prevKC })
	for _, p := range config.All() {
		if p.Env != "" {
			t.Setenv(p.Env, "")
		}
	}
	prev := config.KeyHook
	config.KeyHook = func(p string) string { return keys[p] }
	t.Cleanup(func() { config.KeyHook = prev })
}

// fakeVisionAPI is an OpenAI-compatible chat/completions that answers only image requests.
func fakeVisionAPI(t *testing.T, provider, answer string, status int) *[]string {
	t.Helper()
	var models []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var body struct {
			Model    string `json:"model"`
			Messages []struct {
				Content []map[string]any `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(b, &body)
		models = append(models, body.Model)
		hasImage := false
		for _, m := range body.Messages {
			for _, c := range m.Content {
				if c["type"] == "image_url" {
					hasImage = true
				}
			}
		}
		if !hasImage || status != 200 {
			w.WriteHeader(map[bool]int{true: status, false: 400}[status != 200])
			w.Write([]byte(`{"error":{"message":"overloaded"}}`))
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": answer}}}})
	}))
	t.Cleanup(srv.Close)
	config.SetBase(provider, srv.URL+"/")
	t.Cleanup(func() { config.SetBase(provider, "") })
	return &models
}

type fullStub struct {
	stubVisionBackend
	cloudHandled bool
	cloudRes     *llm.Result
	cloudErr     error
	cloudTried   *bool
}

func (s *fullStub) CloudVision(_ context.Context, _ []llm.Message, tried bool) (*llm.Result, error, bool) {
	if s.cloudTried != nil {
		*s.cloudTried = tried
	}
	return s.cloudRes, s.cloudErr, s.cloudHandled
}

var jpg = []byte{0xff, 0xd8, 0xff}

func TestVisionTargetsWhenChosenModelCantSee(t *testing.T) {
	cleanKeys(t, map[string]string{"cerebras": "k1", "gemini": "k2"})
	cfg := &config.Config{Default: &config.Entry{Provider: "cerebras", Model: "gpt-oss-120b"}, NoFallback: true}
	ts := VisionTargets(cfg)
	found := false
	for _, x := range ts {
		if x.provider == "cerebras" {
			t.Fatalf("a text-only model was picked to look: %+v", ts)
		}
		if x.provider == "gemini" && x.model == "gemini-2.5-flash" {
			found = true
		}
	}
	if !found {
		t.Fatalf("gemini key not used for vision: %+v", ts)
	}
}

func TestDescribeCloudFailsThenLocalModelSees(t *testing.T) {
	cleanKeys(t, map[string]string{"gemini": "k"})
	models := fakeVisionAPI(t, "gemini", "A Firefox window with github.com", 200)
	llm.SetBackend(&fullStub{stubVisionBackend: stubVisionBackend{handled: true, err: errors.New("gateway 503")}})
	defer llm.SetBackend(nil)

	ans, model, err := Describe(context.Background(), &config.Config{}, jpg, "what is open?")
	if err != nil || ans != "A Firefox window with github.com" || !strings.Contains(model, "Gemini") {
		t.Fatalf("got (%q, %q, %v)", ans, model, err)
	}
	if len(*models) != 1 {
		t.Fatalf("calls: %v", *models)
	}
}

func TestDescribeCustomTextModelUsesCloudBackup(t *testing.T) {
	cleanKeys(t, map[string]string{"cerebras": "k"}) // a text-only model and no vision key
	var tried bool
	st := &fullStub{cloudHandled: true, cloudRes: &llm.Result{Text: "Desktop with a terminal", Route: "Argus Cloud"}, cloudTried: &tried}
	llm.SetBackend(st)
	defer llm.SetBackend(nil)
	cfg := &config.Config{Default: &config.Entry{Provider: "cerebras", Model: "gpt-oss-120b"}, NoFallback: true}

	ans, model, err := Describe(context.Background(), cfg, jpg, "what is open?")
	if err != nil || ans != "Desktop with a terminal" || model != "Argus Cloud" {
		t.Fatalf("got (%q, %q, %v)", ans, model, err)
	}
	if tried {
		t.Fatal("Cloud was marked tried though CompleteVision didn't handle it")
	}
}

func TestDescribeCloudNotAskedTwice(t *testing.T) {
	cleanKeys(t, nil)
	var tried bool
	st := &fullStub{stubVisionBackend: stubVisionBackend{handled: true, err: errors.New("gateway 503")}, cloudTried: &tried}
	llm.SetBackend(st)
	defer llm.SetBackend(nil)
	_, _, err := Describe(context.Background(), &config.Config{}, jpg, "q")
	if err == nil || !tried {
		t.Fatalf("err=%v tried=%v", err, tried)
	}
	if !strings.Contains(err.Error(), "gateway 503") {
		t.Fatalf("the error should say what failed: %v", err)
	}
}

func TestDescribeAllFailSaysEachOne(t *testing.T) {
	cleanKeys(t, map[string]string{"gemini": "k"})
	fakeVisionAPI(t, "gemini", "", 500)
	llm.SetBackend(&fullStub{cloudHandled: true, cloudErr: errors.New("signed out")})
	defer llm.SetBackend(nil)
	_, _, err := Describe(context.Background(), &config.Config{}, jpg, "q")
	if err == nil || !strings.Contains(err.Error(), "HTTP 500") || !strings.Contains(err.Error(), "Argus Cloud: signed out") {
		t.Fatalf("err = %v", err)
	}
}

func TestDescribeNothingSetUp(t *testing.T) {
	cleanKeys(t, nil)
	llm.SetBackend(&fullStub{})
	defer llm.SetBackend(nil)
	_, _, err := Describe(context.Background(), &config.Config{}, jpg, "q")
	if err == nil || !strings.Contains(err.Error(), "Sign in") {
		t.Fatalf("err = %v", err)
	}
}
