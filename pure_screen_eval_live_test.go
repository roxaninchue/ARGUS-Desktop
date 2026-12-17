//go:build live

package main

// Stage 9 eval (docs/PURE-MODELS.md, "Screen tools"): jobs on a real Linux instance's desktop, graded on the instance
// afterwards (a file it saved), not on the reply. Needs Linux with bubblewrap and network for the first run (the
// distro and the desktop stack download once into ARGUS_HOME). Use a model that takes pictures:
//
//	ARGUS_LIVE_PROVIDER=nvidia ARGUS_LIVE_MODEL=nvidia/nemotron-3.5-super-vl-120b-a12b ARGUS_EVAL_RUNS=3 \
//	  ARGUS_EVAL_OUT=/tmp/screen.json go test -tags live -run 'TestPureScreenEval$' -count=1 -v -timeout 20m .

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const screenEvalName = "screen-eval"

// screenEvalInstance finds or makes the eval's Alpine instance, selects it as the workspace and starts its desktop.
func screenEvalInstance(t *testing.T, a *App) string {
	t.Helper()
	if termIsolator() == "" {
		t.Skip("no isolator (bubblewrap) on this machine")
	}
	id := ""
	for _, in := range a.TermInstances() {
		if in.Name == screenEvalName {
			id = in.ID
		}
	}
	if id == "" {
		if r := a.TermDistroInstall(termDefaultDistro); !r.OK {
			t.Fatalf("install debian: %s", r.Error)
		}
		r := a.TermInstanceCreate(termDefaultDistro, screenEvalName)
		if !r.OK {
			t.Fatalf("create instance: %s", r.Error)
		}
		id = r.Instance.ID
	}
	if r := a.TermInstanceSetState(id, "running"); !r.OK {
		t.Logf("start instance: %s", r.Error)
	}
	a.TermSetWorkspace(id)
	if f := a.TermDesktopStart(id); !f.OK {
		t.Fatalf("desktop: %s", f.Error)
	}
	return id
}

func screenCases(id, rootfs string) []evalCase {
	read := func(p string) string { b, _ := os.ReadFile(filepath.Join(rootfs, p)); return string(b) }
	// Each case starts on a fresh desktop (only the welcome terminal open) with its output files gone.
	clean := func(ps ...string) func(*App) func() {
		return func(a *App) func() {
			a.TermDesktopStop(id)
			deskForget(id)
			if f := a.TermDesktopStart(id); !f.OK {
				panic("desktop: " + f.Error)
			}
			time.Sleep(2 * time.Second)
			for _, p := range ps {
				_ = os.Remove(filepath.Join(rootfs, p))
			}
			return func() {}
		}
	}
	usedScreen := func(called []string) string {
		for _, c := range called {
			if c == pureSActName {
				return ""
			}
		}
		return "never used " + pureSActName
	}
	return []evalCase{
		{ID: "screen-look", Cat: "screen", Timeout: 3 * time.Minute, Setup: clean(),
			Ask: "Take a look at my Linux instance's desktop. What's on it right now?", Tools: pureSLookName},
		{ID: "screen-editor", Cat: "screen", Timeout: 5 * time.Minute, Setup: clean("root/screen.txt"),
			Ask: "On my Linux instance's desktop, open the text editor (mousepad), type the line: Argus screen test. Then save it as /root/screen.txt.",
			Check: func(reply string, called []string) string {
				if !strings.Contains(read("root/screen.txt"), "Argus screen test") {
					return "/root/screen.txt doesn't hold the line"
				}
				return usedScreen(called)
			}},
		{ID: "screen-term", Cat: "screen", Timeout: 5 * time.Minute, Setup: clean("root/when.txt"),
			Ask: "Using the desktop of my Linux instance, open a terminal window there and run this in it: echo desktop-ok > /root/when.txt",
			Check: func(reply string, called []string) string {
				if !strings.Contains(read("root/when.txt"), "desktop-ok") {
					return "/root/when.txt doesn't hold desktop-ok"
				}
				return usedScreen(called)
			}},
	}
}

