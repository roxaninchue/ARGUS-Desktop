//go:build !windows

package main

// Stop audit (plan step 2, the owner 2026-12-04: "Hitting stop didn't stop the command or the agent"). Each tool that
// can run long is started on something that takes 30 s, the turn is stopped 300 ms in, and the test checks two
// things: the tool returned within a second, and the process it started is gone. pureRunStoppable is the backstop;
// these call pureRun directly so a tool that relies on the backstop fails here.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// hangLine is a shell line that records its pid and then sleeps 30 s as that same process.
func hangLine(pid string) string { return "echo $$ > " + pid + "; exec sleep 30" }

func pidGone(t *testing.T, pidFile string) bool {
	t.Helper()
	var pid int
	if !waitFor(2*time.Second, func() bool {
		b, err := os.ReadFile(pidFile)
		if err != nil {
			return false
		}
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		return pid > 0
	}) {
		t.Fatalf("the command never started (no %s)", pidFile)
	}
	return waitFor(2*time.Second, func() bool { return syscall.Kill(pid, 0) != nil })
}

func stopMidway(t *testing.T, a *App, s *session, c llm.ToolCall) (string, time.Duration) {
	t.Helper()
	ctx, cancel := context.WithCancel(withDeclines(context.Background()))
	go func() { time.Sleep(300 * time.Millisecond); cancel() }()
	t0 := time.Now()
	res := a.pureRun(ctx, s, c)
	return res, time.Since(t0)
}

func TestStopAuditEveryLongTool(t *testing.T) {
	if _, err := exec.LookPath("sleep"); err != nil {
		t.Skip("no sleep on PATH")
	}
	cases := []struct {
		name string
		call func(t *testing.T, a *App, pid string) llm.ToolCall
	}{
		{"run_shell", func(t *testing.T, a *App, pid string) llm.ToolCall {
			b, _ := json.Marshal(map[string]string{"command": hangLine(pid)})
			return shellCall("1", string(b))
		}},
		{"run_code", func(t *testing.T, a *App, pid string) llm.ToolCall {
			b, _ := json.Marshal(map[string]string{"language": "bash", "code": hangLine(pid)})
			return fileCall("1", "run_code", string(b))
		}},
		{"git", func(t *testing.T, a *App, pid string) llm.ToolCall {
			dir := a.prefs.Folder
			if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
				t.Fatalf("git init: %v %s", err, out)
			}
			hook := filepath.Join(dir, ".git", "hooks", "pre-commit")
			_ = os.WriteFile(hook, []byte("#!/bin/sh\n"+hangLine(pid)+"\n"), 0o755)
			return gitCall("1", gitArgs("commit --allow-empty -m x"))
		}},
		{"install_tool", func(t *testing.T, a *App, pid string) llm.ToolCall {
			bin := t.TempDir()
			_ = os.WriteFile(filepath.Join(bin, "npm"), []byte("#!/bin/sh\n"+hangLine(pid)+"\n"), 0o755)
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			return fileCall("1", "install_tool", `{"name":"cowsay","manager":"npm"}`)
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, s, _ := pureStage5App(t, "autopilot")
			pid := filepath.Join(t.TempDir(), "pid")
			res, took := stopMidway(t, a, s, c.call(t, a, pid))
			if took > time.Second {
				t.Errorf("returned %v after Stop: %q", took, res)
			}
			if !pidGone(t, pid) {
				t.Errorf("the process kept running after Stop: %q", res)
			}
		})
	}
}

// fetch_page and web_search: the request is abandoned at Stop.
func TestStopAuditWeb(t *testing.T) {
	hang := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-hang:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(hang)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(300 * time.Millisecond); cancel() }()
	t0 := time.Now()
	_, _, _, _, err := tools.FetchText(ctx, srv.URL, true)
	if took := time.Since(t0); took > time.Second || err == nil {
		t.Fatalf("fetch_page: %v after Stop, err %v", took, err)
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	go func() { time.Sleep(300 * time.Millisecond); cancel2() }()
	t0 = time.Now()
	_ = tools.WebSearchFacts(ctx2, "argus desktop", 5)
	if took := time.Since(t0); took > 1500*time.Millisecond {
		t.Fatalf("web_search: %v after Stop", took)
	}
}
