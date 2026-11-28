package cloudai

// Argus Mobile parity (LiveModels.kt + ModelPick.kt):
// Fetches GET /v1/models/live from the gateway (plan-filtered, probe-verified healthy models),
// formats clean model names without ":free" or date stamps, tracks temporary failures (3m hold),
// and carries manual X-Blaze-Prefer + reasoning_effort on gateway requests.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

const (
	LiveModelsTTL   = 5 * time.Minute
	LiveModelsMax   = 6 * time.Hour
	LiveForceGap    = 5 * time.Second
	PickHoldMin     = 3 * time.Minute
	PickHoldMax     = 30 * time.Minute
	ModelsAtHeader  = "X-Blaze-Models-At"
	RouteRespHeader = "X-Blaze-Route"
)

// LiveMember is one healthy model entry returned by GET /v1/models/live.
type LiveMember struct {
	Key           string   `json:"key"`
	Name          string   `json:"name"`
	Provider      string   `json:"provider"`
	Model         string   `json:"model"`
	Route         string   `json:"route,omitempty"`
	Lanes         []string `json:"lanes,omitempty"`
	LatencyMs     int      `json:"latency_ms,omitempty"`
	Success       *float64 `json:"success,omitempty"`
	Tools         bool     `json:"tools"`
	Vision        bool     `json:"vision"`
	Efforts       []string `json:"efforts,omitempty"`
	DefaultEffort string   `json:"default_effort,omitempty"`
}

// LiveURL returns the gateway's /v1/models/live endpoint for a base like https://host/v1.
func LiveURL(base string) string {
	b := strings.TrimRight(base, "/")
	b = strings.TrimSuffix(b, "/v1")
	return b + "/v1/models/live"
}

var (
	liveAcronyms = map[string]string{
		"gpt": "GPT", "deepseek": "DeepSeek", "minimax": "MiniMax",
		"oss": "OSS", "glm": "GLM", "ai": "AI", "it": "IT", "vl": "VL", "moe": "MoE",
	}
	liveProvNames = map[string]string{
		"groq": "Groq", "cerebras": "Cerebras", "gemini": "Gemini",
		"openrouter": "OpenRouter", "infron": "Infron", "sambanova": "SambaNova",
		"cloudflare": "Cloudflare", "workers": "Cloudflare", "workers-ai": "Cloudflare",
		"mistral": "Mistral", "nvidia": "NVIDIA", "ap": "Apinex",
	}
	liveSplitRe   = regexp.MustCompile(`[-_\s]+`)
	liveDateRe    = regexp.MustCompile(`^(\d{4}|\d{6}|\d{8})$`)
	liveVersionRe = regexp.MustCompile(`^[A-Za-z]*\d{1,2}(\.\d{1,2})*$`)
	liveDigitsRe  = regexp.MustCompile(`^\d+$`)
)

