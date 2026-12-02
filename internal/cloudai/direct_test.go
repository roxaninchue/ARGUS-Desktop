package cloudai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const testDevice = "dTestDevice0001"

// fakeLane is the gateway with the Direct lane: POST /v1/ticket and POST /v1/direct, the rest as fakeGateway.
type fakeLane struct {
	fakeGateway
	mu      sync.Mutex
	tickets []map[string]any // ticket request bodies
	direct  []map[string]any // relay request bodies
	hdr     []http.Header    // relay request headers
	// ticket answers POST /v1/ticket (nil: 404, the lane is off); relay answers POST /v1/direct.
	ticket func(w http.ResponseWriter, body map[string]any)
	relay  func(w http.ResponseWriter, r *http.Request)
}

func (f *fakeLane) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	switch r.URL.Path {
	case "/v1/ticket":
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.tickets = append(f.tickets, body)
		f.mu.Unlock()
		if f.ticket == nil || r.Header.Get("X-Argus-Device") != testDevice || r.Header.Get("Authorization") != "Bearer "+goodToken {
			http.NotFound(w, r)
			return
		}
		f.ticket(w, body)
	case "/v1/direct":
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.direct = append(f.direct, body)
		f.hdr = append(f.hdr, r.Header.Clone())
		f.mu.Unlock()
		f.relay(w, r)
	default:
		f.fakeGateway.ServeHTTP(w, r)
	}
}

// grant answers a ticket whose payload lets tools through (nil: the body's device_tools), with the model's p95.
func grant(tools []string, p95 int) func(w http.ResponseWriter, body map[string]any) {
	return func(w http.ResponseWriter, body map[string]any) {
		dt := tools
		if dt == nil {
			list, _ := body["device_tools"].([]any)
			for _, n := range list {
				dt = append(dt, n.(string))
			}
		}
		p, _ := json.Marshal(map[string]any{"v": 1, "dev": testDevice, "tools": []string{}, "dtools": dt})
		m := map[string]any{"route": "r1", "tier": "strong"}
		if p95 > 0 {
			m["p95_ms"] = p95
		}
		json.NewEncoder(w).Encode(map[string]any{"ticket": base64.RawURLEncoding.EncodeToString(p) + ".c2ln",
			"exp": time.Now().Add(5 * time.Minute).UnixMilli(), "task": body["task"], "models": []any{m}})
	}
}

func relaySays(parts ...string) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) { sse(w, "", "", parts...) }
}

func newLane(t *testing.T, f *fakeLane) (*Gateway, context.Context, *Turn) {
	if f.reply == nil {
		f.reply = func(n int, w http.ResponseWriter, b map[string]any) { sse(w, "groq", "m", "normal") }
	}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	g := NewGateway(BaseFrom(srv.URL), func() string { return goodToken })
	g.Sleep = noSleep
	g.Device = testDevice
	turn := NewTurn()
	return g, WithTurn(context.Background(), turn), turn
}

func vias(turn *Turn) string {
	var v []string
	for _, s := range turn.Steps() {
		v = append(v, s.Via)
	}
	return strings.Join(v, ",")
}

// chatMsgs is a plain chat turn (task "chat", not "quick").
var chatMsgs = user("Can you explain in some detail why the sky looks blue during the day but red at sunset?")

