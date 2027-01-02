// What a thread does in its tabs, one step at a time.
import { barred, clean, guard, lan, leads, site, store, wrong } from './addresses.js';
import { ask } from './asking.js';
import { say } from './helper.js';
import { forget, missing } from './loads.js';
import { bypass } from './mode.js';
import { add, drop, mark, save, state } from './threads.js';

class No extends Error {} // its text is for the thread
const most = 40000; // bytes of a page at a time
const jobs = new Map();
const last = {}; // what each thread did last

const away = at => `This leads to ${at ? `${at}, ` : ''}an address that only the person's own computer can reach. A thread of another computer cannot open it, and there is no way around that.`;
const gone = 'The page is not there: it did not load, or Chrome lets no plugin work on it.';
const line = (v, n) => String(v ?? '').replace(/[\p{Cc}\p{Cf}\s]+/gu, ' ').trim().slice(0, n);
const pause = ms => new Promise(f => setTimeout(f, ms));

export const waits = key => [...jobs.values()].some(j => j.t.key === key && j.waiting);
export const doing = key => last[key] || '';

export async function step(c, s) {
  const did = d => say(c.id, { did: { id: s.id, ok: false, ...d } });
  const t = state.threads[`${c.id}/${s.thread}`], id = `${c.id}/${s.id}`;
  if (!s.id || jobs.has(id)) return;
  if (!t) return did({ error: 'The person has not allowed this thread to use the browser, or has ended it.' });
  const stop = new AbortController();
  const job = { id, t, s, signal: stop.signal, stop: why => stop.abort(why), waiting: false, begun: false };
  jobs.set(id, job);
  t.used = Date.now();
  let left = 30;
  const clock = setInterval(() => {
    if (!job.waiting && --left <= 0) job.stop(new No(job.begun
      ? 'The page did not answer in time, so it is not known whether this was done. It may show a question to the person.'
      : 'The page did not answer in time. It may show a question to the person.'));
  }, 1000);
  const stopped = new Promise((_, no) => stop.signal.addEventListener('abort', () => no(stop.signal.reason)));
  stopped.catch(() => {});
  try {
    const d = await Promise.race([perform(job), stopped]);
    did({ ok: true, ...d });
  } catch (e) {
    if (e !== null) did({ error: e instanceof No ? e.message : gone, ...(job.tab && t.tabs[job.tab] ? { tab: job.tab } : {}) }); // Chrome's own words can have an address in them
  } finally {
    clearInterval(clock);
    jobs.delete(id);
    t.used = Date.now();
    if (state.threads[t.key]) save();
  }
}

export const cancel = (computer, id) => jobs.get(`${computer}/${id}`)?.stop(null);
export function leave(computer) {
  for (const j of jobs.values()) if (j.t.computer === computer) j.stop(null);
}
export function ended(key, why) {
  delete last[key];
  for (const j of jobs.values()) if (j.t.key === key) j.stop(new No(j.begun ? 'The person ended it in the middle of this step: look whether it was done.' : why === 'person' ? 'The person ended it.' : 'It has ended.'));
}

// astray is for a tab that got to an address where its thread may not be.
export function astray(t, tab) {
  if (t.pc || !t.tabs[tab]) return; // for a thread of this computer it waits: see place
  drop(t, tab, away(''));
  chrome.tabs.remove(tab).catch(() => {});
}

// still is asked before anything is done: what was ended does nothing more.
function still(job) {
  if (job.signal.aborted) throw job.signal.reason;
  if (!state.threads[job.t.key]) throw new No('The person ended it.');
}

async function person(job, item) {
  still(job);
  const { t, s } = job;
  job.waiting = true;
  say(t.computer, { waits: { id: s.id } });
  try {
    const yes = await ask({ key: t.key, pc: t.pc, on: t.on, title: t.title, agent: line(s.agent, 100), ...item }, job.signal);
    still(job);
    if (!yes) throw new No('refused');
  } finally { job.waiting = false; }
}

// reach asks the person for an address of this computer or its network, and refuses it to threads of others.
async function reach(job, at, item = {}) {
  const { t } = job;
  if (!t.pc) throw new No(away(at));
  await person(job, { kind: 'address', address: at, what: `open ${at} for as long as this thread has the browser`, needs: [], ...item });
  if (!t.lan.includes(at)) t.lan.push(at);
  t.no = t.no.filter(o => o !== at);
  save();
  await guard();
  still(job);
}

