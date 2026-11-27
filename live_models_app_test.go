package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/cloudai"
	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func TestPrettyModelNameParity(t *testing.T) {
	cases := [][2]string{
		{"openai/gpt-oss-120b:free", "GPT OSS 120b"},
		{"deepseek-v4-1-flash-free", "DeepSeek V4.1 Flash"},
		{"claude-opus-5-5", "Claude Opus 5.5"},
		{"gemini-3-8-flash", "Gemini 3.8 Flash"},
		{"deepseek-v4-1-flash-1017", "DeepSeek V4.1 Flash"},
		{"qwen3-5-397b-a17b:free", "Qwen3.5 397b A17b"},
	}
	for _, tc := range cases {
		if got := cloudai.PrettyModelName(tc[0]); got != tc[1] {
			t.Errorf("PrettyModelName(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}
}

func TestLiveModelsFetchPickAndWireHeaders(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	cloudai.ResetLiveCache()
	t.Cleanup(cloudai.ResetLiveCache)

	var gotPrefer, gotEffort string
	var fallbackNext bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models/live":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[
				{"id":"coarena/claude-sonnet-5-5","provider":"coarena","model":"claude-sonnet-5-5","route":"coarena/claude-sonnet-5-5","lanes":["agent","chat"],"latency_ms":980,"success":0.99,"verified":["tools","vision"],"efforts":["low","medium","high"],"default_effort":"medium"},
				{"id":"kenari/deepseek-v4.1-flash:free","provider":"kenari","model":"deepseek-v4.1-flash:free","lanes":["chat","quick"],"latency_ms":640,"success":1.0,"tools":true,"vision":false}
			]}`))
		case "/v1/chat/completions":
			gotPrefer = r.Header.Get(cloudai.PreferHeader)
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			if e, ok := body["reasoning_effort"].(string); ok {
				gotEffort = e
			}
			w.Header().Set("Content-Type", "application/json")
			if fallbackNext {
				w.Header().Set("X-Blaze-Provider", "kenari")
				w.Header().Set("X-Blaze-Model", "deepseek-v4.1-flash:free")
				w.Header().Set("X-Blaze-Fallback", "1")
			} else {
				w.Header().Set("X-Blaze-Provider", "coarena")
				w.Header().Set("X-Blaze-Model", "claude-sonnet-5-5")
			}
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"Hello from picked model"},"finish_reason":"stop"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldCM := cloudModels
	choice := cloudai.LoadChoice(config.Dir(), false)
	gw := cloudai.NewGateway(srv.URL+"/v1", func() string { return "tok-test" })
	cloudModels = cloudai.NewRouter(choice, gw)
	t.Cleanup(func() { cloudModels = oldCM })

	a := &App{cfg: &config.Config{}, ready: make(chan struct{})}
	close(a.ready)

	// 1) Fetch live models from /v1/models/live.
	lv := a.LiveModels(true)
	if len(lv.Members) != 2 {
		t.Fatalf("expected 2 live members, got %+v", lv.Members)
	}
	if lv.Members[0].Name != "Claude Sonnet 5.5" || !lv.Members[0].Tools || !lv.Members[0].Vision || len(lv.Members[0].Efforts) != 3 {
		t.Fatalf("unexpected member[0]: %+v", lv.Members[0])
	}
	if strings.Contains(strings.ToLower(lv.Members[1].Name), "free") {
		t.Fatalf("expected :free stripped from name, got %q", lv.Members[1].Name)
	}

	// 2) Pick Claude Sonnet 5.5 with High effort -> persisted + sent on Complete.
	lv2 := a.SetModelPick("coarena/claude-sonnet-5-5", "high")
	if lv2.Pick != "coarena/claude-sonnet-5-5" || lv2.Effort != "high" || len(lv2.Recent) != 1 {
		t.Fatalf("unexpected pick state: %+v", lv2)
	}

	res, err, handled := cloudModels.Complete(context.Background(), a.cfg, []llm.Message{{Role: "user", Content: "hi"}}, nil, llm.Opts{})
	if !handled || err != nil || res == nil {
		t.Fatalf("Complete failed: handled=%v err=%v res=%+v", handled, err, res)
	}
	if gotPrefer != "coarena/claude-sonnet-5-5" || gotEffort != "high" {
		t.Fatalf("wire headers/body wrong: prefer=%q effort=%q", gotPrefer, gotEffort)
	}

	// 3) Gateway fallback marks the picked model temporarily down.
	fallbackNext = true
	_, err, _ = cloudModels.Complete(context.Background(), a.cfg, []llm.Message{{Role: "user", Content: "hi again"}}, nil, llm.Opts{})
	if err != nil {
		t.Fatalf("fallback Complete err: %v", err)
	}
	if !cloudai.IsModelDown("coarena/claude-sonnet-5-5") {
		t.Fatalf("expected picked model to be marked down after fallback")
	}

	// 4) Switching back to Auto clears pick & effort.
	lv3 := a.SetModelPick("", "")
	if lv3.Pick != "" || lv3.Effort != "" {
		t.Fatalf("expected Auto to clear pick/effort: %+v", lv3)
	}
}
