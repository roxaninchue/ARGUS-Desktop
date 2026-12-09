# Blaze → Argus (Desktop 0.20.0)

Theme and tokens follow Argus Android (BlazeMobile `docs/RENAME-ARGUS.md`, `docs/BRAND.md`).
The owner's rule for Desktop: nobody uses it yet, so **everything is renamed, with no back-compat or migration**.
The only things kept are names of live systems outside this repo; each one is listed below with where it appears.

## One-line future rename
- Go: `internal/brand/brand.go` — `NAME = "Argus"`, `UPPER = "ARGUS"`, `MAKER = "Blazeinchue"`, `BYLINE`
  ("Argus by Blazeinchue"), `TierLabels`. Every non-test Go string literal that said the name now reads
  `brand.NAME` / `brand.UPPER` (rewritten with a go/ast tool, so values are byte-identical).
- Frontend: `frontend/dist/brandname.js` — `BrandName.NAME`, `BrandName.UPPER`, `BrandName.MAKER`,
  `BrandName.BYLINE`, loaded first by `index.html`. Frontend string literals and template text use it, except
  `{ id, name, desc }` registry entries (internal/selfknow reads those out of the source with regexps) and the
  files the node tests `require()` on their own (`steps.js`, `privacy.js`, `runEvents.js`, `filter.js`,
  `media-logic.js`).
- Places that can't read a constant and must be changed by hand on a future rename: `wails.json`,
  `internal/persona/v1.json`, `frontend/dist/index.html` (title and static text), `skills/**/SKILL.md`,
  `packaging/linux/argus.desktop`, `packaging/arch/PKGBUILD`, `build/darwin/Info.plist`, `.github/workflows/*.yml`,
  docs, CSS class names and storage keys (`argus-*`, `argus.*`).

## What changed
- Go module `github.com/lacksonkapapahue/argus-desktop`; identifiers (`ArgusRouter`, `RoleArgus`, `argusToken`…),
  files and folders (`skills/web-design-argus-classic`, `packaging/linux/argus.desktop`,
  `docs/plans/plan-argus-link.md`, `docs/history/plans/plan-argusrouter.md`, `docs/brand/argus-orb-halo.svg`).
- App: product name, window and tray (`Argus`, "Open Argus", "Quit Argus"), notifications, About
  ("Argus by Blazeinchue"), onboarding, persona and every system prompt ("You are Argus"), tool names
  (`about_argus`, `update_argus`), skills and docs.
- Data and settings: `~/.blaze` → `~/.argus` (and `argus.db`), `BLAZE_*` env → `ARGUS_*` (`ARGUS_HOME`,
  `ARGUS_CLOUD_URL`, `ARGUS_GATEWAY_URL`, `ARGUS_ALLOW_UNSIGNED_UPDATE`, `ARGUS_DEV`…), keychain entries
  (service `argus-cli`; accounts `argus-account:session`, `argus-sync:key:<id>`), localStorage keys, autostart entries
  (`com.argus.desktop`, `argus-desktop.desktop`). Desktop no longer shares `~/.blaze` or the `blaze-cli`
  keychain with Blaze CLI.
- Local wire names that both ends live in this repo: `ArgusRouter` (`X-ArgusRouter-*`, `X-Argus-Token`,
  `argus_model`), the studio preview routes (`/__argus/...`), `argus.postkit/1` + `x-argus-rules`.
- Custom URL scheme `argus://` (wails.json protocol, connector callback `argus://connector/oauth_callback`,
  OS hand-off in `connectors.go` / `shell.go`).
- Packages: wails `name`/`outputfilename`/`productName` = Argus (`Argus.exe`, `Argus.app`); CI assets
  `argus-desktop-v<V>-windows-amd64-setup.exe` / `-portable.exe`, `argus-desktop-v<V>-macos-universal.dmg`,
  `argus-desktop_<V>_amd64.deb`, `argus-desktop-<V>-1-x86_64.pkg.tar.zst`, `argus-desktop-v<V>-linux-amd64.tar.gz`
  (the updater matches assets by suffix, so the prefix change needs no code change).
