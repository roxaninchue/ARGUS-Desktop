// Package llm talks to any OpenAI-compatible chat endpoint with streaming and
// tool calls, and routes each turn across the user's models (see router.go).
package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
	// Provider extras that must be sent back unchanged (Gemini 3 thought signatures live here).
	ExtraContent json.RawMessage `json:"extra_content,omitempty"`
}

type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
	Attach     []Attach   `json:"attach,omitempty"` // what the user attached (attach.go); images are sent as image parts
	// From names who wrote a user-role message the person didn't type: "agent" (a background agent's report),
	// "job" (a finished job), "autopilot", "main_agent". Empty is the person. Never sent to a provider (wire).
	From string `json:"from,omitempty"`
}

// ByPerson says whether m is a message the person typed (Argus_Loop.md Invariant 1: only they instruct).
func (m Message) ByPerson() bool { return m.Role == "user" && m.From == "" }

type Tool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		Parameters  map[string]any `json:"parameters"`
	} `json:"function"`
}

type Usage struct {
	Prompt     int `json:"prompt_tokens"`
	Completion int `json:"completion_tokens"`
}

type Result struct {
	Text      string
	ToolCalls []ToolCall
	Route     string // "Groq · model"
	Provider  string
	Model     string
	Note      string // e.g. "Gemini was rate limited, Groq answered"
	Keyless   bool   // answered by the keyless model, without tools
	Usage     *Usage
	Headers   map[string]string // x-ratelimit-* of the reply
	Repairs   []string          // what the tool-call gatekeeper fixed
	Finish    string            // the provider's finish_reason: "stop", "length", "tool_calls"…
	Cut       bool              // the stream broke off before the reply ended
}

// Truncated reports a reply the model didn't get to finish: it hit its output-token
// limit, or the stream broke off. The app offers Continue for these.
func (r *Result) Truncated() bool {
	return r != nil && (r.Cut || r.Finish == "length" || r.Finish == "max_tokens")
}

type HTTPError struct {
	Code       int
	Body       string
	RetryAfter int // seconds, from the Retry-After header
}

func (e *HTTPError) Error() string { return fmt.Sprintf("HTTP %d: %s", e.Code, e.Body) }

var client = &http.Client{Transport: &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	TLSHandshakeTimeout:   15 * time.Second,
	ResponseHeaderTimeout: 120 * time.Second,
	IdleConnTimeout:       90 * time.Second,
	MaxIdleConnsPerHost:   4,
}}

// stallTimeout is the longest wait for the next streamed output (text, reasoning, a tool call, the finish) before
// giving up. It stays long: a model can think for minutes before its first word, with only keep-alives meanwhile.
var stallTimeout = 120 * time.Second

// quietTimeout is how long a reply that has started may send nothing at all, not even a keep-alive, before it is
// taken for dead (15 Dec 2026: a Wi-Fi drop left a reply half-streamed and it took the full stallTimeout to
// retry; a dropped connection sends no bytes, while a model that pauses mid-reply still streams reasoning or pings).
var quietTimeout = 40 * time.Second

// streamWatchdog cancels a stream (stop, with the wait that ran out) when no output came for stallTimeout, or, once
// output has started, no bytes at all came for quietTimeout. alive is output, heard is any bytes read off the wire.
func streamWatchdog(ctx context.Context, stop func(waited time.Duration), alive, heard <-chan struct{}) {
	stall := time.NewTimer(stallTimeout)
	defer stall.Stop()
	quiet := time.NewTimer(quietTimeout)
	quiet.Stop() // armed by the first output: before it a model may think in silence
	defer quiet.Stop()
	started := false
	reset := func(t *time.Timer, d time.Duration) {
		if !t.Stop() {
			select {
			case <-t.C:
			default:
			}
		}
		t.Reset(d)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-alive:
			started = true
			reset(stall, stallTimeout)
			reset(quiet, quietTimeout)
		case <-heard:
			if started {
				reset(quiet, quietTimeout)
			}
		case <-stall.C:
			stop(stallTimeout)
			return
		case <-quiet.C:
			stop(quietTimeout)
			return
		}
	}
}

// heardReader signals heard (without blocking) each time bytes come off the wire.
type heardReader struct {
	r     io.Reader
	heard chan<- struct{}
}

func (h heardReader) Read(p []byte) (int, error) {
	n, err := h.r.Read(p)
	if n > 0 {
		select {
		case h.heard <- struct{}{}:
		default:
		}
	}
	return n, err
}

