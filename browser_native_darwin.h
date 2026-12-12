//go:build darwin

#ifndef ARGUS_BROWSER_NATIVE_DARWIN_H
#define ARGUS_BROWSER_NATIVE_DARWIN_H

#include <stdint.h>

int   argus_mac_available(void);
void  argus_mac_post(uintptr_t id);
int   argus_mac_init_host(void);
void *argus_mac_new_tab(int tabId, const char *uri);
void *argus_mac_new_tab_in(int tabId, const char *uri, const char *key, const char *uuid, int ephemeral, int front);
void  argus_mac_drop_profile(const char *key);
int   argus_mac_forget_profile(const char *key, const char *uuid);
int   argus_mac_profiles_persist(void);
void  argus_mac_switch_tab(void *wv);
void  argus_mac_destroy_tab(void *wv);
void  argus_mac_set_bounds(int x, int y, int w, int h, int visible);
void  argus_mac_set_interactive(int on);
void  argus_mac_navigate(void *wv, const char *uri);
void  argus_mac_nav(void *wv, int op);
void  argus_mac_eval(void *wv, const char *script, uintptr_t reqId);
void  argus_mac_snapshot(void *wv, uintptr_t reqId);
void  argus_mac_stop(void);
void  argus_mac_set_user_agent(const char *ua);
void  argus_mac_permission_answer(uintptr_t id, int allow);

#endif
