import { mkdirSync } from 'node:fs';
import { homedir } from 'node:os';
import { join } from 'node:path';
import { Mastra } from '@mastra/core/mastra';
import { LibSQLStore } from '@mastra/libsql';
import { watch } from './watcher.ts';
import { issueWorkflow } from './workflows/issue.ts';

const dir = process.env.ORCHESTRATOR_DATA ?? join(homedir(), '.beethoven-aidlc', 'orchestrator');
mkdirSync(dir, { recursive: true });

export const mastra = new Mastra({
  workflows: { issueWorkflow },
  storage: new LibSQLStore({ id: 'orchestrator', url: `file:${join(dir, 'mastra.db')}` }),
  // Its API starts agents and has no sign-in, so only this computer can reach it.
  server: { host: '127.0.0.1', port: Number(process.env.PORT ?? 4111) },
});

watch(mastra);
