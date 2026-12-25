import { createHash, timingSafeEqual } from 'node:crypto';
import type { MiddlewareHandler } from 'hono';

const digest = (s: string) => createHash('sha256').update(s).digest();

/** Answers only requests that carry the token. */
export function requireToken(token: string): MiddlewareHandler {
  if (token.length < 32) throw new Error('ORCHESTRATOR_TOKEN must be at least 32 characters.');
  const want = digest(`Bearer ${token}`);
  return async (c, next) => {
    if (c.req.path === '/health') return next();
    if (!timingSafeEqual(digest(c.req.header('authorization') ?? ''), want)) return c.json({ ok: false, error: 'unauthorized' }, 401);
    return next();
  };
}
