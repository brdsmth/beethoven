import {
  BrowserWindow, Menu, app, dialog, ipcMain, nativeTheme, net, session, shell,
  type IpcMainInvokeEvent, type MenuItemConstructorOptions, type WebContents,
} from 'electron';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';
import { LOCAL, destination, newSignIn, partition, serverName, serverOrigin, signInCode } from './address';
import * as config from './config';

// The desktop app is a window onto a Beethoven server. The server serves
// the whole UI, so the app and the browser always show the same thing; the
// app adds what a browser tab can't do, and only through the bridge
// (preload.ts). Product features belong in web/, never here.
//
// A server's pages are trusted like a website's, no more: they're
// sandboxed, may only stay on their server, and reach this process only
// through the few calls below, which check who is asking.

const MAC = process.platform === 'darwin';
const OUT = join(app.getAppPath(), 'out'); // __dirname would be the source folder: the bundler fills it in
const CONNECT = pathToFileURL(join(OUT, 'connect.html')).href;

let win: BrowserWindow | undefined;
let server: string | undefined; // the origin on screen; none while choosing one
let problem = ''; // why the server chosen last isn't on screen
let signingIn: { server: string; verifier: string } | undefined;
let quitting = false;

// ------------------------------------------------------------------ windows

// The server's UI draws the title bar: its toolbar. The system draws only
// the window's buttons over it, and tells the page where they are.
const BAR = 40; // --bar in web/src/style.css
const barColors = () => (nativeTheme.shouldUseDarkColors ? { color: '#18181b', symbolColor: '#a0a0ab' } : { color: '#f6f6f8', symbolColor: '#62626e' }); // its --side and --muted
if (!MAC) nativeTheme.on('updated', () => win?.setTitleBarOverlay({ ...barColors(), height: BAR }));

/** Room to drag the window by, on pages that don't draw a title bar: the
 * one for choosing a server, and those of servers older than the toolbar. */
const PLAIN_BAR = `
  html:not([data-titlebar])::before { content: ""; position: fixed; inset: 0 0 auto; height: ${BAR}px; z-index: 1; -webkit-app-region: drag; }
  html:not([data-titlebar]) body { padding-top: ${BAR}px; }
  html:not([data-titlebar]) .app { height: calc(100dvh - ${BAR}px); }`;

function createWindow(preload: string, part?: string) {
  const old = win;
  const w = new BrowserWindow({
    width: 1280, height: 820, ...(old && !old.isDestroyed() ? old.getNormalBounds() : config.read().bounds), minWidth: 420, minHeight: 400,
    title: 'Beethoven', show: false, backgroundColor: barColors().color,
    titleBarStyle: 'hidden', titleBarOverlay: { ...(MAC ? {} : barColors()), height: BAR }, trafficLightPosition: { x: 14, y: 13 },
    webPreferences: { preload: join(OUT, preload), partition: part, sandbox: true, contextIsolation: true, nodeIntegration: false },
  });
  w.once('ready-to-show', () => w.show());
  w.on('close', e => {
    config.change({ bounds: w.getNormalBounds() });
    if (MAC && !quitting && w === win) { // stay open for notifications, as Mac apps do
      e.preventDefault();
      w.hide();
    }
  });
  w.on('closed', () => { if (win === w) win = undefined; });
  w.webContents.on('dom-ready', () => { w.webContents.insertCSS(PLAIN_BAR).catch(() => {}); });
  contextMenu(w.webContents);
  win = w;
  old?.destroy();
  return w;
}

function show() {
  if (!win) return start();
  if (win.isMinimized()) win.restore();
  win.show();
  win.focus();
}

/** Shows the page for choosing a server, with what went wrong, if anything. */
function choose(error = '') {
  server = undefined;
  problem = error;
  const w = createWindow('connect-preload.js');
  w.webContents.on('will-navigate', e => e.preventDefault());
  w.webContents.setWindowOpenHandler(() => ({ action: 'deny' }));
  w.loadURL(CONNECT);
  drawMenu();
}

function open(origin: string, path = '/') {
  server = origin;
  problem = '';
  const { servers } = config.read();
  config.change({ current: origin, servers: origin === LOCAL || servers.includes(origin) ? servers : [...servers, origin] });
  permit(origin);
  const w = createWindow('preload.js', partition(origin));
  stayOn(w.webContents, origin);
  w.webContents.on('did-fail-load', (_e, code, _text, _url, main) => {
    if (main && code !== -3 && win === w) choose(unreachable(origin)); // -3: replaced by another load
  });
  w.webContents.on('render-process-gone', (_e, d) => { if (d.reason !== 'clean-exit' && !w.isDestroyed()) w.reload(); });
  w.loadURL(origin + path);
  drawMenu();
}

/** Opens what the app was on last, or asks. */
function start() {
  const { current } = config.read();
  if (current) open(current); else choose();
}

