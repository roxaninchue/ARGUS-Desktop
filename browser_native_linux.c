//go:build linux && webkit2_41

#include "browser_follow_bottom.h"
#include "browser_native_linux.h"

#include <gtk/gtk.h>
#include <webkit2/webkit2.h>
#include <cairo.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <signal.h>

extern void argusWKRunTask(uintptr_t id);
extern void argusWKTabChanged(int tabId, const char *uri, const char *title, int loading, int finished);
extern int  argusWKRegisterPopupTab(void *wv, void *parent);
extern void argusWKEvalDone(uintptr_t reqId, const char *result, const char *errMsg);
extern void argusWKSnapDone(uintptr_t reqId, const unsigned char *data, int length, const char *errMsg);
extern void argusWKCrashed(int tabId, int reason, int retried);
extern void argusWKHostCrashed(int reason, int retried);
extern void argusWKVoiceKey(int kind);

typedef struct {
    GtkWindow        *win;
    GtkWidget        *overlay;
    GtkWidget        *stack;
    WebKitWebContext *ctx;
    int               bx, by, bw, bh;
    int               visible;
    GtkWidget        *content; /* the window's own content (Wails' webview box) */
    int               host_down; /* the app's page died and is reloading: the tab stack stays hidden until it's back */
} ArgusWKState;

static ArgusWKState g_wk = {0};

/* Safe graphics (Dec 2026): after a WebKitWebProcess crash (often the GPU / video path on some Linux
 * drivers) every tab runs with hardware acceleration off. Go turns it on at start when an earlier run
 * crashed (browser-webkit/safe-graphics). */
static int g_wk_safe = 0;

/* No audio sink (0.33.1): GStreamer has no autoaudiosink here, and WebKit aborts its web process
 * (RELEASE_ASSERT in createAudioSink) the moment a page plays audio or video. Go turns this on before
 * the first tab when the sink is missing: media and Web Audio off, so pages render instead of dying. */
static int g_wk_no_media = 0;
void argus_wk_set_no_media(int on) { g_wk_no_media = on ? 1 : 0; }

/* The user agent every tab sends (Go sets it before the first tab: a Safari-style UA, or ARGUS_BROWSER_UA). */
static char *g_wk_ua = NULL;
void argus_wk_set_user_agent(const char *ua) {
    g_free(g_wk_ua);
    g_wk_ua = (ua && ua[0]) ? g_strdup(ua) : NULL;
}

static gboolean argus_wk_idle_cb(gpointer data) {
    argusWKRunTask((uintptr_t)data);
    return G_SOURCE_REMOVE;
}

void argus_wk_post(uintptr_t id) {
    g_idle_add(argus_wk_idle_cb, (gpointer)id);
}

int argus_wk_gtk_running(void) {
    return gtk_main_level() > 0 ? 1 : 0;
}

static GtkWidget *argus_wk_find_named(GtkWidget *w, const char *name) {
    if (!w) return NULL;
    const char *n = gtk_widget_get_name(w);
    if (n && strcmp(n, name) == 0) return w;
    if (GTK_IS_CONTAINER(w)) {
        GList *kids = gtk_container_get_children(GTK_CONTAINER(w));
        GtkWidget *found = NULL;
        for (GList *l = kids; l != NULL && !found; l = l->next) {
            found = argus_wk_find_named(GTK_WIDGET(l->data), name);
        }
        g_list_free(kids);
        return found;
    }
    return NULL;
}

static GtkWindow *argus_wk_find_main_window(void) {
    GList *tops = gtk_window_list_toplevels();
    GtkWindow *fallback = NULL;
    GtkWindow *best = NULL;
    for (GList *l = tops; l != NULL; l = l->next) {
        if (!GTK_IS_WINDOW(l->data)) continue;
        GtkWindow *w = GTK_WINDOW(l->data);
        if (argus_wk_find_named(GTK_WIDGET(w), "webview-box") != NULL) {
            best = w;
            break;
        }
        if (gtk_widget_get_visible(GTK_WIDGET(w)) && fallback == NULL) {
            fallback = w;
        }
    }
    if (!best) best = fallback;
    g_list_free(tops);
    return best;
}

static GtkWidget *argus_wk_find_host_view(GtkWidget *w);
static void argus_wk_on_host_terminated(WebKitWebView *wv, WebKitWebProcessTerminationReason reason, gpointer data);
static void argus_wk_on_host_load(WebKitWebView *wv, WebKitLoadEvent ev, gpointer data);

/* A click on the app's own page takes the keyboard back (Dec 2026). The page stayed clickable but typing went
   nowhere once the native browser view had held the GTK focus (a tab the agent opened grabs it) and was then hidden
   or left behind another window: GTK kept the focus in the browser view, so the chat box got the caret and none
   of the keys. */
static gboolean argus_wk_host_press(GtkWidget *w, GdkEvent *e, gpointer data) {
    (void)e;
    (void)data;
    if (!gtk_widget_has_focus(w)) gtk_widget_grab_focus(w);
    return FALSE;
}

/* argus_wk_give_back_focus hands the keyboard to the app's page when it sits in the browser view. */
static void argus_wk_give_back_focus(void) {
    if (!g_wk.win || !g_wk.stack) return;
    GtkWidget *f = gtk_window_get_focus(g_wk.win);
    if (!f || (f != g_wk.stack && !gtk_widget_is_ancestor(f, g_wk.stack))) return;
    GtkWidget *host = argus_wk_find_host_view(g_wk.content);
    if (host) gtk_widget_grab_focus(host);
}

static gboolean argus_wk_child_pos(GtkOverlay *ov, GtkWidget *widget, GdkRectangle *alloc, gpointer data) {
    (void)ov;
    (void)data;
    if (widget != g_wk.stack) return FALSE;
    alloc->x = g_wk.bx;
    alloc->y = g_wk.by;
    alloc->width = g_wk.bw > 0 ? g_wk.bw : 1;
    alloc->height = g_wk.bh > 0 ? g_wk.bh : 1;
    return TRUE;
}

/* Page colour scheme (Dec 2026). WebKitGTK has no per-view colour scheme: every view, the app's own included, tells
   pages "prefers dark" when GTK's settings say so (gtk-application-prefer-dark-theme, a theme named *-dark, or
   GTK_THEME=...:dark). On a dark desktop a chat app and every other site loaded black in Argus's browser and light in
   Chrome, and a desktop settings daemon setting prefer-dark again brought it back on the next tab. Pages now load
   light as in Chrome (browser_scheme.go; ARGUS_BROWSER_SCHEME=dark|auto opts out), and the app's own "System"
   theme follows what the desktop said before this (argus_scheme_was_dark, App.SystemDark). */
