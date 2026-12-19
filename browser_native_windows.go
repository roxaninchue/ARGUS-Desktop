//go:build windows

package main

// Native Windows built-in browser powered by Microsoft Edge WebView2 (via go-webview2, which
// Wails already bundles). Embeds lightweight child WebView2 tabs directly inside Argus Desktop's
// Win32 HWND — zero external Chrome process, zero screencast streaming, native 60fps HiDPI.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/snapimg"
	"github.com/wailsapp/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

const (
	wmArgusBrowser    = 0x8000 + 73 // WM_APP + 73
	argusSubclassID   = 0x41524755  // "ARGU"
	winWSChild        = 0x40000000
	winWSClipChildren = 0x02000000
	winWSClipSiblings = 0x04000000
	winSWHide         = 0
	winSWShowNA       = 8
	winSWPNoActivate  = 0x0010
	winPWRenderFull   = 0x00000002
	winBIRGB          = 0
	winDIBRGBColors   = 0
)

var (
	winUser32              = windows.NewLazySystemDLL("user32.dll")
	winGdi32               = windows.NewLazySystemDLL("gdi32.dll")
	procEnumWindows        = winUser32.NewProc("EnumWindows")
	procGetWindowThreadPID = winUser32.NewProc("GetWindowThreadProcessId")
	procIsWindowVisible    = winUser32.NewProc("IsWindowVisible")
	procGetParent          = winUser32.NewProc("GetParent")
	procGetDpiForWindow    = winUser32.NewProc("GetDpiForWindow")
	procCreateWindowExW    = winUser32.NewProc("CreateWindowExW")
	procDestroyWindow      = winUser32.NewProc("DestroyWindow")
	procSetWindowPos       = winUser32.NewProc("SetWindowPos")
	procShowWindow         = winUser32.NewProc("ShowWindow")
	procEnableWindow       = winUser32.NewProc("EnableWindow")
	procPostMessageW       = winUser32.NewProc("PostMessageW")
	procGetClientRect      = winUser32.NewProc("GetClientRect")
	procGetDC              = winUser32.NewProc("GetDC")
	procReleaseDC          = winUser32.NewProc("ReleaseDC")
	procPrintWindow        = winUser32.NewProc("PrintWindow")
	procGetKeyState        = winUser32.NewProc("GetKeyState")
	procCreateCompatibleDC = winGdi32.NewProc("CreateCompatibleDC")
	procDeleteDC           = winGdi32.NewProc("DeleteDC")
	procCreateDIBSection   = winGdi32.NewProc("CreateDIBSection")
	procSelectObject       = winGdi32.NewProc("SelectObject")
	procDeleteObject       = winGdi32.NewProc("DeleteObject")
	// The UI-thread pump: a WH_GETMESSAGE hook on the main window's thread. SetWindowSubclass only works from the
	// thread that owns the window, and onMain runs on any goroutine, so on Windows the browser never opened
	// ("SetWindowSubclass failed", 2026-12-11). A thread hook can be set from any thread of the process.
	procSetWindowsHookExW        = winUser32.NewProc("SetWindowsHookExW")
	procUnhookWindowsHookEx      = winUser32.NewProc("UnhookWindowsHookEx")
	procCallNextHookEx           = winUser32.NewProc("CallNextHookEx")
	procGetWindowThreadProcessId = winUser32.NewProc("GetWindowThreadProcessId")
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

type winBitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type winBitmapInfo struct {
	BmiHeader winBitmapInfoHeader
	BmiColors [1]uint32
}

type winTab struct {
	id      int
	idStr   string
	hwnd    uintptr
	ch      *edge.Chromium
	url     string
	title   string
	favicon string
	loading bool
	profile string // browser profile key ("" = default; browser_profiles.go)
}

type winEvalRes struct {
	raw string
	err error
}

type windowsWV2Browser struct {
	mu          sync.Mutex
	mainHWND    uintptr
	subclassed  bool    // the message hook is in place (name kept from the subclass it replaced)
	hook        uintptr // its handle
	inited      bool
	tabs        []*winTab
	current     int
	nextTab     int
	bx, by      int
	bw, bh      int
	visible     bool
	interactive bool
	onChange    func()

	taskMu sync.Mutex
	tasks  []func()

	reqMu   sync.Mutex
	nextReq uintptr
	evalCh  map[uintptr]chan winEvalRes
}

var winWV2 = &windowsWV2Browser{
	interactive: true,
	evalCh:      map[uintptr]chan winEvalRes{},
}

const (
	winWHGetMessage = 3 // WH_GETMESSAGE
	winPMRemove     = 1 // PM_REMOVE: the message is really being taken off the queue
)

// winMsg is MSG.
type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
}

