// blaze-auth 0.10.0: the account lock. Disposable / dead-domain emails, one account per inbox,
// sign-up verified by an emailed code, no session for unverified or disposable accounts.
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import worker from "../src/index";
import type { Env } from "../src/util";
import { b64url, sha256, hashPassword } from "../src/util";
import { canonicalEmail, isDisposableDomain, setDohResolver, DISPOSABLE_LIST_VERSION, DISPOSABLE_LIST_SIZE, domainReceivesMail } from "../src/disposable";
import { mailbox, MAIL_TOKEN } from "./kit";

class FakeKV {
  m = new Map<string, { v: string; exp: number }>();
  async get(k: string, type?: string): Promise<any> {
    const e = this.m.get(k);
    if (!e || (e.exp && e.exp < Date.now())) return null;
    return type === "json" ? JSON.parse(e.v) : e.v;
  }
  async put(k: string, v: string, o?: { expirationTtl?: number }) { this.m.set(k, { v, exp: o && o.expirationTtl ? Date.now() + o.expirationTtl * 1000 : 0 }); }
  async delete(k: string) { this.m.delete(k); }
  keys(prefix: string) { return [...this.m.keys()].filter(k => k.startsWith(prefix)); }
}

const BASE = "https://blaze-auth.blaze-app.workers.dev";
const SITE = "https://blazeinchue.pages.dev";
let kv: FakeKV;
let env: Env;
let mb: ReturnType<typeof mailbox>;
let ipN = 0;

function call(method: string, path: string, body?: unknown, headers: Record<string, string> = {}) {
  const h: Record<string, string> = { "CF-Connecting-IP": `10.100.${ipN}.1`, ...headers };
  if (body !== undefined) h["Content-Type"] = "application/json";
  return worker.fetch(new Request(BASE + path, { method, headers: h, body: body === undefined ? undefined : JSON.stringify(body) }), env);
}
const j = async (r: Response) => (await r.json()) as any;
const auth = (t: string) => ({ Authorization: `Bearer ${t}` });
const PW = "hunter2hunter2";

async function signup(email: string, extra: Record<string, unknown> = {}, ip?: string) {
  const r = await call("POST", "/v1/auth/signup", { email, password: PW, ...extra }, ip ? { "CF-Connecting-IP": ip } : {});
  return { status: r.status, body: await j(r) };
}
async function verified(email: string, extra: Record<string, unknown> = {}, ip?: string) {
  const s = await signup(email, extra, ip);
  expect(s.status).toBe(202);
  const r = await call("POST", "/v1/auth/signup/verify", { verify_token: s.body.verify_token, code: mb.lastCode(), client: "test" });
  expect(r.status).toBe(200);
  return j(r);
}
/** A session for an account written straight into KV, like one made before 0.10.0. */
async function legacy(email: string, verifiedFlag: boolean, ident?: { provider: string; subject: string }) {
  const id = "u_legacy" + Math.random().toString(36).slice(2, 8);
  const tok = "bz_" + "L".repeat(30) + id.slice(-6);
  const h = await sha256(tok);
  const t = Math.floor(Date.now() / 1000);
  const u = { id, email, name: "", avatar_url: "", email_verified: verifiedFlag, identities: ident ? [{ ...ident, email: null }] : [], sessions: [h], created_at: t, updated_at: t };
  await kv.put(`user:${id}`, JSON.stringify(u));
  await kv.put(`email:${email}`, id);
  await kv.put(`sess:${h}`, JSON.stringify({ uid: id, created: t, exp: t + 3600, client: "old" }));
  if (ident) await kv.put(`ident:${ident.provider}:${ident.subject}`, id);
  return { id, tok };
}