static int g_scheme_light = 0, g_scheme_was_dark = -1, g_scheme_busy = 0;
static int argus_name_dark(const char *n) {
    return n && (g_str_has_suffix(n, "-dark") || g_str_has_suffix(n, "-Dark") || g_str_has_suffix(n, ":dark"));
}
static void argus_scheme_apply(GtkSettings *gs) {
    if (!gs || g_scheme_busy) return;
    g_scheme_busy = 1;
    gboolean pd = FALSE; gchar *name = NULL;
    g_object_get(gs, "gtk-application-prefer-dark-theme", &pd, "gtk-theme-name", &name, NULL);
    int dark = pd || argus_name_dark(name) || argus_name_dark(g_getenv("GTK_THEME"));
    if (g_scheme_was_dark < 0 || dark) g_scheme_was_dark = dark;
    if (g_scheme_light) {
        if (pd) g_object_set(gs, "gtk-application-prefer-dark-theme", FALSE, NULL);
        if (argus_name_dark(name)) {
            gchar *light = g_strndup(name, strlen(name) - 5);
            g_object_set(gs, "gtk-theme-name", light, NULL);
            g_free(light);
        }
        if (argus_name_dark(g_getenv("GTK_THEME"))) g_unsetenv("GTK_THEME");
    }
    g_free(name);
    g_scheme_busy = 0;
}
static void argus_scheme_changed(GObject *o, GParamSpec *ps, gpointer d) { argus_scheme_apply(GTK_SETTINGS(o)); }
/* argus_scheme_light: light = 1 makes pages load light from now on. Returns whether the desktop asked for dark. */
int argus_scheme_light(int light) {
    GtkSettings *gs = gtk_settings_get_default();
    if (!gs) return g_scheme_was_dark > 0;
    static int hooked = 0;
    if (light) g_scheme_light = 1;
    if (!hooked) {
        hooked = 1;
        g_signal_connect(gs, "notify::gtk-application-prefer-dark-theme", G_CALLBACK(argus_scheme_changed), NULL);
        g_signal_connect(gs, "notify::gtk-theme-name", G_CALLBACK(argus_scheme_changed), NULL);
    }
    argus_scheme_apply(gs);
    return g_scheme_was_dark > 0;
}

int argus_wk_init_host(const char *data_dir, const char *cache_dir, const char *cookies_path) {
    if (g_wk.stack != NULL && g_wk.ctx != NULL) return 1;
    GtkWindow *win = argus_wk_find_main_window();
    if (!win) return 0;

    GtkWidget *child = gtk_bin_get_child(GTK_BIN(win));
    if (!child) return 0;

    g_wk.win = win;
    g_wk.content = child;
    g_object_ref(child);
    gtk_container_remove(GTK_CONTAINER(win), child);

    g_wk.overlay = gtk_overlay_new();
    gtk_widget_set_hexpand(g_wk.overlay, TRUE);
    gtk_widget_set_vexpand(g_wk.overlay, TRUE);
    gtk_container_add(GTK_CONTAINER(g_wk.overlay), child);
    g_object_unref(child);
    gtk_container_add(GTK_CONTAINER(win), g_wk.overlay);

    g_wk.stack = gtk_stack_new();
    gtk_stack_set_transition_type(GTK_STACK(g_wk.stack), GTK_STACK_TRANSITION_TYPE_NONE);
    gtk_stack_set_homogeneous(GTK_STACK(g_wk.stack), FALSE);
    gtk_widget_set_halign(g_wk.stack, GTK_ALIGN_FILL);
    gtk_widget_set_valign(g_wk.stack, GTK_ALIGN_FILL);
    gtk_overlay_add_overlay(GTK_OVERLAY(g_wk.overlay), g_wk.stack);
    g_signal_connect(g_wk.overlay, "get-child-position", G_CALLBACK(argus_wk_child_pos), NULL);

    gtk_widget_show(g_wk.overlay);
    gtk_widget_hide(g_wk.stack);
    GtkWidget *host = argus_wk_find_host_view(child);
    if (host) {
        g_signal_connect(host, "button-press-event", G_CALLBACK(argus_wk_host_press), NULL);
        g_signal_connect(host, "web-process-terminated", G_CALLBACK(argus_wk_on_host_terminated), NULL);
        g_signal_connect(host, "load-changed", G_CALLBACK(argus_wk_on_host_load), NULL);
    }

    WebKitWebsiteDataManager *mgr = webkit_website_data_manager_new(
        "base-data-directory", data_dir,
        "base-cache-directory", cache_dir,
        NULL
    );
    WebKitCookieManager *cm = webkit_website_data_manager_get_cookie_manager(mgr);
    if (cm && cookies_path && cookies_path[0]) {
        webkit_cookie_manager_set_persistent_storage(cm, cookies_path, WEBKIT_COOKIE_PERSISTENT_STORAGE_SQLITE);
        webkit_cookie_manager_set_accept_policy(cm, WEBKIT_COOKIE_POLICY_ACCEPT_ALWAYS);
    }
    g_wk.ctx = webkit_web_context_new_with_website_data_manager(mgr);
    g_object_unref(mgr);
    return 1;
}

/* Web media and graphics for parity with a desktop browser (Dec 2026): MSE (YouTube's player), EME (ClearKey;
 * WebKitGTK has no Widevine, so Netflix-style DRM still fails and the view offers the system browser), WebGL,
 * media capabilities, fullscreen video, getUserMedia and WebRTC. Hardware acceleration follows WebKit's own
 * default (ALWAYS since 2.38, ON_DEMAND before) and is NEVER only in safe graphics, after a page crashed the
 * web process. With no audio sink and no mixer to stand in (g_wk_no_media), media and Web Audio stay off. */
