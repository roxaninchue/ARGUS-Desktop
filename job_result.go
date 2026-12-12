package main

// Unreleased (Finn, 12 Dec 2026: "background jobs finishing should alert Argus too in the chat they were started").
//
// A job a chat started (owner "chat:<id>", pure_jobs.go) that ends by itself comes back to that chat as a platform
// message, the way a background agent's report does (deliverResult): the chat on screen or running gets a turn, a
// closed chat has it filed and the user is told. The message says which job, how it ended, how long it ran and its
// last lines. Not sent for:
//   - a job stopped by job_stop or by the user (Argus or the user already knows),
//   - a job of a background agent's stand-in chat (the agent reads its own jobs),
//   - a job the chat's turn already saw end through job_log: a report still waiting in the queue is dropped, and one
//     that hasn't been sent yet isn't sent (jobSeen).

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// JobResultPrefix starts a finished job's message in its chat (the UI shows it as a small marker).
const JobResultPrefix = "[Background job result"

const jobResultLines = 15 // the last lines of output the message carries

// jobSeenSet: jobs whose end a turn already read (owner + id).
var jobSeenSet = struct {
	sync.Mutex
	m map[string]bool
}{m: map[string]bool{}}

func jobKey(owner string, id int) string { return fmt.Sprintf("%s#%d", owner, id) }
func jobHandle(id int) string            { return fmt.Sprintf("job:%d", id) }

// jobSeen records that the chat's turn read job id's end, and drops its report if it is waiting behind the turn.
func (a *App) jobSeen(s *session, id int) {
	owner := pureJobOwner(s)
	jobSeenSet.Lock()
	jobSeenSet.m[jobKey(owner, id)] = true
	jobSeenSet.Unlock()
	if ml := s.main(); ml != nil {
		h := jobHandle(id)
		ml.Drop(func(in agents.Input) bool { return !(in.Kind == "job" && in.Handle == h && in.Conv == s.id) })
	}
}

func jobWasSeen(owner string, id int) bool {
	jobSeenSet.Lock()
	defer jobSeenSet.Unlock()
	return jobSeenSet.m[jobKey(owner, id)]
}

// jobResultMessage is what the chat's model reads: facts only.
func jobResultMessage(v tools.JobView) string {
	state := "done"
	if v.Code != 0 {
		state = "failed"
	}
	took := v.Ended.Sub(v.Started).Round(time.Second)
	if took < 0 {
		took = 0
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s · job %d · %s · exit %d · %s]\n", JobResultPrefix, v.ID, state, v.Code, took)
	fmt.Fprintf(&b, "This message is from the %s app, not the user: job %d, started in this chat, ended by itself with exit code %d after %s.\nCommand: %s\n",
		brand.NAME, v.ID, v.Code, took, jobCmd(v.Cmd))
	b.WriteString(jobLines(v, jobResultLines))
	return b.String()
}

// jobBackToChat sends a finished job's report to the chat that started it.
func (a *App) jobBackToChat(id int, owner string) {
	conv, ok := strings.CutPrefix(owner, "chat:")
	if !ok || conv == "" || isAgentConv(conv) || a.env == nil || a.env.Jobs == nil {
		return
	}
	v, ok := a.env.Jobs.View(id, owner)
	if !ok || v.Running || v.Stopped || jobWasSeen(owner, id) {
		return
	}
	in := agents.Input{Kind: "job", Text: jobResultMessage(v), Handle: jobHandle(id), Conv: conv}
	if jobResultHook != nil {
		jobResultHook(in)
		return
	}
	a.deliverResult(in)
}

// jobResultHook lets tests see a report; nil in the app.
var jobResultHook func(in agents.Input)
