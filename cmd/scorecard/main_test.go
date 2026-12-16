package main

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// results makes 3 runs of n tasks for one model; pass(task, run) decides each attempt; each costs $0.01.
func results(model string, n int, pass func(t, run int) bool) []Result {
	var out []Result
	for run := 1; run <= 3; run++ {
		for t := 0; t < n; t++ {
			out = append(out, Result{Task: fmt.Sprintf("t%03d", t), Model: model, Weights: "v1-x", Run: run, Pass: pass(t, run), TokensIn: 100, TokensOut: 50, Seconds: 2, CostUSD: 0.01})
		}
	}
	return out
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// One model, 100 tasks: 50 always pass, 10 pass only in run 1. Pass rate, any-run, flips, noise band and cost per
// solved follow, and the interval holds the estimate.
func TestGroupScore(t *testing.T) {
	rs := results("m1", 100, func(t, run int) bool { return t < 50 || (t < 60 && run == 1) })
	c, err := Score(rs, "model", "", "")
	if err != nil {
		t.Fatal(err)
	}
	g := c.Groups[0]
	wantMean := (50*3 + 10) / 300.0
	if g.Tasks != 100 || g.Runs != 3 || !near(g.PassRate.Value, wantMean) || !near(g.AnyRun, 0.60) || !near(g.Flip, 0.10) {
		t.Fatalf("%+v", g)
	}
	// Run rates 0.60, 0.50, 0.50: mean pair difference (0.1+0.1+0)/3.
	if !near(g.RerunDiff, 0.2/3) || !near(g.NoiseBand, 0.2/3) {
		t.Fatalf("rerun diff %v noise %v", g.RerunDiff, g.NoiseBand)
	}
	if g.Solved != 160 || !near(g.CostPerSolved, 3.0/160) || !near(g.TokensPerSolved, 300*150/160.0) {
		t.Fatalf("solved %d cost %v tokens %v", g.Solved, g.CostPerSolved, g.TokensPerSolved)
	}
	if !(g.PassRate.Lo < g.PassRate.Value && g.PassRate.Value < g.PassRate.Hi) {
		t.Fatalf("interval %v", g.PassRate)
	}
	if c.Union != nil || c.Paired != nil {
		t.Fatal("one group has no union or pair")
	}
}

// Two models that solve different tasks: the union is far above the best single model and wins; two identical
// models: no gap, no win.
func TestUnionCeiling(t *testing.T) {
	a := results("a", 200, func(t, _ int) bool { return t < 80 })
	b := results("b", 200, func(t, _ int) bool { return t >= 120 })
	c, err := Score(append(a, b...), "model", "", "")
	if err != nil {
		t.Fatal(err)
	}
	u := c.Union
	if u.Tasks != 200 || !near(u.Union, 0.80) || !near(u.BestAny, 0.40) || !near(u.Gap.Value, 0.40) || !u.Win || u.Gap.Lo <= 0 {
		t.Fatalf("%+v", u)
	}
	same := results("b", 200, func(t, _ int) bool { return t < 80 })
	c, _ = Score(append(a, same...), "model", "", "")
	if c.Union.Gap.Value != 0 || c.Union.Win {
		t.Fatalf("identical models: %+v", c.Union)
	}
}

// A paired comparison between weights versions: B fixes 30 of 200 tasks with no noise, so it beats the band.
func TestPairedByWeights(t *testing.T) {
	a := results("m", 200, func(t, _ int) bool { return t < 100 })
	b := results("m", 200, func(t, _ int) bool { return t < 130 })
	for i := range b {
		b[i].Weights = "v1-y"
	}
	c, err := Score(append(a, b...), "weights", "v1-x", "v1-y")
	if err != nil {
		t.Fatal(err)
	}
	p := c.Paired
	if p.Tasks != 200 || !near(p.Diff.Value, 0.15) || p.Diff.Lo <= 0 || !p.Beats {
		t.Fatalf("%+v", p)
	}
	if !strings.Contains(c.Markdown(), "**Paired** v1-y minus v1-x over 200 tasks: 15.0%") {
		t.Fatalf("markdown:\n%s", c.Markdown())
	}
	if _, err := Score(a, "weights", "v1-x", "nope"); err == nil {
		t.Fatal("unknown arm accepted")
	}
}

// Tasks missing from a run are dropped and counted; a task twice in one run, a bad line and a bad -by are errors.
func TestDroppedAndBadInput(t *testing.T) {
	rs := results("m", 10, func(t, _ int) bool { return true })
	rs = rs[1:] // t000 missing from run 1
	c, err := Score(rs, "model", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if g := c.Groups[0]; g.Tasks != 9 || g.Dropped != 1 || !strings.Contains(c.Markdown(), "1 tasks dropped") {
		t.Fatalf("%+v", g)
	}
	if _, err := Score(append(rs, rs[0]), "model", "", ""); err == nil {
		t.Fatal("duplicate accepted")
	}
	if _, err := Score(rs, "colour", "", ""); err == nil {
		t.Fatal("bad -by accepted")
	}
	if _, err := Read(strings.NewReader("{\"task\":\"a\",\"run\":1}\n\n{\"task\":\"\",\"run\":1}\n")); err == nil || !strings.Contains(err.Error(), "line 3") {
		t.Fatalf("err = %v", err)
	}
	got, err := Read(strings.NewReader("{\"task\":\"a\",\"model\":\"m\",\"run\":2,\"pass\":true}\n"))
	if err != nil || len(got) != 1 || !got[0].Pass || got[0].Run != 2 {
		t.Fatalf("%+v %v", got, err)
	}
}

// A harness failure is replaced by the rerun that got through, and one never rerun counts once, as a fail.
func TestReadDropsInfraReruns(t *testing.T) {
	in := `{"task":"a","model":"m","weights":"w","run":1,"infra":true}
{"task":"a","model":"m","weights":"w","run":1,"pass":true}
{"task":"b","model":"m","weights":"w","run":1,"infra":true}
{"task":"b","model":"m","weights":"w","run":1,"infra":true}
`
	rs, err := Read(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 2 || rs[0].Task != "a" || !rs[0].Pass || rs[1].Task != "b" || rs[1].Pass {
		t.Fatalf("got %+v", rs)
	}
}
