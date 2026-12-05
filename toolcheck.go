package main

// 0.31.0 tool check (the owner, 2 Dec 2026: "if a user picks their own model … how do we make it so that every different
// model can call the same tool?"). When a model becomes the chat model (picked, or added with a key), one hidden
// request asks it to run `echo ok` with run_shell only. The reply decides what the chat sends that model from then on:
//
//	native   a real tool call through the provider's tool field: run_shell is sent.
//	text     the call came back written into the text: run_shell is sent, and calls written as text are recovered
//	         (llm.ExtractTextCalls) and go through the same approval as native ones.
//	chat     no usable call: the model stays in plain chat (no tools sent, the no-tools line).
//
// One request per model, once; the verdicts live in ~/.argus/toolcheck.json. A model with no verdict yet is sent the
// tool (a model the catalog knows can't call tools never is).

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

const (
	toolsNative = "native"
	toolsText   = "text"
	toolsChat   = "chat"
)

type toolVerdict struct {
	Verdict string    `json:"verdict"`
	At      time.Time `json:"at"`
	Detail  string    `json:"detail,omitempty"`
}

var (
	tcMu      sync.Mutex
	tcLoaded  map[string]toolVerdict
	tcRunning = map[string]bool{}
)

func toolCheckPath() string { return filepath.Join(config.Dir(), "toolcheck.json") }

func tcLoad() {
	if tcLoaded != nil {
		return
	}
	tcLoaded = map[string]toolVerdict{}
	if b, err := os.ReadFile(toolCheckPath()); err == nil {
		_ = json.Unmarshal(b, &tcLoaded)
	}
	if tcLoaded == nil {
		tcLoaded = map[string]toolVerdict{}
	}
}

// toolCheck is the saved verdict for a model ("" = not checked yet).
func toolCheck(provider, model string) string {
	tcMu.Lock()
	defer tcMu.Unlock()
	tcLoad()
	return tcLoaded[provider+"|"+model].Verdict
}

func setToolCheck(provider, model string, v toolVerdict) {
	tcMu.Lock()
	defer tcMu.Unlock()
	tcLoad()
	tcLoaded[provider+"|"+model] = v
	_ = os.MkdirAll(filepath.Dir(toolCheckPath()), 0o700)
	b, _ := json.MarshalIndent(tcLoaded, "", "  ")
	_ = os.WriteFile(toolCheckPath(), b, 0o600)
}

// toolCheckAuto lets the check run by itself (tests switch it off so no test calls a real model).
var toolCheckAuto = true

// toolProbe is the one hidden request: run_shell alone, and a task only a tool call can do.
var toolProbe = func(ctx context.Context, cfg *config.Config, provider, model string) (*llm.Result, error) {
	msgs := []llm.Message{{Role: "user", Content: "Run the command `echo ok` in the terminal."}}
	return llm.ProbeOne(ctx, cfg, provider, model, msgs, []llm.Tool{pureShellTool()})
}

// classifyProbe reads the reply to the probe.
func classifyProbe(r *llm.Result, err error) toolVerdict {
	v := toolVerdict{At: time.Now()}
	switch {
	case err != nil && llm.NoToolSupport(err):
		v.Verdict, v.Detail = toolsChat, "the provider refused tools"
		return v
	case err != nil:
		return v // no verdict: try again next time
	case r == nil:
		v.Verdict, v.Detail = toolsChat, "empty reply"
		return v
	}
	if len(r.ToolCalls) == 0 && accountNotice(r.Text) {
		return v // a plan, limit or sign-in notice says nothing about tools: no verdict, try again next time
	}
	calls, _ := pureFixCalls(r.ToolCalls)
	for _, c := range calls {
		if c.Function.Name == pureShellName && strings.Contains(pureCommand(c.Function.Arguments), "echo") {
			v.Verdict = toolsNative
			return v
		}
	}
	if _, tc := llm.ExtractTextCalls(r.Text, []string{pureShellName}); len(tc) > 0 {
		calls, _ = pureFixCalls(tc)
		for _, c := range calls {
			if c.Function.Name == pureShellName && pureCommand(c.Function.Arguments) != "" {
				v.Verdict = toolsText
				return v
			}
		}
	}
	v.Verdict = toolsChat
	v.Detail = "no run_shell call in the reply"
	return v
}

// accountNoticeRe matches the account notices a provider or CLI can send back as a normal reply instead of an error
// (Unreleased: a CLI's "Upgrade your plan to continue" was saved as "can't call tools", and the chat lost its tools).
var accountNoticeRe = regexp.MustCompile(`(?i)(upgrade (your|to|the) |your plan|usage limit|rate.?limit|quota|out of (credits|requests|tokens)|insufficient (credits|balance|funds)|billing|subscription|limit (reached|exceeded)|reached (your|the) limit|too many requests|try again later|not (signed|logged) in|sign in to|log in to|please (sign|log) in|authenticat|unauthori[sz]ed|api key)`)

// accountNotice is a short reply that is about the account rather than the task.
func accountNotice(text string) bool {
	t := strings.TrimSpace(text)
	return t != "" && len([]rune(t)) <= 400 && accountNoticeRe.MatchString(t)
}

// checkToolsAsync runs the tool check for a model that has no verdict yet, in the background.
func (a *App) checkToolsAsync(provider, model string) {
	if !toolCheckAuto || !pureToolsOn || provider == "" || model == "" || provider == config.KeylessID || !llm.CanUseTools(provider, model) {
		return
	}
	k := provider + "|" + model
	tcMu.Lock()
	tcLoad()
	_, done := tcLoaded[k]
	if done || tcRunning[k] {
		tcMu.Unlock()
		return
	}
	tcRunning[k] = true
	tcMu.Unlock()
	go func() {
		defer func() { tcMu.Lock(); delete(tcRunning, k); tcMu.Unlock() }()
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		r, err := toolProbe(ctx, a.cfg, provider, model)
		if v := classifyProbe(r, err); v.Verdict != "" {
			setToolCheck(provider, model, v)
		}
	}()
}

// checkChatModel runs the tool check for the model that answers first (startup, a new default, a new key).
func (a *App) checkChatModel() {
	if a.cfg == nil {
		return
	}
	if list := llm.Targets(a.cfg, false); len(list) > 0 {
		a.checkToolsAsync(list[0].Provider, list[0].Model)
	}
}
