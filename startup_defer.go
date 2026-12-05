package main

// Work that can wait until the window has drawn (perf, Dec 2026).
//
// Wails starts the webview and runs OnStartup at the same time, so anything startup kicks off in
// the background competes with WebKit for the CPU while the page loads (on a 2-core machine the
// tool --version probes alone pushed the first paint back by about 200 ms). Background work that
// nothing on screen waits for goes through afterBoot: it runs once the page says it has drawn
// (PageReady, called at the end of boot in app.js), or after afterBootFallback if the page never
// says so (no webview in tests, a page error).

import (
	"sync"
	"time"
)

const afterBootFallback = 5 * time.Second

type bootQueue struct {
	mu    sync.Mutex
	fired bool
	jobs  []func()
}

var deferred bootQueue

// afterBoot runs f in its own goroutine once the page has drawn; straight away if it already has.
func (a *App) afterBoot(f func()) {
	deferred.mu.Lock()
	if deferred.fired {
		deferred.mu.Unlock()
		go f()
		return
	}
	deferred.jobs = append(deferred.jobs, f)
	deferred.mu.Unlock()
}

// fireAfterBoot starts the queued work, once.
func (a *App) fireAfterBoot() {
	deferred.mu.Lock()
	if deferred.fired {
		deferred.mu.Unlock()
		return
	}
	deferred.fired = true
	jobs := deferred.jobs
	deferred.jobs = nil
	deferred.mu.Unlock()
	traceMark("after_boot")
	for _, f := range jobs {
		go f()
	}
}

// armAfterBoot starts the fallback timer; startup calls it.
func (a *App) armAfterBoot() {
	time.AfterFunc(afterBootFallback, a.fireAfterBoot)
}

// PageReady is called by the page when its first screen has drawn (end of boot in app.js).
func (a *App) PageReady() { a.fireAfterBoot() }
