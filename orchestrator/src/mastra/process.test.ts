import assert from 'node:assert/strict';
import { once } from 'node:events';
import { createServer, type RequestListener } from 'node:http';
import { test } from 'node:test';
import { text } from 'node:stream/consumers';
import { beethovenAgent } from './agents/beethoven.ts';
import { sandboxProcess } from './process.ts';

async function against(handler: RequestListener, use: (start: (signal?: AbortSignal) => ReturnType<ReturnType<typeof sandboxProcess>>) => Promise<void>) {
  const server = createServer(handler);
  await new Promise<void>(r => server.listen(0, '127.0.0.1', r));
  const base = `http://127.0.0.1:${(server.address() as any).port}`;
  try {
    await use((signal = new AbortController().signal) => sandboxProcess('k', base)({ command: 'claude', args: ['-p'], env: { SECRET: 'x' }, signal }));
  } finally {
    server.closeAllConnections();
    server.close();
  }
}

test('passes arguments, input, output and the exit code, and nothing of its environment', async () => {
  let got = '';
  await against(async (req, res) => {
    res.writeHead(200, { trailer: 'Exit-Code' });
    res.write('working\n'); // before the input ends: both directions are open at once
    got = `${req.url} ${await text(req)}`;
    res.addTrailers({ 'Exit-Code': '3' });
    res.end('done\n');
  }, async start => {
    const p = start();
    p.stdin.end('hello');
    const exit = once(p as any, 'exit');
    assert.equal(await text(p.stdout), 'working\ndone\n');
    assert.deepEqual(await exit, [3, null]);
  });
  assert.equal(got, '/agent/processes/k {"args":["-p"]}\nhello');
});

test('reports a refusal, and ends when aborted', async () => {
  await against((_, res) => { res.writeHead(404).end(); }, async start => {
    const [e] = await once(start() as any, 'error').catch(e => [e]);
    assert.match(e.message, /refused to start the agent: 404/);
  });
  await against((_, res) => { res.writeHead(200); res.flushHeaders(); }, async start => {
    const stop = new AbortController();
    const p = start(stop.signal);
    const exit = once(p as any, 'exit');
    stop.abort();
    await exit;
    assert.equal(p.killed, true);
  });
});

test('never runs outside a sandbox', async () => {
  await assert.rejects(async () => {
    await beethovenAgent.generate('hello');
  }, /runs in a Beethoven sandbox/);
});
