import type { DesktopBridge } from './bridge';

// Where the UI runs: a browser, or the desktop app showing the same pages.
// Everything that differs between them is here, so no component asks.

const app = (window as { beethovenDesktop?: DesktopBridge }).beethovenDesktop;

/** Signs in through the person's own browser; absent when this is it. */
export const signInWithBrowser = app && (() => app.signIn());

/** Goes to another site to approve something, which then returns to
 * Beethoven. The desktop app sends the person's browser, where they're
 * signed in to that site, and catches up when they come back. */
export function leaveFor(url: string) {
  if (!app) { location.assign(url); return; }
  addEventListener('focus', () => location.reload(), { once: true });
  app.openInBrowser(new URL(url, location.href).href);
}

/** Whether steps that take a trip to another site must start in the person's browser. */
export const leavesForBrowser = !!app;

/** Whether to offer the desktop app: not to someone already in it. */
export const offersDownload = !app;

/** Brings Beethoven forward, from a notification. */
export function show() {
  window.focus();
  app?.show();
}

/** Notifications are on until turned off in the desktop app, and off until
 * turned on in a browser, which has to ask first. */
export const notifyByDefault = !!app;
