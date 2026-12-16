package main

// split divides the tasks into the three sets the proof plan asks for: train (the tuning loop learns from it),
// validation (accepts or rejects an edit) and locked test (scored once per claim, never seen by the loop or a gate).
//
// The rule is fixed in code so the split can be rebuilt and checked, not hand-picked:
//   - A task whose fix changed more than maxLines lines is "outsized" and kept out of all three. A few huge
//     refactors would otherwise swing a set's pass rate on their own.
//   - The rest are grouped by graded package (root or internal) and base result (build_fail or test_fail), so each
//     set has the same mix.
//   - Within a group, tasks are ordered by sha256(salt + id) and dealt by share: locked first, then validation,
//     then train. A task's set depends only on the salt, its id and its group, never on which other tasks exist
//     beyond the group's size.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"sort"
)

// Split is the file split writes.
type Split struct {
	Version    int                `json:"version"`
	Salt       string             `json:"salt"`
	MaxLines   int                `json:"max_lines"`
	Shares     map[string]float64 `json:"shares"`
	Counts     map[string]int     `json:"counts"`
	Train      []string           `json:"train"`
	Validation []string           `json:"validation"`
	Locked     []string           `json:"locked"`
	Outsized   []string           `json:"outsized"`
}

func runSplit(args []string) error {
	fs := flag.NewFlagSet("split", flag.ExitOnError)
	tasks := fs.String("tasks", "tasks.jsonl", "tasks file")
	out := fs.String("out", "splits.json", "where to write the split")
	salt := fs.String("salt", "argus-split-v1", "hash salt; changing it makes a different split")
	maxLines := fs.Int("max-lines", 2000, "fixes larger than this are outsized and kept out of every set")
	locked := fs.Float64("locked", 0.30, "share of each group in the locked test")
	val := fs.Float64("validation", 0.20, "share of each group in validation")
	_ = fs.Parse(args)
	ts, err := readTasks(*tasks)
	if err != nil {
		return err
	}
	s := makeSplit(ts, *salt, *maxLines, *locked, *val)
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(*out, append(b, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Printf("train %d, validation %d, locked %d, outsized %d\n", len(s.Train), len(s.Validation), len(s.Locked), len(s.Outsized))
	return nil
}

func splitGroup(t Task) string {
	pkg := "internal"
	if t.Package == "." {
		pkg = "root"
	}
	return pkg + "/" + t.BaseResult
}

func makeSplit(ts []Task, salt string, maxLines int, locked, val float64) Split {
	s := Split{Version: 1, Salt: salt, MaxLines: maxLines,
		Shares: map[string]float64{"locked": locked, "validation": val, "train": 1 - locked - val}}
	groups := map[string][]Task{}
	for _, t := range ts {
		if t.LinesChanged > maxLines {
			s.Outsized = append(s.Outsized, t.ID)
			continue
		}
		g := splitGroup(t)
		groups[g] = append(groups[g], t)
	}
	key := func(id string) string {
		h := sha256.Sum256([]byte(salt + id))
		return hex.EncodeToString(h[:])
	}
	for _, g := range groups {
		sort.Slice(g, func(i, j int) bool { return key(g[i].ID) < key(g[j].ID) })
		nl := int(math.Round(locked * float64(len(g))))
		nv := int(math.Round(val * float64(len(g))))
		if nl+nv > len(g) {
			nv = len(g) - nl
		}
		for i, t := range g {
			switch {
			case i < nl:
				s.Locked = append(s.Locked, t.ID)
			case i < nl+nv:
				s.Validation = append(s.Validation, t.ID)
			default:
				s.Train = append(s.Train, t.ID)
			}
		}
	}
	for _, l := range [][]string{s.Train, s.Validation, s.Locked, s.Outsized} {
		sort.Strings(l)
	}
	s.Counts = map[string]int{"train": len(s.Train), "validation": len(s.Validation), "locked": len(s.Locked), "outsized": len(s.Outsized)}
	return s
}
