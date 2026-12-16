package main

import (
	"math"
	"math/rand"
	"sort"
)

// Result is one attempt at one task: the row the replay runner writes and cmd/scorecard reads, plus the failure
// facts a proposer learns from.
type Result struct {
	Task      string  `json:"task"`
	Model     string  `json:"model"`
	Weights   string  `json:"weights"`
	Run       int     `json:"run"`
	Pass      bool    `json:"pass"`
	TokensIn  int     `json:"tokens_in"`
	TokensOut int     `json:"tokens_out"`
	Seconds   float64 `json:"seconds"`
	CostUSD   float64 `json:"cost_usd"`
	Steps     int     `json:"steps"`
	Tools     int     `json:"tool_calls"`
	Stopped   bool    `json:"stopped,omitempty"`
	Error     string  `json:"error,omitempty"`
	Infra     bool    `json:"infra,omitempty"` // the harness or gateway failed, not the model: never scored
	Set       string  `json:"set,omitempty"`   // train, validation or locked: which split the attempt came from
}

// Interval is an estimate with its 95% task-bootstrap interval.
type Interval struct {
	Value float64 `json:"value"`
	Lo    float64 `json:"lo"`
	Hi    float64 `json:"hi"`
}

const resamples = 10000

// bootstrap is the mean of per-task values with a 95% percentile interval from resampling tasks. Fixed seed, the
// same as cmd/scorecard's, so the same rows always give the same decision.
func bootstrap(v []float64) Interval {
	if len(v) == 0 {
		return Interval{}
	}
	m := 0.0
	for _, x := range v {
		m += x
	}
	m /= float64(len(v))
	rng := rand.New(rand.NewSource(1))
	means := make([]float64, resamples)
	for i := range means {
		s := 0.0
		for range v {
			s += v[rng.Intn(len(v))]
		}
		means[i] = s / float64(len(v))
	}
	sort.Float64s(means)
	return Interval{Value: m, Lo: means[int(0.025*resamples)], Hi: means[int(0.975*resamples)-1]}
}

// byTask is each task's pass rate over the scored (non-infra) rows given.
func byTask(rows []Result) map[string]float64 {
	pass, n := map[string]float64{}, map[string]float64{}
	for _, r := range rows {
		if r.Infra {
			continue
		}
		n[r.Task]++
		if r.Pass {
			pass[r.Task]++
		}
	}
	out := map[string]float64{}
	for t, c := range n {
		out[t] = pass[t] / c
	}
	return out
}

// costPerSolved is cost per passing attempt: dollars when the rows carry cost, else tokens (compared within one
// model only). 0 solved gives +Inf.
func costPerSolved(rows []Result) float64 {
	var usd, toks float64
	solved := 0
	for _, r := range rows {
		if r.Infra {
			continue
		}
		usd += r.CostUSD
		toks += float64(r.TokensIn + r.TokensOut)
		if r.Pass {
			solved++
		}
	}
	if solved == 0 {
		return math.Inf(1)
	}
	if usd > 0 {
		return usd / float64(solved)
	}
	return toks / float64(solved)
}