// winGetMsgCB runs on the main window's thread each time its queue hands out a message: our wake-up message runs the
// queued browser tasks there and is turned into WM_NULL so the window never sees it.
var winGetMsgCB = syscall.NewCallback(func(code, wParam uintptr, m *winMsg) uintptr {
	if int32(code) >= 0 && wParam == winPMRemove && m != nil {
		if m.Message == wmArgusBrowser && m.WParam == argusSubclassID {
			m.Message = 0 // WM_NULL
			winWV2.drainTasks()
		}
	}
	r, _, _ := procCallNextHookEx.Call(0, code, wParam, uintptr(unsafe.Pointer(m)))
	return r
})

func init() {
	platformNativeBrowser = winWV2
}

func (b *windowsWV2Browser) Name() string { return "WebView2" }

func findMainWinHWND() uintptr {
	pid := windows.GetCurrentProcessId()
	var found uintptr
	cb := syscall.NewCallback(func(hwnd, lparam uintptr) uintptr {
		var wpid uint32
		procGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&wpid)))
		if wpid != pid {
			return 1
		}
		parent, _, _ := procGetParent.Call(hwnd)
		if parent != 0 {
			return 1
		}
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		var rc winRect
		procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		if rc.Right-rc.Left < 200 || rc.Bottom-rc.Top < 150 {
			return 1
		}
		found = hwnd
		return 0
	})
	procEnumWindows.Call(cb, 0)
	return found
}

func (b *windowsWV2Browser) Available() bool {
	b.mu.Lock()
	h := b.mainHWND
	b.mu.Unlock()
	if h != 0 {
		return true
	}
	if theApp == nil || theApp.ctx == nil {
		return false
	}
	h = findMainWinHWND()
	if h == 0 {
		return false
	}
	b.mu.Lock()
	if b.mainHWND == 0 {
		b.mainHWND = h
	}
	b.mu.Unlock()
	return true
}

func (b *windowsWV2Browser) drainTasks() {
	for {
		b.taskMu.Lock()
		if len(b.tasks) == 0 {
			b.taskMu.Unlock()
			return
		}
		fn := b.tasks[0]
		b.tasks = b.tasks[1:]
		b.taskMu.Unlock()
		fn()
	}
}

func (b *windowsWV2Browser) ensureSubclassLocked() error {
	if b.mainHWND == 0 {
		b.mainHWND = findMainWinHWND()
	}
	if b.mainHWND == 0 {
		return errors.New("main window not ready")
	}
	if !b.subclassed {
		tid, _, _ := procGetWindowThreadProcessId.Call(b.mainHWND, 0)
		if tid == 0 {
			return errors.New("main window's thread not found")
		}
		h, _, err := procSetWindowsHookExW.Call(winWHGetMessage, winGetMsgCB, 0, tid)
		if h == 0 {
			return fmt.Errorf("browser message hook failed: %v", err)
		}
		b.hook, b.subclassed = h, true
	}
	return nil
}

