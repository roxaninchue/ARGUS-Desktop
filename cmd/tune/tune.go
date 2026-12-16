package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/weights"
)

// Splits are the task ids of each set (eval/replay/splits.json).
type Splits struct {
	Train      []string `json:"train"`
	Validation []string `json:"validation"`
	Locked     []string `json:"locked"`
}

func loadSplits(path string) (Splits, error) {
	var s Splits
	b, err := os.ReadFile(path)
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, fmt.Errorf("%s: %w", path, err)
	}
	if len(s.Train) == 0 || len(s.Validation) == 0 {
		return s, fmt.Errorf("%s: no train or validation tasks", path)
	}
	return s, nil
}

// Entry is one line of log.jsonl: a candidate (accepted or not), or a phase of the run (noise, confirm, locked, stop).
type Entry struct {
	Kind       string      `json:"kind"` // noise, candidate, stop, confirm, locked
	Iteration  int         `json:"iteration,omitempty"`
	Model      string      `json:"model"`
	Field      string      `json:"field,omitempty"`
	Old        *float64    `json:"old,omitempty"`
	New        *float64    `json:"new,omitempty"`
	Hypothesis string      `json:"hypothesis,omitempty"`
	Expect     []string    `json:"expect,omitempty"`
	Champion   string      `json:"champion"`            // weights ID of the champion it was judged against
	Candidate  string      `json:"candidate,omitempty"` // weights ID of the candidate
	Train      *TrainCheck `json:"train,omitempty"`
	Gate       *Gate       `json:"gate,omitempty"`
	Noise      float64     `json:"noise_band,omitempty"`
	Decision   string      `json:"decision"` // accept, reject, or the phase's outcome
	Note       string      `json:"note,omitempty"`
	At         string      `json:"at"`
}

// Tuner runs Experiment B's loop. Every attempt goes to rows.jsonl and every decision to log.jsonl in Dir, so a run
// that stops picks up where it was: finished iterations are never run again.
type Tuner struct {
	Dir         string
	Runner      Runner
	Proposer    Proposer
	Splits      Splits
	Iters       int
	NoiseRuns   int  // baseline validation runs before any candidate (at least 3)
	ConfirmRuns int  // fresh validation runs of the final champion
	Locked      bool // score champion vs baseline on the locked set: the one claim. Never set while tuning.
	LockedRuns  int
	Out         io.Writer
	Now         func() time.Time

	rows     []Result
	log      []Entry
	baseline weights.Weights
	champ    weights.Weights
}

func (t *Tuner) path(n string) string { return filepath.Join(t.Dir, n) }

func (t *Tuner) say(f string, a ...any) {
	if t.Out != nil {
		fmt.Fprintf(t.Out, f+"\n", a...)
	}
}

func (t *Tuner) now() string {
	if t.Now != nil {
		return t.Now().UTC().Format(time.RFC3339)
	}
	return time.Now().UTC().Format(time.RFC3339)
}

// Run does whatever is left: noise runs, the iterations, the confirmation, and (only with Locked) the locked claim.
func (t *Tuner) Run(ctx context.Context, start weights.Weights) error {
	if t.NoiseRuns < 3 {
		return errors.New("tune: noise needs at least 3 baseline runs")
	}
	if err := os.MkdirAll(t.path("candidates"), 0o755); err != nil {
		return err
	}
	if err := t.load(start); err != nil {
		return err
	}
	// 1. Noise first: the baseline on validation, NoiseRuns times.
	for n := t.runsOf(t.baseline, "validation"); n < t.NoiseRuns; n++ {
		t.say("noise: baseline %s validation run %d of %d", t.baseline.ID(), n+1, t.NoiseRuns)
		if _, err := t.attempt(ctx, t.baseline, "validation", t.Splits.Validation); err != nil {
			return err
		}
	}
	noise := noiseBand(t.of(t.baseline, "validation", 0))
	if !t.logged("noise") {
		if err := t.write(Entry{Kind: "noise", Champion: t.baseline.ID(), Noise: noise, Decision: "measured",
			Note: fmt.Sprintf("%d baseline runs on %d validation tasks", t.NoiseRuns, len(t.Splits.Validation))}); err != nil {
			return err
		}
	}
	// 2. The iterations.
	for i := t.count("candidate") + 1; i <= t.Iters && !t.logged("stop"); i++ {
		if err := t.iterate(ctx, i, noise); err != nil {
			return err
		}
	}
	// 3. Confirm the champion on fresh validation runs (picking the best of several iterations flatters it).
	if !t.logged("confirm") {
		if err := t.confirm(ctx, noise); err != nil {
			return err
		}
	}
	// 4. The locked claim, once, only when asked.
	if t.Locked && !t.logged("locked") {
		return t.locked(ctx, noise)
	}
	return nil
}

