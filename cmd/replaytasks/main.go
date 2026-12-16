// Command replaytasks turns a git repo's own history into graded coding tasks (the commit-replay task factory
// in docs/research/harness-proof-plan.md).
//
// A candidate is a commit that changes non-test .go code and adds or changes Test functions in *_test.go files.
// Its task starts from the commit's parent with only the commit's test-file changes applied; the grader is
// `go test -run '^(TestA|TestB)$' ./pkg` limited to the new or changed tests. A task is kept only when the
// named tests fail (or fail to build) at that base state and pass at the fix commit.
//
//	go run ./cmd/replaytasks mine -repo . -out eval/replay/tasks.jsonl -skips skips.jsonl
//	go run ./cmd/replaytasks mine -repo . -validate=false -out candidates.jsonl   # selection only
//	go run ./cmd/replaytasks export -repo . -tasks eval/replay/tasks.jsonl -id <id> -dir /tmp/task
//
// export writes a plain tree at the base state (no .git, no history after the base). With -hide-tests the test
// patch is left out, so the grader applies it before grading.
package main

import (
	"flag"
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "mine":
		err = runMine(os.Args[2:])
	case "export":
		err = runExport(os.Args[2:])
	case "split":
		err = runSplit(os.Args[2:])
	case "grade":
		err = runGrade(os.Args[2:])
	case "-h", "-help", "--help", "help":
		usage()
		return
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "replaytasks:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  replaytasks mine   -repo DIR -out tasks.jsonl [-skips skips.jsonl] [-validate=true] [-jobs N] [-max N] [-want N] [-tags T] [-redact FILE] [-resume]
  replaytasks export -repo DIR -tasks tasks.jsonl -id ID -dir OUT [-hide-tests]
  replaytasks grade  -repo DIR -tasks tasks.jsonl -id ID -dir WORK [-tags T] [-timeout D]
  replaytasks split  -tasks tasks.jsonl -out splits.json [-salt S] [-max-lines N] [-locked F] [-validation F]`)
}

func runMine(args []string) error {
	fs := flag.NewFlagSet("mine", flag.ExitOnError)
	o := mineOptions{}
	fs.StringVar(&o.Repo, "repo", ".", "git repo to mine")
	fs.StringVar(&o.Rev, "rev", "HEAD", "newest commit to walk back from")
	out := fs.String("out", "tasks.jsonl", "where to write the tasks (one JSON object per line)")
	skips := fs.String("skips", "", "optional file for skipped commits and why (JSON lines)")
	fs.BoolVar(&o.Validate, "validate", true, "run the grader at the base and fix states; keep only tasks that fail then pass")
	fs.IntVar(&o.Jobs, "jobs", 1, "candidates validated at once (each gets its own worktrees)")
	fs.IntVar(&o.Max, "max", 0, "look at no more than this many candidates (0 = all)")
	fs.IntVar(&o.Want, "want", 0, "stop once this many tasks are validated (0 = all)")
	fs.StringVar(&o.Tags, "tags", "", "build tags passed to go test")
	fs.DurationVar(&o.Timeout, "timeout", defaultTimeout, "limit for each go test run")
	redact := fs.String("redact", "", "optional file of words to keep out of prompts, one per line (`word` or `word => replacement`)")
	work := fs.String("work", "", "scratch directory for worktrees (default: a temp dir)")
	resume := fs.Bool("resume", false, "keep the tasks and skips already in -out and -skips and judge only the rest")
	fs.Parse(args)
	if *redact != "" {
		r, err := loadRedactions(*redact)
		if err != nil {
			return err
		}
		o.Redact = r
	}
	o.Work = *work
	o.Log = os.Stderr
	res, err := mineToFiles(o, *out, *skips, *resume)
	if err != nil {
		return err
	}
	fmt.Fprint(os.Stderr, res.Summary())
	return nil
}

func runExport(args []string) error {
	fs := flag.NewFlagSet("export", flag.ExitOnError)
	repo := fs.String("repo", ".", "git repo the tasks came from")
	tasks := fs.String("tasks", "tasks.jsonl", "tasks file")
	id := fs.String("id", "", "task id to export")
	dir := fs.String("dir", "", "empty or missing directory to write the base tree into")
	hide := fs.Bool("hide-tests", false, "leave the test patch out (the grader applies it)")
	fs.Parse(args)
	if *id == "" || *dir == "" {
		return fmt.Errorf("export needs -id and -dir")
	}
	t, err := findTask(*tasks, *id)
	if err != nil {
		return err
	}
	if err := exportTask(*repo, t, *dir, !*hide); err != nil {
		return err
	}
	fmt.Println(t.Prompt)
	return nil
}