static void argus_wk_configure_view(WebKitWebView *wv) {
    WebKitSettings *s = webkit_web_view_get_settings(wv);
    if (s) {
        webkit_settings_set_enable_javascript(s, TRUE);
        webkit_settings_set_enable_smooth_scrolling(s, TRUE);
        webkit_settings_set_enable_developer_extras(s, TRUE);
        webkit_settings_set_javascript_can_open_windows_automatically(s, FALSE);
        if (g_wk_ua) webkit_settings_set_user_agent(s, g_wk_ua);
        /* WebGL off in safe graphics (Dec 2026): after a crash, an animated WebGL wallpaper (hark.com) on Intel UHD 620
         * was the page in front when the app's own page died too. Drawn in software it gains nothing anyway. */
        webkit_settings_set_enable_webgl(s, g_wk_safe ? FALSE : TRUE);
        webkit_settings_set_enable_media(s, TRUE);
        webkit_settings_set_enable_webaudio(s, TRUE);
        webkit_settings_set_enable_mediasource(s, TRUE);
        webkit_settings_set_enable_encrypted_media(s, TRUE);
        webkit_settings_set_enable_media_capabilities(s, TRUE);
        webkit_settings_set_enable_fullscreen(s, TRUE);
        webkit_settings_set_enable_media_stream(s, TRUE);
#if WEBKIT_CHECK_VERSION(2, 38, 0)
        webkit_settings_set_enable_webrtc(s, TRUE);
#endif
        if (g_wk_safe) {
            webkit_settings_set_hardware_acceleration_policy(s, WEBKIT_HARDWARE_ACCELERATION_POLICY_NEVER);
        } else {
#if WEBKIT_CHECK_VERSION(2, 38, 0)
            webkit_settings_set_hardware_acceleration_policy(s, WEBKIT_HARDWARE_ACCELERATION_POLICY_ALWAYS);
#else
            webkit_settings_set_hardware_acceleration_policy(s, WEBKIT_HARDWARE_ACCELERATION_POLICY_ON_DEMAND);
#endif
        }
        if (g_wk_no_media) {
            webkit_settings_set_enable_media(s, FALSE);
            webkit_settings_set_enable_webaudio(s, FALSE);
            webkit_settings_set_enable_mediasource(s, FALSE);
            webkit_settings_set_enable_encrypted_media(s, FALSE);
        }
    }
}

/* A page asked for something only the user can grant. EME's key-system request (navigator.requestMediaKeySystemAccess)
 * is allowed, as Chrome does without asking; WebKit would otherwise deny it and every EME page fails.
 * Camera, microphone, location and notifications go to Go (browser_permissions.go): a saved answer for the site
 * settles it at once, otherwise the Browser view shows an Allow / Block bar and Go answers later through
 * argus_wk_permission_answer, on this thread. Until Dec 2026 these were all denied without a word, so a page's
 * mic button only said "Microphone access is blocked" and there was nowhere to allow it.
 * Device info (enumerateDevices labels) follows the site's camera/microphone answer, as in Chrome. */
extern void argusWKPermission(int tabId, uintptr_t reqId, char *uri, int mic, int cam, int geo, int notify);
extern int  argusWKMediaAllowed(char *uri);

static GHashTable *g_wk_perm_reqs = NULL; /* id -> WebKitPermissionRequest* (a ref we hold until answered) */
static uintptr_t   g_wk_perm_next = 0;

void argus_wk_permission_answer(uintptr_t id, int allow) {
    if (!g_wk_perm_reqs) return;
    gpointer req = NULL;
    if (!g_hash_table_steal_extended(g_wk_perm_reqs, (gconstpointer)id, NULL, &req) || !req) return;
    if (allow) webkit_permission_request_allow(WEBKIT_PERMISSION_REQUEST(req));
    else webkit_permission_request_deny(WEBKIT_PERMISSION_REQUEST(req));
    g_object_unref(req);
}

static gboolean argus_wk_on_permission(WebKitWebView *wv, WebKitPermissionRequest *req, gpointer data) {
    (void)data;
#if WEBKIT_CHECK_VERSION(2, 32, 0)
    if (WEBKIT_IS_MEDIA_KEY_SYSTEM_PERMISSION_REQUEST(req)) {
        webkit_permission_request_allow(req);
        return TRUE;
    }
#endif
    const char *uri = webkit_web_view_get_uri(wv);
    char *u = (char *)(uri ? uri : "");
#if WEBKIT_CHECK_VERSION(2, 24, 0)
    if (WEBKIT_IS_DEVICE_INFO_PERMISSION_REQUEST(req)) {
        if (argusWKMediaAllowed(u)) webkit_permission_request_allow(req);
        else webkit_permission_request_deny(req);
        return TRUE;
    }
#endif
    int mic = 0, cam = 0, geo = 0, notify = 0;
    if (WEBKIT_IS_USER_MEDIA_PERMISSION_REQUEST(req)) {
        WebKitUserMediaPermissionRequest *m = WEBKIT_USER_MEDIA_PERMISSION_REQUEST(req);
        mic = webkit_user_media_permission_is_for_audio_device(m) ? 1 : 0;
        cam = webkit_user_media_permission_is_for_video_device(m) ? 1 : 0;
#if WEBKIT_CHECK_VERSION(2, 34, 0)
        /* getDisplayMedia (screen sharing) isn't offered yet: deny rather than call it a camera. */
        if (webkit_user_media_permission_is_for_display_device(m)) {
            webkit_permission_request_deny(req);
            return TRUE;
        }
#endif
    } else if (WEBKIT_IS_GEOLOCATION_PERMISSION_REQUEST(req)) {
        geo = 1;
    } else if (WEBKIT_IS_NOTIFICATION_PERMISSION_REQUEST(req)) {
        notify = 1;
    } else {
        return FALSE; /* anything else keeps WebKit's default */
    }
    if (!mic && !cam && !geo && !notify) {
        webkit_permission_request_deny(req);
        return TRUE;
    }
    if (!g_wk_perm_reqs) g_wk_perm_reqs = g_hash_table_new(g_direct_hash, g_direct_equal);
    uintptr_t id = ++g_wk_perm_next;
    g_hash_table_insert(g_wk_perm_reqs, (gpointer)id, g_object_ref(req));
    int tabId = GPOINTER_TO_INT(g_object_get_data(G_OBJECT(wv), "argus-tab-id"));
    argusWKPermission(tabId, id, u, mic, cam, geo, notify);
    return TRUE;
}

static void argus_wk_notify_state(WebKitWebView *wv, int finished) {
    int tabId = GPOINTER_TO_INT(g_object_get_data(G_OBJECT(wv), "argus-tab-id"));
    if (tabId <= 0) return;
    const char *uri = webkit_web_view_get_uri(wv);
    const char *title = webkit_web_view_get_title(wv);
    int loading = webkit_web_view_is_loading(wv) ? 1 : 0;
    argusWKTabChanged(tabId, uri ? uri : "", title ? title : "", loading, finished);
}

