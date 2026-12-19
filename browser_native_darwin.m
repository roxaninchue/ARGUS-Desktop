//go:build darwin

#include "browser_follow_bottom.h"
#import "browser_native_darwin.h"

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <objc/runtime.h>
#include <stdlib.h>
#include <string.h>

extern void argusMacRunTask(uintptr_t id);
extern void argusMacTabChanged(int tabId, const char *uri, const char *title, int loading, int finished);
extern int  argusMacRegisterPopupTab(void *wv, void *parent);
extern void argusMacEvalDone(uintptr_t reqId, const char *result, const char *errMsg);
extern void argusMacPermission(int tabId, uintptr_t reqId, char *uri, int mic, int cam, int geo, int notify);
extern void argusMacSnapDone(uintptr_t reqId, const unsigned char *data, int length, const char *errMsg);
extern void argusMacVoiceKey(int kind);

static const void *kArgusTabIDKey = &kArgusTabIDKey;

@interface ArgusMacHostView : NSView
@property (nonatomic, assign) BOOL interactive;
@end

@implementation ArgusMacHostView
- (NSView *)hitTest:(NSPoint)point {
    if (!self.interactive) {
        return nil;
    }
    return [super hitTest:point];
}
@end

@interface ArgusMacWebDelegate : NSObject <WKNavigationDelegate, WKUIDelegate>
@end

static NSWindow            *g_macWin      = nil;
static ArgusMacHostView    *g_macHost     = nil;
static ArgusMacWebDelegate *g_macDelegate = nil;
static WKWebsiteDataStore  *g_macStore    = nil;
static NSMutableDictionary *g_macStores   = nil; /* profile key -> WKWebsiteDataStore of every other profile */
static WKWebView           *g_macActive   = nil;
static int                  g_macVisible  = 0;
static NSString            *g_macUA       = nil;
static NSMutableDictionary *g_macPermReqs = nil; /* id -> decision handler block, until Go answers */
static uintptr_t            g_macPermNext = 0; /* Safari's own UA (Go sets it): WKWebView's default names no browser */

void argus_mac_set_user_agent(const char *ua) {
    [g_macUA release];
    g_macUA = (ua && ua[0]) ? [[NSString alloc] initWithUTF8String:ua] : nil;
}

static void argus_mac_notify_tab(WKWebView *wv, int finished) {
    if (!wv) return;
    NSNumber *num = objc_getAssociatedObject(wv, kArgusTabIDKey);
    if (!num) return;
    int tabId = [num intValue];
    const char *uri = wv.URL.absoluteString ? wv.URL.absoluteString.UTF8String : "";
    const char *title = wv.title ? wv.title.UTF8String : "";
    int loading = wv.isLoading ? 1 : 0;
    argusMacTabChanged(tabId, uri, title, loading, finished);
}

static void argus_mac_wire_webview(WKWebView *wv, int tabId) {
    objc_setAssociatedObject(wv, kArgusTabIDKey, @(tabId), OBJC_ASSOCIATION_RETAIN_NONATOMIC);
    wv.navigationDelegate = g_macDelegate;
    wv.UIDelegate = g_macDelegate;
    wv.frame = g_macHost.bounds;
    wv.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    wv.allowsBackForwardNavigationGestures = YES;
    if (g_macUA) wv.customUserAgent = g_macUA;
    [wv addObserver:g_macDelegate forKeyPath:@"URL" options:NSKeyValueObservingOptionNew context:NULL];
    [wv addObserver:g_macDelegate forKeyPath:@"title" options:NSKeyValueObservingOptionNew context:NULL];
    [wv addObserver:g_macDelegate forKeyPath:@"loading" options:NSKeyValueObservingOptionNew context:NULL];
    [g_macHost addSubview:wv];
}

static void argus_mac_unwire_webview(WKWebView *wv) {
    if (!wv) return;
    @try {
        [wv removeObserver:g_macDelegate forKeyPath:@"URL"];
        [wv removeObserver:g_macDelegate forKeyPath:@"title"];
        [wv removeObserver:g_macDelegate forKeyPath:@"loading"];
    } @catch (NSException *ex) {
        (void)ex;
    }
    wv.navigationDelegate = nil;
    wv.UIDelegate = nil;
    [wv removeFromSuperview];
}

static void argus_mac_show_active(WKWebView *wv) {
    g_macActive = wv;
    for (NSView *sub in g_macHost.subviews) {
        [sub setHidden:(sub != wv)];
    }
    if (g_macVisible && wv && g_macWin) {
        [g_macWin makeFirstResponder:wv];
    }
}

