import { useEffect, useState } from 'preact/hooks';
import { Group, Head } from './util';

// Getting the desktop app: the installers of its newest release on GitHub,
// which .github/workflows/desktop.yml publishes. What isn't published isn't
// offered, and a new kind of installer needs only a line in KINDS.

const REPO = 'brdsmth/beethoven';
const SOURCE = `https://github.com/${REPO}#desktop-app`;

type Release = {
  tag_name: string; draft: boolean; prerelease: boolean; html_url: string;
  assets: { name: string; size: number; browser_download_url: string }[];
};
type Installer = { label: string; hint: string; url: string; size: number };

const KINDS: [RegExp, string, string][] = [
  [/-mac-arm64\.dmg$/, 'Mac with Apple silicon', 'M1 or later: most Macs since late 2020'],
  [/-mac-x64\.dmg$/, 'Mac with an Intel processor', 'Older Macs: the Apple menu › About This Mac says which'],
];

const MAC = /Mac/.test(navigator.platform) && !navigator.maxTouchPoints; // iPads say they're Macs

async function newest() {
  const res = await fetch(`https://api.github.com/repos/${REPO}/releases?per_page=30`);
  if (!res.ok) throw new Error(String(res.status));
  const r = (await res.json() as Release[]).find(r => r.tag_name.startsWith('desktop-v') && !r.draft && !r.prerelease);
  if (!r) return null;
  const installers = KINDS.flatMap(([file, label, hint]): Installer[] => {
    const a = r.assets.find(a => file.test(a.name));
    return a ? [{ label, hint, url: a.browser_download_url, size: a.size }] : [];
  });
  return installers.length ? { version: r.tag_name.slice('desktop-v'.length), notes: r.html_url, installers } : null;
}

export function DownloadPage() {
  const [release, setRelease] = useState<Awaited<ReturnType<typeof newest>>>();
  const [failed, setFailed] = useState(false);
  const load = () => { setFailed(false); newest().then(setRelease, () => setFailed(true)); };
  useEffect(load, []);
  const source = <a href={SOURCE} target="_blank" rel="noreferrer">build it from source ↗</a>;
  return (
    <>
      <Head title="Desktop app">
        Beethoven in a window of its own, with notifications when a session needs you. It shows this same UI, from this server or any other.
      </Head>
      {failed ? <p class="err" role="alert">Couldn't ask GitHub for the latest version. <button type="button" class="btn sm" onClick={load}>Try again</button></p>
        : release === undefined ? <p class="empty">Loading…</p>
        : release === null ? <p class="empty">No version has been published yet. You can {source}.</p>
        : (
          <>
            <Group title="Download" hint={<>Version {release.version} · <a href={release.notes} target="_blank" rel="noreferrer">What's new ↗</a></>}>
              {!MAC && <p class="hint">The app is only available for Macs so far. On other computers, you can {source}.</p>}
              <div class="rows">
                {release.installers.map(i => (
                  <div key={i.url} class="row">
                    <span class="row-main"><span class="row-title">{i.label}</span><span class="hint">{i.hint}</span></span>
                    <a class="btn" href={i.url} aria-label={`Download for ${i.label}`}>Download <span class="dim">{Math.round(i.size / 1e6)} MB</span></a>
                  </div>
                ))}
              </div>
            </Group>
            <Group title="Set it up">
              <ol class="steps">
                <li>Open the downloaded file and drag Beethoven to Applications.</li>
                <li>Open Beethoven. macOS stops it the first time, because this version isn't notarized by Apple: go
                  to <b>System Settings › Privacy &amp; Security</b> and choose <b>Open Anyway</b>.</li>
                <li>Connect to this server: <code>{location.origin}</code></li>
              </ol>
            </Group>
          </>
        )}
    </>
  );
}