static void argus_wk_on_notify(GObject *obj, GParamSpec *pspec, gpointer data) {
    (void)pspec;
    (void)data;
    argus_wk_notify_state(WEBKIT_WEB_VIEW(obj), 0);
}

static void argus_wk_on_load_changed(WebKitWebView *wv, WebKitLoadEvent ev, gpointer data) {
    (void)data;
    argus_wk_notify_state(wv, ev == WEBKIT_LOAD_FINISHED ? 1 : 0);
}

static GtkWidget *argus_wk_on_create(WebKitWebView *parent, WebKitNavigationAction *action, gpointer data);

void argus_wk_set_safe(int on) {
    g_wk_safe = on ? 1 : 0;
    if (!g_wk_safe || !g_wk.stack) return;
    GList *kids = gtk_container_get_children(GTK_CONTAINER(g_wk.stack));
    for (GList *l = kids; l != NULL; l = l->next) {
        if (!WEBKIT_IS_WEB_VIEW(l->data)) continue;
        WebKitSettings *s = webkit_web_view_get_settings(WEBKIT_WEB_VIEW(l->data));
        if (s) {
            webkit_settings_set_hardware_acceleration_policy(s, WEBKIT_HARDWARE_ACCELERATION_POLICY_NEVER);
            webkit_settings_set_enable_webgl(s, FALSE);
        }
    }
    g_list_free(kids);
}

static gboolean argus_wk_reload_later(gpointer data) {
    GObject *obj = G_OBJECT(data);
    if (WEBKIT_IS_WEB_VIEW(obj) && gtk_widget_get_parent(GTK_WIDGET(obj)) != NULL) {
        webkit_web_view_reload(WEBKIT_WEB_VIEW(obj));
    }
    g_object_unref(obj);
    return G_SOURCE_REMOVE;
}

/* The page's web process died: a crash (black page) or the memory limit. Switch to safe graphics,
 * reload the page (at most twice a minute per tab, so a page that always crashes doesn't loop) and
 * tell Go so the view can say what happened. */
static void argus_wk_on_terminated(WebKitWebView *wv, WebKitWebProcessTerminationReason reason, gpointer data) {
    (void)data;
#if WEBKIT_CHECK_VERSION(2, 34, 0)
    if (reason == WEBKIT_WEB_PROCESS_TERMINATED_BY_API) return;
#endif
    int tabId = GPOINTER_TO_INT(g_object_get_data(G_OBJECT(wv), "argus-tab-id"));
    int nowS = (int)(g_get_monotonic_time() / G_USEC_PER_SEC);
    int lastS = GPOINTER_TO_INT(g_object_get_data(G_OBJECT(wv), "argus-crash-at"));
    int n = GPOINTER_TO_INT(g_object_get_data(G_OBJECT(wv), "argus-crash-n"));
    if (lastS == 0 || nowS - lastS > 60) n = 0;
    n++;
    g_object_set_data(G_OBJECT(wv), "argus-crash-at", GINT_TO_POINTER(nowS > 0 ? nowS : 1));
    g_object_set_data(G_OBJECT(wv), "argus-crash-n", GINT_TO_POINTER(n));
    /* Dec 2026: the first crash turns acceleration off for the crashed tab only; every other view (the app's page
     * included) stayed in software for the rest of the session before, and a long chat painted in software pinned a
     * core. A second crash within the minute turns safe graphics on for every view. */
    WebKitSettings *cs = webkit_web_view_get_settings(wv);
    if (cs) webkit_settings_set_hardware_acceleration_policy(cs, WEBKIT_HARDWARE_ACCELERATION_POLICY_NEVER);
    if (n >= 2) argus_wk_set_safe(1);
    int retry = n <= 2;
    if (retry) g_timeout_add(400, argus_wk_reload_later, g_object_ref(wv));
    if (tabId > 0) argusWKCrashed(tabId, (int)reason, retry);
}

/* The app's own page died (Dec 2026). Live on Linux: 3 sub-agents switching between 6 tabs, and the whole Argus window
 * went black except the browser tab. The app's page is Wails' WebKitWebView in its own web process; when that process
 * was killed (memory limit or a GPU fault with many tabs drawing at once) nothing reloaded it, so only our native tab
 * stack, a separate layer on top, was still drawn. Now: hide the tab stack (the page that places it is gone), switch
 * every view to safe graphics, the app's page included, and reload the app's page (at most 3 times a minute, so a
 * page that always dies doesn't loop). Go is told so it can log it and say what happened once the page is back. */
static gboolean argus_wk_host_reload_later(gpointer data) {
    GObject *obj = G_OBJECT(data);
    if (WEBKIT_IS_WEB_VIEW(obj)) webkit_web_view_reload(WEBKIT_WEB_VIEW(obj));
    g_object_unref(obj);
    return G_SOURCE_REMOVE;
}

/* 15 Dec 2026: after that reload the browser stayed black. The stack was hidden and only a set_bounds with
 * visible=1 brings it back, but Go dropped the reloaded page's calls (its seq starts again, browser_app.go). Now Go
 * is told to apply them (browserBoundsReset), and host_down keeps the stack hidden from the crash until the reloaded
 * page has committed, so a call the dead page still had queued can't show the tabs over a blank window. The first
 * set_bounds(visible) after that, i.e. Go saying the Browser view is up again, shows the stack. */
static void argus_wk_host_gone(void) {
    g_wk.host_down = 1;
    g_wk.visible = 0;
    if (g_wk.stack) gtk_widget_hide(g_wk.stack);
}

static void argus_wk_on_host_load(WebKitWebView *wv, WebKitLoadEvent ev, gpointer data) {
    (void)wv;
    (void)data;
    if (ev == WEBKIT_LOAD_COMMITTED) g_wk.host_down = 0;
}

