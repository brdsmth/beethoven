import { useEffect, useState } from 'preact/hooks';
import { get, getMe, onGlobal, type Session } from './api';
import { notifyByDefault, show } from './platform';
import { Group, Head, go, readPref, writePref } from './util';

// Notifications: when a session the person started finishes, fails or needs
// them while they're looking elsewhere. Chosen per browser, like the permission.

const PREF = 'beethoven.notify';
const supported = 'Notification' in window; // browsers only offer it over HTTPS or on localhost
const wanted = () => readPref<boolean>(PREF) ?? notifyByDefault;

/** What to say when a session stops running, by its status; nothing when
 * the person stopped it. */
const NEWS: Partial<Record<Session['status'], string>> = {
  done: 'The agent has finished.',
  failed: 'The agent ran into a problem.',
  needs_answer: 'The agent needs your answer.',
  needs_approval: 'The agent needs your approval.',
};

const mine = (s: Session) => {
  const account = getMe()?.account;
  return !s.parent_id && (!account || s.account_id === account.id);
};
const watching = (s: Session) => document.hasFocus() && location.hash.startsWith('#/s/' + s.id);

function tell(s: Session) {
  if (!supported || Notification.permission !== 'granted' || !wanted() || !mine(s) || watching(s)) return;
  const n = new Notification(s.title || 'Untitled session', {
    body: NEWS[s.status],
    tag: s.id, // several tabs show one
  });
  n.onclick = () => { show(); go('/s/' + s.id); n.close(); };
}

/** Finds sessions that stopped running with news, from their states as they arrive.
 * An older state than the last one known is ignored: a list may be
 * overtaken by the live stream. */
function finishes(done: (s: Session) => void) {
  const known = new Map<string, { status: Session['status']; at: number }>();
  return (s: Session) => {
    const was = known.get(s.id), at = Date.parse(s.updated_at);
    if (was && at < was.at) return;
    known.set(s.id, { status: s.status, at });
    if (was?.status === 'running' && NEWS[s.status]) done(s);
  };
}

/** Notifies while the app is open, including about what happened while the
 * connection was down. */
export function useNotifications() {
  useEffect(() => {
    const see = finishes(tell);
    const load = () => { get<Session[]>('/api/sessions?limit=200').then(l => l.forEach(see), () => {}); };
    load();
    return onGlobal(e => { if (e.type === 'session') see(e.data); }, load);
  }, []);
}

export function NotificationsPage() {
  const [on, setOn] = useState(() => supported && wanted() && Notification.permission === 'granted');
  const [blocked, setBlocked] = useState(() => supported && Notification.permission === 'denied');
  const change = async (to: boolean) => {
    const permission = to ? await Notification.requestPermission() : Notification.permission;
    setBlocked(permission === 'denied');
    const next = to && permission === 'granted';
    writePref(PREF, next);
    setOn(next);
  };
  return (
    <>
      <Head title="Notifications">For this browser or app only.</Head>
      <Group title="Sessions">
        <label class="toggle">
          <input type="checkbox" checked={on} disabled={!supported || blocked} onChange={e => change(e.currentTarget.checked)} />
          Tell me when a session I started finishes, fails or needs me
        </label>
        <p class="hint">
          {!supported ? 'Browsers only allow notifications over HTTPS or on this computer.'
            : blocked ? "Notifications are blocked for this site: allow them in your browser's settings first."
            : 'Shown while Beethoven is open and you’re looking at something else.'}
        </p>
      </Group>
    </>
  );
}