beforeEach(() => {
  kv = new FakeKV();
  ipN++;
  mb = mailbox();
  env = {
    KV: kv as unknown as KVNamespace, BASE_URL: BASE, PBKDF2_ITERATIONS: "10000", ALLOWED_ORIGINS: SITE,
    GITHUB_CLIENT_ID: "x", GITHUB_CLIENT_SECRET: "y", GATEWAY: mb.gw, INTERNAL_TOKEN: MAIL_TOKEN,
  };
});
afterEach(() => { vi.unstubAllGlobals(); vi.useRealTimers(); });

describe("disposable and dead-domain emails", () => {
  it("knows the list, matches parent domains, and reports its version", async () => {
    expect(DISPOSABLE_LIST_SIZE).toBeGreaterThan(5000);
    expect(isDisposableDomain("mailinator.com")).toBe(true);
    expect(isDisposableDomain("eu.mailinator.com")).toBe(true);
    expect(isDisposableDomain("gmail.com")).toBe(false);
    expect(isDisposableDomain("mailinator.example.org")).toBe(false); // only parents count, not children
    expect(await j(await call("GET", "/health"))).toMatchObject({ version: "0.10.0", disposable_list_version: DISPOSABLE_LIST_VERSION });
    expect((await j(await call("GET", "/v1/providers"))).disposable_list_version).toBe(DISPOSABLE_LIST_VERSION);
  });
  it("sign-up with a listed domain (or a subdomain of one) is 400 disposable_email and makes nothing", async () => {
    for (const e of ["x@mailinator.com", "x@eu.mailinator.com", "X@Guerrillamail.com"]) {
      const s = await signup(e);
      expect(s).toEqual({ status: 400, body: { error: "disposable_email" } });
    }
    expect(kv.keys("user:").length).toBe(0);
    expect(mb.mails.length).toBe(0);
  });
  it("a domain with no MX and no A record is refused; null MX + A, or a DNS failure, is allowed; answers are cached", async () => {
    const q: string[] = [];
    setDohResolver(async (name, type) => {
      q.push(`${name}/${type}`);
      if (name === "nomail.test") return { Status: 0, Answer: [] };
      if (name === "nx.test") return { Status: 3 };
      if (name === "webonly.test") return type === "MX" ? { Status: 0, Answer: [{ type: 15, data: "0 ." }] } : { Status: 0, Answer: [{ type: 1, data: "1.2.3.4" }] };
      if (name === "broken.test") throw new Error("network");
      if (name === "servfail.test") return { Status: 2 };
      return { Status: 0, Answer: [{ type: 15, data: "10 mx.example.net." }] };
    });
    expect((await signup("a@nomail.test")).body).toEqual({ error: "disposable_email" });
    expect((await signup("a@nx.test")).body).toEqual({ error: "disposable_email" });
    expect((await signup("a@webonly.test")).status).toBe(202);
    expect((await signup("a@broken.test")).status).toBe(202); // DoH down: let real people in
    expect(await kv.get("mx:broken.test")).toBeNull(); // ... and don't remember it
    expect((await signup("b@servfail.test", {}, "10.100.250.1")).status).toBe(202);
    expect(await kv.get("mx:nomail.test")).toBe("0");
    expect(await kv.get("mx:webonly.test")).toBe("1");
    const before = q.length;
    expect((await signup("b@nomail.test", {}, "10.100.251.1")).body).toEqual({ error: "disposable_email" });
    expect(q.length).toBe(before); // from the KV cache
  });
  it("the real resolver asks cloudflare-dns.com for application/dns-json", async () => {
    setDohResolver(null);
    const seen: { url: string; accept: string | null }[] = [];
    vi.stubGlobal("fetch", async (u: string, init: RequestInit) => {
      seen.push({ url: u, accept: new Headers(init.headers).get("Accept") });
      return new Response(JSON.stringify({ Status: 0, Answer: [{ type: 15, data: "5 mx.real.test." }] }));
    });
    expect(await domainReceivesMail(env, "real.test")).toBe(true);
    expect(seen[0]).toEqual({ url: "https://cloudflare-dns.com/dns-query?name=real.test&type=MX", accept: "application/dns-json" });
    vi.stubGlobal("fetch", async () => new Response("bad gateway", { status: 502 }));
    expect(await domainReceivesMail(env, "down.test")).toBe(true);
  });
});