func (t *Tuner) iterate(ctx context.Context, i int, noise float64) error {
	champ := t.champ
	if t.runsOf(champ, "train") == 0 {
		t.say("champion %s: train run for its failures and canary", champ.ID())
		if _, err := t.attempt(ctx, champ, "train", t.Splits.Train); err != nil {
			return err
		}
	}
	last := t.lastRun(champ, "train")
	var failing []Result
	var canary []string
	for _, r := range last {
		if r.Infra {
			continue
		}
		if r.Pass {
			canary = append(canary, r.Task)
		} else {
			failing = append(failing, r)
		}
	}
	sort.Strings(canary)
	tried := map[string]bool{}
	for _, e := range t.log {
		if e.Kind == "candidate" && e.New != nil {
			tried[key(e.Field, *e.New)] = true
		}
	}
	p, ok := t.Proposer.Propose(champ, failing, tried)
	if !ok {
		t.say("iteration %d: nothing left to propose", i)
		return t.write(Entry{Kind: "stop", Iteration: i, Champion: champ.ID(), Decision: "no proposal",
			Note: "no failing train task shows a symptom with an untried change"})
	}
	cand, err := champ.Set(p.Field, p.New)
	if err != nil {
		return fmt.Errorf("tune: iteration %d: %w", i, err)
	}
	if ch := changedFields(champ, cand); len(ch) != 1 || ch[0] != p.Field {
		return fmt.Errorf("tune: iteration %d: a candidate must change exactly %s, changed %v", i, p.Field, ch)
	}
	if err := writeWeights(t.path(filepath.Join("candidates", cand.ID()+".json")), cand); err != nil {
		return err
	}
	e := Entry{Kind: "candidate", Iteration: i, Field: p.Field, Old: &p.Old, New: &p.New, Hypothesis: p.Hypothesis,
		Expect: p.Expect, Champion: champ.ID(), Candidate: cand.ID()}
	t.say("iteration %d: %s %g -> %g (%d tasks expected)", i, p.Field, p.Old, p.New, len(p.Expect))
	// Train check: the tasks it should fix plus the canary.
	trainTasks := union(p.Expect, canary)
	rows, err := t.attempt(ctx, cand, "train", trainTasks)
	if err != nil {
		return err
	}
	tc := trainCheck(p.Expect, canary, rows, noise)
	e.Train = &tc
	if !tc.Pass {
		e.Decision = "reject"
		t.say("  rejected on train: %s", tc.Why)
		return t.write(e)
	}
	// Validation: one run, paired with the champion's validation rows.
	vrows, err := t.attempt(ctx, cand, "validation", t.Splits.Validation)
	if err != nil {
		return err
	}
	g := gate(t.of(champ, "validation", 0), vrows, noise)
	e.Gate = &g
	if !g.Accept {
		e.Decision = "reject"
		t.say("  rejected on validation: %s (gain %+.1f pts [%+.1f, %+.1f])", g.Why, 100*g.Diff.Value, 100*g.Diff.Lo, 100*g.Diff.Hi)
		return t.write(e)
	}
	e.Decision = "accept"
	t.say("  accepted: %s (gain %+.1f pts [%+.1f, %+.1f])", g.Why, 100*g.Diff.Value, 100*g.Diff.Lo, 100*g.Diff.Hi)
	if err := t.write(e); err != nil {
		return err
	}
	t.champ = cand
	return writeWeights(t.path("champion.json"), cand)
}

func (t *Tuner) confirm(ctx context.Context, noise float64) error {
	e := Entry{Kind: "confirm", Champion: t.champ.ID(), Candidate: t.champ.ID()}
	if t.champ.ID() == t.baseline.ID() {
		e.Decision = "no change accepted"
		return t.write(e)
	}
	before := t.maxRun(t.champ, "validation")
	for n := 0; n < t.ConfirmRuns; n++ {
		t.say("confirm: champion %s fresh validation run %d of %d", t.champ.ID(), n+1, t.ConfirmRuns)
		if _, err := t.attempt(ctx, t.champ, "validation", t.Splits.Validation); err != nil {
			return err
		}
	}
	g := gate(t.of(t.baseline, "validation", 0), t.of(t.champ, "validation", before), noise)
	e.Gate, e.Champion = &g, t.baseline.ID()
	e.Decision = "not confirmed"
	if g.Accept {
		e.Decision = "confirmed"
	}
	e.Note = "fresh champion runs against the baseline's noise runs; " + g.Why
	t.say("confirm: %s (%s)", e.Decision, g.Why)
	return t.write(e)
}

func (t *Tuner) locked(ctx context.Context, noise float64) error {
	if len(t.Splits.Locked) == 0 {
		return errors.New("tune: the splits file has no locked tasks")
	}
	runs := max(t.LockedRuns, 3)
	for _, w := range []weights.Weights{t.baseline, t.champ} {
		for n := t.runsOf(w, "locked"); n < runs; n++ {
			t.say("locked: %s run %d of %d", w.ID(), n+1, runs)
			if _, err := t.attempt(ctx, w, "locked", t.Splits.Locked); err != nil {
				return err
			}
		}
		if w.ID() == t.champ.ID() {
			break
		}
	}
	lockNoise := max(noise, noiseBand(t.of(t.baseline, "locked", 0)))
	g := gate(t.of(t.baseline, "locked", 0), t.of(t.champ, "locked", 0), lockNoise)
	e := Entry{Kind: "locked", Champion: t.baseline.ID(), Candidate: t.champ.ID(), Gate: &g, Noise: lockNoise, Decision: "no effect"}
	if g.Accept {
		e.Decision = "win"
	}
	e.Note = g.Why
	t.say("locked: %s (%s)", e.Decision, g.Why)
	return t.write(e)
}

