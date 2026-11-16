// 0.10.0: who may hold an Argus account.
//   - Disposable / throwaway domains (embedded list, the domain or any parent domain) are refused.
//   - A domain that can't receive mail (no MX and no A record, checked over DNS-over-HTTPS) is refused.
//     DoH answers are cached in KV for a day (mx:<domain> = "1" | "0"). If DoH itself fails, the address
//     is allowed: a DNS outage must not lock real people out.
//   - One account per canonical address: lowercased, "+tag" dropped for every domain, and for Gmail the dots
//     dropped and googlemail.com read as gmail.com. KV canon:<sha256(canonical)> -> user id.
// Errors: 400 {error:"disposable_email"} (sign-up), 403 {error:"disposable_email"} (sign-in),
// 403 {error:"account_locked", reason} (a session of a locked account, see lockReason).

import { Env, HttpError, sha256 } from "./util";
import { DISPOSABLE_DOMAINS, DISPOSABLE_LIST_VERSION } from "./disposable-list";

export { DISPOSABLE_LIST_VERSION };
export const DISPOSABLE_LIST_SIZE = DISPOSABLE_DOMAINS.size;
export const MX_CACHE_TTL = 86400;
export const DOH_URL = "https://cloudflare-dns.com/dns-query";

export function emailDomain(email: string): string {
  const at = email.lastIndexOf("@");
  return at < 0 ? "" : email.slice(at + 1).trim().toLowerCase().replace(/\.+$/, "");
}

/** The domain or any parent domain is on the disposable list (mail.mailinator.com counts as mailinator.com). */
export function isDisposableDomain(domain: string): boolean {
  const parts = domain.toLowerCase().replace(/\.+$/, "").split(".").filter(Boolean);
  for (let i = 0; i < parts.length - 1; i++) if (DISPOSABLE_DOMAINS.has(parts.slice(i).join("."))) return true;
  return false;
}

export function isDisposableEmail(email: string): boolean {
  const d = emailDomain(email);
  return !!d && isDisposableDomain(d);
}

/** The address one inbox is known by, for "one account per address". */
export function canonicalEmail(email: string): string {
  const e = email.trim().toLowerCase();
  const at = e.lastIndexOf("@");
  if (at < 1) return e;
  let local = e.slice(0, at);
  let domain = e.slice(at + 1);
  const plus = local.indexOf("+");
  if (plus > 0) local = local.slice(0, plus);
  if (domain === "googlemail.com") domain = "gmail.com";
  if (domain === "gmail.com") local = local.replace(/\./g, "");
  return `${local}@${domain}`;
}

export async function canonKey(email: string): Promise<string> {
  return `canon:${await sha256(canonicalEmail(email))}`;
}

// ---------------- DNS (MX / A) ----------------

export interface DohAnswer { Status: number; Answer?: { type: number; data: string }[] }
type DohQuery = (name: string, type: "MX" | "A") => Promise<DohAnswer>;

const realDoh: DohQuery = async (name, type) => {
  const r = await fetch(`${DOH_URL}?name=${encodeURIComponent(name)}&type=${type}`, { headers: { Accept: "application/dns-json" } });
  if (!r.ok) throw new Error("doh_http_" + r.status);
  const d = (await r.json()) as DohAnswer;
  if (typeof d?.Status !== "number") throw new Error("doh_bad_answer");
  return d;
};
let doh: DohQuery = realDoh;
/** Tests swap the resolver; null puts the real DoH call back. */
export function setDohResolver(f: DohQuery | null): void {
  doh = f || realDoh;
}

/** true: has a usable MX (not the RFC 7505 null MX) or an A record. false: neither / NXDOMAIN. null: DNS failed. */
async function resolvesMail(domain: string): Promise<boolean | null> {
  try {
    const mx = await doh(domain, "MX");
    if (mx.Status === 3) return false; // NXDOMAIN
    if (mx.Status !== 0) return null; // SERVFAIL etc.: unknown
    const real = (mx.Answer || []).filter(a => a.type === 15 && !/^\s*\d+\s+\.?\s*$/.test(a.data));
    if (real.length) return true;
    const a = await doh(domain, "A");
    if (a.Status === 3) return false;
    if (a.Status !== 0) return null;
    return (a.Answer || []).some(x => x.type === 1);
  } catch {
    return null;
  }
}

/** Cached for a day. A DNS failure isn't cached and counts as "can receive mail". */
export async function domainReceivesMail(env: Env, domain: string): Promise<boolean> {
  const k = `mx:${domain}`;
  const c = await env.KV.get(k);
  if (c === "1") return true;
  if (c === "0") return false;
  const ok = await resolvesMail(domain);
  if (ok === null) return true;
  await env.KV.put(k, ok ? "1" : "0", { expirationTtl: MX_CACHE_TTL });
  return ok;
}

/** For a new account (sign-up, first Google/GitHub sign-in): list first, then DNS. Throws [status] disposable_email. */
export async function assertRealEmail(env: Env, email: string, status = 400): Promise<void> {
  const d = emailDomain(email);
  if (!d || isDisposableDomain(d)) throw new HttpError(status, "disposable_email");
  if (!(await domainReceivesMail(env, d))) throw new HttpError(status, "disposable_email");
}
