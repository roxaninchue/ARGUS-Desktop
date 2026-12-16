package llm

// Fitting a request into the model's context window (2026-12-13: a long chat on the Argus key's "3.8" group hit the
// provider's max input tokens and the turn ended in an error). The chat sent its whole history every step, counted
// against nothing, and the recovery it had (shrink on TooLarge) never fired: the router hands back a *RouteError, and
// TooLarge only knew a bare *HTTPError and a few wordings ("max input tokens", Gemini's "exceeds the maximum number of
// tokens allowed" and Anthropic's "prompt is too long" were not among them). Now:
//
//   - WindowFor is the window of the model the request is actually going to (the chat's pick, or Auto's first
//     target), a window learned from an earlier overflow when there is one, and DefaultWindow when nothing knows.
//   - EstTokens counts everything that goes out: the system messages, every message, tool calls, the tool schemas
//     and pictures, at a cautious 3.2 characters a token.
//   - Fit trims a request to a budget before each model call, the least valuable first: old tool output, then the
//     oldest whole turns (never splitting a call from its result), then the current turn's own long results. The
//     newest user message and the step in progress always stay. The history itself is never changed.
//   - On an overflow, LimitFrom reads the real limit from the provider's message and Learn keeps it, so the retry and
//     every later turn fit the model that answered.

