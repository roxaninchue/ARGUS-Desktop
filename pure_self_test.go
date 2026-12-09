package main

import (
	"context"
	"os"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"path/filepath"
	"strings"
	"testing"
)

func TestPureSelfKill(t *testing.T) {
	names := []string{"argus", "argus-desktop"}
	stop := []string{
		"kill 4242", "kill -9 4242", "taskkill /F /PID 4242", "Stop-Process -Id 4242 -Force",
		"pkill -f argus", "killall ARGUS-Desktop", "taskkill /IM argus-desktop.exe /F", "Stop-Process -Name argus",
		"pgrep -f argus | xargs kill -9", "kill $(pgrep argus)", "pkill -f 'wails dev'", "Get-Process argus* | Stop-Process",
		"cd ~/Projects/ARGUS-Desktop && pkill -f argus-desktop",
	}
	for _, c := range stop {
		if pureSelfKill(c, []int{4242}, names, nil) == "" {
			t.Errorf("%q stops the app but was let through", c)
		}
	}
	keep := []string{
		"kill 4243", "kill 42420", "cd ~/Projects/ARGUS-Desktop && kill 999", "pkill -f cargo", "ls argus",
		"go build ./... && echo kill", "grep -rn kill argus.go", "taskkill /IM node.exe /F", "ps aux | grep argus",
	}
	for _, c := range keep {
		if why := pureSelfKill(c, []int{4242}, names, nil); why != "" {
			t.Errorf("%q doesn't stop the app but was held: %s", c, why)
		}
	}
	why := pureSelfKill("pkill argus", []int{4242}, names, nil)
	for _, w := range []string{"should", "try", "must"} {
		if strings.Contains(strings.ToLower(why), w) {
			t.Errorf("the result tells the model what to do (%q): %s", w, why)
		}
	}
}

func TestUserAsksSelfStop(t *testing.T) {
	names := []string{"argus"}
	for _, m := range []string{"restart argus please", "kill Argus and rebuild", "quit this app", "restart yourself",
		"rebuild and restart Argus Desktop", "stop argus-desktop", "Argus, restart"} {
		if !userAsksSelfStop(m, names) {
			t.Errorf("%q asks for Argus to stop", m)
		}
	}
	for _, m := range []string{"build completed?", "kill the cargo build", "where is forgejo running?", "argus desktop git pull",
		// Unreleased (review, 9 Dec 2026): a sibling product or "the app" alone no longer unlocks a kill.
		"stop the argus-agent container", "restart argus-cli's dev server", "fix the close button in the app",
		"kill the argus cli build", "restart Argus Agent on the server"} {
		if userAsksSelfStop(m, names) {
			t.Errorf("%q doesn't ask for Argus to stop", m)
		}
	}
}

func TestPureSelfLine(t *testing.T) {
	if pureSelfLine("", false) != "" {
		t.Fatal("no shell, no line")
	}
	src := t.TempDir()
	os.WriteFile(filepath.Join(src, "go.mod"), []byte("module "+selfModule+"\n\ngo 1.22\n"), 0o600)
	sub := filepath.Join(src, "frontend")
	os.MkdirAll(sub, 0o755)
	l := pureSelfLine(sub, true)
	if !strings.Contains(l, "pid") || !strings.Contains(l, "own source code") {
		t.Fatalf("line: %s", l)
	}
	if strings.Contains(pureSelfLine(t.TempDir(), true), "own source code") {
		t.Fatal("another folder is not the app's source")
	}
	for _, w := range []string{"should", " try", "must", "never", "don't"} {
		if strings.Contains(strings.ToLower(l), w) {
			t.Errorf("the line says %q: %s", w, l)
		}
	}
}

