//go:build linux && webkit2_41

#include "browser_native_linux.h"

#include <gtk/gtk.h>
#include <webkit2/webkit2.h>
#include <cairo.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

extern void argusWKRunTask(uintptr_t id);
extern void argusWKTabChanged(int tabId, const char *uri, const char *title, int loading, int finished);
extern int  argusWKRegisterPopupTab(void *wv);
extern void argusWKEvalDone(uintptr_t reqId, const char *result, const char *errMsg);
extern void argusWKSnapDone(uintptr_t reqId, const unsigned char *data, int length, const char *errMsg);

typedef struct {
    GtkWindow        *win;
    GtkWidget        *overlay;
    GtkWidget        *stack;
    WebKitWebContext *ctx;
    int               bx, by, bw, bh;
    int               visible;
} ArgusWKState;

static ArgusWKState g_wk = {0};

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

int argus_wk_init_host(const char *data_dir, const char *cache_dir, const char *cookies_path) {
    if (g_wk.stack != NULL && g_wk.ctx != NULL) return 1;
    GtkWindow *win = argus_wk_find_main_window();
    if (!win) return 0;

    GtkWidget *child = gtk_bin_get_child(GTK_BIN(win));
    if (!child) return 0;

    g_wk.win = win;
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

static void argus_wk_configure_view(WebKitWebView *wv) {
    WebKitSettings *s = webkit_web_view_get_settings(wv);
    if (s) {
        webkit_settings_set_enable_javascript(s, TRUE);
        webkit_settings_set_enable_smooth_scrolling(s, TRUE);
        webkit_settings_set_enable_developer_extras(s, TRUE);
        webkit_settings_set_hardware_acceleration_policy(s, WEBKIT_HARDWARE_ACCELERATION_POLICY_ALWAYS);
        webkit_settings_set_javascript_can_open_windows_automatically(s, FALSE);
    }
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

static void argus_wk_wire_view(WebKitWebView *wv, int tabId) {
    g_object_set_data(G_OBJECT(wv), "argus-tab-id", GINT_TO_POINTER(tabId));
    argus_wk_configure_view(wv);
    g_signal_connect(wv, "notify::uri", G_CALLBACK(argus_wk_on_notify), NULL);
    g_signal_connect(wv, "notify::title", G_CALLBACK(argus_wk_on_notify), NULL);
    g_signal_connect(wv, "notify::is-loading", G_CALLBACK(argus_wk_on_notify), NULL);
    g_signal_connect(wv, "load-changed", G_CALLBACK(argus_wk_on_load_changed), NULL);
    g_signal_connect(wv, "create", G_CALLBACK(argus_wk_on_create), NULL);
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
    int tabId = argusWKRegisterPopupTab((void *)nw);
    argus_wk_wire_view(nw, tabId);
    gtk_stack_set_visible_child(GTK_STACK(g_wk.stack), GTK_WIDGET(nw));
    return GTK_WIDGET(nw);
}

void *argus_wk_new_tab(int tabId, const char *uri) {
    if (!g_wk.stack || !g_wk.ctx) return NULL;
    WebKitWebView *wv = WEBKIT_WEB_VIEW(webkit_web_view_new_with_context(g_wk.ctx));
    argus_wk_wire_view(wv, tabId);
    gtk_stack_set_visible_child(GTK_STACK(g_wk.stack), GTK_WIDGET(wv));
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

void argus_wk_set_bounds(int x, int y, int w, int h, int visible) {
    if (!g_wk.overlay || !g_wk.stack) return;
    g_wk.bx = x;
    g_wk.by = y;
    g_wk.bw = w;
    g_wk.bh = h;
    g_wk.visible = (visible && w > 0 && h > 0) ? 1 : 0;
    if (g_wk.visible) {
        gtk_widget_show(g_wk.stack);
        gtk_widget_queue_resize(g_wk.overlay);
    } else {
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

int argus_wk_test_gtk_start(void) {
    if (!gtk_init_check(NULL, NULL)) return 0;
    GtkWidget *win = gtk_window_new(GTK_WINDOW_TOPLEVEL);
    gtk_window_set_default_size(GTK_WINDOW(win), 1020, 720);
    GtkWidget *vbox = gtk_box_new(GTK_ORIENTATION_VERTICAL, 0);
    GtkWidget *wbox = gtk_box_new(GTK_ORIENTATION_VERTICAL, 0);
    gtk_widget_set_name(wbox, "webview-box");
    gtk_box_pack_start(GTK_BOX(vbox), wbox, TRUE, TRUE, 0);
    gtk_container_add(GTK_CONTAINER(win), vbox);
    gtk_widget_show_all(win);
    g_wk_test_win = win;
    return 1;
}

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
