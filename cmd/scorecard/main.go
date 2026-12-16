// Command scorecard scores replay runs: pass rate, rerun noise band and cost per solved task for each model (or
// weights version), each with a 95% task-bootstrap interval, plus the union ceiling (Experiment A) and paired
// comparisons between two arms (Experiment B). It reads results and makes no model calls.
//
// Each input line is one task attempt:
//
//	{"task":"…","model":"…","weights":"v1-…","run":1,"pass":true,"tokens_in":1200,"tokens_out":300,"seconds":41.5,"cost_usd":0.004}
//
// Usage:
//
//	scorecard [-by model|weights|both] [-a ARM -b ARM] [-json] results.jsonl…
//
// Rules from docs/research/harness-proof-plan.md: tasks are the unit of resampling; only tasks every run of a group
// attempted are scored (the rest are counted as dropped); the noise band is measured from the group's own reruns.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"math/rand"
	"os"
	"sort"
	"strings"
)

// Result is one attempt at one task.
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
	Infra     bool    `json:"infra,omitempty"` // the harness or gateway failed this attempt, not the model
}

// Interval is an estimate with its 95% bootstrap interval.
type Interval struct {
	Value float64 `json:"value"`
	Lo    float64 `json:"lo"`
	Hi    float64 `json:"hi"`
}

// Group is one model's (or weights version's) score.
type Group struct {
	Name             string    `json:"name"`
	Runs             int       `json:"runs"`
	Tasks            int       `json:"tasks"`
	Dropped          int       `json:"dropped"` // tasks not attempted in every run
	RunRates         []float64 `json:"run_rates"`
	PassRate         Interval  `json:"pass_rate"`       // mean over runs
	AnyRun           float64   `json:"pass_any_run"`    // solved in at least one run
	Flip             float64   `json:"flip"`            // share of tasks whose outcome differs between runs
	RerunDiff        float64   `json:"rerun_diff"`      // mean |rate(i) - rate(j)| over run pairs
	NoiseBand        float64   `json:"noise_band"`      // the larger of Flip/2 and RerunDiff: the gain a claim must beat
	CostPerSolved    float64   `json:"cost_per_solved"` // USD; 0 when no cost was recorded
	TokensPerSolved  float64   `json:"tokens_per_solved"`
	SecondsPerSolved float64   `json:"seconds_per_solved"`
	Solved           int       `json:"solved"` // passing attempts, all runs
	passes           map[string][]bool
}

// Union is Experiment A's ceiling: tasks solved by any group in any run against the best single group.
type Union struct {
	Groups   []string `json:"groups"`
	Tasks    int      `json:"tasks"` // tasks every group scored
	Best     string   `json:"best"`
	BestMean float64  `json:"best_mean"`
	BestAny  float64  `json:"best_any_run"`
	Union    float64  `json:"union"`
	Gap      Interval `json:"gap"` // union minus the best group's any-run rate: the fair comparison
	Noise    float64  `json:"noise_band"`
	Win      bool     `json:"win"` // gap above twice the noise band and its interval above zero
}

// Paired is a comparison of two arms on the tasks both scored.
type Paired struct {
	A, B  string   `json:"-"`
	Arms  []string `json:"arms"`
	Tasks int      `json:"tasks"`
	Diff  Interval `json:"diff"` // B minus A, mean pass rate
	Noise float64  `json:"noise_band"`
	Beats bool     `json:"beats_noise"` // interval above zero and gain above the larger arm's noise band
}

// Card is the whole report.
type Card struct {
	Groups []*Group `json:"groups"`
	Union  *Union   `json:"union,omitempty"`
	Paired *Paired  `json:"paired,omitempty"`
}

const resamples = 10000

