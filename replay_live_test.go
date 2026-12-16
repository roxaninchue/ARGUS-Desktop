//go:build live

package main

// The replay runner: the harness, unchanged, works each replay task (eval/replay) offline in a fresh export of the
// task's base, and `replaytasks grade` scores the tree it leaves. One result line per attempt goes to
// ARGUS_REPLAY_OUT in the format cmd/scorecard reads, tagged with the model and the weights ID.
//
//	ARGUS_API_KEY=… ARGUS_LIVE_MODEL=glm-5.4 ARGUS_REPLAY_OUT=/data/results.jsonl \
//	ARGUS_REPLAY_SET=train ARGUS_REPLAY_LIMIT=50 ARGUS_REPLAY_RUN=1 \
//	  xvfb-run -a go test -tags 'live webkit2_41' -run '^TestReplayRun$' -count=1 -v -timeout 0 .
//
// ARGUS_REPLAY_SET: train, validation, locked or all (every task but the outsized ones), from eval/replay/splits.json;
// tasks run in the split's order. ARGUS_REPLAY_ONLY takes ids instead. ARGUS_REPLAY_RUN is the run number (default 1).
// An attempt already in the results file for this model, weights and run is not run again, so a stopped runner
// picks up where it was. ARGUS_REPLAY_BUDGET (minutes, 0 = none) stops starting new attempts after that long, so a
// runner can work in chunks. ARGUS_REPLAY_MINUTES caps one attempt (default 10).
//
// Offline as far as the harness goes: no web, browser, screen or install tools are sent, and the commit's modules
// are downloaded before the attempt starts. The shell itself still has a network; that is recorded, not hidden.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/weights"
)

// replayResult is one attempt; the first fields are what cmd/scorecard reads.
type replayResult struct {
	Task      string            `json:"task"`
	Model     string            `json:"model"`
	Weights   string            `json:"weights"`
	Run       int               `json:"run"`
	Pass      bool              `json:"pass"`
	TokensIn  int               `json:"tokens_in"`
	TokensOut int               `json:"tokens_out"`
	Seconds   float64           `json:"seconds"`
	CostUSD   float64           `json:"cost_usd"`
	Steps     int               `json:"steps"`
	Tools     int               `json:"tool_calls"`
	Stopped   bool              `json:"stopped,omitempty"` // the attempt hit ARGUS_REPLAY_MINUTES
	Error     string            `json:"error,omitempty"`
	Status    map[string]string `json:"status,omitempty"`
	GradeSecs float64           `json:"grade_seconds"`
	Build     bool              `json:"build_failed,omitempty"`
	Infra     bool              `json:"infra,omitempty"` // the harness or gateway failed, not the model: rerun, not scored
	At        string            `json:"at"`
}

// offlineDrop are the tools a replay attempt is not sent: they reach the web, the screen or install software.
func offlineDrop(name string) bool {
	switch name {
	case pureWebName, pureFetchName, pureInstallName, pureShowScreenName, pureSActName, pureSLookName, pureMediaName,
		pureBrowserTaskName, pureToCLIName, pureViewName:
		return true
	}
	return strings.HasPrefix(name, "browser_")
}

func replayEnvInt(k string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(k)); err == nil {
		return n
	}
	return def
}

