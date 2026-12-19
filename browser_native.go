package main

// Adaptive native built-in browser (Linux WebKitGTK 4.1, macOS WKWebView, Windows WebView2).
// Instead of spawning a heavy headless Chrome process and streaming compressed screenshots, each
// OS embeds its own lightweight native system webview directly inside the Argus Desktop window.
// Argus's `browser` tool drives the exact same live webview via JS evaluation and native snapshots.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"image/png"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/snapimg"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// Voice shortcut from a native page (Dec 2026). The native page owns the keyboard while it has focus, so the app's
// own Ctrl+Shift+M (Cmd+Shift+M on a Mac) never reached the Browser view's mic. Each backend watches for the shortcut
// natively (a WebView2 accelerator, a GTK key event, an AppKit key monitor), never through page script, so a page can't
// start the microphone or send words to Argus by faking the key. kind is "down", "up" (key released, for hold to talk)
// or "esc" (Escape, which cancels a recording and still reaches the page).
const browserVoiceKeyEvent = "browser_voice_key"

// browserVoiceKey queues the event without blocking the UI thread that saw the key, and one sender keeps the order:
// a quick tap's "up" must never reach the view before its "down".
func browserVoiceKey(kind string) {
	switch kind {
	case "down", "up", "esc":
	default:
		return
	}
	voiceKeyOnce.Do(func() {
		go func() {
			for k := range voiceKeys {
				if a := theApp; a != nil {
					a.termEmit(browserVoiceKeyEvent, k)
				}
			}
		}()
	})
	select {
	case voiceKeys <- kind:
	default: // a stuck view: drop rather than block a UI thread
	}
}

var (
	voiceKeys    = make(chan string, 16)
	voiceKeyOnce sync.Once
)

// nativeVoiceKind names the code the Linux and macOS backends pass: 1 down, 0 up, 2 Escape.
func nativeVoiceKind(k int) string {
	switch k {
	case 1:
		return "down"
	case 0:
		return "up"
	case 2:
		return "esc"
	}
	return ""
}

// voiceKeyKind maps a native key event to a browserVoiceKey kind ("" = not ours). ctrlOrCmd is Ctrl on Windows and
// Linux and Cmd on a Mac. Repeats of a held key are dropped by the callers.
func voiceKeyKind(key rune, ctrlOrCmd, shift, alt, up bool) string {
	switch {
	case key == 0x1b:
		if up {
			return ""
		}
		return "esc"
	case (key == 'm' || key == 'M') && ctrlOrCmd && shift && !alt:
		if up {
			return "up"
		}
		return "down"
	}
	return ""
}

type nativeBrowser interface {
	Name() string
	Available() bool
	Ensure(onChange func()) error
	SetBounds(x, y, w, h int, visible bool) error
	SetInteractive(on bool)
	Tabs() (tabs []BrowserTab, current string, loading bool)
	NewTab(rawURL string) (string, error)
	SwitchTab(id string) error
	CloseTab(id string) error
	Navigate(rawURL string) error
	Nav(action string) error
	EvalJS(ctx context.Context, expr string) (string, error)
	Screenshot(ctx context.Context) ([]byte, error)
	Stop()
}

// viewportAware is a native browser that needs the app page's CSS viewport to place itself: WebKitGTK, where a
// zoomed or text-scaled app page makes CSS pixels differ from GTK pixels (0.29.2).
type viewportAware interface {
	SetViewport(vw, vh int)
}

// noticer is a native browser with something to tell the user once (a page crashed its renderer): the
// message and a number that changes with each new one.
type noticer interface {
	Notice() (string, int)
}

// mediaHinter is a native browser that can't play all web video on this computer (WebKitGTK without
// GStreamer's good/bad/libav plugins): a banner to keep showing and the command that fixes it.
type mediaHinter interface {
	MediaHint() (msg, cmd string)
}

// platformNativeBrowser is populated by the OS-specific init() on Linux, macOS, and Windows.
var platformNativeBrowser nativeBrowser

