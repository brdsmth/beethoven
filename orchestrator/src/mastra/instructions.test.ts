import assert from 'node:assert/strict';
import { mkdtempSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'node:test';
import { Mastra } from '@mastra/core/mastra';
import { MastraEditor } from '@mastra/editor';
import { LibSQLStore } from '@mastra/libsql';
import { beethovenAgent, instructions } from './agents/beethoven.ts';
import { currentInstructions } from './instructions.ts';

test("turns use the editor's instructions once they are published", async () => {
  const mastra = new Mastra({
    agents: { beethovenAgent }, editor: new MastraEditor(), logger: false,
    storage: new LibSQLStore({ id: 't', url: `file:${join(mkdtempSync(join(tmpdir(), 'editor-')), 'm.db')}` }),
  });
  assert.equal(await currentInstructions(mastra), instructions);

  const agents = (await mastra.getStorage()!.getStore('agents'))!;
  await agents.create({ agent: { id: 'beethoven', name: 'Beethoven', instructions: 'Reply in French.', model: { provider: 'x', name: 'y' } } });
  assert.equal(await currentInstructions(mastra), instructions, 'a draft changes nothing');

  const { versions } = await agents.listVersions({ agentId: 'beethoven' });
  await agents.update({ id: 'beethoven', activeVersionId: versions[0]!.id, status: 'published' });
  assert.equal(await currentInstructions(mastra), 'Reply in French.');
});
