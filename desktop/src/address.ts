import { createHash, randomBytes } from 'node:crypto';

// Addresses: which server, and what may be opened where. Pure functions.

/** Where `beethoven serve` listens unless told otherwise. */
export const LOCAL = 'http://127.0.0.1:7070';

const loopback = (host: string) => host === 'localhost' || host === '[::1]' || /^127(\.\d+){3}$/.test(host);

/** A server's origin from what someone typed or pasted. Without a scheme,
 * it's HTTPS, except on this computer. */
export function serverOrigin(typed: string): string {
  const s = typed.trim();
  let u: URL;
  try {
    u = new URL(/^[a-z][a-z\d+.-]*:\/\//i.test(s) ? s : 'https://' + s);
    if (u.href.startsWith('https:') && !/^https:/i.test(s) && loopback(u.hostname)) u = new URL('http://' + s);
  } catch { throw new Error("That isn't a web address."); }
  if (u.protocol !== 'http:' && u.protocol !== 'https:') throw new Error('Use an address that starts with https:// or http://.');
  return u.origin;
}

/** A server's name in menus and lists. */
export const serverName = (origin: string) => (origin === LOCAL ? 'This computer' : origin.replace(/^https?:\/\//, ''));

/** Each server keeps its own cookies and storage: cookies ignore ports, so
 * two servers on this computer would sign each other out. */
export const partition = (origin: string) => 'persist:' + createHash('sha256').update(origin).digest('hex').slice(0, 16);

/** What to do with an address a server's page wants to open: another page
 * or file of the server's, the person's browser, or nothing. */
export function destination(url: string, origin: string): 'server' | 'browser' | 'nowhere' {
  let u: URL;
  try { u = new URL(url); } catch { return 'nowhere'; }
  if (u.origin === origin) return 'server';
  return ['http:', 'https:', 'mailto:'].includes(u.protocol) ? 'browser' : 'nowhere';
}

/** The code in the link that ends signing in, if that's what it is. */
export function signInCode(link: string): string | undefined {
  try {
    const u = new URL(link);
    return u.protocol === 'beethoven:' && u.host === 'signed-in' ? u.searchParams.get('code') || undefined : undefined;
  } catch { return undefined; }
}

/** The secret a sign-in keeps, and the challenge it shows the server. */
export function newSignIn() {
  const verifier = randomBytes(32).toString('base64url');
  return { verifier, challenge: createHash('sha256').update(verifier).digest('base64url') };
}