// activeNativeBrowser returns the OS native webview backend when a live desktop window is
// available, unless the Chromium engine is chosen (browser_engine.go; ARGUS_BROWSER_MODE=cdp for the
// headless CDP tests, ARGUS_BROWSER_ENGINE=chromium or the saved setting for users).
func activeNativeBrowser() nativeBrowser {
	if browserEngine() == engineChromium {
		return nil
	}
	if platformNativeBrowser != nil && platformNativeBrowser.Available() {
		return platformNativeBrowser
	}
	return nil
}

// nativeEvalJSON evaluates a JS expression in the active native tab and decodes its JSON result.
func nativeEvalJSON(ctx context.Context, nb nativeBrowser, expr string, out any) error {
	raw, err := nb.EvalJS(ctx, expr)
	if err != nil {
		return err
	}
	if out == nil || raw == "" || raw == "null" || raw == "undefined" {
		return nil
	}
	return json.Unmarshal([]byte(raw), out)
}

// nativePageEval runs scripts in the native browser's tab for webDismissPopups.
func nativePageEval(nb nativeBrowser) pageEval {
	return func(ctx context.Context, js string, out any) error { return nativeEvalJSON(ctx, nb, js, out) }
}

func nativeReadPage(ctx context.Context, nb nativeBrowser, full bool) (webPage, error) {
	maxEls, textCap := webMaxEls, webTextCap
	if full {
		maxEls, textCap = webMaxElsFull, webTextCapFull
	}
	var p webPage
	err := nativeEvalJSON(ctx, nb, fmt.Sprintf(webSnapshotJS, maxEls, textCap, full), &p)
	return p, err
}

func nativeMarkDoc(ctx context.Context, nb nativeBrowser) string {
	tok := fmt.Sprintf("%d", time.Now().UnixNano())
	_ = nativeEvalJSON(ctx, nb, fmt.Sprintf(settleMarkJS, strconvQuote(tok)), nil)
	return tok
}

// nativeSettle is settle (desk_cdp.go) for the native webview, which also says when it is loading a navigation; never
// end early while it is. expectNav: an open, so a page still on about:blank hasn't started yet.
func nativeSettle(ctx context.Context, nb nativeBrowser, tok string, expectNav bool, maxWait time.Duration) {
	start := time.Now()
	deadline := start.Add(maxWait)
	js := "(" + fmt.Sprintf(settleStateJS, strconvQuote(tok)) + ") + '|' + location.href"
	for time.Now().Before(deadline) && ctx.Err() == nil {
		_, _, loading := nb.Tabs()
		var raw string
		if err := nativeEvalJSON(ctx, nb, js, &raw); err == nil {
			href := ""
			if i := strings.LastIndex(raw, "|"); i >= 0 {
				raw, href = raw[:i], raw[i+1:]
			}
			if st, ok := parseSettleState(raw); ok {
				// An open waits for the navigation to begin: past about:blank, or a new document.
				waitNav := expectNav && st.Same && (href == "about:blank" || href == "")
				if settleDone(st, time.Since(start), loading, waitNav) {
					break
				}
			}
		}
		deskPause(settlePoll)
	}
	deskPause(settleTail)
}

// webNativeClickJS scrolls element n into view, verifies visibility, fires pointer/mouse events,
// and triggers el.click() (plus dblclick when double=true).
const webNativeClickJS = `((n, dbl) => {
 const el = document.querySelector('[data-argus-ref="' + n + '"]');
 if (!el) return { OK: false, Why: "no element " + n + " on this page now: read the page again" };
 el.scrollIntoView({ block: "center", inline: "center" });
 const r = el.getBoundingClientRect();
 if (r.width < 1 || r.height < 1) return { OK: false, Why: "element " + n + " is hidden" };
 const x = r.left + Math.min(r.width / 2, 40), y = r.top + r.height / 2;
 const top = document.elementFromPoint(x, y);
 let why = "";
 if (top && top !== el && !el.contains(top) && !top.contains(el)) {
   why = "covered by " + (top.innerText || top.tagName).trim().slice(0, 40);
 }
 if (el.focus) { try { el.focus({ preventScroll: true }); } catch (e) {} }
 const opts = { bubbles: true, cancelable: true, view: window, clientX: x, clientY: y, button: 0, buttons: 1 };
 try {
   el.dispatchEvent(new PointerEvent("pointerover", opts));
   el.dispatchEvent(new PointerEvent("pointerenter", { ...opts, bubbles: false }));
   el.dispatchEvent(new MouseEvent("mouseover", opts));
   el.dispatchEvent(new MouseEvent("mouseenter", { ...opts, bubbles: false }));
   el.dispatchEvent(new PointerEvent("pointerdown", opts));
   el.dispatchEvent(new MouseEvent("mousedown", opts));
   el.dispatchEvent(new PointerEvent("pointerup", { ...opts, buttons: 0 }));
   el.dispatchEvent(new MouseEvent("mouseup", { ...opts, buttons: 0 }));
 } catch (e) {}
 if (typeof el.click === "function") el.click();
 else el.dispatchEvent(new MouseEvent("click", { ...opts, buttons: 0, detail: 1 }));
 if (dbl) el.dispatchEvent(new MouseEvent("dblclick", { ...opts, buttons: 0, detail: 2 }));
 return { OK: true, X: x, Y: y, Why: why };
})(%d, %t)`

