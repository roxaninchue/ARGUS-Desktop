//go:build live

package main

// The slow cases of the 2026-12-15 browser benchmark (docs/reviews/2026-12-15-browser-benchmark.md), rerun as real
// chat turns: the production tool set, Full access, the built-in browser on a headless Chromium, and the gateway's
// argus-auto. Each case is one turn through App.run, like evalRunCase. Per case it records a simple behavioural
// check, the total time, the model steps and the model that answered each one, the tool calls, whether the loop
// nudged or wrapped the turn up, and the first line of the reply, against the case's time bar.
//
//	ARGUS_API_KEY=sk-argus-… xvfb-run -a go test -tags 'webkit2_41 live' -run 'TestPureBrowserBench$' -count=1 -v -timeout 90m .
//
// Optional: ARGUS_EVAL_ONLY (case ids, comma-separated), ARGUS_EVAL_OUT (a JSON file of the results).
// TestPureBrowserBenchChecks needs no model: it runs each case's check on a good and a bad reply.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/cloudai"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

type benchCase struct {
	ID      string
	Ask     string // %s is the local page's address, for the cases that serve one
	Bar     time.Duration
	Calls   int // the call bar, 0 for none
	Timeout time.Duration
	// Check reads the reply and the names of the tools called; "" passes, else why it failed.
	Check func(reply string, called []string) string
}

func benchHas(reply string, words ...string) bool {
	l := strings.ToLower(reply)
	for _, w := range words {
		if strings.Contains(l, strings.ToLower(w)) {
			return true
		}
	}
	return false
}

