// What the desktop app (desktop/) offers the UI, as window.beethovenDesktop.
// Types only: the app implements it in desktop/src/preload.ts, and only
// platform.ts uses it. A newer server's UI may run in an older app, so add
// members as optional and never change what one means. Anything that could
// harm the person's computer stays out: a server could be compromised.

export interface DesktopBridge {
  /** Signs in through the person's browser; the app reloads the UI once they have. */
  signIn(): Promise<void>;
  /** Opens an http(s) address in the person's browser. */
  openInBrowser(url: string): Promise<void>;
  /** Brings the app's window forward. */
  show(): Promise<void>;
  /** Closes the app's window, as its own close button does. */
  closeWindow?(): Promise<void>;
  /** Set when the window has no title bar, so the UI's toolbar is it. */
  titleBar?: true;
  /** Calls run with what the app's menu asks of the tabs, such as
   * "new-tab", until the function it returns is called. */
  onCommand?(run: (name: string) => void): () => void;
}
