package llm

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

func fakeProgram(t *testing.T, mode string) (home, path string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake program is a shell script")
	}
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ARGUS_HOME", filepath.Join(home, ".argus"))
	path = filepath.Join(home, "tools", "mybot")
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	script := "#!/bin/sh\nARGUS_HARNESS_HELPER=" + mode + " exec " + os.Args[0] + " -test.run='^TestHarnessHelper$' -- \"$@\"\n"
	_ = os.WriteFile(path, []byte(script), 0o755)
	return home, path
}

// A program added by hand is checked (ACP found on its own), saved to harnesses.json, found again at
// startup, and removed cleanly.
func TestUserProgramAddCheckRemove(t *testing.T) {
	_, path := fakeProgram(t, "acp")
	c, err := CheckProgram(context.Background(), "My Bot", "~/tools/mybot", "auto", nil, []string{" extra "})
	if err != nil {
		t.Fatal(err)
	}
	if c.Harness.Kind != KindACP || strings.Join(c.Harness.Args, " ") != "acp" || c.Harness.Path != path || c.Harness.ID != "cli-my-my-bot" {
		t.Fatalf("%+v", c.Harness)
	}
	if len(c.Models) != 3 || c.Models[2] != "extra" {
		t.Fatalf("its models plus the typed one: %v", c.Models)
	}
	if err := SaveUserHarness(c.Harness); err != nil {
		t.Fatal(err)
	}
	if _, ok := config.ProviderByID("cli-my-my-bot"); !ok || !IsUserHarness("cli-my-my-bot") {
		t.Fatal("saved program should be a provider")
	}
	harnessMu.Lock()
	delete(harnesses, "cli-my-my-bot")
	harnessMu.Unlock()
	DiscoverHarnesses()
	if h, ok := HarnessByID("cli-my-my-bot"); !ok || h.Kind != KindACP {
		t.Fatalf("found again from harnesses.json: %v %+v", ok, h)
	}
	if !RemoveUserHarness("cli-my-my-bot") {
		t.Fatal("remove")
	}
	if _, ok := config.ProviderByID("cli-my-my-bot"); ok {
		t.Fatal("removed program should leave the provider list")
	}
	if _, ok := HarnessByID("cli-my-my-bot"); ok || IsUserHarness("cli-my-my-bot") {
		t.Fatal("removed program should be gone")
	}
}

func TestUserProgramPlainCommandAndErrors(t *testing.T) {
	_, path := fakeProgram(t, "cmd")
	c, err := CheckProgram(context.Background(), "", path, KindCmd, []string{"--model", "{model}"}, nil)
	if err != nil || c.Harness.Kind != KindCmd || c.Models[0] != "default" || c.Harness.Name != "Mybot" {
		t.Fatalf("%v %+v", err, c)
	}
	if _, err := CheckProgram(context.Background(), "", "no-such-agent-xyz", "auto", nil, nil); err == nil || !strings.Contains(err.Error(), "Couldn't find") {
		t.Fatalf("missing program: %v", err)
	}
	_, p2 := fakeProgram(t, "cmd")
	if _, err := CheckProgram(context.Background(), "", p2, KindACP, []string{"acp"}, nil); err == nil || !strings.Contains(err.Error(), "didn't answer in ACP mode") {
		t.Fatalf("a non-ACP program picked as ACP should say so: %v", err)
	}
}