- Model tiers: Insight (fast), Oracle (balanced), Panoptes (deepest) as `brand.TierLabels`. Desktop has no tier
  picker yet; the ids the gateway reads (`blaze_family`) stay spark / flare / inferno, as on Android.

## Deliberately kept (they name live things outside this repo)
| Kept | Why | Where |
|---|---|---|
| `Blazeinchue` (maker) | the company | `wails.json` (author, companyName, copyright), `LICENSE`, `internal/brand/brand.go`, `frontend/dist/brandname.js`, `frontend/dist/about.js`, `frontend/dist/privacy.js`, `internal/privacy/privacy.go`, `internal/selfknow/selfknow.go`, `app.go` (comment), tests `owner_guard_test.go`, `internal/privacy/owner_test.go`, `internal/selfknow/selfknow_test.go`, `ci/workpills.test.js` |
| `https://blazeinchue.pages.dev/...` (update `dl/desktop`, `versions.json`, `download`, `persona.json`, `device`, `schemas/postkit-1.json`, `/ai`) | deployed downloads site | `update.go`, `internal/persona/persona.go`, `internal/postkit/postkit.go` + `postkit.schema.json`, `internal/llm/llm.go`, `internal/router/forward.go`, `internal/media/store.go`, `media_app.go`, `cloudsync_app.go`, `internal/selfknow/selfknow.go`, `frontend/dist/about.js`, `frontend/dist/shell.js`, `packaging/arch/PKGBUILD`, `README.md`, `cloud/src/{device,index,password,util}.ts`, `cloud/wrangler.toml`, `cloud/README.md`, tests |
| `blazeinchue.netlify.app` | deployed site (old address, still allowed by the Worker) | `skills/web-design-argus-classic/SKILL.md`, `skills/index.json`, `docs/history/plans/plan-v0.7.0.md`, `ci/mock.js`, `cloud/test/v09{0,1,2}.test.ts` |
| `*.blaze-app.workers.dev` (`blaze-auth.`, `blaze-gateway.`, `ai.`) | deployed Worker hosts | `internal/cloud/cloud.go`, `internal/cloudai/client.go`, `internal/cloudsync/client.go`, `internal/selfknow/selfknow.go`, `ci/mock.js`, `cloud/wrangler.toml`, docs and tests |
| Worker names `blaze-auth`, `blaze-gateway` (health `service`, package name, User-Agent, comments naming the Worker) | deployed Worker names | `cloud/package.json`, `cloud/wrangler.toml`, `cloud/src/index.ts` (`/health`), `cloud/src/providers.ts` (UA), comments in `account.go`, `internal/cloud`, `internal/keystore`, `frontend/dist/account.js`, `shell.js`, `shell.css`, docs, tests |
| Gateway wire protocol: `X-Blaze-*` headers (`Turn`, `Prefer`, `Provider`, `Model`, `TTFB-Ms`, `TTFT-Ms`, `Hedged`, `Fast-Lane`, `Fallback`, `Lane`, `Tools-Dropped`, `Replay`, `Plan`, `Requests-*`, `Tokens-*`, `Quota-Reset`), body fields `blaze_task`, `blaze_avoid`, `blaze_tools`, error code `blaze_models_busy`, model id `blaze-auto` | the deployed gateway (0.8.66) still reads and sends exactly these; its 0.8.63/0.8.64 changelog keeps them on purpose ("X-Blaze-* headers, blaze_* body fields… blaze-* model ids… unchanged"). Renaming them would silently drop routing hints, quotas and avoid-lists. The brief assumed the gateway already speaks `X-Argus-*`; it does not. | `internal/cloudai/{client,cloud,turn,usage}.go`, `app.go`, `trace_app.go`, `models.go`, `cloudmodels_app.go` (comments), tests in `internal/cloudai`, `models_test.go`, `docs/history/PROGRESS-cloud.md` |
| Sync AADs `blaze-keys-v1`, `blaze-skills-v1`, `blaze-sync-v1`, check text `blaze-sync-check-v1` | shared with the phone and CLI; changing them makes every synced blob unreadable | `internal/keystore/sync.go`, `internal/cloudsync/crypto.go`, `cloudsync_app.go` (comment), `cloud/src/skills.ts`, `cloud/README.md`, `internal/cloudsync/sync_test.go` |
| Sync chat role value `"BLAZE"` (`cloudsync.RoleArgus`) | the phone's wire value for assistant messages | `internal/cloudsync/chat.go`, `internal/cloudsync/sync_test.go` |
| `internal/cloudsync/testdata/mobile_vectors.json` (whole file, incl. `msg_blaze`) | golden vectors sealed by the phone's code | that file |
| Phone pairing link `blaze://pair?...` | Argus Android's `DesktopLink.kt` only accepts scheme `blaze`, host `pair` | `pair.go`, `pair_test.go`, `ci/mock.js`, `docs/plans/plan-argus-link.md` |
| `blaze://auth/cb` and `users.blaze.invalid` in the Worker source | the deployed blaze-auth Worker only accepts this app redirect (Android uses it); synthetic account emails already stored | `cloud/src/index.ts`, `cloud/src/util.ts`, `cloud/src/accounts.ts`, `cloud/test/v095.test.ts`. Desktop sign-in uses the loopback redirect, so Desktop itself never needs it. |
| `cloud/wrangler.toml`, `cloud/CHANGELOG.md`, `cloud/package-lock.json` (untouched) | deployed Worker config and history | those files |
| Update-signing public key (`updsig.PublicKey`) and the GitHub secret name `BLAZE_UPDATE_SIGNING_KEY` (+ `_HEX` mention) | repo setting on the GitHub mirror; key unchanged | `.github/workflows/build.yml`, `ci/sign/main.go`, `internal/updsig/updsig.go`, `update_verify.go`, `README.md`, `docs/history/plans/STATUS.md` |
| Repo names `Blaze-dekstop`, `Blaze-agent`, `Blaze-cli`, `BlazeMobile`, `BlazeAssistant`, `lacksonkapapahue/...` | real repositories | `ci/mock.js`, `ci/nosquare.test.js`, `frontend/dist/bubbles.js`, `frontend/dist/chat.css`, `internal/keystore/{keystore,sync}.go`, `internal/selfknow/selfknow.go`, `docs/plans/*`, `docs/history/plans/*`, `docs/history/backlog-quality.md`, `docs/history/PROGRESS-cloud.md` |
| Android source names `com.blaze.assistant`, `BlazeGlass.kt`, `BlazeShapes`, `BlazeBrush` | kept on Android (its RENAME-ARGUS.md) | `pair.go`, `internal/media/logic.go`, `frontend/dist/edge.js`, `frontend/dist/progress.js`, `docs/plans/plan-argus-link.md`, `docs/history/plans/plan-{glass,mobile-design}.md` |
| `CHANGELOG.md` | old entries keep their wording | whole file (the 0.20.0 entry is added separately) |