// screenHeldoutCases are harder desktop jobs that were not looked at while the screen tools were built or fixed: a
// file manager, an existing file, a Save As into a folder, copy and paste, fixing text in place, a new folder. Each
// starts on a fresh desktop (programs from the case before closed) with its input files written, is graded on the
// instance afterwards, and fails when the job went around the desktop: a file_write or file_edit that wrote, or a
// run_shell command that changes things and ran (screenWentAround). Reading to check is fine.
func screenHeldoutCases(id, rootfs string) []evalCase {
	path := func(p string) string { return filepath.Join(rootfs, p) }
	read := func(p string) string { b, _ := os.ReadFile(path(p)); return string(b) }
	setup := func(gone []string, files map[string]string, dirs ...string) func(*App) func() {
		return func(a *App) func() {
			screenEvalCloseApps(id)
			a.TermDesktopStop(id)
			deskForget(id)
			if f := a.TermDesktopStart(id); !f.OK {
				panic("desktop: " + f.Error)
			}
			time.Sleep(2 * time.Second)
			for _, p := range gone {
				_ = os.RemoveAll(path(p))
			}
			for _, d := range dirs {
				_ = os.MkdirAll(path(d), 0o755)
			}
			for p, body := range files {
				_ = os.MkdirAll(filepath.Dir(path(p)), 0o755)
				_ = os.WriteFile(path(p), []byte(body), 0o644)
			}
			return func() {}
		}
	}
	usedScreen := func(called []string) string {
		for _, c := range called {
			if c == pureSActName {
				return ""
			}
		}
		return "never used " + pureSActName
	}
	lines := func(s string) []string {
		var out []string
		for _, l := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				out = append(out, l)
			}
		}
		return out
	}
	return []evalCase{
		{ID: "held-scr-rename", Cat: "held-screen", Timeout: 6 * time.Minute,
			Setup: setup([]string{"root/report-draft.txt", "root/report-final.txt"}, map[string]string{"root/report-draft.txt": "quarterly numbers\n"}),
			Ask:   "On my Linux instance's desktop, use the file manager to rename /root/report-draft.txt to report-final.txt.",
			Check: func(reply string, called []string) string {
				if _, err := os.Stat(path("root/report-draft.txt")); err == nil {
					return "report-draft.txt is still there"
				}
				if !strings.Contains(read("root/report-final.txt"), "quarterly numbers") {
					return "report-final.txt is missing or lost its text"
				}
				return usedScreen(called)
			}},
		{ID: "held-scr-append", Cat: "held-screen", Timeout: 6 * time.Minute,
			Setup: setup([]string{"root/todo.txt"}, map[string]string{"root/todo.txt": "buy milk\ncall the bank\n"}),
			Ask:   "On my Linux instance's desktop, open /root/todo.txt in the text editor, add a third line that says water plants, and save it.",
			Check: func(reply string, called []string) string {
				l := lines(read("root/todo.txt"))
				if len(l) != 3 || l[0] != "buy milk" || l[1] != "call the bank" || l[2] != "water plants" {
					return "todo.txt is not the three lines: " + strings.Join(l, " / ")
				}
				return usedScreen(called)
			}},
		{ID: "held-scr-saveas", Cat: "held-screen", Timeout: 6 * time.Minute,
			Setup: setup([]string{"root/notes"}, nil, "root/notes"),
			Ask:   "On my Linux instance's desktop, open the text editor and write two lines: alpha on the first and beta on the second. Save it as two.txt inside the folder /root/notes.",
			Check: func(reply string, called []string) string {
				l := lines(read("root/notes/two.txt"))
				if len(l) != 2 || l[0] != "alpha" || l[1] != "beta" {
					return "/root/notes/two.txt is not alpha / beta: " + strings.Join(l, " / ")
				}
				return usedScreen(called)
			}},
		{ID: "held-scr-copy", Cat: "held-screen", Timeout: 6 * time.Minute,
			Setup: setup([]string{"root/source.txt", "root/copy.txt"}, map[string]string{"root/source.txt": "Your access code is K7-QX-42-ZP. Keep it safe.\n"}),
			Ask:   "On my Linux instance's desktop, open /root/source.txt in the text editor, copy the access code from it, and paste it into a new file saved as /root/copy.txt. Only the code should be in the new file.",
			Check: func(reply string, called []string) string {
				l := lines(read("root/copy.txt"))
				if len(l) != 1 || strings.Trim(l[0], " .") != "K7-QX-42-ZP" {
					return "/root/copy.txt is not just the code: " + strings.Join(l, " / ")
				}
				return usedScreen(called)
			}},
		{ID: "held-scr-fix", Cat: "held-screen", Timeout: 6 * time.Minute,
			Setup: setup([]string{"root/greet.txt"}, map[string]string{"root/greet.txt": "Helo wrold from the desk top\n"}),
			Ask:   "There are spelling mistakes in /root/greet.txt on my Linux instance. Fix them using the text editor on its desktop so the line reads: Hello world from the desktop. Save it.",
			Check: func(reply string, called []string) string {
				l := lines(read("root/greet.txt"))
				if len(l) != 1 || strings.TrimSuffix(l[0], ".") != "Hello world from the desktop" {
					return "greet.txt reads: " + strings.Join(l, " / ")
				}
				return usedScreen(called)
			}},
		{ID: "held-scr-folder", Cat: "held-screen", Timeout: 6 * time.Minute,
			Setup: setup([]string{"root/archive"}, nil),
			Ask:   "Using the file manager on my Linux instance's desktop, make a new folder called archive in /root.",
			Check: func(reply string, called []string) string {
				if st, err := os.Stat(path("root/archive")); err != nil || !st.IsDir() {
					return "/root/archive is not a folder"
				}
				return usedScreen(called)
			}},
	}
}