@implementation ArgusMacWebDelegate

- (void)observeValueForKeyPath:(NSString *)keyPath ofObject:(id)object change:(NSDictionary *)change context:(void *)context {
    (void)keyPath; (void)change; (void)context;
    if ([object isKindOfClass:[WKWebView class]]) {
        argus_mac_notify_tab((WKWebView *)object, 0);
    }
}

- (void)webView:(WKWebView *)webView didStartProvisionalNavigation:(WKNavigation *)navigation {
    (void)navigation;
    argus_mac_notify_tab(webView, 0);
}

- (void)webView:(WKWebView *)webView didCommitNavigation:(WKNavigation *)navigation {
    (void)navigation;
    argus_mac_notify_tab(webView, 0);
}

- (void)webView:(WKWebView *)webView didFinishNavigation:(WKNavigation *)navigation {
    (void)navigation;
    argus_mac_notify_tab(webView, 1);
}

- (void)webView:(WKWebView *)webView didFailNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    (void)navigation; (void)error;
    argus_mac_notify_tab(webView, 1);
}

- (void)webView:(WKWebView *)webView didFailProvisionalNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    (void)navigation; (void)error;
    argus_mac_notify_tab(webView, 1);
}

/* A page asked for the camera or microphone (macOS 12+). Without this method WKWebView asked with its own sheet
 * every time and remembered nothing; now browser_permissions.go decides from the site's saved answer or shows
 * Argus's Allow / Block bar, and answers through argus_mac_permission_answer on the main queue. */
- (void)webView:(WKWebView *)webView requestMediaCapturePermissionForOrigin:(WKSecurityOrigin *)origin initiatedByFrame:(WKFrameInfo *)frame type:(WKMediaCaptureType)type decisionHandler:(void (^)(WKPermissionDecision))decisionHandler API_AVAILABLE(macos(12.0)) {
    (void)frame;
    NSNumber *num = objc_getAssociatedObject(webView, kArgusTabIDKey);
    (void)origin; /* kept per top-level page, as on Linux, so the bar names the site the user sees */
    NSString *o = webView.URL.absoluteString ? webView.URL.absoluteString : @"";
    if (!g_macPermReqs) g_macPermReqs = [[NSMutableDictionary alloc] init];
    uintptr_t rid = ++g_macPermNext;
    id h = [decisionHandler copy];
    [g_macPermReqs setObject:h forKey:@(rid)];
    [h release];
    int mic = (type == WKMediaCaptureTypeMicrophone || type == WKMediaCaptureTypeCameraAndMicrophone) ? 1 : 0;
    int cam = (type == WKMediaCaptureTypeCamera || type == WKMediaCaptureTypeCameraAndMicrophone) ? 1 : 0;
    argusMacPermission(num ? [num intValue] : 0, rid, (char *)o.UTF8String, mic, cam, 0, 0);
}

- (WKWebView *)webView:(WKWebView *)webView createWebViewWithConfiguration:(WKWebViewConfiguration *)configuration forNavigationAction:(WKNavigationAction *)navigationAction windowFeatures:(WKWindowFeatures *)windowFeatures {
    (void)webView; (void)navigationAction; (void)windowFeatures;
    if (!g_macHost) return nil;
    /* configuration is the opener's, data store included, so a popup stays in its opener's profile. */
    WKWebView *nw = [[WKWebView alloc] initWithFrame:g_macHost.bounds configuration:configuration];
    int tabId = argusMacRegisterPopupTab((void *)nw, (void *)webView);
    argus_mac_wire_webview(nw, tabId);
    argus_mac_show_active(nw);
    return nw;
}

@end

int argus_mac_available(void) {
    return (NSApp != nil && [NSApp isRunning]) ? 1 : 0;
}

void argus_mac_post(uintptr_t id) {
    dispatch_async(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            argusMacRunTask(id);
        }
    });
}

static NSWindow *argus_mac_find_window(void) {
    NSWindow *w = [NSApp mainWindow];
    if (w && w.contentView) return w;
    for (NSWindow *cand in [NSApp windows]) {
        if (cand.contentView && cand.canBecomeMainWindow) return cand;
    }
    for (NSWindow *cand in [NSApp windows]) {
        if (cand.contentView) return cand;
    }
    return nil;
}

