package main

// 0.39.0 model picker: the composer's model button. A chat can keep its own model (or Auto) instead of the
// default from Settings › Models; the choice is remembered per chat in desktop.json and applies to that chat's
// turns only. The tools rule is unchanged: a model that can't call tools is never chosen for a chat.

import (
	"sort"
	"strings"
	"sync"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// ChatModelView is what the composer's model button shows.
type ChatModelView struct {
	Auto     bool   `json:"auto"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Label    string `json:"label"` // "Auto", "Groq · llama-3.3-70b-versatile"
	Short    string `json:"short"` // what fits on the button: "Auto", "llama-3.3-70b"
	Own      bool   `json:"own"`   // this chat has its own choice (false: it follows Settings › Models)
	Error    string `json:"error,omitempty"`
}

// MenuModel is one row of the model menu.
type MenuModel struct {
	Provider string `json:"provider"`
	Short    string `json:"short"` // the provider's name
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	Tools    bool   `json:"tools"`
	Why      string `json:"why,omitempty"`    // why it can't be picked
	Health   string `json:"health,omitempty"` // ok, resting, failing, off (no tools), "" (not tried yet)
	Status   string `json:"status,omitempty"` // one plain word: Working, Resting, Shaky, Not answering, Ready, Chat only
	Free     bool   `json:"free,omitempty"`
	Current  bool   `json:"current,omitempty"`
}

// MenuGroup is one provider's models in the menu.
type MenuGroup struct {
	Provider string      `json:"provider"`
	Short    string      `json:"short"`
	Models   []MenuModel `json:"models"`
}

// ModelMenuView is the whole menu: the chat's choice, recent picks, then every ready provider's models.
type ModelMenuView struct {
	Current ChatModelView `json:"current"`
	Def     string        `json:"def,omitempty"` // what "Use my default" means: "Auto" or the default model's short name
	Recent  []MenuModel   `json:"recent"`
	Groups  []MenuGroup   `json:"groups"`
}

const maxRecentModels = 5

// chatModelMu guards Prefs.ChatModels and Prefs.RecentModels. Both are replaced whole (copy on write), so a
// turn reading them never races a pick.
var chatModelMu sync.Mutex

// modelChat is the chat on screen and the key its choice is kept under ("" while a new chat has no id yet).
func (a *App) modelChat() (*session, string) {
	s := a.screen()
	a.mu.Lock()
	defer a.mu.Unlock()
	return s, s.id
}

func packEntry(e config.Entry) string { return e.Provider + "|" + e.Model }

func unpackEntry(v string) config.Entry {
	p, m, _ := strings.Cut(v, "|")
	return config.Entry{Provider: p, Model: m}
}

// chatChoice is the chat's own choice, if it has one (provider "auto" for Auto). A new chat keeps its pick on
// the session until it gets an id; the first turn moves it into prefs.
func (a *App) chatChoice(s *session, id string) (config.Entry, bool) {
	chatModelMu.Lock()
	defer chatModelMu.Unlock()
	if id != "" {
		if e, ok := a.prefs.ChatModels[id]; ok && e.Provider != "" {
			return e, true
		}
	}
	if s != nil && s.pick != "" {
		return unpackEntry(s.pick), true
	}
	return config.Entry{}, false
}

// usableChoice says whether a chat's saved choice can still answer: Auto always can; a model needs a known,
// set-up provider and tools.
func (a *App) usableChoice(e config.Entry) bool {
	if e.Provider == config.Auto {
		return true
	}
	p, known := config.ProviderByID(e.Provider)
	if !known || p.ID == config.KeylessID || !llm.CanUseTools(e.Provider, e.Model) {
		return false
	}
	return len(a.cfg.AllKeys(p.ID)) > 0 || config.Keyless(p.ID) || config.IsCustom(p.ID) && p.BaseURL != ""
}

// turnCfg is the config a chat's turn routes with: the saved config, with the chat's own model (or Auto) as
// the default when it has one. The copy is never saved. A choice that can't answer any more (its key was
// removed, it turned out not to call tools) is skipped, so the chat follows Settings › Models.
func (a *App) turnCfg(s *session) *config.Config {
	if a.cfg == nil || s == nil {
		return a.cfg
	}
	a.mu.Lock()
	id, pick := s.id, s.pick
	a.mu.Unlock()
	if pick != "" && id != "" { // the chat got its id: keep its pick by it from now on
		a.setChatChoice(id, unpackEntry(pick))
		a.mu.Lock()
		s.pick = ""
		a.mu.Unlock()
		a.savePrefs()
	}
	e, ok := a.chatChoice(s, id)
	if !ok || !a.usableChoice(e) {
		return a.cfg
	}
	c := *a.cfg
	if e.Provider == config.Auto {
		c.Default = nil
	} else {
		c.Default = &config.Entry{Provider: e.Provider, Model: e.Model}
	}
	return &c
}

func shortModel(m string) string {
	if i := strings.LastIndex(m, "/"); i >= 0 && i < len(m)-1 {
		m = m[i+1:]
	}
	if r := []rune(m); len(r) > 22 {
		m = string(r[:21]) + "…"
	}
	return m
}

func autoView(own bool) ChatModelView {
	return ChatModelView{Auto: true, Provider: config.Auto, Label: "Auto", Short: "Auto", Own: own}
}

func (a *App) chatModelView(s *session, id string) ChatModelView {
	e, own := a.chatChoice(s, id)
	if own && !a.usableChoice(e) {
		own = false
	}
	if !own {
		if a.cfg.IsAuto() {
			return autoView(false)
		}
		e = *a.cfg.Default
		if e.Model == "" {
			e.Model = a.cfg.Model(e.Provider)
		}
	}
	if e.Provider == config.Auto {
		return autoView(own)
	}
	return ChatModelView{Provider: e.Provider, Model: e.Model, Label: providerShort(a.cfg, e.Provider) + " · " + e.Model, Short: shortModel(e.Model), Own: own}
}

// providerShort is the provider's short name, the user's own name for a custom service.
func providerShort(c *config.Config, id string) string {
	if id == config.Custom && c != nil && strings.TrimSpace(c.CustomName) != "" {
		return strings.TrimSpace(c.CustomName)
	}
	return config.Name(id)
}

// ChatModel is the model the chat on screen answers with.
func (a *App) ChatModel() ChatModelView {
	a.waitReady()
	s, id := a.modelChat()
	return a.chatModelView(s, id)
}

// SetChatModel gives the chat on screen its own model. provider "auto" is Auto; "" makes the chat follow
// Settings › Models again. A model that can't call tools is refused with a plain reason.
func (a *App) SetChatModel(provider, model string) ChatModelView {
	a.waitReady()
	s, id := a.modelChat()
	provider, model = strings.TrimSpace(provider), strings.TrimSpace(model)
	var e config.Entry
	switch provider {
	case "":
		a.setChatChoice(id, config.Entry{})
	case config.Auto:
		e = config.Entry{Provider: config.Auto}
	default:
		if model == "" {
			model = a.cfg.Model(provider)
		}
		e = config.Entry{Provider: provider, Model: model}
		if p, ok := config.ProviderByID(provider); !ok || p.ID == config.KeylessID {
			v := a.chatModelView(s, id)
			v.Error = "That model isn't available."
			return v
		}
		if !llm.CanUseTools(provider, model) {
			v := a.chatModelView(s, id)
			v.Error = shortModel(model) + " can't use tools, so it can't do work in a chat."
			return v
		}
		if !a.usableChoice(e) {
			v := a.chatModelView(s, id)
			v.Error = "That model isn't set up yet. Add it in Settings › Models."
			return v
		}
		a.noteRecentModel(e)
	}
	if provider != "" {
		if id == "" {
			a.mu.Lock()
			s.pick = packEntry(e)
			a.mu.Unlock()
		} else {
			a.setChatChoice(id, e)
		}
	}
	a.mu.Lock()
	s.pin = "" // a new choice starts fresh, not on the route the old model answered with
	if provider == "" {
		s.pick = ""
	}
	a.mu.Unlock()
	a.savePrefs()
	if provider != "" && provider != config.Auto {
		go a.checkToolsAsync(provider, model)
	}
	return a.chatModelView(s, id)
}

// setChatChoice keeps (or, with an empty entry, forgets) a chat's own model.
func (a *App) setChatChoice(id string, e config.Entry) {
	if id == "" {
		return
	}
	chatModelMu.Lock()
	defer chatModelMu.Unlock()
	m := make(map[string]config.Entry, len(a.prefs.ChatModels)+1)
	for k, v := range a.prefs.ChatModels {
		m[k] = v
	}
	if e.Provider == "" {
		delete(m, id)
	} else {
		m[id] = e
	}
	a.prefs.ChatModels = m
}

func (a *App) noteRecentModel(e config.Entry) {
	chatModelMu.Lock()
	defer chatModelMu.Unlock()
	out := []config.Entry{e}
	for _, r := range a.prefs.RecentModels {
		if (r.Provider != e.Provider || r.Model != e.Model) && len(out) < maxRecentModels {
			out = append(out, r)
		}
	}
	a.prefs.RecentModels = out
}

// healthWords turns the router's health of one model into a dot and one plain word.
func healthWords(st llm.TargetStatus) (string, string) {
	switch {
	case st.Cooling > 0:
		return "resting", "Resting"
	case st.OK > 0 && st.Fails > st.OK:
		return "failing", "Shaky"
	case st.OK > 0:
		return "ok", "Working"
	case st.Fails > 0:
		return "failing", "Not answering"
	}
	return "", ""
}

// ModelMenu lists what the composer's model menu offers. It never waits on the network: each provider's models
// come from the built-in table and the last list fetched with its key.
func (a *App) ModelMenu() ModelMenuView {
	a.waitReady()
	s, id := a.modelChat()
	cur := a.chatModelView(s, id)
	out := ModelMenuView{Current: cur, Def: a.defaultShort()}
	health := map[string]llm.TargetStatus{}
	for _, st := range llm.Status(a.cfg) {
		health[st.Provider+"|"+st.Model] = st
	}
	row := func(p config.Provider, mi llm.ModelInfo) MenuModel {
		r := MenuModel{Provider: p.ID, Short: config.Name(p.ID), ID: mi.ID, Name: mi.Name, Free: mi.Free}
		r.Tools = mi.Tools != llm.No && llm.CanUseTools(p.ID, mi.ID)
		if !r.Tools {
			r.Why = "Can't use tools, so it can't do work or Design"
			r.Health, r.Status = "off", "Chat only"
		} else if st, ok := health[p.ID+"|"+mi.ID]; ok {
			r.Health, r.Status = healthWords(st)
		}
		if r.Tools && r.Status == "" {
			r.Status = "Ready"
		}
		r.Current = !cur.Auto && cur.Provider == p.ID && cur.Model == mi.ID
		return r
	}
	byKey := map[string]MenuModel{}
	for _, pv := range a.providerViews() {
		if !pv.Ready || pv.ID == config.KeylessID {
			continue
		}
		p, _ := config.ProviderByID(pv.ID)
		key := ""
		if ks := a.cfg.AllKeys(pv.ID); len(ks) > 0 {
			key = ks[0]
		}
		ml := llm.OptionsCached(p, key)
		g := MenuGroup{Provider: pv.ID, Short: pv.Short}
		if pv.ID == config.Custom && pv.Base != "" && pv.Model == "" && len(ml.Models) == 0 {
			continue
		}
		seen := map[string]bool{}
		add := func(mi llm.ModelInfo) {
			if mi.ID == "" || seen[mi.ID] {
				return
			}
			seen[mi.ID] = true
			r := row(p, mi)
			g.Models = append(g.Models, r)
			byKey[pv.ID+"|"+mi.ID] = r
		}
		if pv.Model != "" { // the provider's chosen model first
			found := false
			for _, mi := range ml.Models {
				if mi.ID == pv.Model {
					add(mi)
					found = true
				}
			}
			if !found {
				add(llm.ModelInfo{ID: pv.Model})
			}
		}
		chatModelMu.Lock()
		only := a.prefs.UseModels[pv.ID]
		chatModelMu.Unlock()
		if len(only) > 0 { // the models ticked when it was added, in that order
			info := map[string]llm.ModelInfo{}
			for _, mi := range ml.Models {
				info[mi.ID] = mi
			}
			for _, id := range only {
				if mi, ok := info[id]; ok {
					add(mi)
				} else {
					add(llm.Info(pv.ID, id))
				}
			}
		} else {
			for _, mi := range ml.Models {
				add(mi)
			}
		}
		// Tool-capable models before the rest; otherwise keep the catalog's order.
		sort.SliceStable(g.Models, func(i, j int) bool { return g.Models[i].Tools && !g.Models[j].Tools })
		out.Groups = append(out.Groups, g)
	}
	chatModelMu.Lock()
	recent := a.prefs.RecentModels
	chatModelMu.Unlock()
	for _, e := range recent {
		if r, ok := byKey[e.Provider+"|"+e.Model]; ok {
			out.Recent = append(out.Recent, r)
		}
	}
	return out
}

// defaultShort names the default from Settings › Models in a word or two.
func (a *App) defaultShort() string {
	if a.cfg == nil || a.cfg.IsAuto() || a.cfg.Default == nil {
		return "Auto"
	}
	m := a.cfg.Default.Model
	if m == "" {
		m = a.cfg.Model(a.cfg.Default.Provider)
	}
	return shortModel(m)
}