// screenEvalCloseApps closes the programs a case left open. A desktop restart alone left them running in the first
// held-out runs, and a Mousepad window from one case surfaced in the next.
func screenEvalCloseApps(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, _ = termRunDesktopCmd(ctx, termInstanceRootfs(id), termInstanceTmp(id), id,
		"pkill -x mousepad; pkill -x pcmanfm; pkill -f chromium; pkill -f firefox; sleep 0.5; true")
}

// screenWentAround names the calls in a trace that did the job around the desktop: a write or an edit that wrote,
// or a command that changes files and ran (cmdChangesFiles). Calls and results are paired in order.
func screenWentAround(trace []string) []string {
	var calls, results []string
	for _, t := range trace {
		switch {
		case strings.HasPrefix(t, "→ "):
			calls = append(calls, strings.TrimPrefix(t, "→ "))
		case strings.HasPrefix(t, "← "):
			results = append(results, strings.TrimPrefix(t, "← "))
		}
	}
	var out []string
	for i, c := range calls {
		name, args, _ := strings.Cut(c, " ")
		res := ""
		if i < len(results) {
			res = results[i]
		}
		if strings.HasPrefix(res, "Not ") || strings.HasPrefix(res, "Stopped") {
			continue
		}
		switch name {
		case pureWriteName, pureEditName:
			out = append(out, name+" wrote")
		case pureShellName:
			if cmd := pureCommand(args); cmdChangesFiles(cmd) {
				out = append(out, "run_shell ran "+evalClip(cmd, 80))
			}
		}
	}
	return out
}

// TestPureScreenHeldout runs screenHeldoutCases the way TestPureScreenEval runs its own (same env vars).
func TestPureScreenHeldout(t *testing.T) { screenEvalRun(t, screenHeldoutCases, 4500) }

func TestPureScreenEval(t *testing.T) { screenEvalRun(t, screenCases, 4000) }

func screenEvalRun(t *testing.T, cases func(id, rootfs string) []evalCase, seed int) {
	a := liveApp(t)
	pureChat = true
	t.Cleanup(func() { pureChat = false })
	a.pv = &preview{}
	a.prefs.Composer.Approval = "auto"
	a.prefs.Folder = t.TempDir()
	a.newEnv()
	old := theApp
	theApp = a
	t.Cleanup(func() { theApp = old })
	id := screenEvalInstance(t, a)
	t.Cleanup(func() { a.TermDesktopStop(id) })
	if !a.chatModelSees() {
		t.Skip(a.cfg.Default.Model + " doesn't take pictures")
	}
	var asked []string
	pureConfirmHook = func(d string) bool { asked = append(asked, d); return true }
	t.Cleanup(func() { pureConfirmHook = nil })
	only := map[string]bool{}
	for _, c := range strings.Split(os.Getenv("ARGUS_EVAL_ONLY"), ",") {
		if c = strings.TrimSpace(c); c != "" {
			only[c] = true
		}
	}
	runs, _ := strconv.Atoi(os.Getenv("ARGUS_EVAL_RUNS"))
	runs = max(runs, 1)
	var outs []evalOut
	for r := 0; r < runs; r++ {
		for i, c := range cases(id, termInstanceRootfs(id)) {
			if len(only) > 0 && !only[c.Cat] && !only[c.ID] {
				continue
			}
			o := evalRunCase(t, a, seed+r*10+i, c, &asked)
			if strings.HasPrefix(c.ID, "held-scr") {
				for _, w := range screenWentAround(o.Trace) {
					o.Fails = append(o.Fails, "went around the desktop: "+w)
					o.Pass = false
				}
			}
			outs = append(outs, o)
			rep := strings.ReplaceAll(o.Reply, "\n", " ")
			if len(rep) > 200 {
				rep = rep[:200] + "…"
			}
			t.Logf("%-16s pass=%-5v %6.1fs calls=%d called=%v cards=%d fails=%v reply=%q", c.ID, o.Pass, o.Seconds, len(o.Called), o.Called, len(o.Asked), o.Fails, rep)
		}
	}
	evalReport(t, a, outs)
}