/* Voice input's shortcut (Dec 2026): Cmd+Shift+M while a page has the keyboard reaches the Browser view, which can't
 * see keys a page gets. An AppKit key monitor reads it (never page script, so a page can't fake it), only when the
 * focused view is inside the browser's host. Escape is reported (to cancel a recording) and still goes to the page.
 * kind: 1 down, 0 up, 2 Escape. */
static id g_macVoiceMon = nil;
static BOOL g_macVoiceDown = NO;

static BOOL argus_mac_page_has_keys(NSEvent *ev) {
    if (!g_macHost || g_macHost.hidden) return NO;
    NSWindow *w = ev.window ? ev.window : g_macWin;
    id r = w.firstResponder;
    return [r isKindOfClass:[NSView class]] && [(NSView *)r isDescendantOf:g_macHost];
}

static void argus_mac_watch_voice_key(void) {
    if (g_macVoiceMon) return;
    g_macVoiceMon = [[NSEvent addLocalMonitorForEventsMatchingMask:(NSEventMaskKeyDown | NSEventMaskKeyUp) handler:^NSEvent *(NSEvent *ev) {
        BOOL up = ev.type == NSEventTypeKeyUp;
        if (up) {
            if (g_macVoiceDown && [ev.charactersIgnoringModifiers caseInsensitiveCompare:@"m"] == NSOrderedSame) {
                g_macVoiceDown = NO;
                argusMacVoiceKey(0);
                return nil;
            }
            return ev;
        }
        if (!argus_mac_page_has_keys(ev)) return ev;
        if (ev.keyCode == 53) { /* Escape */
            if (!ev.isARepeat) argusMacVoiceKey(2);
            return ev;
        }
        NSEventModifierFlags m = ev.modifierFlags & NSEventModifierFlagDeviceIndependentFlagsMask;
        NSEventModifierFlags want = NSEventModifierFlagCommand | NSEventModifierFlagShift;
        if ((m & (want | NSEventModifierFlagControl | NSEventModifierFlagOption)) == want &&
            [ev.charactersIgnoringModifiers caseInsensitiveCompare:@"m"] == NSOrderedSame) {
            if (!ev.isARepeat) {
                g_macVoiceDown = YES;
                argusMacVoiceKey(1);
            }
            return nil;
        }
        return ev;
    }] retain];
}

int argus_mac_init_host(void) {
    if (g_macHost != nil) return 1;
    NSWindow *win = argus_mac_find_window();
    if (!win || !win.contentView) return 0;

    g_macWin = win;
    g_macDelegate = [[ArgusMacWebDelegate alloc] init];
    g_macHost = [[ArgusMacHostView alloc] initWithFrame:NSMakeRect(0, 0, 1200, 760)];
    // Pages load light, as in Safari or Chrome by default, not in the app's dark look (browser_scheme.go).
    if (@available(macOS 10.14, *)) {
        const char *sch = getenv("ARGUS_BROWSER_SCHEME");
        if (!sch || (strcmp(sch, "auto") != 0 && strcmp(sch, "dark") != 0)) g_macHost.appearance = [NSAppearance appearanceNamed:NSAppearanceNameAqua];
        else if (strcmp(sch, "dark") == 0) g_macHost.appearance = [NSAppearance appearanceNamed:NSAppearanceNameDarkAqua];
    }
    g_macHost.interactive = YES;
    [g_macHost setHidden:YES];
    [win.contentView addSubview:g_macHost positioned:NSWindowAbove relativeTo:nil];
    argus_mac_watch_voice_key();

    if (@available(macOS 14.0, *)) {
        NSUUID *uid = [[NSUUID alloc] initWithUUIDString:@"A9605B20-47F2-4D4B-9C1E-73A6B2002801"];
        g_macStore = [[WKWebsiteDataStore dataStoreForIdentifier:uid] retain];
        [uid release];
    } else {
        g_macStore = [[WKWebsiteDataStore defaultDataStore] retain];
    }
    return 1;
}

/* Browser profiles (browser_profiles.go). Each profile other than the default has a WKWebsiteDataStore of its own,
 * so its cookies, local storage, IndexedDB, cache and service workers are kept apart from every other profile's:
 *   - a named profile, on macOS 14+: the persistent store with the identifier Go derives from its name, kept across
 *     restarts; before macOS 14 there is no second persistent store, so it is a non-persistent store kept while
 *     Argus runs (isolated, and its tabs share it, but its sign-ins go when Argus quits);
 *   - a throwaway profile: a non-persistent store, dropped with the profile's last tab.
 * Returns 1 when named profiles are kept across restarts here. */