func TestDirectSuccess(t *testing.T) {
	if Task(chatMsgs, nil, false) != "chat" {
		t.Fatal("test turn should be a chat task")
	}
	f := &fakeLane{ticket: grant(nil, 0), relay: relaySays("Rayleigh ", "scattering")}
	g, ctx, turn := newLane(t, f)
	var got strings.Builder
	for i := 0; i < 2; i++ {
		r, err := g.Complete(ctx, chatMsgs, nil, func(s string) { got.WriteString(s) }, false)
		if err != nil || r.Text != "Rayleigh scattering" || r.Route != Name {
			t.Fatalf("result %+v %v", r, err)
		}
	}
	if len(f.tickets) != 1 || len(f.direct) != 2 || len(f.bodies) != 0 {
		t.Fatalf("one ticket for both turns, both direct: tickets %d direct %d normal %d", len(f.tickets), len(f.direct), len(f.bodies))
	}
	h := f.hdr[0]
	if h.Get("X-Argus-Ticket") == "" || h.Get("X-Argus-Device") != testDevice || h.Get("Authorization") != "" {
		t.Errorf("relay headers %v", h)
	}
	if f.tickets[0]["task"] != "chat" || f.tickets[0]["tools"] != nil {
		t.Errorf("chat ticket body %v", f.tickets[0])
	}
	for k := range f.direct[0] {
		if strings.HasPrefix(k, "blaze_") || k == "model" {
			t.Errorf("relay body carries %s", k)
		}
	}
	if vias(turn) != "direct,direct" || turn.Steps()[0].Status != 200 {
		t.Errorf("steps %s %+v", vias(turn), turn.Steps())
	}
}

func TestDirectLaneOff404(t *testing.T) {
	f := &fakeLane{} // no ticket handler: /v1/ticket answers 404
	g, ctx, turn := newLane(t, f)
	for i := 0; i < 2; i++ {
		r, err := g.Complete(ctx, chatMsgs, nil, func(string) {}, false)
		if err != nil || r.Text != "normal" {
			t.Fatalf("result %+v %v", r, err)
		}
	}
	if len(f.tickets) != 1 || len(f.direct) != 0 || len(f.bodies) != 2 {
		t.Fatalf("404 rests the lane: tickets %d direct %d normal %d", len(f.tickets), len(f.direct), len(f.bodies))
	}
	if vias(turn) != "fallback,standard" {
		t.Errorf("steps %s", vias(turn))
	}
}

func TestDirectErrorFallsBack(t *testing.T) {
	f := &fakeLane{ticket: grant(nil, 0), relay: func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Argus-Direct", "fallback")
		w.WriteHeader(503)
		io.WriteString(w, `{"error":{"message":"The model didn't answer; use the normal route","type":"direct_failed","code":"direct_failed","reason":"tpm_full"}}`)
	}}
	g, ctx, turn := newLane(t, f)
	var got strings.Builder
	r, err := g.Complete(ctx, chatMsgs, nil, func(s string) { got.WriteString(s) }, false)
	if err != nil || r.Text != "normal" || got.String() != "normal" {
		t.Fatalf("result %+v %v (shown %q)", r, err, got.String())
	}
	st := turn.Steps()
	if vias(turn) != "direct,fallback" || st[0].Status != 503 || !strings.Contains(st[0].Error, "tpm_full") {
		t.Errorf("steps %+v", st)
	}
}

