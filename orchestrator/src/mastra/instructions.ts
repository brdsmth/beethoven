import type { Mastra } from '@mastra/core/mastra';
import { RequestContext } from '@mastra/core/request-context';
import { beethovenAgent, instructions } from './agents/beethoven.ts';

/**
 * The instructions published in Studio's editor, or else the ones in the code.
 * The Claude agent never reads the editor's version itself, so each turn asks.
 */
export async function currentInstructions(mastra: Mastra): Promise<string> {
  const agent = await mastra.getEditor()?.agent.applyStoredOverrides(beethovenAgent, { status: 'published' });
  const published = await agent?.getInstructions({ requestContext: new RequestContext() });
  return (typeof published === 'string' && published.trim()) || instructions;
}
