import { contextBridge, ipcRenderer } from 'electron';

/** What the app's own page for choosing a server can do. */
export type Connect = {
  state(): Promise<{ servers: { origin: string; name: string }[]; error: string }>;
  /** Connects to a server, by address; says why not if it can't. */
  open(address: string): Promise<string>;
  forget(origin: string): Promise<void>;
};
const connect: Connect = {
  state: () => ipcRenderer.invoke('connect:state'),
  open: address => ipcRenderer.invoke('connect:open', address),
  forget: origin => ipcRenderer.invoke('connect:forget', origin),
};
contextBridge.exposeInMainWorld('connect', connect);
