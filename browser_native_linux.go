//go:build linux && webkit2_41

package main

// Native Linux built-in browser powered by WebKitGTK 4.1 (libwebkit2gtk-4.1), which Argus Desktop
// already links for its Wails UI. Embeds real native WebKitWebView tabs inside a GtkOverlay over
// the .ab-stage viewport — zero Chrome process, zero screencast compression, native 60fps HiDPI.

/*
#cgo pkg-config: gtk+-3.0 webkit2gtk-4.1
#include <stdlib.h>
#include "browser_native_linux.h"
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

type wkTab struct {
	id      int
	idStr   string
	wv      unsafe.Pointer
	url     string
	title   string
	favicon string
	loading bool
	profile string // browser profile key ("" = default; browser_profiles.go)
	opener  string // the tab whose page opened this one (a pop-up), "" for a tab Argus or the user opened
}

type wkEvalRes struct {
	raw string
	err error
}

type wkSnapRes struct {
	png []byte
	err error
}

type linuxWebKitBrowser struct {
	mu       sync.Mutex
	vw, vh   int // the app page's CSS viewport (SetViewport)
	inited   bool
	tabs     []*wkTab
	current  int
	nextTab  int
	onChange func()

	taskMu   sync.Mutex
	nextTask uintptr
	tasks    map[uintptr]func()

	notice   string // the last thing worth telling the user (a page crashed), with noticeID bumped each time
	noticeID int

	reqMu   sync.Mutex
	nextReq uintptr
	evalCh  map[uintptr]chan wkEvalRes
	snapCh  map[uintptr]chan wkSnapRes

	revived map[string]bool // pages already reloaded once for staying blank (reviveBlank), by URL

	ctxs map[string]unsafe.Pointer // WebKitWebContext of each profile other than the default, by key (GTK thread)
}

var linuxWK = &linuxWebKitBrowser{
	tasks:  map[uintptr]func(){},
	evalCh: map[uintptr]chan wkEvalRes{},
	snapCh: map[uintptr]chan wkSnapRes{},
}

func init() {
	platformNativeBrowser = linuxWK
	// 0.33.1: a safe-graphics mark from before Argus checked for an audio sink, on a computer that
	// has none, was the audio abort (see browser_gst_linux.go), not the GPU: drop it so acceleration
	// comes back. Marks written from now on say which it was.
	if wkNoAudioSink() {
		if b, err := os.ReadFile(wkSafeFile()); err == nil && !strings.Contains(string(b), "audio-sink=") {
			_ = os.Remove(wkSafeFile())
		}
	}
	// No audio sink but WebKit's audio mixer can stand in: play video without sound instead of turning
	// media off (wkMutedVideoPlan). The env var must be set before WebKit's web processes start.
	if wkNoAudioSink() {
		mark, _ := os.ReadFile(wkSafeFile())
		if wkMutedVideoPlan(wkMediaScan(), os.Getenv("ARGUS_WK_MUTED_VIDEO"), string(mark)) {
			wkMutedVideo = true
			if os.Getenv("WEBKIT_GST_ENABLE_AUDIO_MIXER") == "" {
				_ = os.Setenv("WEBKIT_GST_ENABLE_AUDIO_MIXER", "1")
			}
		}
	}
	// An earlier run's page crashed WebKit's web process: start with WebKit's DMA-BUF renderer off too
	// (the usual cause on some GPU drivers / Wayland setups). Read before GTK and WebKit start; an
	// explicit setting by the user wins.
	if wkSafeGraphics() && os.Getenv("WEBKIT_DISABLE_DMABUF_RENDERER") == "" {
		_ = os.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "1")
	}
}

// wkSafeFile marks that a page crashed the built-in browser's web process on this computer.
func wkSafeFile() string { return filepath.Join(config.Dir(), "browser-webkit", "safe-graphics") }

func wkSafeGraphics() bool { _, err := os.Stat(wkSafeFile()); return err == nil }

// wkSafeMark is the "dmabuf=" line a crash mark carries: whether WebKit's DMA-BUF renderer was still on when the
// page crashed.
func wkSafeMark() string {
	if os.Getenv("WEBKIT_DISABLE_DMABUF_RENDERER") != "" {
		return "dmabuf=off\n"
	}
	return "dmabuf=on\n"
}

// wkSoftwareOnly says whether later starts draw pages without the GPU (hardware acceleration NEVER). A crash with
// the DMA-BUF renderer still on (or a mark from before marks said) only turns that renderer off, which is what
// fixes the usual crash (Dec 2026: Intel UHD 620, opening a <select> crashed the web process; with the renderer off
// it no longer did, but software drawing made every page slow). Only a crash with the renderer already off turns
// acceleration off on later starts too.
func wkSoftwareOnly(mark string) bool { return strings.Contains(mark, "dmabuf=off") }

// wkCrashNotice is what the Browser view says after the web process died (reason: 0 crash, 1 memory).
func wkCrashNotice(reason int, retried bool) string {
	switch {
	case !retried:
		return "This page keeps crashing the built-in browser. Open it in your own browser with the button beside the address."
	case reason == 1:
		return "The page used too much memory and was reloaded."
	default:
		return "The page crashed, so I reloaded it with graphics acceleration off for this tab."
	}
}

// wkHostCrashNotice is what the Browser view says after the app's own page died and was reloaded (Dec 2026: many
// agent tabs at once on Linux left the window black around the browser tab). 15 Dec 2026: the plain crash
// says it in the owner's words, shown once the reloaded Browser view is up (its first view carries the notice).
func wkHostCrashNotice(reason int, retried bool) string {
	switch {
	case !retried:
		return "Argus's window keeps crashing with this many browser tabs open. Close a few tabs and restart Argus."
	case reason == 1:
		return "Argus's window ran out of memory with many browser tabs open, so I reloaded it."
	default:
		return "I reloaded Argus."
	}
}

// wkMutedVideo: no audio sink, and video plays without sound through WebKit's audio mixer (set in init).
var wkMutedVideo bool

var (
	wkHintOnce sync.Once
	wkHintMsg  string
	wkHintCmd  string
)

// MediaHint is the banner the Browser view keeps while GStreamer lacks what web video needs (the audio
// sink, the good/bad demuxers and parsers, or libav's decoders), with the install command for this distro.
func (b *linuxWebKitBrowser) MediaHint() (string, string) {
	wkHintOnce.Do(func() {
		rel, _ := os.ReadFile("/etc/os-release")
		wkHintMsg, wkHintCmd = wkMediaHint(string(rel), wkMediaScan(), wkMutedVideo)
	})
	return wkHintMsg, wkHintCmd
}

// Notice is the last crash message and its number, for the Browser view to show once.
func (b *linuxWebKitBrowser) Notice() (string, int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.notice, b.noticeID
}

// argusWKVoiceKey: a key the Browser view's voice input answers to, pressed while a page has the keyboard
// (browser_native_linux.c, argus_wk_on_key). kind: 1 down, 0 up, 2 Escape.
//
//export argusWKVoiceKey
func argusWKVoiceKey(kind C.int) {
	browserVoiceKey(nativeVoiceKind(int(kind)))
}

//export argusWKHostCrashed
func argusWKHostCrashed(reason, retried C.int) {
	// The app's own page died and is being reloaded (browser_native_linux.c, argus_wk_on_host_terminated). Next start
	// runs in safe graphics too, as after a tab's crash.
	_ = os.MkdirAll(filepath.Dir(wkSafeFile()), 0o700)
	_ = os.WriteFile(wkSafeFile(), []byte(time.Now().Format(time.RFC3339)+"\napp-page=crashed\n"+wkSafeMark()), 0o600)
	b := linuxWK
	b.mu.Lock()
	b.notice = wkHostCrashNotice(int(reason), retried != 0)
	b.noticeID++
	cb := b.onChange
	b.mu.Unlock()
	log.Printf("browser: the app's page process ended (reason %d), reloading=%v", int(reason), retried != 0)
	browserBoundsReset() // the reloaded page counts its bounds from scratch; its first show must land (browser_app.go)
	if cb != nil {
		go cb()
	}
}

//export argusWKCrashed
func argusWKCrashed(tabID, reason, retried C.int) {
	_ = os.MkdirAll(filepath.Dir(wkSafeFile()), 0o700)
	sink := "ok"
	if wkNoAudioSink() {
		sink = "missing (media off)"
		if wkMutedVideo {
			sink = "missing (muted-video)" // next start falls back to media off (wkMutedVideoPlan)
		}
	}
	_ = os.WriteFile(wkSafeFile(), []byte(time.Now().Format(time.RFC3339)+"\naudio-sink="+sink+"\n"+wkSafeMark()), 0o600)
	b := linuxWK
	b.mu.Lock()
	b.notice = wkCrashNotice(int(reason), retried != 0)
	b.noticeID++
	for _, t := range b.tabs {
		if t.id == int(tabID) {
			t.loading = retried != 0
		}
	}
	cb := b.onChange
	b.mu.Unlock()
	if cb != nil {
		go cb()
	}
}

func (b *linuxWebKitBrowser) Name() string { return "WebKit" }

func (b *linuxWebKitBrowser) Available() bool {
	return C.argus_wk_gtk_running() != 0
}

func (b *linuxWebKitBrowser) onMain(ctx context.Context, fn func()) error {
	if C.argus_wk_gtk_running() == 0 {
		return errors.New("GTK main loop not running")
	}
	done := make(chan struct{})
	b.taskMu.Lock()
	b.nextTask++
	id := b.nextTask
	b.tasks[id] = func() {
		defer close(done)
		fn()
	}
	b.taskMu.Unlock()

	C.argus_wk_post(C.uintptr_t(id))
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

//export argusWKRunTask
func argusWKRunTask(id C.uintptr_t) {
	linuxWK.taskMu.Lock()
	fn := linuxWK.tasks[uintptr(id)]
	delete(linuxWK.tasks, uintptr(id))
	linuxWK.taskMu.Unlock()
	if fn != nil {
		fn()
	}
}

//export argusWKRegisterPopupTab
func argusWKRegisterPopupTab(wv, parent unsafe.Pointer) C.int {
	b := linuxWK
	b.mu.Lock()
	b.nextTab++
	id := b.nextTab
	t := &wkTab{id: id, idStr: strconv.Itoa(id), wv: wv, url: "about:blank"}
	for _, p := range b.tabs {
		if p.wv == parent {
			t.profile = p.profile // a popup shares its opener's context, so its profile
			t.opener = p.idStr
		}
	}
	b.tabs = append(b.tabs, t)
	if cur := b.activeTabLocked(); cur == nil || cur.wv == parent {
		b.current = id // a popup from the tab in front comes to the front; one from a browser task's tab stays behind
	}
	cb := b.onChange
	b.mu.Unlock()
	if cb != nil {
		go cb()
	}
	return C.int(id)
}

//export argusWKTabChanged
func argusWKTabChanged(tabID C.int, uri, title *C.char, loading, finished C.int) {
	b := linuxWK
	u := C.GoString(uri)
	tl := C.GoString(title)
	ld := loading != 0
	b.mu.Lock()
	var target *wkTab
	for _, t := range b.tabs {
		if t.id == int(tabID) {
			t.url, t.title, t.loading = u, tl, ld
			if u == "" || u == "about:blank" {
				t.favicon = ""
			}
			target = t
			break
		}
	}
	cb := b.onChange
	b.mu.Unlock()
	if finished != 0 && target != nil && strings.HasPrefix(u, "http") {
		go b.fetchFavicon(int(tabID))
		go b.reviveBlank(int(tabID), u)
	}
	if cb != nil {
		go cb()
	}
}

// blankProbe is "1" when a page shows something: a body with height and some text, a picture, a video or a canvas.
const blankProbe = `(() => { const b = document.body; if (!b) return "0"; const r = b.getBoundingClientRect();
  const t = (b.innerText || "").trim().length, m = document.querySelectorAll("img, video, canvas, svg").length;
  return r.height > 0 && (t > 0 || m > 0) ? "1" : "0"; })()`

// reviveBlank reloads a page once when it still shows nothing a few seconds after it finished loading (Dec 2026).
// YouTube, opened first in a fresh browser session, could stay white until a reload by hand; a second load of the
// same page drew. One reload per page per session, so a page that is meant to be empty isn't reloaded in a loop.
func (b *linuxWebKitBrowser) reviveBlank(tabID int, u string) {
	if blankWait <= 0 {
		return
	}
	time.Sleep(blankWait)
	b.mu.Lock()
	if b.revived == nil {
		b.revived = map[string]bool{}
	}
	if b.revived[u] {
		b.mu.Unlock()
		return
	}
	same := false
	for _, t := range b.tabs {
		if t.id == tabID {
			same = t.url == u && !t.loading
			break
		}
	}
	b.mu.Unlock()
	if !same {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if got, err := b.evalOnTab(ctx, tabID, blankProbe); err != nil || strings.Trim(got, `" `) != "0" {
		return
	}
	b.mu.Lock()
	b.revived[u] = true
	b.mu.Unlock()
	_, _ = b.evalOnTab(ctx, tabID, "(location.reload(), 1)")
}

// blankWait is how long a finished page may show nothing before reviveBlank reloads it.
var blankWait = 4 * time.Second

//export argusWKEvalDone
func argusWKEvalDone(reqID C.uintptr_t, result, errMsg *C.char) {
	linuxWK.reqMu.Lock()
	ch := linuxWK.evalCh[uintptr(reqID)]
	delete(linuxWK.evalCh, uintptr(reqID))
	linuxWK.reqMu.Unlock()
	if ch == nil {
		return
	}
	if errMsg != nil {
		ch <- wkEvalRes{err: errors.New(C.GoString(errMsg))}
		return
	}
	ch <- wkEvalRes{raw: C.GoString(result)}
}

//export argusWKSnapDone
func argusWKSnapDone(reqID C.uintptr_t, data *C.uchar, length C.int, errMsg *C.char) {
	linuxWK.reqMu.Lock()
	ch := linuxWK.snapCh[uintptr(reqID)]
	delete(linuxWK.snapCh, uintptr(reqID))
	linuxWK.reqMu.Unlock()
	if ch == nil {
		return
	}
	if errMsg != nil {
		ch <- wkSnapRes{err: errors.New(C.GoString(errMsg))}
		return
	}
	if data == nil || length <= 0 {
		ch <- wkSnapRes{err: errors.New("empty snapshot")}
		return
	}
	cp := C.GoBytes(unsafe.Pointer(data), length)
	ch <- wkSnapRes{png: cp}
}

func (b *linuxWebKitBrowser) fetchFavicon(tabID int) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	raw, err := b.evalOnTab(ctx, tabID, `(() => { const l = document.querySelector('link[rel*="icon"]'); return (l && l.href) || (location.protocol.startsWith('http') ? location.origin + '/favicon.ico' : ''); })()`)
	if err != nil {
		return
	}
	var icon string
	if json.Unmarshal([]byte(raw), &icon) != nil {
		return
	}
	icon = tabFavicon(icon)
	b.mu.Lock()
	changed := false
	for _, t := range b.tabs {
		if t.id == tabID && t.favicon != icon {
			t.favicon = icon
			changed = true
			break
		}
	}
	cb := b.onChange
	b.mu.Unlock()
	if changed && cb != nil {
		cb()
	}
}

func (b *linuxWebKitBrowser) Ensure(onChange func()) error {
	b.mu.Lock()
	if onChange != nil {
		b.onChange = onChange
	}
	already := b.inited && len(b.tabs) > 0
	b.mu.Unlock()
	if already {
		return nil
	}

	sweepEphemeralProfiles() // what a crash left of throwaway profiles, before the first tab (browser_profiles.go)
	root := filepath.Join(config.Dir(), "browser-webkit")
	dataDir := filepath.Join(root, "data")
	cacheDir := filepath.Join(root, "cache")
	cookiesPath := filepath.Join(root, "cookies.sqlite")
	_ = os.MkdirAll(dataDir, 0o700)
	_ = os.MkdirAll(cacheDir, 0o700)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var initErr error
	err := b.onMain(ctx, func() {
		cData := C.CString(dataDir)
		cCache := C.CString(cacheDir)
		cCookies := C.CString(cookiesPath)
		defer C.free(unsafe.Pointer(cData))
		defer C.free(unsafe.Pointer(cCache))
		defer C.free(unsafe.Pointer(cCookies))

		linuxSchemeLight()
		if C.argus_wk_init_host(cData, cCache, cCookies) == 0 {
			initErr = errors.New("could not attach native WebKit view to window")
			return
		}
		if mark, err := os.ReadFile(wkSafeFile()); err == nil && wkSoftwareOnly(string(mark)) {
			C.argus_wk_set_safe(1)
		}
		ua := browserUAOverride()
		if ua == "" {
			ua = webkitSafariUA(runtime.GOOS, runtime.GOARCH, "")
		}
		cUA := C.CString(ua)
		C.argus_wk_set_user_agent(cUA) // before the first tab; popups are configured the same way
		C.free(unsafe.Pointer(cUA))
		if wkNoAudioSink() && !wkMutedVideo {
			C.argus_wk_set_no_media(1) // before the first tab, so no page can hit WebKit's audio abort
		}
		b.mu.Lock()
		b.inited = true
		needTab := len(b.tabs) == 0
		var tabID int
		if needTab {
			b.nextTab++
			tabID = b.nextTab
		}
		b.mu.Unlock()

		if needTab {
			cBlank := C.CString("about:blank")
			wv := C.argus_wk_new_tab(C.int(tabID), cBlank)
			C.free(unsafe.Pointer(cBlank))
			if wv == nil {
				initErr = errors.New("could not create native WebKit tab")
				return
			}
			b.mu.Lock()
			b.tabs = append(b.tabs, &wkTab{id: tabID, idStr: strconv.Itoa(tabID), wv: wv, url: "about:blank"})
			b.current = tabID
			b.mu.Unlock()
		}
	})
	if err != nil {
		return err
	}
	return initErr
}

// SetViewport records the app page's CSS size, which SetBounds uses to map CSS pixels to GTK pixels.
func (b *linuxWebKitBrowser) SetViewport(vw, vh int) {
	b.mu.Lock()
	b.vw, b.vh = vw, vh
	b.mu.Unlock()
}

func (b *linuxWebKitBrowser) SetBounds(x, y, w, h int, visible bool) error {
	b.mu.Lock()
	vw, vh := b.vw, b.vh
	b.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	vis := C.int(0)
	if visible {
		vis = 1
	}
	return b.onMain(ctx, func() {
		C.argus_wk_set_bounds(C.int(x), C.int(y), C.int(w), C.int(h), C.int(vw), C.int(vh), vis)
	})
}

func (b *linuxWebKitBrowser) SetInteractive(on bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()
	v := C.int(0)
	if on {
		v = 1
	}
	_ = b.onMain(ctx, func() {
		C.argus_wk_set_sensitive(v)
	})
}

func (b *linuxWebKitBrowser) Tabs() ([]BrowserTab, string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]BrowserTab, 0, len(b.tabs))
	curStr := ""
	loading := false
	for _, t := range b.tabs {
		out = append(out, BrowserTab{ID: t.idStr, URL: t.url, Title: t.title, Favicon: t.favicon, Profile: t.profile})
		if t.id == b.current {
			curStr = t.idStr
			loading = t.loading
		}
	}
	return out, curStr, loading
}

func (b *linuxWebKitBrowser) activeTabLocked() *wkTab {
	for _, t := range b.tabs {
		if t.id == b.current {
			return t
		}
	}
	if len(b.tabs) > 0 {
		b.current = b.tabs[0].id
		return b.tabs[0]
	}
	return nil
}

func (b *linuxWebKitBrowser) NewTab(rawURL string) (string, error) { return b.newTabAt(rawURL, true) }

// NewTabBehind opens a tab without bringing it to the front: a browser task's own tab (browser_tasktabs.go).
func (b *linuxWebKitBrowser) NewTabBehind(rawURL string) (string, error) {
	return b.newTabAt(rawURL, false)
}

func (b *linuxWebKitBrowser) newTabAt(rawURL string, front bool) (string, error) {
	return b.NewTabIn(rawURL, profMain, front)
}

// wkProfilePaths are the data folder, cache folder and cookie database of a named profile.
func wkProfilePaths(key string) (data, cache, cookies string, err error) {
	dir, err := profileDir("webkit", key)
	if err != nil {
		return "", "", "", err
	}
	return filepath.Join(dir, "data"), filepath.Join(dir, "cache"), filepath.Join(dir, "cookies.sqlite"), nil
}

// profileCtxOnMain is profile key's WebKitWebContext, made the first time (GTK thread). nil for the default profile.
func (b *linuxWebKitBrowser) profileCtxOnMain(key string) (unsafe.Pointer, error) {
	if key == profMain {
		return nil, nil
	}
	b.mu.Lock()
	c := b.ctxs[key]
	b.mu.Unlock()
	if c != nil {
		return c, nil
	}
	if isEphemeralKey(key) {
		c = C.argus_wk_profile_ctx(nil, nil, nil, 1)
	} else {
		data, cache, cookies, err := wkProfilePaths(key)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(data, 0o700); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(cache, 0o700); err != nil {
			return nil, err
		}
		cd, cc, ck := C.CString(data), C.CString(cache), C.CString(cookies)
		c = C.argus_wk_profile_ctx(cd, cc, ck, 0)
		C.free(unsafe.Pointer(cd))
		C.free(unsafe.Pointer(cc))
		C.free(unsafe.Pointer(ck))
	}
	if c == nil {
		return nil, errors.New("could not make a browser profile")
	}
	b.mu.Lock()
	if b.ctxs == nil {
		b.ctxs = map[string]unsafe.Pointer{}
	}
	b.ctxs[key] = c
	b.mu.Unlock()
	return c, nil
}

// TabProfile is the profile of tab idStr, and whether it is open.
func (b *linuxWebKitBrowser) TabProfile(idStr string) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if t := b.tabLocked(idStr); t != nil && idStr != "" {
		return t.profile, true
	}
	return "", false
}

// NewTabIn opens a tab in profile key (browser_profiles.go); front=false leaves the tab in front where it is.
func (b *linuxWebKitBrowser) NewTabIn(rawURL, key string, front bool) (string, error) {
	if key != profMain && !isEphemeralKey(key) {
		if _, err := validProfileName(key); err != nil {
			return "", err
		}
	}
	if err := b.Ensure(nil); err != nil {
		return "", err
	}
	u := strings.TrimSpace(rawURL)
	if u == "" {
		u = "about:blank"
	}
	b.mu.Lock()
	b.nextTab++
	id := b.nextTab
	b.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var wv unsafe.Pointer
	var profErr error
	if err := b.onMain(ctx, func() {
		pc, err := b.profileCtxOnMain(key)
		if err != nil {
			profErr = err
			return
		}
		cu := C.CString(u)
		defer C.free(unsafe.Pointer(cu))
		f := C.int(0)
		if front {
			f = 1
		}
		wv = C.argus_wk_new_tab_in(pc, C.int(id), cu, f)
	}); err != nil {
		return "", err
	}
	if profErr != nil {
		return "", profErr
	}
	if wv == nil {
		return "", errors.New("could not open new tab")
	}
	idStr := strconv.Itoa(id)
	b.mu.Lock()
	b.tabs = append(b.tabs, &wkTab{id: id, idStr: idStr, wv: wv, url: u, loading: u != "about:blank", profile: key})
	if front || len(b.tabs) == 1 {
		b.current = id
	}
	cb := b.onChange
	b.mu.Unlock()
	if cb != nil {
		go cb()
	}
	return idStr, nil
}

func (b *linuxWebKitBrowser) SwitchTab(idStr string) error {
	b.mu.Lock()
	var target *wkTab
	for _, t := range b.tabs {
		if t.idStr == idStr {
			target = t
			b.current = t.id
			break
		}
	}
	cb := b.onChange
	b.mu.Unlock()
	if target == nil {
		return errors.New("tab not found")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := b.onMain(ctx, func() {
		C.argus_wk_switch_tab(target.wv)
	})
	if cb != nil {
		go cb()
	}
	return err
}

func (b *linuxWebKitBrowser) CloseTab(idStr string) error {
	b.mu.Lock()
	idx := -1
	for i, t := range b.tabs {
		if t.idStr == idStr {
			idx = i
			break
		}
	}
	if idx < 0 {
		b.mu.Unlock()
		return nil
	}
	victim := b.tabs[idx]
	b.tabs = append(b.tabs[:idx], b.tabs[idx+1:]...)
	var next *wkTab
	if len(b.tabs) > 0 {
		if b.current == victim.id {
			pick := idx
			if pick >= len(b.tabs) {
				pick = len(b.tabs) - 1
			}
			next = b.tabs[pick]
			b.current = next.id
		} else {
			next = b.activeTabLocked()
		}
	}
	var freeCtx unsafe.Pointer // a throwaway profile whose last tab this was: its in-memory store goes with it
	if isEphemeralKey(victim.profile) && !b.profileUsedLocked(victim.profile) {
		freeCtx = b.ctxs[victim.profile]
		delete(b.ctxs, victim.profile)
	}
	b.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = b.onMain(ctx, func() {
		C.argus_wk_destroy_tab(victim.wv)
		if next != nil {
			C.argus_wk_switch_tab(next.wv)
		}
		if freeCtx != nil {
			C.argus_wk_free_ctx(freeCtx)
		}
	})
	if isEphemeralKey(victim.profile) && freeCtx != nil {
		profileGone(victim.profile)
	}
	if next == nil {
		_, _ = b.NewTab("about:blank")
	} else {
		b.mu.Lock()
		cb := b.onChange
		b.mu.Unlock()
		if cb != nil {
			go cb()
		}
	}
	return nil
}

// ForgetProfile lets go of named profile key's WebKitWebContext (browser_profiles_forget.go), so its network session
// closes its cookie database and storage before the profile's folder is deleted. The caller checked that no tab is
// in it; a tab that opened since keeps the context and the call says so.
func (b *linuxWebKitBrowser) ForgetProfile(key string) error {
	if key == profMain || isEphemeralKey(key) {
		return nil
	}
	b.mu.Lock()
	if b.profileUsedLocked(key) {
		b.mu.Unlock()
		return fmt.Errorf("a tab opened in profile %s meanwhile", key)
	}
	c := b.ctxs[key]
	delete(b.ctxs, key)
	b.mu.Unlock()
	if c == nil || C.argus_wk_gtk_running() == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return b.onMain(ctx, func() { C.argus_wk_free_ctx(c) })
}

// profileUsedLocked says whether an open tab is in profile key.
func (b *linuxWebKitBrowser) profileUsedLocked(key string) bool {
	for _, t := range b.tabs {
		if t.profile == key {
			return true
		}
	}
	return false
}

func (b *linuxWebKitBrowser) Navigate(rawURL string) error { return b.NavigateTab("", rawURL) }

// tabLocked is the tab idStr names, or the one in front for "".
func (b *linuxWebKitBrowser) tabLocked(idStr string) *wkTab {
	if idStr == "" {
		return b.activeTabLocked()
	}
	for _, t := range b.tabs {
		if t.idStr == idStr {
			return t
		}
	}
	return nil
}

// TabOpener is the tab whose page opened tab idStr ("" = none), and whether idStr is open (browser_tabguard.go).
func (b *linuxWebKitBrowser) TabOpener(idStr string) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if t := b.tabLocked(idStr); t != nil && idStr != "" {
		return t.opener, true
	}
	return "", false
}

// TabLoading says whether tab idStr is loading, and whether it is open at all.
func (b *linuxWebKitBrowser) TabLoading(idStr string) (bool, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if idStr == "" {
		return false, false
	}
	if t := b.tabLocked(idStr); t != nil {
		return t.loading, true
	}
	return false, false
}

// NavigateTab loads rawURL in tab idStr ("" = the tab in front) without bringing it to the front.
func (b *linuxWebKitBrowser) NavigateTab(idStr, rawURL string) error {
	if err := b.Ensure(nil); err != nil {
		return err
	}
	b.mu.Lock()
	t := b.tabLocked(idStr)
	if t != nil {
		t.url = rawURL
		t.loading = rawURL != "about:blank"
	}
	cb := b.onChange
	b.mu.Unlock()
	if t == nil {
		return errors.New("tab not found")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := b.onMain(ctx, func() {
		cu := C.CString(rawURL)
		defer C.free(unsafe.Pointer(cu))
		C.argus_wk_navigate(t.wv, cu)
	})
	if cb != nil {
		go cb()
	}
	return err
}

func (b *linuxWebKitBrowser) Nav(action string) error { return b.NavTab("", action) }

// NavTab goes back, forward, reloads or stops in tab idStr ("" = the tab in front).
func (b *linuxWebKitBrowser) NavTab(idStr, action string) error {
	op := 0
	switch action {
	case "back":
		op = 1
	case "forward":
		op = 2
	case "reload":
		op = 3
	case "stop":
		op = 4
	default:
		return fmt.Errorf("unknown nav action %q", action)
	}
	b.mu.Lock()
	t := b.tabLocked(idStr)
	b.mu.Unlock()
	if t == nil {
		return errors.New("tab not found")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return b.onMain(ctx, func() {
		C.argus_wk_nav(t.wv, C.int(op))
	})
}

func (b *linuxWebKitBrowser) evalOnTab(ctx context.Context, tabID int, expr string) (string, error) {
	b.mu.Lock()
	var wv unsafe.Pointer
	if tabID == 0 {
		if t := b.activeTabLocked(); t != nil {
			wv = t.wv
		}
	} else {
		for _, t := range b.tabs {
			if t.id == tabID {
				wv = t.wv
				break
			}
		}
	}
	b.mu.Unlock()
	if wv == nil {
		return "", errors.New("no active tab")
	}
	wrapped := `(() => { try { const __v = (` + expr + `); return JSON.stringify({ok:true, v: __v === undefined ? null : __v}); } catch (e) { return JSON.stringify({ok:false, e: String(e && e.message || e)}); } })()`

	ch := make(chan wkEvalRes, 1)
	b.reqMu.Lock()
	b.nextReq++
	reqID := b.nextReq
	b.evalCh[reqID] = ch
	b.reqMu.Unlock()

	if err := b.onMain(ctx, func() {
		cs := C.CString(wrapped)
		defer C.free(unsafe.Pointer(cs))
		C.argus_wk_eval(wv, cs, C.uintptr_t(reqID))
	}); err != nil {
		b.reqMu.Lock()
		delete(b.evalCh, reqID)
		b.reqMu.Unlock()
		return "", err
	}

	select {
	case res := <-ch:
		if res.err != nil {
			return "", res.err
		}
		var env struct {
			OK bool            `json:"ok"`
			V  json.RawMessage `json:"v"`
			E  string          `json:"e"`
		}
		if err := json.Unmarshal([]byte(res.raw), &env); err != nil {
			return res.raw, nil
		}
		if !env.OK {
			return "", errors.New(firstNonEmpty(env.E, "script error"))
		}
		return string(env.V), nil
	case <-ctx.Done():
		b.reqMu.Lock()
		delete(b.evalCh, reqID)
		b.reqMu.Unlock()
		return "", ctx.Err()
	}
}

func (b *linuxWebKitBrowser) EvalJS(ctx context.Context, expr string) (string, error) {
	return b.evalOnTab(ctx, 0, expr)
}

// EvalJSTab runs expr in tab idStr ("" = the tab in front), in front or not.
func (b *linuxWebKitBrowser) EvalJSTab(ctx context.Context, idStr, expr string) (string, error) {
	if idStr == "" {
		return b.evalOnTab(ctx, 0, expr)
	}
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		return "", errors.New("tab not found")
	}
	b.mu.Lock()
	open := b.tabLocked(idStr) != nil
	b.mu.Unlock()
	if !open {
		return "", errors.New("tab not found")
	}
	return b.evalOnTab(ctx, id, expr)
}

func (b *linuxWebKitBrowser) Screenshot(ctx context.Context) ([]byte, error) {
	return b.ScreenshotTab(ctx, "")
}

// ScreenshotTab is a picture of tab idStr ("" = the tab in front). WebKit draws a tab behind the one in front
// only when it is shown, so its picture can fail; the error says so.
func (b *linuxWebKitBrowser) ScreenshotTab(ctx context.Context, idStr string) ([]byte, error) {
	b.mu.Lock()
	t := b.tabLocked(idStr)
	front := t != nil && t.id == b.current
	b.mu.Unlock()
	if t == nil {
		return nil, errors.New("no active tab")
	}
	png, err := b.snapshot(ctx, t)
	if err != nil && !front {
		return nil, errors.New("this tab is behind the one in front and WebKit didn't draw it (" + err.Error() + "); browser_read reads it as text")
	}
	return png, err
}

func (b *linuxWebKitBrowser) snapshot(ctx context.Context, t *wkTab) ([]byte, error) {
	ch := make(chan wkSnapRes, 1)
	b.reqMu.Lock()
	b.nextReq++
	reqID := b.nextReq
	b.snapCh[reqID] = ch
	b.reqMu.Unlock()

	if err := b.onMain(ctx, func() {
		C.argus_wk_snapshot(t.wv, C.uintptr_t(reqID))
	}); err != nil {
		b.reqMu.Lock()
		delete(b.snapCh, reqID)
		b.reqMu.Unlock()
		return nil, err
	}

	select {
	case res := <-ch:
		if res.err != nil {
			return nil, res.err
		}
		return res.png, nil
	case <-ctx.Done():
		b.reqMu.Lock()
		delete(b.snapCh, reqID)
		b.reqMu.Unlock()
		return nil, ctx.Err()
	}
}

func (b *linuxWebKitBrowser) Stop() {
	b.mu.Lock()
	inited := b.inited
	b.tabs = nil
	b.current = 0
	b.inited = false
	ctxs := b.ctxs
	b.ctxs = nil
	b.mu.Unlock()
	for k := range ctxs {
		profileGone(k) // throwaway profiles end with the browser; named ones keep their folders
	}
	if !inited || C.argus_wk_gtk_running() == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()
	_ = b.onMain(ctx, func() {
		C.argus_wk_stop()
		for _, c := range ctxs {
			C.argus_wk_free_ctx(c)
		}
	})
}

func linuxWKTestStart() bool { return C.argus_wk_test_gtk_start() != 0 }
func linuxWKTestMain()       { C.argus_wk_test_gtk_main() }
func linuxWKTestStop()       { C.argus_wk_test_gtk_stop() }
func linuxWKFixSignals()     { C.argus_wk_fix_signals() }

// linuxWKTestHostCrash and linuxWKTestHostBack act out the app's page dying and its reload committing, on the GTK
// thread; linuxWKTestStackShown says whether the native tab stack is on screen.
func linuxWKTestHostCrash() { linuxWKTestOnMain(func() { C.argus_wk_test_host_crash() }) }
func linuxWKTestHostBack()  { linuxWKTestOnMain(func() { C.argus_wk_test_host_back() }) }
func linuxWKTestStackShown() (shown bool) {
	linuxWKTestOnMain(func() { shown = C.argus_wk_test_stack_shown() != 0 })
	return
}

func linuxWKTestOnMain(f func()) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = linuxWK.onMain(ctx, f)
}

// linuxWKTestBounds reads where the native view was placed (GTK pixels) and the host page's size, on the GTK thread.
func linuxWKTestBounds() (x, y, w, h, hw, hh int) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = linuxWK.onMain(ctx, func() {
		var cx, cy, cw, ch, chw, chh C.int
		C.argus_wk_test_bounds(&cx, &cy, &cw, &ch, &chw, &chh)
		x, y, w, h, hw, hh = int(cx), int(cy), int(cw), int(ch), int(chw), int(chh)
	})
	return
}

// hostTune (Dec 2026) turns on smooth scrolling in the app window's own webview (Wails leaves WebKit's default) and
// notes, once per run, what the window renders with: the WebKitGTK version and whether WebKit's DMA-BUF renderer is
// off. A crash in the built-in browser turns it off for the whole process (safe-graphics), which also makes the chat
// scroll by software. Called from OnDomReady.
func hostTune(ctx context.Context) {
	go func() {
		var smooth, major, minor C.int
		found := C.int(0)
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if err := linuxWK.onMain(cctx, func() {
			found = C.argus_host_tune(&smooth, &major, &minor)
			linuxSchemeLight()
		}); err != nil {
			fmt.Fprintf(os.Stderr, "argus: render: %v\n", err)
			return
		}
		info := fmt.Sprintf("webkitgtk=%d.%d smooth_scrolling_was=%d found=%d dmabuf_off=%t safe_graphics=%t",
			int(major), int(minor), int(smooth), int(found), os.Getenv("WEBKIT_DISABLE_DMABUF_RENDERER") != "", wkSafeGraphics())
		hostRender.Store(info)
		fmt.Fprintf(os.Stderr, "argus: render: %s\n", info)
	}()
}

// WebKitGTK works in a tab behind the one in front: each browser task has its own (browser_tasktabs.go).
var _ tabAddresser = (*linuxWebKitBrowser)(nil)

// A page asked for the camera, microphone, location or notifications (browser_native_linux.c,
// argus_wk_on_permission). browser_permissions.go decides or waits on the user; the answer goes back on
// the GTK thread.
//
//export argusWKPermission
func argusWKPermission(tabID C.int, reqID C.uintptr_t, uri *C.char, mic, cam, geo, notify C.int) {
	id := uintptr(reqID)
	kinds := permKinds(mic != 0, cam != 0, geo != 0, notify != 0)
	browserPerms.request(strconv.Itoa(int(tabID)), C.GoString(uri), kinds, func(allow bool) {
		a := C.int(0)
		if allow {
			a = 1
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = linuxWK.onMain(ctx, func() { C.argus_wk_permission_answer(C.uintptr_t(id), a) })
	})
}

//export argusWKMediaAllowed
func argusWKMediaAllowed(uri *C.char) C.int {
	if browserPerms.mediaAllowed(C.GoString(uri)) {
		return 1
	}
	return 0
}

// linuxSchemeLight (GTK thread) makes pages load light unless ARGUS_BROWSER_SCHEME says otherwise, and notes what the
// desktop asked for so the app's own System theme still follows it (browser_native_linux.c, argus_scheme_light).
func linuxSchemeLight() {
	light := C.int(0)
	if browserColorScheme() == "light" {
		light = 1
	}
	if C.argus_scheme_light(light) != 0 {
		systemDark.Store(1)
	} else {
		systemDark.Store(0)
	}
}