// place makes sure that a tab is the thread's, and that the thread may be where it is.
async function place(job, id) {
  still(job);
  const { t } = job;
  if (!t.tabs[id]) throw new No(t.lost[id] || 'There is no such tab of this thread. Look at its tabs.');
  job.tab = id;
  const tab = await chrome.tabs.get(id).catch(() => null);
  if (!tab || !t.tabs[id]) throw new No(t.lost[id] || 'This tab is closed.');
  const url = tab.pendingUrl || tab.url || '', at = barred(t, url);
  if (at) {
    if (!t.pc) {
      astray(t, id);
      throw new No(away(at));
    }
    await reach(job, at, { tab: id });
    await chrome.tabs.update(id, { url });
    await settle(job, id);
    return place(job, id);
  }
  if (store(url)) throw new No('Chrome lets no plugin work in its store.');
  return tab;
}

// settle waits until a page is there, or for 12 seconds.
async function settle(job, id) {
  await pause(400);
  for (let i = 0; i < 120; i++) {
    still(job);
    const tab = await chrome.tabs.get(id).catch(() => null);
    if (!tab || tab.status === 'complete') return;
    await pause(100);
  }
}

// arrive is after a step that can lead elsewhere: to where, and what it wanted from here.
async function arrive(job, id, before) { // before: what was in the tab, if the step is only there to open a page
  const again = before !== undefined;
  await settle(job, id);
  let tab = await place(job, id), text = '';
  const mine = job.t.tabs[id], wants = mine.wants.splice(0).filter(at => !job.t.lan.includes(at));
  for (const at of wants) {
    try { await reach(job, at, { tab: id, what: `let the page load something from ${at}, for as long as this thread has the browser` }); } catch (e) {
      if (e.message !== 'refused') throw e;
      job.t.no.push(at);
      text += `The person did not allow the page to reach ${at}. `;
      continue;
    }
    text += again ? '' : `The page wanted to reach ${at}, which was stopped. It is allowed from now on. `;
    if (again) {
      await chrome.tabs.reload(id);
      await settle(job, id);
      tab = await place(job, id);
    }
  }
  const none = await missing(id, before);
  if (none) {
    still(job);
    await place(job, id); // it may just have gone where it may not be
    throw new No(again ? `${none} That is in tab ${id}.` : `The step was done, and it led to another page. ${none}`);
  }
  return { ...where(tab), ...(text ? { text: text.trim() } : {}) };
}

const where = tab => ({ tab: tab.id, url: clean(tab.pendingUrl || tab.url || ''), title: line(tab.title, 200) });

const run = (tabId, documentId, name, ...args) => chrome.scripting.executeScript({
  target: { tabId, documentIds: [documentId] }, injectImmediately: true, args: [name, args], func: (name, args) => swarmPage[name](...args),
}).then(([r]) => r.result);

// frames gives the parts of a page where the thread may be, the page itself first.
async function frames(job, id) {
  const target = { tabId: id, allFrames: true };
  const found = await chrome.scripting.executeScript({ target, injectImmediately: true, func: () => ({ url: location.href, origin: self.origin, size: innerWidth >= 60 && innerHeight >= 20 }) }).catch(() => []);
  still(job);
  const list = found.filter(f => f.result && !barred(job.t, f.result.url) && !barred(job.t, f.result.origin) && (f.frameId === 0 || f.result.size));
  list.sort((a, b) => (a.frameId !== 0) - (b.frameId !== 0));
  if (list[0]?.frameId !== 0) throw new No(await missing(id) || gone);
  await chrome.scripting.executeScript({ target: { tabId: id, documentIds: list.map(f => f.documentId) }, files: ['page.js'], injectImmediately: true });
  still(job);
  return list;
}

async function digest(...parts) {
  const b = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(JSON.stringify(parts)));
  return [...new Uint8Array(b)].slice(0, 16).map(n => n.toString(16).padStart(2, '0')).join('');
}

async function perform(job) {
  const { t, s } = job;
  if (s.url && String(s.url).length > 8000 || s.text && String(s.text).length > 200000) throw new No('That is too long.');
  switch (s.do) {
    case 'open': case 'go': return travel(job);
    case 'click': case 'type': case 'choose': return act(job);
    case 'tabs': return tabs(job);
    case 'read': return read(job);
    case 'scroll': {
      const tab = await place(job, s.tab), list = await frames(job, tab.id);
      last[t.key] = `scrolls ${site(tab.url)}`;
      const text = await run(tab.id, list[0].documentId, 'scroll', s.text === 'up');
      return { ...where(tab), text };
    }
    case 'close': {
      if (!t.tabs[s.tab]) throw new No(t.lost[s.tab] || 'There is no such tab of this thread.');
      const was = where(await chrome.tabs.get(s.tab));
      drop(t, s.tab, 'This tab is closed.');
      await chrome.tabs.remove(s.tab);
      return was;
    }
  }
  throw new No('This plugin does not know that step. It may be older than Swarm.');
}

