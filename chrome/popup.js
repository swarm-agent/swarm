// The small window behind the icon: what waits, what is in use, and what is wrong.
import { critical, make, send } from './make.js';

const main = document.getElementById('main');
const choices = [['auto', 'Auto', `Ordinary work just happens. Only this asks you first: ${critical}. So does a step that Swarm could not check.`], ['bypass', 'Bypass', 'No step asks you, not even those. One that waits for you now goes on at once.']];
const state = { up: 'connected', away: 'not reached', old: 'its Swarm is too old for this' };

async function draw() {
  const now = await send({ now: true });
  if (!now) return;
  // The setting stands first, so that nothing that comes up moves it under the pointer.
  main.replaceChildren(make('h1', {}, 'Swarm'), make('h2', {}, 'What threads do in this Chrome'), make('div', { className: 'choices' }, choices.map(([to, title, text]) =>
    make('button', { className: 'choice', ariaPressed: String(now.mode === to), onclick: e => e.isTrusted && send({ mode: to }) },
      make('b', {}, title, now.mode === to ? ' (on)' : ''), make('div', { className: 'small' }, text)))),
  make('p', { className: 'small' }, 'With both, each thread asks once before it begins. Passwords, cards and codes stay yours, and addresses on this computer or in your network keep a question of their own.'));
  const part = (title, rows) => rows.length && main.append(make('h2', {}, title), ...rows);
  if (now.problem) main.append(make('p', { className: 'warn' }, now.problem));
  part('Waits for your answer', now.waiting.map(w => make('div', { className: 'row' },
    make('div', {}, w.title, make('div', { className: 'small' }, w.kind === 'thread' ? `wants to use this Chrome, from ${w.on}` : `wants to ${w.what}`)),
    make('button', { className: 'main', onclick: () => send({ show: w.id }).then(() => window.close()) }, 'Look'))));
  part('Uses this Chrome', now.threads.map(t => make('div', { className: 'row' },
    make('div', {}, t.title, make('div', { className: 'small' }, `${t.on}, since ${new Date(t.since).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}${t.doing ? `, ${t.doing}` : ''}`)),
    make('button', { onclick: () => send({ end: t.key }) }, 'End'))));
  if (!now.waiting.length && !now.threads.length && !now.problem) main.append(make('p', {}, 'No thread uses this Chrome. If one asks, a window opens.'));
  part('Computers', now.computers.map(c => make('div', { className: 'row' },
    make('div', {}, c.name, make('div', { className: 'small' }, state[c.state] + (c.why ? `: ${c.why}` : ''))))));
}
chrome.runtime.onMessage.addListener(m => { if (m.changed) draw(); });
draw();