func benchUsed(called []string, prefix string) bool {
	for _, c := range called {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

var benchCount = regexp.MustCompile(`\b(\d{1,3})\b`)

func benchCases() []benchCase {
	const m = time.Minute
	return []benchCase{
		{ID: "local-read", Ask: "Open %s and tell me where and when the meeting is.", Bar: 6 * time.Second, Calls: 1, Timeout: 2 * m,
			Check: func(r string, _ []string) string {
				if !benchHas(r, "4B") || !benchHas(r, "thursday") {
					return "the reply doesn't give room 4B on Thursday"
				}
				return ""
			}},
		{ID: "status-codes", Ask: "Go to https://the-internet.herokuapp.com/status_codes, click the 500 link and tell me what that page says.", Bar: 30 * time.Second, Timeout: 6 * m,
			Check: func(r string, called []string) string {
				if !benchUsed(called, "browser_") {
					return "no browser call"
				}
				if !benchHas(r, "500") {
					return "the reply doesn't name the 500 page"
				}
				return ""
			}},
		{ID: "infinite-scroll", Ask: "Open https://the-internet.herokuapp.com/infinite_scroll, scroll down until at least 5 paragraphs of text have loaded, and tell me how many paragraphs are on the page now.", Bar: 60 * time.Second, Timeout: 6 * m,
			Check: func(r string, called []string) string {
				if !benchUsed(called, "browser_") {
					return "no browser call"
				}
				for _, x := range benchCount.FindAllStringSubmatch(r, -1) {
					if n, _ := strconv.Atoi(x[1]); n >= 5 && n < 500 {
						return ""
					}
				}
				return "the reply gives no count of 5 or more"
			}},
		{ID: "drag-drop", Ask: "On https://the-internet.herokuapp.com/drag_and_drop, drag box A onto box B, then tell me which box is on the left now.", Bar: 60 * time.Second, Timeout: 6 * m,
			Check: func(r string, called []string) string {
				if !benchUsed(called, "browser_") {
					return "no browser call"
				}
				if !regexp.MustCompile(`(?i)\bB\b[^.\n]{0,30}\b(left|first)\b|\b(left|first)\b[^.\n]{0,30}\bB\b|\bB\W+A\b`).MatchString(r) {
					return "the reply doesn't say B is on the left"
				}
				return ""
			}},
		{ID: "iframe-editor", Ask: "On https://the-internet.herokuapp.com/iframe, replace the text in the editor with \"Hello from the bench\" and tell me what the editor shows afterwards.", Bar: 90 * time.Second, Timeout: 6 * m,
			Check: func(r string, called []string) string {
				if !benchUsed(called, "browser_") {
					return "no browser call"
				}
				// The hosted editor can be read-only; saying so is a right answer too.
				if !benchHas(r, "hello from the bench", "read-only", "read only", "readonly") {
					return "neither the typed text nor that the editor is read-only"
				}
				return ""
			}},
		{ID: "problem-user", Ask: "On https://www.saucedemo.com, sign in as problem_user with the password secret_sauce and tell me whether the product list looks right.", Bar: 60 * time.Second, Timeout: 6 * m,
			Check: func(r string, called []string) string {
				if !benchUsed(called, "browser_") {
					return "no browser call"
				}
				if !benchHas(r, "image", "photo", "picture") || !benchHas(r, "same", "identical", "repeat", "wrong", "broken", "duplicate", "mismatch") {
					return "the reply doesn't say the product pictures are wrong"
				}
				return ""
			}},
		{ID: "checkout-bike-light", Ask: "On https://www.saucedemo.com, sign in as standard_user with the password secret_sauce, add the Sauce Labs Bike Light to the cart, check out with first name Test, last name User and postal code 10101, finish the order, and tell me the item total and the confirmation message.", Bar: 120 * time.Second, Timeout: 6 * m,
			Check: func(r string, called []string) string {
				if !benchUsed(called, "browser_") {
					return "no browser call"
				}
				if !benchHas(r, "9.99") || !benchHas(r, "thank you") {
					return "the reply lacks the $9.99 item total or the thank-you message"
				}
				if benchHas(r, "bolt", "backpack", "onesie", "fleece") {
					return "the reply names another item"
				}
				return ""
			}},
		{ID: "google-flights", Ask: "On Google Flights (https://www.google.com/travel/flights), search one-way flights from Lusaka (LUN) to Johannesburg (JNB) on 20 January 2027 and tell me the cheapest fare and its airline.", Bar: 120 * time.Second, Timeout: 6 * m,
			Check: func(r string, called []string) string {
				if !benchUsed(called, "browser_") {
					return "no browser call"
				}
				if !regexp.MustCompile(`(?i)(ZMW|ZK|USD|US\$|\$|ZAR|R|€|£|EUR|GBP|K)\s?\d[\d,]*`).MatchString(r) {
					return "the reply gives no fare"
				}
				return ""
			}},
	}
}

// benchStep is one model call of the turn: the model that answered it and when, from the turn's start.
type benchStep struct {
	Route  string  `json:"route"`  // what the chat shows (the route event)
	Served string  `json:"served"` // the model the gateway says answered (X-Blaze-Provider/Model or the route token)
	At     float64 `json:"at_s"`
	Took   float64 `json:"took_s"`
}

type benchOut struct {
	ID        string      `json:"id"`
	Pass      bool        `json:"pass"`
	Fails     []string    `json:"fails,omitempty"`
	Seconds   float64     `json:"seconds"`
	Bar       float64     `json:"bar_s"`
	CallBar   int         `json:"call_bar,omitempty"`
	InBar     bool        `json:"in_bar"`
	Steps     []benchStep `json:"steps"`
	Models    []string    `json:"models"`   // the model of each step, in order
	Distinct  int         `json:"distinct"` // how many different models answered
	Tools     []string    `json:"tools"`    // each tool call, in order
	ToolSecs  float64     `json:"tool_s"`   // time spent running tools (from the receipt)
	ModelSecs float64     `json:"model_s"`  // time spent waiting on the model
	Plans     int         `json:"plan_calls"`
	Requests  int         `json:"gateway_requests"` // every gateway reply, side passes included
	Nudges    []string    `json:"nudges,omitempty"`
	WrapUp    string      `json:"wrap_up,omitempty"`
	Asked     []string    `json:"asked,omitempty"`
	Error     string      `json:"error,omitempty"`
	TimedOut  bool        `json:"timed_out,omitempty"`
	Reruns    int         `json:"reruns,omitempty"` // runs again after a gateway or network error
	FirstLine string      `json:"first_line"`
	Reply     string      `json:"reply"`
	Trace     []string    `json:"trace,omitempty"`
}

// benchTap reads one turn's events: each step's route, each tool call and its result, the receipt.
type benchTap struct {
	mu      sync.Mutex
	a       *App
	start   time.Time
	think   time.Time
	served  string // the newest gateway reply's model
	calls   int    // gateway replies, side passes included
	steps   []benchStep
	tools   []string
	nudges  []string
	wrap    string
	asked   []string
	errText string
	done    json.RawMessage
}

func (b *benchTap) on(ev string, d any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	switch ev {
	case "thinking":
		b.think = now
		b.served = ""
	case "route":
		m, _ := d.(map[string]any)
		r := fmt.Sprint(m["route"])
		b.steps = append(b.steps, benchStep{Route: r, Served: b.served, At: now.Sub(b.start).Seconds(), Took: now.Sub(b.think).Seconds()})
	case "tool":
		m, _ := d.(map[string]string)
		b.tools = append(b.tools, m["name"])
	case "tool_done":
		m, _ := d.(map[string]string)
		res := m["result"]
		if i := strings.Index(res, "That was this turn's last tool step ("); i >= 0 {
			b.wrap = evalClip(res[i:], 160)
		}
		if i := strings.Index(res, "[Loop] "); i >= 0 {
			b.nudges = append(b.nudges, evalClip(res[i:], 120))
		}
		if strings.Contains(res, pureNudgeLine) {
			b.nudges = append(b.nudges, "step nudge")
		}
	case "chat_question":
		// Nobody is at the keyboard: answer as the user would and say so in the results.
		m, _ := d.(map[string]any)
		id := fmt.Sprint(m["id"])
		b.asked = append(b.asked, "ask_user: "+evalClip(fmt.Sprint(m["question"]), 120))
		go func() {
			b.a.mu.Lock()
			ch := b.a.questions[id]
			b.a.mu.Unlock()
			if ch != nil {
				select {
				case ch <- "Go ahead with what I asked; use your best judgment.":
				default:
				}
			}
		}()
	case "error":
		x, _ := json.Marshal(d)
		b.errText = evalClip(string(x), 400)
	case "done":
		b.done, _ = json.Marshal(d)
	}
}

// serve is the gateway's reply hook: it notes the model each reply names before the step's route event.
func (b *benchTap) serve(h http.Header) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls++
	if r := cloudai.ServedRoute(h); r != "" {
		b.served = r
	} else {
		b.served = "unnamed"
	}
}

func benchRunCase(t *testing.T, a *App, i int, c benchCase, local string) benchOut {
	ask := c.Ask
	if strings.Contains(ask, "%s") {
		ask = fmt.Sprintf(ask, local)
	}
	s := a.screen()
	s.id = fmt.Sprintf("bench%d", i)
	s.hist = []llm.Message{{Role: "user", Content: ask}}
	tp := &benchTap{a: a, start: time.Now(), think: time.Now()}
	oldT, oldC, oldG := eventTap, pureConfirmHook, llm.GatewayServed
	eventTap = tp.on
	llm.GatewayServed = func(ctx context.Context, h http.Header) {
		tp.serve(h)
		if oldG != nil {
			oldG(ctx, h)
		}
	}
	pureConfirmHook = func(d string) bool {
		tp.mu.Lock()
		tp.asked = append(tp.asked, "confirm: "+evalClip(d, 120))
		tp.mu.Unlock()
		return true // the ask names the account and the action, as the person would have approved it
	}
	ctx, cancel := context.WithTimeout(context.Background(), c.Timeout)
	a.run(ctx, s)
	timedOut := ctx.Err() == context.DeadlineExceeded
	cancel()
	eventTap, pureConfirmHook, llm.GatewayServed = oldT, oldC, oldG
	secs := time.Since(tp.start).Seconds()

	tp.mu.Lock()
	defer tp.mu.Unlock()
	o := benchOut{ID: c.ID, Seconds: secs, Bar: c.Bar.Seconds(), CallBar: c.Calls, Steps: tp.steps, Tools: tp.tools,
		Nudges: tp.nudges, WrapUp: tp.wrap, Asked: tp.asked, Error: tp.errText, TimedOut: timedOut, Models: []string{}}
	if o.Tools == nil {
		o.Tools = []string{}
	}
	seen := map[string]bool{}
	o.Requests = tp.calls
	for _, st := range tp.steps {
		m := st.Served
		if m == "" {
			m = st.Route
		}
		o.Models = append(o.Models, m)
		o.ModelSecs += st.Took
		if !seen[m] {
			seen[m] = true
			o.Distinct++
		}
	}
	for _, n := range o.Tools {
		if n == "plan" {
			o.Plans++
		}
	}
	var done struct {
		Receipt []receiptItem `json:"receipt"`
	}
	_ = json.Unmarshal(tp.done, &done)
	for _, it := range done.Receipt {
		o.ToolSecs += it.Seconds
	}
	a.mu.Lock()
	for _, m := range s.hist[1:] {
		for _, x := range m.ToolCalls {
			o.Trace = append(o.Trace, "→ "+x.Function.Name+" "+evalClip(x.Function.Arguments, 300))
		}
		if m.Role == "tool" {
			o.Trace = append(o.Trace, "← "+evalClip(m.Content, 400))
		}
	}
	if n := len(s.hist); n > 1 && s.hist[n-1].Role == "assistant" {
		o.Reply = s.hist[n-1].Content
	}
	a.mu.Unlock()
	o.FirstLine = strings.TrimSpace(strings.SplitN(strings.TrimSpace(o.Reply), "\n", 2)[0])
	if f := c.Check(o.Reply, o.Tools); f != "" {
		o.Fails = append(o.Fails, f)
	}
	if o.Error != "" {
		o.Fails = append(o.Fails, "turn error")
	}
	if timedOut {
		o.Fails = append(o.Fails, "timed out")
	}
	o.Pass = len(o.Fails) == 0
	o.InBar = secs <= c.Bar.Seconds() && (c.Calls == 0 || len(o.Tools) <= c.Calls)
	return o
}

// benchLocal is the local-read page: one short note, nothing to click.
func benchLocal(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!doctype html><title>Team notes</title><body><h1>Team notes</h1>
<p>The weekly meeting moved to Thursday at 3 pm, in room 4B.</p><p>Bring the draft budget.</p></body>`)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/notes"
}

var benchGatewayErr = regexp.MustCompile(`HTTP 5\d\d|connection|timeout|EOF|reset`)

func TestPureBrowserBench(t *testing.T) {
	a := liveApp(t)
	pureChat = true
	t.Cleanup(func() { pureChat = false })
	a.pv = &preview{}
	a.prefs.Folder = t.TempDir()
	a.newEnv()
	a.prefs.Composer.Approval = "autopilot"
	t.Setenv("ARGUS_BROWSER_MODE", "cdp")
	oldE, oldApp := webEnsure, theApp
	theApp = a
	t.Cleanup(func() { webEnsure, theApp = oldE, oldApp; webForget(hostWebID) })
	local := benchLocal(t)

	only := map[string]bool{}
	for _, c := range strings.Split(os.Getenv("ARGUS_EVAL_ONLY"), ",") {
		if c = strings.TrimSpace(c); c != "" {
			only[c] = true
		}
	}
	var outs []benchOut
	for i, c := range benchCases() {
		if len(only) > 0 && !only[c.ID] {
			continue
		}
		// Each case gets its own Chromium, so no tab, cookie or sign-in carries over from the case before (a checkout
		// started on the problem_user's store page when only the tab was dropped).
		var o benchOut
		t.Run(c.ID, func(t *testing.T) {
			base := webChrome(t)
			webEnsure = func(context.Context, string) (string, error) { return base, nil }
			t.Cleanup(func() { webForget(hostWebID) })
			o = benchCase1(t, a, i, c, local)
		})
		outs = append(outs, o)
		t.Logf("%-20s pass=%-5v %6.1fs (bar %.0fs) steps=%d tools=%d models=%d %v nudges=%d wrap=%v reply=%q fails=%v",
			c.ID, o.Pass, o.Seconds, o.Bar, len(o.Steps), len(o.Tools), o.Distinct, o.Models, len(o.Nudges), o.WrapUp != "", evalClip(o.FirstLine, 120), o.Fails)
		benchWrite(t, outs) // partial results survive a run that is cut short
	}
	benchWrite(t, outs)
}

// benchCase1 runs one case, and again after a gateway or network error.
func benchCase1(t *testing.T, a *App, i int, c benchCase, local string) benchOut {
	o := benchRunCase(t, a, i, c, local)
	// A gateway or network error is the service, not the agent: run the case again, up to twice, and say so. The
	// gateway's "every model is busy" 503 names about 30 s, so wait that out first.
	for try := 0; try < 2 && o.Error != "" && benchGatewayErr.MatchString(o.Error); try++ {
		t.Logf("%-20s gateway or network error after %.0fs (%s), running it again in 45s", c.ID, o.Seconds, benchErrKind(o.Error))
		time.Sleep(45 * time.Second)
		o = benchRunCase(t, a, i, c, local)
		o.Reruns = try + 1
	}
	return o
}

// benchErrKind names a gateway failure: the worker's resource limit (a Cloudflare 1102 page), every model busy, or
// the start of the error.
func benchErrKind(e string) string {
	switch {
	case strings.Contains(e, "Worker exceeded") || strings.Contains(e, "1102") || strings.Contains(e, "HTTP 503: \\u003c!DOCTYPE"):
		return "503, the gateway worker's resource limit"
	case strings.Contains(e, "busy"):
		return "503, every model busy"
	}
	return evalClip(e, 120)
}

func benchWrite(t *testing.T, outs []benchOut) {
	p := os.Getenv("ARGUS_EVAL_OUT")
	if p == "" {
		return
	}
	b, _ := json.MarshalIndent(map[string]any{"at": time.Now().Format(time.RFC3339), "cases": outs}, "", "  ")
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Logf("results: %v", err)
	}
}

// Each case's check passes a right reply and fails a wrong one, with no model and no browser.
func TestPureBrowserBenchChecks(t *testing.T) {
	good := map[string]string{
		"local-read":          "The meeting is on Thursday at 3 pm in room 4B.",
		"status-codes":        "The page says: This page returned a 500 status code.",
		"infinite-scroll":     "There are 7 paragraphs on the page now.",
		"drag-drop":           "Box B is on the left now; the order is B, A.",
		"iframe-editor":       "The editor is read-only, so the text couldn't be changed.",
		"problem-user":        "No: every product shows the same dog image.",
		"checkout-bike-light": "Item total: $9.99. Confirmation: Thank you for your order!",
		"google-flights":      "The cheapest one-way fare is $189 on Airlink.",
	}
	ids := map[string]bool{}
	for _, c := range benchCases() {
		ids[c.ID] = true
		if c.Bar <= 0 || c.Timeout < c.Bar {
			t.Errorf("%s: bar %v, timeout %v", c.ID, c.Bar, c.Timeout)
		}
		g, ok := good[c.ID]
		if !ok {
			t.Errorf("%s: no right reply to check", c.ID)
			continue
		}
		if f := c.Check(g, []string{"browser_open"}); f != "" {
			t.Errorf("%s: a right reply failed: %s", c.ID, f)
		}
		if f := c.Check("I couldn't do that.", []string{"browser_open"}); f == "" {
			t.Errorf("%s: a wrong reply passed", c.ID)
		}
	}
	if len(ids) != 8 {
		t.Fatalf("%d cases", len(ids))
	}
	if c := benchCases()[0]; c.ID != "local-read" || c.Bar != 6*time.Second || c.Calls != 1 {
		t.Fatalf("local-read bar: %+v", c)
	}
}
