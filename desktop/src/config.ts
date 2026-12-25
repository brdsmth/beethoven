import { app, type Rectangle } from 'electron';
import { mkdirSync, readFileSync, renameSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';

// What the app remembers: its servers, the one it's on, and its window.
// Everything else belongs to the server.

type Config = { servers: string[]; current?: string; bounds?: Rectangle };

const file = () => join(app.getPath('userData'), 'config.json');

let config: Config | undefined;
export function read(): Config {
  if (!config) {
    try {
      const c = JSON.parse(readFileSync(file(), 'utf8'));
      config = { ...c, servers: Array.isArray(c.servers) ? c.servers : [] } as Config;
    } catch { config = { servers: [] }; }
  }
  return config;
}

export function change(to: Partial<Config>) {
  config = { ...read(), ...to };
  mkdirSync(dirname(file()), { recursive: true });
  writeFileSync(file() + '.new', JSON.stringify(config, null, 2));
  renameSync(file() + '.new', file());
}
