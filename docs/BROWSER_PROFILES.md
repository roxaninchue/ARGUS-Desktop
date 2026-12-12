# Browser profiles

Every tab of the built-in browser lives in a **profile**: its own cookies, local storage, IndexedDB, cache, service
workers and sign-ins. Until now every tab shared one profile, so a web app that refuses (or logs the other tab out)
when the same account is open twice in one profile couldn't be used in two tabs, and two accounts of one site couldn't
be signed in side by side. Now Argus chooses, per tab it opens, whether the tab shares an existing session or gets an
isolated one.

## The three kinds

| `profile` value | What the tab gets | Kept after its tabs close? |
|---|---|---|
| omitted | Today's behaviour, unchanged: Argus works in the tab it is in; a new tab is in the default profile. | — |
| `default` (also `main`, `shared`) | The **default** shared profile: the one every tab the user opens is in, with the sign-ins the user already has. | yes |
| a name, e.g. `work-2` | A **named** isolated profile, made the first time it is named. Every tab opened with the same name shares its session. | yes, across restarts |
| `new` (also `ephemeral`, `temp`, `private`, `isolated`, `incognito`, `fresh`) | A fresh **throwaway** isolated profile with an id like `tmp-1a2b3c4d`. Passing that id opens another tab in it while it is alive. | no: deleted when its last tab closes |

Different profiles never share cookies or storage. Popups and `target=_blank` tabs opened from a page stay in that
page's profile.

Names: 1–32 characters of `a-z 0-9 - _`, starting with a letter or digit, compared lowercase (`Work-2` is `work-2`).
Refused: anything with `/ \ : .` (so no paths and no `..`), the words that mean a kind (`default`, `new`, …), names
starting with `tmp-`, and the names Windows reserves (`con`, `nul`, `com1` …). At most 50 named profiles and 12
throwaway profiles open at once.

## The tools Argus uses

- **`browser_open {url, profile?}`** — the optional `profile` is the table above. With a profile, the tab in front is
  reused only when it is Argus's own (or blank) and already in that profile; otherwise a new tab opens in it. `new`
  always opens a new tab. When a profile was asked for, or the tab is not in the default one, the result's first line
  names the tab and its profile, e.g. `Opened https://… in tab 4, profile work-2: isolated, kept across restarts; …`,
  and for `new` the id that opens another tab in it. A plain open in the default profile reads exactly as before.
- **`browser_task {goal, …, profile?}`** — the task's own tab (behind the user's) opens in that profile, so two tasks
  can work in two independent sessions of the same site at once. A later task in the same session keeps the profile
  unless it names another.
- **`browser_tabs {action: "profiles"}`** — every profile (default, named, live throwaway), what kind it is and which
  tab ids are in it.
- **`browser_tabs {action: "forget_profile", profile: "work-2"}`** — deletes a named profile: its sign-ins, cookies,
  site data and cache, on every engine. The user answers a confirm card first (also in Autopilot); with no yes,
  nothing is deleted. It is refused while a tab is open in the profile (close it first), for the default profile
  (the user's own browser) and for throwaway profiles (they go with their last tab). Only that profile's folders under
  `~/.argus/browser-profiles/` and its line in `browser-profiles.json` are removed. `browser_tabs list` shows `profile …` on each tab that is not in the default profile.
- The old loop's `browser` tool takes the same `profile` with `action=open`, and `action=tabs` marks
  `[profile …]`.

In the Browser view a tab outside the default profile wears a small chip with the profile's name (`temp`, dashed, for
a throwaway one) and a coloured line in that profile's colour; its tooltip names the profile. Tabs restored after a
restart come back in their named profile; tabs of throwaway profiles are not restored.

## How isolation works per engine

