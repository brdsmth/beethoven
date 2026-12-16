import { useEffect, useId, useRef, useState } from 'preact/hooks';
import {
  checkRepo, githubRepos, githubStatus, isRepo, onGitHubChange, refreshGitHub, type GitHubRepo, type RepoAccess, type RepoRef,
} from './api';
import { useDismiss } from './components';
import { Spinner, errText } from './util';

// Choosing repositories on GitHub, and whether agents can work on them.

/** The repositories agents may work on, most recently pushed first. err
 * says why they couldn't be listed, which isn't the same as having none. */
export function useRepos() {
  const [v, setV] = useState<{ repos?: GitHubRepo[]; err?: string }>({});
  useEffect(() => {
    let stale = false, n = 0;
    const load = () => {
      const mine = ++n;
      const done = (x: typeof v) => { if (!stale && mine === n) setV(x); };
      setV({});
      githubRepos().then(repos => done({ repos }), e => done({ err: errText(e) }));
    };
    load();
    const off = onGitHubChange(load);
    return () => { stale = true; off(); };
  }, []);
  return v;
}

/** Looks again once the person comes back from changing something on GitHub. */
export const onReturn = () => addEventListener('focus', refreshGitHub, { once: true });

/** Where to give the GitHub App access to more repositories; nothing without an app. */
export function GiveAccess({ children = 'Give Beethoven access on GitHub' }: { children?: string }) {
  const [url, setUrl] = useState('');
  useEffect(() => { githubStatus().then(s => setUrl(s.app?.install_url || ''), () => {}); }, []);
  return url ? <a href={url} target="_blank" rel="noreferrer" onClick={onReturn}>{children} ↗</a> : null;
}

/** owner/name from what was typed or pasted: a GitHub address works too. */
export const parseRepo = (s: string) => {
  const m = /^(?:(?:https?:\/\/|ssh:\/\/git@|git@)?(?:www\.)?github\.com[/:])([\w.-]+\/[\w.-]+)/i.exec(s.trim());
  return m ? m[1].replace(/\.git$/, '') : s.trim();
};

const SHOWN = 50;

/** A repository: searched among those agents may work on, or typed. */
export function RepoInput({ value, set, placeholder = 'Search or paste owner/name' }: { value: string; set: (v: string) => void; placeholder?: string }) {
  const id = useId();
  const { repos, err } = useRepos();
  const [open, setOpen] = useState(false);
  const [typed, setTyped] = useState(false); // since opening: until then, offer everything
  const [active, setActive] = useState(-1);
  const ref = useRef<HTMLDivElement>(null);
  const list = useRef<HTMLDivElement>(null);
  useDismiss(open, () => setOpen(false), ref);
  const q = typed ? value.toLowerCase() : '';
  const found = (repos || []).filter(r => r.repo.toLowerCase().includes(q));
  const shown = found.slice(0, SHOWN);

  const show = () => { if (!open) { setTyped(false); setActive(-1); setOpen(true); } };
  const pick = (r: GitHubRepo) => { set(r.repo); setOpen(false); };
  useEffect(() => { if (open && active >= 0) list.current?.children[active]?.scrollIntoView({ block: 'nearest' }); }, [open, active]);
  const key = (e: KeyboardEvent) => {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      if (!open) return show();
      setActive(Math.min(shown.length - 1, Math.max(0, active + (e.key === 'ArrowDown' ? 1 : -1))));
    } else if (e.key === 'Enter' && open && shown[active]) {
      e.preventDefault();
      pick(shown[active]);
    } else if (e.key === 'Tab') setOpen(false);
  };

  return (
    <div class="select repo-input" ref={ref}>
      <input class="mono" role="combobox" aria-label="Repository" aria-expanded={open} aria-controls={id} aria-autocomplete="list"
        aria-activedescendant={open && active >= 0 ? `${id}-${active}` : undefined}
        placeholder={placeholder} spellcheck={false} autocomplete="off" value={value} onFocus={show} onClick={show} onKeyDown={key}
        onInput={e => { set(e.currentTarget.value = parseRepo(e.currentTarget.value)); setTyped(true); setActive(-1); setOpen(true); }} />
      {open && (
        <div class="menu" onPointerDown={e => { if (!(e.target as Element).closest('a')) e.preventDefault(); }}>
          <div role="listbox" id={id} ref={list} aria-label="Repositories" class="repo-options">
            {shown.map((r, i) => (
              <div key={r.repo} id={`${id}-${i}`} role="option" aria-selected={r.repo === value}
                class={'menu-item' + (r.repo === value ? ' on' : '') + (i === active ? ' active' : '')}
                onPointerMove={() => setActive(i)} onClick={e => { e.preventDefault(); pick(r); }}>
                <span class="mono ellipsis">{r.repo}</span>
                <span class="dim menu-note ellipsis">{r.description || (r.private ? 'private' : '')}</span>
              </div>
            ))}
          </div>
          {!repos && !err && <p class="repo-note"><Spinner /> Loading repositories…</p>}
          {err && <p class="repo-note err" role="alert">Couldn't list your repositories. {err}</p>}
          {repos && !found.length && <p class="repo-note dim">{!repos.length ? "Beethoven can't reach any repositories yet."
            : isRepo(value) ? 'Not among the repositories agents can push to.' : 'Nothing matches.'}</p>}
          {found.length > SHOWN && <p class="repo-note dim">{found.length - SHOWN} more: keep typing to narrow them down.</p>}
          <p class="repo-note repo-foot">
            <GiveAccess>Don't see it? Give Beethoven access</GiveAccess>
            <button type="button" class="btn sm push" onClick={refreshGitHub}>{err ? 'Retry' : 'Refresh'}</button>
          </p>
        </div>
      )}
    </div>
  );
}

