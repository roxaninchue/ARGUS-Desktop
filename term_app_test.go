package main

import (
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func waitForPTYContains(t *testing.T, a *App, tabID, needle string, timeout time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		snap := a.TermSnapshot(tabID)
		raw, _ := base64.StdEncoding.DecodeString(snap.DataB64)
		s := string(raw)
		if strings.Contains(s, needle) {
			return s
		}
		time.Sleep(40 * time.Millisecond)
	}
	snap := a.TermSnapshot(tabID)
	raw, _ := base64.StdEncoding.DecodeString(snap.DataB64)
	t.Fatalf("timed out waiting for %q in PTY output; got:\n%s", needle, string(raw))
	return ""
}

func TestTermRealPTYHostCwdAndAutoCheckpointRollback(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell commands; Windows is covered by TestTermWindowsConPTY")
	}
	home := t.TempDir()
	t.Setenv("ARGUS_HOME", home)
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "hello.txt"), []byte("version-1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := &App{}
	tab := a.TermOpen("host", work, 100, 24)
	defer a.TermClose(tab.ID)
	if !tab.Alive || tab.EnvID != "host" {
		t.Fatalf("expected live host PTY tab, got %+v", tab)
	}

	time.Sleep(150 * time.Millisecond)
	if !a.TermInput(tab.ID, "printf 'ARGUS_%s_OK\\n' PTY\r", true) {
		t.Fatal("TermInput failed")
	}
	waitForPTYContains(t, a, tab.ID, "ARGUS_PTY_OK", 4*time.Second)

	a.TermInput(tab.ID, "echo version-2 > hello.txt && touch extra.txt && printf 'MUT_%s\\n' DONE\r", true)
	waitForPTYContains(t, a, tab.ID, "MUT_DONE", 4*time.Second)

	b, err := os.ReadFile(filepath.Join(work, "hello.txt"))
	if err != nil || strings.TrimSpace(string(b)) != "version-2" {
		t.Fatalf("expected version-2 on disk, got %q err=%v", string(b), err)
	}
	if _, err := os.Stat(filepath.Join(work, "extra.txt")); err != nil {
		t.Fatalf("expected extra.txt to exist: %v", err)
	}

	cps := a.TermCheckpointList(tab.ID)
	if len(cps) == 0 {
		t.Fatal("expected auto-checkpoint to be recorded before mutating command")
	}

	rb := a.TermCheckpointRollback(cps[0].ID)
	if !rb.OK || rb.SafetyID == "" {
		t.Fatalf("rollback failed: %+v", rb)
	}
	b, _ = os.ReadFile(filepath.Join(work, "hello.txt"))
	if strings.TrimSpace(string(b)) != "version-1" {
		t.Fatalf("expected hello.txt restored to version-1, got %q", string(b))
	}
	if _, err := os.Stat(filepath.Join(work, "extra.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected extra.txt removed by rollback, err=%v", err)
	}

	if !a.TermResize(tab.ID, 120, 36) {
		t.Fatal("TermResize failed")
	}
}

func TestTermDesktopRejectsHost(t *testing.T) {
	a := &App{}
	for _, id := range []string{"", "host"} {
		if r := a.TermDesktopStart(id); r.OK || !strings.Contains(r.Error, "isolated Linux") {
			t.Fatalf("expected TermDesktopStart(%q) to reject host, got %+v", id, r)
		}
		if r := a.TermDesktopInput(id, TermDesktopInputReq{Action: "click", X: 10, Y: 10}); r.OK {
			t.Fatalf("expected TermDesktopInput(%q) to reject host", id)
		}
		if r := a.TermComputerUseTakeOver(id, true); r.OK {
			t.Fatalf("expected TermComputerUseTakeOver(%q) to reject host", id)
		}
	}
}

