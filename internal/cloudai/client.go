package cloudai

// The Argus gateway client for the signed-in account: its standing (Check), plan, usage and weather.
// Chat no longer goes through it (Argus Cloud mode was removed in 0.30).

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// DefaultBase is the deployed gateway (gateway/ in Argus Mobile's repo, `GET /health`).
const DefaultBase = "https://ai.blaze-app.workers.dev/v1"

// Name is what the model chip and Settings call it.
const Name = brand.NAME + " Cloud"

// BaseFrom picks the gateway base: ARGUS_GATEWAY_URL, then the saved choice, then DefaultBase.
// It always ends in /v1 (a bare host gets it added).
func BaseFrom(saved string) string {
	b := strings.TrimSpace(os.Getenv(brand.UPPER + "_GATEWAY_URL"))
	if b == "" {
		b = strings.TrimSpace(saved)
	}
	if b == "" {
		return DefaultBase
	}
	b = strings.TrimRight(b, "/")
	if !strings.HasSuffix(b, "/v1") {
		b += "/v1"
	}
	return b
}

// Gateway talks to Argus Cloud.
type Gateway struct {
	Base  string
	Token func() string // the Argus account session token ("" when signed out)
	HC    *http.Client
	// Sleep waits between tries (tests replace it). It returns early when ctx ends.
	Sleep func(ctx context.Context, d time.Duration) error
	// Stall is the longest wait for the next streamed chunk (default 90 s).
	Stall time.Duration

	mu    sync.Mutex
	quota *Quota // v0.19.9: the newest allowance (usage meter)
}

// NewGateway uses base with a shared keep-alive client.
func NewGateway(base string, token func() string) *Gateway {
	return &Gateway{Base: strings.TrimRight(base, "/"), Token: token, HC: &http.Client{Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 110 * time.Second,
		// v0.19.7 (first word faster): HTTP/2, so every request of a turn (and the warm-up) shares
		// one warm connection instead of opening new TLS sessions, and idle connections are kept
		// for 5 minutes; the keep-warm ping refreshes them while the window is in use.
		ForceAttemptHTTP2:   true,
		IdleConnTimeout:     5 * time.Minute,
		MaxIdleConnsPerHost: 4,
	}}}
}

// Attempt is one try: streamed or not, with the "answer now" nudge or not, and the routes to skip.
type Attempt struct {
	N      int
	Stream bool
	Nudge  bool
	Avoid  []string
}

// gatewayErr is the gateway's error as "<code> <message>" so Access sees the code too.
func gatewayErr(raw []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
			Code    any    `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &e) == nil && e.Error.Message != "" {
		if c, ok := e.Error.Code.(string); ok && c != "" {
			return c + " " + e.Error.Message
		}
		return e.Error.Message
	}
	return llm.CleanErr(string(raw))
}

// Status is the account's standing with Argus Cloud, for Settings › Models.
type Status struct {
	Ready bool   `json:"ready"`          // signed in and allowed
	Line  string `json:"line,omitempty"` // what to tell the person when not ready
	Code  int    `json:"code,omitempty"`
}

// Check asks the gateway whether this account can use it (GET /v1/models; signing in there
// also puts a new account on the waiting list when approval is required).
func (g *Gateway) Check(ctx context.Context) Status {
	token := ""
	if g.Token != nil {
		token = strings.TrimSpace(g.Token())
	}
	if token == "" {
		return Status{Line: SignedOut, Code: 401}
	}
	req, err := http.NewRequestWithContext(ctx, "GET", g.Base+"/models", nil)
	if err != nil {
		return Status{Line: Unreachable}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", brand.NAME+"-Desktop")
	hc := g.HC
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return Status{Line: Unreachable}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8000))
	if resp.StatusCode < 300 {
		return Status{Ready: true}
	}
	return Status{Line: Friendly(resp.StatusCode, gatewayErr(raw)), Code: resp.StatusCode}
}
