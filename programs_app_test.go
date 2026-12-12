package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// "Add a program": a plain command is checked, added with its models, and removed with Remove.
func TestAddProgramFlow(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script")
	}
	a := pickApp(t)
	prog := filepath.Join(t.TempDir(), "askbot")
	_ = os.WriteFile(prog, []byte("#!/bin/sh\ncat >/dev/null\necho hello\n"), 0o755)
	d := ProgramDraft{Name: "Ask Bot", Program: prog, Kind: "cmd", Args: `--model {model} "two words"`, Models: "fast, smart"}
	if got := programArgs(d.Args); len(got) != 3 || got[2] != "two words" {
		t.Fatalf("args: %q", got)
	}
	c := a.CheckProgram(d)
	if !c.OK || len(c.Models) != 2 || c.Models[0].ID != "fast" || !c.Models[0].Suggest {
		t.Fatalf("check: %+v", c)
	}
	if llm.IsUserHarness("cli-my-ask-bot") {
		t.Fatal("a check must not save")
	}
	r := a.SaveProgram(d, []string{"smart"})
	if !r.OK || r.Model != "smart" {
		t.Fatalf("save: %+v", r)
	}
	if _, ok := config.ProviderByID("cli-my-ask-bot"); !ok || a.cfg.Model("cli-my-ask-bot") != "smart" {
		t.Fatal("added program should be a provider using the ticked model")
	}
	a.RemoveProvider("cli-my-ask-bot")
	if _, ok := config.ProviderByID("cli-my-ask-bot"); ok || llm.IsUserHarness("cli-my-ask-bot") {
		t.Fatal("Remove should take the program out of harnesses.json and the list")
	}
	if c := a.CheckProgram(ProgramDraft{Program: "no-such-agent-xyz"}); c.OK || c.Error == "" {
		t.Fatalf("missing: %+v", c)
	}
}

// add_model_program from the chat: a program on this computer becomes a model source, asking first in Ask mode and
// never in Plan. Perch is a program Argus knows, so it is found with its ACP arguments.
func TestAddModelProgramTool(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script")
	}
	a := pickApp(t)
	s := a.screen()
	prog := filepath.Join(t.TempDir(), "termbot")
	_ = os.WriteFile(prog, []byte("#!/bin/sh\n[ -n \"$1\" ] && exit 1\ncat >/dev/null\necho hello\n"), 0o755)
	call := func(args string) string {
		var c llm.ToolCall
		c.Function.Name, c.Function.Arguments = pureProgramName, args
		return a.pureProgramRun(withDeclines(context.Background()), s, c)
	}
	oldK := pureConfirmHook
	t.Cleanup(func() { pureConfirmHook = oldK })
	asked := ""
	pureConfirmHook = func(d string) bool { asked = d; return false }
	a.prefs.Composer.Approval = "ask"
	if res := call(`{"program":"` + prog + `"}`); res != "Not added: the user declined." || asked != prog {
		t.Fatalf("ask: %q (%q)", res, asked)
	}
	a.prefs.Composer.WorkMode = "plan"
	if res := call(`{"program":"x"}`); res != "Not added: Plan mode." {
		t.Fatalf("plan: %q", res)
	}
	a.prefs.Composer.WorkMode = ""
	a.prefs.Composer.Approval = "autopilot"
	if res := call(`{}`); !strings.HasPrefix(res, "Not added: the call named no program.") {
		t.Fatalf("empty: %q", res)
	}
	res := call(`{"program":"` + prog + `","name":"Term Bot"}`)
	if !strings.HasPrefix(res, "Added Term Bot ("+prog+") to the model picker with 1 model: default. Its default model is default; this chat's model is unchanged.") {
		t.Fatalf("added: %q", res)
	}
	if _, ok := config.ProviderByID("cli-my-term-bot"); !ok || !llm.IsUserHarness("cli-my-term-bot") {
		t.Fatal("not a provider")
	}
	if res := call(`{"program":"no-such-agent-xyz"}`); !strings.HasPrefix(res, "Not added: ") {
		t.Fatalf("missing: %q", res)
	}
	if llm.KnownHarnessID("perch") != "cli-perch" || llm.KnownHarnessID("termbot") != "" {
		t.Fatal("perch should be a known program")
	}
	if b, _ := json.Marshal(pureProgramTools()); len(b) > 800 {
		t.Fatalf("schema %d bytes", len(b))
	}
}

// Live (runs when perch, from npm perchai-cli, is on PATH): add_model_program finds Perch as the program Argus knows
// and talks ACP to it. Without a Perch sign-in the result says why it couldn't list models; either way it is a fact.
func TestAddModelProgramPerchLive(t *testing.T) {
	if _, err := exec.LookPath("perch"); err != nil {
		t.Skip("perch isn't installed")
	}
	a := pickApp(t)
	a.prefs.Composer.Approval = "autopilot"
	var c llm.ToolCall
	c.Function.Name, c.Function.Arguments = pureProgramName, `{"program":"perch"}`
	res := a.pureProgramRun(withDeclines(context.Background()), a.screen(), c)
	t.Logf("perch: %s", res)
	if !strings.HasPrefix(res, "Added Perch (") && !strings.HasPrefix(res, "Not added: Perch was found at ") {
		t.Fatalf("perch: %q", res)
	}
}
