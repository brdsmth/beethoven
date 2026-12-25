import type { Connect } from './connect-preload';

// The app's own page: choosing a server, and what shows when one can't be
// reached. Once connected, everything on screen is the server's.

const connect = (window as unknown as { connect: Connect }).connect;
const $ = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;

function say(error: string) {
  $('error').textContent = error;
  $('error').hidden = !error;
}

async function open(address: string) {
  const buttons = document.querySelectorAll('button');
  buttons.forEach(b => { b.disabled = true; });
  say('');
  say(await connect.open(address)); // on success the window moves on to the server
  buttons.forEach(b => { b.disabled = false; });
}

function button(cls: string, text: string, run: () => void) {
  const b = Object.assign(document.createElement('button'), { className: cls, textContent: text, onclick: run });
  b.type = 'button';
  return b;
}

async function draw() {
  const { servers, error } = await connect.state();
  say(error);
  $('servers').replaceChildren(...servers.map((s, i) => {
    const li = document.createElement('li');
    const choose = button('open', s.name, () => open(s.origin));
    choose.append(Object.assign(document.createElement('span'), { textContent: s.origin }));
    li.append(choose);
    if (i > 0) { // this computer always stays
      const forget = button('forget', 'Remove', async () => { await connect.forget(s.origin); draw(); });
      forget.setAttribute('aria-label', 'Remove ' + s.name);
      li.append(forget);
    }
    return li;
  }));
}

$('add').addEventListener('submit', e => {
  e.preventDefault();
  open($<HTMLInputElement>('address').value);
});
draw();