// PrettyModelName formats raw gateway model ids into clean display names matching Argus Mobile:
// strips ":free", drops standalone "free" tier words and trailing date stamps, and joins
// version segments (e.g. "claude-opus-5-5" -> "Claude Opus 5.5", "deepseek-v4-1-flash-free" -> "DeepSeek V4.1 Flash").
func PrettyModelName(model string) string {
	m := strings.TrimSpace(model)
	if m == "" {
		return ""
	}
	last := m
	if idx := strings.LastIndex(last, "/"); idx >= 0 {
		last = last[idx+1:]
	}
	if strings.HasSuffix(strings.ToLower(last), ":free") {
		last = last[:len(last)-5]
	}
	raw := liveSplitRe.Split(last, -1)
	words := make([]string, 0, len(raw))
	for _, w := range raw {
		if w != "" {
			words = append(words, w)
		}
	}
	if len(words) > 1 {
		kept := words[:0]
		for _, w := range words {
			if !strings.EqualFold(w, "free") {
				kept = append(kept, w)
			}
		}
		if len(kept) > 0 {
			words = kept
		}
	}
	// Strip YYYY MM DD trailing triples (e.g. 2024-08-06).
	if len(words) > 3 {
		n := len(words)
		y, mo, d := words[n-3], words[n-2], words[n-1]
		if len(y) == 4 && len(mo) == 2 && len(d) == 2 && liveDigitsRe.MatchString(y+mo+d) {
			words = words[:n-3]
		}
	}
	for len(words) > 1 && liveDateRe.MatchString(words[len(words)-1]) {
		words = words[:len(words)-1]
	}
	// Join version runs ("claude-opus-5-5" -> "5.5", "deepseek-v4-1" -> "v4.1").
	joined := make([]string, 0, len(words))
	for _, w := range words {
		if len(joined) > 0 && len(w) <= 2 && liveDigitsRe.MatchString(w) && liveVersionRe.MatchString(joined[len(joined)-1]) {
			joined[len(joined)-1] += "." + w
		} else {
			joined = append(joined, w)
		}
	}
	for i, w := range joined {
		low := strings.ToLower(w)
		if acr, ok := liveAcronyms[low]; ok {
			joined[i] = acr
		} else if len(w) > 0 && w[0] >= 'a' && w[0] <= 'z' {
			joined[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	out := strings.Join(joined, " ")
	if out == "" {
		return m
	}
	return out
}

func prettyProvName(p string) string {
	low := strings.ToLower(strings.TrimSpace(p))
	if n, ok := liveProvNames[low]; ok {
		return n
	}
	if low == "" {
		return ""
	}
	return strings.ToUpper(low[:1]) + low[1:]
}

func validEffort(e string) string {
	switch strings.ToLower(strings.TrimSpace(e)) {
	case "low":
		return "low"
	case "medium":
		return "medium"
	case "high":
		return "high"
	default:
		return ""
	}
}

type rawLiveEntry struct {
	ID            string          `json:"id"`
	Provider      string          `json:"provider"`
	Model         string          `json:"model"`
	Route         string          `json:"route"`
	Lanes         []string        `json:"lanes"`
	LatencyMs     float64         `json:"latency_ms"`
	Success       *float64        `json:"success"`
	Tools         bool            `json:"tools"`
	Vision        bool            `json:"vision"`
	Verified      json.RawMessage `json:"verified"`
	Efforts       []string        `json:"efforts"`
	DefaultEffort string          `json:"default_effort"`
}

func verifiedCap(e rawLiveEntry, cap string, fallback bool) bool {
	if len(e.Verified) > 0 && string(e.Verified) != "null" {
		var arr []string
		if err := json.Unmarshal(e.Verified, &arr); err == nil {
			for _, x := range arr {
				if x == cap {
					return true
				}
			}
			return false
		}
		var obj map[string]bool
		if err := json.Unmarshal(e.Verified, &obj); err == nil {
			if v, ok := obj[cap]; ok {
				return v
			}
		}
	}
	return fallback
}

// ParseLiveModels parses the JSON response of GET /v1/models/live.
func ParseLiveModels(raw []byte) []LiveMember {
	var env struct {
		Data []rawLiveEntry `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil
	}
	out := make([]LiveMember, 0, len(env.Data))
	seen := make(map[string]bool, len(env.Data))
	for _, e := range env.Data {
		id := strings.TrimSpace(e.ID)
		if id == "" && e.Provider != "" && e.Model != "" {
			id = e.Provider + "/" + e.Model
		}
		cut := strings.IndexByte(id, '/')
		if cut < 1 || id == "blaze-auto" || seen[id] {
			continue
		}
		seen[id] = true
		prov := strings.TrimSpace(e.Provider)
		if prov == "" {
			prov = id[:cut]
		}
		model := strings.TrimSpace(e.Model)
		if model == "" {
			model = id[cut+1:]
		}
		var efforts []string
		for _, ef := range e.Efforts {
			if v := validEffort(ef); v != "" {
				efforts = append(efforts, v)
			}
		}
		ms := int(e.LatencyMs)
		if ms < 0 {
			ms = 0
		}
		out = append(out, LiveMember{
			Key:           id,
			Name:          PrettyModelName(model),
			Provider:      prettyProvName(prov),
			Model:         model,
			Route:         strings.TrimSpace(e.Route),
			Lanes:         e.Lanes,
			LatencyMs:     ms,
			Success:       e.Success,
			Tools:         verifiedCap(e, "tools", e.Tools),
			Vision:        verifiedCap(e, "vision", e.Vision),
			Efforts:       efforts,
			DefaultEffort: validEffort(e.DefaultEffort),
		})
	}
	return out
}

// FetchLive requests GET /v1/models/live from the gateway using the signed-in bearer token.
func (g *Gateway) FetchLive(ctx context.Context) ([]LiveMember, error) {
	if g == nil {
		return nil, fmt.Errorf("gateway not configured")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", LiveURL(g.Base), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", brand.NAME+"-Desktop")
	if g.Token != nil {
		if tok := strings.TrimSpace(g.Token()); tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
	}
	hc := g.HC
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("gateway returned HTTP %d: %s", resp.StatusCode, gatewayErr(raw))
	}
	return ParseLiveModels(raw), nil
}

// ---------------- Shared cache + down tracker (Argus Mobile LiveModels.Cache + ModelPick) ----------------

type liveState struct {
	mu       sync.Mutex
	members  []LiveMember
	goodAt   time.Time
	triedAt  time.Time
	modelsAt int64
	down     map[string]time.Time
}

var liveCache = &liveState{down: map[string]time.Time{}}

// CachedLiveModels returns the currently cached live list (empty if expired past LiveModelsMax).
func CachedLiveModels() ([]LiveMember, time.Time) {
	liveCache.mu.Lock()
	defer liveCache.mu.Unlock()
	if liveCache.goodAt.IsZero() || time.Since(liveCache.goodAt) > LiveModelsMax {
		return nil, time.Time{}
	}
	return append([]LiveMember(nil), liveCache.members...), liveCache.goodAt
}

// RefreshLiveModels fetches GET /v1/models/live when stale (or when force && >= LiveForceGap since last try).
func RefreshLiveModels(ctx context.Context, gw *Gateway, force bool) ([]LiveMember, time.Time, error) {
	now := time.Now()
	liveCache.mu.Lock()
	due := liveCache.triedAt.IsZero() || now.Sub(liveCache.triedAt) >= LiveModelsTTL
	if force && (liveCache.triedAt.IsZero() || now.Sub(liveCache.triedAt) >= LiveForceGap) {
		due = true
	}
	if !due {
		out := append([]LiveMember(nil), liveCache.members...)
		at := liveCache.goodAt
		liveCache.mu.Unlock()
		return out, at, nil
	}
	liveCache.triedAt = now
	liveCache.mu.Unlock()

	list, err := gw.FetchLive(ctx)
	liveCache.mu.Lock()
	defer liveCache.mu.Unlock()
	if err == nil && len(list) > 0 {
		liveCache.members = list
		liveCache.goodAt = time.Now()
	}
	return append([]LiveMember(nil), liveCache.members...), liveCache.goodAt, err
}

// NoteGatewayModelsAt invalidates the TTL when the gateway's X-Blaze-Models-At header advances.
func NoteGatewayModelsAt(headerVal string) {
	ms, err := strconv.ParseInt(strings.TrimSpace(headerVal), 10, 64)
	if err != nil || ms <= 0 {
		return
	}
	liveCache.mu.Lock()
	defer liveCache.mu.Unlock()
	if ms <= liveCache.modelsAt {
		return
	}
	first := liveCache.modelsAt == 0
	liveCache.modelsAt = ms
	if first && len(liveCache.members) > 0 && time.Since(liveCache.triedAt) < LiveModelsTTL {
		return
	}
	liveCache.triedAt = time.Time{}
}

// MarkModelFailed marks a picked model temporarily unavailable after a miss or gateway fallback.
func MarkModelFailed(key string) {
	key = strings.TrimSpace(key)
	if key == "" {
		return
	}
	liveCache.mu.Lock()
	liveCache.down[key] = time.Now()
	liveCache.mu.Unlock()
}

// IsModelDown reports whether key is currently held down after a recent failure.
func IsModelDown(key string) bool {
	liveCache.mu.Lock()
	defer liveCache.mu.Unlock()
	at, ok := liveCache.down[key]
	if !ok {
		return false
	}
	if time.Since(at) < PickHoldMin {
		return true
	}
	if (!liveCache.goodAt.IsZero() && liveCache.goodAt.After(at)) || time.Since(at) >= PickHoldMax {
		delete(liveCache.down, key)
		return false
	}
	return true
}

// DownModelKeys returns all keys currently marked failing.
func DownModelKeys() []string {
	liveCache.mu.Lock()
	defer liveCache.mu.Unlock()
	var out []string
	for k, at := range liveCache.down {
		if time.Since(at) < PickHoldMin || ((liveCache.goodAt.IsZero() || !liveCache.goodAt.After(at)) && time.Since(at) < PickHoldMax) {
			out = append(out, k)
		} else {
			delete(liveCache.down, k)
		}
	}
	return out
}

// ResetLiveCache clears cached live models and down markers (used in tests and sign-out).
func ResetLiveCache() {
	liveCache.mu.Lock()
	liveCache.members = nil
	liveCache.goodAt = time.Time{}
	liveCache.triedAt = time.Time{}
	liveCache.modelsAt = 0
	liveCache.down = map[string]time.Time{}
	liveCache.mu.Unlock()
}

// ---------------- Manual Pick context propagation ----------------

type ManualPick struct {
	Prefer string
	Effort string
}

type manualPickKey struct{}

// WithManualPick attaches a user-picked gateway route and optional reasoning effort to ctx.
func WithManualPick(ctx context.Context, prefer, effort string) context.Context {
	return context.WithValue(ctx, manualPickKey{}, ManualPick{Prefer: strings.TrimSpace(prefer), Effort: validEffort(effort)})
}

// ManualPickFrom reads the manual pick attached to ctx, if any.
func ManualPickFrom(ctx context.Context) ManualPick {
	p, _ := ctx.Value(manualPickKey{}).(ManualPick)
	return p
}

// ResolveManualPick checks whether the user's saved pick is healthy and fits this call's
// tool & vision requirements, returning the X-Blaze-Prefer key and reasoning_effort to send.
func ResolveManualPick(key, effort string, needTools, needVision bool) (string, string) {
	key = strings.TrimSpace(key)
	if key == "" || IsModelDown(key) {
		return "", ""
	}
	list, _ := CachedLiveModels()
	if len(list) == 0 {
		// No live list yet (e.g. cold launch): still honor the user's pick until the list says otherwise.
		return key, validEffort(effort)
	}
	var m *LiveMember
	for i := range list {
		if list[i].Key == key {
			m = &list[i]
			break
		}
	}
	if m == nil {
		return "", ""
	}
	if needTools && !m.Tools {
		return "", ""
	}
	if needVision && !m.Vision {
		return "", ""
	}
	eff := ""
	if len(m.Efforts) > 0 {
		want := validEffort(effort)
		for _, e := range m.Efforts {
			if e == want {
				eff = e
				break
			}
		}
		if eff == "" && m.DefaultEffort != "" {
			for _, e := range m.Efforts {
				if e == m.DefaultEffort {
					eff = e
					break
				}
			}
		}
	}
	return m.Key, eff
}

func hasNonPrivateImage(msgs []llm.Message) bool {
	for _, m := range msgs {
		for _, a := range m.Attach {
			if a.Kind == "image" && !a.Private {
				return true
			}
		}
	}
	return false
}