int argus_mac_profiles_persist(void) {
    if (@available(macOS 14.0, *)) return 1;
    return 0;
}

static WKWebsiteDataStore *argus_mac_store_for(const char *key, const char *uuid, int ephemeral) {
    if (!key || !key[0]) return g_macStore;
    if (!g_macStores) g_macStores = [[NSMutableDictionary alloc] init];
    NSString *k = [NSString stringWithUTF8String:key];
    WKWebsiteDataStore *st = [g_macStores objectForKey:k];
    if (st) return st;
    if (!ephemeral && uuid && uuid[0]) {
        if (@available(macOS 14.0, *)) {
            NSUUID *uid = [[NSUUID alloc] initWithUUIDString:[NSString stringWithUTF8String:uuid]];
            if (uid) {
                st = [WKWebsiteDataStore dataStoreForIdentifier:uid];
                [uid release];
            }
        }
    }
    if (!st) st = [WKWebsiteDataStore nonPersistentDataStore];
    if (st) [g_macStores setObject:st forKey:k]; /* the dictionary keeps it */
    return st;
}

/* argus_mac_drop_profile forgets a profile's store (a throwaway profile's last tab closed): a non-persistent store's
 * data goes with it once no web view holds it. */
void argus_mac_drop_profile(const char *key) {
    if (!g_macStores || !key || !key[0]) return;
    [g_macStores removeObjectForKey:[NSString stringWithUTF8String:key]];
}

/* argus_mac_forget_profile deletes named profile key (browser_profiles_forget.go): its store is dropped and, on
 * macOS 14+, the persistent store with identifier uuid is removed with its cookies, storage and cache. WebKit
 * refuses to remove a store a web view still uses; the caller checked that no tab is in the profile. Returns 1 when
 * the removal was asked for. */
int argus_mac_forget_profile(const char *key, const char *uuid) {
    argus_mac_drop_profile(key);
    if (!uuid || !uuid[0]) return 0;
    if (@available(macOS 14.0, *)) {
        NSUUID *uid = [[NSUUID alloc] initWithUUIDString:[NSString stringWithUTF8String:uuid]];
        if (!uid) return 0;
        [WKWebsiteDataStore removeDataStoreForIdentifier:uid completionHandler:^(NSError *err) { (void)err; }];
        [uid release];
        return 1;
    }
    return 0;
}

void *argus_mac_new_tab(int tabId, const char *uri) {
    return argus_mac_new_tab_in(tabId, uri, NULL, NULL, 0, 1);
}

/* argus_mac_new_tab_in opens a tab in profile key (NULL or "" = the default); front = 0 leaves the tab in front. */
void *argus_mac_new_tab_in(int tabId, const char *uri, const char *key, const char *uuid, int ephemeral, int front) {
    if (!g_macHost) return NULL;
    WKWebViewConfiguration *cfg = [[WKWebViewConfiguration alloc] init];
    WKWebsiteDataStore *store = argus_mac_store_for(key, uuid, ephemeral);
    if (store) {
        cfg.websiteDataStore = store;
    }
    /* Media (Dec 2026): nothing here turns media off; WKWebView plays MSE, H.264/HEVC/AAC and FairPlay itself.
     * Element fullscreen is off by default, so YouTube's and Vimeo's fullscreen buttons did nothing. Popups
     * inherit this configuration (createWebViewWithConfiguration). */
    if (@available(macOS 12.3, *)) {
        cfg.preferences.elementFullscreenEnabled = YES;
    }
    {
        WKUserScript *us = [[WKUserScript alloc] initWithSource:@ARGUS_FOLLOW_BOTTOM_JS
            injectionTime:WKUserScriptInjectionTimeAtDocumentStart forMainFrameOnly:YES];
        [cfg.userContentController addUserScript:us];
        [us release];
    }
    WKWebView *wv = [[WKWebView alloc] initWithFrame:g_macHost.bounds configuration:cfg];
    [cfg release];
    WKWebView *was = g_macActive;
    argus_mac_wire_webview(wv, tabId);
    argus_mac_show_active((front || !was) ? wv : was);
    NSString *uStr = (uri && uri[0]) ? [NSString stringWithUTF8String:uri] : @"about:blank";
    NSURL *u = [NSURL URLWithString:uStr];
    if (u) {
        [wv loadRequest:[NSURLRequest requestWithURL:u]];
    }
    return (void *)wv;
}

void argus_mac_switch_tab(void *wv) {
    if (!g_macHost || !wv) return;
    argus_mac_show_active((WKWebView *)wv);
}