func TestReplayRun(t *testing.T) {
	out := os.Getenv("ARGUS_REPLAY_OUT")
	if out == "" {
		t.Skip("ARGUS_REPLAY_OUT not set")
	}
	repo, _ := os.Getwd()
	tasksFile := filepath.Join(repo, "eval", "replay", "tasks.jsonl")
	ids := replayIDs(t, repo)
	if n := replayEnvInt("ARGUS_REPLAY_LIMIT", 0); n > 0 && n < len(ids) {
		ids = ids[:n]
	}
	run := replayEnvInt("ARGUS_REPLAY_RUN", 1)
	perTask := time.Duration(replayEnvInt("ARGUS_REPLAY_MINUTES", 10)) * time.Minute
	budget := time.Duration(replayEnvInt("ARGUS_REPLAY_BUDGET", 0)) * time.Minute

	a := liveApp(t)
	model := a.cfg.Default.Model
	wid := weights.Default.ID()
	done := replayDone(out, model, wid, run)
	t.Logf("model %s, weights %s, run %d: %d tasks, %d already done", model, wid, run, len(ids), len(done))

	bin := filepath.Join(t.TempDir(), "replaytasks")
	if b, err := exec.Command("go", "build", "-o", bin, "./cmd/replaytasks").CombinedOutput(); err != nil {
		t.Fatalf("build replaytasks: %v\n%s", err, b)
	}

	pureChat = true
	t.Cleanup(func() { pureChat = false })
	a.pv = &preview{}
	a.prefs.Composer.Approval = "auto"
	pureConfirmHook = func(string) bool { return true } // the user said yes to every card, as for a job handed over
	t.Cleanup(func() { pureConfirmHook = nil })

	started := time.Now()
	pause := time.Duration(0) // grows while the gateway keeps failing, so a down model doesn't use up every task's reruns
	for i, id := range ids {
		if done[id] {
			continue
		}
		if budget > 0 && time.Since(started) > budget {
			t.Logf("budget of %s spent; stopping before %s", budget, id)
			break
		}
		res := replayAttempt(t, a, bin, repo, tasksFile, id, i, run, perTask)
		res.Model, res.Weights, res.Run = model, wid, run
		res.Infra = res.Error != "" && !res.Stopped && !res.Pass
		res.At = time.Now().UTC().Format(time.RFC3339)
		if err := replayAppend(out, res); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s pass=%v %.0fs steps=%d tools=%d tokens=%d/%d grade=%v %s", id, res.Pass, res.Seconds, res.Steps, res.Tools, res.TokensIn, res.TokensOut, res.Status, res.Error)
		replayTrimCache()
		if !res.Infra {
			pause = 0
			continue
		}
		pause = min(max(2*pause, replayInfraPause), 4*time.Minute)
		if budget > 0 && time.Since(started)+pause > budget {
			t.Logf("gateway failing; stopping the chunk instead of waiting %s", pause)
			break
		}
		t.Logf("gateway failing; waiting %s", pause)
		time.Sleep(pause)
	}
}

// replayInfraPause is the first wait after an attempt the gateway lost; it doubles while failures go on.
const replayInfraPause = 30 * time.Second

// replayIDs is the task list: ARGUS_REPLAY_ONLY, or a set from splits.json.
func replayIDs(t *testing.T, repo string) []string {
	if only := strings.TrimSpace(os.Getenv("ARGUS_REPLAY_ONLY")); only != "" {
		return strings.Split(only, ",")
	}
	b, err := os.ReadFile(filepath.Join(repo, "eval", "replay", "splits.json"))
	if err != nil {
		t.Fatal(err)
	}
	var s struct{ Train, Validation, Locked []string }
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	switch set := os.Getenv("ARGUS_REPLAY_SET"); set {
	case "train", "":
		return s.Train
	case "validation":
		return s.Validation
	case "locked":
		return s.Locked
	case "all":
		return append(append(append([]string{}, s.Train...), s.Validation...), s.Locked...)
	default:
		t.Fatalf("ARGUS_REPLAY_SET %q: want train, validation, locked or all", set)
	}
	return nil
}

// replayDone is the tasks this model, weights and run already have a result for.
func replayDone(out, model, wid string, run int) map[string]bool {
	done := map[string]bool{}
	infra := map[string]int{}
	f, err := os.Open(out)
	if err != nil {
		return done
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		var r replayResult
		if json.Unmarshal(sc.Bytes(), &r) == nil && r.Model == model && r.Weights == wid && r.Run == run {
			if !r.Infra {
				done[r.Task] = true
				continue
			}
			// An attempt the harness lost is tried again, up to replayInfraTries times in all.
			if infra[r.Task]++; infra[r.Task] >= replayInfraTries {
				done[r.Task] = true
			}
		}
	}
	return done
}

