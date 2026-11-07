# Handoff: Argus Desktop 0.20.0 (`feat/argus-everything`)

Draft MR !37 into `main`: "Draft: Desktop 0.20.0: ARGUS everywhere, new icon, easy login". Not merged.
Branched from `main` at `2a49a9c5`. MR !35 and !3 untouched.

## What's in it
1. **Rename** Blaze → Argus across Go (module `github.com/lacksonkapapahue/argus-desktop`, `internal/brand`),
   frontend (`frontend/dist/brandname.js`), packaging, CI, docs and skills. Config dir is `~/.argus`
   (`ARGUS_HOME`); no migration, by the owner's rule. Kept names: `docs/RENAME-ARGUS.md`.
2. **Brand and icon.** Master: `build/icon/argus-mark.svg` (the silver A, four bars from mobile
   `ArgusGeom.BARS`). Regenerate every icon with `go run ./build/icon` (stdlib only): `build/appicon.png`,
   `build/windows/icon.ico`, `build/darwin/iconfile.icns`, `build/linux/hicolor/*/apps/argus.png`,
   `build/tray/*` (incl. light, dark, template), `frontend/dist/{favicon.png,favicon.svg,logo.svg}`.
   Palette retuned in `frontend/dist/style.css` (light: paper + Cobalt; dark: cobalt night, Electric Blue).
3. **Easy login.** One-click Google/GitHub already works: `internal/cloud/cloud.go` `authorize()` uses a
   127.0.0.1 loopback redirect with PKCE (`/v1/auth/{provider}/start` → `/oauth/redeem`). Live
   `/v1/providers` (2026-11-07) has `login.google` and `login.github` on. No server change made.
4. **Biometric unlock** (`internal/biolock`, `biolock_app.go`, `account.go`, `tray.go`, `frontend/dist/account.js`,
   `accounts.css`):
   - `Guard` wraps the keychain; only the account session key (`sessionKey`) is gated, every other key passes through.
   - Windows: `vault_windows.go`, WinRT `KeyCredentialManager` (key-bound: AES-256-GCM, key = SHA-256 of a
     deterministic RSA PKCS#1 v1.5 signature over a stored challenge) and `UserConsentVerifier` (presence).
   - macOS: `vault_darwin.go`, cgo, LocalAuthentication + data-protection Keychain item with
     `kSecAccessControlBiometryCurrentSet`. Without the keychain entitlement (unsigned/ad-hoc builds)
     it falls back to presence-only, and Settings says so.
   - Linux / no cgo: `vault_other.go`, option hidden.
   - UI: Settings › Account › Security toggle and "Lock now"; one-time offer after first sign-in; full-window
     lock screen with "Sign in another way"; "Lock Argus" in the tray while on; account delete and
     switching off ask again. Biometry change → `ErrInvalidated` → signed out here with a plain message.
   - New names (Argus-owned, not exceptions): prefs `~/.argus/desktop/biolock.json` (no secrets),
     blob prefix `argus-biolock-v1`.
5. **Release.** `VERSION` and `wails.json` 0.20.0; CHANGELOG top entry.

## Tested here (Linux arm64 sandbox, Go 1.26)
See the MR description for the final run. Covered: `go build`/`go vet` with `-tags webkit2_41` (cgo, WebKit),
`go test ./internal/biolock ./internal/cloud`, `GOOS=windows CGO_ENABLED=0 go vet`,
`GOOS=darwin CGO_ENABLED=0 go vet ./internal/biolock`, `gofmt -l` clean, node tests under `ci/`
(contrast 24/24, nosquare 6/6, runevents, steps, handles, workpills, media). Nine node suites fail
identically on `main` because jsdom has no canvas.

## Not tested (needs hardware or signing)
- **Windows Hello**: WinRT IIDs and vtable slots in `vault_windows.go` were written by hand and have never
  run. Test on a Windows 11 machine with Hello set up: enable, restart, unlock, cancel, delete account,
  remove a fingerprint (expect sign-out), and the no-Hello case (option hidden).
- **Touch ID**: `vault_darwin.go` hasn't been compiled (no macOS SDK here). The macOS job in
  `.github/workflows/build.yml` doesn't codesign, so expect presence-only until signing is added.
- `build/darwin/iconfile.icns` matches `Info.plist`'s `iconfile`; whether Wails regenerates it wasn't checked.
- Linux hicolor icons install from `build.yml` and `packaging/arch/PKGBUILD`; not installed and checked.
- One-click login wasn't clicked through end to end in this session.
- The GitHub mirror (`roxaninchue/ARGUS-Desktop`) may only mirror protected branches; Actions may not have run.

## Needs a server or gateway change (none made)
- Gateway still speaks `X-Blaze-*`, `blaze_*` fields, `blaze-auto`; switch `internal/cloudai` when it accepts Argus names.
- `argus://auth/cb` would need the blaze-auth Worker to accept it. Loopback works without it.
- Phone pairing stays `blaze://pair` until Android accepts `argus://`.

## Owner decisions
- Accept the kept gateway, sync and `blaze://pair` names for 0.20.0.
- macOS signing (for key-bound Touch ID) or presence-only for 0.20.0.
- Whether `argus://auth/cb` is wanted.
- Untick "Mirror only protected branches" in GitLab if the branch hasn't reached GitHub.
- Blaze CLI still uses `~/.blaze`, so Desktop no longer shares keys, MCP servers or skills with it.
