//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeRecorder puts a shell script named arecord first on PATH (and hides the others).
func fakeRecorder(t *testing.T, body string) {
	t.Helper()
	d := t.TempDir()
	if err := os.WriteFile(filepath.Join(d, "arecord"), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", d+":/bin:/usr/bin")
	for _, n := range []string{"pw-record", "parecord"} {
		if p := lookCmd(n); p != "" && !strings.HasPrefix(p, d) {
			t.Skip(n + " is installed here; the fake arecord would not be picked")
		}
	}
}

func TestRecStartReportsRecorderThatDiesAtOnce(t *testing.T) {
	fakeRecorder(t, `echo "arecord: main:831: audio open error: Device or resource busy" >&2; exit 1`)
	a := &App{}
	err := a.RecStart()
	if !strings.Contains(err, "Device or resource busy") {
		t.Fatalf("RecStart = %q, want the recorder's own error", err)
	}
	stt.Lock()
	busy := stt.rec != nil
	stt.Unlock()
	if busy {
		t.Fatal("a dead recorder was left as the running recording")
	}
}

func TestRecStartStopsGently(t *testing.T) {
	// Records until interrupted, like arecord: writes the file, exits cleanly on SIGINT.
	fakeRecorder(t, `out=""; for a in "$@"; do out="$a"; done; trap 'exit 0' INT; head -c 4000 /dev/zero > "$out"; while :; do sleep 0.05; done`)
	a := &App{}
	if err := a.RecStart(); err != "" {
		t.Fatalf("RecStart = %q", err)
	}
	stt.Lock()
	wav := stt.wav
	stt.Unlock()
	start := time.Now()
	if tr := a.RecStop(true); tr.Error != "" {
		t.Fatalf("RecStop(cancel) = %+v", tr)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("RecStop waited for the kill timeout: the interrupt didn't reach the recorder")
	}
	if _, err := os.Stat(wav); !os.IsNotExist(err) {
		t.Fatal("the recording was left on disk after a cancel")
	}
	if tr := a.RecStop(false); tr.Error != "Nothing was recording." {
		t.Fatalf("second RecStop = %+v", tr)
	}
}