// webNativeTypeJS handles <select>, controlled <input>/<textarea> (React/Vue-compatible value
// setter), and contenteditable elements.
const webNativeTypeJS = `((n, text) => {
 const el = document.querySelector('[data-argus-ref="' + n + '"]');
 if (!el) return "err:no element " + n + " on this page now: read the page again";
 el.scrollIntoView({ block: "center" });
 if (el.tagName === "SELECT") {
   const t = text.toLowerCase().trim();
   const o = [...el.options].find(o => o.text.toLowerCase().trim() === t) || [...el.options].find(o => o.text.toLowerCase().includes(t));
   if (!o) return "err:no option like " + JSON.stringify(text);
   el.value = o.value;
   el.dispatchEvent(new Event("input", { bubbles: true }));
   el.dispatchEvent(new Event("change", { bubbles: true }));
   return "selected";
 }
 el.focus();
 if (el.tagName === "INPUT" || el.tagName === "TEXTAREA") {
   const proto = el.tagName === "TEXTAREA" ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
   const desc = Object.getOwnPropertyDescriptor(proto, "value");
   if (desc && desc.set) desc.set.call(el, text); else el.value = text;
   try { el.dispatchEvent(new InputEvent("input", { bubbles: true, data: text, inputType: text ? "insertText" : "deleteContentBackward" })); }
   catch (e) { el.dispatchEvent(new Event("input", { bubbles: true })); }
   el.dispatchEvent(new Event("change", { bubbles: true }));
   return text === "" ? "cleared" : "typed";
 }
 if (el.isContentEditable) {
   const r = document.createRange(); r.selectNodeContents(el);
   const s = getSelection(); s.removeAllRanges(); s.addRange(r);
   if (!document.execCommand || !document.execCommand("insertText", false, text)) el.textContent = text;
   el.dispatchEvent(new Event("input", { bubbles: true }));
   return text === "" ? "cleared" : "typed";
 }
 return "err:element " + n + " is not an input field";
})(%d, %s)`

// webNativeKeyJS dispatches a named key event on the active element and triggers default form
// submission, link/button activation, tab cycling, or viewport scrolling when not prevented.
const webNativeKeyJS = `((key, code, keyCode) => {
 const el = document.activeElement || document.body;
 const opts = { key, code, keyCode, which: keyCode, bubbles: true, cancelable: true };
 const kd = new KeyboardEvent("keydown", opts);
 const ok = el.dispatchEvent(kd);
 if (key === "Enter" || key === " ") el.dispatchEvent(new KeyboardEvent("keypress", opts));
 el.dispatchEvent(new KeyboardEvent("keyup", opts));
 if (!ok) return "handled";
 const inText = el && (el.tagName === "INPUT" || el.tagName === "TEXTAREA" || el.isContentEditable);
 if (key === "Enter") {
   const form = el && (el.form || (el.closest && el.closest("form")));
   if (form && el.tagName !== "TEXTAREA") {
     if (typeof form.requestSubmit === "function") form.requestSubmit(); else form.submit();
     return "submitted";
   }
   if (el && typeof el.click === "function" && !inText) { el.click(); return "clicked"; }
 } else if (key === "Tab") {
   const all = [...document.querySelectorAll('a[href],button:not([disabled]),input:not([disabled]):not([type=hidden]),textarea:not([disabled]),select:not([disabled]),[tabindex]:not([tabindex="-1"])')];
   if (all.length) { const i = all.indexOf(el); all[(i + 1) %% all.length].focus(); }
 } else if (!inText) {
   if (key === "ArrowDown") window.scrollBy(0, 80);
   else if (key === "ArrowUp") window.scrollBy(0, -80);
   else if (key === "PageDown" || key === " ") window.scrollBy(0, innerHeight * 0.85);
   else if (key === "PageUp") window.scrollBy(0, -innerHeight * 0.85);
   else if (key === "Home") window.scrollTo(0, 0);
   else if (key === "End") window.scrollTo(0, document.documentElement.scrollHeight);
 }
 return "ok";
})(%s, %s, %d)`

