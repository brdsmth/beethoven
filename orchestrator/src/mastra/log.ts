// What Studio's Logs page shows: a line when a turn starts and when it ends.
import type { Mastra } from '@mastra/core/mastra';
import type { AnySpan } from '@mastra/core/observability';

export type Level = 'info' | 'warn' | 'error';
export type Log = (level: Level, message: string, data: Record<string, unknown>, traceId?: string) => void;

/** Lines go to Studio, linked to their trace, and to the container's own log, which gets no titles because more people may read it. */
export const logTo = (mastra: Mastra): Log => (level, message, data, traceId) => {
  const { title, ...rest } = data;
  console[level](message, JSON.stringify(rest));
  const span = traceId ? ({ traceId, metadata: data } as unknown as AnySpan) : undefined; // all it reads of a span
  mastra.observability.getDefaultInstance()?.getLoggerContext?.(span)[level](message, data);
};