static void argus_wk_on_host_terminated(WebKitWebView *wv, WebKitWebProcessTerminationReason reason, gpointer data) {
    (void)data;
#if WEBKIT_CHECK_VERSION(2, 34, 0)
    if (reason == WEBKIT_WEB_PROCESS_TERMINATED_BY_API) return;
#endif
    int nowS = (int)(g_get_monotonic_time() / G_USEC_PER_SEC);
    int lastS = GPOINTER_TO_INT(g_object_get_data(G_OBJECT(wv), "argus-crash-at"));
    int n = GPOINTER_TO_INT(g_object_get_data(G_OBJECT(wv), "argus-crash-n"));
    if (lastS == 0 || nowS - lastS > 60) n = 0;
    n++;
    g_object_set_data(G_OBJECT(wv), "argus-crash-at", GINT_TO_POINTER(nowS > 0 ? nowS : 1));
    g_object_set_data(G_OBJECT(wv), "argus-crash-n", GINT_TO_POINTER(n));
    /* The page that places the tab stack is gone: hide it until the reloaded page sends its bounds again. */
    argus_wk_host_gone();
    /* Dec 2026: the first crash reloads the app's page with acceleration kept. Painting the chat in software after
     * one crash pinned a core and froze the chat pane for the rest of the session. A second crash within the minute
     * turns safe graphics on for every view, the app's page included. */
    if (n >= 2) {
        argus_wk_set_safe(1);
        WebKitSettings *s = webkit_web_view_get_settings(wv);
        if (s) webkit_settings_set_hardware_acceleration_policy(s, WEBKIT_HARDWARE_ACCELERATION_POLICY_NEVER);
    }
    int retry = n <= 3;
    if (retry) g_timeout_add(300, argus_wk_host_reload_later, g_object_ref(wv));
    argusWKHostCrashed((int)reason, retry);
}

/* Voice input's shortcut (Dec 2026): Ctrl+Shift+M while a page has the keyboard reaches the Browser view, which can't
 * see keys the page gets. It is read from GTK's own key events, never page script, so a page can't fake it. Escape is
 * reported (to cancel a recording) and still goes to the page. A held key repeats as presses only (GDK turns on
 * detectable auto-repeat); the view ignores a press while the key is already down. */
static gboolean argus_wk_on_key(GtkWidget *w, GdkEventKey *ev, gpointer data) {
    (void)w; (void)data;
    guint mods = ev->state & gtk_accelerator_get_default_mod_mask();
    int up = ev->type == GDK_KEY_RELEASE;
    if (ev->keyval == GDK_KEY_Escape) {
        if (!up) argusWKVoiceKey(2);
        return FALSE;
    }
    static int voice_down = 0; /* the release of M ends hold to talk even when Ctrl or Shift was let go first */
    if (ev->keyval != GDK_KEY_m && ev->keyval != GDK_KEY_M) return FALSE;
    if (up) {
        if (!voice_down) return FALSE;
        voice_down = 0;
        argusWKVoiceKey(0);
        return TRUE;
    }
    if (mods != (GDK_CONTROL_MASK | GDK_SHIFT_MASK)) return FALSE;
    voice_down = 1;
    argusWKVoiceKey(1);
    return TRUE;
}

static void argus_wk_wire_view(WebKitWebView *wv, int tabId) {
    g_object_set_data(G_OBJECT(wv), "argus-tab-id", GINT_TO_POINTER(tabId));
    argus_wk_configure_view(wv);
    {
        WebKitUserContentManager *ucm = webkit_web_view_get_user_content_manager(wv);
        if (ucm && !g_object_get_data(G_OBJECT(ucm), "argus-follow")) {
            WebKitUserScript *us = webkit_user_script_new(ARGUS_FOLLOW_BOTTOM_JS, WEBKIT_USER_CONTENT_INJECT_TOP_FRAME,
                WEBKIT_USER_SCRIPT_INJECT_AT_DOCUMENT_START, NULL, NULL);
            webkit_user_content_manager_add_script(ucm, us);
            webkit_user_script_unref(us);
            g_object_set_data(G_OBJECT(ucm), "argus-follow", GINT_TO_POINTER(1));
        }
    }
    g_signal_connect(wv, "notify::uri", G_CALLBACK(argus_wk_on_notify), NULL);
    g_signal_connect(wv, "notify::title", G_CALLBACK(argus_wk_on_notify), NULL);
    g_signal_connect(wv, "notify::is-loading", G_CALLBACK(argus_wk_on_notify), NULL);
    g_signal_connect(wv, "load-changed", G_CALLBACK(argus_wk_on_load_changed), NULL);
    g_signal_connect(wv, "create", G_CALLBACK(argus_wk_on_create), NULL);
    g_signal_connect(wv, "web-process-terminated", G_CALLBACK(argus_wk_on_terminated), NULL);
    g_signal_connect(wv, "permission-request", G_CALLBACK(argus_wk_on_permission), NULL);
    g_signal_connect(wv, "key-press-event", G_CALLBACK(argus_wk_on_key), NULL);
    g_signal_connect(wv, "key-release-event", G_CALLBACK(argus_wk_on_key), NULL);
    char name[32];
    snprintf(name, sizeof(name), "t%d", tabId);
    gtk_stack_add_named(GTK_STACK(g_wk.stack), GTK_WIDGET(wv), name);
    gtk_widget_show(GTK_WIDGET(wv));
}

static GtkWidget *argus_wk_on_create(WebKitWebView *parent, WebKitNavigationAction *action, gpointer data) {
    (void)action;
    (void)data;
    if (!g_wk.stack) return NULL;
    WebKitWebView *nw = WEBKIT_WEB_VIEW(webkit_web_view_new_with_related_view(parent));
    int tabId = argusWKRegisterPopupTab((void *)nw, (void *)parent);
    argus_wk_wire_view(nw, tabId);
    /* A popup comes to the front only from the tab in front: one opened by a browser task's tab behind it stays
       behind with it (browser_tasktabs.go). */
    if (gtk_stack_get_visible_child(GTK_STACK(g_wk.stack)) == GTK_WIDGET(parent)) {
        gtk_stack_set_visible_child(GTK_STACK(g_wk.stack), GTK_WIDGET(nw));
    }
    return GTK_WIDGET(nw);
}

void *argus_wk_new_tab(int tabId, const char *uri) {
    return argus_wk_new_tab_at(tabId, uri, 1);
}

/* argus_wk_new_tab_at opens a tab in the default profile; front = 0 leaves the tab in front where it is (a browser
 * task's own tab). */
void *argus_wk_new_tab_at(int tabId, const char *uri, int front) {
    return argus_wk_new_tab_in(NULL, tabId, uri, front);
}

/* Browser profiles (browser_profiles.go). A profile other than the default is a WebKitWebContext of its own: a
 * persistent one with its own WebKitWebsiteDataManager (its own data, cache and cookie database under the profile's
 * folder), or an ephemeral one that keeps everything in memory. WebKit gives each data manager its own network
 * session, so cookies, local storage, IndexedDB, service workers, cache and HSTS are never shared between profiles.
 * Popups (webkit_web_view_new_with_related_view) stay in their opener's context, so in its profile. The returned
 * reference is the caller's; argus_wk_free_ctx drops it once the profile's last tab is gone. */
