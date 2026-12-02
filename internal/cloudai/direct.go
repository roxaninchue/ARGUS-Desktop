package cloudai

// v0.27.3: the gateway's Direct lane (gateway 0.9.35+, docs/DIRECT-LANE.md; after Argus Mobile 0.54.6 DirectLane.kt).
// A streaming chat or tool turn asks once for a signed turn ticket (POST /v1/ticket: 5 minutes, bound to the account and
// this computer) and streams the reply from POST /v1/direct: one model call, no routing waits, the server puts its rules
// back in. Desktop's own tools are its device tools: the ticket is asked with every tool name the request carries, and
// the lane is used only when the ticket lets every one of them through, so the relay never drops one.
//
// Never stuck: no first token (text, reasoning or a tool call) within firstDeadline, any error, a refused ticket or an
// empty reply sends the same turn down the normal route (drive) quietly. A 404 (lane switched off) rests the lane for
// DirectOff; two first-token timeouts in a row rest that task for DirectSlowRest. A manual model pick, pictures, long
// prompts and background calls never come here. Words already on screen are never restarted underneath (drive's rule).

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// The first-token wait (mobile's numbers): the ticket model's measured p95 x 1.25 plus the relay hop, else 1.5 s; both
// grow 100 ms per 1,000 prompt tokens past what a typical turn carries (prefill), within 1 to 8 s.
const (
	firstDefault  = 1500 * time.Millisecond
	firstMin      = time.Second
	firstMax      = 8 * time.Second
	firstHop      = 300 * time.Millisecond
	firstPer1k    = 100 * time.Millisecond
	freeTokens    = 2_000
	p95FreeTokens = 8_000
)

var (
	// DirectOff is how long a 404 (lane switched off on the gateway) keeps every turn on the normal route.
	DirectOff = 10 * time.Minute
	// DirectRest is how long a refused ticket keeps that task on the normal route.
	DirectRest = 30 * time.Second
	// DirectSlowRest is how long two first-token timeouts in a row keep that task on the normal route.
	DirectSlowRest = 2 * time.Minute
)

// renewBefore: a ticket is reused until this close to its expiry.
const renewBefore = 30 * time.Second

// The gateway's limits (ticket.ts DEVICE_RE, TOOL_NAME_RE, TICKET_MAX_TOOLS; it reads 4,096 bytes of ticket body).
var (
	deviceRe   = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)
	toolNameRe = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)
)

const (
	maxTicketTools = 256
	ticketBodyMax  = 3_800
)

// errNoFirstToken: the lane sent nothing within the first-token deadline.
var errNoFirstToken = errors.New("no first token before the deadline")

// ticket is one Direct lane ticket. allowed: the tool names the relay keeps (the payload's tools + dtools).
type ticket struct {
	token   string
	exp     time.Time
	task    string
	allowed map[string]bool
	tools   bool            // asked with tools: true (its models were picked to take tools)
	p95     time.Duration   // the ticket model's measured p95 first byte (0 = not measured)
	routes  map[string]bool // 0.29.1: the route tokens the ticket may serve
}

// covers: the ticket lets every one of names through.
func (t *ticket) covers(names []string) bool {
	if len(names) == 0 {
		return true
	}
	if !t.tools {
		return false
	}
	for _, n := range names {
		if !t.allowed[n] {
			return false
		}
	}
	return true
}

// usable: a cached ticket for task, fresh enough, that covers names.
func (t *ticket) usable(task string, names []string, now time.Time) bool {
	return t != nil && t.task == task && t.exp.Sub(now) > renewBefore && t.covers(names)
}

// via is how one request goes: on the Direct lane (t set, with its first-token wait) or the normal route, first or
// after the lane fell back. It is the step's Via in the turn log.
type via struct {
	t        *ticket
	wait     time.Duration
	fallback bool
}

func (v via) name() string {
	switch {
	case v.t != nil:
		return "direct"
	case v.fallback:
		return "fallback"
	}
	return "standard"
}

