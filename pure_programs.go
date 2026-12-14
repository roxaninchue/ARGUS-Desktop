package main

// Unreleased (Finn, 12 Dec 2026: "give argus the ability to connect terminals to itself for model use… 'Hey now we
// have perch, set it up so I can use it here'"). add_model_program does from the chat what Settings › Providers &
// keys › "Add a program" does: an agent program on this computer becomes a model source in the model picker. A program
// Argus knows (Perch, OpenCode, Kimi…) is found again with its known launch arguments, so it isn't added twice at the
// next start; any other program goes through the same check as the form (ACP handshake, else a plain command). It
// starts the program to check it, so it asks like a command: a card in Ask and Auto, runs in Full access, not in Plan.

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

const pureProgramName = "add_model_program"

// pureProgramMax is how many of a program's models go in the picker.
const pureProgramMax = 12

func pureProgramTools() []llm.Tool {
	return []llm.Tool{pureTool(pureProgramName, "Adds an AI agent program on this computer (a CLI such as perch, opencode or kimi, or one of your own) as a model source in "+brand.NAME+"'s model picker. "+brand.NAME+" finds the program, starts it to check it (Agent Client Protocol, else a plain command: prompt on stdin, reply on stdout), lists its models and adds them. Returns the models added, or why it couldn't.",
		map[string]any{
			"program": map[string]any{"type": "string", "description": "Program name on PATH or full path, e.g. perch"},
			"name":    map[string]any{"type": "string", "description": "Name in the model picker"},
			"args":    map[string]any{"type": "string", "description": "Launch arguments, e.g. acp"},
		}, "program")}
}

// pureProgramHook replaces the check and save in tests: it gets the draft and returns the result line.
var pureProgramHook func(d ProgramDraft) string

func (a *App) pureProgramRun(ctx context.Context, s *session, c llm.ToolCall) string {
	var d ProgramDraft
	_ = json.Unmarshal([]byte(c.Function.Arguments), &d)
	d.Program, d.Name, d.Args = strings.TrimSpace(d.Program), strings.TrimSpace(d.Name), strings.TrimSpace(d.Args)
	if d.Program == "" {
		return "Not added: the call named no program. " + pureProgramName + " takes {\"program\": \"perch\"}."
	}
	if a.workMode() == "plan" {
		return "Not added: Plan mode."
	}
	if a.approval() != "autopilot" {
		d0 := turnDeclines(ctx)
		if d0 != nil && d0.declined != "" {
			return d0.heldLine("Not added:")
		}
		what := d.Program
		if d.Args != "" {
			what += " " + d.Args
		}
		if a.pureChoiceWith(ctx, "Add "+d.Program+" as a model?", what, brand.NAME+" starts it to check it and list its models.", "", map[string]any{"kind": "program"}) == 0 {
			if ctx.Err() != nil {
				return "Not run: the turn was stopped."
			}
			if d0 != nil {
				d0.declined, d0.what = d.Program, "a model program"
			}
			return "Not added: the user declined."
		}
	} else if r := a.pureFloor(ctx, strings.TrimSpace(d.Program+" "+d.Args), "Not added:", "a model program", map[string]any{"kind": "program"}); r != "" {
		return r // Full access starts the program: one that pushes or deletes the user's files still asks (Invariant 7)
	}
	if pureProgramHook != nil {
		return pureProgramHook(d)
	}
	return a.addModelProgram(ctx, d)
}

// addModelProgram adds the program and says what happened, as a fact.
func (a *App) addModelProgram(ctx context.Context, d ProgramDraft) string {
	if d.Args == "" {
		if h := knownProgram(d.Program); h != nil {
			ms, err := llm.HarnessModels(ctx, h.ID)
			if err != nil {
				return "Not added: " + h.Name + " was found at " + h.Path + " but listing its models failed: " + err.Error()
			}
			use := make([]string, 0, len(ms))
			for _, m := range ms {
				use = append(use, m.ID)
			}
			if len(use) == 0 {
				use = []string{"default"}
			}
			return programAdded(h.Name, h.Path, a.SaveProvider(ProviderDraft{ID: h.ID}, capList(use, pureProgramMax)), use)
		}
	}
	chk := a.CheckProgram(d)
	if !chk.OK {
		out := "Not added: " + chk.Error
		if chk.Hint != "" {
			out += " " + chk.Hint
		}
		return out
	}
	use := make([]string, 0, len(chk.Models))
	for _, m := range chk.Models {
		use = append(use, m.ID)
	}
	name := d.Name
	if name == "" {
		name = filepath.Base(d.Program)
	}
	r := a.SaveProgram(d, capList(use, pureProgramMax))
	if r.OK && chk.Note != "" {
		r.Note = strings.TrimSpace(chk.Note + " " + r.Note)
	}
	return programAdded(name, d.Program, r, use)
}

// knownProgram is the registered harness for a program Argus knows by name, found again now (it may have been
// installed after Argus started, or removed in Settings before). nil when Argus doesn't know it.
func knownProgram(program string) *llm.Harness {
	bin := strings.TrimSuffix(strings.ToLower(filepath.Base(program)), ".exe")
	id := llm.KnownHarnessID(bin)
	if id == "" {
		return nil
	}
	llm.UnhideHarness(strings.TrimPrefix(id, config.HarnessPrefix))
	llm.DiscoverHarnesses()
	if h, ok := llm.HarnessByID(id); ok {
		return h
	}
	return nil
}

func programAdded(name, path string, r KeyResult, found []string) string {
	if !r.OK {
		return "Not added: " + r.Error
	}
	shown := capList(found, pureProgramMax)
	out := fmt.Sprintf("Added %s (%s) to the model picker with %d model%s: %s. Its default model is %s; this chat's model is unchanged.", name, path, len(shown), plural(len(shown)), strings.Join(shown, ", "), r.Model)
	if len(found) > len(shown) {
		out += fmt.Sprintf(" %d more are listed in Settings › Providers & keys.", len(found)-len(shown))
	}
	if r.Note != "" {
		out += " " + r.Note
	}
	return out
}

func capList(s []string, n int) []string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
