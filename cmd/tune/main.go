// Command tune is Experiment B's trainer (docs/research/harness-proof-plan.md): with one pinned model it proposes one
// change to one field of weights.json at a time, checks it on the train tasks it should fix plus a regression canary,
// gates it on the validation set paired with the champion, and logs every candidate. After the iterations it confirms
// the champion on fresh validation runs; only with -locked does it score champion against baseline on the locked set,
// which is the one claim.
//
// Usage:
//
//	tune -fake [-flip 0.05] [-dir DIR] [-splits eval/replay/splits.json] [-iters 10] [-noise-runs 3]
//	     [-confirm-runs 3] [-locked]
//
// State lives in -dir: rows.jsonl (every attempt), log.jsonl (every decision), baseline.json, champion.json and
// candidates/<weights ID>.json (the file a real run gets through ARGUS_WEIGHTS). Run it again to continue.
//
// Only -fake runs today: a scripted model whose outcomes follow rules tied to weights fields, so the loop is tested
// at no cost. The real replay runner comes next.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/lacksonkapapahue/argus-desktop/internal/weights"
)

func main() {
	fake := flag.Bool("fake", false, "use the scripted fake model (no model calls)")
	flip := flag.Float64("flip", 0.05, "fake model: chance an outcome flips between runs")
	dir := flag.String("dir", "", "where rows, the log and the champion are kept (default eval/tune; with -fake, a folder in the temp dir)")
	splitsPath := flag.String("splits", "eval/replay/splits.json", "the train / validation / locked split")
	iters := flag.Int("iters", 10, "candidates to try")
	noiseRuns := flag.Int("noise-runs", 3, "baseline validation runs before any candidate")
	confirmRuns := flag.Int("confirm-runs", 3, "fresh validation runs of the final champion")
	locked := flag.Bool("locked", false, "score champion vs baseline on the locked set (the one claim; never while tuning)")
	flag.Parse()
	if !*fake {
		fmt.Fprintln(os.Stderr, "tune: only -fake runs so far; the real replay runner is the next step")
		os.Exit(2)
	}
	if *dir == "" {
		*dir = filepath.Join(os.TempDir(), "argus-tune-fake") // a fake run never mixes into the experiment's own log
	}
	sp, err := loadSplits(*splitsPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tune:", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	t := &Tuner{Dir: *dir, Runner: fakeModel{Flip: *flip}, Proposer: ruleProposer{}, Splits: sp, Iters: *iters,
		NoiseRuns: *noiseRuns, ConfirmRuns: *confirmRuns, Locked: *locked, LockedRuns: 3, Out: os.Stdout}
	if err := t.Run(ctx, weights.Default); err != nil {
		fmt.Fprintln(os.Stderr, "tune:", err)
		os.Exit(1)
	}
}
