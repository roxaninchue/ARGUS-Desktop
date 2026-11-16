// 0.10.0: email verification before the first session.
//   POST /v1/auth/signup         -> 202 {verify_required:true, verify_token, email_hint}  (index.ts signup)
//   POST /v1/auth/login          -> 403 {error:"email_unverified", verify_token, email_hint} on an unverified account
//   POST /v1/auth/signup/verify  {verify_token, code, client} -> 200 {token, user} (or 401 mfa_required)
//   POST /v1/auth/signup/resend  {verify_token} -> 200 {ok:true}
// KV verify:<sha256(token)> {uid, exp, code, code_exp, tries, sends}. The token lives 1 h; each emailed
// 6-digit code 10 min; 5 wrong codes kill the token; 3 emails per token (the first one included).

import { Env, HttpError, json, readJSON, clientIP, randomToken, sha256, softLimit } from "./util";
import { getUser, putUser, publicUser } from "./accounts";
import type { User } from "./accounts";
import { ECODE_TTL, hashEmailCode, maskEmail, newEmailCode } from "./mfa";
import { codeMail, sendMail, signInOrMfa } from "./password";
import { isDisposableEmail } from "./disposable";

export const VERIFY_TTL = 3600;
export const VERIFY_TRIES = 5;
export const VERIFY_SENDS = 3;
const TOKEN_RE = /^vt_[A-Za-z0-9_-]{20,100}$/;
const now = () => Math.floor(Date.now() / 1000);

interface VerifyRecord { uid: string; exp: number; code: string; code_exp: number; tries: number; sends: number }

const key = async (tok: string) => `verify:${await sha256(tok)}`;
const save = (env: Env, k: string, r: VerifyRecord) => env.KV.put(k, JSON.stringify(r), { expirationTtl: Math.max(60, r.exp - now()) });

async function mailCode(env: Env, u: User, code: string): Promise<void> {
  const ok = await sendMail(env, u.email, "Your Argus code: " + code, codeMail(code, "confirm your email and finish creating your Argus account"));
  if (!ok) console.error("verify mail not sent"); // the client can ask for another one (/signup/resend)
}

/** Opens a verification for [u] and emails the first code. */
export async function startVerify(env: Env, u: User): Promise<{ verify_token: string; email_hint: string }> {
  const tok = "vt_" + randomToken(32);
  const code = newEmailCode();
  const t = now();
  const rec: VerifyRecord = { uid: u.id, exp: t + VERIFY_TTL, code: await hashEmailCode(u.id, code), code_exp: t + ECODE_TTL, tries: 0, sends: 1 };
  await save(env, await key(tok), rec);
  await mailCode(env, u, code);
  return { verify_token: tok, email_hint: maskEmail(u.email) };
}

async function load(raw: unknown): Promise<{ k: string; tok: string }> {
  const tok = typeof raw === "string" ? raw : "";
  if (!TOKEN_RE.test(tok)) throw new HttpError(400, "verify_expired");
  return { k: await key(tok), tok };
}

export async function signupVerify(req: Request, env: Env): Promise<Response> {
  softLimit(`verify:ip:${clientIP(req)}`, 30, 600);
  const b = await readJSON(req);
  const { k } = await load(b.verify_token);
  const rec = await env.KV.get<VerifyRecord>(k, "json");
  if (!rec || rec.exp < now()) throw new HttpError(400, "verify_expired");
  if (rec.code_exp < now()) throw new HttpError(400, "verify_expired");
  const code = typeof b.code === "string" ? b.code.replace(/\s/g, "") : "";
  if (!/^\d{6}$/.test(code) || (await hashEmailCode(rec.uid, code)) !== rec.code) {
    rec.tries++;
    if (rec.tries >= VERIFY_TRIES) await env.KV.delete(k); // the token is dead
    else await save(env, k, rec);
    throw new HttpError(400, "invalid_code", { tries_left: Math.max(0, VERIFY_TRIES - rec.tries) });
  }
  await env.KV.delete(k); // single use
  const u = await getUser(env, rec.uid);
  if (!u) throw new HttpError(400, "verify_expired");
  if (isDisposableEmail(u.email)) throw new HttpError(403, "disposable_email");
  u.email_verified = true;
  await putUser(env, u);
  const token = await signInOrMfa(env, u, b.client); // 401 mfa_required when 2FA is on
  return json({ token, user: publicUser(u) });
}

export async function signupResend(req: Request, env: Env): Promise<Response> {
  softLimit(`verify:send:${clientIP(req)}`, 10, 600);
  const b = await readJSON(req);
  const { k } = await load(b.verify_token);
  const rec = await env.KV.get<VerifyRecord>(k, "json");
  if (!rec || rec.exp < now()) throw new HttpError(400, "verify_expired");
  if (rec.sends >= VERIFY_SENDS) throw new HttpError(429, "rate_limited", { retry_after: Math.max(1, rec.exp - now()) });
  const u = await getUser(env, rec.uid);
  if (!u) throw new HttpError(400, "verify_expired");
  const code = newEmailCode();
  rec.code = await hashEmailCode(u.id, code);
  rec.code_exp = Math.min(rec.exp, now() + ECODE_TTL);
  rec.sends++;
  await save(env, k, rec);
  await mailCode(env, u, code);
  return json({ ok: true });
}