describe("one account per inbox (canonical email)", () => {
  it("canonicalEmail: lowercase, +tag dropped everywhere, Gmail dots dropped, googlemail = gmail", () => {
    expect(canonicalEmail("J.Ohn.Doe+news@GoogleMail.com")).toBe("johndoe@gmail.com");
    expect(canonicalEmail("john.doe+x@gmail.com")).toBe("johndoe@gmail.com");
    expect(canonicalEmail("john.doe+x@outlook.com")).toBe("john.doe@outlook.com");
    expect(canonicalEmail("Ann@Example.com")).toBe("ann@example.com");
  });
  it("a second sign-up for the same inbox is 409 email_taken; the address is stored as typed (lowercased)", async () => {
    const a = await verified("John.Doe@Gmail.com");
    expect(a.user.email).toBe("john.doe@gmail.com");
    for (const e of ["johndoe@gmail.com", "j.o.h.n.d.o.e+x@googlemail.com", "JOHN.DOE+promo@gmail.com"])
      expect(await signup(e, {}, `10.100.${ipN}.${e.length}`)).toEqual({ status: 409, body: { error: "email_taken" } });
    await verified("ann+1@example.com", {}, "10.100.252.1");
    expect((await signup("ann+2@example.com", {}, "10.100.252.2")).body).toEqual({ error: "email_taken" });
    expect((await signup("a.nn@example.com", {}, "10.100.252.3")).status).toBe(202); // dots only matter on Gmail
  });
  it("account deletion frees the inbox", async () => {
    const a = await verified("free@example.com");
    expect((await call("POST", "/v1/account/delete", { confirm: "delete" }, auth(a.token))).status).toBe(200);
    expect(kv.keys("canon:").length).toBe(0);
    expect((await signup("free+again@example.com")).status).toBe(202);
  });
});

