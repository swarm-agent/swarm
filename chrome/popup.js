// The small window behind the icon: what waits, what is in use, and what is wrong.
import { make, send } from './make.js';

const main = document.getElementById('main');
const state = { up: 'connected', away: 'not reached', old: 'its Swarm is too old for this' };

async function draw() {
  const now = await send({ now: true });
  if (!now) return;
  main.replaceChildren(make('h1', {}, 'Swarm'));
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