// attempt runs tasks once under w as the next run of (w, set) and records the rows.
func (t *Tuner) attempt(ctx context.Context, w weights.Weights, set string, tasks []string) ([]Result, error) {
	run := t.maxRun(w, set) + 1
	rows, err := t.Runner.Run(ctx, w, set, tasks, run)
	for i := range rows {
		rows[i].Set, rows[i].Run, rows[i].Weights = set, run, w.ID()
	}
	if len(rows) > 0 {
		if werr := appendJSONL(t.path("rows.jsonl"), rows); werr != nil {
			return nil, werr
		}
		t.rows = append(t.rows, rows...)
	}
	return rows, err
}

func (t *Tuner) of(w weights.Weights, set string, afterRun int) []Result {
	var out []Result
	for _, r := range t.rows {
		if r.Weights == w.ID() && r.Set == set && r.Run > afterRun {
			out = append(out, r)
		}
	}
	return out
}

func (t *Tuner) maxRun(w weights.Weights, set string) int {
	m := 0
	for _, r := range t.of(w, set, 0) {
		m = max(m, r.Run)
	}
	return m
}

// runsOf counts complete runs of w on set: a run that covered the whole set (train checks on a few tasks don't count).
func (t *Tuner) runsOf(w weights.Weights, set string) int {
	full := len(t.setTasks(set))
	per := map[int]int{}
	for _, r := range t.of(w, set, 0) {
		per[r.Run]++
	}
	n := 0
	for _, c := range per {
		if c >= full {
			n++
		}
	}
	return n
}

func (t *Tuner) lastRun(w weights.Weights, set string) []Result {
	full := len(t.setTasks(set))
	per := map[int][]Result{}
	for _, r := range t.of(w, set, 0) {
		per[r.Run] = append(per[r.Run], r)
	}
	best := 0
	for run, rs := range per {
		if len(rs) >= full && run > best {
			best = run
		}
	}
	return per[best]
}

func (t *Tuner) setTasks(set string) []string {
	switch set {
	case "train":
		return t.Splits.Train
	case "validation":
		return t.Splits.Validation
	}
	return t.Splits.Locked
}

func (t *Tuner) count(kind string) int {
	n := 0
	for _, e := range t.log {
		if e.Kind == kind {
			n++
		}
	}
	return n
}

func (t *Tuner) logged(kind string) bool { return t.count(kind) > 0 }

func (t *Tuner) write(e Entry) error {
	e.Model, e.At = t.Runner.Model(), t.now()
	if err := appendJSONL(t.path("log.jsonl"), []Entry{e}); err != nil {
		return err
	}
	t.log = append(t.log, e)
	return nil
}

// load reads what an earlier run left. The baseline is fixed at the first run (baseline.json); the champion is the
// last accepted candidate (champion.json), or the baseline.
func (t *Tuner) load(start weights.Weights) error {
	var err error
	if t.rows, err = readJSONL[Result](t.path("rows.jsonl")); err != nil {
		return err
	}
	if t.log, err = readJSONL[Entry](t.path("log.jsonl")); err != nil {
		return err
	}
	if b, err := weights.Load(t.path("baseline.json")); err == nil {
		t.baseline = b
	} else if errors.Is(err, os.ErrNotExist) {
		t.baseline = start
		if err := writeWeights(t.path("baseline.json"), start); err != nil {
			return err
		}
	} else {
		return err
	}
	t.champ = t.baseline
	if c, err := weights.Load(t.path("champion.json")); err == nil {
		t.champ = c
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func writeWeights(path string, w weights.Weights) error {
	b, _ := json.MarshalIndent(w, "", "  ")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func appendJSONL[T any](path string, items []T) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	for _, it := range items {
		b, _ := json.Marshal(it)
		w.Write(b)
		w.WriteByte('\n')
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// readJSONL reads a file of JSON lines; a missing file is empty, and a last line cut short by a crash is dropped.
func readJSONL[T any](path string) ([]T, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	var out []T
	for i, ln := range lines {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		var v T
		if err := json.Unmarshal([]byte(ln), &v); err != nil {
			if i == len(lines)-1 && !strings.HasSuffix(string(b), "\n") {
				break
			}
			return nil, fmt.Errorf("%s line %d: %w", path, i+1, err)
		}
		out = append(out, v)
	}
	return out, nil
}

func union(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range append(append([]string(nil), a...), b...) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}
