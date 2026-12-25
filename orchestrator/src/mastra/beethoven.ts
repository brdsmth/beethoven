// The few calls workflows make to Beethoven. Steps stay thin: everything
// about running agents, asking people and approving stays in Beethoven.
import { z } from 'zod';

const base = () => process.env.BEETHOVEN_URL ?? 'http://127.0.0.1:7171';

export const sessionSchema = z.object({
  id: z.string(),
  title: z.string(),
  status: z.string(),
  archived: z.boolean(),
  cost_usd: z.number(),
  repos: z.array(z.object({ repo: z.string(), pr_url: z.string().optional() })),
});
export type Session = z.infer<typeof sessionSchema>;

const detailSchema = z.object({
  session: sessionSchema,
  prompts: z.array(z.object({ status: z.string(), result: z.string().optional(), error: z.string().optional() })),
});

async function call(method: string, path: string, body?: unknown): Promise<unknown> {
  const headers: Record<string, string> = { 'content-type': 'application/json' };
  if (process.env.BEETHOVEN_TOKEN) headers.authorization = `Bearer ${process.env.BEETHOVEN_TOKEN}`;
  const res = await fetch(base() + path, {
    method, headers, body: body === undefined ? undefined : JSON.stringify(body), signal: AbortSignal.timeout(30_000),
  });
  if (!res.ok) throw new Error(`Beethoven ${method} ${path}: ${res.status} ${(await res.text()).slice(0, 300)}`);
  return res.json();
}

/** Starts a session. "workflow" marks it as software's, so its prompt can't pass for a person's answer or approval. */
export async function start(input: { prompt: string; mode: 'work' | 'quick'; title: string; repo?: string; environment_id?: string }): Promise<Session> {
  const r = await call('POST', '/api/sessions', { ...input, source: 'workflow' });
  return z.object({ session: sessionSchema }).parse(r).session;
}

export async function session(id: string) {
  return detailSchema.parse(await call('GET', `/api/sessions/${encodeURIComponent(id)}`));
}

export const link = (id: string) => `${base()}/#/s/${id}`;

/** Whether a session is over. One that needs an answer or an approval isn't: a person moves it on in Beethoven. */
export const over = (s: Session) => s.archived || ['done', 'failed', 'stopped'].includes(s.status);
