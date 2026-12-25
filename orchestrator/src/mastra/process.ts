// Claude Code running in a Beethoven sandbox, as the process the SDK expects.
// Beethoven starts it, adds its own tools and the sign-in, and passes its
// input and output through; neither the sign-in nor any secret comes here.
import { EventEmitter } from 'node:events';
import { request as http } from 'node:http';
import { request as https } from 'node:https';
import { PassThrough } from 'node:stream';
import type { SpawnedProcess, SpawnOptions } from '@anthropic-ai/claude-agent-sdk';

export function sandboxProcess(key: string, base = process.env.BEETHOVEN_URL ?? 'http://127.0.0.1:7171') {
  return (o: SpawnOptions): SpawnedProcess => new SandboxProcess(new URL(`/agent/processes/${key}`, base), o);
}

class SandboxProcess extends EventEmitter implements SpawnedProcess {
  stdin = new PassThrough();
  stdout = new PassThrough();
  killed = false;
  exitCode: number | null = null;
  #req;
  #over = false;

  constructor(url: URL, { args, signal }: SpawnOptions) {
    super();
    this.#req = (url.protocol === 'https:' ? https : http)(url, { method: 'POST', headers: { 'content-type': 'application/octet-stream' } });
    this.#req.on('error', e => this.#end(null, e));
    this.#req.on('response', res => {
      if (res.statusCode !== 200) {
        res.resume();
        this.#end(null, new Error(`Beethoven refused to start the agent: ${res.statusCode}`));
        return;
      }
      res.pipe(this.stdout);
      res.on('error', e => this.#end(null, e));
      res.on('end', () => this.#end(Number(res.trailers['exit-code'] ?? 1)));
    });
    // First how to start it, on a line of its own; then its input.
    this.#req.write(JSON.stringify({ args }) + '\n');
    this.stdin.pipe(this.#req);
    if (signal.aborted) this.kill();
    else signal.addEventListener('abort', () => this.kill(), { once: true });
  }

  // Dropping the connection has Beethoven end the process.
  kill() {
    if (this.#over) return false;
    this.killed = true;
    this.#req.destroy();
    this.#end(143);
    return true;
  }

  #end(code: number | null, error?: Error) {
    if (this.#over) return;
    this.#over = true;
    this.exitCode = code;
    this.stdout.end();
    if (error) this.emit('error', error);
    else this.emit('exit', code, null);
  }
}
