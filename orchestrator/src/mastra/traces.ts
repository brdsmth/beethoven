// Where traces, logs and metrics are kept.
import { existsSync, renameSync } from 'node:fs';
import { DuckDBConnection, DuckDBStore } from '@mastra/duckdb';

const damaged = /not a valid DuckDB database|corrupt|could not read enough bytes|replaying WAL/i;

/**
 * Opens the file. Mastra can't start with a damaged one, and no session runs
 * without Mastra, so that file is set aside and a new one started. Any other
 * failure, such as another process using it, leaves the file alone.
 */
export async function openTraces(path: string) {
  const options = { path, memoryLimit: '512MB', threads: 2 }; // it shares a small server
  const probe = new DuckDBConnection(options);
  try {
    await probe.query('select 1');
  } catch (e) {
    const reason = e instanceof Error ? e.message : String(e);
    if (!damaged.test(reason)) throw e;
    const aside = `${path}.damaged-${Date.now()}`;
    for (const end of ['', '.wal']) if (existsSync(path + end)) renameSync(path + end, aside + end);
    console.error(`traces were damaged, so they start again; the old file is ${aside}: ${reason}`);
  } finally {
    await probe.close();
  }
  return new DuckDBStore(options).observability;
}
