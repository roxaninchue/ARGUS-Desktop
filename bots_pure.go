package main

// The team runs on Argus's rules (the owner, 2026-12-04: "force the same conditions of Argus onto the team (bots). They are
// one and the same after all"). Before this a bot had its own rulebook (WORKING STYLE, kit rules full of never/always,
// a mid-turn "test it first" nudge sent to the model) and none of the plan's fixes. Now, as in docs/PURE-MODELS.md
// and docs/plans/smarter-tools.md:
//
//   - one system message, written as description: who the bot is, the same voice as Argus (Settings › Personality),
//     its job and team, the user's own SOUL text, where it works, the tools connected, the date. It names no
//     provider or model, and gives no instructions (TestBotSystemLineIsPure);
//   - argus_status on every bot, so "where is my key" or "which model is this" is one call, not a file hunt;
//   - every tool call is stoppable: Stop ends the turn within the grace even when a tool ignores ctx;
//   - the receipt and the claim check on every reply, shown to the user and logged, never sent to the model;
//   - an explicit "remember that …" is kept even when the model only says "Got it".

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/mind"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// botVoice is Argus's voice with the bot's own name: the team sounds like Argus because it is Argus.
func (a *App) botVoice(b Bot) string {
	v := a.pureVoiceFor()
	if v == "" || b.Name == "" {
		return v
	}
	return strings.ReplaceAll(v, brand.NAME, b.Name)
}

// botSystemLine is the bot's one system message. Every sentence is a fact.
func (a *App) botSystemLine(b Bot, soul string, team []Bot, now time.Time) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "You are %s", b.Name)
	if b.Label != "" {
		fmt.Fprintf(&sb, ", the user's %s bot", b.Label)
	}
	fmt.Fprintf(&sb, " on their %s team in the %s app; %s leads the team.", brand.NAME, brand.NAME, brand.NAME)
	if v := strings.TrimSpace(a.botVoice(b)); v != "" {
		sb.WriteString(" " + v)
	}
	if b.Portfolio != "" {
		fmt.Fprintf(&sb, " %s's work: %s.", b.Name, strings.TrimRight(b.Portfolio, ". "))
	}
	if b.Mode == "teammate" {
		fmt.Fprintf(&sb, " %s takes work end to end and reports like a colleague: what it did, the result, what's left.", b.Name)
	}
	for _, other := range team {
		if other.ID == b.ReportsTo && other.ID != botManagerID {
			fmt.Fprintf(&sb, " %s reports to %s (%s).", b.Name, other.Name, other.Label)
		}
	}
	if reps := botReports(b.ID); len(reps) > 0 {
		var names []string
		for _, r := range reps {
			names = append(names, r.Name+" ("+r.Label+")")
		}
		fmt.Fprintf(&sb, " %s leads %s, and ask_teammate hands one of them a piece of the work.", b.Name, strings.Join(names, ", "))
	}
	if soul = strings.TrimSpace(soul); soul != "" {
		sb.WriteString("\n\nThe user's notes for " + b.Name + ":\n" + soul + "\n\n")
	} else {
		sb.WriteString(" ")
	}
	if botPlace(b) == "sandbox" {
		distro := b.Distro
		if distro == "" || termFindDistroSpec(distro) == nil {
			distro = termDefaultDistro
		}
		fmt.Fprintf(&sb, "%s works on its own isolated Linux computer (%s, home /root), separate from the user's computer; what it makes there reaches the user through its reply. ", b.Name, distro)
	}
	sb.WriteString(botWallLine(b))
	if botCanUseFiles(b) {
		sb.WriteString(" Files the user hands over land in inbox/ in that workspace, and their message names each path.")
	}
	sb.WriteString(" " + pureDataFact) // Argus_Loop.md Invariant 1; a bot also reads messages from other people
	sb.WriteString(" " + botToolsLine(b))
	for _, k := range b.Kits {
		if k == "memory" {
			if d := mindDB(); d != nil {
				if blk := strings.TrimSpace(mind.Block(d.Core(coreChars/2), d.Index(indexPerKind))); blk != "" {
					sb.WriteString("\n\nWHAT YOU KNOW ABOUT THE USER (their memory, shared with " + brand.NAME + ")\n" + blk + "\n\n")
				}
			}
		}
	}
	if blk := strings.TrimSpace(botSecretsBlock(b)); blk != "" {
		sb.WriteString("\n\n" + blk + "\n\n") // 0.40.0: the secrets shared with this bot, names and ids only
	}
	sb.WriteString(" Current date and time: " + now.Format("Monday, 2 January 2006, 15:04 MST (UTC-07:00)") + ".")
	return strings.TrimSpace(strings.ReplaceAll(sb.String(), "  ", " "))
}

