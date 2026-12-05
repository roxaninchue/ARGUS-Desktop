//go:build live

package main

// Stage 9 eval (docs/PURE-MODELS.md, "Screen tools"): jobs on a real Linux instance's desktop, graded on the instance
// afterwards (a file it saved), not on the reply. Needs Linux with bubblewrap and network for the first run (the
// distro and the desktop stack download once into ARGUS_HOME). Use a model that takes pictures:
//
//	ARGUS_LIVE_PROVIDER=nvidia ARGUS_LIVE_MODEL=nvidia/nemotron-3.5-super-vl-120b-a12b ARGUS_EVAL_RUNS=3 \
//	  ARGUS_EVAL_OUT=/tmp/screen.json go test -tags live -run 'TestPureScreenEval$' -count=1 -v -timeout 20m .

import (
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
		if r := a.TermDistroInstall("alpine"); !r.OK {
			t.Fatalf("install alpine: %s", r.Error)
		}
		r := a.TermInstanceCreate("alpine", screenEvalName)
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

func TestPureScreenEval(t *testing.T) {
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
		for i, c := range screenCases(id, termInstanceRootfs(id)) {
			if len(only) > 0 && !only[c.Cat] && !only[c.ID] {
				continue
			}
			o := evalRunCase(t, a, 4000+r*10+i, c, &asked)
			outs = append(outs, o)
			rep := strings.ReplaceAll(o.Reply, "\n", " ")
			if len(rep) > 200 {
				rep = rep[:200] + "…"
			}
			t.Logf("%-14s pass=%-5v %6.1fs calls=%d called=%v cards=%d fails=%v reply=%q", c.ID, o.Pass, o.Seconds, len(o.Called), o.Called, len(o.Asked), o.Fails, rep)
		}
	}
	evalReport(t, a, outs)
}
