package main

// Unreleased (Finn, 12 Dec 2026): Background Tasks rows can be removed (the × on a row, Clear in the header) in the
// Overview and on the Jobs page. The list itself is tools.Jobs (internal/tools/jobs_dismiss.go): a running job is
// stopped first and leaves the list only once it has ended; Clear takes only jobs that have ended. Jobs live in
// memory and end when the app quits, so a removed job can't come back after a refresh, a poll or a restart.

import (
	"errors"
	"fmt"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// JobRemoval is what JobDismiss did.
type JobRemoval struct {
	Removed bool   `json:"removed"`         // the job is off the list
	Stopped bool   `json:"stopped"`         // it was running and was stopped first
	Error   string `json:"error,omitempty"` // why it is still listed ("" when removed)
}

// JobDismiss takes job id off Background Tasks, stopping it first when it still runs.
func (a *App) JobDismiss(id int) JobRemoval {
	js := a.jobList()
	if js == nil {
		return JobRemoval{Error: fmt.Sprintf("No job %d.", id)}
	}
	owner := ""
	if v, ok := js.View(id, ""); ok {
		owner = v.Owner
	}
	stopped, err := js.Dismiss(id, "")
	switch {
	case errors.Is(err, tools.ErrNoJob):
		a.jobsChanged(owner)
		return JobRemoval{Error: fmt.Sprintf("No job %d.", id)}
	case errors.Is(err, tools.ErrJobStillRunning):
		a.jobsChanged(owner)
		return JobRemoval{Stopped: stopped, Error: fmt.Sprintf("Job %d didn't stop yet, so it stays listed.", id)}
	case err != nil:
		return JobRemoval{Error: err.Error()}
	}
	a.jobsChanged(owner)
	return JobRemoval{Removed: true, Stopped: stopped}
}

// JobsClear takes every job that has ended off Background Tasks and returns how many. Running jobs stay.
func (a *App) JobsClear() int {
	js := a.jobList()
	if js == nil {
		return 0
	}
	bots := map[string]bool{}
	for _, v := range js.Views("") {
		if !v.Running && strings.HasPrefix(v.Owner, "bot:") {
			bots[v.Owner] = true
		}
	}
	n := js.ClearFinished("")
	if n > 0 {
		a.jobsChanged("")
		for o := range bots {
			a.jobsChanged(o)
		}
	}
	return n
}

func (a *App) jobList() *tools.Jobs {
	if a.env == nil {
		return nil
	}
	return a.env.Jobs
}

// jobsChanged tells the views the list changed: the Overview and Jobs page, and a bot's thread for a bot's job.
func (a *App) jobsChanged(owner string) {
	a.emit("jobs_changed", map[string]any{"removed": true})
	if id, ok := strings.CutPrefix(owner, "bot:"); ok {
		a.botEmitJobs(id)
	}
}
