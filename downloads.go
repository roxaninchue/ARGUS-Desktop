package main

// Downloads (Dec 2026). A distro download, its dev tools, a desktop's packages and its browser ran with no sign
// anywhere except a progress line inside the panel that started them, and nothing could stop one. Every long
// download or install now registers here: the Downloads button on the rail (osdownloads.js) shows what is running
// with its progress, size, speed and time left, lets the user stop it, and keeps the recent finished ones. Anything
// that fetches for the user later (a song, a video) registers the same way: dlStart, then Bytes or Step as it
// goes, then Finish.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Download is one row of the Downloads panel.
type Download struct {
	ID      string  `json:"id"`
	Kind    string  `json:"kind"`  // distro | packages | desktop | app | music | video | file
	Title   string  `json:"title"` // "Ubuntu 24.04 LTS"
	Where   string  `json:"where,omitempty"`
	Detail  string  `json:"detail,omitempty"` // "Setting up xvfb", the last thing it did
	Done    int64   `json:"done"`             // bytes so far
	Total   int64   `json:"total"`            // bytes in all, 0 when unknown
	Percent int     `json:"percent"`          // 0-100, -1 when unknown (an install with no byte count)
	Speed   float64 `json:"speed"`            // bytes a second, over the last few seconds
	State   string  `json:"state"`            // active | done | failed | stopped
	Error   string  `json:"error,omitempty"`
	Started int64   `json:"started"` // unix ms
	Ended   int64   `json:"ended,omitempty"`
	CanStop bool    `json:"can_stop"`
}

const (
	dlKeepDone = 30                     // finished rows kept
	dlEmitGap  = 250 * time.Millisecond // progress events at most this often per row
)

// errDownloadStopped is what a download's context reports once the user pressed Stop.
var errDownloadStopped = errors.New("stopped")

type dlTask struct {
	mu       sync.Mutex
	d        Download
	stop     context.CancelFunc
	lastEmit time.Time
	lastAt   time.Time
	lastDone int64
}

var dlReg = struct {
	sync.Mutex
	rows []*dlTask
	n    int
}{}

// dlEmitHook replaces the event emit in tests.
var dlEmitHook func(Download)

// dlStart registers a download or install and returns its row. stop (may be nil) is what Stop calls.
func dlStart(kind, title, where string, stop context.CancelFunc) *dlTask {
	dlReg.Lock()
	dlReg.n++
	now := time.Now()
	t := &dlTask{d: Download{ID: fmt.Sprintf("dl%d-%d", now.UnixMilli(), dlReg.n), Kind: kind, Title: title, Where: where,
		Percent: -1, State: "active", Started: now.UnixMilli(), CanStop: stop != nil}, stop: stop, lastAt: now}
	dlReg.rows = append(dlReg.rows, t)
	dlReg.Unlock()
	t.emit(true)
	return t
}

// Bytes reports how much is in so far (total 0 = unknown).
func (t *dlTask) Bytes(done, total int64) {
	if t == nil {
		return
	}
	t.mu.Lock()
	now := time.Now()
	if dt := now.Sub(t.lastAt); dt >= time.Second {
		inst := float64(done-t.lastDone) / dt.Seconds()
		if t.d.Speed == 0 {
			t.d.Speed = inst
		} else {
			t.d.Speed = t.d.Speed*0.6 + inst*0.4
		}
		t.lastAt, t.lastDone = now, done
	}
	t.d.Done, t.d.Total = done, total
	if total > 0 {
		t.d.Percent = int(done * 100 / total)
	}
	t.mu.Unlock()
	t.emit(false)
}

// Step reports what it is doing now; percent -1 keeps the bar indeterminate.
func (t *dlTask) Step(detail string, percent int) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.d.Detail = detail
	if percent >= 0 || t.d.Total == 0 {
		t.d.Percent = percent
	}
	t.mu.Unlock()
	t.emit(false)
}

// Finish ends the row: done with err nil, stopped when the user stopped it, else failed with err's text.
func (t *dlTask) Finish(err error) {
	if t == nil {
		return
	}
	t.mu.Lock()
	if t.d.State != "active" && t.d.State != "stopping" {
		t.mu.Unlock()
		return
	}
	t.d.Ended, t.d.CanStop, t.d.Speed = time.Now().UnixMilli(), false, 0
	switch {
	case err == nil:
		t.d.State, t.d.Percent, t.d.Detail = "done", 100, ""
	case t.d.State == "stopping" || errors.Is(err, errDownloadStopped) || errors.Is(err, context.Canceled):
		t.d.State, t.d.Detail = "stopped", ""
	default:
		t.d.State, t.d.Error = "failed", dlShortErr(err.Error())
	}
	t.mu.Unlock()
	t.emit(true)
	dlTrim()
}

