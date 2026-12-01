package llm

import (
	"context"
	"sync"
	"time"
)

// Settle is how long a reply's calls get before the ones that finished go back to the
// model without the slow ones (0.27.0 async tool calls). A call still running then keeps
// running as a Pending call; its result reaches the model when it finishes.
var Settle = 8 * time.Second

// Pending is a tool call that was still running when its batch went back to the model.
type Pending struct {
	Index   int
	Started time.Time
	done    chan struct{}
	res     string
	took    time.Duration
}

func newPending(i int, t0 time.Time) *Pending {
	return &Pending{Index: i, Started: t0, done: make(chan struct{})}
}

func (p *Pending) set(res string) {
	p.res, p.took = res, time.Since(p.Started)
	close(p.done)
}

// Done reports whether the call has finished.
func (p *Pending) Done() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// Result is the call's result once Done (empty before).
func (p *Pending) Result() string {
	if !p.Done() {
		return ""
	}
	return p.res
}

// Took is how long the call ran (0 before it finished).
func (p *Pending) Took() time.Duration {
	if !p.Done() {
		return 0
	}
	return p.took
}

// Wait blocks until the call finishes, ctx ends or d passes (d <= 0: no limit). It
// reports whether the call finished.
func (p *Pending) Wait(ctx context.Context, d time.Duration) bool {
	var tc <-chan time.Time
	if d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		tc = t.C
	}
	select {
	case <-p.done:
		return true
	case <-ctx.Done():
		return p.Done()
	case <-tc:
		return p.Done()
	}
}

// WaitAny blocks until one of ps finishes (or ctx ends, or d passes). It reports whether
// one did.
func WaitAny(ctx context.Context, ps []*Pending, d time.Duration) bool {
	if len(ps) == 0 {
		return false
	}
	for _, p := range ps {
		if p.Done() {
			return true
		}
	}
	var tc <-chan time.Time
	if d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		tc = t.C
	}
	any := make(chan struct{}, 1)
	stop := make(chan struct{})
	defer close(stop)
	for _, p := range ps {
		go func(p *Pending) {
			select {
			case <-p.done:
				select {
				case any <- struct{}{}:
				default:
				}
			case <-stop:
			}
		}(p)
	}
	select {
	case <-any:
		return true
	case <-ctx.Done():
	case <-tc:
	}
	for _, p := range ps {
		if p.Done() {
			return true
		}
	}
	return false
}

// RunAsync runs a model's tool calls 0..n-1 the way RunBatch does, except that a call
// conc(i) allows (reads, and commands that don't ask the user first) starts at once and
// doesn't hold up the calls after it:
//
//   - A call conc(i) doesn't allow (a write, an approval, an agent tool) runs on the caller's
//     goroutine, in order, after the reads started before it have finished (a read before a
//     write sees the old file) but not after the commands before it (a long build doesn't
//     hold up an edit the model sent beside it).
//   - A concurrent call starts after the calls before it that run in order (a script written
//     in the same reply exists when it runs).
//   - Once every in-order call ran, RunAsync waits until every call finished, or until settle
//     has passed since the batch started and at least one result is in. Calls still running
//     then are handed to hold as Pending: they keep running, and the caller delivers their
//     results when they finish.
//
// read(i) marks the concurrent calls that are quick reads: they get CallTimeout and share
// MaxParallel slots. start, finish and hold are called on the caller's goroutine: start in
// call order before each call runs, then finish (or hold) once per started call, in call
// order. start returning false stops the batch (Stop was pressed); calls already running
// still finish. It reports whether every call started, and the calls still running.
func RunAsync(ctx context.Context, n int, conc, read func(i int) bool, settle time.Duration,
	start func(i int) bool, run func(ctx context.Context, i int) string,
	finish func(i int, res string), hold func(i int, p *Pending)) (bool, []*Pending) {
	if ctx == nil {
		ctx = context.Background()
	}
	t0 := time.Now()
	ps := make([]*Pending, n)
	inline := make([]bool, n)
	res := make([]string, n)
	sem := make(chan struct{}, MaxParallel)
	var reads sync.WaitGroup
	var all []*Pending
	started := 0
	ok := true
	for i := 0; i < n; i++ {
		if !start(i) {
			ok = false
			break
		}
		started = i + 1
		if !conc(i) {
			reads.Wait()
			inline[i] = true
			res[i] = guard(ctx, i, run)
			continue
		}
		p := newPending(i, time.Now())
		ps[i] = p
		all = append(all, p)
		if read(i) {
			reads.Add(1)
			go func(i int) {
				defer reads.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				p.set(timed(ctx, i, run))
			}(i)
		} else {
			go func(i int) { p.set(guard(ctx, i, run)) }(i)
		}
	}
	// Wait for the batch to settle.
	someIn := func() bool {
		for i := 0; i < started; i++ {
			if inline[i] || (ps[i] != nil && ps[i].Done()) {
				return true
			}
		}
		return false
	}
	allDone := func() bool {
		for _, p := range all {
			if !p.Done() {
				return false
			}
		}
		return true
	}
	for !allDone() {
		if ctx.Err() != nil {
			// Stop: every call gets its context's end; wait for them to say so.
			for _, p := range all {
				p.Wait(context.Background(), 5*time.Second)
			}
			break
		}
		left := settle - time.Since(t0)
		if left <= 0 && someIn() {
			break
		}
		var wait []*Pending
		for _, p := range all {
			if !p.Done() {
				wait = append(wait, p)
			}
		}
		if left <= 0 {
			WaitAny(ctx, wait, 0)
		} else {
			WaitAny(ctx, wait, left)
		}
	}
	var pending []*Pending
	for i := 0; i < started; i++ {
		switch {
		case inline[i]:
			finish(i, res[i])
		case ps[i].Done():
			finish(i, ps[i].Result())
		default:
			pending = append(pending, ps[i])
			hold(i, ps[i])
		}
	}
	return ok, pending
}
