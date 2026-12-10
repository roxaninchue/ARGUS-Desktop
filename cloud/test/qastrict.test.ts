// QA 2026-12-10: adding a first password to a Google/GitHub account takes the second factor when 2FA is on.
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import worker from "../src/index";
import { totpAt, timeStep } from "../src/mfa";
import type { Env } from "../src/util";

class FakeKV {
  m = new Map<string, { v: string; exp: number }>();
  async get(k: string, type?: string): Promise<any> {
    const e = this.m.get(k);
    if (!e || (e.exp && e.exp < Date.now())) return null;
    return type === "json" ? JSON.parse(e.v) : e.v;
  }
  async put(k: string, v: string, o?: { expirationTtl?: number }) {
    this.m.set(k, { v, exp: o && o.expirationTtl ? Date.now() + o.expirationTtl * 1000 : 0 });
  }
  async delete(k: string) { this.m.delete(k); }
}

const BASE = "https://auth.example.workers.dev";
const SITE = "https://site.example.pages.dev";
let env: Env;
let ipN = 0;
function call(method: string, path: string, body?: unknown, headers: Record<string, string> = {}) {
  const h: Record<string, string> = { "CF-Connecting-IP": `10.77.${ipN}.1`, ...headers };
  if (body !== undefined) h["Content-Type"] = "application/json";
  return worker.fetch(new Request(BASE + path, { method, headers: h, body: body === undefined ? undefined : JSON.stringify(body) }), env);
}
const auth = (t: string) => ({ Authorization: `Bearer ${t}` });
const j = async (r: Response) => (await r.json()) as any;

async function githubSession(email: string, subject: number) {
  vi.stubGlobal("fetch", async (u: string) => {
    if (u.includes("access_token")) return new Response(JSON.stringify({ access_token: "gho_x", token_type: "bearer", scope: "read:user,user:email" }));
    if (u.endsWith("/user")) return new Response(JSON.stringify({ id: subject, login: "qa", name: "QA", avatar_url: "https://a/x.png" }));
    if (u.endsWith("/user/emails")) return new Response(JSON.stringify([{ email, primary: true, verified: true }]));
    return new Response("{}", { status: 404 });
  });
  let r = await call("GET", `/v1/auth/github/web?return=${encodeURIComponent(SITE + "/account")}`);
  const a = new URL(r.headers.get("Location") as string);
  r = await call("GET", `/oauth/github/callback?state=${a.searchParams.get("state")}&code=c`);
  const back = new URL(r.headers.get("Location") as string);
  const code = new URLSearchParams(back.hash.slice(1)).get("bz_oauth");
  return j(await call("POST", "/v1/auth/web/redeem", { code }));
}

beforeEach(() => {
  ipN++;
  env = {
    KV: new FakeKV() as unknown as KVNamespace, BASE_URL: BASE, PBKDF2_ITERATIONS: "10000",
    ALLOWED_ORIGINS: SITE, GITHUB_CLIENT_ID: "x", GITHUB_CLIENT_SECRET: "y",
  } as Env;
});
afterEach(() => { vi.unstubAllGlobals(); });

describe("QA strict: first password on a 2FA account", () => {
  it("needs the app code, and ends other sessions", async () => {
    const s = await githubSession("qa@example.com", 77);
    const setup = await j(await call("POST", "/v1/auth/2fa/setup", {}, auth(s.token)));
    const t = timeStep();
    expect((await call("POST", "/v1/auth/2fa/enable", { code: await totpAt(setup.secret, t) }, auth(s.token))).status).toBe(200);
    const other = await githubSession("qa@example.com", 77); // second device: answers mfa_required or a session
    expect((await call("POST", "/v1/auth/password/set", { password: "added-password" }, auth(s.token))).status).toBe(401);
    const r = await call("POST", "/v1/auth/password/set", { password: "added-password", code: await totpAt(setup.secret, t + 1) }, auth(s.token));
    expect(r.status).toBe(200);
    expect((await j(r)).user.has_password).toBe(true);
    if (other && other.token) expect((await call("GET", "/v1/me", undefined, auth(other.token))).status).toBe(401);
    expect((await call("GET", "/v1/me", undefined, auth(s.token))).status).toBe(200);
  });
  it("without 2FA a session alone still adds the first password", async () => {
    const s = await githubSession("plain@example.com", 78);
    expect((await call("POST", "/v1/auth/password/set", { password: "added-password" }, auth(s.token))).status).toBe(200);
  });
});
