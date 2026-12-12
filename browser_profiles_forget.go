package main

// Deleting a named browser profile (browser_tabs forget_profile). A named profile holds the sign-ins, cookies,
// storage and cache of every site used in it, and is kept across restarts, so deleting it is never silent: the user
// answers a confirm card first, even in Autopilot. Only named profiles can be deleted this way: the default profile
// is the user's own browser, and a throwaway profile already goes with its last tab. A profile with a tab still open
// in it is refused (close its tabs first), so nothing is pulled out from under a page or a browser task.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// profileForgetter is a native browser that holds something of a named profile in memory (a WebKitWebContext, a
// WKWebsiteDataStore) and lets go of it, and of any data the engine keeps outside the profile folders, before the
// folders are deleted. The profile has no open tab when it is called.
type profileForgetter interface {
	ForgetProfile(key string) error
}

// forgetConfirmHook replaces the confirm card in tests.
var forgetConfirmHook func(title, detail string) bool

// forgetNativeHook replaces the active browser's ForgetProfile in tests.
var forgetNativeHook func(key string) error

// profileEngines are the engines that keep a named profile in a folder under the profiles root.
var profileEngines = []string{"webkit", "webview2", "chromium"}

func (a *App) forgetConfirm(title, detail string) bool {
	if forgetConfirmHook != nil {
		return forgetConfirmHook(title, detail)
	}
	if a == nil {
		return false
	}
	return a.confirm(title, detail)
}

// profileForget forgets named profile name in the list of named profiles.
func profileForget(name string) bool {
	browserProfs.mu.Lock()
	defer browserProfs.mu.Unlock()
	profLoadLocked()
	if _, ok := browserProfs.named[name]; !ok {
		return false
	}
	delete(browserProfs.named, name)
	profSaveLocked()
	return true
}

// namedProfileFolders are the folders named profile name has on disk, on any engine.
func namedProfileFolders(name string) []string {
	var out []string
	for _, eng := range profileEngines {
		dir, err := profileDir(eng, name)
		if err != nil {
			continue
		}
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			out = append(out, dir)
		}
	}
	return out
}

// tabsForgetProfile answers browser_tabs forget_profile: it deletes named profile raw after the user says yes.
func (a *App) tabsForgetProfile(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case s == "":
		return "Not deleted: the call named no profile. " + pureBTabsName + " profiles lists them; forget_profile takes {\"action\": \"forget_profile\", \"profile\": \"work-2\"}."
	case profDefaultWords[s]:
		return "Not deleted: the default profile is the user's own browser (every tab they open, and their sign-ins). It can't be deleted from here."
	case profNewWords[s] || strings.HasPrefix(s, profEphPrefix):
		return "Not deleted: a throwaway profile is deleted by itself when its last tab closes. Close its tabs with " + pureBTabsName + " close."
	}
	if a != nil && a.workMode() == "plan" { // Plan deletes nothing (a is nil when no app is running, as in tests)
		return "Not deleted: Plan mode."
	}
	name, err := validProfileName(s)
	if err != nil {
		return "Not deleted: " + err.Error() + "."
	}
	folders := namedProfileFolders(name)
	if !namedExists(name) && len(folders) == 0 {
		return fmt.Sprintf("Not deleted: there is no profile named %s. %s profiles lists them.", name, pureBTabsName)
	}
	v := tabsView()
	var open []string
	for _, t := range v.Tabs {
		if t.Profile == name {
			open = append(open, t.ID)
		}
	}
	if len(open) > 0 {
		return fmt.Sprintf("Not deleted: profile %s still has tab(s) %s open. Close them first (%s close), then ask again.", name, strings.Join(open, ", "), pureBTabsName)
	}
	if !a.forgetConfirm("Delete browser profile "+name+"?",
		"Its sign-ins, cookies, saved site data and cache will be deleted. Sites used in it will ask you to sign in again. Your default profile isn't touched.") {
		return fmt.Sprintf("Not deleted: the user said no. Profile %s and its sign-ins are kept.", name)
	}
	var problems []string
	if err := forgetNative(name); err != nil {
		problems = append(problems, err.Error())
	}
	profileForget(name)
	for _, dir := range folders {
		if err := removeAllRetry(dir, 12, 250*time.Millisecond); err != nil {
			problems = append(problems, fmt.Sprintf("%s wasn't fully deleted (%v)", filepath.Base(filepath.Dir(dir))+"/"+name, err))
		}
	}
	if len(problems) > 0 {
		return fmt.Sprintf("Profile %s is forgotten, but: %s. Nothing else was touched; tell the user what is left so they can delete it before the name is used again.", name, strings.Join(problems, "; "))
	}
	return fmt.Sprintf("Deleted profile %s: its sign-ins, cookies, site data and cache are gone. Opening a tab with profile %s again starts it empty.", name, name)
}

// forgetNative has the browser in use let go of named profile name.
func forgetNative(name string) error {
	if forgetNativeHook != nil {
		return forgetNativeHook(name)
	}
	nb := activeNativeBrowser()
	if nb == nil {
		return chromiumForgetProfile(name)
	}
	if f, ok := nb.(profileForgetter); ok {
		return f.ForgetProfile(name)
	}
	return nil
}

// chromiumForgetProfile disposes named profile name's browser context on the Chrome-family engine, if it has one
// (contexts live in memory, so there is nothing on disk to delete).
func chromiumForgetProfile(name string) error {
	cdpProfs.mu.Lock()
	base, bc := cdpProfs.base, cdpProfs.ctxByKey[name]
	if bc != "" {
		delete(cdpProfs.ctxByKey, name)
		delete(cdpProfs.keyByCtx, bc)
	}
	cdpProfs.mu.Unlock()
	if bc == "" || base == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := cdpBrowserCall(ctx, base, "Target.disposeBrowserContext", map[string]any{"browserContextId": bc}); err != nil {
		return errors.New("the browser didn't drop the profile's session: " + err.Error())
	}
	return nil
}