// replayInfraTries is how many harness failures one task may have in a run before it is left alone.
const replayInfraTries = 3

var replayMu sync.Mutex

func replayAppend(out string, r replayResult) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	replayMu.Lock()
	defer replayMu.Unlock()
	f, err := os.OpenFile(out, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(b, '\n'))
	return err
}

func replayAttempt(t *testing.T, a *App, bin, repo, tasksFile, id string, i, run int, perTask time.Duration) replayResult {
	res := replayResult{Task: id}
	dir := filepath.Join(t.TempDir(), "task")
	exp := exec.Command(bin, "export", "-repo", repo, "-tasks", tasksFile, "-id", id, "-dir", dir)
	prompt, err := exp.Output()
	if err != nil {
		res.Error = "export: " + err.Error()
		return res
	}
	defer os.RemoveAll(dir)
	// The modules this commit needs are fetched before the clock starts, so neither the attempt nor its grade waits
	// on a download.
	dl := exec.Command("go", "mod", "download")
	dl.Dir = dir
	_ = dl.Run()

	a.prefs.Folder = dir
	a.newEnv()
	sent := a.pureToolsFor(a.cfg)
	var keep []llm.Tool
	for _, tl := range sent {
		if !offlineDrop(tl.Function.Name) {
			keep = append(keep, tl)
		}
	}
	pureToolsHook = func() []llm.Tool { return keep }
	defer func() { pureToolsHook = nil }()

	s := a.screen()
	s.id = fmt.Sprintf("replay-%d-%d", run, i) // not private, so the trace is kept like any chat's
	s.folder = dir
	s.hist = []llm.Message{{Role: "user", Content: strings.TrimSpace(string(prompt))}}
	var tr *turnTrace
	old := eventTap
	eventTap = func(ev string, d any) {
		if x, ok := d.(*turnTrace); ok && ev == "trace" {
			tr = x
		}
		if ev == "error" {
			res.Error = clip(errMessage(d), 300)
		}
	}
	begin := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), perTask)
	a.run(ctx, s)
	res.Stopped = ctx.Err() == context.DeadlineExceeded
	cancel()
	eventTap = old
	if a.agents != nil {
		a.agents.StopAll()
	}
	res.Seconds = time.Since(begin).Seconds()
	if tr != nil {
		tr.mu.Lock()
		for _, st := range tr.Steps {
			res.TokensIn += st.In
			res.TokensOut += st.Out
		}
		res.Steps, res.Tools = len(tr.Steps), len(tr.Tools)
		tr.mu.Unlock()
	}

	g := exec.Command(bin, "grade", "-repo", repo, "-tasks", tasksFile, "-id", id, "-dir", dir, "-tags", "webkit2_41", "-timeout", "6m")
	gout, err := g.Output()
	if err != nil {
		res.Error = strings.TrimSpace(res.Error + " grade: " + err.Error())
		return res
	}
	var v struct {
		Pass    bool              `json:"pass"`
		Status  map[string]string `json:"status"`
		Build   bool              `json:"build_failed"`
		Seconds float64           `json:"seconds"`
	}
	if err := json.Unmarshal(gout, &v); err != nil {
		res.Error = strings.TrimSpace(res.Error + " grade output: " + err.Error())
		return res
	}
	res.Pass, res.Status, res.Build, res.GradeSecs = v.Pass, v.Status, v.Build, v.Seconds
	return res
}

// replayTrimCache empties Go's build cache when it passes 2 GB: every task builds a different old commit, and the
// cache otherwise fills the disk (the factory run lost its results that way).
func replayTrimCache() {
	b, err := exec.Command("go", "env", "GOCACHE").Output()
	if err != nil {
		return
	}
	var size int64
	_ = filepath.Walk(strings.TrimSpace(string(b)), func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			size += info.Size()
		}
		return nil
	})
	if size > 2<<30 {
		_ = exec.Command("go", "clean", "-cache").Run()
	}
}