// GatewayHeaders and GatewayServed connect a request to the app's own gateway with the turn it belongs to
// (internal/cloudai sets them). GatewayHeaders adds the turn's headers (its id and the model it prefers);
// GatewayServed reads which model answered. Nil hooks leave the request as it is.
var (
	GatewayHeaders func(ctx context.Context, h http.Header)
	GatewayServed  func(ctx context.Context, h http.Header)
)

// AuthHeaders for a provider's key.
func AuthHeaders(pid, key string) map[string]string {
	h := map[string]string{}
	for k, v := range config.ServiceHeaders(pid) { // 0.39.0: a user service's own headers
		h[k] = v
	}
	if key == "" {
		return h
	}
	h["Authorization"] = "Bearer " + key
	if pid == "anthropic" {
		h["x-api-key"] = key
		h["anthropic-version"] = "2023-06-01"
	}
	return h
}

// emptyRetry is how long Chat waits before sending again after an empty 503 (see Chat).
var emptyRetry = []time.Duration{300 * time.Millisecond, 900 * time.Millisecond}

// gatewayRetry is how long Chat waits before sending a gateway 502/503/504 with a body once more (see Chat).
var gatewayRetry = 1500 * time.Millisecond

// Chat does one streamed completion against one provider/model.
func Chat(ctx context.Context, p config.Provider, key, model string, msgs []Message, tools []Tool, onText func(string)) (*Result, error) {
	if config.IsHarness(p.ID) {
		return harnessChat(ctx, p, model, msgs, tools, onText)
	}
	if strings.TrimSpace(p.BaseURL) == "" {
		return nil, &HTTPError{Code: 0, Body: "no service address set for " + p.Name}
	}
	if model == "" {
		return nil, &HTTPError{Code: 404, Body: "no model chosen for " + p.Name}
	}
	if owner := KeyOwner(key); owner != "" && owner != p.ID && !config.IsCustom(p.ID) && !config.Keyless(p.ID) {
		return nil, &HTTPError{Code: 401, Body: fmt.Sprintf("the key saved under %s is a %s key", p.Name, config.Name(owner))}
	}
	body := map[string]any{"model": model, "messages": wire(KeepRecentImages(msgs, 3), Info(p.ID, model).Vision, IsLocal(p)), "stream": true}
	if len(tools) > 0 {
		body["tools"] = AdaptTools(tools, p.ID)
		body["tool_choice"] = ToolChoice(ctx)
	}
	b, _ := json.Marshal(body)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var resp *http.Response
	var err error
	gatewayRetried := false
	for try := 0; ; try++ {
		var req *http.Request
		req, err = http.NewRequestWithContext(ctx, "POST", strings.TrimRight(p.BaseURL, "/")+"/chat/completions", bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "text/event-stream")
		for k, v := range AuthHeaders(p.ID, key) {
			req.Header.Set(k, v)
		}
		if p.ID == config.ArgusID && GatewayHeaders != nil {
			GatewayHeaders(ctx, req.Header) // the turn's pin: every step of one turn asks for the same model
		}
		if p.ID == "openrouter" {
			req.Header.Set("HTTP-Referer", "https://blazeinchue.pages.dev")
			req.Header.Set("X-Title", brand.NAME+" Desktop")
		}
		resp, err = client.Do(req)
		if err != nil {
			return nil, err
		}
		// Unreleased (plan step 5, 4 Dec 2026): about 1 in 10 gateway calls came back 503 with an empty body in under a
		// second: Cloudflare ending the Worker at its CPU limit (exceededCpu) before the gateway answered, so no model
		// was asked. That is safe to send again; a 503 with a body is the gateway's own answer and is left alone.
		// Benchmark 2026-12-15 #15: the gateway also answered 503 with a body ("models busy") in 3 of 18 runs, and each
		// failed its turn. A 502, 503 or 504 from the app's own gateway is sent once more after a short pause.
		wait := time.Duration(0)
		if resp.StatusCode == http.StatusServiceUnavailable && resp.ContentLength == 0 && try < len(emptyRetry) {
			wait = emptyRetry[try]
		} else if p.ID == config.ArgusID && !gatewayRetried && (resp.StatusCode == http.StatusBadGateway || resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusGatewayTimeout) {
			gatewayRetried, wait = true, gatewayRetry
		}
		if wait == 0 {
			break
		}
		resp.Body.Close()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
	defer resp.Body.Close()
	hdr := rateHeaders(resp.Header)
	if p.ID == config.ArgusID && GatewayServed != nil && resp.StatusCode < 300 {
		GatewayServed(ctx, resp.Header) // the model that answered, so the turn's next steps prefer it
	}
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8000))
		ra, _ := strconv.Atoi(strings.TrimSpace(resp.Header.Get("Retry-After")))
		return &Result{Headers: hdr}, &HTTPError{resp.StatusCode, cleanErr(string(raw)), ra}
	}
	// Watchdog: a stream that goes quiet for too long is cancelled.
	alive, heard := make(chan struct{}, 1), make(chan struct{}, 1)
	var waited atomic.Int64
	go streamWatchdog(ctx, func(d time.Duration) { waited.Store(int64(d)); cancel() }, alive, heard)
	stream := io.Reader(heardReader{resp.Body, heard})
	tick := func() {
		select {
		case alive <- struct{}{}:
		default:
		}
	}
	var res *Result
	if strings.Contains(resp.Header.Get("Content-Type"), "event-stream") || !strings.Contains(resp.Header.Get("Content-Type"), "json") {
		res, err = ParseStreamCalls(stream, onText, ToolDeltaFrom(ctx), tick)
	} else {
		res, err = parseWhole(stream, onText)
	}
	if res != nil {
		res.Headers = hdr
	}
	if err != nil && ctx.Err() != nil && errors.Is(err, context.Canceled) {
		d := time.Duration(waited.Load())
		if d == 0 {
			d = stallTimeout
		}
		return res, &HTTPError{Code: 0, Body: "stopped sending (no data for " + d.String() + ")"}
	}
	return res, err
}

