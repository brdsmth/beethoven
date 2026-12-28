import { useEffect, useState } from 'preact/hooks';
import { tabStorage } from './platform';

// The tabs along the top. Each is a trail of the addresses it has been to;
// only the active one's page is on screen, and the address bar shows where
// it is. Links, go() and the browser's own back and forward need to know
// nothing of tabs: every entry in the browser's history says which tab made
// it, so an entry that says nothing is the active tab going somewhere new.

export type Tab = {
  id: string;
  /** Where it has been, as "#/path", and which of those it's on. */
  trail: string[]; at: number;
  title: string;
  /** Something happened there since it was last looked at. */
  news?: boolean;
};
type Entry = { tab: string; at: number };

const KEY = 'beethoven.tabs';
const HOME = '#/';
const LONGEST = 50; // addresses a tab remembers

let tabs: Tab[] = [];
let active = '';
const waiters = new Set<() => void>();

export const hashOf = (t: Tab) => t.trail[t.at];
const current = () => tabs.find(t => t.id === active)!;
const here = () => location.hash || HOME;
const fresh = (hash: string): Tab => ({ id: Math.random().toString(36).slice(2), trail: [hash], at: 0, title: '' });
const entry = (t: Tab): Entry => ({ tab: t.id, at: t.at });

function changed() {
  try { tabStorage()?.setItem(KEY, JSON.stringify({ tabs, active })); } catch { /* not remembered */ }
  waiters.forEach(f => f());
}

/** Tells whoever follows the address, which pushState and replaceState don't. */
const moved = () => dispatchEvent(new HashChangeEvent('hashchange'));

/** Puts a tab on screen. */
function show(t: Tab) {
  active = t.id;
  t.news = false;
  history.pushState(entry(t), '', hashOf(t));
  changed();
  moved();
}

/** Pages on the way in, which going back shouldn't return to. */
const passing = (hash: string) => /^#\/(invite|desktop)\//.test(hash);

/** Catches up with the address: a tab's own entry, or somewhere new. */
function follow() {
  const e = history.state as Entry | null, hash = here();
  const theirs = e?.tab ? tabs.find(t => t.id === e.tab) : undefined;
  if (theirs && theirs.trail[e!.at] === hash) {
    if (theirs.id === active && theirs.at === e!.at) return;
    active = theirs.id;
    theirs.at = e!.at;
    theirs.news = false;
  } else {
    const t = current();
    if (hashOf(t) !== hash) {
      t.trail = [...t.trail.slice(0, passing(hashOf(t)) ? t.at : t.at + 1), hash].slice(-LONGEST);
      t.at = t.trail.length - 1;
      t.title = '';
    }
    history.replaceState(entry(t), '');
  }
  changed();
}

const isTab = (t: Tab) => typeof t?.id === 'string' && Array.isArray(t.trail) && typeof t.trail[t.at] === 'string';

function start() {
  try {
    const kept = JSON.parse(tabStorage()?.getItem(KEY) || 'null');
    tabs = (kept?.tabs || []).filter(isTab);
    active = kept?.active;
  } catch { /* none kept */ }
  if (!tabs.length) tabs = [fresh(here())];
  if (!current()) active = tabs[0].id;
  if (!history.state?.tab) { // opened, rather than reloaded
    const t = location.hash ? tabs.find(t => hashOf(t) === location.hash) : current();
    if (t) {
      active = t.id;
      history.replaceState(entry(t), '', hashOf(t));
    }
  }
  follow();
  // Before any page's own listeners, so they find the tabs up to date.
  addEventListener('popstate', follow); // the only event between two tabs at one address
  addEventListener('hashchange', follow);
}
start();

/** The tabs and the active one's id, kept current. */
export function useTabs() {
  const [, set] = useState(0);
  useEffect(() => {
    const f = () => set(n => n + 1);
    waiters.add(f);
    return () => { waiters.delete(f); };
  }, []);
  return { tabs, active };
}

/** Opens an address in a new tab beside the active one. */
export function openTab(hash = HOME, background = false) {
  const t = fresh(hash);
  tabs = tabs.flatMap(x => (x.id === active ? [x, t] : [x]));
  if (background) changed(); else show(t);
}

export function selectTab(id: string) {
  const t = tabs.find(x => x.id === id);
  if (t && id !== active) show(t);
}

/** Selects the tab this many along, going round at the ends. */
export function turnTab(by: number) {
  const i = tabs.findIndex(t => t.id === active);
  selectTab(tabs[(i + by + tabs.length) % tabs.length].id);
}

/** Closes a tab; false when it's the only one, which stays. */
export function closeTab(id = active) {
  if (tabs.length < 2) return false;
  const i = tabs.findIndex(t => t.id === id);
  if (i < 0) return true;
  tabs = tabs.filter(t => t.id !== id);
  forget(id);
  if (id === active) show(tabs[Math.min(i, tabs.length - 1)]); else changed();
  return true;
}

/** Moves a tab to where another is. */
export function moveTab(id: string, to: string) {
  const from = tabs.findIndex(t => t.id === id), at = tabs.findIndex(t => t.id === to);
  if (from < 0 || at < 0 || from === at) return;
  const next = [...tabs];
  next.splice(at, 0, ...next.splice(from, 1));
  tabs = next;
  changed();
}

/** Whether the active tab can go back (-1) or forward (1). */
export const canStep = (by: number) => current().trail[current().at + by] !== undefined;
export function step(by: number) {
  if (!canStep(by)) return;
  const t = current();
  t.at += by;
  t.title = '';
  show(t);
}

/** Changes the active tab's address without a step to go back over. */
export function replace(path: string) {
  const t = current(), hash = '#' + path;
  if (hashOf(t) === hash) return;
  t.trail[t.at] = hash;
  history.replaceState(entry(t), '', hash);
  changed();
  moved();
}

/** Names the active tab; while its page loads, only if it has no name. */
export function nameTab(title: string, loading = false) {
  const t = current();
  if (t.title === title || (loading && t.title)) return;
  t.title = title;
  changed();
}

/** Marks tabs other than the active one as having something new. */
export function markNews(hash: string) {
  const quiet = tabs.filter(t => t.id !== active && !t.news && hashOf(t).split('?')[0] === hash);
  if (!quiet.length) return;
  quiet.forEach(t => { t.news = true; });
  changed();
}

/** Forgets every tab, for whoever signs in next. */
export function resetTabs() {
  try { tabStorage()?.removeItem(KEY); } catch { /* nothing kept */ }
  history.replaceState(null, '', HOME);
}

// What was typed but not sent, kept while its tab is open, since only the
// active tab's page exists.
const drafts = new Map<string, unknown>();
const place = () => active + ' ' + here() + ' ';
const drop = (start: string) => { for (const k of [...drafts.keys()]) if (k.startsWith(start)) drafts.delete(k); };
const forget = (id: string) => drop(id + ' ');
export const hasDraft = (name: string) => drafts.has(place() + name);
/** Forgets what was typed on this page, once it's sent. */
export const clearDrafts = () => drop(place());

/** useState that outlives the page while its tab stays open. */
export function useDraft<T>(name: string, init: () => T): [T, (v: T | ((p: T) => T)) => void] {
  const [key] = useState(() => place() + name);
  const [v, setV] = useState<T>(() => (drafts.has(key) ? drafts.get(key) as T : init()));
  return [v, next => setV(p => {
    const n = typeof next === 'function' ? (next as (p: T) => T)(p) : next;
    drafts.set(key, n);
    return n;
  })];
}