func (b *windowsWV2Browser) onMain(ctx context.Context, fn func()) error {
	b.mu.Lock()
	err := b.ensureSubclassLocked()
	hwnd := b.mainHWND
	b.mu.Unlock()
	if err != nil {
		return err
	}
	done := make(chan struct{})
	b.taskMu.Lock()
	b.tasks = append(b.tasks, func() {
		defer close(done)
		fn()
	})
	b.taskMu.Unlock()
	procPostMessageW.Call(hwnd, wmArgusBrowser, argusSubclassID, 0)
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func winDPI(hwnd uintptr) float64 {
	if err := procGetDpiForWindow.Find(); err == nil {
		dpi, _, _ := procGetDpiForWindow.Call(hwnd)
		if dpi >= 96 && dpi <= 480 {
			return float64(dpi) / 96.0
		}
	}
	return 1.0
}

// wv2DataDir is the WebView2 user data folder of profile key: the one the browser always had for the default
// profile, its own folder for any other (browser_profiles.go). A user data folder is a WebView2 environment of its
// own with its own browser process, so cookies, storage, cache, service workers and sign-ins can't cross between
// profiles. Two folders run side by side in one app.
func wv2DataDir(key string) (string, error) {
	if key == profMain {
		return filepath.Join(config.Dir(), "browser-webview2"), nil
	}
	return profileDir("webview2", key)
}

func (b *windowsWV2Browser) createTabOnMain(tabID int, rawURL, key string) (*winTab, error) {
	dataDir, err := wv2DataDir(key)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	className, _ := windows.UTF16PtrFromString("STATIC")
	empty, _ := windows.UTF16PtrFromString("")
	childHWND, _, err := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(empty)),
		winWSChild|winWSClipChildren|winWSClipSiblings,
		0, 0, 1200, 760,
		b.mainHWND,
		0, 0, 0,
	)
	if childHWND == 0 {
		return nil, fmt.Errorf("CreateWindowExW failed: %v", err)
	}

	ch := edge.NewChromium()
	ch.DataPath = dataDir
	ch.SetErrorCallback(func(error) {})

	tab := &winTab{
		id:      tabID,
		idStr:   strconv.Itoa(tabID),
		hwnd:    childHWND,
		ch:      ch,
		url:     rawURL,
		loading: rawURL != "" && rawURL != "about:blank",
		profile: key,
	}

	ch.MessageCallback = func(msg string, _ *edge.ICoreWebView2, _ *edge.ICoreWebView2WebMessageReceivedEventArgs) {
		b.handleMessage(tabID, msg)
	}
	// Voice input's shortcut while this page has the keyboard (browser_native.go, browserVoiceKey). WebView2 reports
	// accelerator keys natively, first press only (no repeats, no key up), so a page can't fake it; Escape still
	// reaches the page.
	ch.AcceleratorKeyCallback = func(vk uint) bool {
		kind := voiceKeyKind(rune(vk), winKeyDown(0x11), winKeyDown(0x10), winKeyDown(0x12), false)
		if kind == "" {
			return false
		}
		browserVoiceKey(kind)
		return kind != "esc"
	}
	ch.NavigationCompletedCallback = func(sender *edge.ICoreWebView2, _ *edge.ICoreWebView2NavigationCompletedEventArgs) {
		u := ""
		if sender != nil {
			if src, err := sender.GetSource(); err == nil {
				u = src
			}
		}
		b.mu.Lock()
		for _, t := range b.tabs {
			if t.id == tabID {
				if u != "" {
					t.url = u
				}
				t.loading = false
				break
			}
		}
		cb := b.onChange
		b.mu.Unlock()
		ch.Eval(`window.__argusPing && window.__argusPing()`)
		if cb != nil {
			go cb()
		}
	}

	if !ch.Embed(childHWND) {
		procDestroyWindow.Call(childHWND)
		return nil, errors.New("WebView2 Embed failed")
	}

	// User agent (Dec 2026): WebView2's own is Edge's, with the runtime's real version; keep it (edgeUA only adds
	// an Edg/ token a runtime left out), or use ARGUS_BROWSER_UA. Media is never turned off here: WebView2 plays
	// MSE/H.264/AAC itself, and PlayReady/Widevine follow the installed Edge runtime.
	if st, err := ch.GetSettings(); err == nil && st != nil {
		if cur, err := st.GetUserAgent(); err == nil {
			want := browserUAOverride()
			if want == "" {
				want = edgeUA(cur)
			}
			if want != "" && want != cur {
				_ = st.PutUserAgent(want)
			}
		}
	}

	// Inject lightweight metadata reporter so URL, title, and favicon stay live even on SPA updates.
	initScript := fmt.Sprintf(`(() => {
		const ping = () => {
			try {
				const l = document.querySelector('link[rel*="icon"]');
				const fav = (l && l.href) || (location.protocol.startsWith('http') ? location.origin + '/favicon.ico' : '');
				window.chrome.webview.postMessage(JSON.stringify({ __argusMeta: %d, url: location.href, title: document.title || '', favicon: fav }));
			} catch (e) {}
		};
		window.__argusPing = ping;
		window.addEventListener('DOMContentLoaded', ping);
		window.addEventListener('load', ping);
		window.addEventListener('hashchange', ping);
		window.addEventListener('popstate', ping);
		const mo = new MutationObserver(ping);
		window.addEventListener('DOMContentLoaded', () => {
			const t = document.querySelector('title');
			if (t) mo.observe(t, { childList: true });
		});
	})();`, tabID)
	ch.Init(initScript)
	// Pages paint on white, as in Chrome, and are told the user prefers light (browser_scheme.go).
	func() {
		defer func() { _ = recover() }()
		ch.SetBackgroundColour(255, 255, 255, 255)
	}()
	wv2SetColorScheme(ch, browserColorScheme())

	if rawURL != "" && rawURL != "about:blank" {
		ch.Navigate(rawURL)
	} else {
		ch.Navigate("about:blank")
	}
	_ = ch.Hide()
	procShowWindow.Call(childHWND, winSWHide)
	return tab, nil
}

