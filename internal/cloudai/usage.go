package cloudai

// The usage meter (v0.19.9, gateway 0.7.0, the same contract as Argus CLI's Honest meter): what the
// account has used today and what is left, from the headers on every reply and from GET /v1/usage
// (free). Only the caller's own numbers.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
)

// Quota is today's allowance. A limit or left of -1 means no cap ("none").
type Quota struct {
	Plan          string    `json:"plan,omitempty"`
	RequestsUsed  int       `json:"requests_used"`
	RequestsLimit int       `json:"requests_limit"`
	RequestsLeft  int       `json:"requests_left"`
	TokensUsed    int       `json:"tokens_used"`
	TokensLimit   int       `json:"tokens_limit"`
	TokensLeft    int       `json:"tokens_left"`
	ResetsAt      string    `json:"resets_at,omitempty"`
	LastTokens    int       `json:"last_reply_tokens,omitempty"` // tokens the last reply used, when reported
	At            time.Time `json:"at"`
}

// LastQuota is the newest allowance seen (nil before any reply or Usage call).
func (g *Gateway) LastQuota() *Quota {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.quota == nil {
		return nil
	}
	c := *g.quota
	return &c
}

// Usage asks GET /v1/usage (charges nothing).
func (g *Gateway) Usage(ctx context.Context) (*Quota, error) {
	tok := ""
	if g.Token != nil {
		tok = g.Token()
	}
	if tok == "" {
		return nil, ErrSignedOut
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	u := strings.TrimSuffix(strings.TrimRight(g.Base, "/"), "/v1") + "/v1/usage"
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("User-Agent", brand.NAME+"-Desktop")
	hc := g.HC
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 {
		return nil, ErrSignedOut
	}
	if resp.StatusCode != 200 {
		return nil, ErrUnavailable
	}
	var b struct {
		Plan     string `json:"plan"`
		ResetsAt string `json:"resets_at"`
		Requests struct {
			Used      int `json:"used"`
			Limit     int `json:"limit"`
			Remaining int `json:"remaining"`
		} `json:"requests"`
		Tokens struct {
			Used      int  `json:"used"`
			Limit     *int `json:"limit"`
			Remaining *int `json:"remaining"`
		} `json:"tokens"`
		LastReply *struct {
			Tokens *int `json:"tokens"`
		} `json:"last_reply"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil, err
	}
	q := &Quota{Plan: b.Plan, RequestsUsed: b.Requests.Used, RequestsLimit: b.Requests.Limit, RequestsLeft: b.Requests.Remaining,
		TokensUsed: b.Tokens.Used, TokensLimit: -1, TokensLeft: -1, ResetsAt: b.ResetsAt, At: time.Now()}
	if b.Tokens.Limit != nil {
		q.TokensLimit = *b.Tokens.Limit
	}
	if b.Tokens.Remaining != nil {
		q.TokensLeft = *b.Tokens.Remaining
	}
	if b.LastReply != nil && b.LastReply.Tokens != nil {
		q.LastTokens = *b.LastReply.Tokens
	}
	g.mu.Lock()
	g.quota = q
	g.mu.Unlock()
	c := *q
	return &c, nil
}

// ErrUnavailable: Argus Cloud didn't answer the usage request.
var ErrUnavailable = errors.New("unavailable")
