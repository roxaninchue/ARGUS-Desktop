# Argus browser: microphone access and site permissions

Branch the `browser-permissions` review branch (from `main` @ 70b04eeb, 12 Dec 2026).

## The bug
Opening a site that records audio (e.g. a web chat composer with a mic) in the Argus browser showed
"Microphone access is blocked. Allow it in your browser's site settings", and there was no way to allow it:

- **Linux (WebKitGTK):** `argus_wk_on_permission` allowed only EME and returned FALSE for everything else, so WebKit
  denied camera, microphone, location and notification requests silently. getUserMedia was enabled in settings but
  could never succeed.
- **macOS (WKWebView):** no `requestMediaCapturePermissionForOrigin` delegate, so WebKit asked with its own sheet
  every time and remembered nothing. `Info.plist` had no `NSCameraUsageDescription`: a site asking for the camera
  makes macOS terminate an app without it.
- **No site settings anywhere** to see or change what a site may use.

## The fix
- `browser_permissions.go` (engine-neutral): per-origin answers (`allow` / `block`, unset = ask) kept in
  `<config>/browser-permissions.json`; requests with no saved answer wait for the user; a retry from the same tab
  joins the waiting request; a request is denied if its tab closes, the tab moves to another site, or nobody answers
  in 3 minutes. A saved Block on any kind denies; Allow on every kind asked grants.
  Device labels (`enumerateDevices`) follow the site's camera/mic answer, as in Chrome.
- Linux: camera, mic, location and notifications go through the store; the `WebKitPermissionRequest` is held (ref)
  and answered on the GTK thread. Screen sharing (getDisplayMedia) is denied explicitly for now.
- macOS 12+: `requestMediaCapturePermissionForOrigin…decisionHandler:` goes through the same store.
  `Info.plist`: camera description added, mic description now mentions the browser.
- UI (`browser.js` / `browser.css`): a bar above the page, "<site> wants to use your microphone. [Block] [Allow]",
  same style as the media/system banners, so the native page moves down instead of covering it. The padlock in the
  address bar is now a button that opens **Site settings**: Ask / Allow / Block for Microphone, Camera, Location,
  Notifications, Reset for the site, and Forget for other sites with saved answers.
- App methods: `BrowserPermAnswer(id, allow, remember)`, `BrowserSitePerms()`, `BrowserSetSitePerm(origin, kind, state)`.
  `BrowserView.perms` carries the current tab's waiting request.

## Tests
- `browser_permissions_test.go`: origin normalisation, ask → allow remembered across restart, retry joins one bar,
  mixed mic+camera still asks, Block wins, reset asks again, stale/closed/timed-out requests denied, non-web pages denied.
- `go vet -tags webkit2_41 .` and `GOOS=windows go vet .` clean; `ci/closeview.test.js`, `ci/perf.test.js` pass.

## Not done / needs a real machine
- **Not compiled for macOS** here (no Xcode): please build on a Mac. Uses the macOS 12 SDK types behind `API_AVAILABLE`.
- **Windows (WebView2)** keeps its own permission prompt and per-site memory; go-webview2's `Chromium` fixes the
  PermissionRequested handler, so routing it through this store needs a custom handler (follow-up).
- Permissions are keyed by the top-level page's origin (what the address bar shows), also for requests from iframes.
- Try: open a site with a mic composer in the Argus browser → mic button → Allow on the bar → speak. Then padlock → Microphone: Block →
  reload → mic should be refused without a bar.