func (b *windowsWV2Browser) handleMessage(tabID int, msg string) {
	var env struct {
		EvalID  uintptr         `json:"__argusEval"`
		MetaID  int             `json:"__argusMeta"`
		OK      bool            `json:"ok"`
		V       json.RawMessage `json:"v"`
		E       string          `json:"e"`
		URL     string          `json:"url"`
		Title   string          `json:"title"`
		Favicon string          `json:"favicon"`
	}
	if json.Unmarshal([]byte(msg), &env) != nil {
		return
	}
	if env.EvalID != 0 {
		b.reqMu.Lock()
		ch := b.evalCh[env.EvalID]
		delete(b.evalCh, env.EvalID)
		b.reqMu.Unlock()
		if ch != nil {
			if !env.OK {
				ch <- winEvalRes{err: errors.New(firstNonEmpty(env.E, "script error"))}
			} else {
				ch <- winEvalRes{raw: string(env.V)}
			}
		}
		return
	}
	if env.MetaID != 0 {
		b.mu.Lock()
		for _, t := range b.tabs {
			if t.id == tabID {
				if env.URL != "" {
					t.url = env.URL
				}
				t.title = env.Title
				t.favicon = tabFavicon(env.Favicon)
				break
			}
		}
		cb := b.onChange
		b.mu.Unlock()
		if cb != nil {
			go cb()
		}
	}
}

func (b *windowsWV2Browser) applyLayoutOnMain() {
	b.mu.Lock()
	x, y, w, h, vis, inter := b.bx, b.by, b.bw, b.bh, b.visible, b.interactive
	cur := b.current
	tabs := append([]*winTab(nil), b.tabs...)
	mainHWND := b.mainHWND
	b.mu.Unlock()

	scale := winDPI(mainHWND)
	px := int32(math.Round(float64(x) * scale))
	py := int32(math.Round(float64(y) * scale))
	pw := int32(math.Round(float64(w) * scale))
	ph := int32(math.Round(float64(h) * scale))

	for _, t := range tabs {
		if t.hwnd == 0 || t.ch == nil {
			continue
		}
		if vis && t.id == cur && pw > 0 && ph > 0 {
			procSetWindowPos.Call(t.hwnd, 0, uintptr(px), uintptr(py), uintptr(pw), uintptr(ph), winSWPNoActivate)
			en := uintptr(0)
			if inter {
				en = 1
			}
			procEnableWindow.Call(t.hwnd, en)
			procShowWindow.Call(t.hwnd, winSWShowNA)
			r := edge.Rect{Left: 0, Top: 0, Right: pw, Bottom: ph}
			t.ch.ResizeWithBounds(&r)
			_ = t.ch.Show()
		} else {
			_ = t.ch.Hide()
			procShowWindow.Call(t.hwnd, winSWHide)
		}
	}
}

