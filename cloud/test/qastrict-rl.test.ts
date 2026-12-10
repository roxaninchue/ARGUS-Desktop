// QA 2026-12-10 (QS-10): 2FA enable/disable code checks are under the hard per-account limit.
import { describe, it, expect } from "vitest";
import worker from "../src/index";
import type { Env } from "../src/util";
class KV { m = new Map<string, any>(); async get(k: string, t?: string) { const v = this.m.get(k); return v == null ? null : t === "json" ? JSON.parse(v) : v; } async put(k: string, v: any) { this.m.set(k, v); } async delete(k: string) { this.m.delete(k); } }
function rl(limit: number) { const c = new Map<string, number>(); return { seen: c, async limit({ key }: { key: string }) { const n = (c.get(key) || 0) + 1; c.set(key, n); return { success: n <= limit }; } }; }
describe("QS-10 2FA code endpoints are hard-limited per account", () => {
  for (const path of ["/v1/auth/2fa/disable", "/v1/auth/2fa/enable", "/v1/auth/2fa/email/disable", "/v1/auth/2fa/email/enable"]) {
    it(path, async () => {
      const acct = rl(3), ip = rl(1000);
      const env = { KV: new KV(), BASE_URL: "https://a", PBKDF2_ITERATIONS: "10000", ALLOWED_ORIGINS: "", RL_ACCT: acct, RL_IP: ip } as unknown as Env;
      const st: number[] = [];
      for (let i = 0; i < 5; i++) {
        st.push((await worker.fetch(new Request("https://a" + path, { method: "POST", headers: { "Content-Type": "application/json", "CF-Connecting-IP": "10.9." + i + ".1", Authorization: "Bearer stolen-session" }, body: JSON.stringify({ code: "000000" }) }), env)).status);
      }
      expect(st.slice(3)).toEqual([429, 429]);
      expect([...acct.seen.keys()].some(k => k.startsWith("mfaset:"))).toBe(true);
    });
  }
});
