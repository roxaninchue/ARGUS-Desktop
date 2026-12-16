package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/weights"
)

func rowsFor(w string, run int, pass map[string]bool, tokens int) []Result {
	var out []Result
	for t, p := range pass {
		out = append(out, Result{Task: t, Weights: w, Run: run, Pass: p, TokensIn: tokens})
	}
	return out
}

func tasksN(prefix string, n int) []string {
	var out []string
	for i := range n {
		out = append(out, fmt.Sprintf("%s%03d", prefix, i))
	}
	return out
}

// The validation gate accepts a clear gain or the same pass rate at 15% lower cost, and rejects a gain inside the
// noise, a cheaper candidate that may pass less, and anything with no tasks both arms scored. Infra rows never count.
func TestGate(t *testing.T) {
	ts := tasksN("v", 60)
	champ, gain, same, worse := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for i, task := range ts {
		champ[task] = i < 30
		gain[task] = i < 45
		same[task] = i < 30
		worse[task] = i < 24
	}
	c := rowsFor("A", 1, champ, 10000)
	if g := gate(c, rowsFor("B", 1, gain, 10000), 0.05); !g.Accept || g.Diff.Lo <= 0 || g.Tasks != 60 {
		t.Fatalf("a 25-point gain: %+v", g)
	}
	if g := gate(c, rowsFor("B", 1, same, 8000), 0.05); !g.Accept || g.CostCut < 0.15 {
		t.Fatalf("same rate at 20%% lower cost: %+v", g)
	}
	if g := gate(c, rowsFor("B", 1, same, 9000), 0.05); g.Accept {
		t.Fatalf("same rate at 10%% lower cost accepted: %+v", g)
	}
	if g := gate(c, rowsFor("B", 1, worse, 5000), 0.05); g.Accept {
		t.Fatalf("a drop accepted for being cheap: %+v", g)
	}
	small := map[string]bool{}
	for i, task := range ts {
		small[task] = i < 32
	}
	if g := gate(c, rowsFor("B", 1, small, 10000), 0.05); g.Accept {
		t.Fatalf("a 2-task gain accepted: %+v", g)
	}
	infra := rowsFor("B", 1, gain, 10000)
	for i := range infra {
		infra[i].Infra = true
	}
	if g := gate(c, infra, 0.05); g.Accept || g.Tasks != 0 {
		t.Fatalf("infra rows scored: %+v", g)
	}
}

// The train check needs a named task fixed and the canary kept within twice the noise band.
func TestTrainCheck(t *testing.T) {
	canary := tasksN("c", 50)
	pass := map[string]bool{"x1": true, "x2": false}
	for i, c := range canary {
		pass[c] = i >= 4 // 4 lost; allowed max(2, ceil(2*0.05*50)) = 5
	}
	rows := rowsFor("B", 1, pass, 0)
	if tc := trainCheck([]string{"x1", "x2"}, canary, rows, 0.05); !tc.Pass || len(tc.Fixed) != 1 || tc.LossAllowed != 5 {
		t.Fatalf("%+v", tc)
	}
	if tc := trainCheck([]string{"x2"}, canary, rows, 0.05); tc.Pass {
		t.Fatalf("passed with nothing fixed: %+v", tc)
	}
	if tc := trainCheck([]string{"x1"}, canary, rows, 0.02); tc.Pass {
		t.Fatalf("passed losing 4 with 2 allowed: %+v", tc)
	}
}

// The proposer changes one field, toward the most common symptom, and steps further out when a step was tried.
func TestProposer(t *testing.T) {
	w := weights.Default
	failing := []Result{
		{Task: "a", Error: "tool output was cut at 8000 characters"},
		{Task: "b", Error: "tool output was cut at 8000 characters"},
		{Task: "c", Error: "command timed out after 60s"},
		{Task: "d", Error: "tests still fail"},
		{Task: "e", Pass: true, Error: "tool output was cut"},
	}
	p, ok := ruleProposer{}.Propose(w, failing, map[string]bool{})
	if !ok || p.Field != "output_cap_chars" || p.Old != 8000 || p.New != 16000 || len(p.Expect) != 2 || p.Hypothesis == "" {
		t.Fatalf("%+v", p)
	}
	p, _ = ruleProposer{}.Propose(w, failing, map[string]bool{key("output_cap_chars", 16000): true})
	if p.Field != "output_cap_chars" || p.New != 32000 {
		t.Fatalf("no bigger step after a tried one: %+v", p)
	}
	tried := map[string]bool{key("output_cap_chars", 16000): true, key("output_cap_chars", 32000): true, key("output_cap_chars", 64000): true}
	p, _ = ruleProposer{}.Propose(w, failing, tried)
	if p.Field != "shell_timeout_seconds" || p.New != 120 {
		t.Fatalf("didn't move to the next symptom: %+v", p)
	}
	if _, ok := (ruleProposer{}).Propose(w, []Result{{Task: "d", Error: "tests still fail"}}, nil); ok {
		t.Fatal("proposed with no symptom")
	}
}

