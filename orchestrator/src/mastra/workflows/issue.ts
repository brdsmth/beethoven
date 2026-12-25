import { createStep, createWorkflow } from '@mastra/core/workflows';
import { z } from 'zod';
import * as beethoven from '../beethoven.ts';
import { routeSchema, triage } from '../triage.ts';

const issueSchema = z.object({
  title: z.string().trim().min(1),
  body: z.string().default(''),
  url: z.url().optional(),
  repo: z.string().optional().describe('owner/name'),
  environment_id: z.string().optional().describe('A Beethoven project, instead of a repo'),
  route: routeSchema.optional().describe('Leave out to let triage choose'),
  workflow: z.enum(['express', 'bugfix', 'classic', 'feature']).default('express').describe('The AI-DLC workflow, for work'),
});

const decide = createStep({
  id: 'triage',
  inputSchema: issueSchema,
  outputSchema: issueSchema.extend({ route: routeSchema, reason: z.string() }),
  execute: async ({ inputData }) => {
    if (inputData.route) return { ...inputData, route: inputData.route, reason: 'Chosen when it was started.' };
    return { ...inputData, ...(await triage(inputData)) };
  },
});

const startedSchema = z.object({ title: z.string(), session_id: z.string(), route: routeSchema, reason: z.string() });

const begin = createStep({
  id: 'start',
  inputSchema: decide.outputSchema,
  outputSchema: startedSchema,
  retries: 0, // starting twice would do the work twice
  execute: async ({ inputData: i }) => {
    const issue = [i.title, i.body, i.url && `Issue: ${i.url}`].filter(Boolean).join('\n\n');
    const s = await beethoven.start({
      prompt: i.route === 'work' ? `${i.workflow} ${issue}` : issue, mode: i.route,
      title: i.title, repo: i.repo, environment_id: i.environment_id,
    });
    return { title: i.title, session_id: s.id, route: i.route, reason: i.reason };
  },
});

export const WAIT = 'wait';

const resultSchema = startedSchema.extend({
  status: z.string(), result: z.string(), cost_usd: z.number(), pull_requests: z.array(z.string()), link: z.string(),
});

// Suspended until Beethoven's session is over, which can be days: people
// answer and approve there. The watcher resumes it.
const wait = createStep({
  id: WAIT,
  inputSchema: startedSchema,
  suspendSchema: z.object({ session_id: z.string(), link: z.string() }),
  resumeSchema: z.object({}),
  outputSchema: resultSchema,
  retries: 3,
  execute: async ({ inputData, suspend }) => {
    const link = beethoven.link(inputData.session_id);
    const { session: s, prompts } = await beethoven.session(inputData.session_id);
    if (!beethoven.over(s)) return suspend({ session_id: s.id, link });
    const last = prompts.at(-1);
    return {
      ...inputData, status: s.archived && s.status !== 'done' ? 'archived' : s.status, result: last?.error || last?.result || '',
      cost_usd: s.cost_usd, pull_requests: s.repos.flatMap(r => r.pr_url ?? []), link,
    };
  },
});

const summarize = createStep({
  id: 'summary',
  inputSchema: resultSchema,
  outputSchema: resultSchema.extend({ summary: z.string() }),
  execute: async ({ inputData: r }) => {
    const summary = [
      `${r.title}: ${r.status} (${r.route === 'work' ? 'AI-DLC work' : 'quick task'})`,
      ...r.pull_requests, r.link,
    ].join('\n');
    return { ...r, summary };
  },
});

/** An issue, handled: triage, then a quick task or AI-DLC work in Beethoven, then a summary. */
export const issueWorkflow = createWorkflow({
  id: 'issue',
  inputSchema: issueSchema,
  outputSchema: summarize.outputSchema,
}).then(decide).then(begin).then(wait).then(summarize).commit();
