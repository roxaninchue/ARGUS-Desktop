package llm

import (
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

// Past today's spend cap the Auto chain must not keep a paid provider (DeepSeek is in the default order).
func TestCapDropsPaidFromChain(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	for _, p := range config.Providers {
		if p.Env != "" {
			t.Setenv(p.Env, "")
		}
	}
	t.Setenv("GROQ_API_KEY", "gsk-test")
	t.Setenv("DEEPSEEK_API_KEY", "sk-test")
	cfg := config.Load()
	has := func(l []Target, id string) bool {
		for _, x := range l {
			if x.Provider == id {
				return true
			}
		}
		return false
	}
	if l := Targets(cfg, false); !has(l, "deepseek") || !has(l, "groq") {
		t.Fatalf("under the cap: %+v", l)
	}
	ResetUsage()
	t.Cleanup(ResetUsage)
	RecordUsage("deepseek", "deepseek-chat", 4_000_000, &Result{Text: "x"})
	if TodayCost() <= 0 {
		t.Fatal("deepseek usage cost nothing; the test needs a priced call")
	}
	cfg.DailyCap = TodayCost() / 2
	l := Targets(cfg, false)
	if has(l, "deepseek") {
		t.Errorf("past the cap the chain still has deepseek: %+v", l)
	}
	if !has(l, "groq") {
		t.Errorf("past the cap the free provider is gone too: %+v", l)
	}
}