| Engine | Default profile | Named profile | Throwaway profile |
|---|---|---|---|
| **Linux, WebKitGTK 4.1** | `~/.argus/browser-webkit` (unchanged) | A `WebKitWebContext` with its own `WebKitWebsiteDataManager` (data, cache, cookie database) under `~/.argus/browser-profiles/webkit/<name>` | `webkit_web_context_new_ephemeral()`: everything in memory, never on disk; the context is released with the last tab |
| **Windows, WebView2** | `~/.argus/browser-webview2` (unchanged) | Its own WebView2 **user data folder** `~/.argus/browser-profiles/webview2/<name>`: its own environment and browser process | Its own user data folder under `browser-profiles/webview2-ephemeral/<id>`, deleted after its last tab closes (its controller is closed so the browser process exits and lets go of the files; deletion retries for a few seconds) |
| **macOS, WKWebView** | The store it always had | macOS 14+: `WKWebsiteDataStore dataStoreForIdentifier:` with a name-based UUID (persistent, kept across restarts) | `WKWebsiteDataStore nonPersistentDataStore`, dropped with the last tab |
| **Chromium engine (opt-in)** | `~/.argus/browser` (unchanged) | A DevTools browser context (`Target.createBrowserContext`) | A browser context, disposed with its last tab (`Target.disposeBrowserContext`) |

WebKit gives each data manager its own network session, WebView2 each user data folder its own browser process,
WKWebView each data store its own storage, and Chrome each browser context its own storage partition, so the isolation
is the engine's own, not a label. All engines run several profiles side by side.

### Limits and fallbacks

- **macOS before 14** has no second persistent `WKWebsiteDataStore`. A named profile is then a non-persistent store
  kept while Argus runs: still isolated and shared by its tabs, but its sign-ins go when Argus quits. The open result
  says so ("this browser can't keep a second profile on disk").
- **Chromium engine:** browser contexts live in memory, so a named profile lasts until Argus quits.
- **WKWebView** still drives only the tab in front, so browser tasks there run one at a time (as before); profiles
  work the same.
- **Memory:** on Windows each profile in use is a WebView2 browser process of its own (roughly 100 MB or more).
- A throwaway profile's data that a crash left on disk (Windows) is deleted at the next start, before the first tab
  opens. Only folders named like a throwaway id under `browser-profiles/*-ephemeral/` are ever deleted.
- Deleting a named profile (`forget_profile`): WebKitGTK lets go of the profile's `WebKitWebContext` before its folder
  goes; WebView2's folder is deleted with retries while the last tab's browser process exits; on macOS 14+ the store
  is WebKit's and `WKWebsiteDataStore removeDataStoreForIdentifier:` removes it (asynchronously; WebKit refuses a store
  a web view still holds, and the result can't report that yet); the Chromium engine disposes its browser context.
  If a folder can't be deleted, the result says which, so the user can remove it before reusing the name.

## Files

`browser_profiles.go` (what an argument means, names, folders, clean-up, the list of named profiles),
`browser_profiles_cdp.go` (Chromium engine), `browser_profiles_forget.go` (forget_profile), the backends `browser_native_linux.{go,c}`, `browser_native_windows.go`,
`browser_native_darwin.{go,m}`, the tools in `pure_browser.go`, `pure_browsertask.go`, `pure_browser_tabs.go`,
`browser_agenttabs.go`, `browser_tasktabs.go`, restore in `browser_session.go`, the chip in `frontend/dist/browser.js`
and `browser.css`.

Tests: `browser_profiles_test.go` (names, parsing, caps, folders, sweep, registry, tab choice, task tabs, restore, tool
schemas), `browser_profiles_linux_test.go` (live WebKitGTK: cookies and localStorage stay apart across default, named
and two throwaway profiles, a named profile survives a browser restart), `browser_profiles_cdp_test.go` (live
Chromium, the same checks), `browser_profiles_forget_test.go` (forget_profile: the card, refusals, only that profile's
folders, Chromium context), `TestBrowserProfileForgetLive` (live WebKitGTK), `browser_profiles_windows_test.go`, `ci/profiles.test.js` (the tab chip).
