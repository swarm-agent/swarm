// The threads that the person allowed. This is the only place that says so, and it is in the memory of Chrome alone:
// it is gone when Chrome closes.
import { guard, listen } from './addresses.js';
import { say } from './helper.js';

// leads: public names that turned out to lead to this computer or its network, groups: the tab group that each thread had last
export const state = { threads: {}, leads: [], groups: {} };
export const web = { origins: ['http://*/*', 'https://*/*'] };
const idle = 30 * 60 * 1000;

export const threads = () => Object.values(state.threads);
export const threadOf = tab => threads().find(t => t.tabs[tab]);
export const save = () => chrome.storage.session.set({ state });

let changed = () => {}, over = () => {}, busy = () => false;
export function on(f) { ({ changed, over, busy } = f); }

export async function load() {
  Object.assign(state, (await chrome.storage.session.get('state')).state);
  for (const t of threads()) for (const id of Object.keys(t.tabs)) if (!await chrome.tabs.get(+id).catch(() => null)) delete t.tabs[id];
  listen(threads().length > 0);
  await guard();
}

export async function allow(ask) {
  if (!await chrome.permissions.contains(web)) return false;
  listen(true);
  // lan: addresses here that the person allowed, no: refused ones, lost: why tabs are gone
  state.threads[ask.key] = { key: ask.key, computer: ask.computer, pc: ask.pc, on: ask.on, thread: ask.thread, title: ask.title, ask: ask.id, group: state.groups[ask.key] ?? null, since: Date.now(), used: Date.now(), tabs: {}, lan: [], no: [], lost: {} };
  save();
  changed();
  return true;
}

// end takes the permission away at once. What is cleaned up after that does not hold it up.
export async function end(key, why) {
  const t = state.threads[key];
  if (!t) return;
  delete state.threads[key];
  if (t.group !== null) state.groups[key] = t.group; // for when it is allowed again
  over(t, why);
  save();
  changed();
  if (why) say(t.computer, { ended: { thread: t.thread, why } });
  if (t.group !== null) await chrome.tabGroups.update(t.group, { title: 'Swarm (ended)', color: 'grey' }).catch(() => {});
  // A tab that still loads answers late, and holds up nothing.
  await Promise.race([Promise.all(Object.keys(t.tabs).map(id => unmark(+id))), new Promise(f => setTimeout(f, 2000))]);
  await guard();
  if (threads().length) return;
  listen(false);
  await chrome.permissions.remove(web).catch(() => {});
}

export function endIdle() {
  for (const t of threads()) if (Date.now() - t.used > idle && !busy(t.key)) end(t.key, 'idle');
}

// add puts a new tab into the group of its thread, one after the other: two at once would make two groups.
let adding = Promise.resolve();
export const add = (t, id) => adding = adding.catch(() => {}).then(() => put(t, id));

async function put(t, id) {
  t.tabs[id] = { next: 1, wants: [] };
  save();
  await guard();
  const now = t.group !== null && await chrome.tabGroups.get(t.group).catch(() => null);
  if (!now) t.group = null; // it went with its last tab. Chrome tells of the new one before it is noted here
  const group = await chrome.tabs.group(now ? { groupId: t.group, tabIds: id } : { tabIds: id, createProperties: { windowId: (await chrome.tabs.get(id)).windowId } });
  t.group = group;
  save();
  await chrome.tabGroups.update(group, { title: `Swarm: ${t.title.slice(0, 30)}`, color: 'blue' });
}

// drop forgets a tab: it is closed, or the person's from now on.
export function drop(t, id, why) {
  if (!t.tabs[id]) return;
  delete t.tabs[id];
  t.lost[id] = why;
  save();
  guard();
}

export async function mark(t, tabId) {
  const target = { tabId };
  await chrome.scripting.executeScript({ target, files: ['page.js'], injectImmediately: true });
  await chrome.scripting.executeScript({ target, injectImmediately: true, args: [t.title, t.on], func: (title, on) => swarmPage.mark(title, on) });
  if (!state.threads[t.key]) await unmark(tabId); // it ended meanwhile
}

const unmark = tabId => chrome.scripting.executeScript({ target: { tabId }, injectImmediately: true, func: () => globalThis.swarmPage?.unmark() }).catch(() => {});
