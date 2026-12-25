// Beethoven's way in: it asks for a turn of a session, which the agent runs
// in that session's sandbox.
import { registerApiRoute } from '@mastra/core/server';
import { z } from 'zod';
import { beethovenAgent, instructions } from './agents/beethoven.ts';
import { sandboxProcess } from './process.ts';

export const turnSchema = z.object({
  key: z.string().min(32), // lets the agent start its one process in the sandbox
  prompt: z.string(),
  dir: z.string(),
  background: z.string(), // where this session works
  instructions: z.string().default(''), // the person's own, from Beethoven's settings
  model: z.string().optional(),
  effort: z.enum(['low', 'medium', 'high', 'xhigh', 'max']).optional(),
  resume: z.string().optional(),
  session: z.object({ id: z.string(), title: z.string(), prompt_id: z.string(), source: z.string(), stage: z.string().optional() }),
});
export type Turn = z.infer<typeof turnSchema>;

export async function runTurn(t: Turn, signal: AbortSignal): Promise<{ ok: boolean; error?: string }> {
  const append = [t.background, instructions, t.instructions].filter(Boolean).join('\n\n');
  try {
    const out = await beethovenAgent.stream(t.prompt, {
      abortSignal: signal,
      tracingOptions: {
        rootSpanName: t.session.title,
        metadata: { threadId: t.session.id, sessionId: t.session.id, promptId: t.session.prompt_id, source: t.session.source, stage: t.session.stage },
      },
      sdkOptions: {
        systemPrompt: { type: 'preset', preset: 'claude_code', append },
        cwd: t.dir,
        spawnClaudeCodeProcess: sandboxProcess(t.key),
        ...(t.model && { model: t.model }),
        ...(t.effort && { effort: t.effort }),
        ...(t.resume && { resume: t.resume }),
      },
    });
    let error: string | undefined;
    for await (const chunk of out.fullStream) {
      if (chunk.type === 'error') error = String((chunk.payload.error as Error)?.message ?? chunk.payload.error);
    }
    return error === undefined ? { ok: true } : { ok: false, error };
  } catch (e) {
    return { ok: false, error: e instanceof Error ? e.message : String(e) };
  }
}

/** Answers at once and keeps the reply open with blank lines, since a turn can take hours; its last line is the outcome. */
export function turnResponse(t: Turn): Response {
  const stop = new AbortController();
  const text = new TextEncoder();
  let beat: NodeJS.Timeout;
  return new Response(new ReadableStream({
    async start(c) {
      c.enqueue(text.encode('\n'));
      beat = setInterval(() => c.enqueue(text.encode('\n')), 15_000);
      const result = await runTurn(t, stop.signal);
      clearInterval(beat);
      if (stop.signal.aborted) return;
      c.enqueue(text.encode(JSON.stringify(result) + '\n'));
      c.close();
    },
    cancel() {
      clearInterval(beat);
      stop.abort();
    },
  }), { headers: { 'content-type': 'application/x-ndjson' } });
}

export const turnsRoute = registerApiRoute('/beethoven/turns', {
  method: 'POST',
  handler: async c => {
    const t = turnSchema.safeParse(await c.req.json().catch(() => null));
    return t.success ? turnResponse(t.data) : c.json({ ok: false, error: z.prettifyError(t.error) }, 400);
  },
});