## Changed alongside the rename
- `ci/__pycache__/` (committed by mistake) deleted and ignored.
- `internal/ocr/testdata/hello.png` redrawn with "Argus private vision" (the OCR test looks for the name).
- `skills/index.json` regenerated (it hashes each SKILL.md).
- `frontend/dist/accounts.css`: `.obpanel .obnav` rounds its bottom corners with long-hands instead of
  `border-radius: 0 0 …`, so `ci/nosquare.test.js` (first step of the CI Linux job) passes; same look.

## Not done here / follow-ups
- Gateway: if it ever adds `X-Argus-*` / `argus_*` aliases, switch `internal/cloudai` over and drop the exception.
- blaze-auth Worker: to let Desktop use an `argus://auth/cb` deep link, the Worker would need to accept it
  (server change + redeploy). Desktop's account sign-in uses the 127.0.0.1 loopback today and doesn't need it.
- Blaze CLI still uses `~/.blaze` and the `blaze-cli` keychain, so keys/MCP/skills are no longer shared with it.
- Old chats keep "Blaze" where it was saved in their text.
- Biometric unlock (0.20.0) uses Argus-only names: prefs `~/.argus/desktop/biolock.json`, sealed-blob
  prefix `argus-biolock-v1`. Nothing to keep there.
- Icons are generated from `build/icon/argus-mark.svg` with `go run ./build/icon`.
