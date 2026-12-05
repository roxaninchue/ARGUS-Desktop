package main

import (
	"context"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// The owner, 2026-12-04: "where's my NVIDIA key" took a 2m56s search of ~. argus_status answers it in one call, names
// every place a key is stored, says when one comes from an environment variable, and never shows a value.
func TestArgusStatusSaysWhereEachKeyLives(t *testing.T) {
	a, s, _ := pureStage5App(t, "ask")
	pureToolsHook = func() []llm.Tool { return pureSet() }
	t.Setenv("NVIDIA_API_KEY", "nvapi-secret-from-env")
	if _, err := a.cfg.SetKey("gemini", "AIza-secret-value"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.cfg.SetKey("groq", "gsk-gone"); err != nil {
		t.Fatal(err)
	}
	if err := a.cfg.DeleteKey("groq"); err != nil {
		t.Fatal(err)
	}
	pureConfirmHook = func(string) bool { t.Fatal("argus_status asked"); return false }
	res := a.pureRun(withDeclines(context.Background()), s, fileCall("1", "argus_status", `{}`))
	for _, want := range []string{"Desktop ", "This chat's model: ", "Chain: ", "environment variable NVIDIA_API_KEY (Settings can't remove this one", "Last key sync: "} {
		if !strings.Contains(res, want) {
			t.Fatalf("want %q in:\n%s", want, res)
		}
	}
	gem := ""
	for _, l := range strings.Split(res, "\n") {
		if strings.HasPrefix(l, "- Google Gemini: ") {
			gem = l
		}
	}
	if gem == "" || !(strings.Contains(gem, "system keychain") || strings.Contains(gem, "~/.argus/keys.json")) {
		t.Fatalf("gemini's place missing:\n%s", res)
	}
	if !strings.Contains(res, "(removed ") {
		t.Fatalf("a removed key should say when:\n%s", res)
	}
	if strings.Contains(res, "secret") || strings.Contains(res, "gsk-gone") {
		t.Fatalf("a key value leaked:\n%s", res)
	}
	t.Log("argus_status:\n" + res)
	if pureNotRun(res) {
		t.Fatalf("not run: %s", res)
	}
}

func TestArgusStatusIsSent(t *testing.T) {
	found := false
	for _, tl := range pureSet() {
		if tl.Function.Name == pureStatusName {
			found = true
		}
	}
	if !found {
		t.Fatal("argus_status isn't in the pure set")
	}
}
