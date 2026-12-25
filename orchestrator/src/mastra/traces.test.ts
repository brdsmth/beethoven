import assert from 'node:assert/strict';
import { mkdtempSync, readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'node:test';
import { DuckDBConnection } from '@mastra/duckdb';
import { openTraces } from './traces.ts';

test('a damaged file is set aside, and a good one is kept', async () => {
  const dir = mkdtempSync(join(tmpdir(), 'traces-'));
  const path = join(dir, 't.duckdb');
  writeFileSync(path, 'not a database');
  await (await openTraces(path)).close();
  const [aside, ...others] = readdirSync(dir).filter(f => f.includes('damaged'));
  assert.equal(others.length, 0);
  assert.equal(readFileSync(join(dir, aside!), 'utf8'), 'not a database');

  const db = new DuckDBConnection({ path });
  await db.execute('create table kept (x int)');
  await db.close();
  await (await openTraces(path)).close();
  assert.equal(readdirSync(dir).filter(f => f.includes('damaged')).length, 1);
  const again = new DuckDBConnection({ path });
  assert.deepEqual(await again.query('select count(*)::int as n from kept'), [{ n: 0 }]);
  await again.close();
});