describe("sign-up -> emailed code -> verify", () => {
  it("202 without a session, then the code signs in", async () => {
    const s = await signup("Luke@Example.com", { name: "Luke", client: "Argus Android", device: "install-1" });
    expect(s.status).toBe(202);
    expect(Object.keys(s.body).sort()).toEqual(["email_hint", "verify_required", "verify_token"]);
    expect(s.body).toMatchObject({ verify_required: true, email_hint: "l**e@example.com" });
    expect(s.body.verify_token).toMatch(/^vt_/);
    expect(kv.keys("sess:").length).toBe(0);
    expect(mb.mails.length).toBe(1);
    expect(mb.mails[0]).toMatchObject({ to: "luke@example.com" });
    expect(mb.mails[0]!.text).toMatch(/Your Argus code is \d{6}/);
    const u = JSON.parse(kv.m.get(`user:${kv.m.get("email:luke@example.com")!.v}`)!.v);
    expect(u.email_verified).toBe(false);
    const bad = mb.lastCode() === "000000" ? "111111" : "000000";
    expect(await j(await call("POST", "/v1/auth/signup/verify", { verify_token: s.body.verify_token, code: bad }))).toEqual({ error: "invalid_code", tries_left: 4 });
    const r = await call("POST", "/v1/auth/signup/verify", { verify_token: s.body.verify_token, code: mb.lastCode(), client: "Argus Android" });
    expect(r.status).toBe(200);
    const v = await j(r);
    expect(v.token).toMatch(/^bz_/);
    expect(v.user).toMatchObject({ email: "luke@example.com", name: "Luke", email_verified: true, has_password: true });
    expect((await call("GET", "/v1/me", undefined, auth(v.token))).status).toBe(200);
    expect((await j(await call("POST", "/v1/auth/signup/verify", { verify_token: s.body.verify_token, code: mb.lastCode() }))).error).toBe("verify_expired"); // single use
    expect((await call("POST", "/v1/auth/login", { email: "luke@example.com", password: PW })).status).toBe(200);
  });
  it("5 wrong codes kill the token", async () => {
    const s = await signup("five@example.com");
    const bad = mb.lastCode() === "000000" ? "111111" : "000000";
    for (let i = 1; i <= 5; i++) expect(await j(await call("POST", "/v1/auth/signup/verify", { verify_token: s.body.verify_token, code: bad }))).toEqual({ error: "invalid_code", tries_left: 5 - i });
    const r = await call("POST", "/v1/auth/signup/verify", { verify_token: s.body.verify_token, code: mb.lastCode() });
    expect(r.status).toBe(400);
    expect((await j(r)).error).toBe("verify_expired");
    expect((await j(await call("POST", "/v1/auth/signup/resend", { verify_token: s.body.verify_token }))).error).toBe("verify_expired");
  });
  it("a code expires after 10 minutes (400 verify_expired); resend mails a new one; 3 sends per token", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    const s = await signup("late@example.com");
    const first = mb.lastCode();
    vi.setSystemTime(Date.now() + 601_000);
    expect(await j(await call("POST", "/v1/auth/signup/verify", { verify_token: s.body.verify_token, code: first }))).toEqual({ error: "verify_expired" });
    expect(await j(await call("POST", "/v1/auth/signup/resend", { verify_token: s.body.verify_token }))).toEqual({ ok: true });
    expect(mb.mails.length).toBe(2);
    expect(await j(await call("POST", "/v1/auth/signup/resend", { verify_token: s.body.verify_token }))).toEqual({ ok: true });
    const r = await call("POST", "/v1/auth/signup/resend", { verify_token: s.body.verify_token });
    expect(r.status).toBe(429);
    expect((await j(r)).error).toBe("rate_limited");
    expect(mb.mails.length).toBe(3);
    const latest = mb.lastCode();
    if (latest !== first) expect((await j(await call("POST", "/v1/auth/signup/verify", { verify_token: s.body.verify_token, code: first }))).error).toBe("invalid_code");
    expect((await call("POST", "/v1/auth/signup/verify", { verify_token: s.body.verify_token, code: latest })).status).toBe(200);
  });
  it("the token itself lasts an hour; junk tokens are verify_expired", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    const s = await signup("hour@example.com");
    vi.setSystemTime(Date.now() + 3601_000);
    expect((await j(await call("POST", "/v1/auth/signup/resend", { verify_token: s.body.verify_token }))).error).toBe("verify_expired");
    expect((await j(await call("POST", "/v1/auth/signup/verify", { verify_token: "nope", code: "123456" }))).error).toBe("verify_expired");
  });
  it("503 without the mailer (no account is made)", async () => {
    delete env.INTERNAL_TOKEN;
    expect(await signup("nomailer@example.com")).toEqual({ status: 503, body: { error: "not_configured" } });
    expect(kv.keys("user:").length).toBe(0);
  });
});

describe("password sign-in on a locked account", () => {
  it("unverified: 403 email_unverified with a verify token and a fresh code; the verify endpoint finishes it", async () => {
    await signup("slow@example.com");
    expect((await call("POST", "/v1/auth/login", { email: "slow@example.com", password: "wrong-password" })).status).toBe(401);
    const n = mb.mails.length;
    const r = await call("POST", "/v1/auth/login", { email: "slow@example.com", password: PW, client: "Argus Desktop" });
    expect(r.status).toBe(403);
    const d = await j(r);
    expect(d).toMatchObject({ error: "email_unverified", email_hint: "s**w@example.com" });
    expect(d.verify_token).toMatch(/^vt_/);
    expect(d.token).toBeUndefined();
    expect(mb.mails.length).toBe(n + 1);
    const v = await call("POST", "/v1/auth/signup/verify", { verify_token: d.verify_token, code: mb.lastCode(), client: "Argus Desktop" });
    expect(v.status).toBe(200);
    expect((await call("POST", "/v1/auth/login", { email: "slow@example.com", password: PW })).status).toBe(200);
  });
  it("disposable (an account from before 0.10.0): 403 disposable_email, nothing mailed", async () => {
    const { id } = await legacy("old@mailinator.com", true);
    const u = JSON.parse(kv.m.get(`user:${id}`)!.v);
    u.password_hash = await hashPassword(PW, 10000);
    await kv.put(`user:${id}`, JSON.stringify(u));
    const r = await call("POST", "/v1/auth/login", { email: "old@mailinator.com", password: PW });
    expect(r.status).toBe(403);
    expect(await j(r)).toEqual({ error: "disposable_email" });
    expect(mb.mails.length).toBe(0);
  });
});

