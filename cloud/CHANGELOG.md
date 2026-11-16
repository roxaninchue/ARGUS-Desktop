# blaze-auth changelog

## 0.10.0 (2026-11-16, NOT deployed): the account lock
Nobody uses Argus without a real, verified email address. The server enforces it; apps only mirror it.
- **Sign-up is verified by an emailed code.** `POST /v1/auth/signup {email, password, name?, client?, device?}` -> `202 {verify_required:true, verify_token, email_hint}`; the account is made unverified and a 6-digit code (10 min) is mailed. No session any more. `POST /v1/auth/signup/verify {verify_token, code, client?}` -> `200 {token, user}` (marks the email verified, then the normal sign-in, so 2FA still answers `401 mfa_required`). `POST /v1/auth/signup/resend {verify_token}` -> `{ok:true}`. Wrong code `400 {error:"invalid_code", tries_left}`; 5 wrong codes kill the token; an expired code or a dead / unknown token `400 {error:"verify_expired"}`. The token lasts 1 h and gets 3 mails (the first included; then `429 rate_limited`). Without the mailer sign-up answers `503 not_configured`. (`src/verify.ts`)
- **Password sign-in on an unverified account** -> `403 {error:"email_unverified", verify_token, email_hint}` and a code is mailed; `/v1/auth/signup/verify` finishes it. On a disposable address -> `403 {error:"disposable_email"}`.
- **Disposable and dead domains are refused** (`src/disposable.ts`, `src/disposable-list.ts`): the disposable-email-domains blocklist (10,274 domains, commit 3cb930c, CC0) embedded as a Set, matching the domain or any parent domain; then MX / A over DNS-over-HTTPS (cloudflare-dns.com, application/dns-json), cached in KV `mx:<domain>` for a day. No MX (or only a null MX) and no A, or NXDOMAIN, is refused; a DoH failure lets the address through and isn't cached. Sign-up `400 {error:"disposable_email"}`. `/health` and `/v1/providers` carry `disposable_list_version` (`dea-3cb930c-10274`); `/health` also `disposable_list_size`; `/v1/providers.signup_verify: true`.
- **One account per inbox.** Canonical address: lowercase, `+tag` dropped for every domain, Gmail dots dropped and googlemail.com read as gmail.com. KV `canon:<sha256>` -> user id (written by createUser, removed on account deletion). Sign-up and a new Google/GitHub account answer `409 email_taken` when the canonical address is in use. The address is stored as typed (lowercased).
- **Google / GitHub sign-in (app, web, loopback):** a provider without a verified email fails with `email_unverified` (no more `@users.blaze.invalid` placeholder accounts); a verified but disposable one with `disposable_email`; an inbox taken under another spelling with `email_taken`. Errors go back through the existing paths (`blaze://auth/cb?error=`, loopback `?error=`, web `#bz_oauth_error=`). An already linked account that is locked (an old placeholder) fails the same way.
- **Locked accounts have no sessions.** Every Bearer call (`/v1/me`, keys, skills, avatar, 2FA, password set, device approve, ...) of an account that is unverified or has a disposable address answers `403 {error:"account_locked", reason:"email_unverified"|"disposable_email"}`. `/v1/logout` and `/v1/account/delete` still work. `createSession` refuses a locked account too (device poll, 2FA verify, redeem). Old throwaway / unverified accounts are blocked at their next request; no migration.
- **Tighter sign-up limits:** 5 an hour per IP (per-isolate softLimit + KV counter, every sign-up counts), 3 new accounts a day per canonical address and per `device` (opaque app-install id, stored only hashed) -> `429 {error:"rate_limited"}`. `/v1/auth/signup/verify` and `/resend` are in the hard per-IP and per-token limits; sign-up is also limited per email.
- Tests: new `test/v0100.test.ts`; `test/kit.ts` (sign-up + emailed code helpers) and `test/setup.ts` (no test reaches real DNS); older tests now sign up through the code.
- Clients that must add the verify step before this is deployed: Argus Android, Argus Desktop, blaze-site (web), Argus CLI.

