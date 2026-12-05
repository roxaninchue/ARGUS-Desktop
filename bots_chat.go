package main

// Unreleased (the owner, 2026-12-04: "add the elements of the argus chat to the bots"): an agent's thread has the main
// chat's model pill and Retry. A bot's own model is kept with the chats' choices (Prefs.ChatModels) under
// "bot:<id>", so the same menu, health words and tool check apply; a bot with no choice follows Settings › Models.

import (
	"context"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/cloudai"
	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func botModelKey(id string) string { return "bot:" + id }

// BotModel is the model a bot answers with.
func (a *App) BotModel(id string) ChatModelView {
	a.waitReady()
	return a.chatModelView(nil, botModelKey(id))
}

// SetBotModel gives a bot its own model. provider "auto" is Auto; "" makes it follow Settings › Models again.
// A model that can't call tools, or isn't set up, is refused with a plain reason, as in a chat.
func (a *App) SetBotModel(id, provider, model string) ChatModelView {
	a.waitReady()
	key := botModelKey(id)
	if _, _, ok := botFind(id); !ok || id == botManagerID {
		v := a.chatModelView(nil, key)
		v.Error = "That agent isn't on your team any more."
		return v
	}
	provider, model = strings.TrimSpace(provider), strings.TrimSpace(model)
	var e config.Entry
	switch provider {
	case "":
	case config.Auto:
		e = config.Entry{Provider: config.Auto}
	default:
		if model == "" {
			model = a.cfg.Model(provider)
		}
		e = config.Entry{Provider: provider, Model: model}
		if p, ok := config.ProviderByID(provider); !ok || p.ID == config.KeylessID {
			v := a.chatModelView(nil, key)
			v.Error = "That model isn't available."
			return v
		}
		if !llm.CanUseTools(provider, model) {
			v := a.chatModelView(nil, key)
			v.Error = shortModel(model) + " can't use tools, so it can't do an agent's work."
			return v
		}
		if !a.usableChoice(e) {
			v := a.chatModelView(nil, key)
			v.Error = "That model isn't set up yet. Add it in Settings › Models."
			return v
		}
		a.noteRecentModel(e)
	}
	a.setChatChoice(key, e)
	a.savePrefs()
	if provider != "" && provider != config.Auto {
		go a.checkToolsAsync(provider, model)
	}
	return a.chatModelView(nil, key)
}

// botTurnCfg is the config a bot's turn routes with: Settings › Models, with the bot's own model (or Auto) as
// the default when it has a usable one. The copy is never saved.
func (a *App) botTurnCfg(id string) *config.Config {
	if a.cfg == nil {
		return a.cfg
	}
	e, ok := a.chatChoice(nil, botModelKey(id))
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

// botForgetModel drops a deleted bot's model choice.
func (a *App) botForgetModel(id string) {
	if _, own := a.chatChoice(nil, botModelKey(id)); own {
		a.setChatChoice(botModelKey(id), config.Entry{})
		a.savePrefs()
	}
}

// botRetryCut is the thread with the answer to its newest message taken off, and that message. ok is false when
// there is nothing to ask again (no message of yours yet, or one is still queued).
func botRetryCut(hist []BotMsg) ([]BotMsg, BotMsg, bool) {
	for i := len(hist) - 1; i >= 0; i-- {
		if hist[i].Queued {
			return hist, BotMsg{}, false
		}
		if hist[i].Role == "user" {
			return hist[:i+1], hist[i], true
		}
	}
	return hist, BotMsg{}, false
}

// BotRetry asks a bot its newest message again: its last answer leaves the thread and it starts over, as Retry
// does in the main chat. "busy" while it is working.
func (a *App) BotRetry(id string) string {
	if id == "" || id == botManagerID {
		return "invalid"
	}
	if _, _, ok := botFind(id); !ok {
		return "not_found"
	}
	for _, in := range a.termOwnedBy(id) {
		cuHaltClearInstance(in)
	}
	botMu.Lock()
	if _, busy := botRuns[id]; busy {
		botMu.Unlock()
		return "busy"
	}
	keep, u, ok := botRetryCut(loadBotThread(id))
	if !ok {
		botMu.Unlock()
		return "nothing"
	}
	_ = saveBotThread(id, keep)
	// A task Argus or a teammate handed over has already been answered to them; asking again here is yours.
	job := botJob{Text: u.Content, From: "user", At: u.At, Files: u.Files}
	ctx, cancel := context.WithCancel(cloudai.WithTurn(a.botCtx(), cloudai.NewTurn()))
	botRuns[id] = cancel
	botGen[id]++
	gen := botGen[id]
	botMu.Unlock()
	go a.botLoop(ctx, id, gen, job)
	return "ok"
}
