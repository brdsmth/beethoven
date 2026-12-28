import { useEffect, useRef, useState } from 'preact/hooks';
import { get, onGlobal, type Session } from './api';
import { Icon } from './components';
import { closeWindow, onCommand } from './platform';
import {
  canStep, closeTab, hashOf, markNews, moveTab, openTab, selectTab, step, turnTab, useTabs, type Tab,
} from './tabs';
import { Dot, MOD } from './util';

// The toolbar along the top: the sidebar's button, back and forward, and the
// tabs. In the desktop app it's the window's title bar too.

const PAGES: Record<string, [string, string]> = {
  automations: ['Automations', 'bolt'], insights: ['Insights', 'chart'], settings: ['Settings', 'gear'],
  projects: ['New project', 'project'], welcome: ['Get started', 'flag'], s: ['Session', 'chat'],
};
/** A page's name and icon, from the first part of its address. */
export const pageOf = (name = ''): [string, string] => PAGES[name] || ['New session', 'pen'];

const partsOf = (t: Tab) => hashOf(t).slice(2).split('?')[0].split('/');
const sessionOf = (t: Tab) => { const [page, id] = partsOf(t); return page === 's' ? id || '' : ''; };

/** The sessions open in tabs, by id, kept live. */
function useOpenSessions(tabs: Tab[]) {
  const [known, setKnown] = useState<Record<string, Session>>({});
  const ids = [...new Set(tabs.map(sessionOf).filter(Boolean))];
  const now = useRef({ ids, known });
  now.current = { ids, known };
  const learn = (s: Session) => setKnown(k => ({ ...k, [s.id]: s }));
  const load = (list: string[]) => list.forEach(id => {
    get<{ session: Session }>(`/api/sessions/${id}`).then(r => learn(r.session), () => {}); // its page says what's wrong
  });
  useEffect(() => load(ids.filter(id => !known[id])), [ids.join()]);
  useEffect(() => onGlobal(e => {
    if (e.type !== 'session') return;
    const s: Session = e.data, was = now.current.known[s.id];
    if (!now.current.ids.includes(s.id)) return;
    if (was && was.status !== s.status && s.status !== 'running') markNews('#/s/' + s.id);
    learn(s);
  }, () => load(now.current.ids)), []); // a reconnect may have missed changes
  return known;
}

const COMMANDS: Record<string, () => void> = {
  'new-tab': () => openTab(),
  'close-tab': () => { if (!closeTab()) closeWindow(); },
  'next-tab': () => turnTab(1),
  'previous-tab': () => turnTab(-1),
  back: () => step(-1),
  forward: () => step(1),
};

/** Opens links to Beethoven's own pages in a tab when they're clicked the
 * way a browser opens a new one. */
function useTabLinks() {
  useEffect(() => {
    const open = (e: MouseEvent) => {
      const link = (e.target as Element | null)?.closest?.('a[href^="#/"]');
      const asks = e.button === 1 || (e.button === 0 && (MOD === '⌘' ? e.metaKey : e.ctrlKey) && !e.shiftKey);
      if (!link || !asks) return;
      e.preventDefault();
      e.stopPropagation();
      openTab(link.getAttribute('href')!, true);
    };
    addEventListener('click', open, true);
    addEventListener('auxclick', open, true);
    return () => { removeEventListener('click', open, true); removeEventListener('auxclick', open, true); };
  }, []);
}

export function Toolbar({ sidebar, toggle }: { sidebar: boolean; toggle: () => void }) {
  const { tabs, active } = useTabs();
  const known = useOpenSessions(tabs);
  const strip = useRef<HTMLDivElement>(null);
  const dragged = useRef('');
  useTabLinks();
  useEffect(() => onCommand(name => COMMANDS[name]?.()), []);
  useEffect(() => { strip.current?.querySelector('.bar-tab.on')?.scrollIntoView({ block: 'nearest', inline: 'nearest' }); }, [active, tabs.length]);
  const keys = (t: Tab) => (e: KeyboardEvent) => {
    if (e.target !== e.currentTarget) return; // the close button's own
    if (e.key === 'Enter' || e.key === ' ') selectTab(t.id);
    else if (e.key === 'Delete' || e.key === 'Backspace') closeTab(t.id);
    else if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
      turnTab(e.key === 'ArrowRight' ? 1 : -1);
      requestAnimationFrame(() => strip.current?.querySelector<HTMLElement>('.bar-tab.on')?.focus());
    } else return;
    e.preventDefault();
  };
  const label = sidebar ? 'Hide sidebar' : 'Show sidebar';
  return (
    <header class="toolbar">
      <div class={'bar-left' + (sidebar ? ' wide' : '')}>
        <button type="button" class="bar-btn" title={`${label} (${MOD}\\)`} aria-label={label} onClick={toggle}><Icon name="sidebar" /></button>
        <button type="button" class="bar-btn bar-back" title="Back" aria-label="Back" disabled={!canStep(-1)} onClick={() => step(-1)}><Icon name="caret" /></button>
        <button type="button" class="bar-btn" title="Forward" aria-label="Forward" disabled={!canStep(1)} onClick={() => step(1)}><Icon name="caret" /></button>
      </div>
      <div class="bar-tabs" role="tablist" aria-label="Open tabs" ref={strip}>
        {tabs.map(t => {
          const s = known[sessionOf(t)], [name, icon] = pageOf(partsOf(t)[0]);
          const title = (s && s.title) || t.title || name;
          return (
            <div key={t.id} role="tab" aria-selected={t.id === active} tabIndex={t.id === active ? 0 : -1} title={title}
              class={'bar-tab' + (t.id === active ? ' on' : '')} draggable onKeyDown={keys(t)} onClick={() => selectTab(t.id)}
              onMouseDown={e => { if (e.button === 1) e.preventDefault(); }} // else it starts scrolling
              onAuxClick={e => { if (e.button === 1) closeTab(t.id); }}
              onDragStart={e => { dragged.current = t.id; e.dataTransfer!.effectAllowed = 'move'; e.dataTransfer!.setData('text/x-beethoven-tab', t.id); }}
              onDragOver={e => { if (dragged.current) { e.preventDefault(); moveTab(dragged.current, t.id); } }}
              onDrop={e => { if (dragged.current) e.preventDefault(); }}
              onDragEnd={() => { dragged.current = ''; }}>
              {s ? <Dot status={s.status} /> : <Icon name={icon} size={14} />}
              <span class="ellipsis">{title}</span>
              {t.news && <span class="bar-news" role="img" aria-label="Something new" />}
              {tabs.length > 1 && (
                <button type="button" class="bar-close" tabIndex={-1} aria-label={`Close ${title}`}
                  onClick={e => { e.stopPropagation(); closeTab(t.id); }}><Icon name="x" size={12} /></button>
              )}
            </div>
          );
        })}
      </div>
      <button type="button" class="bar-btn" title="New tab" aria-label="New tab" onClick={() => openTab()}><Icon name="plus" /></button>
    </header>
  );
}
