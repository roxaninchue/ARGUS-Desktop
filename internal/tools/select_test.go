package tools

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/store"
)

func names(ts []llm.Tool) map[string]bool {
	m := map[string]bool{}
	for _, t := range ts {
		m[t.Function.Name] = true
	}
	return m
}

func TestFindToolsActivates(t *testing.T) {
	testHome(t, t.TempDir())
	SyncIndex()
	conv := "chat:test"
	e := &Env{Conv: func() string { return conv }}
	before := names(Select(conv))
	if !before["run_shell"] || !before["find_tools"] || !before["forget"] || before["recall"] || before["download_file"] || before["use_skill"] {
		t.Fatalf("core set wrong: %v", before)
	}
	r := Run(e, "find_tools", `{"query":"download a file from a url"}`)
	if !strings.Contains(r, "download_file") {
		t.Fatalf("find_tools: %s", r)
	}
	if !names(Select(conv))["download_file"] {
		t.Error("found tools stay on for the conversation")
	}
	if names(Select("chat:other"))["download_file"] {
		t.Error("another conversation keeps its own set")
	}
	// Calling an extra tool by its exact name turns it on too.
	Run(e, "system_info", `{}`)
	if !names(Select(conv))["system_info"] {
		t.Error("a direct call should activate the tool")
	}
	if !strings.Contains(Run(e, "find_tools", `{"query":""}`), "schedule") {
		t.Error("an empty query lists the extra tools")
	}
	// The prompt's pointer to the tool table is the same text whatever is on (cacheable), and
	// names no tools one by one.
	if ExtraLine(conv) != ExtraLine("chat:other") || strings.Contains(ExtraLine(conv), "download_file") || !strings.Contains(ExtraLine(conv), "find_tools") {
		t.Errorf("ExtraLine should be one stable pointer: %q", ExtraLine(conv))
	}
	// An exact name from the prompt turns that tool on.
	if r := Run(e, "find_tools", `{"query":"file_move"}`); !strings.Contains(r, "- file_move:") || !names(Select(conv))["file_move"] {
		t.Errorf("find_tools by exact name: %s", r)
	}
}

// 0.22 lean tools: the per-turn core stays small; the rest are in the tool table.
// 0.27.2: forget is core (a forget request saved a "forget" note instead: live test 1 Dec 2026).
func TestLeanCore(t *testing.T) {
	n := 0
	for range core {
		n++
	}
	if n > 16 {
		t.Errorf("core has %d tools; new tools go in the tool table (docs/LEAN-TOOLS.md)", n)
	}
	for _, off := range []string{"git", "notify", "open_view", "about_argus", "memory_update", "read_turn", "read_artifact", "update_brief"} {
		if core[off] {
			t.Errorf("%s should be in the tool table, not the core", off)
		}
	}
}

func schemaTokens(ts []llm.Tool) int {
	b, _ := json.Marshal(ts)
	return store.Tokens(string(b))
}

// TestTokenSavings measures the prompt before (whole memory.md + every tool schema)
// and after (pinned + matching memories, core tools + a names line) for 200 facts
// and 60 tools. Run with -v to see the numbers.
func TestTokenSavings(t *testing.T) {
	testHome(t, t.TempDir())
	d := DB()
	subjects := []string{"HomeGlow", "Argus Desktop", "the Android app", "the Shopify store", "Payoneer", "PayPal", "Coursera", "the CLI", "Kaggle", "TikTok ads"}
	verbs := []string{"uses", "prefers", "deploys", "tests", "builds", "keeps notes on", "pays for", "checks", "reviews", "plans"}
	things := []string{"pnpm instead of npm", "dark mode everywhere", "short Markdown answers", "a weekly sales report on Monday", "Go 1.26 with Wails v2", "vitest for unit tests", "prices rounded to cents", "Lusaka time (CAT)", "screenshots in CI", "a release every Friday"}
	var md strings.Builder
	n := 0
	for i := 0; n < 200; i++ {
		f := fmt.Sprintf("For %s Luke %s %s (case %d)", subjects[i%10], verbs[(i/10)%10], things[(i*7)%10], i)
		if _, st, _ := d.Add(f, "", "", time.Time{}); st == store.Added {
			md.WriteString("- " + f + " (2026-10-09)\n")
			n++
		}
	}
	// 60 tools: the real registry plus look-alike extras with real-sized schemas.
	all := All()
	real := len(all)
	extras := Extra()
	for i := 0; len(all) < 60; i++ {
		src := registry[extras[i%len(extras)]].tool
		cp := src
		cp.Function.Name = fmt.Sprintf("%s_%d", src.Function.Name, i)
		all = append(all, cp)
	}
	var coreTools []llm.Tool
	var offNames []string
	for _, t := range all {
		if core[t.Function.Name] {
			coreTools = append(coreTools, t)
		} else {
			offNames = append(offNames, t.Function.Name)
		}
	}
	extraLine := "\nMORE TOOLS (not loaded; find_tools(query) turns them on): " + strings.Join(offNames, ", ") + "\n"

	query := "deploy HomeGlow to the Shopify store and run the vitest tests"
	beforeMem := store.Tokens("\nWHAT YOU KNOW ABOUT THE USER\n" + md.String())
	afterMem := store.Tokens(MemoryFor(query))
	beforeTools := schemaTokens(all)
	afterTools := schemaTokens(coreTools) + store.Tokens(extraLine)
	t.Logf("memory (200 facts): before %d tokens, after %d tokens", beforeMem, afterMem)
	t.Logf("tools (60, %d real): before %d tokens, after %d tokens (%d core schemas + names line)", real, beforeTools, afterTools, len(coreTools))
	t.Logf("total per turn: before %d, after %d (%.0f%% fewer)", beforeMem+beforeTools, afterMem+afterTools, 100*(1-float64(afterMem+afterTools)/float64(beforeMem+beforeTools)))
	if afterMem > 700 || afterMem*4 > beforeMem {
		t.Errorf("memory block too big: %d vs %d", afterMem, beforeMem)
	}
	if afterTools*2 > beforeTools {
		t.Errorf("tool list too big: %d vs %d", afterTools, beforeTools)
	}
}