// The fake model follows its rules, the same way every time for the same settings and run.
func TestFakeModel(t *testing.T) {
	ts := tasksN("t", 400)
	f := fakeModel{}
	w := weights.Default
	a, _ := f.Run(context.Background(), w, "train", ts, 1)
	b, _ := f.Run(context.Background(), w, "train", ts, 1)
	big, _ := w.Set("output_cap_chars", 16000)
	c, _ := f.Run(context.Background(), big, "train", ts, 1)
	for i, task := range ts {
		k := fakeKind(task)
		if a[i] != b[i] {
			t.Fatal("not deterministic")
		}
		if want := k <= 7 || k == 13; a[i].Pass != want {
			t.Fatalf("task %s kind %d pass %v", task, k, a[i].Pass)
		}
		if k >= 8 && k <= 10 && !c[i].Pass {
			t.Fatalf("a bigger cap didn't fix kind %d", k)
		}
		if c[i].TokensIn <= a[i].TokensIn {
			t.Fatal("a bigger cap should cost more")
		}
	}
	noisy, _ := fakeModel{Flip: 0.1}.Run(context.Background(), w, "train", ts, 2)
	flips := 0
	for i := range ts {
		if noisy[i].Pass != a[i].Pass {
			flips++
		}
	}
	if flips < 20 || flips > 70 {
		t.Fatalf("flip 0.1 flipped %d of 400", flips)
	}
}

func testTuner(dir string, iters int, locked bool) *Tuner {
	return &Tuner{Dir: dir, Runner: fakeModel{Flip: 0.02}, Proposer: ruleProposer{},
		Splits: Splits{Train: tasksN("tr", 300), Validation: tasksN("va", 200), Locked: tasksN("lo", 150)},
		Iters:  iters, NoiseRuns: 3, ConfirmRuns: 3, Locked: locked, LockedRuns: 3}
}

// End to end on the fake model: noise first, every candidate one field away from its champion and logged, the
// output-cap fix accepted, the champion confirmed, and the locked set untouched until asked for.
func TestTunerFindsTheFix(t *testing.T) {
	dir := t.TempDir()
	if err := testTuner(dir, 10, false).Run(context.Background(), weights.Default); err != nil {
		t.Fatal(err)
	}
	log, _ := readJSONL[Entry](filepath.Join(dir, "log.jsonl"))
	if len(log) == 0 || log[0].Kind != "noise" || log[0].Noise <= 0 {
		t.Fatalf("noise must come first: %+v", log)
	}
	champs := map[string]weights.Weights{weights.Default.ID(): weights.Default}
	accepted, cands := 0, 0
	for _, e := range log {
		if e.Kind != "candidate" {
			continue
		}
		cands++
		cw, err := weights.Load(filepath.Join(dir, "candidates", e.Candidate+".json"))
		if err != nil {
			t.Fatal(err)
		}
		ch, ok := champs[e.Champion]
		if !ok {
			t.Fatalf("iteration %d judged against an unknown champion", e.Iteration)
		}
		if diff := changedFields(ch, cw); len(diff) != 1 || diff[0] != e.Field {
			t.Fatalf("iteration %d changed %v", e.Iteration, diff)
		}
		if e.Hypothesis == "" || len(e.Expect) == 0 || e.Train == nil || e.Decision == "" {
			t.Fatalf("iteration %d logged without its facts: %+v", e.Iteration, e)
		}
		if e.Decision == "accept" {
			accepted++
			champs[e.Candidate] = cw
			if e.Gate == nil || !e.Gate.Accept {
				t.Fatalf("accepted without the gate: %+v", e)
			}
		}
	}
	if cands == 0 || accepted == 0 {
		t.Fatalf("%d candidates, %d accepted", cands, accepted)
	}
	champ, err := weights.Load(filepath.Join(dir, "champion.json"))
	if err != nil || champ.OutputCapChars < 16000 || champ.OutputCapChars > 32000 {
		t.Fatalf("champion %+v %v", champ, err)
	}
	last := log[len(log)-1]
	if last.Kind != "confirm" || last.Decision != "confirmed" {
		t.Fatalf("last entry %+v", last)
	}
	rows, _ := readJSONL[Result](filepath.Join(dir, "rows.jsonl"))
	for _, r := range rows {
		if r.Set == "locked" {
			t.Fatal("the locked set ran without -locked")
		}
	}
}

// A run that stops continues where it was: noise runs and finished iterations are not repeated, and the locked claim
// runs once.
func TestTunerResumes(t *testing.T) {
	dir := t.TempDir()
	if err := testTuner(dir, 2, false).Run(context.Background(), weights.Default); err != nil {
		t.Fatal(err)
	}
	// The short run confirmed after 2 iterations. Take its confirm out, as if it had stopped there, and continue to 5.
	log, _ := readJSONL[Entry](filepath.Join(dir, "log.jsonl"))
	keep := log[:0]
	for _, e := range log {
		if e.Kind != "confirm" {
			keep = append(keep, e)
		}
	}
	os.Remove(filepath.Join(dir, "log.jsonl"))
	appendJSONL(filepath.Join(dir, "log.jsonl"), keep)
	if err := testTuner(dir, 5, true).Run(context.Background(), weights.Default); err != nil {
		t.Fatal(err)
	}
	if err := testTuner(dir, 5, true).Run(context.Background(), weights.Default); err != nil {
		t.Fatal(err)
	}
	log, _ = readJSONL[Entry](filepath.Join(dir, "log.jsonl"))
	seen := map[int]bool{}
	kinds := map[string]int{}
	for _, e := range log {
		kinds[e.Kind]++
		if e.Kind == "candidate" {
			if seen[e.Iteration] {
				t.Fatalf("iteration %d ran twice", e.Iteration)
			}
			seen[e.Iteration] = true
		}
	}
	if kinds["noise"] != 1 || kinds["confirm"] != 1 || kinds["locked"] != 1 {
		t.Fatalf("phases %v", kinds)
	}
	rows, _ := readJSONL[Result](filepath.Join(dir, "rows.jsonl"))
	baseRuns := map[int]bool{}
	for _, r := range rows {
		if r.Weights == weights.Default.ID() && r.Set == "validation" {
			baseRuns[r.Run] = true
		}
	}
	if len(baseRuns) != 3 {
		t.Fatalf("baseline validation runs %d, want 3", len(baseRuns))
	}
}
