package main

// The environment snapshot (docs/research/harness-proof-plan.md, before launch): before a turn's first step the
// chat's own shell reports the toolchains present and, in a git repository, its branch, commit and uncommitted
// files (internal/envsnap). The system line carries it as one sentence of facts, so the model doesn't spend its
// first calls on `go version` and `git status`. It is taken once per turn, before the loop, so the system line stays
// the same on every step; a chat reuses it for pureEnvTTL while its folder doesn't change.

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/envsnap"
)

var (
	pureEnvSnapOn  = true
	pureEnvTTL     = 10 * time.Minute
	pureEnvTimeout = 4 * time.Second
	pureEnvMu      sync.Mutex
	pureEnvSnaps   = map[string]pureEnvSnap{} // chat id + "\x00" + folder
)

type pureEnvSnap struct {
	line string
	at   time.Time
}

// pureEnvLine is the snapshot sentence for this turn, or "" when the turn has no shell, the check is off, or it
// found nothing.
func (a *App) pureEnvLine(s *session, names []string) string {
	if !pureEnvSnapOn || s == nil || !toolNamed(names, pureShellName) {
		return ""
	}
	e := a.tenv(s)
	if e == nil || e.Shell == nil {
		return ""
	}
	key := s.id + "\x00" + e.Shell.Cwd()
	pureEnvMu.Lock()
	c, ok := pureEnvSnaps[key]
	pureEnvMu.Unlock()
	if ok && time.Since(c.at) < pureEnvTTL {
		return c.line
	}
	// Its own context: nothing it prints reaches the turn's steps, and it ends at pureEnvTimeout.
	out := e.Shell.RunCtx(context.Background(), envsnap.Script(e.Shell.IsPowerShell()), pureEnvTimeout)
	if strings.HasPrefix(out, "exit 124") || strings.HasPrefix(out, "Error:") {
		return "" // too slow or no shell: say nothing rather than half a picture
	}
	line := envsnap.Parse(out).Line()
	pureEnvMu.Lock()
	pureEnvSnaps[key] = pureEnvSnap{line: line, at: time.Now()}
	pureEnvMu.Unlock()
	return line
}
