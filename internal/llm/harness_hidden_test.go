package llm

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

// 0.33.2: a CLI Argus found by itself stays gone after Remove, and comes back once unhidden.
func TestHiddenHarnessStaysRemoved(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ARGUS_HOME", home)
	if config.Dir() != home {
		t.Skip("config dir not overridable here")
	}
	bin := t.TempDir()
	p := filepath.Join(bin, "claude")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	DiscoverHarnesses()
	if _, ok := HarnessByID(config.HarnessPrefix + "claude"); !ok {
		t.Fatal("claude should be found")
	}
	if err := HideHarness(config.HarnessPrefix + "claude"); err != nil {
		t.Fatal(err)
	}
	if _, ok := HarnessByID(config.HarnessPrefix + "claude"); ok {
		t.Fatal("hidden harness still registered")
	}
	DiscoverHarnesses()
	if _, ok := HarnessByID(config.HarnessPrefix + "claude"); ok {
		t.Fatal("discovery brought a hidden harness back")
	}
	if !IsHiddenHarness("claude") {
		t.Fatal("IsHiddenHarness")
	}
	UnhideHarness(config.HarnessPrefix + "claude")
	DiscoverHarnesses()
	if _, ok := HarnessByID(config.HarnessPrefix + "claude"); !ok {
		t.Fatal("unhidden harness not found again")
	}
}
