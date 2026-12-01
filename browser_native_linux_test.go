//go:build linux && webkit2_41

package main

import (
	"bytes"
	"context"
	"image/jpeg"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestNativeWebKitLinux runs the real embedded WebKitGTK 4.1 browser inside a live GTK3 window
// with zero Chrome binary on PATH, exercising navigation, tabs, Argus's browser tool, and snapshots.
func TestNativeWebKitLinux(t *testing.T) {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		t.Skip("no GUI display for live GTK/WebKitGTK test")
	}
	t.Setenv("ARGUS_HOME", t.TempDir())
	t.Setenv("ARGUS_BROWSER_BIN", "/nope/no-chrome")
	t.Setenv("PATH", "")

	ready := make(chan bool, 1)
	exited := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer close(exited)
		if !linuxWKTestStart() {
			ready <- false
			return
		}
		ready <- true
		linuxWKTestMain()
	}()
	if ok := <-ready; !ok {
		t.Skip("gtk_init_check failed in this environment")
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !linuxWK.Available() {
		time.Sleep(20 * time.Millisecond)
	}
	if !linuxWK.Available() {
		linuxWKTestStop()
		<-exited
		t.Fatal("linuxWK.Available() stayed false while gtk_main was running")
	}

	a, _, _ := deskTest(t)
	shop := webShop(t)
	t.Cleanup(func() {
		hostBrowser.Stop()
		linuxWKTestStop()
		<-exited
	})

	v := a.BrowserOpen(1000, 700, 1.25)
	if !v.OK || !v.Native || v.Name != "WebKit" {
		t.Fatalf("BrowserOpen native: %+v", v)
	}
	if !a.BrowserSetBounds(10, 40, 960, 620, true) {
		t.Fatal("BrowserSetBounds returned false")
	}

	// Argus drives the native WebKit browser via the `browser` tool (zero Chrome).
	page := browse(t, a, `{"action":"open","url":"`+shop.URL+`"}`)
	if !strings.Contains(page, `Page: "Slice Shop"`) {
		t.Fatalf("native open: %s", page)
	}
	q := refOf(t, page, `"Search"`)
	page = browse(t, a, `{"action":"type","ref":`+strconv.Itoa(q)+`,"text":"margherita","submit":true}`)
	if !strings.Contains(page, "Results for margherita") {
		t.Fatalf("native type+submit: %s", page)
	}

	// Multi-tab lifecycle.
	nv := a.BrowserNewTab(shop.URL + "/menu")
	if len(nv.Tabs) < 2 {
		t.Fatalf("native new tab: %+v", nv)
	}
	tabDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(tabDeadline) {
		page = browse(t, a, `{"action":"read"}`)
		if strings.Contains(page, "Margherita K120") {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !strings.Contains(page, "Margherita K120") {
		t.Fatalf("native read new tab: %s (tabs=%+v)", page, a.BrowserTabs())
	}
	cv := a.BrowserCloseTab(nv.Current)
	if len(cv.Tabs) != len(nv.Tabs)-1 {
		t.Fatalf("native close tab: got %d tabs, had %d", len(cv.Tabs), len(nv.Tabs))
	}

	// Native snapshot -> JPEG conversion works cleanly.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pngBytes, err := linuxWK.Screenshot(ctx)
	if err != nil {
		t.Fatalf("native Screenshot: %v", err)
	}
	jpg, err := nativePNGToJPEG(pngBytes)
	if err != nil {
		t.Fatalf("nativePNGToJPEG: %v", err)
	}
	if _, err := jpeg.Decode(bytes.NewReader(jpg)); err != nil {
		t.Fatalf("invalid JPEG from native snapshot: %v", err)
	}

	if !a.BrowserClose() {
		t.Fatal("BrowserClose returned false")
	}
}
