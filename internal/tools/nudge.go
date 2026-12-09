package tools

import (
	"context"
	"time"
)

// NudgeGrace is how long a foreground command still gets to finish after a new message arrives.
var NudgeGrace = 2 * time.Second

// Unreleased (the owner, 9 Dec 2026: "new messages not to interrupt current runs unless the message says so").
// A nudge is how a running turn hears that the user sent a new message: waits end early and a command still running
// in the foreground keeps running as a job, so the turn reaches its next step and reads the message, while nothing
// that was running is stopped.

type nudgeKey struct{}

// WithNudge returns ctx carrying f, which gives the channel that closes when a new message waits for the turn.
func WithNudge(ctx context.Context, f func() <-chan struct{}) context.Context {
	return context.WithValue(ctx, nudgeKey{}, f)
}

// Nudged is the channel that closes when a new message waits for the turn: nil (never ready) without one.
func Nudged(ctx context.Context) <-chan struct{} {
	if ctx == nil {
		return nil
	}
	if f, ok := ctx.Value(nudgeKey{}).(func() <-chan struct{}); ok && f != nil {
		return f()
	}
	return nil
}
