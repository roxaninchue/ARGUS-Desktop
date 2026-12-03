package main

// 0.39.0 "Add a provider" in one short flow (Settings › Providers & keys, and "Add a model…" in the chat's
// model menu): pick a known provider or Custom, paste a key, the app checks it and lists the models it
// found, the user ticks the ones to use. CheckProvider never saves; SaveProvider saves what was checked.

import (
	"context"
	"errors"
	"net"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// ProviderDraft is what the add flow has filled in so far.
type ProviderDraft struct {
	ID      string            `json:"id"`                // a known provider, or "custom" for a new service
	Name    string            `json:"name,omitempty"`    // custom: what to call it
	Base    string            `json:"base,omitempty"`    // custom: its address
	Key     string            `json:"key,omitempty"`     // pasted key ("" keeps a saved one, or none for local)
	Headers map[string]string `json:"headers,omitempty"` // custom, More options: extra request headers
	Extra   []string          `json:"extra,omitempty"`   // More options: model ids typed by hand
}

// FoundModel is one model the check found.
type FoundModel struct {
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	Tools   bool   `json:"tools"`
	Free    bool   `json:"free,omitempty"`
	Vision  bool   `json:"vision,omitempty"`
	Context int    `json:"context,omitempty"`
	Suggest bool   `json:"suggest,omitempty"` // ticked to start with
	Why     string `json:"why,omitempty"`     // why it can't be used for work
}

// ProviderCheck is the answer to "does this key work, and what does it offer?".
type ProviderCheck struct {
	OK     bool         `json:"ok"`
	Error  string       `json:"error,omitempty"` // plain words: "That key didn't work."
	Hint   string       `json:"hint,omitempty"`  // a next step for the error
	Note   string       `json:"note,omitempty"`  // shown with a working check
	Base   string       `json:"base,omitempty"`  // custom: the address that worked, when the check had to fix it (added /v1)
	Models []FoundModel `json:"models"`
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func cleanBase(b string) string {
	b = strings.TrimSpace(b)
	if b != "" && !strings.Contains(b, "://") {
		host := strings.SplitN(b, "/", 2)[0]
		if strings.HasPrefix(host, "localhost") || strings.HasPrefix(host, "127.") || strings.HasPrefix(host, "0.0.0.0") {
			b = "http://" + b
		} else {
			b = "https://" + b
		}
	}
	return b
}

func cleanHeaders(h map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range h {
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if k != "" && v != "" && !strings.EqualFold(k, "authorization") {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// draftProvider is the provider a draft describes, without saving anything.
func (a *App) draftProvider(d ProviderDraft) (config.Provider, string) {
	if d.ID == config.Custom || d.ID == "" {
		base := cleanBase(d.Base)
		if base == "" {
			return config.Provider{}, "Paste the service's address first. It usually ends in /v1."
		}
		if u, err := url.Parse(base); err != nil || u.Host == "" {
			return config.Provider{}, "That address doesn't look right. It should look like https://example.com/v1."
		}
		name := strings.TrimSpace(d.Name)
		if name == "" {
			name = "My service"
		}
		return config.Provider{ID: config.Custom + "-draft", Name: name, BaseURL: base}, ""
	}
	p, ok := config.ProviderByID(d.ID)
	if !ok {
		return p, "That provider isn't available."
	}
	if d.ID == config.KeylessID {
		return p, "Pollinations can't use tools, so it can't be added as a model."
	}
	return p, ""
}

// friendlyCheckError turns a failed model list into plain words and a next step.
func friendlyCheckError(p config.Provider, custom bool, err error) (string, string) {
	code := 0
	var he *llm.HTTPError
	if errors.As(err, &he) {
		code = he.Code
	}
	var ne net.Error
	low := strings.ToLower(err.Error())
	switch {
	case code == 401 || code == 403:
		return "That key didn't work.", "Check you copied all of it, with no spaces. A new key can take a minute to start working."
	case code == 429:
		return "That key works, but it's out of free requests right now.", "Try again in a minute, or add another key later."
	case p.ID == "ollama":
		return "Ollama isn't running on this computer.", "Start Ollama, then check again."
	case code == 404 && custom:
		return "That address didn't answer like an OpenAI-compatible service.", "Check the address. It usually ends in /v1."
	case errors.As(err, &ne) && ne.Timeout(), strings.Contains(low, "deadline"), strings.Contains(low, "timeout"):
		return "The service took too long to answer.", "Check the address and your connection, then try again."
	case strings.Contains(low, "no such host"), strings.Contains(low, "connection refused"), strings.Contains(low, "dial tcp"), strings.Contains(low, "unsupported protocol"):
		if custom {
			return "Couldn't reach that address.", "Check it for typos. A service on this computer needs to be running."
		}
		return "Couldn't reach " + config.Name(p.ID) + ".", "Check your internet connection, then try again."
	case code >= 500:
		return config.Name(p.ID) + " is having trouble right now.", "Try again in a moment."
	}
	return "Couldn't check that key.", "Try again. If it keeps failing, the key may be for a different service."
}

// CheckProvider checks a draft's key and lists the models it can use. Nothing is saved.
func (a *App) CheckProvider(d ProviderDraft) ProviderCheck {
	a.waitReady()
	custom := d.ID == config.Custom || d.ID == ""
	p, bad := a.draftProvider(d)
	if bad != "" {
		return ProviderCheck{Error: bad}
	}
	key := strings.TrimSpace(d.Key)
	if owner := llm.KeyOwner(key); owner != "" && owner != p.ID && !custom {
		return ProviderCheck{Error: "That looks like a " + config.Name(owner) + " key.", Hint: "Pick " + config.Name(owner) + " instead, or paste your " + config.Name(p.ID) + " key."}
	}
	if key == "" && !custom {
		key = a.cfg.Key(p.ID)
	}
	if key == "" && !custom && !config.Keyless(p.ID) {
		return ProviderCheck{Error: "Paste a key first."}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	ls, err := llm.ListModelsWith(ctx, p, key, cleanHeaders(d.Headers))
	out := ProviderCheck{OK: true}
	if fixed := withV1(p.BaseURL); custom && err != nil && fixed != "" && is404(err) {
		// Most OpenAI-compatible services live under /v1; people often paste the bare host.
		p2 := p
		p2.BaseURL = fixed
		if ls2, err2 := llm.ListModelsWith(ctx, p2, key, cleanHeaders(d.Headers)); err2 == nil {
			ls, err, out.Base = ls2, nil, fixed
		}
	}
	if err != nil {
		var he *llm.HTTPError
		listless := custom && errors.As(err, &he) && he.Code != 401 && he.Code != 403 && he.Code != 429 && he.Code < 500
		if !listless {
			out.OK = false
			out.Error, out.Hint = friendlyCheckError(p, custom, err)
			return out
		}
		out.Note = "This service doesn't list its models. Type the ones you use under More options."
	}
	out.Models = foundModels(p.ID, ls, d.Extra)
	if out.OK && len(out.Models) == 0 && out.Note == "" {
		out.Note = "The key works, but no chat models came back. Type a model name under More options."
	}
	return out
}

// withV1 is the address with /v1 added, or "" when it already ends in a version path.
func withV1(base string) string {
	b := strings.TrimRight(strings.TrimSpace(base), "/")
	if b == "" || regexp.MustCompile(`/v\d+[a-z]*$`).MatchString(b) || strings.HasSuffix(b, "/openai") {
		return ""
	}
	return b + "/v1"
}

func is404(err error) bool {
	var he *llm.HTTPError
	return errors.As(err, &he) && he.Code == 404
}

// foundModels keeps the chat models, tool-capable first, and ticks a sensible few to start with.
func foundModels(pid string, ls []llm.ModelInfo, extra []string) []FoundModel {
	var out []FoundModel
	seen := map[string]bool{}
	add := func(mi llm.ModelInfo) {
		if mi.ID == "" || seen[mi.ID] || !llm.IsChat(mi.ID) {
			return
		}
		seen[mi.ID] = true
		info := llm.Info(pid, mi.ID)
		f := FoundModel{ID: mi.ID, Name: mi.Name, Free: mi.Free || info.Free, Vision: mi.Vision || info.Vision, Context: mi.Context}
		if f.Context == 0 {
			f.Context = info.Context
		}
		if f.Name == mi.ID || f.Name == "" {
			f.Name = info.Name
		}
		if f.Name == mi.ID {
			f.Name = ""
		}
		f.Tools = mi.Tools != llm.No && llm.CanUseTools(pid, mi.ID)
		if !f.Tools {
			f.Why = "Can't use tools"
		}
		out = append(out, f)
	}
	for _, e := range extra {
		if e = strings.TrimSpace(e); e != "" {
			add(llm.ModelInfo{ID: e})
		}
	}
	for _, mi := range ls {
		add(mi)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Tools && !out[j].Tools })
	var ids []string
	for _, f := range out {
		if f.Tools {
			ids = append(ids, f.ID)
		}
	}
	pick := llm.PickModel(pid, ids)
	for i := range out {
		if out[i].Tools && (out[i].ID == pick || len(extra) > 0 && i < len(extra)) {
			out[i].Suggest = true
		}
	}
	if pick == "" { // nothing known: tick the first usable one
		for i := range out {
			if out[i].Tools {
				out[i].Suggest = true
				break
			}
		}
	}
	return out
}

// newServiceID names a new user service after its name: custom-my-server, custom-my-server-2, …
func (a *App) newServiceID(name string) string {
	base := strings.Trim(slugRe.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if base == "" {
		base = "service"
	}
	if len(base) > 24 {
		base = strings.Trim(base[:24], "-")
	}
	id := config.Custom + "-" + base
	for n := 2; ; n++ {
		if _, taken := config.ProviderByID(id); !taken {
			return id
		}
		id = config.Custom + "-" + base + "-" + itoa(n)
	}
}

// SaveProvider saves a checked draft: the key (into the key ring), the service for a custom one, and the
// ticked models. The first ticked model is the one Auto uses for this provider; all of them show in the chat's
// model menu. It doesn't check the key again.
func (a *App) SaveProvider(d ProviderDraft, use []string) KeyResult {
	a.waitReady()
	custom := d.ID == config.Custom || d.ID == ""
	p, bad := a.draftProvider(d)
	if bad != "" {
		return KeyResult{Error: bad}
	}
	var picked []string
	for _, m := range use {
		if m = strings.TrimSpace(m); m != "" && llm.CanUseTools(p.ID, m) {
			picked = append(picked, m)
		}
	}
	if len(picked) == 0 {
		return KeyResult{Error: "Tick at least one model that can use tools."}
	}
	if custom {
		svc := config.Service{ID: a.newServiceID(p.Name), Name: p.Name, Base: p.BaseURL, Headers: cleanHeaders(d.Headers)}
		a.cfg.Services = append(a.cfg.Services, svc)
		_ = a.cfg.Save() // registers it, so the key ring and router know the id
		p, _ = config.ProviderByID(svc.ID)
	}
	key := strings.TrimSpace(d.Key)
	where, note := "no key needed", ""
	if key != "" && !config.Keyless(p.ID) {
		before := len(a.cfg.AllKeys(p.ID))
		w, err := a.cfg.AddKey(p.ID, key)
		if err != nil {
			if custom {
				a.dropService(p.ID)
			}
			return KeyResult{Error: "Couldn't save the key in your keychain: " + err.Error()}
		}
		switch {
		case w == "":
			where = "already saved"
		case before > 0:
			where, note = w, "Added as an extra key. When one runs out, the next one takes over."
		default:
			where = w
		}
	} else if key == "" && !custom && !config.Keyless(p.ID) && a.cfg.Key(p.ID) == "" {
		return KeyResult{Error: "Paste a key first."}
	}
	ms := make([]llm.ModelInfo, 0, len(picked))
	for _, m := range picked {
		ms = append(ms, llm.Info(p.ID, m))
	}
	if k := a.cfg.Key(p.ID); k != "" || custom || config.Keyless(p.ID) {
		llm.RememberModels(p, k, mergeModels(llm.OptionsCached(p, k).Models, ms))
	}
	a.cfg.SetModelFor(p.ID, picked[0])
	inChain := false
	for i, e := range a.cfg.Chain {
		if e.Provider == p.ID {
			inChain = true
			a.cfg.Chain[i].Model = picked[0]
		}
	}
	if !inChain {
		a.cfg.Chain = append(a.cfg.Chain, config.Entry{Provider: p.ID, Model: picked[0]})
	}
	a.cfg.SetupDone = true
	_ = a.cfg.Save()
	chatModelMu.Lock()
	um := make(map[string][]string, len(a.prefs.UseModels)+1)
	for k, v := range a.prefs.UseModels {
		um[k] = v
	}
	um[p.ID] = picked
	a.prefs.UseModels = um
	chatModelMu.Unlock()
	a.savePrefs()
	llm.ClearHealth(p.ID)
	a.emitModel()
	a.checkChatModel()
	return KeyResult{OK: true, Model: picked[0], Where: where, Note: note, Models: len(picked)}
}

func mergeModels(a, b []llm.ModelInfo) []llm.ModelInfo {
	seen := map[string]bool{}
	var out []llm.ModelInfo
	for _, m := range append(append([]llm.ModelInfo(nil), b...), a...) {
		if !seen[m.ID] {
			seen[m.ID] = true
			out = append(out, m)
		}
	}
	return out
}

// dropService forgets a user service (its keys go with RemoveProvider).
func (a *App) dropService(id string) {
	var keep []config.Service
	for _, s := range a.cfg.Services {
		if s.ID != id {
			keep = append(keep, s)
		}
	}
	a.cfg.Services = keep
	_ = a.cfg.Save()
}

// SetUseModels changes which of a provider's models show in the chat's model menu (empty: all of them).
func (a *App) SetUseModels(provider string, models []string) {
	chatModelMu.Lock()
	um := make(map[string][]string, len(a.prefs.UseModels)+1)
	for k, v := range a.prefs.UseModels {
		um[k] = v
	}
	if len(models) == 0 {
		delete(um, provider)
	} else {
		um[provider] = models
	}
	a.prefs.UseModels = um
	chatModelMu.Unlock()
	a.savePrefs()
}