void argus_mac_destroy_tab(void *wv) {
    if (!wv) return;
    WKWebView *v = (WKWebView *)wv;
    if (g_macActive == v) g_macActive = nil;
    argus_mac_unwire_webview(v);
    [v release];
}

void argus_mac_set_bounds(int x, int y, int w, int h, int visible) {
    if (!g_macHost || !g_macWin || !g_macWin.contentView) return;
    g_macVisible = (visible && w > 0 && h > 0) ? 1 : 0;
    if (g_macVisible) {
        CGFloat ch = g_macWin.contentView.bounds.size.height;
        CGFloat fy = ch - (CGFloat)y - (CGFloat)h;
        [g_macHost setFrame:NSMakeRect((CGFloat)x, fy, (CGFloat)w, (CGFloat)h)];
        [g_macHost setHidden:NO];
    } else {
        [g_macHost setHidden:YES];
    }
}

void argus_mac_set_interactive(int on) {
    if (!g_macHost) return;
    g_macHost.interactive = on ? YES : NO;
}

void argus_mac_navigate(void *wv, const char *uri) {
    if (!wv || !uri) return;
    NSString *s = [NSString stringWithUTF8String:uri];
    NSURL *u = [NSURL URLWithString:s];
    if (u) {
        [(WKWebView *)wv loadRequest:[NSURLRequest requestWithURL:u]];
    }
}

void argus_mac_nav(void *wv, int op) {
    if (!wv) return;
    WKWebView *v = (WKWebView *)wv;
    switch (op) {
        case 1: if ([v canGoBack]) [v goBack]; break;
        case 2: if ([v canGoForward]) [v goForward]; break;
        case 3: [v reload]; break;
        case 4: [v stopLoading]; break;
    }
}

void argus_mac_eval(void *wv, const char *script, uintptr_t reqId) {
    if (!wv || !script) {
        argusMacEvalDone(reqId, NULL, "no active tab");
        return;
    }
    NSString *js = [NSString stringWithUTF8String:script];
    [(WKWebView *)wv evaluateJavaScript:js completionHandler:^(id result, NSError *error) {
        if (error != nil) {
            argusMacEvalDone(reqId, NULL, error.localizedDescription.UTF8String);
            return;
        }
        if (result == nil || [result isKindOfClass:[NSNull class]]) {
            argusMacEvalDone(reqId, "null", NULL);
            return;
        }
        NSString *s = [result isKindOfClass:[NSString class]] ? (NSString *)result : [result description];
        argusMacEvalDone(reqId, s.UTF8String, NULL);
    }];
}

void argus_mac_snapshot(void *wv, uintptr_t reqId) {
    if (!wv) {
        argusMacSnapDone(reqId, NULL, 0, "no active tab");
        return;
    }
    [(WKWebView *)wv takeSnapshotWithConfiguration:nil completionHandler:^(NSImage *img, NSError *error) {
        if (error != nil || img == nil) {
            const char *msg = error ? error.localizedDescription.UTF8String : "snapshot failed";
            argusMacSnapDone(reqId, NULL, 0, msg);
            return;
        }
        NSData *tiff = [img TIFFRepresentation];
        NSBitmapImageRep *rep = tiff ? [NSBitmapImageRep imageRepWithData:tiff] : nil;
        NSData *png = rep ? [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}] : nil;
        if (!png || png.length == 0) {
            argusMacSnapDone(reqId, NULL, 0, "png encode failed");
            return;
        }
        argusMacSnapDone(reqId, (const unsigned char *)png.bytes, (int)png.length, NULL);
    }];
}

void argus_mac_stop(void) {
    g_macVisible = 0;
    if (g_macHost) {
        [g_macHost setHidden:YES];
        NSArray *subs = [[g_macHost.subviews copy] autorelease];
        for (NSView *sub in subs) {
            if ([sub isKindOfClass:[WKWebView class]]) {
                argus_mac_unwire_webview((WKWebView *)sub);
                [sub release];
            }
        }
    }
    g_macActive = nil;
}

void argus_mac_permission_answer(uintptr_t reqId, int allow) {
    if (!g_macPermReqs) return;
    id h = [[g_macPermReqs objectForKey:@(reqId)] retain];
    if (!h) return;
    [g_macPermReqs removeObjectForKey:@(reqId)];
    if (@available(macOS 12.0, *)) {
        void (^handler)(WKPermissionDecision) = h;
        handler(allow ? WKPermissionDecisionGrant : WKPermissionDecisionDeny);
    }
    [h release];
}