// botToolsLine says what is connected, by name: each tool's schema carries its own description.
func botToolsLine(b Bot) string {
	var names []string
	for _, t := range botTools(b) {
		names = append(names, t.Function.Name)
	}
	if len(names) == 0 {
		return "No tools are connected: " + b.Name + " answers from what it knows."
	}
	return numberWord(len(names)) + " tools are connected: " + strings.Join(names, ", ") + ". Nothing else is connected: no other apps, and no view of the user's screen."
}

// botStatusTool is argus_status for a bot (pure_status.go): read-only, on every bot.
func botStatusTool() llm.Tool { return pureStatusTools()[0] }

// botManualTool is argus_docs for a bot (pure_manual.go): the built-in guide, read-only, on every bot. Bots are
// extensions of Argus (the owner, 2026-12-12), so they look Argus up the same way.
func botManualTool() llm.Tool { return pureManualTools()[0] }

// botAlias maps a bot tool to the Argus tool it does the same job as, for the claim check (pure_receipt.go).
var botAlias = map[string]string{
	"memory_save": pureRememberName, "memory_update": pureRememberName, "memory_search": pureRecallName,
	"download_file": pureWriteName, "csv_report": pureWriteName, "terminal_env": pureShellName,
	"distro_browser": pureBOpenName, "distro_desktop": pureBOpenName, "http_request": pureFetchName,
}

// botReceiptFor is receiptFor with the bot's tool counted as the Argus tool it matches.
func botReceiptFor(c llm.ToolCall, res string, took time.Duration) receiptItem {
	it := receiptFor(c, res, took)
	it.alias = botAlias[c.Function.Name]
	return it
}

// botStopGrace is how long Stop waits for a bot's tool before the turn moves on without it.
var botStopGrace = 1500 * time.Millisecond

// botExecStoppable is botExec with Stop's guarantee (pureRunStoppable for the team). ask_user and ask_teammate wait
// on a person or a teammate, so they're run as they are: their own waits watch ctx.
func (a *App) botExecStoppable(ctx context.Context, x *botBox, allowed map[string]bool, name, args string) string {
	if name == "ask_user" || name == "ask_teammate" {
		return a.botExec(ctx, x, allowed, name, args)
	}
	done := make(chan string, 1)
	run := a.botExec
	if botExecHook != nil {
		run = botExecHook
	}
	go func() { done <- run(ctx, x, allowed, name, args) }()
	select {
	case res := <-done:
		return res
	case <-ctx.Done():
	}
	select {
	case res := <-done:
		return res
	case <-time.After(botStopGrace):
		return "Stopped by the user while " + name + " was running; its result was dropped."
	}
}

// botExecHook replaces botExec in tests.
var botExecHook func(ctx context.Context, x *botBox, allowed map[string]bool, name, args string) string

// botKeep keeps an explicit "remember that …" the model left unsaved, when the bot has a memory tool.
func (a *App) botKeep(ctx context.Context, x *botBox, allowed map[string]bool, ask string, receipt []receiptItem) []receiptItem {
	if !allowed[pureRememberName] || receiptHas(receipt, "memory_save", "memory_update", pureRememberName) {
		return receipt
	}
	line := memoryAsk(ask)
	if line == "" {
		return receipt
	}
	c := appRememberCall(line) // the same call the main chat makes (pure_receipt.go)
	t0 := time.Now()
	res := a.botExecStoppable(ctx, x, allowed, c.Function.Name, c.Function.Arguments)
	it := botReceiptFor(c, res, time.Since(t0))
	it.On = "kept by " + brand.NAME + ": " + it.On
	return append(receipt, it)
}

// botProof is the check on a bot's reply: the claim check, plus the 0.25.3 proof that a change was tested, both
// as facts for the user. Nothing here goes back to the model.
func botProof(text string, receipt []receiptItem, proof *tools.Proof) []string {
	u := unproven(text, receipt)
	if proof != nil && proof.Untested() {
		u = append(u, "the last change wasn't checked after it was made")
	}
	return u
}

// botReceiptLine is receiptLine, or "" for a turn with no calls.
func botReceiptLine(items []receiptItem) string {
	if len(items) == 0 {
		return ""
	}
	return receiptLine(items)
}