func rateHeaders(h http.Header) map[string]string {
	out := map[string]string{}
	for k, v := range h {
		lk := strings.ToLower(k)
		if strings.Contains(lk, "ratelimit") && len(v) > 0 {
			out[lk] = v[0]
		}
	}
	return out
}

// ---------------- stream parsing ----------------

type rawCall struct {
	Index    *int            `json:"index"`
	ID       string          `json:"id"`
	Type     string          `json:"type"`
	Function json.RawMessage `json:"function"`
	Name     string          `json:"name"`      // a few servers put these at the top level
	Args     json.RawMessage `json:"arguments"` // ditto
	Extra    json.RawMessage `json:"extra_content"`
}

type rawFn struct {
	Name *string         `json:"name"`
	Args json.RawMessage `json:"arguments"`
}

// argText turns an arguments field (a JSON string, an object, or null) into text.
func argText(r json.RawMessage) string {
	t := bytes.TrimSpace(r)
	if len(t) == 0 || string(t) == "null" {
		return ""
	}
	if t[0] == '"' {
		var s string
		if json.Unmarshal(t, &s) == nil {
			return s
		}
		return ""
	}
	return string(t) // an object sent as-is (some Gemini/Ollama replies)
}

type accCall struct {
	id, name string
	args     strings.Builder
	extra    json.RawMessage
}

// streamAcc stitches streamed tool-call fragments back together.
//
// Providers disagree on how they stream calls. OpenAI sends the id + name once,
// then argument fragments under the same index. Gemini's OpenAI layer sends each
// call whole in its own chunk, often every one with index 0 or no index at all,
// sometimes with arguments as an object. So a fragment that brings a new id, or
// a name for a slot whose call already has a name and complete arguments, starts
// a new call instead of being glued onto the previous one.
type streamAcc struct {
	calls  []*accCall
	slotOf map[int]int
}

func (s *streamAcc) add(pos int, rc rawCall) int {
	if s.slotOf == nil {
		s.slotOf = map[int]int{}
	}
	idx := pos
	if rc.Index != nil {
		idx = *rc.Index
	}
	var fn rawFn
	if len(rc.Function) > 0 {
		_ = json.Unmarshal(rc.Function, &fn)
	}
	name := ""
	if fn.Name != nil {
		name = *fn.Name
	} else if rc.Name != "" {
		name = rc.Name
	}
	argsRaw := fn.Args
	if len(argsRaw) == 0 {
		argsRaw = rc.Args
	}
	args := argText(argsRaw)

	slot, ok := s.slotOf[idx]
	if ok {
		cur := s.calls[slot]
		idChanged := rc.ID != "" && cur.id != "" && rc.ID != cur.id
		nameRestart := name != "" && cur.name != "" && completeJSON(cur.args.String())
		if idChanged || nameRestart {
			ok = false
		}
	} else if rc.Index == nil && rc.ID == "" && name == "" && len(s.calls) > 0 {
		// An index-less continuation fragment: it belongs to the last call.
		slot, ok = len(s.calls)-1, true
	}
	if !ok {
		slot = len(s.calls)
		s.calls = append(s.calls, &accCall{})
		s.slotOf[idx] = slot
	}
	c := s.calls[slot]
	if rc.ID != "" {
		c.id = rc.ID
	}
	// Some servers repeat the full name on every fragment; don't double it.
	if name != "" && name != c.name {
		c.name += name
	}
	c.args.WriteString(args)
	if len(rc.Extra) > 0 && string(rc.Extra) != "null" {
		c.extra = append(json.RawMessage(nil), rc.Extra...)
	}
	return slot
}