import (
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

// DefaultWindow is the window assumed when nothing says what the model takes (a gateway group, a new model).
// Gateway groups fail over across providers whose windows run from 128k to 1M, so this is the common floor.
const DefaultWindow = 128000

// tooLargeWords are the ways providers and gateways say the request is longer than the model takes.
var tooLargeWords = []string{"too large", "context length", "context_length", "maximum context", "too many tokens",
	"reduce the length", "request too large", "context window", "context_window", "prompt is too long", "input is too long",
	"input too long", "max input tokens", "max_input_tokens", "maximum input", "input token count", "too many input tokens",
	"exceeds the maximum number of tokens", "exceeds the token limit", "token limit exceeded", "prompt too long"}

// tooLargeBody is true when a provider's message says the request was too long.
func tooLargeBody(code int, body string) bool {
	if code == 413 {
		return true
	}
	low := strings.ToLower(body)
	for _, s := range tooLargeWords {
		if strings.Contains(low, s) {
			return true
		}
	}
	return tokensOverLimit(code, low)
}

// Benchmark 2026-12-15 #11: a turn failed with a 400 for 56,561 prompt tokens against a model with a 32,768 limit, in
// wording none of tooLargeWords had, so the turn was not fitted again. A request error that names tokens, a limit
// word and two sizes, the larger one first-or-last, is taken as an overflow too. A rate limit (tokens per minute) is not.
var limitWordRe = regexp.MustCompile(`limit|max|exceed|<=|too long|too large|too many|longer than|allowed|against|greater than|more than|at most|accepts|up to`)

// replyTokensRe is a number given for the reply's length (max_new_tokens 1024), which is not the model's limit.
var replyTokensRe = regexp.MustCompile("(?i)\\d[\\d,_]*\\s*[`'\"]?(?:max_new_tokens|max_tokens|max_completion_tokens|completion tokens|output tokens)|(?:max_new_tokens|max_tokens|max_completion_tokens)[`'\"]?\\s*(?:=|:|of|is)?\\s*\\d[\\d,_]*")
var rateWordRe = regexp.MustCompile(`per (minute|min|day|hour)|rate.?limit|\btpm\b|\brpm\b|quota|tokens/min`)

func tokensOverLimit(code int, low string) bool {
	if code == 429 || code == 402 || (code != 0 && code != 400 && code != 422) {
		return false
	}
	if !strings.Contains(low, "token") || !limitWordRe.MatchString(low) || rateWordRe.MatchString(low) {
		return false
	}
	n := 0
	for _, m := range numRe.FindAllString(low, -1) {
		if v, e := strconv.Atoi(strings.NewReplacer(",", "", "_", "").Replace(m)); e == nil && v >= 1024 && v <= 20_000_000 {
			n++
		}
	}
	return n >= 2
}

// TooLarge is true when the request was too big for the model or the plan: a provider's own error, or a routed
// request a model refused as too long.
func TooLarge(err error) bool {
	if err == nil {
		return false
	}
	var he *HTTPError
	if errors.As(err, &he) {
		return tooLargeBody(he.Code, he.Body)
	}
	var re *RouteError
	if errors.As(err, &re) {
		// Any model that refused it as too long: a smaller request is worth one more try (the others failed for
		// reasons of their own, and the router passes over those again).
		for _, f := range re.Failures {
			if f.large || tooLargeBody(f.Code, f.Raw) {
				return true
			}
		}
	}
	return false
}

var numRe = regexp.MustCompile(`\d[\d,_]{2,}`)

// LimitFrom is the model's input limit in tokens as an overflow message states it (0 = it doesn't). Providers name
// both the limit and the request's size ("1200000 exceeds the maximum ... (1048576)", "maximum context length is
// 128000 tokens ... resulted in 130000"), and the limit is the smaller one.
func LimitFrom(err error) int {
	if !TooLarge(err) {
		return 0
	}
	var bodies []string
	var he *HTTPError
	var re *RouteError
	switch {
	case errors.As(err, &he):
		bodies = []string{he.Body}
	case errors.As(err, &re):
		for _, f := range re.Failures {
			if f.large {
				bodies = append(bodies, f.body) // the whole message: Raw is cut at 300 characters
			} else if tooLargeBody(f.Code, f.Raw) {
				bodies = append(bodies, f.Raw)
			}
		}
	}
	best := 0
	for _, b := range bodies {
		b = replyTokensRe.ReplaceAllString(b, "")
		var nums []int
		for _, m := range numRe.FindAllString(b, -1) {
			n, e := strconv.Atoi(strings.NewReplacer(",", "", "_", "").Replace(m))
			if e == nil && n >= 1024 && n <= 20_000_000 {
				nums = append(nums, n)
			}
		}
		if len(nums) == 0 {
			continue
		}
		sort.Ints(nums)
		if len(nums) == 1 && !strings.Contains(strings.ToLower(b), "max") && !strings.Contains(strings.ToLower(b), "limit") {
			continue // one number that may be the request's size
		}
		if best == 0 || nums[0] < best {
			best = nums[0]
		}
	}
	return best
}

var learned struct {
	mu sync.Mutex
	m  map[string]int
}

// targetKey names where cfg sends a request: the picked model, or Auto.
func targetKey(cfg *config.Config) string {
	if cfg == nil || cfg.Default == nil {
		return "auto"
	}
	return cfg.Default.Provider + "/" + cfg.Default.Model
}

// Learn keeps limit as the most cfg's model takes (from an overflow message); it only ever lowers it.
func Learn(cfg *config.Config, limit int) {
	if limit <= 0 {
		return
	}
	learned.mu.Lock()
	defer learned.mu.Unlock()
	if learned.m == nil {
		learned.m = map[string]int{}
	}
	k := targetKey(cfg)
	if old := learned.m[k]; old == 0 || limit < old {
		learned.m[k] = limit
	}
}

// WindowFor is the context window of the model cfg sends to: a learned limit first, then the picked model's (or
// Auto's first target's) catalog window, then DefaultWindow.
func WindowFor(cfg *config.Config, needTools bool) int {
	learned.mu.Lock()
	l := learned.m[targetKey(cfg)]
	learned.mu.Unlock()
	w := 0
	if cfg != nil {
		if cfg.Default != nil {
			w = Info(cfg.Default.Provider, ResolveModel(cfg.Default.Provider, cfg.Default.Model)).Context
		} else if ts := Targets(cfg, needTools); len(ts) > 0 {
			w = Info(ts[0].Provider, ts[0].Model).Context
		}
	}
	if w <= 0 {
		w = DefaultWindow
	}
	if l > 0 && l < w {
		w = l
	}
	return w
}

// BudgetFor is how many input tokens a request to a window of w may use: room left for the reply (an eighth, at
// most 8k) and a tenth kept back for the estimate being off.
func BudgetFor(w int) int {
	if w <= 0 {
		w = DefaultWindow
	}
	reply := min(w/8, 8192)
	return (w - reply) * 9 / 10
}

// EstTokens is a cautious estimate of a request's input tokens: everything that goes out, 3.2 characters a token.
func EstTokens(msgs []Message, tools []Tool) int {
	n := 0
	for _, m := range msgs {
		n += msgChars(m)
	}
	if len(tools) > 0 {
		b, _ := json.Marshal(tools)
		n += len(b)
	}
	return n*10/32 + 16
}

func msgChars(m Message) int {
	n := len(m.Content) + 24 + 4000*imageCount(m)
	for _, c := range m.ToolCalls {
		n += len(c.Function.Name) + len(c.Function.Arguments) + 32
	}
	return n
}

// FitNote is added to the last system message when older turns were left out.
const FitNote = "\nSome earlier messages of this chat were left out of this request to fit the model's context window. If something from earlier matters, say so or look it up again rather than guessing."

// clipMid keeps the start and end of s within about n characters.
func clipMid(s string, n int) string {
	if len(s) <= n || n < 200 {
		return s
	}
	head := n * 2 / 3
	tail := n - head
	return s[:head] + "\n…[" + strconv.Itoa(len(s)-head-tail) + " characters left out to fit the model's context; run the tool again or read the file for the rest]…\n" + s[len(s)-tail:]
}

// clipArgs shrinks a call's arguments: each long string value keeps its start and end, and the result is still a
// JSON object. Arguments that aren't a JSON object become a short note of their own.
func clipArgs(args string, n int) string {
	var m map[string]any
	if json.Unmarshal([]byte(args), &m) != nil {
		b, _ := json.Marshal(map[string]string{"note": strconv.Itoa(len(args)) + " characters of arguments left out to fit the model's context"})
		return string(b)
	}
	for k, v := range m {
		if s, ok := v.(string); ok && len(s) > n {
			m[k] = clipMid(s, n)
		}
	}
	b, err := json.Marshal(m)
	if err != nil || len(b) >= len(args) {
		b, _ = json.Marshal(map[string]string{"note": strconv.Itoa(len(args)) + " characters of arguments left out to fit the model's context"})
	}
	return string(b)
}

// Fit trims msgs so they and tools fit in budget tokens, and says whether anything was trimmed. Leading system
// messages stay. The current step (from the last user message on) is kept whole as long as anything older can go.
// Order: old tool results shrink, old turns go (whole, from the oldest, starting each cut at a user message so no
// tool result loses its call), then the current step's own long results shrink. msgs isn't modified.
func Fit(msgs []Message, tools []Tool, budget int) ([]Message, bool) {
	if budget <= 0 || EstTokens(msgs, tools) <= budget {
		return msgs, false
	}
	nsys := 0
	for nsys < len(msgs) && msgs[nsys].Role == "system" {
		nsys++
	}
	sys := append([]Message(nil), msgs[:nsys]...)
	rest := append([]Message(nil), msgs[nsys:]...)
	cur := 0 // where the current step starts: the last user message
	for i := len(rest) - 1; i >= 0; i-- {
		if rest[i].Role == "user" {
			cur = i
			break
		}
	}
	over := func() bool { return EstTokens(append(append([]Message(nil), sys...), rest...), tools) > budget }
	// 1. Old tool output shrinks to its start and end.
	for i := 0; i < cur && over(); i++ {
		if rest[i].Role == "tool" && len(rest[i].Content) > 1500 {
			rest[i].Content = clipMid(rest[i].Content, 1500)
		}
	}
	// 2. The oldest whole turns go.
	dropped := false
	for cur > 0 && over() {
		next := 1
		for next < cur && rest[next].Role != "user" {
			next++
		}
		rest = rest[next:]
		cur -= next
		dropped = true
	}
	// 3. The current step's long results (and long messages) shrink, the biggest first.
	for _, lim := range []int{12000, 4000, 1500} {
		if !over() {
			break
		}
		idx := make([]int, 0, len(rest))
		for i := range rest {
			idx = append(idx, i)
		}
		sort.Slice(idx, func(a, b int) bool { return len(rest[idx[a]].Content) > len(rest[idx[b]].Content) })
		for _, i := range idx {
			if !over() {
				break
			}
			if len(rest[i].Content) > lim && (rest[i].Role == "tool" || i != cur) {
				rest[i].Content = clipMid(rest[i].Content, lim)
			}
		}
	}
	// 3b. A long agent turn (16 Dec 2026, a 105k-token turn of file edits against a 32k model): the arguments of the
	// current turn's earlier calls (whole files written, long edits) shrink, all but the newest assistant message's.
	// They stay valid JSON, so a provider that parses them still can.
	lastA := -1
	for i := len(rest) - 1; i > cur; i-- {
		if rest[i].Role == "assistant" {
			lastA = i
			break
		}
	}
	for i := 0; i < len(rest) && over(); i++ {
		if i == lastA || rest[i].Role != "assistant" || len(rest[i].ToolCalls) == 0 {
			continue
		}
		calls := append([]ToolCall(nil), rest[i].ToolCalls...) // the history's own calls are never changed
		for j := range calls {
			if len(calls[j].Function.Arguments) > 1500 {
				calls[j].Function.Arguments = clipArgs(calls[j].Function.Arguments, 600)
			}
		}
		rest[i].ToolCalls = calls
	}
	// 3c. Still over: the current turn's oldest steps go, each assistant message with its results, keeping the
	// newest two steps whole, so the model still sees what it just did.
	for over() {
		var steps []int
		for i := cur + 1; i < len(rest); i++ {
			if rest[i].Role == "assistant" {
				steps = append(steps, i)
			}
		}
		if len(steps) <= 2 {
			break
		}
		a := steps[0]
		b := a + 1
		for b < len(rest) && rest[b].Role == "tool" {
			b++
		}
		rest = append(rest[:a:a], rest[b:]...)
		dropped = true
	}
	// 4. Last resort: the user's own message, clipped in the middle.
	if over() && cur < len(rest) && len(rest[cur].Content) > 4000 {
		rest[cur].Content = clipMid(rest[cur].Content, 4000)
	}
	if dropped && len(sys) > 0 {
		sys[len(sys)-1].Content += FitNote
	}
	return append(sys, rest...), true
}
