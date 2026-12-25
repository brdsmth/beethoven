import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Log } from './log.ts';
import { loggedTurn, type Turn } from './turns.ts';

const turn = { key: 'k'.repeat(32), prompt: 'secret words', dir: '/w', background: '', instructions: '',
  session: { id: 's1', title: 'Fix it', prompt_id: 'p1', source: 'web' } } satisfies Turn;

async function lines(result: { ok: boolean; error?: string }, stop = false) {
  const got: { level: string; message: string; traceId?: string }[] = [];
  const log: Log = (level, message, data, traceId) => {
    assert.equal(data.sessionId, 's1');
    assert.doesNotMatch(JSON.stringify([message, data]), /secret words|kkkk/);
    got.push({ level, message, traceId });
  };
  const ended = new AbortController();
  await loggedTurn(turn, ended.signal, log, async (_t, _s, started) => { started('trace1'); if (stop) ended.abort(); return result; });
  return got.map(l => `${l.level} ${l.message} ${l.traceId}`);
}

test('a turn logs its start and how it ended, linked to its trace', async () => {
  assert.deepEqual(await lines({ ok: true }), ['info turn started trace1', 'info turn finished trace1']);
  assert.deepEqual(await lines({ ok: false, error: 'no token' }), ['info turn started trace1', 'error turn failed: no token trace1']);
  assert.deepEqual(await lines({ ok: false, error: 'aborted' }, true), ['info turn started trace1', 'warn turn stopped trace1']);
});
