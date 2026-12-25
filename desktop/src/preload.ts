import { contextBridge, ipcRenderer } from 'electron';
import type { DesktopBridge } from '../../web/src/bridge';

// The bridge a server's UI sees; its contract is web/src/bridge.ts.
const bridge: DesktopBridge = {
  signIn: () => ipcRenderer.invoke('sign-in'),
  openInBrowser: url => ipcRenderer.invoke('open-in-browser', url),
  show: () => ipcRenderer.invoke('show'),
};
contextBridge.exposeInMainWorld('beethovenDesktop', bridge);