// calls returns the stitched calls. Calls without a name are dropped here; argument
// repair and name resolution happen in NormalizeCalls.
func (s *streamAcc) result() []ToolCall {
	var out []ToolCall
	seen := map[string]bool{}
	for i, c := range s.calls {
		if strings.TrimSpace(c.name) == "" {
			continue
		}
		var tc ToolCall
		tc.Type = "function"
		tc.ID = c.id
		if tc.ID == "" {
			tc.ID = fmt.Sprintf("call_%d", i)
		}
		if seen[tc.ID] {
			tc.ID = fmt.Sprintf("%s_%d", tc.ID, i)
		}
		seen[tc.ID] = true
		tc.Function.Name = strings.TrimSpace(c.name)
		tc.Function.Arguments = c.args.String()
		tc.ExtraContent = c.extra
		out = append(out, tc)
	}
	return out
}

type chunk struct {
	Choices []struct {
		Delta        *delta  `json:"delta"`
		Message      *delta  `json:"message"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *Usage          `json:"usage"`
	Error json.RawMessage `json:"error"`
}

type delta struct {
	Content   *string         `json:"content"`
	ToolCalls json.RawMessage `json:"tool_calls"`
}

// ParseStream reads an SSE chat stream. tick (optional) is called on every line.
func ParseStream(r io.Reader, onText func(string), tick func()) (*Result, error) {
	return ParseStreamCalls(r, onText, nil, tick)
}

// ToolDelta sees a tool call while it streams: its slot (0, 1, … in the order calls began), its name so far and its
// arguments so far (raw JSON text, usually incomplete). It is called after every fragment that touched the call.
type ToolDelta func(slot int, name, args string)

type toolDeltaKey struct{}

// WithToolDelta carries f to the stream parser of every model call made with ctx (direct and gateway).
func WithToolDelta(ctx context.Context, f ToolDelta) context.Context {
	if f == nil {
		return ctx
	}
	return context.WithValue(ctx, toolDeltaKey{}, f)
}

// ToolDeltaFrom is the ToolDelta ctx carries, or nil.
func ToolDeltaFrom(ctx context.Context) ToolDelta {
	if ctx == nil {
		return nil
	}
	f, _ := ctx.Value(toolDeltaKey{}).(ToolDelta)
	return f
}

// ParseStreamCalls is ParseStream that also reports each tool call's arguments as they stream (onCall may be nil).
func ParseStreamCalls(r io.Reader, onText func(string), onCall ToolDelta, tick func()) (*Result, error) {
	res := &Result{}
	acc := &streamAcc{}
	var text strings.Builder
	sawDone := false
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue // keep-alive comments and blank lines are not progress (live 0.19.14: a
			// stream that only pinged kept a turn waiting for minutes)
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			sawDone = true
			break
		}
		var ch chunk
		if json.Unmarshal([]byte(data), &ch) != nil {
			continue
		}
		if tick != nil && chunkProgress(ch, data) {
			tick() // only real output resets the stall watchdog, never an empty heartbeat chunk
		}
		if len(ch.Error) > 0 && string(ch.Error) != "null" {
			msg := cleanErr(`{"error":` + string(ch.Error) + `}`)
			code := 500
			var e struct {
				Code any `json:"code"`
			}
			if json.Unmarshal(ch.Error, &e) == nil {
				switch v := e.Code.(type) {
				case float64:
					code = int(v)
				case string:
					if n, err := strconv.Atoi(v); err == nil {
						code = n
					}
				}
			}
			if code < 400 {
				code = 500
			}
			return res, &HTTPError{Code: code, Body: msg}
		}
		if ch.Usage != nil {
			res.Usage = ch.Usage
		}
		for _, c := range ch.Choices {
			if c.FinishReason != nil && *c.FinishReason != "" {
				res.Finish = *c.FinishReason
			}
			d := c.Delta
			if d == nil {
				d = c.Message
			}
			if d == nil {
				continue
			}
			if d.Content != nil && *d.Content != "" {
				text.WriteString(*d.Content)
				if onText != nil {
					onText(*d.Content)
				}
			}
			if len(d.ToolCalls) > 0 && string(d.ToolCalls) != "null" {
				// Decode element by element so one odd fragment never drops the whole chunk.
				var arr []json.RawMessage
				if json.Unmarshal(d.ToolCalls, &arr) != nil {
					continue
				}
				for i, el := range arr {
					var rc rawCall
					if json.Unmarshal(el, &rc) != nil {
						continue
					}
					slot := acc.add(i, rc)
					if onCall != nil && slot >= 0 && slot < len(acc.calls) {
						c := acc.calls[slot]
						onCall(slot, c.name, c.args.String())
					}
				}
			}
		}
	}
	err := sc.Err()
	res.Text = text.String()
	res.ToolCalls = acc.result()
	// 0.24.2: a stream that ends with neither a finish_reason nor [DONE] never finished either (the gateway gave up
	// on a silent model, or a connection closed early). It used to count as a whole reply: "Let me create the" became
	// the answer and the turn ended there.
	unfinished := err == nil && !sawDone && res.Finish == "" && (res.Text != "" || len(res.ToolCalls) > 0)
	if (err != nil && !errors.Is(err, io.EOF)) || unfinished {
		if res.Text == "" && len(res.ToolCalls) == 0 {
			return nil, err
		}
		// Cut off mid-stream: keep what arrived, but a half-written call is not safe to run.
		res.Cut = true
		var keep []ToolCall
		for _, c := range res.ToolCalls {
			if completeJSON(c.Function.Arguments) || strings.TrimSpace(c.Function.Arguments) == "" {
				keep = append(keep, c)
			}
		}
		res.ToolCalls = keep
	}
	return res, nil
}

// chunkProgress is a stream chunk that carries output: text, a tool call, a finish, usage, an
// error or reasoning. An empty delta ({"delta":{}}) or a role-only one is a heartbeat.
func chunkProgress(ch chunk, raw string) bool {
	if ch.Usage != nil || (len(ch.Error) > 0 && string(ch.Error) != "null") || strings.Contains(raw, `"reasoning`) {
		return true
	}
	for _, c := range ch.Choices {
		if c.FinishReason != nil && *c.FinishReason != "" {
			return true
		}
		d := c.Delta
		if d == nil {
			d = c.Message
		}
		if d != nil && ((d.Content != nil && *d.Content != "") || (len(d.ToolCalls) > 0 && string(d.ToolCalls) != "null")) {
			return true
		}
	}
	return false
}