const unreachable = (origin: string) => (origin === LOCAL
  ? "Beethoven isn't running on this computer. Start it with “beethoven serve”, then try again."
  : `Can't reach ${serverName(origin)}. Check your connection, then try again.`);

// ------------------------------------------------------ what pages may reach

/** A file of the server's, such as an artifact, in a window of its own:
 * signed in like the app, but without the bridge. */
function openFile(url: string, origin: string) {
  const w = new BrowserWindow({ width: 1000, height: 760, title: 'Beethoven', webPreferences: { partition: partition(origin), sandbox: true, contextIsolation: true } });
  contextMenu(w.webContents);
  stayOn(w.webContents, origin);
  w.webContents.session.once('will-download', () => { if (!w.isDestroyed() && !w.webContents.getURL()) w.close(); }); // nothing to show
  w.loadURL(url).catch(() => {}); // a download ends the load
}

let lastOpened = 0;
/** Opens an address in the person's browser: one a second at most, so a
 * page (an agent's, maybe) can't flood it. */
function openInBrowser(url: string) {
  if (destination(url, '') !== 'browser' || Date.now() - lastOpened < 1000) return;
  lastOpened = Date.now();
  shell.openExternal(url).catch(() => {});
}

/** Keeps pages on their server; links elsewhere go to the person's browser. */
function stayOn(page: WebContents, origin: string) {
  const elsewhere = (e: { preventDefault(): void; url: string; isMainFrame: boolean }) => {
    if (!e.isMainFrame || destination(e.url, origin) === 'server') return;
    e.preventDefault();
    openInBrowser(e.url);
  };
  page.on('will-navigate', elsewhere);
  page.on('will-redirect', elsewhere);
  page.setWindowOpenHandler(({ url }) => {
    const to = destination(url, origin);
    if (to === 'server') openFile(url, origin);
    if (to === 'browser') openInBrowser(url);
    return { action: 'deny' };
  });
}

const PERMISSIONS = ['notifications', 'clipboard-sanitized-write', 'fullscreen'];
/** Lets the server's own pages, not what they embed, notify and copy. */
function permit(origin: string) {
  const s = session.fromPartition(partition(origin));
  s.setPermissionCheckHandler((_page, permission, from, d) =>
    PERMISSIONS.includes(permission) && d.isMainFrame && from.replace(/\/$/, '') === origin);
  s.setPermissionRequestHandler((_page, permission, reply, d) =>
    reply(PERMISSIONS.includes(permission) && d.isMainFrame && destination(d.requestingUrl, origin) === 'server'));
}

/** Handles a call from the main window's own page, and from nothing else. */
function answer(channel: string, from: () => string | undefined, run: (arg: string) => unknown) {
  ipcMain.handle(channel, (e: IpcMainInvokeEvent, arg?: unknown) => {
    const page = from();
    const frame = e.senderFrame;
    if (!page || !win || !frame || frame !== win.webContents.mainFrame || !(frame.url + '/').startsWith(page)) throw new Error('Not allowed.');
    return run(typeof arg === 'string' ? arg : '');
  });
}
const fromServer = () => server && server + '/';
const fromConnect = () => (server ? undefined : CONNECT);

answer('sign-in', fromServer, () => {
  const { verifier, challenge } = newSignIn();
  signingIn = { server: server!, verifier };
  return shell.openExternal(`${server}/#/desktop/${challenge}`);
});
answer('open-in-browser', fromServer, openInBrowser);
answer('show', fromServer, show);
answer('close-window', fromServer, () => win?.close()); // window.close() in the page would end it, not hide it

answer('connect:state', fromConnect, () => ({
  servers: [LOCAL, ...config.read().servers].map(origin => ({ origin, name: serverName(origin) })), error: problem,
}));
answer('connect:open', fromConnect, async address => {
  try { open(await find(address)); } catch (e) { return (e as Error).message; }
  return '';
});
answer('connect:forget', fromConnect, async origin => {
  const { servers, current } = config.read();
  config.change({ servers: servers.filter(s => s !== origin), current: current === origin ? undefined : current });
  await session.fromPartition(partition(origin)).clearStorageData(); // signs out of it
  drawMenu();
});

/** The origin of the Beethoven server at an address. */
async function find(address: string) {
  const origin = serverOrigin(address);
  let res: Response;
  try {
    res = await net.fetch(origin + '/api/auth', { signal: AbortSignal.timeout(15_000), credentials: 'omit' });
  } catch { throw new Error(unreachable(origin)); }
  const auth = await res.json().catch(() => undefined) as { required?: unknown } | undefined;
  if (typeof auth?.required !== 'boolean') throw new Error(`${serverName(origin)} answered, but it isn't a Beethoven server.`);
  return new URL(res.url || origin).origin; // it may have redirected to HTTPS
}

// ------------------------------------------------------------------ signing in

