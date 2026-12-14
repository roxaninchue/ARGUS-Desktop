package main

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// jobReports collects the reports jobBackToChat sends, with the app's own job-end hook wired as in the app.
func jobReports(t *testing.T, a *App) func() []agents.Input {
	t.Helper()
	var mu sync.Mutex
	var got []agents.Input
	oldH, oldD := jobResultHook, tools.OnJobDone
	jobResultHook = func(in agents.Input) { mu.Lock(); got = append(got, in); mu.Unlock() }
	tools.OnJobDone = a.jobDone
	t.Cleanup(func() { jobResultHook, tools.OnJobDone = oldH, oldD })
	return func() []agents.Input { mu.Lock(); defer mu.Unlock(); return append([]agents.Input(nil), got...) }
}

// A job a chat started that ends by itself comes back to that chat: which job, its exit code, how long it ran, the
// command and its last lines, as a platform message.
func TestJobEndReportsToItsChat(t *testing.T) {
	a, s, _ := pureJobApp(t, "autopilot")
	got := jobReports(t, a)
	id := startJob(t, a, s, "echo one; echo two; sleep 1.5; exit 4")
	if !waitFor(8*time.Second, func() bool { return len(got()) == 1 }) {
		t.Fatalf("no report: %+v", got())
	}
	in := got()[0]
	if in.Kind != "job" || in.Conv != s.id || in.Handle != fmt.Sprintf("job:%d", id) {
		t.Fatalf("input: %+v", in)
	}
	want := regexp.MustCompile(fmt.Sprintf(`^\[Background job result · job %d · failed · exit 4 · \d+s\]\nThis message is from the \w+ app, not the user: job %d, started in this chat, ended by itself with exit code 4 after \d+s\.\nCommand: echo one; echo two; sleep 1\.5; exit 4\nLast 2 lines:\none\ntwo$`, id, id))
	if !want.MatchString(in.Text) {
		t.Fatalf("text: %q", in.Text)
	}
}

// Not reported: a job stopped by job_stop, and a job whose end the turn already read with job_log.
func TestJobEndNotReportedWhenStoppedOrSeen(t *testing.T) {
	a, s, _ := pureJobApp(t, "autopilot")
	got := jobReports(t, a)
	// The end hook is set once, before any job starts, and each job's call to it is waited for: a job's goroutine
	// reads tools.OnJobDone as it ends, so swapping the hook mid-test or restoring it while a job is still finishing
	// is a data race. held stands in for unsetting the hook.
	var held atomic.Bool
	ended := make(chan int, 2)
	tools.OnJobDone = func(id int, cmd, owner string, code int, took float64) {
		if !held.Load() {
			a.jobDone(id, cmd, owner, code, took)
		}
		ended <- id
	}
	waitEnded := func(id int) {
		t.Helper()
		select {
		case e := <-ended:
			if e != id {
				t.Fatalf("job %d ended, want %d", e, id)
			}
		case <-time.After(8 * time.Second):
			t.Fatalf("job %d: end hook never ran", id)
		}
	}
	ctx := withDeclines(context.Background())
	stop := startJob(t, a, s, "echo a; sleep 30")
	if res := a.pureRun(ctx, s, jobCall("1", "job_stop", fmt.Sprintf(`{"id":%d}`, stop))); !strings.HasPrefix(res, "Stopped job") {
		t.Fatalf("stop: %q", res)
	}
	waitEnded(stop)
	// The turn reads the job's end before the app's end hook gets to it (the hook is held back here to make that order).
	held.Store(true)
	seen := startJob(t, a, s, "echo b; sleep 1.2")
	if !waitFor(8*time.Second, func() bool {
		return strings.Contains(a.pureRun(ctx, s, jobCall("2", "job_log", fmt.Sprintf(`{"id":%d}`, seen))), "exited with code 0")
	}) {
		t.Fatal("never exited")
	}
	waitEnded(seen)
	a.jobDone(seen, "echo b; sleep 1.2", pureJobOwner(s), 0, 1.2)
	time.Sleep(300 * time.Millisecond)
	if r := got(); len(r) != 0 {
		t.Fatalf("reported: %+v", r)
	}
	// A report already waiting behind the running turn is dropped once the turn reads the job's end.
	s.ml = &agents.Mainline{Run: func(agents.Input) { time.Sleep(time.Hour) }}
	s.ml.Submit(agents.Input{Kind: "user", Text: "busy"})
	s.ml.Submit(agents.Input{Kind: "job", Handle: "job:99", Conv: s.id})
	s.ml.Submit(agents.Input{Kind: "agent", Handle: "x", Conv: s.id})
	a.jobSeen(s, 99)
	if s.ml.Pending() != 1 {
		t.Fatalf("pending %d", s.ml.Pending())
	}
}

// A CLI login that prints its sign-in page and waits: the page opens in Argus's browser once, and run_shell says so.
// The callback on this computer is never taken for the page.
func TestJobSignInPageOpens(t *testing.T) {
	a, s, _ := pureJobApp(t, "autopilot")
	var opened []string
	old := signInOpenHook
	signInOpenHook = func(u string) { opened = append(opened, u) }
	t.Cleanup(func() { signInOpenHook = old })
	page := "https://app.example.app/api/perch-terminal/cli-auth/start?provider=github&redirect_to=http%3A%2F%2F127.0.0.1%3A32781%2Fcallback"
	env := *a.tenv(s)
	res := a.pureShellJob(context.Background(), s, &env, "echo 'Listening on http://127.0.0.1:32781/callback'; echo 'If no browser opened, sign in here:'; echo '"+page+"'; sleep 30", false)
	if !strings.HasSuffix(res, "Its sign-in page is open in "+brand.NAME+"'s browser beside the chat: "+page) || len(opened) != 1 || opened[0] != page {
		t.Fatalf("res %q opened %v", res, opened)
	}
	id, _ := firstJobID(res)
	ctx := withDeclines(context.Background())
	if res := a.pureRun(ctx, s, jobCall("1", "job_log", fmt.Sprintf(`{"id":%d}`, id))); strings.Contains(res, "sign-in page is open") || len(opened) != 1 {
		t.Fatalf("opened twice: %q %v", res, opened)
	}
}

func TestSignInURL(t *testing.T) {
	for in, want := range map[string]string{
		"Open https://github.com/login/device and enter ABCD-1234":            "https://github.com/login/device",
		"Visit https://accounts.google.com/o/oauth2/auth?client_id=x.":        "https://accounts.google.com/o/oauth2/auth?client_id=x",
		"Waiting on http://127.0.0.1:8080/callback?code=1":                    "",
		"Docs: https://example.com/guide/authoring-tips":                      "",
		"Server running at https://example.com/":                              "",
		"https://claude.ai/oauth/authorize?code=true&client_id=abc&state=xyz": "https://claude.ai/oauth/authorize?code=true&client_id=abc&state=xyz",
	} {
		if got := signInURL(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

var jobIDRe = regexp.MustCompile(`^Job (\d+) `)

func firstJobID(res string) (int, bool) {
	m := jobIDRe.FindStringSubmatch(res)
	if m == nil {
		return 0, false
	}
	var n int
	fmt.Sscan(m[1], &n)
	return n, true
}
