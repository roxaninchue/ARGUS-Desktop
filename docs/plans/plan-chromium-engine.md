# Plan: a Chromium engine for the built-in browser

Status: **prototype on `browser/media-and-chromium`** (2026-12-09). Default stays the OS webview. Requirement from
The user: anything Chrome can do, the built-in browser must do. WebKitGTK can't get there (no Widevine; Google blocks
sign-in in embedded browsers), so Linux and macOS need real Chromium.

## What the prototype does

- `ARGUS_BROWSER_ENGINE=chromium` (also `chrome`, `cdp`), or `App.BrowserSetEngine("chromium")` which saves the
  choice in `~/.argus/browser-engine`, makes `activeNativeBrowser()` return nil, so the Browser view runs on the
  existing DevTools path in `browser_app.go`:
  - a Chrome-family browser found on the computer (Chrome, Chromium, Edge, Brave, Vivaldi; or `ARGUS_BROWSER_BIN`)
    is launched with its own profile in `~/.argus/browser`;
  - frames: `Page.startScreencast` (JPEG q90, HiDPI clamped to 1.5x while live, a lossless PNG "settle" frame when
    idle), served as raw bytes at `/argus/browser/frame/` (no base64 through JS);
  - input: `Input.dispatchMouseEvent` / `dispatchKeyEvent` / wheel, coalesced (`BrowserSend`);
  - Argus's `browser` tool drives the same tab through `desk_cdp.go` (numbered elements, not pixels).
- Launch keeps `navigator.webdriver` false (`--disable-blink-features=AutomationControlled`; measured false on
  Chrome 159 headless with and without it, so this is defensive).
- `ARGUS_CHROMIUM_HEADLESS=0` runs the browser windowed at -32000,-32000 instead of headless, so Chrome's component
  updater can install Widevine (Google Chrome builds only; open-source Chromium has no Widevine). On Wayland the
  compositor may ignore the position and show the window.
- Interim for everything that still fails: an **Open in system browser** bar on Google sign-in (all engines) and
  DRM video services (WebKitGTK and Chromium engines), `browserSystemHint` in `browser_engine.go`.
- `ARGUS_BROWSER_MODE=cdp` (the old test switch) still forces the same path.

## Measured (sandbox, Chrome for Testing 159.0.8154.6, headless, arm64, no GPU)

Script: the CDP calls `browser_app.go` makes, replayed from Node (`cdp_smoke.mjs`, kept outside the repo).

| What | Result |
| --- | --- |
| Screencast rate, animating page, 1280x800 | ~52 frames/s, ~10 KB per JPEG frame (base64) |
| Input: click, type 5 chars, click (7 CDP round trips) | ~56-61 ms total, ~8 ms per event, page saw it all |
| UA after override | `Mozilla/5.0 (X11; Linux x86_64) … Chrome/159.0.0.0 Safari/537.36` (no "Headless") |
| `navigator.webdriver` | false |
| MSE: H.264 / VP9 | supported / supported |
| WebGL | false here (no GPU in the sandbox); expected true on a desktop with a GPU |
| Widevine / ClearKey | not measured: the sandbox has no network for a secure origin, and Chrome for Testing has no Widevine |

Not measured yet (needs a real desktop): audio out of headless Chrome, GPU/WebGL, Widevine with
`ARGUS_CHROMIUM_HEADLESS=0` on Google Chrome, Google sign-in acceptance, end-to-end latency in the Wails view
(screencast → asset route → canvas), CPU cost at 1080p/1440p.

## CEF vs CDP

| | Drive Chromium over CDP (this prototype) | Embed CEF |
| --- | --- | --- |
| Size | 0 MB if a Chrome-family browser is installed; ~150-180 MB if Argus bundles Chromium | ~150-200 MB per platform (libcef + resources), plus a C/C++ binding layer for Go (cgo) |
| Widevine | Only in Google Chrome / Edge / Brave builds, and only when not headless (component updater). Bundled open-source Chromium: none | Via the Widevine CDM component; needs Google's VMP signing for production (a licence process with Google), otherwise many services refuse it |
| Google sign-in | Better than a webview (it is Chrome), but Google may still refuse a browser it sees as automated or embedded; untested | Google treats CEF as an embedded browser and blocks sign-in by default |
| Latency | Every frame is encoded (JPEG) and decoded; ~1 frame of added latency, input over a WebSocket (~8 ms per event measured) | Native: off-screen rendering into a shared texture or a real child window; no encode/decode |
| Fidelity | Picture of the page: no native text selection, IME and drag-and-drop need relaying, scrolling at screencast rate | Real view: IME, accessibility, drag-and-drop, smooth scrolling |
| Engineering | Done (this path already ships as the fallback); a few days to harden | Weeks: per-OS build, packaging, sandbox helpers, updates for security fixes |
| Security updates | The user's browser updates itself | Argus must ship CEF updates on Chromium's cadence |

## Recommendation

1. **v1 (Dec 25):** ship the OS webview as default with the media fixes on this branch, the GStreamer banner, and
   the Open in system browser bar. Offer the Chromium engine as an opt-in setting labelled beta on Linux/macOS.
2. **After v1:** harden the CDP engine (headful-offscreen by default when Google Chrome is found, so Widevine works;
   audio check; IME and clipboard relay; a Settings toggle). That reaches Chrome parity for users who have Chrome.
3. **Only if bundling is a must:** CEF, budgeting for Widevine VMP signing and a security-update pipeline.
   Windows needs none of this: WebView2 is already Chromium (Edge); check PlayReady/Widevine there on a real machine.

## Open questions

- Does Google accept sign-in from a CDP-controlled Chrome with its own profile? Test on a real desktop.
- Can a headful window stay hidden on Wayland (Hyprland, GNOME)? If not, `--headless=new` plus the system-browser
  bar for DRM is the Linux answer until CEF.
- Settings UI for the engine (today: env flag or `BrowserSetEngine` from the console).