async function tabs(job) {
  const lines = [];
  for (const id of Object.keys(job.t.tabs).map(Number)) {
    const tab = await chrome.tabs.get(id).catch(() => null), at = tab && barred(job.t, tab.pendingUrl || tab.url || '');
    if (tab) lines.push(at ? `tab ${id}: waits for the person to allow ${at}` : `tab ${id}: "${line(tab.title, 200)}" ${clean(tab.pendingUrl || tab.url || '')}`);
  }
  return { text: lines.join('\n') || 'No tab is open.' };
}

// With Bypass a try says that the step is free, so nobody judges it, and its mark says so too: if the person goes back to
// Auto before the step is done, it is tried again.
const free = seen => bypass() ? { seen: `free ${seen}`, free: true } : { seen };
const same = (s, seen) => s.seen === seen || bypass() && s.seen === `free ${seen}`;

// why says why the person has to allow a step: what the plugin itself said at the try, or else what Swarm says. With Bypass nothing does.
function why(s, needs) {
  if (bypass()) return [];
  return needs.length ? needs : s.ask ? [line(s.ask, 500)] : [];
}

// about tells the judge what is around a step: the text there, what was done before a box came up, and the form.
const about = l => [l.what, l.near && `Around it stands: "${l.near}"`, l.prior && `The step before this box: "${l.prior}"`,
  l.fields.length && `The form has: ${l.fields.slice(0, 15).map(f => `${line(f.name, 40)}: ${line(f.value, 60)}`).join('; ')}`].filter(Boolean).join('. ');

async function travel(job) {
  const { t, s } = job, opens = s.do === 'open', back = !opens && s.text === 'back' && !s.url;
  const tab = opens ? null : await place(job, s.tab);
  let url = '';
  if (!back) {
    const bad = wrong(s.url);
    if (bad) throw new No(bad);
    url = new URL(s.url).href;
  }
  const at = back ? '' : barred(t, url);
  if (at && !t.pc) throw new No(away(at));
  const to = back ? 'the page before' : clean(url), what = opens ? `open ${to} in a new tab` : `go ${back ? 'back ' : ''}to ${to} in the tab that shows ${site(tab.url) || 'an empty page'}`;
  const seen = await digest(s.do, url, tab?.id, tab?.url);
  if (s.try) return { what, ...free(seen), ...(tab ? where(tab) : {}) };
  if (!same(s, seen)) throw new No('It is not the same any more, so nothing was done. Look again.');
  const needs = why(s, []);
  const item = { site: back ? site(tab.url) : new URL(url).host, what, text: back ? '' : url, needs, tab: tab?.id };
  if (at) await reach(job, at, needs.length ? item : { text: url, tab: tab?.id }); // one answer for both
  else if (needs.length) await person(job, { kind: 'step', ...item });
  still(job);
  // Only now, as already the question for a name goes out to others.
  if (!back) {
    await leads(url);
    still(job);
    const here = barred(t, url);
    if (here) await reach(job, here, { text: url, tab: tab?.id });
  }
  last[t.key] = `opens ${back ? 'the page before' : new URL(url).host}`;
  if (opens) {
    const win = await chrome.windows.getLastFocused({ windowTypes: ['normal'] }).catch(() => null);
    still(job);
    // It begins empty, so that Chrome knows what it may not open before it opens anything.
    const made = win ? await chrome.tabs.create({ url: 'about:blank', active: false, windowId: win.id }) : (await chrome.windows.create({ url: 'about:blank', focused: false })).tabs[0];
    try {
      still(job);
      job.tab = made.id;
      await add(t, made.id);
      still(job);
    } catch (e) {
      chrome.tabs.remove(made.id).catch(() => {});
      throw e;
    }
    job.begun = true;
    await chrome.tabs.update(made.id, { url });
    return arrive(job, made.id, '');
  }
  await place(job, tab.id);
  job.begun = true;
  forget(tab.id);
  if (!back) {
    await chrome.tabs.update(tab.id, { url });
    return arrive(job, tab.id, tab.url || '');
  }
  // Chrome's own way back leaves out pages that no hand has touched.
  await chrome.scripting.executeScript({ target: { tabId: tab.id }, injectImmediately: true, func: () => history.back() })
    .catch(() => chrome.tabs.goBack(tab.id)) // where no page came, nothing of the plugin runs
    .catch(() => { throw new No('Chrome does not lead back from here. Go to the address instead.'); });
  await settle(job, tab.id);
  if (site((await place(job, tab.id)).url)) return arrive(job, tab.id, tab.url || '');
  await chrome.tabs.update(tab.id, { url: tab.url }); // it began with an empty one
  await settle(job, tab.id);
  throw new No('There is no page before this one.');
}

