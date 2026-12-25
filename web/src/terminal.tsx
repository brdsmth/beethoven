import { FitAddon } from '@xterm/addon-fit';
import { Terminal as XTerm } from '@xterm/xterm';
import { useEffect, useRef } from 'preact/hooks';
import { api } from './api';
import { fail } from './util';

// Terminals: shells in a session's sandbox, shown as tabs of the viewer.
// The agent runs commands in them, everyone with the session open sees the
// same output live, and those who may prompt the session can type.

/** A terminal, as the terminals event lists it. */
export type Term = {
  id: string; name: string; by: 'agent' | 'person'; status: 'starting' | 'idle' | 'busy' | 'closed';
  command?: string; exit?: number; cols: number; rows: number; opened_at: string;
};

const KEEP = 256 << 10;

/** What a terminal has printed, kept so its tab can be drawn at any time. */
export class Feed {
  private chunks: Uint8Array[] = [];
  private size = 0;
  private end = 0; // offset in all the terminal has printed
  sink?: (data: Uint8Array) => void;

  /** Adds output that starts at an offset; a reconnect repeats some. */
  push(from: number, base64: string) {
    let data = Uint8Array.from(atob(base64), c => c.charCodeAt(0));
    const end = from + data.length;
    if (end <= this.end) return;
    if (from < this.end) data = data.subarray(this.end - from);
    this.end = end;
    this.chunks.push(data);
    this.size += data.length;
    while (this.size > KEEP && this.chunks.length > 1) this.size -= this.chunks.shift()!.length;
    this.sink?.(data);
  }
  all() { return this.chunks; }
}

const base = (session: string, id: string) => `/api/sessions/${session}/terminals/${id}`;
export const openTerminal = (session: string) => api<Term>('POST', `/api/sessions/${session}/terminals`);
export const closeTerminal = (session: string, id: string) => api('DELETE', base(session, id));

/** Sends keystrokes in order: one request at a time, with what was typed
 * meanwhile in the next. */
function typist(url: string) {
  let waiting = '', busy = false;
  return async (data: string) => {
    waiting += data;
    if (busy) return;
    busy = true;
    try {
      while (waiting) {
        const now = waiting.slice(0, 16_000);
        waiting = waiting.slice(now.length);
        await api('POST', url, { data: now });
      }
    } catch (e) { waiting = ''; fail(e); }
    busy = false;
  };
}

function theme(el: HTMLElement) {
  const css = getComputedStyle(el);
  const v = (name: string) => css.getPropertyValue(name).trim();
  return { background: v('--panel'), foreground: v('--text'), cursor: v('--text'), cursorAccent: v('--panel'), selectionBackground: v('--border-strong') };
}

/** One terminal's screen. Its size follows the panel of whoever last
 * resized theirs; readers see it at that size. */
export function TerminalView({ session, term, feed, canType }: { session: string; term: Term; feed: Feed; canType: boolean }) {
  const box = useRef<HTMLDivElement>(null);
  const x = useRef<XTerm>();
  const refit = useRef(() => {});
  const live = canType && term.status !== 'closed';
  const now = useRef({ term, live }); // for the handlers below, which outlive a render
  now.current = { term, live };

  useEffect(() => {
    const el = box.current!;
    const t = new XTerm({
      cols: term.cols, rows: term.rows, scrollback: 10_000, fontSize: 12, lineHeight: 1.2,
      fontFamily: getComputedStyle(el).getPropertyValue('--mono'), theme: theme(el), minimumContrastRatio: 4.5,
    });
    x.current = t;
    const fit = new FitAddon();
    t.loadAddon(fit);
    t.open(el);

    // Programs ask the terminal questions through their output. Replaying
    // it must not answer them again.
    let replaying = true;
    for (const c of feed.all()) t.write(c);
    t.write('', () => { replaying = false; });
    feed.sink = data => t.write(data);
    const type = typist(base(session, term.id) + '/input');
    t.onData(data => { if (!replaying && !t.options.disableStdin) type(data); });

    // One just opened here is to type in; the agent's don't take the focus.
    if (term.by === 'person' && canType && Date.now() - Date.parse(term.opened_at) < 5000) t.focus();

    let timer = 0;
    refit.current = () => {
      const { term, live } = now.current;
      const size = fit.proposeDimensions();
      if (!live || term.status === 'starting' || !size?.cols || !size.rows) return;
      const cols = Math.min(400, Math.max(20, size.cols)), rows = Math.min(200, Math.max(5, size.rows));
      if (cols === term.cols && rows === term.rows) return;
      api('PUT', base(session, term.id) + '/size', { cols, rows }).catch(() => {}); // it closed, or the next one will do
    };
    const seen = new ResizeObserver(() => { clearTimeout(timer); timer = window.setTimeout(() => refit.current(), 150); });
    seen.observe(el);
    const dark = matchMedia('(prefers-color-scheme: dark)');
    const recolor = () => { t.options.theme = theme(el); };
    dark.addEventListener('change', recolor);
    return () => {
      feed.sink = undefined;
      seen.disconnect();
      clearTimeout(timer);
      dark.removeEventListener('change', recolor);
      t.dispose();
    };
  }, [term.id]);

  useEffect(() => { x.current?.resize(term.cols, term.rows); }, [term.cols, term.rows]);
  useEffect(() => {
    const t = x.current!;
    t.options.disableStdin = !live;
    t.options.cursorBlink = live;
  }, [live, term.id]);
  // The panel may have been measured before this could resize it.
  useEffect(() => { refit.current(); }, [live, term.status === 'starting', term.id]);

  return <div class="term" ref={box} aria-label={`Terminal ${term.name}`} />;
}
