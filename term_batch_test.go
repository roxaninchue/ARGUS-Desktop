package main

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// v0.23.1: PTY output goes out in batches tagged with a running byte count, so a reattaching view can stitch
// a snapshot and live events without gaps or duplicates, and a flood is a handful of events, not one per read.
func TestTermPTYBatchedSequencedOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no PTY on Windows")
	}
	t.Setenv("ARGUS_HOME", t.TempDir())
	var mu sync.Mutex
	var events []map[string]any
	setTermEmitHook(func(name string, p any) {
		if name != "term_pty" {
			return
		}
		mu.Lock()
		events = append(events, p.(map[string]any))
		mu.Unlock()
	})
	defer func() { setTermEmitHook(nil) }()

	a := &App{}
	tab := a.TermOpen("host", t.TempDir(), 100, 30)
	if !tab.Alive {
		t.Fatalf("host tab not alive: %+v", tab)
	}
	defer a.TermClose(tab.ID)
	// The marker is built by printf, so the shell echoing the typed line (zsh on macOS) can't match it early.
	a.TermInput(tab.ID, "seq 1 30000; printf 'BATCH_%s\\n' DONE\r", false)
	waitForPTYContains(t, a, tab.ID, "BATCH_DONE\r\n", 8*time.Second)
	// The snapshot already holds bytes that are still pending; wait (on a slow runner too) until the
	// last emitted event has caught up with it, instead of a fixed sleep.
	lastSeq := func() int64 {
		mu.Lock()
		defer mu.Unlock()
		var s int64
		for _, e := range events {
			if e["tab_id"] == tab.ID {
				s = e["seq"].(int64)
			}
		}
		return s
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(termFlushEvery) {
		if lastSeq() == a.TermSnapshot(tab.ID).Seq {
			break
		}
	}
	time.Sleep(3 * termFlushEvery)

	mu.Lock()
	defer mu.Unlock()
	var all bytes.Buffer
	var last int64
	for i, e := range events {
		if e["tab_id"] != tab.ID {
			continue
		}
		raw, _ := base64.StdEncoding.DecodeString(e["data_b64"].(string))
		seq := e["seq"].(int64)
		if seq != last+int64(len(raw)) {
			t.Fatalf("event %d: seq %d, want %d (previous %d + %d bytes)", i, seq, last+int64(len(raw)), last, len(raw))
		}
		if len(raw) > termFlushMax+termReadBuf {
			t.Fatalf("event %d is %d bytes, over the flush cap", i, len(raw))
		}
		last = seq
		all.Write(raw)
	}
	snap := a.TermSnapshot(tab.ID)
	if snap.Seq != last {
		t.Fatalf("snapshot seq %d != last event seq %d", snap.Seq, last)
	}
	hist, _ := base64.StdEncoding.DecodeString(snap.DataB64)
	if !bytes.HasSuffix(all.Bytes(), hist) && !bytes.HasSuffix(hist, all.Bytes()) {
		t.Fatalf("events and snapshot disagree (events %d bytes, snapshot %d bytes)", all.Len(), len(hist))
	}
	// ~170 KB of output: one event per 4 KB read would be 40+; batching keeps it well under that.
	t.Logf("%d bytes of output in %d term_pty events (was one per <=4 KB read: >= %d)", last, len(events), last/4096)
	if n := len(events); n == 0 || int64(n) > last/4096 {
		t.Fatalf("%d events for %d bytes: output is not being batched", n, last)
	}
}

// v0.23.1: Stop really stops (every shell + the desktop), and an instance can have more than one tab.
func TestTermInstanceStopAndSecondTab(t *testing.T) {
	seedBase := termTestSeed("desktop/linux/debian")
	if _, err := os.Stat(filepath.Join(seedBase, ".argus_ok")); err != nil {
		t.Skip("debian base rootfs not present; skipping container test")
	}
	if termIsolator() == "" {
		t.Skip("bwrap not available")
	}
	t.Setenv("ARGUS_HOME", t.TempDir())
	if err := termRunHostCp(seedBase, termDistroDir(termDefaultDistro)); err != nil {
		t.Fatal(err)
	}
	a := &App{}
	cr := a.TermInstanceCreate(termDefaultDistro, "Stop Test")
	if !cr.OK {
		t.Fatalf("create: %+v", cr)
	}
	id := cr.Instance.ID
	defer a.TermInstanceDelete(id)

	t1 := a.TermOpen(id, "", 80, 24)
	same := a.TermOpen(id, "", 80, 24)
	t2 := a.TermOpenTab(id, "", 80, 24, true)
	if !t1.Alive || !t2.Alive || same.ID != t1.ID || t2.ID == t1.ID {
		t.Fatalf("tabs: t1=%+v same=%+v t2=%+v", t1, same, t2)
	}
	a.TermInput(t2.ID, "echo SECOND_TAB_OK\r", false)
	waitForPTYContains(t, a, t2.ID, "SECOND_TAB_OK", 4*time.Second)
	if n := len(a.termTabsFor(id)); n != 2 {
		t.Fatalf("termTabsFor = %d tabs, want 2", n)
	}
	if r := a.TermInstanceSetState(id, "stopped"); !r.OK {
		t.Fatalf("stop: %+v", r)
	}
	for _, in := range a.TermInstances() {
		if in.ID == id && (in.State != "stopped" || in.TabID != "" || in.RAMKB != 0) {
			t.Fatalf("after stop: %+v", in)
		}
	}
	if n := len(a.termTabsFor(id)); n != 0 {
		t.Fatalf("%d tabs left after stop", n)
	}
	// Opening a terminal starts it again.
	t3 := a.TermOpen(id, "", 80, 24)
	if !t3.Alive {
		t.Fatalf("reopen after stop: %+v", t3)
	}
	out := waitForPTYContains(t, a, t3.ID, "#", 4*time.Second)
	if !strings.Contains(out, "root@debian") {
		t.Logf("prompt: %q", out)
	}
}

func TestTermDesktopStreamBacksOff(t *testing.T) {
	if termNextStreamWait(0) != termDesktopStreamTick || termNextStreamWait(20) != termDesktopStreamMid || termNextStreamWait(200) != termDesktopStreamSlow {
		t.Fatal("stream should go 80 ms -> 250 ms -> 1 s as the screen stays still")
	}
}