// nativeWebDo runs one Argus `browser` tool action against any OS native webview backend.
func nativeWebDo(ctx context.Context, nb nativeBrowser, act string, args map[string]any) (string, string, error) {
	ref := tools.ArgI(args, "ref", 0)
	full := tools.ArgB(args, "full")
	did, detail := "", act
	switch act {
	case "open":
		u, err := deskNormalizeURL(firstNonEmpty(tools.ArgS(args, "url"), tools.ArgS(args, "text")))
		if err != nil {
			return "", "", err
		}
		req, err := parseProfileArg(tools.ArgS(args, "profile"))
		if err != nil {
			return "", "", errors.New("not opened: " + err.Error())
		}
		req.NewTab = tools.ArgB(args, "new_tab")
		tok := nativeMarkDoc(ctx, nb)
		// never over the user's own page (browser_agenttabs.go), and in the profile asked for (browser_profiles.go)
		tabID, err := nativeOpenFor(nb, u, req, browserTaskOf(ctx)) // the tab this agent already works in, when it has one
		if err != nil {
			return "", "", err
		}
		did = "Opened " + u
		if note := profileOpenNote(nb, tabID, req); note != "" {
			did += note
		} else if req.NewTab {
			did += " in a new tab"
		}
		nativeSettle(ctx, nb, tok, true, webLoadWait)
		did = joinNote(did, webDismissPopups(ctx, nativePageEval(nb)))
		detail = "opened " + clipShortCU(u, 60)
	case "read", "screenshot":
		if act == "screenshot" {
			detail = "Captured page"
		} else {
			detail = "Read the page"
			did = webDismissPopups(ctx, nativePageEval(nb))
		}
	case "click":
		if ref <= 0 {
			return "", "", errors.New("click needs ref: the element's number from the page text")
		}
		// Wait out a cover over the target, or have the pop-up handling close it (browser_clickcover.go). This engine
		// clicks the element itself (DOM events on it), so a cover that stays never takes the click.
		coverNote, _ := webClickClear(ctx, nativePageEval(nb), ref)
		clickNoteBefore(ctx, nativePageEval(nb), ref) // what the click changes, said in its result (browser_clickresult.go)
		beforeTabs, beforeCur, _ := nb.Tabs()
		beforeIDs := map[string]bool{}
		for _, t := range beforeTabs {
			beforeIDs[t.ID] = true
		}
		showAgentCursor(ctx, nativePageEval(nb), ref, true, nativeCursorColor(nb)) // browser_cursor.go: never waits
		tok := nativeMarkDoc(ctx, nb)
		var p webPoint
		if err := nativeEvalJSON(ctx, nb, fmt.Sprintf(webNativeClickJS, ref, tools.ArgB(args, "double")), &p); err != nil {
			return "", "", err
		}
		if !p.OK {
			return "", "", errors.New(firstNonEmpty(p.Why, fmt.Sprintf("could not click [%d]", ref)))
		}
		did = fmt.Sprintf("Clicked [%d]", ref)
		if coverNote != "" {
			did += " (" + coverNote + ")"
		} else if p.Why != "" {
			did += " (note: it was " + p.Why + ")"
		}
		deskPause(250 * time.Millisecond)
		tabBirth.Lock() // a tab another task or the chat is opening is never the one this click opened (browser_tabguard.go)
		afterTabs, curID, _ := nb.Tabs()
		opened, isNew := clickOpened(nb, beforeCur, beforeIDs, afterTabs)
		tabBirth.Unlock()
		for _, t := range []BrowserTab{opened} {
			if isNew {
				if webIsAdURL(t.URL) { // a pop-under ad: closed, and Argus stays on its page (browser_popups.go)
					_ = nb.CloseTab(t.ID)
					if t.ID == curID && beforeCur != "" {
						_ = nb.SwitchTab(beforeCur)
					}
					if u, err := url.Parse(t.URL); err == nil {
						did += "; it opened an ad (" + u.Hostname() + ") in a new tab, which was closed"
					}
					break
				}
				if tt, ok := nb.(*taskTab); ok {
					tt.follow(t.ID) // the session keeps its home tab and this pop-up, no more
				} else if t.ID != curID {
					_ = nb.SwitchTab(t.ID)
				}
				markAgentTab(t.ID) // a tab Argus's click opened is Argus's to offer to close
				did += "; it opened a new tab, now reading that tab"
				tok = ""
				break
			}
		}
		nativeSettle(ctx, nb, tok, false, webLoadWait)
		did = joinNote(did, webDismissPopups(ctx, nativePageEval(nb)))
		did = joinNote(did, clickNoteAfter(ctx, nativePageEval(nb)))
		detail = fmt.Sprintf("clicked [%d]", ref)
	case "type":
		if ref <= 0 {
			return "", "", errors.New("type needs ref: the field's number from the page text")
		}
		text := tools.ArgS(args, "text")
		q, _ := json.Marshal(text)
		showAgentCursor(ctx, nativePageEval(nb), ref, false, nativeCursorColor(nb))
		var res string
		if err := nativeEvalJSON(ctx, nb, fmt.Sprintf(webNativeTypeJS, ref, string(q)), &res); err != nil {
			return "", "", err
		}
		if strings.HasPrefix(res, "err:") {
			return "", "", errors.New(strings.TrimPrefix(res, "err:"))
		}
		if res == "" {
			res = "typed"
		}
		did = fmt.Sprintf("%s %q into [%d]", strings.ToUpper(res[:1])+res[1:], clipShortCU(text, 40), ref)
		if tools.ArgB(args, "submit") {
			tok := nativeMarkDoc(ctx, nb)
			k := webKeys["enter"]
			_ = nativeEvalJSON(ctx, nb, fmt.Sprintf(webNativeKeyJS, strconvQuote(k[0].(string)), strconvQuote(k[1].(string)), k[2].(int)), nil)
			did += " and pressed Enter"
			nativeSettle(ctx, nb, tok, false, webLoadWait)
		}
		detail = "typing " + fmt.Sprintf("%q", clipShortCU(text, 32))
	case "key":
		name := tools.ArgS(args, "key")
		k, ok := webKeys[strings.ToLower(strings.TrimSpace(name))]
		if !ok {
			return "", "", fmt.Errorf("unknown key %q (Enter, Tab, Escape, Backspace, Delete, ArrowUp/Down/Left/Right, PageUp/Down, Home, End, Space)", name)
		}
		tok := nativeMarkDoc(ctx, nb)
		if err := nativeEvalJSON(ctx, nb, fmt.Sprintf(webNativeKeyJS, strconvQuote(k[0].(string)), strconvQuote(k[1].(string)), k[2].(int)), nil); err != nil {
			return "", "", err
		}
		did = "Pressed " + name
		if strings.EqualFold(name, "enter") || strings.EqualFold(name, "return") {
			nativeSettle(ctx, nb, tok, false, webLoadWait)
		}
		detail = "key " + name
	case "scroll":
		dir := strings.ToLower(tools.ArgS(args, "direction"))
		js := "window.scrollBy(0, innerHeight*0.8)"
		switch dir {
		case "up":
			js = "window.scrollBy(0, -innerHeight*0.8)"
		case "top":
			js = "window.scrollTo(0, 0)"
		case "bottom":
			js = "window.scrollTo(0, document.documentElement.scrollHeight)"
		default:
			dir = "down"
		}
		if ref > 0 {
			js = fmt.Sprintf(`(document.querySelector('[data-argus-ref="%d"]')||document.body).scrollIntoView({block:"center"})`, ref)
			dir = fmt.Sprintf("to [%d]", ref)
		}
		if err := nativeEvalJSON(ctx, nb, js, nil); err != nil {
			return "", "", err
		}
		deskPause(150 * time.Millisecond)
		did, detail = "Scrolled "+dir, "scroll "+dir
	case "back", "forward", "reload":
		tok := nativeMarkDoc(ctx, nb)
		if err := nb.Nav(act); err != nil {
			return "", "", err
		}
		nativeSettle(ctx, nb, tok, true, webLoadWait)
		did = strings.ToUpper(act[:1]) + act[1:]
	case "tabs":
		tabs, cur, _ := nb.Tabs()
		if n := ref; n > 0 {
			if n > len(tabs) {
				return "", "", fmt.Errorf("there are %d tabs", len(tabs))
			}
			if err := nb.SwitchTab(tabs[n-1].ID); err != nil {
				return "", "", err
			}
			did = fmt.Sprintf("Switched to tab %d", n)
			break
		}
		var lines []string
		for i, t := range tabs {
			mark := ""
			if t.ID == cur {
				mark = " (current)"
			}
			if t.Profile != profMain {
				mark += " [profile " + profileLabel(t.Profile) + "]"
			}
			lines = append(lines, fmt.Sprintf("tab %d: %q %s%s", i+1, clean1(t.Title), t.URL, mark))
		}
		return "Tabs (switch with action=tabs, ref=N):\n" + strings.Join(lines, "\n"), "tabs", nil
	}
	p, err := nativeReadPage(ctx, nb, full)
	if err != nil {
		return "", "", err
	}
	return webFormat(p, did), detail, nil
}

