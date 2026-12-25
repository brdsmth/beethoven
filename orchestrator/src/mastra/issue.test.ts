import assert from 'node:assert/strict';
import { mkdtempSync } from 'node:fs';
import { createServer } from 'node:http';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { after, before, test } from 'node:test';
import { Mastra } from '@mastra/core/mastra';
import { LibSQLStore } from '@mastra/libsql';
import { sweep } from './watcher.ts';
import { issueWorkflow } from './workflows/issue.ts';

// A stand-in for Beethoven: sessions whose status the tests set.
const posted: any[] = [];
const status: Record<string, string> = {};
const server = createServer(async (req, res) => {
  let body = '';
  for await (const c of req) body += c;
  const view = (id: string) => ({ id, title: 't', status: status[id], archived: false, cost_usd: 1.5, repos: [{ repo: 'a/b', pr_url: 'https://github.com/a/b/pull/1' }] });
  if (req.method === 'POST') {
    const id = 's' + posted.push(JSON.parse(body));
    status[id] = 'running';
    res.end(JSON.stringify({ session: view(id) }));
    return;
  }
  const id = req.url!.split('/').pop()!;
  res.end(JSON.stringify({ session: view(id), prompts: [{ status: 'done', result: 'All built.' }] }));
});
const url = `file:${join(mkdtempSync(join(tmpdir(), 'orchestrator-')), 'test.db')}`;
const open = () => new Mastra({ workflows: { issueWorkflow }, storage: new LibSQLStore({ id: 't', url }), logger: false });

before(async () => {
  delete process.env.ANTHROPIC_API_KEY;
  delete process.env.TRIAGE_MODEL;
  await new Promise<void>(r => server.listen(0, '127.0.0.1', r));
  process.env.BEETHOVEN_URL = `http://127.0.0.1:${(server.address() as any).port}`;
});
after(() => { server.close(); });

test('work waits for people across a restart, then finishes', async () => {
  const run = await open().getWorkflow('issueWorkflow').createRun();
  const r = await run.start({ inputData: { title: 'Add export', body: 'As CSV.', repo: 'a/b', workflow: 'express' } });
  assert.equal(r.status, 'suspended');
  assert.equal(posted[0].prompt, 'express Add export\n\nAs CSV.');
  assert.equal(posted[0].mode, 'work');
  assert.equal(posted[0].source, 'workflow');

  const later = open(); // a new process, with only the database
  for (const s of ['running', 'needs_answer', 'needs_approval']) {
    status.s1 = s;
    assert.equal(await sweep(later), 0, s);
  }
  status.s1 = 'done';
  assert.equal(await sweep(later), 1);
  const done: any = await later.getWorkflow('issueWorkflow').getWorkflowRunById(run.runId);
  assert.equal(done.status, 'success');
  assert.equal(done.result.summary.split('\n')[0], 'Add export: done (AI-DLC work)');
  assert.equal(await sweep(later), 0);
  assert.equal(posted.length, 1, 'started once');
});

test('a quick task skips AI-DLC, and a failure is reported', async () => {
  const mastra = open();
  const run = await mastra.getWorkflow('issueWorkflow').createRun();
  await run.start({ inputData: { title: 'Fix typo', body: '', route: 'quick', workflow: 'express' } });
  assert.equal(posted[1].prompt, 'Fix typo');
  status.s2 = 'failed';
  assert.equal(await sweep(mastra), 1);
  const done: any = await mastra.getWorkflow('issueWorkflow').getWorkflowRunById(run.runId);
  assert.match(done.result.summary, /^Fix typo: failed \(quick task\)/);
});