async function read(job) {
  const { t, s } = job, tab = await place(job, s.tab), mine = t.tabs[tab.id];
  last[t.key] = `reads ${site(tab.url)}`;
  const lines = [];
  for (const f of await frames(job, tab.id)) {
    const r = await run(tab.id, f.documentId, 'read', mine.next).catch(e => { if (f.frameId === 0) throw e; });
    still(job);
    if (!r) continue; // a frame that went away
    mine.next = Math.max(mine.next, r.next); // a number is never given twice in a tab
    if (f.frameId !== 0 && r.lines.length) lines.push(`(from here on: a part of the page from ${site(f.result.url) || 'the same site'})`);
    lines.push(...r.lines);
  }
  save();
  await place(job, tab.id); // it can have gone elsewhere meanwhile
  const from = Math.max(0, Number(s.from) || 0), size = l => new TextEncoder().encode(l).length + 1;
  let n = from, bytes = 0;
  while (n < lines.length && (bytes += size(lines[n])) <= most) n++;
  return { ...where(tab), text: lines.slice(from, n).join('\n'), ...(n < lines.length ? { more: n } : {}) };
}

// look finds the thing that a step is about, and says what the step would do.
async function look(job, tab) {
  const { t, s } = job, asked = { do: s.do, text: String(s.text ?? ''), enter: !!s.enter };
  for (const f of await frames(job, tab.id)) {
    const r = await run(tab.id, f.documentId, 'look', s.ref, asked).catch(() => null);
    still(job);
    if (!r) continue;
    if (r.error) throw new No(r.error);
    const here = site(f.result.url) || site(tab.url);
    let what = `${r.what} on ${here}`;
    for (const url of r.leads) {
      if (/^(about|javascript|blob):/i.test(url)) continue;
      const bad = wrong(url), at = barred(t, url);
      if (bad) throw new No(bad);
      if (at && !t.pc) throw new No(away(at));
      if (at) r.at = at;
      what += `, which ${r.sends ? 'sends the form to' : 'leads to'} ${clean(url).slice(0, 300)}`;
    }
    return { ...r, what, here, asked, documentId: f.documentId, seen: await digest(f.documentId, s.ref, r.mark, asked) };
  }
  throw new No(`There is no [${line(s.ref, 10)}] on this page now. Read it again.`);
}

async function act(job) {
  const { t, s } = job, tab = await place(job, s.tab);
  let l = await look(job, tab);
  if (s.try) return { ...where(tab), what: about(l), needs: bypass() ? '' : l.needs.join(' '), after: l.after, ...free(l.seen) };
  const changed = 'It is not the same any more, so nothing was done. Read the page and look again.';
  if (!same(s, l.seen)) throw new No(changed);
  const needs = why(s, l.needs);
  const item = { site: l.here, what: l.what, text: s.do === 'click' ? '' : l.asked.text, fields: l.fields, needs, tab: tab.id };
  if (l.at) await reach(job, l.at, needs.length ? item : { tab: tab.id });
  else if (needs.length) await person(job, { kind: 'step', ...item });
  if (needs.length || l.at) {
    await place(job, tab.id);
    l = await look(job, tab);
    if (!same(s, l.seen)) throw new No(changed);
  }
  still(job);
  last[t.key] = `${{ click: 'clicks', type: 'types', choose: 'chooses' }[s.do]} on ${l.here}`;
  mark(t, tab.id).catch(() => {});
  job.begun = true;
  // The page can go away while it is clicked, and then says nothing more.
  const r = await run(tab.id, l.documentId, 'act', s.ref, l.asked, l.mark, needs.length > 0).catch(() => ({}));
  if (r?.changed) throw new No(changed);
  if (r?.error) throw new No(r.error);
  return arrive(job, tab.id);
}
