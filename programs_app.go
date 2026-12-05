package main

// Settings › Providers & keys › "Add a program": any agent program on this computer, added by hand when
// discovery didn't find it. The check finds the program, tries the ACP handshake (or takes it as a plain
// command: prompt on stdin, reply on stdout) and lists its models; saving writes harnesses.json.

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// ProgramDraft is the "Add a program" form.
type ProgramDraft struct {
	Name    string `json:"name"`
	Program string `json:"program"` // a program name on PATH, or a full path
	Kind    string `json:"kind"`    // "auto", "acp" or "cmd"
	Args    string `json:"args"`    // launch arguments, space separated; {model} for a plain command
	Models  string `json:"models"`  // model names typed by hand, comma separated
}

func programArgs(s string) []string {
	var out []string
	var cur strings.Builder
	quote := rune(0)
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '"' || r == '\''):
			quote = r
		case quote == 0 && (r == ' ' || r == '\t'):
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

func (d ProgramDraft) check(ctx context.Context) (llm.ProgramCheck, error) {
	kind := strings.TrimSpace(d.Kind)
	if kind != llm.KindACP && kind != llm.KindCmd {
		kind = "auto"
	}
	return llm.CheckProgram(ctx, d.Name, d.Program, kind, programArgs(d.Args), strings.Split(d.Models, ","))
}

// CheckProgram finds the program and lists its models. It saves nothing.
func (a *App) CheckProgram(d ProgramDraft) ProviderCheck {
	a.waitReady()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	c, err := d.check(ctx)
	if err != nil {
		var pe *llm.ProgramError
		if errors.As(err, &pe) {
			return ProviderCheck{Error: pe.Msg, Hint: pe.Hint}
		}
		return ProviderCheck{Error: err.Error()}
	}
	out := ProviderCheck{OK: true, Note: c.Note}
	for i, m := range c.Models {
		out.Models = append(out.Models, FoundModel{ID: m, Tools: true, Suggest: i == 0})
	}
	return out
}

// SaveProgram adds the checked program as a provider with the ticked models.
func (a *App) SaveProgram(d ProgramDraft, use []string) KeyResult {
	a.waitReady()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	c, err := d.check(ctx)
	if err != nil {
		return KeyResult{Error: err.Error()}
	}
	if err := llm.SaveUserHarness(c.Harness); err != nil {
		return KeyResult{Error: "Couldn't save it: " + err.Error()}
	}
	r := a.SaveProvider(ProviderDraft{ID: c.Harness.ID}, use)
	if !r.OK {
		llm.RemoveUserHarness(c.Harness.ID)
	}
	return r
}
