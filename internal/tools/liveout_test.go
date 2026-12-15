package tools

import (
	"context"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// An install printed nothing on screen until it was over. run_shell now sends each line as it lands, the shell's
// end marker never shows, and the model's result is the same as before.
func TestRunShellStreamsOutputAsItLands(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh")
	}
	var mu sync.Mutex
	var got []string
	var firstAt time.Time
	sink := func(s string) {
		mu.Lock()
		defer mu.Unlock()
		if firstAt.IsZero() && strings.Contains(s, "step 1") {
			firstAt = time.Now()
		}
		got = append(got, s)
	}
	dir := t.TempDir()
	e := &Env{Shell: NewShell("sh", "/bin/sh", dir)}
	start := time.Now()
	ctx := WithOutput(context.Background(), sink)
	res := RunCtx(ctx, e, "run_shell", `{"command":"echo step 1; sleep 1; echo step 2; printf 'progress 50%%'; sleep 1; echo; echo step 3"}`)
	end := time.Now()

	mu.Lock()
	all := strings.Join(got, "")
	fa := firstAt
	mu.Unlock()
	if fa.IsZero() || end.Sub(fa) < 1500*time.Millisecond {
		t.Fatalf("step 1 should show while the command still runs (first at %v, ended %v after start): %q", fa.Sub(start), end.Sub(start), all)
	}
	for _, w := range []string{"step 1\n", "step 2\n", "progress 50%", "step 3\n"} {
		if !strings.Contains(all, w) {
			t.Errorf("live output is missing %q: %q", w, all)
		}
	}
	if strings.Contains(all, cwdMark) {
		t.Errorf("the shell's end marker reached the screen: %q", all)
	}
	if !strings.HasPrefix(res, "exit 0") || !strings.Contains(res, "step 1") || !strings.Contains(res, "step 3") || strings.Contains(res, cwdMark) {
		t.Errorf("the model's result changed: %q", res)
	}

	// No sink: nothing changes.
	plain := RunCtx(context.Background(), &Env{Shell: NewShell("sh", "/bin/sh", dir)}, "run_shell", `{"command":"echo hi"}`)
	if !strings.HasPrefix(plain, "exit 0") || !strings.Contains(plain, "hi") {
		t.Errorf("without a sink: %q", plain)
	}
}

func TestDropMarkerKeepsEverythingElse(t *testing.T) {
	in := "a\n" + cwdMark + "/tmp\nb\n"
	if got := dropMarker(in); got != "a\nb\n" {
		t.Errorf("dropMarker = %q", got)
	}
	if got := dropMarker("plain\n"); got != "plain\n" {
		t.Errorf("dropMarker changed plain text: %q", got)
	}
}
