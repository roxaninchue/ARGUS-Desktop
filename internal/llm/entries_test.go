package llm

import (
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

// 0.36.0: an Argus key alone (here from ARGUS_API_KEY, never saved through Test & save) makes Auto answer with Argus,
// not with the keyless fallback that can't call tools.
func TestEntriesArgusKeyAlone(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	for _, p := range config.Providers {
		if p.Env != "" {
			t.Setenv(p.Env, "")
		}
	}
	t.Setenv("ARGUS_API_KEY", "sk-argus-test")
	cfg := config.Load()
	e := Entries(cfg)
	if len(e) != 1 || e[0].Provider != config.ArgusID {
		t.Fatalf("entries: %+v", e)
	}
	if l := Targets(cfg, false); len(l) == 0 || l[0].Provider != config.ArgusID || l[0].Model != "argus-auto" {
		t.Fatalf("targets: %+v", l)
	}
	t.Setenv("GROQ_API_KEY", "gsk-test")
	if e := Entries(cfg); len(e) != 2 || e[0].Provider != config.ArgusID || e[1].Provider != "groq" {
		t.Fatalf("with groq: %+v", e)
	}
}
