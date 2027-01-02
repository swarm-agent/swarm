// The plugin: it hears what a Swarm wants, and what the person allows. See docs/chrome-plugin.md.
import * as addresses from './addresses.js';
import * as asking from './asking.js';
import * as helper from './helper.js';
import * as mode from './mode.js';
import * as steps from './steps.js';
import * as threads from './threads.js';

const { state } = threads;
const line = (v, n) => String(v ?? '').replace(/[\p{Cc}\p{Cf}\s]+/gu, ' ').trim().slice(0, n);
const asks = new Map(); // of threads: what takes each away
let newer = false;

const ready = (async () => {
  await mode.load();
  await threads.load();
  let { browser } = await chrome.storage.local.get('browser');
  if (!browser) await chrome.storage.local.set({ browser: browser = crypto.randomUUID() });
  return { browser, name: navigator.userAgentData.brands.some(b => b.brand === 'Google Chrome') ? 'Chrome' : 'Chromium', version: 1 };
})();
const connect = () => ready.then(hello => helper.connect(hello, heard, changed));

function heard(m) {
  if (m.up) return helper.say(m.up, { has: threads.threads().filter(t => t.computer === m.up).map(t => t.thread), mode: mode.now() });
  if (m.down) {
    steps.leave(m.down);
    for (const [k, a] of asks) if (a.computer === m.down) a.abort();
    return;
  }
  if (m.newer) return newer = true, renew();
  if (m.fresh) return threads.threads().length || asking.waiting.length || chrome.runtime.reload();
  const c = helper.computer(m.from), l = m.line;
  if (!c || !l) return;
  if (l.ask) asked(c, l.ask);
  if (l.over) {
    asks.get(`${c.id}/${l.over.thread}`)?.abort();
    threads.end(`${c.id}/${l.over.thread}`);
  }
  if (l.step) steps.step(c, l.step);
  if (l.cancel) steps.cancel(c.id, l.cancel.id);
}

async function asked(c, a) {
  const key = `${c.id}/${a.thread}`, answer = allow => helper.say(c.id, { answer: { id: a.id, thread: a.thread, allow } });
  if (!a.thread || !a.id) return;
  if (state.threads[key]) return answer(true); // the person did allow it, and has not ended it
  const before = asks.get(key);
  if (before?.id === a.id) return;
  before?.abort();
  if (asks.size > 50) return;
  const stop = new AbortController(), mine = { id: a.id, computer: c.id, abort: () => stop.abort() };
  asks.set(key, mine);
  const yes = await asking.ask({ kind: 'thread', key, computer: c.id, pc: !!c.pc, on: line(c.name, 100), thread: a.thread, title: line(a.title, 100) || 'A thread without a title', why: line(a.why, 500), of: a.id }, stop.signal);
  if (asks.get(key) === mine) asks.delete(key);
  if (yes !== null) answer(yes);
}

const renew = () => newer && !threads.threads().length && !asking.waiting.length && helper.send({ refresh: true });

function changed() {
  const n = asking.waiting.length, on = threads.threads().length, bad = helper.link.problem && helper.link.problem !== 'Connecting…';
  chrome.action.setBadgeText({ text: n ? '?' : bad ? '!' : on ? 'on' : '' });
  chrome.action.setBadgeBackgroundColor({ color: n ? '#d97706' : bad ? '#b91c1c' : '#2f7bff' });
  chrome.action.setTitle({ title: n ? 'Swarm waits for your answer' : bad ? helper.link.problem : on ? 'Swarm uses this Chrome' : 'Swarm' });
  chrome.runtime.sendMessage({ changed: true }).catch(() => {});
  renew();
}

threads.on({ changed, over: (t, why) => steps.ended(t.key, why), busy: steps.waits });
asking.start(changed);
addresses.watch(steps.astray);

const own = page => chrome.runtime.getURL(page);
chrome.runtime.onMessage.addListener((m, from, answer) => {
  if (from.id !== chrome.runtime.id) return;
  if (from.url?.startsWith(own('window.html')) || from.url?.startsWith(own('popup.html'))) {
    ready.then(() => person(m, from.url.startsWith(own('popup.html')))).then(answer, () => answer(null));
    return true;
  }
  if (m.end) ready.then(() => { // the bar on a page: it can end, and nothing else
    const t = from.tab && threads.threadOf(from.tab.id);
    if (t) threads.end(t.key, 'person');
  });
});

async function person(m, popup) {
  if (m.mode) return popup && choose(m.mode);
  if (m.get) return (({ done, ...w }) => ({ ...w, mode: mode.now() }))(asking.waiting.find(w => w.id === m.get) || {});
  if (m.answer) {
    const w = asking.waiting.find(w => w.id === m.answer);
    if (w && m.allow && w.kind === 'thread' && !await threads.allow({ ...w, id: w.of })) return { access: false };
    w?.done(m.allow === true);
    return {};
  }
  if (m.show) return asking.next(m.show);
  if (m.look) {
    const w = asking.waiting.find(w => w.id === m.look), tab = w?.tab && await chrome.tabs.update(w.tab, { active: true });
    return tab && chrome.windows.update(tab.windowId, { focused: true }).then(() => ({}));
  }
  if (m.end) return threads.end(m.end, 'person');
  return {
    mode: mode.now(), problem: helper.link.problem, computers: helper.link.computers,
    waiting: asking.waiting.map(({ id, kind, title, on, what, address }) => ({ id, kind, title, on, what, address })),
    threads: threads.threads().map(t => ({ key: t.key, title: t.title, on: t.on, since: t.since, doing: steps.doing(t.key) })),
  };
}

// choose is for a click of the person. Steps that wait for their OK go on with Bypass. An address here still waits.
async function choose(to) {
  await mode.choose(to);
  for (const c of helper.link.computers) helper.say(c.id, { mode: mode.now() });
  if (mode.bypass()) for (const w of asking.waiting.filter(w => w.kind === 'step')) w.done(true);
  changed();
}

chrome.tabs.onUpdated.addListener((id, change, tab) => ready.then(() => {
  const t = threads.threadOf(id);
  if (!t) return;
  // A tab that the person takes out of the group is theirs.
  if (change.groupId !== undefined && t.group !== null && change.groupId !== t.group) {
    chrome.scripting.executeScript({ target: { tabId: id }, func: () => globalThis.swarmPage?.unmark() }).catch(() => {});
    return threads.drop(t, id, 'The person took this tab for themself.');
  }
  if (change.url || change.status) {
    if (addresses.barred(t, tab.pendingUrl || tab.url || '')) return steps.astray(t, id);
    threads.mark(t, id).catch(() => {});
  }
}));
chrome.tabs.onRemoved.addListener(id => ready.then(() => {
  const t = threads.threadOf(id);
  if (t) threads.drop(t, id, 'This tab is closed.');
}));
chrome.tabs.onReplaced.addListener((now, before) => ready.then(() => {
  const t = threads.threadOf(before);
  if (t) threads.drop(t, before, 'This tab is closed.');
}));

// A group from an earlier use comes back when Chrome opens its tabs again, or the person clicks its button.
for (const event of [chrome.tabGroups.onCreated, chrome.tabGroups.onUpdated]) event.addListener(() => ready.then(threads.sweep).catch(() => {}));

chrome.alarms.create('minute', { periodInMinutes: 1 });
chrome.alarms.onAlarm.addListener(() => connect().then(threads.endIdle).then(threads.sweep).catch(() => {}));
chrome.runtime.onStartup.addListener(connect);
chrome.runtime.onInstalled.addListener(connect);
connect();
