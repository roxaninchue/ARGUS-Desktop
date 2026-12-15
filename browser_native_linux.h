//go:build linux && webkit2_41

#ifndef ARGUS_BROWSER_NATIVE_LINUX_H
#define ARGUS_BROWSER_NATIVE_LINUX_H

#include <stdint.h>

void  argus_wk_post(uintptr_t id);
int   argus_wk_gtk_running(void);
int   argus_wk_init_host(const char *data_dir, const char *cache_dir, const char *cookies_path);
void *argus_wk_new_tab(int tabId, const char *uri);
void *argus_wk_new_tab_at(int tabId, const char *uri, int front);
void *argus_wk_new_tab_in(void *ctx, int tabId, const char *uri, int front);
void *argus_wk_profile_ctx(const char *data_dir, const char *cache_dir, const char *cookies_path, int ephemeral);
void  argus_wk_free_ctx(void *ctx);
void  argus_wk_switch_tab(void *wv);
void  argus_wk_destroy_tab(void *wv);
void  argus_wk_set_bounds(int x, int y, int w, int h, int vw, int vh, int visible);
void  argus_wk_map_rect(int x, int y, int w, int h, int vw, int vh, int *ox, int *oy, int *ow, int *oh);
void  argus_wk_set_sensitive(int on);
void  argus_wk_navigate(void *wv, const char *uri);
void  argus_wk_nav(void *wv, int op);
void  argus_wk_eval(void *wv, const char *script, uintptr_t reqId);
void  argus_wk_snapshot(void *wv, uintptr_t reqId);
void  argus_wk_stop(void);
void  argus_wk_set_safe(int on);
void  argus_wk_set_no_media(int on);
void  argus_wk_set_user_agent(const char *ua);
void  argus_wk_permission_answer(uintptr_t id, int allow);
int   argus_host_tune(int *smooth_was, int *major, int *minor);
int   argus_scheme_light(int light);
int   argus_wk_test_gtk_start(void);
void  argus_wk_fix_signals(void);
void  argus_wk_test_gtk_main(void);
void  argus_wk_test_gtk_stop(void);
void  argus_wk_test_bounds(int *x, int *y, int *w, int *h, int *hw, int *hh);
void  argus_wk_test_host_crash(void);
void  argus_wk_test_host_back(void);
int   argus_wk_test_stack_shown(void);

#endif