func TestTermInstanceLifecycleIsolationAndDesktop(t *testing.T) {
	// Skip gracefully if the base Debian rootfs isn't staged in ~/.argus-local-test yet.
	seedBase := termTestSeed("desktop/linux/debian")
	if _, err := os.Stat(filepath.Join(seedBase, ".argus_ok")); err != nil {
		t.Skip("debian base rootfs not present in ~/.argus-local-test; skipping container test")
	}
	if termIsolator() == "" {
		t.Skip("bwrap not available")
	}

	home := t.TempDir()
	t.Setenv("ARGUS_HOME", home)
	// Fast clone seed base into temp ARGUS_HOME so test stays quick and isolated.
	if err := os.MkdirAll(termLinuxRoot(), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := os.Stat(seedBase); err == nil && out.IsDir() {
		// Symlink or copy only when small; use cp -a --reflink=auto
		dst := termDistroDir(termDefaultDistro)
		_ = os.RemoveAll(dst)
		_ = os.Symlink(seedBase, dst)
		// ActuallyTermCreate copies with cp -a; remove symlink and copy cleanly from seedBase/.. or use cp -rL
		_ = os.Remove(dst)
		cp := termRunHostCp(seedBase, dst)
		if cp != nil {
			t.Fatalf("copy seed debian failed: %v", cp)
		}
	}

	a := &App{}
	// Create an isolated Debian instance & make sure dev tools install/verify.
	cr := a.TermInstanceCreate(termDefaultDistro, "Test Debian")
	if !cr.OK || cr.Instance == nil {
		t.Fatalf("TermInstanceCreate failed: %+v", cr)
	}
	inst := cr.Instance
	defer a.TermInstanceDelete(inst.ID)

	// Verify isolation & dev tools via TermSetWorkspace + workspaceExecOverride.
	ws := a.TermSetWorkspace(inst.ID)
	if ws.Workspace != inst.ID {
		t.Fatalf("expected active workspace %q, got %q", inst.ID, ws.Workspace)
	}
	out, ok := a.workspaceExecOverride(context.Background(), "hostname && pwd && python3 --version && go version && git --version && ls -la /root", 90*time.Second)
	if !ok {
		t.Fatalf("workspaceExecOverride failed: %s", out)
	}
	if !strings.Contains(out, inst.ID) || !strings.Contains(out, "/root") || !strings.Contains(out, "Python 3") || !strings.Contains(out, "go version") || !strings.Contains(out, "git version") {
		t.Fatalf("expected isolated hostname + python3 + go + git in output:\n%s", out)
	}
	if strings.Contains(out, "Blaze-Projects") || strings.Contains(out, "ComfyUI") {
		t.Fatalf("host home leaked into instance output:\n%s", out)
	}

	// Open PTY tab for this instance, verify idle -> running -> frozen -> resume.
	tab := a.TermOpen(inst.ID, "", 90, 24)
	if !tab.Alive || tab.InstanceID != inst.ID {
		t.Fatalf("expected live instance PTY tab, got %+v", tab)
	}
	time.Sleep(150 * time.Millisecond)
	a.TermInput(tab.ID, "echo BEFORE_FREEZE\r", false)
	waitForPTYContains(t, a, tab.ID, "BEFORE_FREEZE", 4*time.Second)

	// Idle state
	if r := a.TermInstanceSetState(inst.ID, "idle"); !r.OK {
		t.Fatalf("idle transition failed: %+v", r)
	}
	// Frozen state -> 0 RAM
	if r := a.TermInstanceSetState(inst.ID, "frozen"); !r.OK {
		t.Fatalf("frozen transition failed: %+v", r)
	}
	var found *TermInstance
	for _, item := range a.TermInstances() {
		if item.ID == inst.ID {
			cp := item
			found = &cp
		}
	}
	if found == nil || found.State != "frozen" || found.RAMKB != 0 {
		t.Fatalf("expected frozen state with 0 RAM, got %+v", found)
	}

	// Thaw/open again -> scrollback preserved
	tab2 := a.TermOpen(inst.ID, "", 90, 24)
	snap := waitForPTYContains(t, a, tab2.ID, "BEFORE_FREEZE", 4*time.Second)
	if !strings.Contains(snap, "Resumed from frozen state") {
		t.Fatalf("expected thaw banner in resumed scrollback, got:\n%s", snap)
	}

	// Start isolated Xvfb desktop & verify non-empty JPEG frame + click/type input
	frame := a.TermDesktopStart(inst.ID)
	if !frame.OK || frame.ImgB64 == "" || frame.Width != 1280 || frame.Height != 720 {
		t.Fatalf("TermDesktopStart failed: %+v", frame)
	}
	frame2 := a.TermDesktopInput(inst.ID, TermDesktopInputReq{Action: "click", X: 200, Y: 200})
	if !frame2.OK || frame2.ImgB64 == "" {
		t.Fatalf("TermDesktopInput failed: %+v", frame2)
	}
	a.TermDesktopStop(inst.ID)
}

// termTestSeed points at a pre-staged rootfs under $ARGUS_TEST_SEED (default ~/.argus-local-test).
// v0.23.1: was a hard-coded /home/sam path, so the container tests skipped on every other machine.
func termTestSeed(rel string) string {
	root := os.Getenv("ARGUS_TEST_SEED")
	if root == "" {
		h, _ := os.UserHomeDir()
		root = filepath.Join(h, ".argus-local-test")
	}
	return filepath.Join(root, rel)
}

func termRunHostCp(src, dst string) error {
	return copyDirReflinkOrWalk(src, dst)
}

func copyDirReflinkOrWalk(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return exec.Command("cp", "-a", "--reflink=auto", src, dst).Run()
}