func (b *windowsWV2Browser) Ensure(onChange func()) error {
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
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var initErr error
	err := b.onMain(ctx, func() {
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
			tab, err := b.createTabOnMain(tabID, "about:blank", profMain)
			if err != nil {
				initErr = err
				return
			}
			b.mu.Lock()
			b.tabs = append(b.tabs, tab)
			b.current = tabID
			b.mu.Unlock()
		}
		b.applyLayoutOnMain()
	})
	if err != nil {
		return err
	}
	return initErr
}

func (b *windowsWV2Browser) SetBounds(x, y, w, h int, visible bool) error {
	b.mu.Lock()
	b.bx, b.by, b.bw, b.bh, b.visible = x, y, w, h, visible
	b.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return b.onMain(ctx, b.applyLayoutOnMain)
}

func (b *windowsWV2Browser) SetInteractive(on bool) {
	b.mu.Lock()
	b.interactive = on
	b.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()
	_ = b.onMain(ctx, b.applyLayoutOnMain)
}

func (b *windowsWV2Browser) Tabs() ([]BrowserTab, string, bool) {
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

func (b *windowsWV2Browser) activeTabLocked() *winTab {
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

func (b *windowsWV2Browser) NewTab(rawURL string) (string, error) { return b.newTabAt(rawURL, true) }

// NewTabBehind opens a tab without bringing it to the front: a browser task's own tab (browser_tasktabs.go).
func (b *windowsWV2Browser) NewTabBehind(rawURL string) (string, error) {
	return b.newTabAt(rawURL, false)
}

func (b *windowsWV2Browser) newTabAt(rawURL string, front bool) (string, error) {
	return b.NewTabIn(rawURL, profMain, front)
}

// TabProfile is the profile of tab idStr, and whether it is open.
func (b *windowsWV2Browser) TabProfile(idStr string) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if t := b.tabLocked(idStr); t != nil && idStr != "" {
		return t.profile, true
	}
	return "", false
}

// NewTabIn opens a tab in profile key (browser_profiles.go); front=false leaves the tab in front where it is.
func (b *windowsWV2Browser) NewTabIn(rawURL, key string, front bool) (string, error) {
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

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var tab *winTab
	var createErr error
	if err := b.onMain(ctx, func() {
		tab, createErr = b.createTabOnMain(id, u, key)
		if createErr == nil {
			b.mu.Lock()
			b.tabs = append(b.tabs, tab)
			if front || len(b.tabs) == 1 {
				b.current = id
			}
			b.mu.Unlock()
			b.applyLayoutOnMain()
		}
	}); err != nil {
		return "", err
	}
	if createErr != nil {
		return "", createErr
	}
	b.mu.Lock()
	cb := b.onChange
	b.mu.Unlock()
	if cb != nil {
		go cb()
	}
	return tab.idStr, nil
}

func (b *windowsWV2Browser) SwitchTab(idStr string) error {
	b.mu.Lock()
	found := false
	for _, t := range b.tabs {
		if t.idStr == idStr {
			b.current = t.id
			found = true
			break
		}
	}
	cb := b.onChange
	b.mu.Unlock()
	if !found {
		return errors.New("tab not found")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := b.onMain(ctx, b.applyLayoutOnMain)
	if cb != nil {
		go cb()
	}
	return err
}

func (b *windowsWV2Browser) CloseTab(idStr string) error {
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
	// A throwaway profile whose last tab this was: its user data folder is deleted once its browser process lets go.
	lastOfEph := isEphemeralKey(victim.profile)
	for _, t := range b.tabs {
		if t.profile == victim.profile {
			lastOfEph = false
		}
	}
	needBlank := len(b.tabs) == 0
	if !needBlank && b.current == victim.id {
		pick := idx
		if pick >= len(b.tabs) {
			pick = len(b.tabs) - 1
		}
		b.current = b.tabs[pick].id
	}
	b.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = b.onMain(ctx, func() {
		if victim.ch != nil {
			victim.ch.ShuttingDown()
			_ = victim.ch.Hide()
			if victim.profile != profMain {
				wv2CloseController(victim.ch) // so the profile's browser process can exit and free its folder
			}
		}
		if victim.hwnd != 0 {
			procDestroyWindow.Call(victim.hwnd)
		}
		b.applyLayoutOnMain()
	})
	if lastOfEph {
		wv2DropProfileFolder(victim.profile)
	}
	if needBlank {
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

func (b *windowsWV2Browser) Navigate(rawURL string) error { return b.NavigateTab("", rawURL) }

// tabLocked is the tab idStr names, or the one in front for "".
func (b *windowsWV2Browser) tabLocked(idStr string) *winTab {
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

// TabLoading says whether tab idStr is loading, and whether it is open at all.
func (b *windowsWV2Browser) TabLoading(idStr string) (bool, bool) {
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
func (b *windowsWV2Browser) NavigateTab(idStr, rawURL string) error {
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
		return errors.New("no active tab")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := b.onMain(ctx, func() {
		t.ch.Navigate(rawURL)
	})
	if cb != nil {
		go cb()
	}
	return err
}

func (b *windowsWV2Browser) Nav(action string) error { return b.NavTab("", action) }

// NavTab goes back, forward, reloads or stops in tab idStr ("" = the tab in front).
func (b *windowsWV2Browser) NavTab(idStr, action string) error {
	js := ""
	switch action {
	case "back":
		js = "history.back()"
	case "forward":
		js = "history.forward()"
	case "reload":
		js = "location.reload()"
	case "stop":
		js = "window.stop()"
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
		t.ch.Eval(js)
	})
}

func (b *windowsWV2Browser) EvalJS(ctx context.Context, expr string) (string, error) {
	return b.EvalJSTab(ctx, "", expr)
}

// EvalJSTab runs expr in tab idStr ("" = the tab in front), in front or not.
func (b *windowsWV2Browser) EvalJSTab(ctx context.Context, idStr, expr string) (string, error) {
	b.mu.Lock()
	t := b.tabLocked(idStr)
	b.mu.Unlock()
	if t == nil {
		return "", errors.New("no active tab")
	}
	ch := make(chan winEvalRes, 1)
	b.reqMu.Lock()
	b.nextReq++
	reqID := b.nextReq
	b.evalCh[reqID] = ch
	b.reqMu.Unlock()

	script := fmt.Sprintf(`(() => {
		try {
			const __v = (%s);
			window.chrome.webview.postMessage(JSON.stringify({ __argusEval: %d, ok: true, v: __v === undefined ? null : __v }));
		} catch (e) {
			window.chrome.webview.postMessage(JSON.stringify({ __argusEval: %d, ok: false, e: String(e && e.message || e) }));
		}
	})();`, expr, reqID, reqID)

	if err := b.onMain(ctx, func() {
		t.ch.Eval(script)
	}); err != nil {
		b.reqMu.Lock()
		delete(b.evalCh, reqID)
		b.reqMu.Unlock()
		return "", err
	}

	select {
	case res := <-ch:
		return res.raw, res.err
	case <-ctx.Done():
		b.reqMu.Lock()
		delete(b.evalCh, reqID)
		b.reqMu.Unlock()
		return "", ctx.Err()
	}
}

func (b *windowsWV2Browser) Screenshot(ctx context.Context) ([]byte, error) {
	return b.ScreenshotTab(ctx, "")
}

// ScreenshotTab is a picture of tab idStr ("" = the tab in front). A tab behind the one in front is a hidden
// window, which PrintWindow may not draw; the error says so.
func (b *windowsWV2Browser) ScreenshotTab(ctx context.Context, idStr string) ([]byte, error) {
	b.mu.Lock()
	t := b.tabLocked(idStr)
	front := t != nil && t.id == b.current
	b.mu.Unlock()
	if t == nil || t.hwnd == 0 {
		return nil, errors.New("no active tab")
	}
	jpg, err := b.snapshot(ctx, t)
	if err != nil && !front {
		return nil, errors.New("this tab is behind the one in front and WebView2 didn't draw it (" + err.Error() + "); browser_read reads it as text")
	}
	return jpg, err
}

func (b *windowsWV2Browser) snapshot(ctx context.Context, t *winTab) ([]byte, error) {
	var jpg []byte
	var capErr error
	if err := b.onMain(ctx, func() {
		var rc winRect
		procGetClientRect.Call(t.hwnd, uintptr(unsafe.Pointer(&rc)))
		w, h := int(rc.Right-rc.Left), int(rc.Bottom-rc.Top)
		if w <= 0 || h <= 0 {
			capErr = errors.New("browser view is not sized")
			return
		}
		hdc, _, _ := procGetDC.Call(t.hwnd)
		if hdc == 0 {
			capErr = errors.New("GetDC failed")
			return
		}
		defer procReleaseDC.Call(t.hwnd, hdc)
		memDC, _, _ := procCreateCompatibleDC.Call(hdc)
		if memDC == 0 {
			capErr = errors.New("CreateCompatibleDC failed")
			return
		}
		defer procDeleteDC.Call(memDC)

		var bi winBitmapInfo
		bi.BmiHeader.BiSize = uint32(unsafe.Sizeof(bi.BmiHeader))
		bi.BmiHeader.BiWidth = int32(w)
		bi.BmiHeader.BiHeight = -int32(h) // top-down DIB
		bi.BmiHeader.BiPlanes = 1
		bi.BmiHeader.BiBitCount = 32
		bi.BmiHeader.BiCompression = winBIRGB

		var bits unsafe.Pointer
		hbmp, _, _ := procCreateDIBSection.Call(memDC, uintptr(unsafe.Pointer(&bi)), winDIBRGBColors, uintptr(unsafe.Pointer(&bits)), 0, 0)
		if hbmp == 0 || bits == nil {
			capErr = errors.New("CreateDIBSection failed")
			return
		}
		defer procDeleteObject.Call(hbmp)
		old, _, _ := procSelectObject.Call(memDC, hbmp)
		defer procSelectObject.Call(memDC, old)

		ok, _, _ := procPrintWindow.Call(t.hwnd, memDC, winPWRenderFull)
		if ok == 0 {
			capErr = errors.New("PrintWindow failed")
			return
		}
		n := w * h * 4
		raw := unsafe.Slice((*byte)(bits), n)
		// WebView2 drawn by DWM comes back premultiplied: setting A=255 on it left every see-through pixel
		// composited on black, so the page went dark (2026-12-12). snapimg composites it on white, and
		// keeps plain GDI output (alpha 0 everywhere) as drawn.
		img := snapimg.FromBGRA(raw, w, h)
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: deskVisionQ}); err != nil {
			capErr = err
			return
		}
		jpg = buf.Bytes()
	}); err != nil {
		return nil, err
	}
	return jpg, capErr
}

func (b *windowsWV2Browser) Stop() {
	b.mu.Lock()
	tabs := b.tabs
	gone := map[string]bool{}
	for _, t := range tabs {
		if isEphemeralKey(t.profile) {
			gone[t.profile] = true
		}
	}
	defer func() {
		for k := range gone {
			wv2DropProfileFolder(k)
		}
	}()
	mainHWND := b.mainHWND
	hook := b.hook
	b.tabs = nil
	b.current = 0
	b.inited = false
	b.visible = false
	b.mu.Unlock()
	if mainHWND == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()
	_ = b.onMain(ctx, func() {
		for _, t := range tabs {
			if t.ch != nil {
				t.ch.ShuttingDown()
				_ = t.ch.Hide()
				if t.profile != profMain {
					wv2CloseController(t.ch)
				}
			}
			if t.hwnd != 0 {
				procDestroyWindow.Call(t.hwnd)
			}
		}
	})
	if hook != 0 {
		b.mu.Lock()
		b.hook, b.subclassed = 0, false
		b.mu.Unlock()
		procUnhookWindowsHookEx.Call(hook)
	}
}

// WebView2 works in a tab behind the one in front: each browser task has its own (browser_tasktabs.go).
var _ tabAddresser = (*windowsWV2Browser)(nil)

// wv2SetColorScheme sets the tab profile's PreferredColorScheme (ICoreWebView2_13.get_Profile, then
// ICoreWebView2Profile.put_PreferredColorScheme), which go-webview2 doesn't bind. The vtable slots follow WebView2.h:
// get_Profile is slot 105 (IUnknown 3 + ICoreWebView2 58 + _2.._12 44), put_PreferredColorScheme slot 9. A runtime
// older than 1.0.1245 has no _13; the query fails and the page keeps the default.
func wv2SetColorScheme(ch *edge.Chromium, scheme string) {
	defer func() { _ = recover() }()
	val := uintptr(1) // COREWEBVIEW2_PREFERRED_COLOR_SCHEME_LIGHT
	switch scheme {
	case "auto":
		val = 0
	case "dark":
		val = 2
	}
	ctl := ch.GetController()
	if ctl == nil {
		return
	}
	wv, err := ctl.GetCoreWebView2()
	if err != nil || wv == nil {
		return
	}
	iid13 := windows.GUID{Data1: 0xF75F09A8, Data2: 0x667E, Data3: 0x4983, Data4: [8]byte{0x88, 0xD6, 0xC8, 0x77, 0x3F, 0x31, 0x5E, 0x84}}
	call := func(obj unsafe.Pointer, slot int, args ...uintptr) uintptr {
		fn := *(*uintptr)(unsafe.Add(*(*unsafe.Pointer)(obj), slot*int(unsafe.Sizeof(uintptr(0)))))
		r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(obj)}, args...)...)
		return r
	}
	var wv13 unsafe.Pointer
	if call(unsafe.Pointer(wv), 0, uintptr(unsafe.Pointer(&iid13)), uintptr(unsafe.Pointer(&wv13))) != 0 || wv13 == nil {
		return
	}
	defer call(wv13, 2)
	var prof unsafe.Pointer
	if call(wv13, 105, uintptr(unsafe.Pointer(&prof))) != 0 || prof == nil {
		return
	}
	defer call(prof, 2)
	call(prof, 9, val)
}

