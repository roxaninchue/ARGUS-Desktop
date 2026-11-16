// 0.10.0 test helpers: sign-up now ends in an emailed code, so tests that just need an account go through
// signup -> (read the code from a captured mail) -> /v1/auth/signup/verify.
import type { Env } from "../src/util";

type Send = (path: string, body: unknown) => Promise<Response>;
export const MAIL_TOKEN = "internal-token-0123456789abcdefghijkl";

/** A GATEWAY stand-in that keeps every mail it is asked to send. */
export function mailbox() {
  const mails: { to: string; subject: string; text: string }[] = [];
  const gw = { fetch: async (_u: string, init: RequestInit) => { mails.push(JSON.parse(String(init.body))); return new Response('{"ok":true}'); } } as unknown as Fetcher;
  return { mails, gw, lastCode: () => /(\d{6})/.exec(mails[mails.length - 1]?.text || "")?.[1] || "" };
}

/** Runs [fn] with a capturing mailer installed on [env]; the test's own GATEWAY / INTERNAL_TOKEN come back afterwards. */
export async function withMailbox<T>(env: Env, fn: (mb: ReturnType<typeof mailbox>) => Promise<T>): Promise<T> {
  const mb = mailbox();
  const g = env.GATEWAY, t = env.INTERNAL_TOKEN;
  env.GATEWAY = mb.gw;
  env.INTERNAL_TOKEN = MAIL_TOKEN;
  try { return await fn(mb); } finally {
    if (g) env.GATEWAY = g; else delete env.GATEWAY;
    if (t) env.INTERNAL_TOKEN = t; else delete env.INTERNAL_TOKEN;
  }
}

/** Sign-up without verifying: the account exists, unverified, and has no session. */
export async function signUpOnly(send: Send, env: Env, body: Record<string, unknown>): Promise<{ status: number; body: any }> {
  return withMailbox(env, async () => { const r = await send("/v1/auth/signup", body); return { status: r.status, body: await r.json() }; });
}

/** Sign-up + verify: a verified account and its first session ({token, user}). */
export async function signUpVerified(send: Send, env: Env, body: Record<string, unknown>): Promise<any> {
  return withMailbox(env, async mb => {
    const r = await send("/v1/auth/signup", body);
    const s: any = await r.json();
    if (r.status !== 202) throw new Error(`signup ${r.status} ${JSON.stringify(s)}`);
    const v = await send("/v1/auth/signup/verify", { verify_token: s.verify_token, code: mb.lastCode(), client: body.client });
    const out: any = await v.json();
    if (v.status !== 200) throw new Error(`verify ${v.status} ${JSON.stringify(out)}`);
    return out;
  });
}
