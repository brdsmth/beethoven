import { useState } from 'preact/hooks';
import { api, type Session, type Work } from './api';
import { Icon } from './components';
import { useOpenFile, type Shown } from './viewer';
import { fail } from './util';

const names: Record<string, string> = { ci: 'CI', nfr: 'NFR' };
/** "code-generation" as "Code generation". */
export const stageName = (id: string) =>
  id.split('-').map((w, i) => names[w] ?? (i ? w : w[0]?.toUpperCase() + w.slice(1))).join(' ');

/** Text with `code` spans, as AI-DLC's questions have. */
const coded = (t: string) => t.split('`').map((x, i) => (i % 2 ? <code key={i}>{x}</code> : x));

const says: Record<string, string> = {
  todo: 'to do', current: 'in progress', approval: 'needs approval', revising: 'being revised', done: 'done', skipped: 'skipped',
};

/** Where AI-DLC work is: every stage of its workflow, in order. */
export function StageTracker({ work }: { work: Work }) {
  const stages = work.stages.filter(s => s.phase !== 'initialization');
  if (!stages.length) return null;
  return (
    <ol class="stages" aria-label="Stages">
      {stages.map(s => (
        <li key={s.id} class={'stage ' + s.state} aria-current={s.id === work.stage ? 'step' : undefined}
          title={`${stageName(s.id)}: ${says[s.state] ?? s.state}`}>
          <span class="stage-mark" aria-hidden="true">{s.state === 'done' ? '✓' : ''}</span>
          {stageName(s.id)}<span class="sr"> ({says[s.state] ?? s.state})</span>
        </li>
      ))}
    </ol>
  );
}

/** What the work waits for: questions to answer, or a stage to approve. The
 * answers go in as the person's own prompt, which is what AI-DLC accepts. */
export function WorkRequest({ s, files }: { s: Session; files: Shown[] }) {
  const r = s.work?.request;
  if (!r || (s.status !== 'needs_answer' && s.status !== 'needs_approval')) return null;
  // A new request starts with an empty form.
  const key = r.stage + r.kind + (r.questions || []).map(q => q.id + q.title).join() + (r.documents || []).map(d => d.sum).join();
  if (r.kind === 'approval') return <Approval key={key} s={s} files={files} />;
  if (r.kind === 'questions') return <Questions key={key} s={s} />;
  return <div class="ask"><b>Waiting for your reply</b> <span class="muted">See the last message above, then answer below.</span></div>;
}

function useSend(s: Session) {
  const [busy, setBusy] = useState(false);
  const send = async (content: string) => {
    setBusy(true);
    try { await api('POST', `/api/sessions/${s.id}/prompts`, { content }); } catch (e) { fail(e); setBusy(false); }
  };
  return { busy, send };
}

function Approval({ s, files }: { s: Session; files: Shown[] }) {
  const r = s.work!.request!;
  const { busy, send } = useSend(s);
  const [changing, setChanging] = useState(false);
  const [changes, setChanges] = useState('');
  const open = useOpenFile();
  const docs = (r.documents || []).map(d => ({ ...d, file: [...files].reverse().find(f => f.path.endsWith('/' + d.path)) }));
  return (
    <form class="ask" onSubmit={e => { e.preventDefault(); if (changes.trim()) send('Request changes: ' + changes.trim()); }}>
      <div><b>{stageName(r.stage)} needs your approval</b></div>
      {docs.length > 0 && (
        <div class="ask-docs">
          <span class="muted">Review</span>
          {docs.map(d => {
            const name = d.path.split('/').pop()!;
            return d.file
              ? <button key={d.path} type="button" class="btn sm" onClick={() => open(d.file!.id)}>{name}</button>
              : <span key={d.path} class="mono dim">{name}</span>;
          })}
        </div>
      )}
      {changing && (
        <textarea rows={3} autofocus value={changes} aria-label="What should change?" placeholder="What should change?"
          onInput={e => setChanges(e.currentTarget.value)} />
      )}
      <div class="ask-acts">
        {changing
          ? <>
            <button class="btn primary" disabled={busy || !changes.trim()}>Send changes</button>
            <button type="button" class="btn" disabled={busy} onClick={() => setChanging(false)}>Back</button>
          </>
          : <>
            <button type="button" class="btn primary" disabled={busy} onClick={() => send('Approve')}>Approve</button>
            <button type="button" class="btn" disabled={busy} onClick={() => setChanging(true)}>Request changes</button>
          </>}
      </div>
    </form>
  );
}

const OTHER = -1;

function Questions({ s }: { s: Session }) {
  const qs = s.work!.request!.questions || [];
  const { busy, send } = useSend(s);
  const [picked, setPicked] = useState<Record<string, number>>({});
  const [own, setOwn] = useState<Record<string, string>>({});
  // By wording, not letter or number: the file and the chat label options differently.
  const answer = (q: typeof qs[number]) =>
    (q.options.length && picked[q.id] !== OTHER ? q.options[picked[q.id]] : own[q.id]?.trim()) || '';
  const left = qs.filter(q => !answer(q)).length;
  return (
    <form class="ask" onSubmit={e => { e.preventDefault(); if (!left) send(qs.map(q => `${q.id}: ${answer(q)}`).join('\n')); }}>
      <div><b>{stageName(s.work!.request!.stage)} has {qs.length === 1 ? 'a question' : `${qs.length} questions`} for you</b></div>
      <div class="ask-list">
        {qs.map(q => (
          <fieldset key={q.id}>
            <legend>{coded(q.title)}{q.role && <span class="tag">{q.role}</span>}</legend>
            {q.text && <p class="muted">{coded(q.text)}</p>}
            {q.options.map((o, i) => (
              <label key={i}><input type="radio" name={q.id} checked={picked[q.id] === i} onChange={() => setPicked({ ...picked, [q.id]: i })} /> <span>{coded(o)}</span></label>
            ))}
            {q.options.length > 0 && (
              <label><input type="radio" name={q.id} checked={picked[q.id] === OTHER} onChange={() => setPicked({ ...picked, [q.id]: OTHER })} /> Something else</label>
            )}
            {(!q.options.length || picked[q.id] === OTHER) && (
              <input type="text" aria-label={'Your answer: ' + q.title} placeholder="Your answer" value={own[q.id] || ''}
                onInput={e => setOwn({ ...own, [q.id]: e.currentTarget.value })} />
            )}
          </fieldset>
        ))}
      </div>
      <div class="ask-acts">
        <button class="btn primary" disabled={busy || left > 0}><Icon name="up" size={13} /> Send answers</button>
        {left > 0 && left < qs.length && <span class="dim">{left} left</span>}
      </div>
    </form>
  );
}
