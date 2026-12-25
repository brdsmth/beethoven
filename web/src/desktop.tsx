import { useState } from 'preact/hooks';
import { api, type Account } from './api';
import { errText, title } from './util';

/** Signs the desktop app in, in the browser it opened: the person agrees,
 * and a link takes a single-use code back to the app (see
 * internal/api/desktop.go). */
export function DesktopSignIn({ challenge, account }: { challenge: string; account: Account | null }) {
  const [sent, setSent] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  title('Sign in to the desktop app');
  const send = async () => {
    setBusy(true);
    setError('');
    try {
      const { code } = await api<{ code: string }>('POST', '/api/auth/desktop', { challenge });
      location.assign('beethoven://signed-in?code=' + encodeURIComponent(code));
      setSent(true);
    } catch (e) { setError(errText(e)); }
    setBusy(false);
  };
  return (
    <div class="auth">
      <div class="auth-card">
        <div class="brand">Beethoven</div>
        <div class="auth-head">
          <h1>{sent ? 'Continue in the desktop app' : 'Sign in to the desktop app'}</h1>
          <p class="muted">
            {!account ? "Nobody signs in to this server, so the desktop app doesn't need to either."
              : sent ? 'You can close this page once the app is signed in.'
              : <>The app on this computer will be signed in as <b>{account.name || account.email}</b>. Only continue if you just asked it to sign in.</>}
          </p>
        </div>
        {error && <p class="auth-error" role="alert">{error}</p>}
        {account && (
          <button class={'btn block' + (sent ? '' : ' primary')} disabled={busy} onClick={send}>{sent ? 'Open it again' : 'Open the desktop app'}</button>
        )}
      </div>
    </div>
  );
}
