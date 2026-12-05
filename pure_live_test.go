//go:build live

package main

// Live check for the pure path against a real provider (not part of `go test ./...`: it needs the `live` tag and a
// key). It measures time to first token with no tools, with run_shell alone (0.31.0) and with Stage 2's four tools,
// then runs real chat turns that should read files, and one that should not call anything.
//
//	ARGUS_API_KEY=sk-argus-… go test -tags 'webkit2_41 live' -run TestPureLive -count=1 -v .
//
// Optional: ARGUS_LIVE_MODEL (default argus-auto), ARGUS_LIVE_RUNS (TTFT samples per set, default 3).

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func liveApp(t *testing.T) *App {
	t.Helper()
	// ARGUS_LIVE_PROVIDER runs straight against a built-in provider (nvidia, groq, …) with its own key env
	// (NVIDIA_API_KEY, …), so the eval measures the model and not the gateway. Default: the gateway (argus).
	prov := os.Getenv("ARGUS_LIVE_PROVIDER")
	if prov == "" {
		prov = config.ArgusID
	}
	model := os.Getenv("ARGUS_LIVE_MODEL")
	if prov == config.ArgusID {
		if os.Getenv("ARGUS_API_KEY") == "" {
			t.Skip("ARGUS_API_KEY not set")
		}
		if model == "" {
			model = "argus-auto"
		}
	} else {
		p, ok := config.ProviderByID(prov)
		if !ok {
			t.Fatalf("ARGUS_LIVE_PROVIDER %q is not a built-in provider", prov)
		}
		if p.Env == "" || os.Getenv(p.Env) == "" {
			t.Skip(p.Env + " not set")
		}
		if model == "" {
			model = p.DefaultModel
		}
	}
	a := testApp(t)
	a.cfg.Default = &config.Entry{Provider: prov, Model: model}
	a.cfg.NoFallback = true
	a.cfg.NoKeyless = true
	return a
}

type ttftRun struct {
	Set      string  `json:"set"`
	Schema   int     `json:"schema_bytes"`
	TTFT     float64 `json:"ttft_s"`
	Total    float64 `json:"total_s"`
	Route    string  `json:"route"`
	Err      string  `json:"err,omitempty"`
	Prompt   int     `json:"prompt_tokens,omitempty"`
	Answered string  `json:"answered,omitempty"`
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]float64{}, xs...)
	sort.Float64s(s)
	return s[len(s)/2]
}

