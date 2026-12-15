package tools

// Live output of a running command (the owner, 15 Dec 2026: "when terminal commands run I can see them if the
// command is expanded, not only the final finished output"). An install or a build printed nothing on screen until
// it was over, so a two-minute install looked frozen. run_shell now hands what the command prints, as it prints it,
// to the turn's output sink; the app shows it in the step while it runs. The model's result is unchanged.

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"time"
)

type outKey struct{}

// WithOutput gives a turn's tool calls somewhere to send a running command's output.
func WithOutput(ctx context.Context, fn func(string)) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, outKey{}, fn)
}

// OutputOf is the output sink for this call, or nil.
func OutputOf(ctx context.Context) func(string) {
	if ctx == nil {
		return nil
	}
	fn, _ := ctx.Value(outKey{}).(func(string))
	return fn
}

const (
	liveEvery = 150 * time.Millisecond // how often the screen gets what came in: smooth without an event per byte
	liveHold  = 600 * time.Millisecond // a line with no newline yet (a progress bar) shows after this long
)

// liveWriter keeps the whole output for the result and passes it on in batches of whole lines. A line still being
// written waits (liveHold), so the shell's own end marker never flashes on screen.
type liveWriter struct {
	mu      sync.Mutex
	all     bytes.Buffer
	pending strings.Builder
	since   time.Time // when the oldest unsent text came in
	fn      func(string)
	stop    chan struct{}
	done    chan struct{}
}

func newLiveWriter(fn func(string)) *liveWriter {
	w := &liveWriter{fn: fn, stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(w.done)
		t := time.NewTicker(liveEvery)
		defer t.Stop()
		for {
			select {
			case <-w.stop:
				return
			case <-t.C:
				w.flush(false)
			}
		}
	}()
	return w
}

func (w *liveWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.all.Write(p)
	if w.pending.Len() == 0 {
		w.since = time.Now()
	}
	w.pending.Write(p)
	return len(p), nil
}

// flush sends the whole lines that came in (and a held partial line once it is old, or at the end).
func (w *liveWriter) flush(final bool) {
	w.mu.Lock()
	s := w.pending.String()
	send := ""
	if final || time.Since(w.since) >= liveHold {
		send, s = s, ""
	} else if i := strings.LastIndexAny(s, "\n\r"); i >= 0 {
		send, s = s[:i+1], s[i+1:]
	}
	w.pending.Reset()
	w.pending.WriteString(s)
	if s != "" && send != "" {
		w.since = time.Now()
	}
	w.mu.Unlock()
	if send = dropMarker(send); send != "" {
		w.fn(send)
	}
}

// close stops the ticker and sends what is left.
func (w *liveWriter) close() string {
	close(w.stop)
	<-w.done
	w.flush(true)
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.all.String()
}

// dropMarker takes the shell's end-of-command marker line out of what the user sees.
func dropMarker(s string) string {
	if !strings.Contains(s, cwdMark) {
		return s
	}
	lines := strings.SplitAfter(s, "\n")
	out := lines[:0]
	for _, l := range lines {
		if !strings.Contains(l, cwdMark) {
			out = append(out, l)
		}
	}
	return strings.Join(out, "")
}