/** What GitHub says about each repository, as the viewer; undefined while asking. */
function useAccess(repo: string, branch: string): RepoAccess | undefined {
  const [v, setV] = useState<{ key: string; a: RepoAccess }>();
  const key = `${repo}@${branch}`;
  useEffect(() => {
    if (!isRepo(repo)) return;
    let stale = false, timer = 0;
    const ask = () => checkRepo(repo, branch).then(a => { if (!stale) setV({ key, a }); },
      e => { if (!stale) setV({ key, a: { repo, private: false, state: 'unknown', problem: errText(e) } }); });
    timer = window.setTimeout(ask, 400); // it may still be being typed
    const off = onGitHubChange(() => { setV(undefined); clearTimeout(timer); ask(); });
    return () => { stale = true; clearTimeout(timer); off(); };
  }, [key]);
  return v?.key === key ? v.a : undefined;
}

/** Whether agents can work on a repository, and what to do if not. quiet
 * says nothing unless there's a problem. */
export function RepoStatus({ repo, branch, rename, quiet }: { repo: string; branch: string; rename?: (name: string) => void; quiet?: boolean }) {
  const a = useAccess(repo, branch);
  if (!isRepo(repo)) return null;
  if (!a) return quiet ? null : <p class="repo-status dim"><Spinner /> Checking with GitHub…</p>;
  const renamed = a.name && a.name.toLowerCase() !== repo.toLowerCase() ? a.name : '';
  if (a.state === 'ok' && quiet) return null;
  const tone = a.state === 'ok' ? 'ok' : a.state === 'missing' || a.state === 'no_branch' ? 'err' : 'warn';
  const away = !!a.fix_url?.startsWith('http');
  return (
    <p class={'repo-status ' + tone} role={tone === 'err' ? 'alert' : undefined}>
      {a.state === 'ok' ? <>✓ Agents can work on it{!branch && a.default_branch && <>, from <span class="mono">{a.default_branch}</span></>}.</> : <>{a.problem}.</>}
      {renamed && rename && <> It's now <span class="mono">{renamed}</span>. <button type="button" class="btn sm" onClick={() => rename(renamed)}>Use the new name</button></>}
      {a.fix_url && <> <a href={a.fix_url} {...(away ? { target: '_blank', rel: 'noreferrer', onClick: onReturn } : {})}>{away ? 'Give access on GitHub ↗' : 'GitHub settings'}</a></>}
      {tone !== 'ok' && <> <button type="button" class="btn sm" onClick={refreshGitHub}>Check again</button></>}
    </p>
  );
}

/** What stands in the way of working on a project's repositories, if anything does. */
export const RepoProblems = ({ repos }: { repos: RepoRef[] }) => (
  <>{repos.map(r => <RepoStatus key={r.repo} repo={r.repo} branch={r.base_branch} quiet />)}</>
);
