// Command tool-usage reads Argus's tool-usage.jsonl (one line per pure turn that sent tools) and reports what the
// plan in docs/PURE-MODELS.md asks for before find_tools or a tool picker comes back: how many tools each turn
// carried, which tools are called and how often, which are never called, turns that claimed work with no tool,
// and per model, how often a turn called any tool at all. With -top N it also prints how often the tool actually
// called would sit in the top N of a picker that ranks tools by overall call frequency (a baseline the real picker
// has to beat: right tool in the top 5 at least 95% of the time).
//
//	go run ./cmd/tool-usage                     # ~/.argus/tool-usage.jsonl (ARGUS_HOME respected)
//	go run ./cmd/tool-usage -f path/to/log.jsonl -since 2026-12-01 -top 5
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type use struct {
	At      string   `json:"at"`
	Conv    string   `json:"conv"`
	Model   string   `json:"model"`
	Request string   `json:"request"`
	Sent    []string `json:"sent"`
	Called  []string `json:"called"`
	Steps   int      `json:"steps"`
	Claim   bool     `json:"claim_without_tool"`
	// Unproven: the reply's claims no call backed (the app's claim check, Unreleased).
	Unproven []string `json:"unproven"`
}

func defaultPath() string {
	if h := os.Getenv("ARGUS_HOME"); h != "" {
		return filepath.Join(h, "tool-usage.jsonl")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".argus", "tool-usage.jsonl")
}

type kv struct {
	k string
	n int
}

func sorted(m map[string]int) []kv {
	var out []kv
	for k, n := range m {
		out = append(out, kv{k, n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].n != out[j].n {
			return out[i].n > out[j].n
		}
		return out[i].k < out[j].k
	})
	return out
}

func main() {
	path := flag.String("f", defaultPath(), "tool-usage.jsonl to read (the .1 file beside it is read too)")
	since := flag.String("since", "", "only turns on or after this date (YYYY-MM-DD)")
	top := flag.Int("top", 5, "picker baseline: is the called tool in the top N by frequency")
	flag.Parse()
	var from time.Time
	if *since != "" {
		t, err := time.Parse("2006-01-02", *since)
		if err != nil {
			fmt.Fprintln(os.Stderr, "bad -since:", err)
			os.Exit(2)
		}
		from = t
	}
	var turns []use
	bad := 0
	for _, p := range []string{*path + ".1", *path} {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 1<<22)
		for sc.Scan() {
			var u use
			if json.Unmarshal(sc.Bytes(), &u) != nil {
				bad++
				continue
			}
			if !from.IsZero() {
				if t, err := time.Parse(time.RFC3339, u.At); err == nil && t.Before(from) {
					continue
				}
			}
			turns = append(turns, u)
		}
		f.Close()
	}
	if len(turns) == 0 {
		fmt.Println("No turns in", *path)
		return
	}
	sentAll, called, firstCall, models, modelCalled, claims := map[string]int{}, map[string]int{}, map[string]int{}, map[string]int{}, map[string]int{}, 0
	var unprovenList []string
	maxSent, sumSent, withCall, sumSteps := 0, 0, 0, 0
	for _, u := range turns {
		sumSent += len(u.Sent)
		maxSent = max(maxSent, len(u.Sent))
		for _, s := range u.Sent {
			sentAll[s]++
		}
		seen := map[string]bool{}
		for _, c := range u.Called {
			if !seen[c] {
				called[c]++
				seen[c] = true
			}
		}
		if len(u.Called) > 0 {
			withCall++
			firstCall[u.Called[0]]++
		}
		m := u.Model
		if m == "" {
			m = "(unknown)"
		}
		models[m]++
		if len(u.Called) > 0 {
			modelCalled[m]++
		}
		if u.Claim {
			claims++
		}
		for _, c := range u.Unproven {
			unprovenList = append(unprovenList, u.At+"  "+c)
		}
		sumSteps += u.Steps
	}
	n := len(turns)
	fmt.Printf("Turns: %d (%d unreadable lines)  from %s to %s\n", n, bad, turns[0].At, turns[n-1].At)
	fmt.Printf("Tools sent per turn: %.1f on average, %d at most\n", float64(sumSent)/float64(n), maxSent)
	fmt.Printf("Turns that called a tool: %d (%.0f%%); model steps per turn: %.1f\n", withCall, 100*float64(withCall)/float64(n), float64(sumSteps)/float64(n))
	fmt.Printf("Replies that claimed work with no tool behind them: %d (%.1f%%)\n", claims, 100*float64(claims)/float64(n))
	if len(unprovenList) > 0 {
		fmt.Println("Unproven claims (newest last):")
		from := max(0, len(unprovenList)-10)
		for _, l := range unprovenList[from:] {
			fmt.Println("  " + l)
		}
	}
	fmt.Println()
	fmt.Println("Per model (turns, turns with a call):")
	for _, x := range sorted(models) {
		fmt.Printf("  %-28s %5d  %5d (%.0f%%)\n", x.k, x.n, modelCalled[x.k], 100*float64(modelCalled[x.k])/float64(x.n))
	}
	fmt.Println("\nCalled (turns that called it at least once):")
	for _, x := range sorted(called) {
		fmt.Printf("  %-22s %5d  (%.1f%% of turns)\n", x.k, x.n, 100*float64(x.n)/float64(n))
	}
	var never []string
	for s := range sentAll {
		if called[s] == 0 {
			never = append(never, s)
		}
	}
	sort.Strings(never)
	fmt.Printf("\nSent but never called (%d): %s\n", len(never), strings.Join(never, ", "))
	// Picker baseline: rank by how often each tool was the first call; hit if the first call is in the top N.
	rank := sorted(firstCall)
	topN := map[string]bool{}
	for i := 0; i < len(rank) && i < *top; i++ {
		topN[rank[i].k] = true
	}
	hit := 0
	for _, u := range turns {
		if len(u.Called) > 0 && topN[u.Called[0]] {
			hit++
		}
	}
	if withCall > 0 {
		fmt.Printf("\nFrequency baseline: first tool called is in the top %d %.1f%% of the time (plan's bar for a picker: 95%%).\n", *top, 100*float64(hit)/float64(withCall))
	}
}
