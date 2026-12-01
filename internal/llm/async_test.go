package llm

import (
	"context"
	"sync"
	"testing"
	"time"
)

// 0.27.0 async tool calls: a slow call doesn't hold up the reply's other results.
func TestRunAsyncSlowCallKeepsRunning(t *testing.T) {
	names := []string{"file_read", "run_shell slow", "run_shell quick"}
	delay := []time.Duration{10 * time.Millisecond, 600 * time.Millisecond, 20 * time.Millisecond}
	var fin []int
	var held []int
	t0 := time.Now()
	ok, pend := RunAsync(context.Background(), 3, func(int) bool { return true }, func(i int) bool { return i == 0 }, 100*time.Millisecond,
		func(int) bool { return true },
		func(_ context.Context, i int) string { time.Sleep(delay[i]); return names[i] },
		func(i int, res string) {
			if res != names[i] {
				t.Fatalf("call %d got %q", i, res)
			}
			fin = append(fin, i)
		},
		func(i int, p *Pending) { held = append(held, i) })
	if !ok || len(pend) != 1 || len(held) != 1 || held[0] != 1 {
		t.Fatalf("ok %v pending %d held %v", ok, len(pend), held)
	}
	if len(fin) != 2 || fin[0] != 0 || fin[1] != 2 {
		t.Fatalf("finished %v, want [0 2]", fin)
	}
	if el := time.Since(t0); el > 400*time.Millisecond {
		t.Fatalf("the batch waited for the slow call: %s", el)
	}
	if pend[0].Done() {
		t.Fatal("the slow call can't be done yet")
	}
	if !pend[0].Wait(context.Background(), 2*time.Second) || pend[0].Result() != "run_shell slow" {
		t.Fatalf("late result %q", pend[0].Result())
	}
}

// Everything quick: no pending calls, and the batch is about as long as the slowest call.
func TestRunAsyncAllQuick(t *testing.T) {
	ok, pend := RunAsync(context.Background(), 4, func(int) bool { return true }, func(int) bool { return false }, time.Second,
		func(int) bool { return true },
		func(_ context.Context, i int) string { time.Sleep(30 * time.Millisecond); return "x" },
		func(int, string) {}, func(int, *Pending) { t.Fatal("nothing should be held") })
	if !ok || len(pend) != 0 {
		t.Fatalf("ok %v pending %d", ok, len(pend))
	}
}

// One slow call alone: nothing else to give the model, so the batch waits for it.
func TestRunAsyncLoneSlowCallIsWaitedFor(t *testing.T) {
	_, pend := RunAsync(context.Background(), 1, func(int) bool { return true }, func(int) bool { return false }, 20*time.Millisecond,
		func(int) bool { return true },
		func(_ context.Context, i int) string { time.Sleep(150 * time.Millisecond); return "done" },
		func(int, string) {}, func(int, *Pending) { t.Fatal("a lone call is never held") })
	if len(pend) != 0 {
		t.Fatal("pending")
	}
}

// Order where it matters: a write runs after the reads before it, a command after the write
// before it, and a long command before a write doesn't hold the write up.
func TestRunAsyncKeepsDependentOrder(t *testing.T) {
	var mu sync.Mutex
	at := map[int][2]time.Time{}
	mark := func(i int, s, e time.Time) { mu.Lock(); at[i] = [2]time.Time{s, e}; mu.Unlock() }
	// 0 slow command, 1 read, 2 write (in order), 3 command
	conc := func(i int) bool { return i != 2 }
	read := func(i int) bool { return i == 1 }
	d := []time.Duration{400 * time.Millisecond, 50 * time.Millisecond, 10 * time.Millisecond, 10 * time.Millisecond}
	RunAsync(context.Background(), 4, conc, read, 50*time.Millisecond, func(int) bool { return true },
		func(_ context.Context, i int) string {
			s := time.Now()
			time.Sleep(d[i])
			mark(i, s, time.Now())
			return ""
		},
		func(int, string) {}, func(int, *Pending) {})
	time.Sleep(450 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if at[2][0].Before(at[1][1]) {
		t.Fatal("the write ran before the read before it finished")
	}
	if at[3][0].Before(at[2][1]) {
		t.Fatal("the command ran before the write before it")
	}
	if !at[2][1].Before(at[0][1]) {
		t.Fatal("the write waited for the long command")
	}
}

// Stop: a running call gets its context's end and the batch returns.
func TestRunAsyncStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	t0 := time.Now()
	RunAsync(ctx, 2, func(int) bool { return true }, func(int) bool { return false }, time.Hour, func(int) bool { return true },
		func(c context.Context, i int) string { <-c.Done(); return "Stopped." },
		func(int, string) {}, func(int, *Pending) {})
	if time.Since(t0) > 2*time.Second {
		t.Fatal("Stop didn't end the batch")
	}
}