describe("Google / GitHub sign-in", () => {
  function stubGitHub(emails: { email: string; primary?: boolean; verified: boolean }[], subject = 42) {
    vi.stubGlobal("fetch", async (u: string) => {
      if (u.includes("access_token")) return new Response(JSON.stringify({ access_token: "gho_x", token_type: "bearer", scope: "read:user,user:email" }));
      if (u.endsWith("/user")) return new Response(JSON.stringify({ id: subject, login: "luke", name: "Luke", avatar_url: "" }));
      if (u.endsWith("/user/emails")) return new Response(JSON.stringify(emails));
      return new Response("{}", { status: 404 });
    });
  }
  async function appLogin(redirect = "blaze://auth/cb"): Promise<URL> {
    const vb = new Uint8Array(32); crypto.getRandomValues(vb);
    const challenge = b64url(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(b64url(vb))));
    const r = await call("GET", `/v1/auth/github/start?state=${"s".repeat(24)}&code_challenge=${challenge}&code_challenge_method=S256&redirect=${encodeURIComponent(redirect)}`);
    const st = new URL(r.headers.get("Location")!).searchParams.get("state")!;
    const cb = await call("GET", `/oauth/github/callback?state=${st}&code=abc`);
    if (cb.status === 302) return new URL(cb.headers.get("Location")!);
    const m = /href="(blaze:\/\/auth\/cb\?[^"]+)"/.exec(await cb.text())!;
    return new URL(m[1]!.replace(/&amp;/g, "&"));
  }
  async function webLogin(): Promise<URL> {
    const r = await call("GET", `/v1/auth/github/web?return=${encodeURIComponent(SITE + "/")}`);
    const st = new URL(r.headers.get("Location")!).searchParams.get("state")!;
    return new URL((await call("GET", `/oauth/github/callback?state=${st}&code=abc`)).headers.get("Location")!);
  }
  const webErr = (u: URL) => new URLSearchParams(u.hash.slice(1)).get("bz_oauth_error");

  it("no verified email: email_unverified on the app redirect and the web fragment; no account (no placeholder)", async () => {
    stubGitHub([{ email: "l@example.com", primary: true, verified: false }]);
    const a = await appLogin();
    expect(a.searchParams.get("error")).toBe("email_unverified");
    expect(a.searchParams.get("code")).toBeNull();
    expect(webErr(await webLogin())).toBe("email_unverified");
    expect((await appLogin("http://127.0.0.1:53682/cb")).searchParams.get("error")).toBe("email_unverified");
    stubGitHub([]);
    expect(webErr(await webLogin())).toBe("email_unverified");
    expect(kv.keys("user:").length).toBe(0);
    expect(JSON.stringify([...kv.m.keys()])).not.toContain("blaze.invalid");
  });
  it("verified but disposable: disposable_email; verified and real: an account", async () => {
    stubGitHub([{ email: "x@mailinator.com", primary: true, verified: true }]);
    expect((await appLogin()).searchParams.get("error")).toBe("disposable_email");
    expect(webErr(await webLogin())).toBe("disposable_email");
    expect(kv.keys("user:").length).toBe(0);
    stubGitHub([{ email: "real@example.com", primary: true, verified: true }], 43);
    expect((await appLogin()).searchParams.get("code")).toBeTruthy();
    expect(kv.keys("user:").length).toBe(1);
  });
  it("a new provider account for an inbox already in use under another spelling: email_taken", async () => {
    await verified("john.doe@gmail.com");
    stubGitHub([{ email: "johndoe+gh@gmail.com", primary: true, verified: true }]);
    expect((await appLogin()).searchParams.get("error")).toBe("email_taken");
  });
  it("an old placeholder account (linked, no verified email) can't sign in any more", async () => {
    await legacy("github-42@users.blaze.invalid", false, { provider: "github", subject: "42" });
    stubGitHub([]);
    expect((await appLogin()).searchParams.get("error")).toBe("email_unverified");
  });
});

