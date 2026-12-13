//go:build linux && webkit2_41

package main

import (
	"runtime"
	"sync"
	"testing"
	"time"
)

// GTK belongs to the first thread that starts it: gtk_init on another thread later aborts the process. So the live
// WebKitGTK tests run GTK on one locked thread, shared by all of them: each test asks it for a fresh test window and
// main loop and quits them when it ends, so tests after it see no native browser (and use the Chrome-family one).
var liveGTK struct {
	once sync.Once
	req  chan chan bool
	done chan struct{}
}

// startLiveGTK opens the test window and runs GTK's main loop for this test, and waits until the native browser
// can use it; the test's cleanup quits them. false = GTK can't start here.
func startLiveGTK(t *testing.T) bool {
	t.Helper()
	liveGTK.once.Do(func() {
		liveGTK.req = make(chan chan bool)
		liveGTK.done = make(chan struct{})
		go func() {
			runtime.LockOSThread()
			for reply := range liveGTK.req {
				if !linuxWKTestStart() {
					reply <- false
					continue
				}
				reply <- true
				linuxWKTestMain()
				liveGTK.done <- struct{}{}
			}
		}()
	})
	reply := make(chan bool)
	liveGTK.req <- reply
	if !<-reply {
		return false
	}
	t.Cleanup(func() {
		hostBrowser.Stop()
		linuxWKTestStop()
		<-liveGTK.done
		linuxWKFixSignals()                // the main loop's 50 ms fix has stopped; catch handlers WebKit set while tearing down
		time.Sleep(300 * time.Millisecond) // WebKit's network process lets go of the test's folders
	})
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end) && !linuxWK.Available(); {
		time.Sleep(20 * time.Millisecond)
	}
	if !linuxWK.Available() {
		t.Fatal("linuxWK.Available() stayed false while gtk_main was running")
	}
	return true
}