// wv2CloseController closes a tab's WebView2 controller (ICoreWebView2Controller::Close, slot 24 of its vtable:
// IUnknown 3 + 21 before it in WebView2.h), which go-webview2 doesn't bind. When the last controller of a user data
// folder closes, that folder's browser process exits and lets go of its files.
func wv2CloseController(ch *edge.Chromium) {
	defer func() { _ = recover() }()
	ctl := ch.GetController()
	if ctl == nil {
		return
	}
	obj := unsafe.Pointer(ctl)
	fn := *(*uintptr)(unsafe.Add(*(*unsafe.Pointer)(obj), 24*int(unsafe.Sizeof(uintptr(0)))))
	_, _, _ = syscall.SyscallN(fn, uintptr(obj))
}

// wv2DropProfileFolder forgets throwaway profile key and deletes its user data folder in the background, trying for
// up to about half a minute while its browser process exits. A folder still held after that is deleted at the next
// start (sweepEphemeralProfiles).
func wv2DropProfileFolder(key string) {
	if !isEphemeralKey(key) {
		return
	}
	profileGone(key)
	dir, err := profileDir("webview2", key)
	if err != nil {
		return
	}
	go func() { _ = removeAllRetry(dir, 12, 250*time.Millisecond) }()
}

// winKeyDown says whether a virtual key (0x10 Shift, 0x11 Ctrl, 0x12 Alt) is held now, on the thread reading input.
func winKeyDown(vk uintptr) bool {
	r, _, _ := procGetKeyState.Call(vk)
	return int16(r) < 0
}