func parseWhole(r io.Reader, onText func(string)) (*Result, error) {
	raw, err := io.ReadAll(io.LimitReader(r, 32<<20))
	if err != nil {
		return nil, err
	}
	// Re-use the stream parser by wrapping the single object as one SSE event.
	return ParseStream(strings.NewReader("data: "+string(bytes.ReplaceAll(raw, []byte("\n"), nil))+"\n"), onText, nil)
}

func cleanErr(s string) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(s), &e) == nil && e.Error.Message != "" {
		return e.Error.Message
	}
	var arr []struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(s), &arr) == nil && len(arr) > 0 && arr[0].Error.Message != "" {
		return arr[0].Error.Message
	}
	var e2 struct {
		Error string `json:"error"`
	}
	if json.Unmarshal([]byte(s), &e2) == nil && e2.Error != "" {
		return e2.Error
	}
	if len(s) > 300 {
		s = s[:300]
	}
	return strings.TrimSpace(s)
}

// KeyOwner names the provider a key belongs to when its prefix is unmistakable.
func KeyOwner(key string) string {
	k := strings.TrimSpace(key)
	switch {
	case strings.HasPrefix(k, "sk-argus-"):
		return config.ArgusID
	case strings.HasPrefix(k, "nvapi-"):
		return "nvidia"
	case strings.HasPrefix(k, "gsk_"):
		return "groq"
	case strings.HasPrefix(k, "sk-or-"):
		return "openrouter"
	case strings.HasPrefix(k, "AIza"):
		return "gemini"
	case strings.HasPrefix(k, "sk-ant-"):
		return "anthropic"
	case strings.HasPrefix(k, "xai-"):
		return "xai"
	case strings.HasPrefix(k, "csk-"):
		return "cerebras"
	}
	return ""
}