func main() {
	by := flag.String("by", "model", "group results by model, weights or both")
	armA := flag.String("a", "", "arm A for a paired comparison (a group name)")
	armB := flag.String("b", "", "arm B for a paired comparison")
	asJSON := flag.Bool("json", false, "write JSON instead of a markdown table")
	flag.Parse()
	var rs []Result
	for _, p := range flag.Args() {
		f, err := os.Open(p)
		if err != nil {
			fail(err)
		}
		got, err := Read(f)
		f.Close()
		if err != nil {
			fail(fmt.Errorf("%s: %w", p, err))
		}
		rs = append(rs, got...)
	}
	if len(rs) == 0 {
		fail(fmt.Errorf("no results (give one or more results.jsonl files)"))
	}
	card, err := Score(rs, *by, *armA, *armB)
	if err != nil {
		fail(err)
	}
	if *asJSON {
		e := json.NewEncoder(os.Stdout)
		e.SetIndent("", "  ")
		_ = e.Encode(card)
		return
	}
	fmt.Print(card.Markdown())
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "scorecard:", err)
	os.Exit(1)
}

// dropInfra keeps one result per model, weights, run and task: the first attempt the harness carried through. A task
// whose every attempt the harness lost keeps its first one, scored as a fail, so a flaky gateway never raises a pass rate.
func dropInfra(in []Result) []Result {
	type key struct {
		model, weights, task string
		run                  int
	}
	real := map[key]bool{}
	for _, r := range in {
		if !r.Infra {
			real[key{r.Model, r.Weights, r.Task, r.Run}] = true
		}
	}
	kept := map[key]bool{}
	var out []Result
	for _, r := range in {
		k := key{r.Model, r.Weights, r.Task, r.Run}
		if r.Infra {
			if real[k] || kept[k] {
				continue
			}
			kept[k] = true
			r.Pass = false
		}
		out = append(out, r)
	}
	return out
}

// Read reads results, one JSON object per line; blank lines are skipped.
func Read(r io.Reader) ([]Result, error) {
	var out []Result
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for n := 1; sc.Scan(); n++ {
		ln := strings.TrimSpace(sc.Text())
		if ln == "" {
			continue
		}
		var x Result
		if err := json.Unmarshal([]byte(ln), &x); err != nil {
			return nil, fmt.Errorf("line %d: %w", n, err)
		}
		if x.Task == "" || x.Run < 1 {
			return nil, fmt.Errorf("line %d: needs task and run (1 or more)", n)
		}
		out = append(out, x)
	}
	return dropInfra(out), sc.Err()
}

func groupName(r Result, by string) string {
	switch by {
	case "weights":
		return r.Weights
	case "both":
		return r.Model + " @ " + r.Weights
	}
	return r.Model
}

// Score builds the card.
func Score(rs []Result, by, armA, armB string) (*Card, error) {
	if by != "model" && by != "weights" && by != "both" {
		return nil, fmt.Errorf("-by must be model, weights or both")
	}
	byName := map[string][]Result{}
	for _, r := range rs {
		n := groupName(r, by)
		byName[n] = append(byName[n], r)
	}
	names := make([]string, 0, len(byName))
	for n := range byName {
		names = append(names, n)
	}
	sort.Strings(names)
	card := &Card{}
	for _, n := range names {
		g, err := scoreGroup(n, byName[n])
		if err != nil {
			return nil, err
		}
		card.Groups = append(card.Groups, g)
	}
	if len(card.Groups) >= 2 {
		card.Union = union(card.Groups)
	}
	if armA != "" || armB != "" {
		a, b := find(card.Groups, armA), find(card.Groups, armB)
		if a == nil || b == nil {
			return nil, fmt.Errorf("paired arms must both be group names (have: %s)", strings.Join(names, ", "))
		}
		card.Paired = paired(a, b)
	}
	return card, nil
}

func find(gs []*Group, n string) *Group {
	for _, g := range gs {
		if g.Name == n {
			return g
		}
	}
	return nil
}

