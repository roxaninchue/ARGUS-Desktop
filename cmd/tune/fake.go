package main

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"

	"github.com/lacksonkapapahue/argus-desktop/internal/weights"
)

// Runner works a set of tasks once under one weights file and returns one row per task.
type Runner interface {
	Run(ctx context.Context, w weights.Weights, set string, tasks []string, run int) ([]Result, error)
	Model() string
}

// fakeModel is a scripted stand-in for a pinned model: no calls, no cost. Each task's outcome follows a rule tied to
// a weights field, chosen by a hash of the task's id, so the trainer's propose, gate, log and champion logic can be
// tested end to end. The kinds, by hash mod 20:
//
//	0-7    passes under any settings
//	8-10   needs output_cap_chars >= 16000; fails "tool output was cut at N characters"
//	11     needs stall_steps >= 20; fails "turn stopped: N steps in a row with nothing new"
//	12     needs shell_timeout_seconds >= 120; fails "command timed out after Ns"
//	13     fails when output_cap_chars > 32000: "context overflow: the request outgrew the model's window"
//	14-19  never passes; fails "tests still fail"
//
// On top, an outcome flips with probability Flip, drawn from the task, the run and the weights ID, so two runs of the
// same settings disagree the way a real model does. Tokens grow with output_cap_chars, so a bigger cap costs more.
type fakeModel struct {
	Flip float64
	Name string
}

func (f fakeModel) Model() string {
	if f.Name == "" {
		return "fake"
	}
	return f.Name
}

func h64(parts ...string) uint64 {
	s := sha256.New()
	for _, p := range parts {
		s.Write([]byte(p))
		s.Write([]byte{0})
	}
	return binary.BigEndian.Uint64(s.Sum(nil)[:8])
}

// fakeKind is a task's rule, 0-19.
func fakeKind(task string) int { return int(h64("kind", task) % 20) }

func (f fakeModel) Run(ctx context.Context, w weights.Weights, set string, tasks []string, run int) ([]Result, error) {
	var out []Result
	for _, t := range tasks {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		pass, why := true, ""
		switch k := fakeKind(t); {
		case k <= 7:
		case k <= 10:
			if w.OutputCapChars < 16000 {
				pass, why = false, fmt.Sprintf("tool output was cut at %d characters", w.OutputCapChars)
			}
		case k == 11:
			if w.StallSteps < 20 {
				pass, why = false, fmt.Sprintf("turn stopped: %d steps in a row with nothing new", w.StallSteps)
			}
		case k == 12:
			if w.ShellTimeoutSeconds < 120 {
				pass, why = false, fmt.Sprintf("command timed out after %ds", w.ShellTimeoutSeconds)
			}
		case k == 13:
			if w.OutputCapChars > 32000 {
				pass, why = false, "context overflow: the request outgrew the model's window"
			}
		default:
			pass, why = false, "tests still fail"
		}
		if float64(h64("flip", t, fmt.Sprint(run), w.ID(), set)%1_000_000)/1_000_000 < f.Flip {
			pass = !pass
			if pass {
				why = ""
			} else if why == "" {
				why = "tests still fail"
			}
		}
		out = append(out, Result{Task: t, Model: f.Model(), Weights: w.ID(), Run: run, Pass: pass, Set: set,
			TokensIn: 20000 + 2*w.OutputCapChars, TokensOut: 1500, Seconds: 30, Steps: 10, Tools: 8, Error: why})
	}
	return out, nil
}