// Unreleased (review, 9 Dec 2026): forms the first guard missed.
func TestPureSelfKillMore(t *testing.T) {
	names := []string{"argus", "argus-desktop"}
	pids := []int{4242, 4100} // the app, then wails dev
	ports := []int{34115}
	stop := []string{
		"kill 4100", "kill -TERM 4100", // the dev server that launched it
		"kill 0", "kill -9 -1", "kill -- -1", // its group / every process of the user
		"lsof -ti :34115 | xargs kill -9", "lsof -t -i:34115 | xargs kill", "fuser -k 34115/tcp", "npx kill-port 34115",
		"kill -9 $(lsof -t -i :34115)",
		"kill $(cat /tmp/argus-desktop.pid)",
		`osascript -e 'quit app "Argus"'`, `osascript -e 'tell application "Argus Desktop" to quit'`,
		"import os\nos.kill(4242, 9)", `subprocess.run(["pkill", "-f", "argus"])`, "process.kill(4100)",
	}
	for _, c := range stop {
		if pureSelfKill(c, pids, names, ports) == "" {
			t.Errorf("%q stops the app but was let through", c)
		}
	}
	keep := []string{
		"lsof -ti :5173 | xargs kill", "fuser -k 8080/tcp", "npx kill-port 3000", "kill 41000", "kill 10",
		"lsof -i :34115", `osascript -e 'quit app "Safari"'`, "kill %1",
	}
	for _, c := range keep {
		if why := pureSelfKill(c, pids, names, ports); why != "" {
			t.Errorf("%q doesn't stop the app but was held: %s", c, why)
		}
	}
}

func TestParsePorts(t *testing.T) {
	got := parsePorts("p4242\nf12\nn127.0.0.1:34115\nf13\nn*:9000\n", []int{4242}, false)
	if len(got) != 2 || got[0] != 34115 || got[1] != 9000 {
		t.Errorf("lsof: %v", got)
	}
	ns := "  TCP    127.0.0.1:34115   0.0.0.0:0   LISTENING   4242\r\n  TCP    0.0.0.0:445   0.0.0.0:0   LISTENING   4\r\n"
	if got := parsePorts(ns, []int{4242}, true); len(got) != 1 || got[0] != 34115 {
		t.Errorf("netstat: %v", got)
	}
}

func TestIsDevLauncher(t *testing.T) {
	for _, n := range []string{"wails", "wails3", "go", "node", "npm", "/usr/local/bin/air"} {
		if !isDevLauncher(n) {
			t.Errorf("%q launches the app in dev", n)
		}
	}
	for _, n := range []string{"launchd", "explorer.exe", "systemd", "zsh", "gnome-shell", ""} {
		if isDevLauncher(n) {
			t.Errorf("%q isn't a dev launcher", n)
		}
	}
}

func TestTurnAskSkipsJoined(t *testing.T) {
	a := &App{}
	s := &session{}
	s.hist = []llm.Message{{Role: "user", Content: "rebuild and restart argus desktop"}, {Role: "assistant", Content: "ok"},
		{Role: "user", Content: "stop, argus, wrong file"}}
	s.steer.joined = 1
	if got := a.turnAsk(s); !strings.Contains(got, "rebuild") {
		t.Errorf("turnAsk = %q, want the turn's opening message", got)
	}
	s.hist = []llm.Message{{Role: "user", Content: "fix the tests"}, {Role: "user", Content: "restart argus"}}
	if userAsksSelfStop(a.turnAsk(s), []string{"argus"}) != false {
		t.Error("a joined message unlocked the guard")
	}
}

// Unreleased (review, 9 Dec 2026): run_code reached Argus's own process without the guard; run_shell's joined
// messages no longer unlock it.
func TestSelfKillGuardBothTools(t *testing.T) {
	a, s, _ := pureStage5App(t, "autopilot")
	ctx := context.Background()
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "fix the failing test"})
	code := `{"language":"bash","code":"pkill -f argus-desktop"}`
	if res := a.pureRun(ctx, s, fileCall("c", "run_code", code)); !strings.Contains(res, "stops "+brand.NAME+" itself") {
		t.Errorf("run_code: %s", res)
	}
	if res := a.pureRun(ctx, s, fileCall("s", "run_shell", `{"command":"pkill -f argus-desktop"}`)); !strings.Contains(res, "stops "+brand.NAME+" itself") {
		t.Errorf("run_shell: %s", res)
	}
	a.mu.Lock()
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "restart argus desktop"})
	s.steer.joined = 1
	a.mu.Unlock()
	if res := a.pureRun(ctx, s, fileCall("j", "run_shell", `{"command":"pkill -f argus-desktop"}`)); !strings.Contains(res, "stops "+brand.NAME+" itself") {
		t.Errorf("a joined message unlocked it: %s", res)
	}
}
