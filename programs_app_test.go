package main

import (
	"os"
	"path/filepath"
	"runtime"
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