// firstDeadline is how long the lane may take to its first token before the normal route takes the turn.
func firstDeadline(p95 time.Duration, inTokens int) time.Duration {
	extra := func(free int) time.Duration { return time.Duration(max(0, inTokens-free)/1000) * firstPer1k }
	d := firstDefault + extra(freeTokens)
	if p95 > 0 {
		d = p95*5/4 + firstHop + extra(p95FreeTokens)
	}
	return min(max(d, firstMin), firstMax)
}

// toolNames are the request's tool names; ok is false when one can't go in a ticket.
func toolNames(tools []llm.Tool) (names []string, ok bool) {
	if len(tools) > maxTicketTools {
		return nil, false
	}
	for _, t := range tools {
		if !toolNameRe.MatchString(t.Function.Name) {
			return nil, false
		}
		names = append(names, t.Function.Name)
	}
	return names, true
}

// DeviceID is this computer's id for Direct lane tickets (X-Argus-Device): random, made once and kept in
// <argus dir>/desktop/device_id, never derived from hardware ids (Argus Mobile DirectLane.deviceId).
func DeviceID(dir string) string {
	p := filepath.Join(dir, "desktop", "device_id")
	if b, err := os.ReadFile(p); err == nil && deviceRe.Match(bytes.TrimSpace(b)) {
		return string(bytes.TrimSpace(b))
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	id := "d" + base64.RawURLEncoding.EncodeToString(b)
	if os.MkdirAll(filepath.Dir(p), 0o700) == nil {
		_ = os.WriteFile(p, []byte(id), 0o600)
	}
	return id
}

// direct is one try on the Direct lane. A result or an error is the answer; neither means the normal route takes the
// turn, and tried says whether the lane was tried (the next steps are then "fallback" in the turn log).
func (g *Gateway) direct(ctx context.Context, token string, msgs []llm.Message, tools []llm.Tool, onText func(string), task string) (*llm.Result, error, bool) {
	if g.Device == "" || onText == nil || (task != "chat" && task != "agent") || ManualPickFrom(ctx).Prefer != "" {
		return nil, nil, false
	}
	names, ok := toolNames(tools)
	if !ok || g.resting(task, time.Now()) {
		return nil, nil, false
	}
	tb, _ := json.Marshal(tools)
	inTokens := (len(llm.Wire(msgs, true, false)) + len(tb)) / 4
	t := g.ticketFor(ctx, token, task, inTokens, names)
	if t == nil {
		return nil, nil, true
	}
	if pin := TurnFrom(ctx).Seeded(); pin != "" && !t.routes[pin] {
		return nil, nil, true // 0.29.1: the chat's model isn't on this ticket: the normal route serves it (X-Blaze-Prefer)
	}
	started := false
	var shown strings.Builder
	r, err := g.call(ctx, token, msgs, tools, func(s string) {
		started = true
		shown.WriteString(s)
		onText(s)
	}, task, nil, via{t: t, wait: firstDeadline(t.p95, inTokens)})
	if ctx.Err() != nil {
		return nil, ctx.Err(), true
	}
	if started {
		g.noteSlow(task, false)
		if err != nil {
			g.setErr(err.Error())
			return nil, &Error{Line: Busy, Code: 0, Raw: err.Error()}, true
		}
		if IsEmpty(r) {
			r.Text = shown.String()
		}
		return r, nil, true
	}
	if err == nil && !IsEmpty(r) {
		g.noteSlow(task, false)
		return r, nil, true
	}
	var he *llm.HTTPError
	switch {
	case errors.Is(err, errNoFirstToken):
		g.noteSlow(task, true)
	case errors.As(err, &he) && he.Code == 404:
		g.rest(task, 404)
	case errors.As(err, &he) && he.Code == 401: // expired or refused: a new ticket next time
		g.mu.Lock()
		delete(g.tickets, task)
		g.mu.Unlock()
	}
	return nil, nil, true
}

// ticketFor is a cached ticket that covers names, else a new one from POST /v1/ticket; nil when the gateway refused
// (the task rests) or the ticket doesn't cover every tool.
func (g *Gateway) ticketFor(ctx context.Context, token, task string, inTokens int, names []string) *ticket {
	g.mu.Lock()
	t := g.tickets[task]
	g.mu.Unlock()
	if t.usable(task, names, time.Now()) {
		return t
	}
	b := map[string]any{"task": task, "in_tokens": inTokens}
	if len(names) > 0 {
		b["tools"] = true
		b["device_tools"] = names
	}
	body, _ := json.Marshal(b)
	if len(body) > ticketBodyMax {
		g.rest(task, 0)
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", g.Base+"/ticket", bytes.NewReader(body))
	if err != nil {
		return nil
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Argus-Device", g.Device)
	req.Header.Set("User-Agent", brand.NAME+"-Desktop")
	hc := g.HC
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		g.rest(task, 0)
		return nil
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != 200 {
		g.rest(task, resp.StatusCode)
		return nil
	}
	if t = parseTicket(raw, len(names) > 0); t == nil || !t.covers(names) {
		g.rest(task, 0)
		return nil
	}
	g.mu.Lock()
	if g.tickets == nil {
		g.tickets = map[string]*ticket{}
	}
	g.tickets[task] = t
	g.mu.Unlock()
	return t
}

// parseTicket reads the gateway's ticket answer and the ticket's own (signed, unencrypted) payload; nil when it isn't one.
func parseTicket(raw []byte, withTools bool) *ticket {
	var a struct {
		Ticket string `json:"ticket"`
		Exp    int64  `json:"exp"`
		Task   string `json:"task"`
		Models []struct {
			Route string `json:"route"`
			P95   int    `json:"p95_ms"`
		} `json:"models"`
	}
	if json.Unmarshal(raw, &a) != nil || a.Exp <= 0 || len(a.Models) == 0 || strings.Count(a.Ticket, ".") != 1 {
		return nil
	}
	var p struct {
		Tools  []string `json:"tools"`
		Dtools []string `json:"dtools"`
	}
	pb, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(a.Ticket[:strings.IndexByte(a.Ticket, '.')], "="))
	if err != nil || json.Unmarshal(pb, &p) != nil {
		return nil
	}
	t := &ticket{token: a.Ticket, exp: time.UnixMilli(a.Exp), task: a.Task, allowed: map[string]bool{}, tools: withTools, routes: map[string]bool{}}
	for _, m := range a.Models {
		if m.Route != "" {
			t.routes[m.Route] = true
		}
	}
	for _, n := range append(p.Tools, p.Dtools...) {
		t.allowed[n] = true
	}
	for _, m := range a.Models {
		if m.P95 > 0 {
			t.p95 = time.Duration(m.P95) * time.Millisecond
			break
		}
	}
	return t
}

// directReason is " (<reason>)" from a Direct lane error body (error.reason), for the turn log.
func directReason(raw []byte) string {
	var e struct {
		Error struct {
			Reason string `json:"reason"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &e) == nil && e.Error.Reason != "" {
		return " (" + e.Error.Reason + ")"
	}
	return ""
}

func (g *Gateway) resting(task string, now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return now.Before(g.offUntil) || now.Before(g.restUntil[task])
}

// rest keeps task (every task after a 404) on the normal route for a while.
func (g *Gateway) rest(task string, code int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if code == 404 {
		g.offUntil = time.Now().Add(DirectOff)
		return
	}
	if g.restUntil == nil {
		g.restUntil = map[string]time.Time{}
	}
	g.restUntil[task] = time.Now().Add(DirectRest)
}

// noteSlow counts first-token timeouts in a row; the second rests task for DirectSlowRest. An answer resets it.
func (g *Gateway) noteSlow(task string, slow bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.slow == nil {
		g.slow = map[string]int{}
	}
	if !slow {
		delete(g.slow, task)
		return
	}
	if g.slow[task]++; g.slow[task] >= 2 {
		delete(g.slow, task)
		if g.restUntil == nil {
			g.restUntil = map[string]time.Time{}
		}
		g.restUntil[task] = time.Now().Add(DirectSlowRest)
	}
}
