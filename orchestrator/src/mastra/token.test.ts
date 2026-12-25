import assert from 'node:assert/strict';
import { test } from 'node:test';
import { Hono } from 'hono';
import { requireToken } from './token.ts';

test('only the health check answers without the token', async () => {
  const token = 'x'.repeat(32);
  const app = new Hono().use('*', requireToken(token)).get('/health', c => c.text('ok')).get('/mastra/api/agents', c => c.text('ok'));
  const status = async (path: string, authorization?: string) =>
    (await app.request(path, { headers: authorization ? { authorization } : {} })).status;
  assert.equal(await status('/health'), 200);
  assert.equal(await status('/mastra/api/agents'), 401);
  assert.equal(await status('/mastra/api/agents', 'Bearer ' + 'y'.repeat(32)), 401);
  assert.equal(await status('/mastra/api/agents', `Bearer ${token}`), 200);
  assert.throws(() => requireToken('short'), /at least 32/);
});