// noiseBand is the baseline-vs-baseline noise of a set of reruns: the larger of half the share of tasks that flip
// between runs and the mean absolute difference between two runs' pass rates (cmd/scorecard's definition). Only tasks
// every run scored count.
func noiseBand(rows []Result) float64 {
	runs := map[int]map[string]bool{}
	for _, r := range rows {
		if r.Infra {
			continue
		}
		if runs[r.Run] == nil {
			runs[r.Run] = map[string]bool{}
		}
		runs[r.Run][r.Task] = r.Pass
	}
	if len(runs) < 2 {
		return 0
	}
	var ids []int
	for id := range runs {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	var tasks []string
	for t := range runs[ids[0]] {
		every := true
		for _, id := range ids[1:] {
			if _, ok := runs[id][t]; !ok {
				every = false
			}
		}
		if every {
			tasks = append(tasks, t)
		}
	}
	if len(tasks) == 0 {
		return 0
	}
	flips := 0
	rates := make([]float64, len(ids))
	for _, t := range tasks {
		any, all := false, true
		for i, id := range ids {
			if runs[id][t] {
				any = true
				rates[i]++
			} else {
				all = false
			}
		}
		if any && !all {
			flips++
		}
	}
	var diff float64
	pairs := 0
	for i := range rates {
		for j := i + 1; j < len(rates); j++ {
			diff += math.Abs(rates[i]-rates[j]) / float64(len(tasks))
			pairs++
		}
	}
	return math.Max(float64(flips)/float64(len(tasks))/2, diff/float64(pairs))
}

// Gate is the validation decision for one candidate against the champion.
type Gate struct {
	Tasks         int      `json:"tasks"`             // validation tasks both arms scored
	Champion      float64  `json:"champion_rate"`     // champion's mean pass rate on them
	Candidate     float64  `json:"candidate_rate"`    // candidate's
	Diff          Interval `json:"diff"`              // candidate minus champion, paired by task
	Noise         float64  `json:"noise_band"`        // baseline-vs-baseline, from the noise runs
	ChampionCost  float64  `json:"champion_cost"`     // per solved task
	CandidateCost float64  `json:"candidate_cost"`    //
	CostCut       float64  `json:"cost_cut"`          // 1 - candidate/champion
	Accept        bool     `json:"accept"`            //
	Why           string   `json:"why"`               //
	ChampionRuns  int      `json:"champion_runs"`     //
	CandidateRuns int      `json:"candidate_runs"`    //
	DroppedTasks  []string `json:"dropped,omitempty"` // validation tasks one arm didn't score (infra)
}

// The gate's numbers, fixed before any run (harness-proof-plan.md, Experiment B decision rules).
const (
	costCutNeeded = 0.15 // "the same pass rate at 15% or more lower cost per solved task"
)

// gate decides a candidate on validation. Accept when the paired gain's interval is above zero and the gain is above
// the noise band; or when the pass rate is the same (the gain is not negative and its interval's low end is above
// minus the noise band) at 15% or more lower cost per solved task. Otherwise reject.
func gate(champion, candidate []Result, noise float64) Gate {
	a, b := byTask(champion), byTask(candidate)
	var tasks []string
	g := Gate{Noise: noise, ChampionRuns: countRuns(champion), CandidateRuns: countRuns(candidate)}
	for t := range a {
		if _, ok := b[t]; ok {
			tasks = append(tasks, t)
		} else {
			g.DroppedTasks = append(g.DroppedTasks, t)
		}
	}
	for t := range b {
		if _, ok := a[t]; !ok {
			g.DroppedTasks = append(g.DroppedTasks, t)
		}
	}
	sort.Strings(tasks)
	sort.Strings(g.DroppedTasks)
	g.Tasks = len(tasks)
	if len(tasks) == 0 {
		g.Why = "no validation task scored by both"
		return g
	}
	d := make([]float64, len(tasks))
	keep := map[string]bool{}
	for i, t := range tasks {
		d[i] = b[t] - a[t]
		g.Champion += a[t]
		g.Candidate += b[t]
		keep[t] = true
	}
	g.Champion /= float64(len(tasks))
	g.Candidate /= float64(len(tasks))
	g.Diff = bootstrap(d)
	g.ChampionCost = costPerSolved(only(champion, keep))
	g.CandidateCost = costPerSolved(only(candidate, keep))
	if !math.IsInf(g.ChampionCost, 1) && !math.IsInf(g.CandidateCost, 1) && g.ChampionCost > 0 {
		g.CostCut = 1 - g.CandidateCost/g.ChampionCost
	}
	switch {
	case g.Diff.Lo > 0 && g.Diff.Value > noise:
		g.Accept, g.Why = true, "gain above zero and above the noise band"
	case g.Diff.Value >= 0 && g.Diff.Lo > -noise && g.CostCut >= costCutNeeded:
		g.Accept, g.Why = true, "same pass rate at 15% or more lower cost per solved task"
	case g.Diff.Lo <= 0 && g.Diff.Value > 0:
		g.Why = "gain's interval reaches zero"
	case g.Diff.Value > 0:
		g.Why = "gain inside the noise band"
	default:
		g.Why = "no gain"
		if g.CostCut >= costCutNeeded {
			g.Why = "cheaper, but the pass rate may have dropped"
		}
	}
	return g
}

func only(rows []Result, keep map[string]bool) []Result {
	var out []Result
	for _, r := range rows {
		if keep[r.Task] {
			out = append(out, r)
		}
	}
	return out
}

func countRuns(rows []Result) int {
	seen := map[int]bool{}
	for _, r := range rows {
		seen[r.Run] = true
	}
	return len(seen)
}

// TrainCheck is the cheap check a candidate passes before validation: it must fix at least one task it named, and
// may not lose more of the canary (train tasks the champion passed) than the noise band allows.
type TrainCheck struct {
	Expected    []string `json:"expected"`
	Fixed       []string `json:"fixed"`          // expected tasks the candidate passed
	Canary      int      `json:"canary"`         // canary tasks run
	Lost        []string `json:"lost,omitempty"` // canary tasks the candidate failed
	LossAllowed int      `json:"loss_allowed"`
	Pass        bool     `json:"pass"`
	Why         string   `json:"why"`
}

// trainCheck: pass when at least one expected task passes, and canary losses are at most max(2, ceil(2 x noise x
// canary)). The canary is one champion run's passes, so some of them passed by luck and some will flip on the
// candidate's run too: twice the noise band covers both arms. It is a tripwire for a broken candidate; the
// validation gate is the decision.
func trainCheck(expected, canary []string, rows []Result, noise float64) TrainCheck {
	got := byTask(rows)
	tc := TrainCheck{Expected: expected, Canary: len(canary)}
	for _, t := range expected {
		if got[t] > 0 {
			tc.Fixed = append(tc.Fixed, t)
		}
	}
	for _, t := range canary {
		if v, ok := got[t]; ok && v == 0 {
			tc.Lost = append(tc.Lost, t)
		}
	}
	tc.LossAllowed = max(2, int(math.Ceil(2*noise*float64(len(canary)))))
	switch {
	case len(tc.Fixed) == 0:
		tc.Why = "fixed none of the tasks it named"
	case len(tc.Lost) > tc.LossAllowed:
		tc.Why = "lost more of the canary than the noise band allows"
	default:
		tc.Pass, tc.Why = true, "fixed a named task and kept the canary"
	}
	return tc
}