void *argus_wk_profile_ctx(const char *data_dir, const char *cache_dir, const char *cookies_path, int ephemeral) {
    WebKitWebContext *ctx = NULL;
    if (ephemeral) {
        ctx = webkit_web_context_new_ephemeral();
    } else {
        if (!data_dir || !data_dir[0] || !cache_dir || !cache_dir[0]) return NULL;
        WebKitWebsiteDataManager *mgr = webkit_website_data_manager_new(
            "base-data-directory", data_dir,
            "base-cache-directory", cache_dir,
            NULL
        );
        WebKitCookieManager *cm = webkit_website_data_manager_get_cookie_manager(mgr);
        if (cm && cookies_path && cookies_path[0]) {
            webkit_cookie_manager_set_persistent_storage(cm, cookies_path, WEBKIT_COOKIE_PERSISTENT_STORAGE_SQLITE);
        }
        ctx = webkit_web_context_new_with_website_data_manager(mgr);
        g_object_unref(mgr);
    }
    if (ctx) {
        WebKitCookieManager *cm = webkit_web_context_get_cookie_manager(ctx);
        if (cm) webkit_cookie_manager_set_accept_policy(cm, WEBKIT_COOKIE_POLICY_ACCEPT_ALWAYS);
    }
    return (void *)ctx;
}

void argus_wk_free_ctx(void *ctx) {
    if (ctx && WEBKIT_IS_WEB_CONTEXT(ctx)) g_object_unref(G_OBJECT(ctx));
}

/* argus_wk_new_tab_in opens a tab in context ctx (NULL = the default profile's). */
void *argus_wk_new_tab_in(void *ctx, int tabId, const char *uri, int front) {
    if (!g_wk.stack || !g_wk.ctx) return NULL;
    WebKitWebContext *c = ctx ? WEBKIT_WEB_CONTEXT(ctx) : g_wk.ctx;
    GtkWidget *was = gtk_stack_get_visible_child(GTK_STACK(g_wk.stack));
    WebKitWebView *wv = WEBKIT_WEB_VIEW(webkit_web_view_new_with_context(c));
    argus_wk_wire_view(wv, tabId);
    if (front || !was) {
        gtk_stack_set_visible_child(GTK_STACK(g_wk.stack), GTK_WIDGET(wv));
    } else {
        gtk_stack_set_visible_child(GTK_STACK(g_wk.stack), was);
    }
    if (uri && uri[0]) {
        webkit_web_view_load_uri(wv, uri);
    } else {
        webkit_web_view_load_uri(wv, "about:blank");
    }
    return (void *)wv;
}

void argus_wk_switch_tab(void *wv) {
    if (!g_wk.stack || !wv) return;
    gtk_stack_set_visible_child(GTK_STACK(g_wk.stack), GTK_WIDGET(wv));
    if (g_wk.visible) {
        gtk_widget_grab_focus(GTK_WIDGET(wv));
    }
}

void argus_wk_destroy_tab(void *wv) {
    if (!g_wk.stack || !wv) return;
    gtk_container_remove(GTK_CONTAINER(g_wk.stack), GTK_WIDGET(wv));
}

/* The app's own WebKitWebView (Wails'), the first one under the window's content. Ours live in g_wk.stack,
   which is a sibling of the content, so they are never found here. */
static GtkWidget *argus_wk_find_host_view(GtkWidget *w) {
    if (!w) return NULL;
    if (WEBKIT_IS_WEB_VIEW(w)) return w;
    if (GTK_IS_CONTAINER(w)) {
        GList *kids = gtk_container_get_children(GTK_CONTAINER(w));
        GtkWidget *found = NULL;
        for (GList *l = kids; l != NULL && !found; l = l->next) {
            found = argus_wk_find_host_view(GTK_WIDGET(l->data));
        }
        g_list_free(kids);
        return found;
    }
    return NULL;
}

/* argus_host_tune (Dec 2026): Wails leaves the app window's own WebKitWebView on WebKit's defaults. Turn on smooth
   scrolling there, so a mouse wheel glides through the chat instead of jumping a few lines per notch. Returns 1 when
   the app's view was found; smooth_was is what it was before, major/minor the WebKitGTK version. */
int argus_host_tune(int *smooth_was, int *major, int *minor) {
    *smooth_was = -1;
    *major = (int)webkit_get_major_version();
    *minor = (int)webkit_get_minor_version();
    GtkWindow *win = g_wk.win ? g_wk.win : argus_wk_find_main_window();
    if (!win) return 0;
    GtkWidget *root = g_wk.content ? g_wk.content : gtk_bin_get_child(GTK_BIN(win));
    GtkWidget *v = argus_wk_find_host_view(root);
    if (!v) return 0;
    WebKitSettings *s = webkit_web_view_get_settings(WEBKIT_WEB_VIEW(v));
    if (!s) return 0;
    *smooth_was = webkit_settings_get_enable_smooth_scrolling(s) ? 1 : 0;
    if (!*smooth_was) webkit_settings_set_enable_smooth_scrolling(s, TRUE);
    return 1;
}

/* argus_wk_map_rect turns a rect in the app page's CSS pixels into the overlay's GTK pixels (0.29.2).
   They are not the same when the app's webview is zoomed or its fonts are scaled (a desktop with text scaling
   such as 1.1x): the native view then landed 10% right and down of the stage and 10% too big, over the side
   panel. The scale is the host webview's width in GTK pixels over the page's CSS width (vw x vh, sent by the
   page); without those, the host webview's zoom level. The origin is the host webview's own position in the
   overlay, so a menu bar or border above it is counted too. */