// nativePNGToJPEG converts a PNG snapshot (from WebKitGTK Cairo or macOS NSBitmapImageRep) to
// JPEG for Argus's vision pipeline; passes already-encoded JPEG bytes through unchanged.
func nativePNGToJPEG(raw []byte) ([]byte, error) {
	if len(raw) >= 2 && raw[0] == 0xff && raw[1] == 0xd8 {
		return raw, nil
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	// The snapshot has alpha where the page or a layer is see-through; JPEG has none, and image/jpeg reads the
	// colours premultiplied, so those pixels came out composited on black: the page went dark (
	// 2026-12-12). Composite on white first, as a browser paints under a page (internal/snapimg).
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, snapimg.Opaque(img), &jpeg.Options{Quality: deskVisionQ}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// nativeWebLookImage attaches a screenshot from the native webview for vision-capable models or
// runs the configured vision helper on it.
func nativeWebLookImage(ctx context.Context, a *App, nb nativeBrowser, question string) string {
	if a.cfg == nil || a.prefs.Vision.Off || a.prefs.Vision.NoPixels {
		return "\n(Pictures are off in settings: the page text is what there is.)"
	}
	raw, err := nb.Screenshot(ctx)
	if err != nil {
		return "\n[Note: no screenshot: " + err.Error() + "]"
	}
	jpg, err := nativePNGToJPEG(raw)
	if err != nil {
		return "\n[Note: no screenshot: " + err.Error() + "]"
	}
	if sink := tools.SinkOf(ctx); sink != nil {
		if f, err := os.CreateTemp("", "argus-web-*.jpg"); err == nil {
			_, werr := f.Write(jpg)
			f.Close()
			if werr == nil {
				sink.Add(tools.Image{Path: f.Name(), Mime: "image/jpeg", Caption: "Screenshot of the page after this browser call."})
				line := "\n[Screenshot of the page attached: you see it right after this result.]"
				if question != "" {
					line += "\nLook for: " + question
				}
				return line
			}
			_ = os.Remove(f.Name())
		}
	}
	q := firstNonEmpty(question, "Describe what this web page shows, briefly.")
	vctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	ans, model, verr := deskDescribe(vctx, a.cfg, jpg, "This is a web page in a browser. "+q)
	if verr != nil {
		return fmt.Sprintf("\n[Note: visual description unavailable: %v]", verr)
	}
	return fmt.Sprintf("\n[Page view (%s)]:\n%s", model, ans)
}
