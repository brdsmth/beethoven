import type { Mastra } from '@mastra/core/mastra';
import * as beethoven from './beethoven.ts';
import { WAIT } from './workflows/issue.ts';

/** Resumes every run whose session is over. It asks rather than listens, so a restart or a missed event strands nothing. */
export async function sweep(mastra: Mastra): Promise<number> {
  const workflow = mastra.getWorkflow('issueWorkflow');
  const { runs } = await workflow.listWorkflowRuns({ status: 'suspended' });
  let resumed = 0;
  for (const { runId, snapshot } of runs) {
    try {
      const state = typeof snapshot === 'string' ? JSON.parse(snapshot) : snapshot;
      const id = state.context?.[WAIT]?.suspendPayload?.session_id;
      if (!id || !beethoven.over((await beethoven.session(id)).session)) continue;
      const run = await workflow.createRun({ runId });
      await run.resume({ step: WAIT, resumeData: {} });
      resumed++;
    } catch (e) {
      mastra.getLogger()?.warn(`run ${runId}: ${e instanceof Error ? e.message : e}`); // tried again next time
    }
  }
  return resumed;
}

export function watch(mastra: Mastra, everyMs = 5000) {
  const tick = async () => {
    try { await sweep(mastra); } catch (e) { mastra.getLogger()?.warn(`watch: ${e instanceof Error ? e.message : e}`); }
    setTimeout(tick, everyMs).unref();
  };
  void tick();
}