/** Finishes signing in when the browser hands back a code. */
async function finishSignIn(link: string) {
  const code = signInCode(link);
  show();
  if (!code || !signingIn) return;
  const { server: origin, verifier } = signingIn;
  signingIn = undefined;
  try {
    const res = await session.fromPartition(partition(origin)).fetch(origin + '/api/auth/desktop/finish', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ code, verifier }), credentials: 'include',
    });
    if (!res.ok) throw new Error((await res.json().catch(() => undefined))?.error || res.statusText);
  } catch (e) {
    dialog.showErrorBox("Couldn't sign in", (e as Error).message);
    return;
  }
  if (server === origin) win?.webContents.reload(); else open(origin);
}

// --------------------------------------------------------------------- menus

function drawMenu() {
  const page = (label: string, accelerator: string, hash: string): MenuItemConstructorOptions => ({
    label, accelerator, enabled: !!server, click: () => { if (server) { show(); win?.loadURL(`${server}/#${hash}`); } },
  });
  const command = (label: string, accelerator: string, name: string): MenuItemConstructorOptions => ({
    label, accelerator, enabled: !!server, click: () => { show(); win?.webContents.send('command', name); },
  });
  const closeTab: MenuItemConstructorOptions = {
    label: 'Close Tab', accelerator: 'CmdOrCtrl+W', click: (_item, focused) => {
      if (focused === win && server) win?.webContents.send('command', 'close-tab');
      else focused?.close(); // a file's window, or the one for choosing a server
    },
  };
  const settings = page('Settings…', 'CmdOrCtrl+,', '/settings');
  const { servers } = config.read();
  Menu.setApplicationMenu(Menu.buildFromTemplate([
    ...(MAC ? [{ label: 'Beethoven', submenu: [
      { role: 'about' }, { type: 'separator' }, settings, { type: 'separator' }, { role: 'services' }, { type: 'separator' },
      { role: 'hide' }, { role: 'hideOthers' }, { role: 'unhide' }, { type: 'separator' }, { role: 'quit' },
    ] } satisfies MenuItemConstructorOptions] : []),
    { label: 'File', submenu: [
      command('New Tab', 'CmdOrCtrl+T', 'new-tab'),
      page('New Session', 'CmdOrCtrl+N', '/'),
      { label: 'Open in Browser', enabled: !!server, click: () => { if (server) openInBrowser(win?.webContents.getURL() || server); } },
      { type: 'separator' }, ...(MAC ? [] : [settings]), closeTab,
      { role: 'close', label: 'Close Window', accelerator: 'CmdOrCtrl+Shift+W' }, ...(MAC ? [] : [{ role: 'quit' } satisfies MenuItemConstructorOptions]),
    ] },
    { role: 'editMenu' },
    { role: 'viewMenu' },
    { label: 'Go', submenu: [
      command('Back', MAC ? 'Cmd+[' : 'Alt+Left', 'back'), command('Forward', MAC ? 'Cmd+]' : 'Alt+Right', 'forward'), { type: 'separator' },
      command('Next Tab', 'Ctrl+Tab', 'next-tab'), command('Previous Tab', 'Ctrl+Shift+Tab', 'previous-tab'),
    ] },
    { label: 'Server', submenu: [
      ...[LOCAL, ...servers].map((origin): MenuItemConstructorOptions => ({
        label: serverName(origin), type: 'radio', checked: origin === server, click: () => { if (origin === server) show(); else open(origin); },
      })),
      { type: 'separator' },
      { label: 'Add or Remove Servers…', click: () => { choose(); } },
    ] },
    MAC ? { role: 'windowMenu' } : { label: 'Window', submenu: [{ role: 'minimize' }] }, // the usual one takes Ctrl+W
  ]));
}

function contextMenu(page: WebContents) {
  page.on('context-menu', (_e, p) => {
    const items: MenuItemConstructorOptions[] = p.isEditable
      ? [{ role: 'cut', enabled: p.editFlags.canCut }, { role: 'copy', enabled: p.editFlags.canCopy }, { role: 'paste', enabled: p.editFlags.canPaste }]
      : p.selectionText ? [{ role: 'copy' }] : [];
    if (items.length) Menu.buildFromTemplate(items).popup();
  });
}

// --------------------------------------------------------------------- start

if (!app.requestSingleInstanceLock()) app.quit();
else {
  // The link that ends signing in: an event on a Mac, an argument to a
  // second copy of the app elsewhere.
  app.on('open-url', (e, url) => { e.preventDefault(); app.whenReady().then(() => finishSignIn(url)); });
  app.on('second-instance', (_e, argv) => { finishSignIn(argv.find(a => a.startsWith('beethoven://')) || ''); });
  app.on('before-quit', () => { quitting = true; });
  app.on('activate', show);
  app.on('window-all-closed', () => { if (!MAC) app.quit(); });
  app.whenReady().then(() => {
    if (app.isPackaged) app.setAsDefaultProtocolClient('beethoven');
    start();
  });
}
