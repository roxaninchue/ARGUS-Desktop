package cloudai

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// Every step of one turn goes to the app's gateway with the same turn id, and once a step was answered, with that
// model as the one to prefer, so a turn stays on one model instead of being routed again at each step.
func TestGatewayStepsCarryTheTurn(t *testing.T) {
	var mu sync.Mutex
	var turns, prefers []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		turns = append(turns, r.Header.Get(TurnHeader))
		prefers = append(prefers, r.Header.Get(PreferHeader))
		mu.Unlock()
		w.Header().Set(ProviderRespHeader, "prov")
		w.Header().Set(ModelRespHeader, "model-a")
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	turn := NewTurn()
	ctx := WithTurn(context.Background(), turn)
	p := config.Provider{ID: config.ArgusID, Name: "Gateway", BaseURL: srv.URL}
	for i := 0; i < 3; i++ {
		if _, err := llm.Chat(ctx, p, "", "argus-auto", []llm.Message{{Role: "user", Content: "hi"}}, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	for i, id := range turns {
		if id != turn.ID {
			t.Fatalf("step %d turn header %q, want %q", i+1, id, turn.ID)
		}
	}
	if prefers[0] != "" || prefers[1] != "prov/model-a" || prefers[2] != "prov/model-a" {
		t.Fatalf("prefer headers %q", prefers)
	}
	if turn.Last() != "prov/model-a" {
		t.Fatalf("turn learned %q", turn.Last())
	}
	// Another provider never gets the gateway's headers.
	var other http.Header
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		other = r.Header.Clone()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv2.Close()
	if _, err := llm.Chat(ctx, config.Provider{ID: "custom-x", Name: "X", BaseURL: srv2.URL}, "", "m", []llm.Message{{Role: "user", Content: "hi"}}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if other.Get(TurnHeader) != "" || other.Get(PreferHeader) != "" {
		t.Fatalf("turn headers sent to another provider: %v", other)
	}
}

func TestServedRoute(t *testing.T) {
	h := http.Header{}
	if ServedRoute(h) != "" {
		t.Fatal("empty headers named a route")
	}
	h.Set(RouteRespHeader, "r_abc")
	if ServedRoute(h) != "r_abc" {
		t.Fatal(ServedRoute(h))
	}
	h.Set(ProviderRespHeader, "p")
	h.Set(ModelRespHeader, "m")
	if ServedRoute(h) != "p/m" {
		t.Fatal(ServedRoute(h))
	}
}