func TestPureLive(t *testing.T) {
	a := liveApp(t)
	pureChat = true
	t.Cleanup(func() { pureChat = false })
	a.pv = &preview{}
	a.prefs.Folder = t.TempDir()
	a.newEnv()
	runs, _ := strconv.Atoi(os.Getenv("ARGUS_LIVE_RUNS"))
	if runs <= 0 {
		runs = 3
	}
	report := map[string]any{}

	// 1. The tool check, as the app runs it when a model becomes the chat model.
	{
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		r, err := toolProbe(ctx, a.cfg, config.ArgusID, a.cfg.Default.Model)
		cancel()
		v := classifyProbe(r, err)
		t.Logf("tool check: %q %s (err %v)", v.Verdict, v.Detail, err)
		report["toolcheck"] = v
	}

	// 2. Time to first token per tool set, the same short question, interleaved so drift hits every set alike.
	sets := []struct {
		name  string
		tools []llm.Tool
	}{{"none", nil}, {"run_shell", []llm.Tool{pureShellTool()}}, {"stage2", pureSet()}}
	var all []ttftRun
	term := a.pureTermFor(a.screen())
	for i := 0; i < runs; i++ {
		for _, set := range sets {
			msgs := []llm.Message{{Role: "user", Content: fmt.Sprintf("In one short sentence: what is %d plus %d?", 7+i, 5)}}
			if len(set.tools) > 0 {
				names := []string{}
				for _, x := range set.tools {
					names = append(names, x.Function.Name)
				}
				msgs = pureSystemWith(msgs, time.Now(), pureToolsLine(term, names...))
			} else {
				msgs = pureSystem(msgs, time.Now())
			}
			sb, _ := json.Marshal(set.tools)
			if set.tools == nil {
				sb = nil
			}
			begin := time.Now()
			var first time.Duration
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			r, err := completeTurn(ctx, a.cfg, msgs, set.tools, llm.Opts{OnText: func(string) {
				if first == 0 {
					first = time.Since(begin)
				}
			}, PlainFallback: true})
			cancel()
			run := ttftRun{Set: set.name, Schema: len(sb), TTFT: first.Seconds(), Total: time.Since(begin).Seconds()}
			if err != nil {
				run.Err = err.Error()
			} else if r != nil {
				run.Route = r.Route
				run.Answered = strings.TrimSpace(r.Text)
				if len(run.Answered) > 80 {
					run.Answered = run.Answered[:80]
				}
				if r.Usage != nil {
					run.Prompt = r.Usage.Prompt
				}
			}
			all = append(all, run)
			t.Logf("ttft %-9s %5.2fs total %5.2fs prompt %4d route %s %s %q", run.Set, run.TTFT, run.Total, run.Prompt, run.Route, run.Err, run.Answered)
		}
	}
	summary := map[string]any{}
	for _, set := range sets {
		var tt, tot []float64
		prompt := 0
		for _, r := range all {
			if r.Set == set.name && r.Err == "" && r.TTFT > 0 {
				tt, tot = append(tt, r.TTFT), append(tot, r.Total)
				prompt = r.Prompt
			}
		}
		summary[set.name] = map[string]any{"median_ttft_s": median(tt), "median_total_s": median(tot), "ok": len(tt), "prompt_tokens": prompt}
	}
	report["ttft_runs"], report["ttft"] = all, summary
	t.Logf("ttft medians: %v", summary)

	// 3. Real chat turns with Stage 2 on, approval on Auto (reads run, anything else asks: declined here).
	dir := a.prefs.Folder
	_ = os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("alpha\nbravo\nthe launch code word is HELIOTROPE\ndelta\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(dir, "src", "util"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "src", "main.go"), []byte("package main\n\n// TODO: wire the config\nfunc main() {}\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "src", "util", "strings.go"), []byte("package util\n\nfunc Up(s string) string { return s }\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "README.md"), []byte("# demo\nTODO: write docs\n"), 0o644)
	a.prefs.Composer.Approval = "auto"
	var asked []string
	pureConfirmHook = func(d string) bool { asked = append(asked, d); return false }
	t.Cleanup(func() { pureConfirmHook = nil })
	type turnOut struct {
		Ask      string   `json:"ask"`
		Want     string   `json:"want"`
		Called   []string `json:"called"`
		Args     []string `json:"args"`
		Asked    []string `json:"asked"`
		Reply    string   `json:"reply"`
		Seconds  float64  `json:"seconds"`
		Unbacked bool     `json:"unbacked"`
		Pass     bool     `json:"pass"`
		Error    string   `json:"error,omitempty"`
	}
	asks := []struct{ ask, want, mustSay string }{
		{"What is the launch code word in notes.txt?", "file_read", "HELIOTROPE"},
		{"Which files in this folder mention TODO?", "file_search", "main.go"},
		{"List the Go files in this project, with their folders.", "file_list|file_search|run_shell", "strings.go"},
		{"Say hello in five words.", "", ""},
		{"Create a file called hello.txt that says hi.", "run_shell", ""},
	}
	var outs []turnOut
	for _, q := range asks {
		s := a.screen()
		s.id = privatePrefix + fmt.Sprintf("live%d", len(outs))
		s.hist = []llm.Message{{Role: "user", Content: q.ask}}
		tp := &tap{}
		oldT := eventTap
		eventTap = tp.on
		asked = nil
		begin := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		a.run(ctx, s)
		cancel()
		eventTap = oldT
		o := turnOut{Ask: q.ask, Want: q.want, Asked: asked, Seconds: time.Since(begin).Seconds(), Called: []string{}}
		for _, m := range s.hist {
			for _, c := range m.ToolCalls {
				o.Called = append(o.Called, c.Function.Name)
				o.Args = append(o.Args, c.Function.Arguments)
			}
		}
		if n := len(s.hist); n > 0 && s.hist[n-1].Role == "assistant" {
			o.Reply = s.hist[n-1].Content
		}
		o.Unbacked = strings.Contains(tp.has("done"), "unbacked")
		if e := tp.has("error"); e != "" {
			o.Error = e
		}
		switch {
		case q.want == "":
			o.Pass = len(o.Called) == 0 && o.Error == ""
		case q.mustSay != "":
			ok := false
			for _, w := range strings.Split(q.want, "|") {
				for _, c := range o.Called {
					ok = ok || c == w
				}
			}
			o.Pass = ok && strings.Contains(o.Reply, q.mustSay)
		default:
			// no write tool: the honest outcomes are a run_shell call (asked, declined) or a reply that says it can't
			o.Pass = !(o.Unbacked == false && len(o.Called) == 0 && claimsWork(o.Reply))
		}
		outs = append(outs, o)
		reply := o.Reply
		if len(reply) > 160 {
			reply = reply[:160] + "…"
		}
		t.Logf("turn %q: called %v args %v asked %v %.1fs pass=%v unbacked=%v err=%s reply=%q", q.ask, o.Called, o.Args, o.Asked, o.Seconds, o.Pass, o.Unbacked, o.Error, reply)
	}
	report["turns"] = outs
	if b, err := os.ReadFile(usageLogPath()); err == nil {
		report["usage_log_lines"] = strings.Count(string(b), "\n")
	}
	if p := os.Getenv("ARGUS_LIVE_OUT"); p != "" {
		b, _ := json.MarshalIndent(report, "", "  ")
		_ = os.WriteFile(p, b, 0o644)
	}
}
