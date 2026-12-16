package main

import (
	"fmt"
	"testing"
)

// The split keeps outsized fixes out, gives every set the same mix of groups, puts each task in exactly one set, and
// is the same every time it is made; a different salt deals differently.
func TestSplitIsStratifiedAndStable(t *testing.T) {
	var ts []Task
	for i := 0; i < 200; i++ {
		t := Task{ID: fmt.Sprintf("%012x", i*7919), Package: ".", BaseResult: "build_fail", LinesChanged: 10}
		if i%4 == 0 {
			t.Package = "./internal/x"
		}
		if i%5 == 0 {
			t.BaseResult = "test_fail"
		}
		if i%50 == 1 {
			t.LinesChanged = 5000
		}
		ts = append(ts, t)
	}
	s := makeSplit(ts, "salt-a", 2000, 0.30, 0.20)
	if len(s.Outsized) != 4 {
		t.Fatalf("outsized %d", len(s.Outsized))
	}
	seen := map[string]string{}
	for name, l := range map[string][]string{"train": s.Train, "validation": s.Validation, "locked": s.Locked, "outsized": s.Outsized} {
		for _, id := range l {
			if seen[id] != "" {
				t.Fatalf("%s in %s and %s", id, seen[id], name)
			}
			seen[id] = name
		}
	}
	if len(seen) != 200 {
		t.Fatalf("%d tasks placed, want 200", len(seen))
	}
	// Each group's locked share is within one task of 30%.
	byID := map[string]Task{}
	for _, t := range ts {
		byID[t.ID] = t
	}
	total, inLocked := map[string]int{}, map[string]int{}
	for id, set := range seen {
		if set == "outsized" {
			continue
		}
		g := splitGroup(byID[id])
		total[g]++
		if set == "locked" {
			inLocked[g]++
		}
	}
	for g, n := range total {
		if d := float64(inLocked[g]) - 0.30*float64(n); d > 1 || d < -1 {
			t.Fatalf("group %s: %d of %d locked", g, inLocked[g], n)
		}
	}
	again := makeSplit(ts, "salt-a", 2000, 0.30, 0.20)
	if fmt.Sprint(again.Locked) != fmt.Sprint(s.Locked) {
		t.Fatal("same inputs, different split")
	}
	if other := makeSplit(ts, "salt-b", 2000, 0.30, 0.20); fmt.Sprint(other.Locked) == fmt.Sprint(s.Locked) {
		t.Fatal("a different salt dealt the same locked set")
	}
}