func (t *dlTask) snapshot() Download {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.d
}

func (t *dlTask) emit(force bool) {
	t.mu.Lock()
	if !force && time.Since(t.lastEmit) < dlEmitGap {
		t.mu.Unlock()
		return
	}
	t.lastEmit = time.Now()
	d := t.d
	t.mu.Unlock()
	if dlEmitHook != nil {
		dlEmitHook(d)
		return
	}
	theApp.termEmit("download", d)
}

func dlTrim() {
	dlReg.Lock()
	defer dlReg.Unlock()
	var done []*dlTask
	for _, t := range dlReg.rows {
		if t.snapshot().State != "active" {
			done = append(done, t)
		}
	}
	for len(done) > dlKeepDone {
		old := done[0]
		done = done[1:]
		for i, t := range dlReg.rows {
			if t == old {
				dlReg.rows = append(dlReg.rows[:i], dlReg.rows[i+1:]...)
				break
			}
		}
	}
}

func dlShortErr(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, "\n"); i >= 0 {
		s = strings.TrimSpace(s[i+1:])
	}
	if len(s) > 160 {
		s = s[:157] + "…"
	}
	return s
}

// Downloads lists what is running, then what finished, newest first.
func (a *App) Downloads() []Download {
	dlReg.Lock()
	out := make([]Download, 0, len(dlReg.rows))
	for _, t := range dlReg.rows {
		out = append(out, t.snapshot())
	}
	dlReg.Unlock()
	sort.SliceStable(out, func(i, j int) bool {
		ai, aj := out[i].State == "active", out[j].State == "active"
		if ai != aj {
			return ai
		}
		return out[i].Started > out[j].Started
	})
	return out
}

// DownloadStop stops a running download or install. False when it isn't running or can't be stopped.
func (a *App) DownloadStop(id string) bool {
	dlReg.Lock()
	var t *dlTask
	for _, r := range dlReg.rows {
		if r.snapshot().ID == id {
			t = r
		}
	}
	dlReg.Unlock()
	if t == nil {
		return false
	}
	t.mu.Lock()
	if t.d.State != "active" || t.stop == nil {
		t.mu.Unlock()
		return false
	}
	t.d.State, t.d.Detail = "stopping", "Stopping…"
	stop := t.stop
	t.mu.Unlock()
	t.emit(true)
	stop()
	return true
}

// DownloadsClear forgets the finished rows.
func (a *App) DownloadsClear() {
	dlReg.Lock()
	keep := dlReg.rows[:0]
	for _, t := range dlReg.rows {
		if s := t.snapshot().State; s == "active" || s == "stopping" {
			keep = append(keep, t)
		}
	}
	dlReg.rows = keep
	dlReg.Unlock()
}

// dlPkgLine turns a package manager's output line into a short step ("Downloading xvfb", "Setting up openbox"),
// or "" for a line that says nothing worth showing.
func dlPkgLine(l string) string {
	l = strings.TrimSpace(l)
	f := strings.Fields(l)
	pkg := func(s string) string {
		s = strings.TrimSuffix(strings.Split(s, ":")[0], "...")
		if i := strings.LastIndex(s, "_"); i > 0 && strings.HasSuffix(s, ".deb") {
			s = s[:i]
		}
		return s
	}
	switch {
	case len(f) >= 4 && strings.HasPrefix(f[0], "Get:"): // apt: Get:12 http://… noble/main amd64 xvfb amd64 2:21.1 [864 kB]
		for i := 3; i < len(f); i++ {
			if !strings.Contains(f[i], "/") && !strings.HasPrefix(f[i], "http") && f[i] != "amd64" && f[i] != "arm64" && f[i] != "all" {
				return "Downloading " + f[i]
			}
		}
	case len(f) >= 2 && (f[0] == "Unpacking" || (f[0] == "Setting" && len(f) >= 3)):
		if f[0] == "Setting" {
			return "Setting up " + pkg(f[2])
		}
		return "Unpacking " + pkg(f[1])
	case len(f) >= 2 && strings.HasPrefix(f[0], "(") && strings.Contains(f[0], "/") && (f[1] == "Installing" || f[1] == "Upgrading"): // apk: (3/52) Installing xvfb (21.1-r0)
		return "Installing " + f[2]
	case len(f) >= 3 && (f[0] == "Installing" || f[0] == "Upgrading") && f[1] == ":": // dnf: Installing : xdotool-3.2.x86_64 12/52
		return "Installing " + strings.Split(f[2], "-")[0]
	case len(f) >= 2 && strings.HasPrefix(l, "installing "): // pacman: installing xorg-server-xvfb...
		return "Installing " + pkg(f[1])
	case strings.HasPrefix(l, "Reading package lists") || strings.HasPrefix(l, "fetch "):
		return "Reading the package lists"
	}
	return ""
}
