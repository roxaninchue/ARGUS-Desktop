//go:build darwin

package main

// Native macOS built-in browser powered by Apple's WKWebView, which Wails already links.
// Embeds real native WKWebView tabs inside Argus Desktop's NSWindow — zero Chrome process.

/*
#cgo LDFLAGS: -framework Foundation -framework Cocoa -framework WebKit
#include <stdlib.h>
#include "browser_native_darwin.h"
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"
)

type macTab struct {
	id      int
	idStr   string
	wv      unsafe.Pointer
	url     string
	title   string
	favicon string
	loading bool
	profile string // browser profile key ("" = default; browser_profiles.go)
}

type macEvalRes struct {
	raw string
	err error
}

type macSnapRes struct {
	png []byte
	err error
}

type darwinWKBrowser struct {
	mu       sync.Mutex
	inited   bool
	tabs     []*macTab
	current  int
	nextTab  int
	onChange func()

	taskMu   sync.Mutex
	nextTask uintptr
	tasks    map[uintptr]func()

	reqMu   sync.Mutex
	nextReq uintptr
	evalCh  map[uintptr]chan macEvalRes
	snapCh  map[uintptr]chan macSnapRes
}

var darwinWK = &darwinWKBrowser{
	tasks:  map[uintptr]func(){},
	evalCh: map[uintptr]chan macEvalRes{},
	snapCh: map[uintptr]chan macSnapRes{},
}

func init() {
	platformNativeBrowser = darwinWK
}

var (
	macUAOnce sync.Once
	macUA     string
)

// macBrowserUA is the user agent the built-in browser sends: ARGUS_BROWSER_UA, else Safari's own with the
// installed Safari's version (WKWebView is that same WebKit, so the version is true). Without a "Version/…
// Safari/…" token, WKWebView's default makes sites treat it as an unknown embedded browser.
func macBrowserUA() string {
	macUAOnce.Do(func() {
		if macUA = browserUAOverride(); macUA != "" {
			return
		}
		v := ""
		for _, p := range []string{"/Applications/Safari.app/Contents/Info.plist",
			"/System/Volumes/Preboot/Cryptexes/App/System/Applications/Safari.app/Contents/Info.plist"} {
			if b, err := os.ReadFile(p); err == nil {
				if v = safariPlistVersion(string(b)); v != "" {
					break
				}
			}
		}
		if v == "" { // a binary plist: let defaults read it
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			out, err := exec.CommandContext(ctx, "defaults", "read", "/Applications/Safari.app/Contents/Info", "CFBundleShortVersionString").Output()
			cancel()
			if err == nil {
				v = safariPlistVersion("<key>CFBundleShortVersionString</key><string>" + strings.TrimSpace(string(out)) + "</string>")
			}
		}
		macUA = webkitSafariUA(runtime.GOOS, runtime.GOARCH, v)
	})
	return macUA
}

func (b *darwinWKBrowser) Name() string { return "WebKit" }

func (b *darwinWKBrowser) Available() bool {
	return C.argus_mac_available() != 0
}

func (b *darwinWKBrowser) onMain(ctx context.Context, fn func()) error {
	if C.argus_mac_available() == 0 {
		return errors.New("AppKit main loop not running")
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

	C.argus_mac_post(C.uintptr_t(id))
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// argusMacVoiceKey: a key the Browser view's voice input answers to, pressed while a page has the keyboard
// (browser_native_darwin.m, argus_mac_watch_voice_key). kind: 1 down, 0 up, 2 Escape.
//
//export argusMacVoiceKey
func argusMacVoiceKey(kind C.int) {
	browserVoiceKey(nativeVoiceKind(int(kind)))
}

//export argusMacRunTask
func argusMacRunTask(id C.uintptr_t) {
	darwinWK.taskMu.Lock()
	fn := darwinWK.tasks[uintptr(id)]
	delete(darwinWK.tasks, uintptr(id))
	darwinWK.taskMu.Unlock()
	if fn != nil {
		fn()
	}
}

//export argusMacRegisterPopupTab
func argusMacRegisterPopupTab(wv, parent unsafe.Pointer) C.int {
	b := darwinWK
	b.mu.Lock()
	b.nextTab++
	id := b.nextTab
	t := &macTab{id: id, idStr: strconv.Itoa(id), wv: wv, url: "about:blank"}
	for _, p := range b.tabs {
		if p.wv == parent {
			t.profile = p.profile // a popup gets its opener's configuration, data store included
		}
	}
	b.tabs = append(b.tabs, t)
	b.current = id
	cb := b.onChange
	b.mu.Unlock()
	if cb != nil {
		go cb()
	}
	return C.int(id)
}

//export argusMacTabChanged
func argusMacTabChanged(tabID C.int, uri, title *C.char, loading, finished C.int) {
	b := darwinWK
	u := C.GoString(uri)
	tl := C.GoString(title)
	ld := loading != 0
	b.mu.Lock()
	var target *macTab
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
	}
	if cb != nil {
		go cb()
	}
}

//export argusMacEvalDone
func argusMacEvalDone(reqID C.uintptr_t, result, errMsg *C.char) {
	darwinWK.reqMu.Lock()
	ch := darwinWK.evalCh[uintptr(reqID)]
	delete(darwinWK.evalCh, uintptr(reqID))
	darwinWK.reqMu.Unlock()
	if ch == nil {
		return
	}
	if errMsg != nil {
		ch <- macEvalRes{err: errors.New(C.GoString(errMsg))}
		return
	}
	ch <- macEvalRes{raw: C.GoString(result)}
}

//export argusMacSnapDone
func argusMacSnapDone(reqID C.uintptr_t, data *C.uchar, length C.int, errMsg *C.char) {
	darwinWK.reqMu.Lock()
	ch := darwinWK.snapCh[uintptr(reqID)]
	delete(darwinWK.snapCh, uintptr(reqID))
	darwinWK.reqMu.Unlock()
	if ch == nil {
		return
	}
	if errMsg != nil {
		ch <- macSnapRes{err: errors.New(C.GoString(errMsg))}
		return
	}
	if data == nil || length <= 0 {
		ch <- macSnapRes{err: errors.New("empty snapshot")}
		return
	}
	ch <- macSnapRes{png: C.GoBytes(unsafe.Pointer(data), length)}
}

func (b *darwinWKBrowser) fetchFavicon(tabID int) {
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

func (b *darwinWKBrowser) Ensure(onChange func()) error {
	b.mu.Lock()
	if onChange != nil {
		b.onChange = onChange
	}
	already := b.inited && len(b.tabs) > 0
	b.mu.Unlock()
	if already {
		return nil
	}

	sweepEphemeralProfiles() // nothing of a throwaway profile reaches the disk here, but keep the folders tidy
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var initErr error
	err := b.onMain(ctx, func() {
		if C.argus_mac_init_host() == 0 {
			initErr = errors.New("could not attach native WKWebView to window")
			return
		}
		cUA := C.CString(macBrowserUA())
		C.argus_mac_set_user_agent(cUA) // before the first tab
		C.free(unsafe.Pointer(cUA))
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
			wv := C.argus_mac_new_tab(C.int(tabID), cBlank)
			C.free(unsafe.Pointer(cBlank))
			if wv == nil {
				initErr = errors.New("could not create WKWebView tab")
				return
			}
			b.mu.Lock()
			b.tabs = append(b.tabs, &macTab{id: tabID, idStr: strconv.Itoa(tabID), wv: wv, url: "about:blank"})
			b.current = tabID
			b.mu.Unlock()
		}
	})
	if err != nil {
		return err
	}
	return initErr
}

func (b *darwinWKBrowser) SetBounds(x, y, w, h int, visible bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	vis := C.int(0)
	if visible {
		vis = 1
	}
	return b.onMain(ctx, func() {
		C.argus_mac_set_bounds(C.int(x), C.int(y), C.int(w), C.int(h), vis)
	})
}

func (b *darwinWKBrowser) SetInteractive(on bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()
	v := C.int(0)
	if on {
		v = 1
	}
	_ = b.onMain(ctx, func() {
		C.argus_mac_set_interactive(v)
	})
}

func (b *darwinWKBrowser) Tabs() ([]BrowserTab, string, bool) {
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

func (b *darwinWKBrowser) activeTabLocked() *macTab {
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

func (b *darwinWKBrowser) NewTab(rawURL string) (string, error) {
	return b.NewTabIn(rawURL, profMain, true)
}

// ProfilesKept: a second persistent WKWebsiteDataStore needs macOS 14; before it, named profiles last while Argus runs.
func (b *darwinWKBrowser) ProfilesKept() bool { return C.argus_mac_profiles_persist() != 0 }

// ForgetProfile drops named profile key's WKWebsiteDataStore and, on macOS 14+, removes the persistent store with
// its sign-ins (browser_profiles_forget.go). The caller checked that no tab is in it.
func (b *darwinWKBrowser) ForgetProfile(key string) error {
	if key == profMain || isEphemeralKey(key) {
		return nil
	}
	b.mu.Lock()
	for _, t := range b.tabs {
		if t.profile == key {
			b.mu.Unlock()
			return fmt.Errorf("a tab opened in profile %s meanwhile", key)
		}
	}
	b.mu.Unlock()
	ck, cu := C.CString(key), C.CString(profileStoreUUID(key))
	defer C.free(unsafe.Pointer(ck))
	defer C.free(unsafe.Pointer(cu))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return b.onMain(ctx, func() { C.argus_mac_forget_profile(ck, cu) })
}

// TabProfile is the profile of tab idStr, and whether it is open.
func (b *darwinWKBrowser) TabProfile(idStr string) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, t := range b.tabs {
		if t.idStr == idStr {
			return t.profile, true
		}
	}
	return "", false
}

// NewTabIn opens a tab in profile key (browser_profiles.go); front=false leaves the tab in front where it is.
func (b *darwinWKBrowser) NewTabIn(rawURL, key string, front bool) (string, error) {
	uuid, eph := "", isEphemeralKey(key)
	if key != profMain && !eph {
		name, err := validProfileName(key)
		if err != nil || name != key {
			return "", fmt.Errorf("bad profile %q", key)
		}
		uuid = profileStoreUUID(key)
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
	if err := b.onMain(ctx, func() {
		cu := C.CString(u)
		defer C.free(unsafe.Pointer(cu))
		ck, cid := C.CString(key), C.CString(uuid)
		defer C.free(unsafe.Pointer(ck))
		defer C.free(unsafe.Pointer(cid))
		e, f := C.int(0), C.int(0)
		if eph {
			e = 1
		}
		if front {
			f = 1
		}
		wv = C.argus_mac_new_tab_in(C.int(id), cu, ck, cid, e, f)
	}); err != nil {
		return "", err
	}
	if wv == nil {
		return "", errors.New("could not open new tab")
	}
	idStr := strconv.Itoa(id)
	b.mu.Lock()
	b.tabs = append(b.tabs, &macTab{id: id, idStr: idStr, wv: wv, url: u, loading: u != "about:blank", profile: key})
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

func (b *darwinWKBrowser) SwitchTab(idStr string) error {
	b.mu.Lock()
	var target *macTab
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
		C.argus_mac_switch_tab(target.wv)
	})
	if cb != nil {
		go cb()
	}
	return err
}

func (b *darwinWKBrowser) CloseTab(idStr string) error {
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
	lastOfEph := isEphemeralKey(victim.profile) // a throwaway profile whose last tab this is: its store goes too
	for _, t := range b.tabs {
		if t.profile == victim.profile {
			lastOfEph = false
		}
	}
	var next *macTab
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
	b.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = b.onMain(ctx, func() {
		C.argus_mac_destroy_tab(victim.wv)
		if next != nil {
			C.argus_mac_switch_tab(next.wv)
		}
		if lastOfEph {
			ck := C.CString(victim.profile)
			C.argus_mac_drop_profile(ck)
			C.free(unsafe.Pointer(ck))
		}
	})
	if lastOfEph {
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

func (b *darwinWKBrowser) Navigate(rawURL string) error {
	if err := b.Ensure(nil); err != nil {
		return err
	}
	b.mu.Lock()
	t := b.activeTabLocked()
	if t != nil {
		t.url = rawURL
		t.loading = rawURL != "about:blank"
	}
	cb := b.onChange
	b.mu.Unlock()
	if t == nil {
		return errors.New("no active tab")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := b.onMain(ctx, func() {
		cu := C.CString(rawURL)
		defer C.free(unsafe.Pointer(cu))
		C.argus_mac_navigate(t.wv, cu)
	})
	if cb != nil {
		go cb()
	}
	return err
}

func (b *darwinWKBrowser) Nav(action string) error {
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
	t := b.activeTabLocked()
	b.mu.Unlock()
	if t == nil {
		return errors.New("no active tab")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return b.onMain(ctx, func() {
		C.argus_mac_nav(t.wv, C.int(op))
	})
}

func (b *darwinWKBrowser) evalOnTab(ctx context.Context, tabID int, expr string) (string, error) {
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

	ch := make(chan macEvalRes, 1)
	b.reqMu.Lock()
	b.nextReq++
	reqID := b.nextReq
	b.evalCh[reqID] = ch
	b.reqMu.Unlock()

	if err := b.onMain(ctx, func() {
		cs := C.CString(wrapped)
		defer C.free(unsafe.Pointer(cs))
		C.argus_mac_eval(wv, cs, C.uintptr_t(reqID))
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

func (b *darwinWKBrowser) EvalJS(ctx context.Context, expr string) (string, error) {
	return b.evalOnTab(ctx, 0, expr)
}

func (b *darwinWKBrowser) Screenshot(ctx context.Context) ([]byte, error) {
	b.mu.Lock()
	t := b.activeTabLocked()
	b.mu.Unlock()
	if t == nil {
		return nil, errors.New("no active tab")
	}
	ch := make(chan macSnapRes, 1)
	b.reqMu.Lock()
	b.nextReq++
	reqID := b.nextReq
	b.snapCh[reqID] = ch
	b.reqMu.Unlock()

	if err := b.onMain(ctx, func() {
		C.argus_mac_snapshot(t.wv, C.uintptr_t(reqID))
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

func (b *darwinWKBrowser) Stop() {
	b.mu.Lock()
	inited := b.inited
	var eph []string
	for _, t := range b.tabs {
		if isEphemeralKey(t.profile) {
			eph = append(eph, t.profile)
		}
	}
	defer func() {
		for _, k := range eph {
			profileGone(k)
		}
	}()
	b.tabs = nil
	b.current = 0
	b.inited = false
	b.mu.Unlock()
	if !inited || C.argus_mac_available() == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()
	_ = b.onMain(ctx, func() {
		C.argus_mac_stop()
		for _, k := range eph {
			ck := C.CString(k)
			C.argus_mac_drop_profile(ck)
			C.free(unsafe.Pointer(ck))
		}
	})
}

// A page asked for the camera or microphone (browser_native_darwin.m, requestMediaCapturePermissionForOrigin).
// browser_permissions.go decides or waits on the user; the answer goes back on the main queue.
//
//export argusMacPermission
func argusMacPermission(tabID C.int, reqID C.uintptr_t, uri *C.char, mic, cam, geo, notify C.int) {
	id := uintptr(reqID)
	kinds := permKinds(mic != 0, cam != 0, geo != 0, notify != 0)
	browserPerms.request(strconv.Itoa(int(tabID)), C.GoString(uri), kinds, func(allow bool) {
		a := C.int(0)
		if allow {
			a = 1
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = darwinWK.onMain(ctx, func() { C.argus_mac_permission_answer(C.uintptr_t(id), a) })
	})
}