void argus_wk_map_rect(int x, int y, int w, int h, int vw, int vh, int *ox, int *oy, int *ow, int *oh) {
    double sx = 1.0, sy = 1.0;
    int offx = 0, offy = 0;
    GtkWidget *host = argus_wk_find_host_view(g_wk.content);
    if (host && gtk_widget_get_realized(host)) {
        int aw = gtk_widget_get_allocated_width(host);
        int ah = gtk_widget_get_allocated_height(host);
        if (vw > 0 && vh > 0 && aw > 0 && ah > 0) {
            sx = (double)aw / (double)vw;
            sy = (double)ah / (double)vh;
        } else {
            double z = webkit_web_view_get_zoom_level(WEBKIT_WEB_VIEW(host));
            if (z > 0.1) { sx = z; sy = z; }
        }
        if (g_wk.overlay) {
            int tx = 0, ty = 0;
            if (gtk_widget_translate_coordinates(host, g_wk.overlay, 0, 0, &tx, &ty)) { offx = tx; offy = ty; }
        }
    }
    /* A scale outside 0.5x to 4x is a bad reading (a page caught mid-resize), not a real setting. */
    if (sx < 0.5 || sx > 4.0) sx = 1.0;
    if (sy < 0.5 || sy > 4.0) sy = 1.0;
    int l = offx + (int)(x * sx + 0.5), t = offy + (int)(y * sy + 0.5);
    int r = offx + (int)((x + w) * sx + 0.5), b = offy + (int)((y + h) * sy + 0.5);
    /* Never past the overlay: the native view must not spill over the rest of the window. */
    if (g_wk.overlay) {
        int ow2 = gtk_widget_get_allocated_width(g_wk.overlay), oh2 = gtk_widget_get_allocated_height(g_wk.overlay);
        if (ow2 > 1 && r > ow2) r = ow2;
        if (oh2 > 1 && b > oh2) b = oh2;
    }
    if (l < 0) l = 0;
    if (t < 0) t = 0;
    *ox = l; *oy = t; *ow = r > l ? r - l : 0; *oh = b > t ? b - t : 0;
}

void argus_wk_set_bounds(int x, int y, int w, int h, int vw, int vh, int visible) {
    if (!g_wk.overlay || !g_wk.stack) return;
    argus_wk_map_rect(x, y, w, h, vw, vh, &x, &y, &w, &h);
    g_wk.bx = x;
    g_wk.by = y;
    g_wk.bw = w;
    g_wk.bh = h;
    g_wk.visible = (visible && w > 0 && h > 0 && !g_wk.host_down) ? 1 : 0;
    if (g_wk.visible) {
        gtk_widget_show(g_wk.stack);
        GtkWidget *cur = gtk_stack_get_visible_child(GTK_STACK(g_wk.stack));
        if (cur) gtk_widget_queue_draw(cur); /* repaint the tab, now in safe graphics if the app's page crashed */
        gtk_widget_queue_resize(g_wk.overlay);
    } else {
        argus_wk_give_back_focus();
        gtk_widget_hide(g_wk.stack);
    }
}

void argus_wk_set_sensitive(int on) {
    if (!g_wk.stack) return;
    gtk_widget_set_sensitive(g_wk.stack, on ? TRUE : FALSE);
}

void argus_wk_navigate(void *wv, const char *uri) {
    if (!wv || !uri) return;
    webkit_web_view_load_uri(WEBKIT_WEB_VIEW(wv), uri);
}

void argus_wk_nav(void *wv, int op) {
    if (!wv) return;
    WebKitWebView *v = WEBKIT_WEB_VIEW(wv);
    switch (op) {
        case 1: if (webkit_web_view_can_go_back(v)) webkit_web_view_go_back(v); break;
        case 2: if (webkit_web_view_can_go_forward(v)) webkit_web_view_go_forward(v); break;
        case 3: webkit_web_view_reload(v); break;
        case 4: webkit_web_view_stop_loading(v); break;
    }
}

static void argus_wk_eval_cb(GObject *src, GAsyncResult *res, gpointer user_data) {
    uintptr_t reqId = (uintptr_t)user_data;
    GError *err = NULL;
#if WEBKIT_CHECK_VERSION(2, 40, 0)
    JSCValue *val = webkit_web_view_evaluate_javascript_finish(WEBKIT_WEB_VIEW(src), res, &err);
    if (err != NULL) {
        argusWKEvalDone(reqId, NULL, err->message ? err->message : "js eval error");
        g_error_free(err);
        if (val) g_object_unref(val);
        return;
    }
    if (!val) {
        argusWKEvalDone(reqId, "null", NULL);
        return;
    }
    char *s = jsc_value_to_string(val);
    argusWKEvalDone(reqId, s ? s : "null", NULL);
    g_free(s);
    g_object_unref(val);
#else
    WebKitJavascriptResult *jr = webkit_web_view_run_javascript_finish(WEBKIT_WEB_VIEW(src), res, &err);
    if (err != NULL) {
        argusWKEvalDone(reqId, NULL, err->message ? err->message : "js eval error");
        g_error_free(err);
        if (jr) webkit_javascript_result_unref(jr);
        return;
    }
    if (!jr) {
        argusWKEvalDone(reqId, "null", NULL);
        return;
    }
    JSCValue *val = webkit_javascript_result_get_js_value(jr);
    char *s = val ? jsc_value_to_string(val) : NULL;
    argusWKEvalDone(reqId, s ? s : "null", NULL);
    g_free(s);
    webkit_javascript_result_unref(jr);
#endif
}

void argus_wk_eval(void *wv, const char *script, uintptr_t reqId) {
    if (!wv || !script) {
        argusWKEvalDone(reqId, NULL, "no active tab");
        return;
    }
#if WEBKIT_CHECK_VERSION(2, 40, 0)
    webkit_web_view_evaluate_javascript(WEBKIT_WEB_VIEW(wv), script, -1, NULL, NULL, NULL, argus_wk_eval_cb, (gpointer)reqId);
#else
    webkit_web_view_run_javascript(WEBKIT_WEB_VIEW(wv), script, NULL, argus_wk_eval_cb, (gpointer)reqId);
#endif
}

typedef struct {
    unsigned char *buf;
    size_t         len;
    size_t         cap;
} ArgusPngBuf;

static cairo_status_t argus_png_write(void *closure, const unsigned char *data, unsigned int length) {
    ArgusPngBuf *b = (ArgusPngBuf *)closure;
    if (b->len + length > b->cap) {
        size_t ncap = b->cap ? b->cap * 2 : 65536;
        while (ncap < b->len + length) ncap *= 2;
        unsigned char *nb = (unsigned char *)realloc(b->buf, ncap);
        if (!nb) return CAIRO_STATUS_NO_MEMORY;
        b->buf = nb;
        b->cap = ncap;
    }
    memcpy(b->buf + b->len, data, length);
    b->len += length;
    return CAIRO_STATUS_SUCCESS;
}

