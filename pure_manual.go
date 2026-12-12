package main

// argus_docs (the owner, 2026-12-12: "Does Argus come with its own docs it can look up?"). Asked about itself, Argus
// searched the user's files (toolcheck.json) for over a minute. The guide is built into the binary (internal/manual):
// how features, modes, commands, settings, keys, memory, the browser and the rest work, plus a live page of the tools
// this build sends. One local call, no network; argus_status stays the tool for live state (keys, models).

import (
	"encoding/json"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/manual"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

var pureManualOn = true

const pureManualName = "argus_docs"

var pureManualDesc = brand.NAME + "'s built-in user guide: how its features, modes and approvals, slash commands and shortcuts, models and API keys, memory, skills and notes, the browser, terminal and Linux instances, bots and agents, music and video, the phone link, privacy and data, and troubleshooting work, plus a live page of this chat's tools. query searches it and returns the best sections; page returns one page whole; with neither, the list of pages."

func pureManualTools() []llm.Tool {
	return []llm.Tool{pureTool(pureManualName, pureManualDesc, map[string]any{
		"query": str("Words to search for"),
		"page":  str("A page id or title from the list"),
	})}
}

// pureManualToolsPage is the live "tools" page: every tool this build's chat sends, with its description.
func pureManualToolsPage() manual.Page {
	p := manual.Page{ID: "tools", Title: "Tools in this chat", Summary: "What each of " + brand.NAME + "'s chat tools does, read from this build."}
	for _, t := range pureSet() {
		d := t.Function.Description
		if i := strings.Index(d, ". "); i > 0 && i < 300 {
			d = d[:i+1]
		}
		p.Sections = append(p.Sections, manual.Section{Heading: t.Function.Name, Body: d})
	}
	return p
}

// manualAnswer answers a guide lookup (shared by the pure chat and the old loop).
func manualAnswer(m map[string]any) string {
	live := pureManualToolsPage()
	if pg := strings.TrimSpace(tools.ArgS(m, "page")); pg != "" {
		if out, ok := manual.Find(pg, live); ok {
			return out
		}
		return "No page " + pg + ". The pages:\n" + manual.Index(live)
	}
	if q := strings.TrimSpace(tools.ArgS(m, "query")); q != "" {
		if out := manual.Search(q, 3, live); out != "" {
			return out
		}
		return "Nothing in the guide matches \"" + q + "\". The pages:\n" + manual.Index(live)
	}
	return brand.NAME + "'s guide. The pages:\n" + manual.Index(live)
}

func (a *App) pureManualRun(c llm.ToolCall) string {
	m := map[string]any{}
	if strings.TrimSpace(c.Function.Arguments) != "" {
		if err := json.Unmarshal([]byte(c.Function.Arguments), &m); err != nil {
			return "Not run: the arguments weren't valid JSON."
		}
	}
	return manualAnswer(m)
}

func init() {
	tools.Register(pureManualName, pureManualDesc,
		[][3]string{{"query", "string", "Words to search for"}, {"page", "string", "A page id or title from the list"}},
		nil, func(e *tools.Env, args map[string]any) string { return manualAnswer(args) })
}