func scoreGroup(name string, rs []Result) (*Group, error) {
	runs := map[int]map[string]Result{}
	for _, r := range rs {
		if runs[r.Run] == nil {
			runs[r.Run] = map[string]Result{}
		}
		if _, dup := runs[r.Run][r.Task]; dup {
			return nil, fmt.Errorf("%s: task %s appears twice in run %d", name, r.Task, r.Run)
		}
		runs[r.Run][r.Task] = r
	}
	var ids []int
	for id := range runs {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	all := map[string]bool{}
	for _, m := range runs {
		for t := range m {
			all[t] = true
		}
	}
	var tasks []string
	for t := range all {
		every := true
		for _, id := range ids {
			if _, ok := runs[id][t]; !ok {
				every = false
				break
			}
		}
		if every {
			tasks = append(tasks, t)
		}
	}
	sort.Strings(tasks)
	g := &Group{Name: name, Runs: len(ids), Tasks: len(tasks), Dropped: len(all) - len(tasks), passes: map[string][]bool{}}
	if len(tasks) == 0 {
		return g, nil
	}
	var cost, secs float64
	var toks int
	flips, any := 0, 0
	for _, t := range tasks {
		var ps []bool
		for _, id := range ids {
			r := runs[id][t]
			ps = append(ps, r.Pass)
			if r.Pass {
				g.Solved++
			}
			cost += r.CostUSD
			secs += r.Seconds
			toks += r.TokensIn + r.TokensOut
		}
		g.passes[t] = ps
		if anyTrue(ps) {
			any++
		}
		if anyTrue(ps) && !allTrue(ps) {
			flips++
		}
	}
	for _, id := range ids {
		n := 0
		for _, t := range tasks {
			if runs[id][t].Pass {
				n++
			}
		}
		g.RunRates = append(g.RunRates, float64(n)/float64(len(tasks)))
	}
	per := make([]float64, len(tasks))
	for i, t := range tasks {
		per[i] = mean(g.passes[t])
	}
	g.PassRate = bootstrap(per)
	g.AnyRun = float64(any) / float64(len(tasks))
	g.Flip = float64(flips) / float64(len(tasks))
	if len(ids) > 1 {
		var sum float64
		pairs := 0
		for i := range g.RunRates {
			for j := i + 1; j < len(g.RunRates); j++ {
				sum += math.Abs(g.RunRates[i] - g.RunRates[j])
				pairs++
			}
		}
		g.RerunDiff = sum / float64(pairs)
	}
	g.NoiseBand = math.Max(g.Flip/2, g.RerunDiff)
	if g.Solved > 0 {
		g.CostPerSolved = cost / float64(g.Solved)
		g.TokensPerSolved = float64(toks) / float64(g.Solved)
		g.SecondsPerSolved = secs / float64(g.Solved)
	}
	return g, nil
}

// common is the tasks every group scored, sorted.
func common(gs []*Group) []string {
	var out []string
	for t := range gs[0].passes {
		ok := true
		for _, g := range gs[1:] {
			if _, has := g.passes[t]; !has {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, t)
		}
	}
	sort.Strings(out)
	return out
}

func union(gs []*Group) *Union {
	tasks := common(gs)
	u := &Union{Tasks: len(tasks)}
	for _, g := range gs {
		u.Groups = append(u.Groups, g.Name)
	}
	if len(tasks) == 0 {
		return u
	}
	// The best group on these tasks, by its mean pass rate.
	var best *Group
	for _, g := range gs {
		m := 0.0
		for _, t := range tasks {
			m += mean(g.passes[t])
		}
		m /= float64(len(tasks))
		if best == nil || m > u.BestMean {
			best, u.BestMean = g, m
		}
		u.Noise = math.Max(u.Noise, g.NoiseBand)
	}
	u.Best = best.Name
	gap := make([]float64, len(tasks))
	var bAny, uAny float64
	for i, t := range tasks {
		b := b2f(anyTrue(best.passes[t]))
		v := 0.0
		for _, g := range gs {
			if anyTrue(g.passes[t]) {
				v = 1
			}
		}
		bAny += b
		uAny += v
		gap[i] = v - b
	}
	u.BestAny = bAny / float64(len(tasks))
	u.Union = uAny / float64(len(tasks))
	u.Gap = bootstrap(gap)
	u.Win = u.Gap.Lo > 0 && u.Gap.Value > 2*u.Noise
	return u
}

func paired(a, b *Group) *Paired {
	tasks := common([]*Group{a, b})
	p := &Paired{A: a.Name, B: b.Name, Arms: []string{a.Name, b.Name}, Tasks: len(tasks), Noise: math.Max(a.NoiseBand, b.NoiseBand)}
	if len(tasks) == 0 {
		return p
	}
	d := make([]float64, len(tasks))
	for i, t := range tasks {
		d[i] = mean(b.passes[t]) - mean(a.passes[t])
	}
	p.Diff = bootstrap(d)
	p.Beats = p.Diff.Lo > 0 && p.Diff.Value > p.Noise
	return p
}

// bootstrap is the mean of per-task values with a 95% percentile interval from resampling tasks. The seed is fixed
// so the same results always give the same card.
func bootstrap(v []float64) Interval {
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

func mean(ps []bool) float64 {
	n := 0
	for _, p := range ps {
		if p {
			n++
		}
	}
	return float64(n) / float64(len(ps))
}

func anyTrue(ps []bool) bool {
	for _, p := range ps {
		if p {
			return true
		}
	}
	return false
}

func allTrue(ps []bool) bool {
	for _, p := range ps {
		if !p {
			return false
		}
	}
	return true
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func pct(x float64) string { return fmt.Sprintf("%.1f%%", 100*x) }

func (iv Interval) String() string {
	return fmt.Sprintf("%s [%s, %s]", pct(iv.Value), pct(iv.Lo), pct(iv.Hi))
}

// Markdown is the card as tables.
func (c *Card) Markdown() string {
	var b strings.Builder
	b.WriteString("| Group | Runs | Tasks | Pass rate (95% CI) | Any run | Noise band | Cost/solved | Tokens/solved | Seconds/solved |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|\n")
	for _, g := range c.Groups {
		cost := "n/a"
		if g.CostPerSolved > 0 {
			cost = fmt.Sprintf("$%.4f", g.CostPerSolved)
		}
		fmt.Fprintf(&b, "| %s | %d | %d | %s | %s | %s | %s | %.0f | %.1f |\n", g.Name, g.Runs, g.Tasks, g.PassRate, pct(g.AnyRun), pct(g.NoiseBand), cost, g.TokensPerSolved, g.SecondsPerSolved)
	}
	for _, g := range c.Groups {
		if g.Dropped > 0 {
			fmt.Fprintf(&b, "\n%s: %d tasks dropped (not attempted in every run).\n", g.Name, g.Dropped)
		}
		if g.Runs < 3 {
			fmt.Fprintf(&b, "\n%s: %d run(s); the noise band needs at least 3.\n", g.Name, g.Runs)
		}
	}
	if u := c.Union; u != nil && u.Tasks > 0 {
		fmt.Fprintf(&b, "\n**Union ceiling** over %d tasks: union %s, best single (%s) %s mean, %s in any run. Gap %s; noise band %s. ", u.Tasks, pct(u.Union), u.Best, pct(u.BestMean), pct(u.BestAny), u.Gap, pct(u.Noise))
		if u.Win {
			b.WriteString("Above twice the noise band with the interval above zero.\n")
		} else {
			b.WriteString("Not above twice the noise band with the interval above zero.\n")
		}
	}
	if p := c.Paired; p != nil && p.Tasks > 0 {
		fmt.Fprintf(&b, "\n**Paired** %s minus %s over %d tasks: %s; noise band %s. ", p.B, p.A, p.Tasks, p.Diff, pct(p.Noise))
		if p.Beats {
			b.WriteString("Beats the noise band with the interval above zero.\n")
		} else {
			b.WriteString("Does not beat the noise band with the interval above zero.\n")
		}
	}
	return b.String()
}