## 0.9.7 / 0.9.6 / 0.9.5 / 0.9.4 / 0.9.3
- See the git history of `cloud/`: device-code state in a Durable Object with long-poll (0.9.7), per-session index keys (0.9.6), `blaze://auth/cb` app redirect (0.9.5), Workers Rate Limiting (0.9.4), profile pictures (0.9.3).

## 0.9.2 (2026-10-20)
- Device-code sign-in for terminals (RFC 8628 shaped): POST /v1/auth/device/start, /poll, /approve (Bearer), /deny, GET /v1/auth/device/info. user_code ABCD-EFGH (no 0/O/1/I), TTL 600 s, interval 5 s, single use. verification_uri https://blazeinchue.pages.dev/device (GET /device on this worker redirects there).

## 0.9.1 (2026-10-20)
- Emailed two-factor codes. `mfa_required` now carries `methods` (app, email, recovery) and a masked `email_hint`.
- `POST /v1/auth/2fa/email {mfa_token}` emails a 6-digit sign-in code (10 min, 3 sends per sign-in). `/v1/auth/2fa/verify` accepts it like an app code.
- `POST /v1/auth/2fa/email/send {purpose}`, `/email/enable {code}`, `/email/disable {code}` (Bearer) let accounts with no authenticator app use emailed codes as their second factor.
- `publicUser.two_factor_methods {app, email}`; `/v1/providers.two_factor_methods`.

## 0.9.0 (prepared 2026-10-20, NOT deployed; live is 0.5.0, so 0.6.0-0.8.0 ship with it)

- **Web sign-in with Google and GitHub.** `GET /v1/auth/{google|github}/web?return=<url>` (`return` must be https on
  an `ALLOWED_ORIGINS` origin) reuses the existing callback (`BASE_URL/oauth/<p>/callback`, state `flow:"web"`), finds
  or creates the account like app sign-in, and redirects to `<return>#bz_oauth=<one-time code>` or
  `#bz_oauth_error=<code>`. `POST /v1/auth/web/redeem {code, client}` -> `{token, user}`; codes are single use, 120 s,
  and only redeem from the origin that started them.
- **Password reset / set.** `POST /v1/auth/password/forgot {email, return?}` always answers `200 {ok:true}`; limited per
  IP and per address; mails a 1-hour single-use link (`<return origin or https://blazeinchue.pages.dev>/?reset=<token>#reset`)
  through blaze-gateway (`GATEWAY` service binding, `POST https://gateway/internal/mail`, `X-Internal-Token` =
  secret `INTERNAL_TOKEN`). `POST /v1/auth/password/reset {token, password}` sets the password, marks the email
  verified and ends every session. `POST /v1/auth/password/set` (Bearer) `{password, current_password?}`; changing an
  existing password signs out the other devices.
- **Two-factor (TOTP).** `POST /v1/auth/2fa/setup|enable|disable` (Bearer) and `POST /v1/auth/2fa/verify
  {mfa_token, code}`. 10 recovery codes, stored hashed, each single use. Password login, web redeem and app OAuth
  redeem answer `401 {error:"mfa_required", mfa_token}` when 2FA is on (5 min, single use, 5 tries).
- A verified Google/GitHub email taking over an unverified password account, or a reset on an unverified account,
  also drops any 2FA on it (it can't lock the real owner out).
- `user` adds `two_factor` (`has_password` was already there). `/v1/providers` adds `web_login: true`,
  `password_reset` (true when `GATEWAY` and `INTERNAL_TOKEN` are both set) and `two_factor: true`.
- `wrangler.toml`: `[[services]] GATEWAY -> blaze-gateway`; `ALLOWED_ORIGINS` = Netlify + Pages site; secret
  `INTERNAL_TOKEN` documented. CORS methods unchanged (GET, POST, OPTIONS). No new KV namespace, no D1.
- Needs blaze-gateway 0.6.3+ (`POST /internal/mail`) for reset mail.

## Earlier

- 0.6.0 `/v1/keys` model-key sync; `/v1/comments` pinned comments for shipped pages; 0.8.0 `/v1/skills` skill sync and
  the GitHub `workflow` scope. See the git history of `cloud/` and the README.