describe("sessions of locked accounts", () => {
  it("unverified or disposable: every authenticated call is 403 account_locked; sign-out and deletion still work", async () => {
    const un = await legacy("unv@example.com", false);
    const dis = await legacy("dis@mailinator.com", true);
    let r = await call("GET", "/v1/me", undefined, auth(un.tok));
    expect(r.status).toBe(403);
    expect(await j(r)).toEqual({ error: "account_locked", reason: "email_unverified" });
    expect(await j(await call("GET", "/v1/me", undefined, auth(dis.tok)))).toEqual({ error: "account_locked", reason: "disposable_email" });
    for (const [m, p] of [["GET", "/v1/keys"], ["GET", "/v1/skills"], ["POST", "/v1/auth/2fa/setup"], ["POST", "/v1/auth/password/set"]] as const)
      expect((await call(m, p, m === "POST" ? { password: "newpassword1" } : undefined, auth(un.tok))).status).toBe(403);
    const d = await j(await call("POST", "/v1/auth/device/start", { client: "Argus CLI" }));
    r = await call("POST", "/v1/auth/device/approve", { user_code: d.user_code }, auth(dis.tok));
    expect(r.status).toBe(403);
    expect((await j(r)).error).toBe("account_locked");
    expect((await call("POST", "/v1/logout", undefined, auth(un.tok))).status).toBe(200);
    expect((await call("POST", "/v1/account/delete", { confirm: "delete" }, auth(dis.tok))).status).toBe(200);
  });
});

describe("sign-up limits", () => {
  it("5 sign-ups an hour per IP", async () => {
    const ip = "10.100.200." + ipN;
    for (let i = 0; i < 5; i++) expect((await signup(`ip${i}@example.com`, {}, ip)).status).toBe(202);
    expect(await signup("ip5@example.com", {}, ip)).toMatchObject({ status: 429, body: { error: "rate_limited" } });
  });
  it("3 new accounts a day per app install (device)", async () => {
    for (let i = 0; i < 3; i++) expect((await signup(`dev${i}@example.com`, { device: "install-A" }, `10.100.201.${i}`)).status).toBe(202);
    expect(await signup("dev3@example.com", { device: "install-A" }, "10.100.201.9")).toMatchObject({ status: 429, body: { error: "rate_limited" } });
    expect((await signup("dev4@example.com", { device: "install-B" }, "10.100.201.10")).status).toBe(202);
    expect(JSON.stringify([...kv.m.keys()])).not.toContain("install-A"); // hashed
  });
  it("3 new accounts a day per canonical address", async () => {
    for (let i = 0; i < 3; i++) {
      const a = await verified(`cycle+${i}@example.com`, {}, `10.100.202.${i}`);
      expect((await call("POST", "/v1/account/delete", { confirm: "delete" }, auth(a.token))).status).toBe(200);
    }
    expect(await signup("cycle@example.com", {}, "10.100.202.9")).toMatchObject({ status: 429, body: { error: "rate_limited" } });
  });
});