static void argus_wk_snap_cb(GObject *src, GAsyncResult *res, gpointer user_data) {
    uintptr_t reqId = (uintptr_t)user_data;
    GError *err = NULL;
    cairo_surface_t *surf = webkit_web_view_get_snapshot_finish(WEBKIT_WEB_VIEW(src), res, &err);
    if (err != NULL || !surf) {
        argusWKSnapDone(reqId, NULL, 0, (err && err->message) ? err->message : "snapshot failed");
        if (err) g_error_free(err);
        if (surf) cairo_surface_destroy(surf);
        return;
    }
    ArgusPngBuf pb = {0};
    cairo_status_t st = cairo_surface_write_to_png_stream(surf, argus_png_write, &pb);
    cairo_surface_destroy(surf);
    if (st != CAIRO_STATUS_SUCCESS || pb.len == 0) {
        free(pb.buf);
        argusWKSnapDone(reqId, NULL, 0, "png encode failed");
        return;
    }
    argusWKSnapDone(reqId, pb.buf, (int)pb.len, NULL);
    free(pb.buf);
}

void argus_wk_snapshot(void *wv, uintptr_t reqId) {
    if (!wv) {
        argusWKSnapDone(reqId, NULL, 0, "no active tab");
        return;
    }
    webkit_web_view_get_snapshot(WEBKIT_WEB_VIEW(wv), WEBKIT_SNAPSHOT_REGION_VISIBLE, WEBKIT_SNAPSHOT_OPTIONS_NONE, NULL, argus_wk_snap_cb, (gpointer)reqId);
}

void argus_wk_stop(void) {
    if (g_wk.stack) {
        gtk_widget_hide(g_wk.stack);
        GList *kids = gtk_container_get_children(GTK_CONTAINER(g_wk.stack));
        for (GList *l = kids; l != NULL; l = l->next) {
            gtk_container_remove(GTK_CONTAINER(g_wk.stack), GTK_WIDGET(l->data));
        }
        g_list_free(kids);
    }
    g_wk.visible = 0;
}

static GtkWidget *g_wk_test_win = NULL;

/* argus_wk_fix_signals adds SA_ONSTACK to the handlers WebKit's JavaScriptCore installs, as Wails does for the app's
   own webview (wails internal/frontend/desktop/linux/frontend.go). JSC installs them lazily, without SA_ONSTACK, when
   JavaScript first runs; a signal Go then handles on that thread (a SIGSEGV Go turns into a panic) dies with
   "non-Go code set up signal handler without SA_ONSTACK flag". The app gets this from Wails; the live test window has
   no Wails, so its harness calls this. SIGUSR1 is left alone: JSC owns it for GC, and Wails skips it too. */
static void argus_wk_fix_one(int signum) {
    struct sigaction st;
    if (sigaction(signum, NULL, &st) < 0) return;
    if (st.sa_handler == SIG_DFL || st.sa_handler == SIG_IGN) return;
    st.sa_flags |= SA_ONSTACK;
    sigaction(signum, &st, NULL);
}

void argus_wk_fix_signals(void) {
    int sigs[] = {SIGCHLD, SIGHUP, SIGINT, SIGQUIT, SIGABRT, SIGFPE, SIGTERM, SIGBUS, SIGSEGV, SIGXCPU, SIGXFSZ};
    for (size_t i = 0; i < sizeof sigs / sizeof sigs[0]; i++) argus_wk_fix_one(sigs[i]);
}

static gboolean argus_wk_fix_signals_tick(gpointer data) {
    (void)data;
    argus_wk_fix_signals();
    return G_SOURCE_CONTINUE;
}

int argus_wk_test_gtk_start(void) {
    if (!gtk_init_check(NULL, NULL)) return 0;
    static int ticking = 0;
    if (!ticking) { /* JSC can install its handlers at any point a test page runs JavaScript */
        ticking = 1;
        g_timeout_add(50, argus_wk_fix_signals_tick, NULL);
    }
    GtkWidget *win = gtk_window_new(GTK_WINDOW_TOPLEVEL);
    gtk_window_set_default_size(GTK_WINDOW(win), 1020, 720);
    GtkWidget *vbox = gtk_box_new(GTK_ORIENTATION_VERTICAL, 0);
    GtkWidget *wbox = gtk_box_new(GTK_ORIENTATION_VERTICAL, 0);
    gtk_widget_set_name(wbox, "webview-box");
    gtk_box_pack_start(GTK_BOX(vbox), wbox, TRUE, TRUE, 0);
    /* The app's own page, as Wails has it, zoomed 1.1x like a desktop with text scaling. */
    GtkWidget *host = webkit_web_view_new();
    webkit_web_view_set_zoom_level(WEBKIT_WEB_VIEW(host), 1.1);
    gtk_box_pack_start(GTK_BOX(wbox), host, TRUE, TRUE, 0);
    gtk_container_add(GTK_CONTAINER(win), vbox);
    gtk_widget_show_all(win);
    g_wk_test_win = win;
    return 1;
}

void argus_wk_test_bounds(int *x, int *y, int *w, int *h, int *hw, int *hh) {
    *x = g_wk.bx; *y = g_wk.by; *w = g_wk.bw; *h = g_wk.bh;
    GtkWidget *host = argus_wk_find_host_view(g_wk.content);
    *hw = host ? gtk_widget_get_allocated_width(host) : 0;
    *hh = host ? gtk_widget_get_allocated_height(host) : 0;
}

/* Test hooks for the app's page crashing and coming back (browser_native_linux_test.go). */
void argus_wk_test_host_crash(void) { argus_wk_host_gone(); }
void argus_wk_test_host_back(void) { argus_wk_on_host_load(NULL, WEBKIT_LOAD_COMMITTED, NULL); }
int argus_wk_test_stack_shown(void) { return g_wk.stack && gtk_widget_get_visible(g_wk.stack) ? 1 : 0; }

void argus_wk_test_gtk_main(void) {
    gtk_main();
}

static gboolean argus_wk_test_quit_cb(gpointer data) {
    (void)data;
    argus_wk_stop();
    if (g_wk.ctx) {
        g_object_unref(g_wk.ctx);
        g_wk.ctx = NULL;
    }
    g_wk.win = NULL;
    g_wk.overlay = NULL;
    g_wk.content = NULL;
    g_wk.stack = NULL;
    if (g_wk_test_win) {
        gtk_widget_destroy(g_wk_test_win);
        g_wk_test_win = NULL;
    }
    gtk_main_quit();
    return G_SOURCE_REMOVE;
}

void argus_wk_test_gtk_stop(void) {
    g_idle_add(argus_wk_test_quit_cb, NULL);
}
