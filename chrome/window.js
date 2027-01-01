// The window in which the person answers one question.
import { make, send } from './make.js';

const id = location.search.slice(1), main = document.getElementById('main');
const w = await send({ get: id });
if (!w?.id) window.close();

const facts = make('dl', {}, [['Computer', w.on], ['Thread', w.title], w.agent && w.agent !== w.title && ['Agent', w.agent]].filter(Boolean).flatMap(([a, b]) => [make('dt', {}, a), make('dd', {}, b)]));
const problem = make('p', { className: 'warn', hidden: true });
const no = make('button', { disabled: true }, 'Don’t allow'), yes = make('button', { className: 'main', disabled: true }, 'Allow');

if (w.kind === 'thread') {
  main.append(...[make('h1', {}, 'May this thread use your Chrome?'), facts,
    make('h2', {}, 'Why, in its words'), make('div', { className: 'said' }, w.why || 'It gave no reason.'),
    make('h2', {}, 'What it could do'),
    make('ul', {},
      make('li', {}, 'Open pages in tabs of its own, read them, click and type there. You are signed in there as always.'),
      make('li', {}, 'You are asked again before it sends a form or does something that looks final, costs money or reaches others.'),
      make('li', {}, w.pc ? 'You are asked before it opens an address on this computer or in your network.' : 'It cannot open addresses on this computer or in your network.')),
    make('h2', {}, 'What it cannot do'),
    make('ul', {}, make('li', {}, 'See your other tabs, or read or type into fields for passwords, cards and codes.')),
    make('p', { className: 'small' }, 'It ends when you end it, when the thread is done, when Chrome closes, or after 30 minutes without use. Chrome may ask once more whether Swarm may read pages.'), problem].filter(Boolean));
} else {
  main.append(...[make('h1', {}, w.kind === 'address' ? 'May it open an address that only this computer can reach?' : 'May it do this one step?'),
    make('div', { className: 'site' }, w.address || w.site), make('p', {}, `It wants to ${w.what}.`),
    w.text && make('h2', {}, w.fields ? 'The text' : 'The whole address'), w.text && make('div', { className: 'said' }, w.text),
    w.kind === 'address' && make('p', { className: 'warn' }, 'A page there may trust whoever sits at this computer, such as a router or a program you are building.'),
    w.needs?.length && make('div', { className: 'warn' }, w.needs.map(n => make('div', {}, n))),
    w.fields?.length && make('h2', {}, 'What is in the form'),
    w.fields?.length && make('dl', {}, w.fields.flatMap(f => [make('dt', {}, f.name || '(no name)'), make('dd', {}, f.value)])),
    facts, w.tab && make('button', { onclick: () => send({ look: id }) }, 'Show me the page')].filter(Boolean));
}
main.append(make('footer', {}, no, yes));

// A click or key that was meant for something else must not answer.
let wake = 0;
const rest = () => {
  no.disabled = yes.disabled = true;
  clearTimeout(wake);
  wake = setTimeout(() => { no.disabled = yes.disabled = false; }, 800);
};
addEventListener('focus', rest);
rest();

no.onclick = e => e.isTrusted && send({ answer: id, allow: false });
yes.onclick = async e => {
  if (!e.isTrusted) return;
  if (w.kind === 'thread' && !await chrome.permissions.request({ origins: ['http://*/*', 'https://*/*'] }).catch(() => false)) return refused();
  if ((await send({ answer: id, allow: true }))?.access === false) refused();
};
function refused() {
  problem.textContent = 'Chrome did not give Swarm access to pages, so nothing is allowed yet. Press Allow again, or Don’t allow.';
  problem.hidden = false;
}
