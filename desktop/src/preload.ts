import { contextBridge, ipcRenderer } from 'electron';
import type { DesktopBridge } from '../../web/src/bridge';

// What the menu asks of the tabs. A page without tabs (signing in, or an
// older server's) follows nothing, and closing its tab closes the window.
let follow: ((name: string) => void) | undefined;
ipcRenderer.on('command', (_e, name: string) => {
  if (follow) follow(name);
  else if (name === 'close-tab') ipcRenderer.invoke('close-window');
});

// The bridge a server's UI sees; its contract is web/src/bridge.ts.
const bridge: DesktopBridge = {
  signIn: () => ipcRenderer.invoke('sign-in'),
  openInBrowser: url => ipcRenderer.invoke('open-in-browser', url),
  show: () => ipcRenderer.invoke('show'),
  closeWindow: () => ipcRenderer.invoke('close-window'),
  titleBar: true,
  onCommand: run => {
    follow = run;
    return () => { if (follow === run) follow = undefined; };
  },
};
contextBridge.exposeInMainWorld('beethovenDesktop', bridge);