func TestDirectFirstTokenDeadline(t *testing.T) {
	f := &fakeLane{ticket: grant(nil, 100), relay: func(w http.ResponseWriter, r *http.Request) {
		select { // a model that never starts
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}}
	g, ctx, turn := newLane(t, f)
	t0 := time.Now()
	r, err := g.Complete(ctx, chatMsgs, nil, func(string) {}, false)
	if err != nil || r.Text != "normal" {
		t.Fatalf("result %+v %v", r, err)
	}
	// p95 100 ms -> 425 ms, raised to the 1 s floor.
	if d := time.Since(t0); d < firstMin || d > 3*time.Second {
		t.Errorf("fell back after %v", d)
	}
	st := turn.Steps()
	if vias(turn) != "direct,fallback" || st[0].Error != errNoFirstToken.Error() || st[1].ClientTTFTms == 0 && st[1].Seconds == 0 {
		t.Errorf("steps %+v", st)
	}
	// A second timeout in a row rests the task: the third turn doesn't ask.
	_, _ = g.Complete(ctx, chatMsgs, nil, func(string) {}, false)
	_, _ = g.Complete(ctx, chatMsgs, nil, func(string) {}, false)
	if len(f.direct) != 2 || len(f.bodies) != 3 {
		t.Errorf("slow lane rests: direct %d normal %d", len(f.direct), len(f.bodies))
	}
}

func TestDirectToolCoverage(t *testing.T) {
	tools := append(tool("read_file"), tool("run_shell")...)
	msgs := user("open my notes and list the folder")

	// The ticket lets only read_file through: the turn takes the normal route with both tools.
	f := &fakeLane{ticket: grant([]string{"read_file"}, 0), relay: relaySays("x")}
	g, ctx, turn := newLane(t, f)
	if _, err := g.Complete(ctx, msgs, tools, func(string) {}, false); err != nil {
		t.Fatal(err)
	}
	tb := f.tickets[0]
	if tb["task"] != "agent" || tb["tools"] != true || len(tb["device_tools"].([]any)) != 2 {
		t.Errorf("tool ticket body %v", tb)
	}
	if len(f.direct) != 0 || len(f.bodies) != 1 || len(f.bodies[0]["tools"].([]any)) != 2 || vias(turn) != "fallback" {
		t.Errorf("uncovered tools: direct %d normal %d steps %s", len(f.direct), len(f.bodies), vias(turn))
	}

	// Every tool covered: direct, with every tool sent.
	f2 := &fakeLane{ticket: grant(nil, 0), relay: func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"c1\",\"type\":\"function\",\"function\":{\"name\":\"read_file\",\"arguments\":\"{}\"}}]}}]}\n\n")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n")
	}}
	g2, ctx2, turn2 := newLane(t, f2)
	r, err := g2.Complete(ctx2, msgs, tools, func(string) {}, false)
	if err != nil || len(r.ToolCalls) != 1 || r.ToolCalls[0].Function.Name != "read_file" {
		t.Fatalf("tool call %+v %v", r, err)
	}
	if len(f2.direct) != 1 || len(f2.direct[0]["tools"].([]any)) != 2 || vias(turn2) != "direct" {
		t.Errorf("covered tools: direct %d steps %s", len(f2.direct), vias(turn2))
	}

	// A name a ticket can't carry: never asked.
	if _, ok := toolNames(tool("bad name")); ok {
		t.Error("a name with a space can't go in a ticket")
	}
}

func TestStandardSendsFullContext(t *testing.T) {
	f := &fakeLane{}
	g, ctx, _ := newLane(t, f)
	g.Device = "" // no Direct lane at all
	if _, err := g.Complete(ctx, chatMsgs, nil, nil, false); err != nil {
		t.Fatal(err)
	}
	if len(f.tickets) != 0 || f.bodies[0]["blaze_context"] != "full" || f.bodies[0]["model"] != Model {
		t.Errorf("tickets %d body %v", len(f.tickets), f.bodies[0])
	}
}

func TestDirectSkips(t *testing.T) {
	f := &fakeLane{ticket: grant(nil, 0), relay: relaySays("x")}
	g, ctx, _ := newLane(t, f)
	_, _ = g.Complete(ctx, user("hey"), nil, func(string) {}, false)                            // quick
	_, _ = g.Complete(ctx, chatMsgs, nil, nil, false)                                           // not streaming
	_, _ = g.Complete(WithManualPick(ctx, "groq/m", ""), chatMsgs, nil, func(string) {}, false) // the user's pick
	if len(f.tickets) != 0 || len(f.bodies) != 3 {
		t.Errorf("tickets %d normal %d", len(f.tickets), len(f.bodies))
	}
}

func TestFirstDeadline(t *testing.T) {
	for _, c := range []struct {
		p95  time.Duration
		in   int
		want time.Duration
	}{
		{0, 500, 1500 * time.Millisecond},
		{0, 12_000, 2500 * time.Millisecond},
		{800 * time.Millisecond, 4_000, 1300 * time.Millisecond},
		{100 * time.Millisecond, 0, time.Second},
		{0, 500_000, 8 * time.Second},
	} {
		if got := firstDeadline(c.p95, c.in); got != c.want {
			t.Errorf("firstDeadline(%v, %d) = %v, want %v", c.p95, c.in, got, c.want)
		}
	}
}

func TestDeviceID(t *testing.T) {
	dir := t.TempDir()
	a := DeviceID(dir)
	if !deviceRe.MatchString(a) || DeviceID(dir) != a {
		t.Errorf("device id %q should be valid and kept", a)
	}
}
