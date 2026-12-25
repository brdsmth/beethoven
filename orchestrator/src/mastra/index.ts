import { mkdirSync } from 'node:fs';
import { homedir } from 'node:os';
import { join } from 'node:path';
import { Mastra } from '@mastra/core/mastra';
import { MastraCompositeStore } from '@mastra/core/storage';
import { MastraEditor } from '@mastra/editor';
import { LibSQLStore } from '@mastra/libsql';
import { MastraStorageExporter, Observability, SensitiveDataFilter } from '@mastra/observability';
import { beethovenAgent } from './agents/beethoven.ts';
import { requireToken } from './token.ts';
import { openTraces } from './traces.ts';
import { turnsRoute } from './turns.ts';
import { watch } from './watcher.ts';
import { issueWorkflow } from './workflows/issue.ts';

const dir = process.env.ORCHESTRATOR_DATA ?? join(homedir(), '.beethoven-aidlc', 'orchestrator');
mkdirSync(dir, { recursive: true, mode: 0o700 }); // traces hold what the agent read and ran

const token = process.env.ORCHESTRATOR_TOKEN;
process.env.MASTRA_AUTO_DETECT_URL ??= 'true'; // Studio calls the address it was opened at

export const mastra = new Mastra({
  agents: { beethovenAgent },
  workflows: { issueWorkflow },
  editor: new MastraEditor(), // the agent's instructions can be edited in Studio
  // Paused runs are in LibSQL. Traces, logs and metrics are in DuckDB, because LibSQL only keeps traces.
  storage: new MastraCompositeStore({
    id: 'storage',
    default: new LibSQLStore({ id: 'orchestrator', url: `file:${join(dir, 'mastra.db')}` }),
    domains: { observability: await openTraces(join(dir, 'observability.duckdb')) },
  }),
  observability: new Observability({
    configs: { local: { serviceName: 'beethoven', exporters: [new MastraStorageExporter()], spanOutputProcessors: [new SensitiveDataFilter()], logging: { level: 'info' } } },
  }),
  // Its API starts work and its traces are private. With a token everything
  // but /health needs it, and other computers may connect; without one only
  // this computer can. Studio is under Beethoven's own address, at /mastra,
  // which signs people in and adds the token.
  server: {
    host: token ? '::' : '127.0.0.1', port: Number(process.env.PORT ?? 4111),
    studioBase: '/mastra', apiPrefix: '/mastra/api', apiRoutes: [turnsRoute], middleware: token ? [requireToken(token)] : [],
  },
});

watch(mastra);
