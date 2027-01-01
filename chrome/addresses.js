// Which addresses only this computer can reach, what keeps the tabs of threads away from them, and how an address
// looks when it leaves the plugin.
import { lookUp } from './helper.js';
import * as loads from './loads.js';
import { state, save, threads, threadOf } from './threads.js';

const bare = name => name.toLowerCase().replace(/^\[|\]$/g, '').replace(/\.+$/, '');

// lanIP takes an address as Chrome writes it, with numbers in the usual form.
function lanIP(ip) {
  if (ip.includes(':')) return /^(::|64:ff9b:|f[cd][0-9a-f]{2}:|fe[89ab][0-9a-f]:)/.test(ip); // no public one begins with ::
  const [a, b] = ip.split('.').map(Number);
  return a === 0 || a === 10 || a === 127 || a === 192 && b === 168 || a === 169 && b === 254 ||
    a === 172 && b >= 16 && b <= 31 || a === 100 && b >= 64 && b <= 127;
}

function lanName(name) {
  if (name.includes(':') || /^\d+(\.\d+){3}$/.test(name)) return lanIP(name);
  return !name.includes('.') || /\.(local|localhost|internal|ts\.net)$/.test(name);
}

const parse = url => { try { return new URL(url); } catch { return null; } };
const web = u => u && (u.protocol === 'http:' || u.protocol === 'https:');
const port = u => u.port || (u.protocol === 'https:' ? '443' : '80');

// lan gives host and port if only this computer can reach the address, else nothing.
export function lan(url) {
  let u = parse(url);
  if (u?.protocol === 'blob:') u = parse(u.origin);
  if (!web(u)) return '';
  const name = bare(u.hostname);
  return lanName(name) || state.leads.includes(name) ? `${name.includes(':') ? `[${name}]` : name}:${port(u)}` : '';
}

// barred gives host and port if a thread may not be there now.
export function barred(t, url) {
  const at = lan(url);
  return at && !(t.pc && t.lan.includes(at)) ? at : '';
}

// leads finds out before anything goes there whether a public name leads to this computer or its network. It gives host
// and port, or nothing, also if the name cannot be looked up: then what answers is looked at.
export async function leads(url) {
  const u = parse(url), name = u && bare(u.hostname);
  if (!web(u) || lanName(name) || /^[\d.]+$|:/.test(name)) return lan(url);
  if ((await lookUp(name)).some(ip => lanIP(bare(ip)))) await known(name);
  return lan(url);
}

// known notes a public name that leads here. From then on Chrome stops it before a request goes out.
function known(name) {
  if (state.leads.includes(name)) return;
  state.leads = [...state.leads.slice(-199), name];
  save();
  return guard();
}

// wrong says why no thread may open an address, or nothing.
export function wrong(url) {
  const u = parse(url);
  if (!web(u)) return 'Only http and https addresses can be opened.';
  if (u.username || u.password) return 'An address with a name or password in it is not opened.';
  if (store(url)) return 'Chrome lets no plugin work in its store.';
  return '';
}

export function store(url) {
  const u = parse(url);
  return !!u && (u.hostname === 'chromewebstore.google.com' || u.hostname === 'chrome.google.com' && u.pathname.startsWith('/webstore'));
}

export const site = url => { const u = parse(url); return web(u) ? u.host : ''; };

const secretName = /(token|secret|session|passw|pwd|auth|code|key|sig|signature|ticket|state|nonce|sid|otp|jwt)$/i;

function random(s) {
  try { s = decodeURIComponent(s); } catch { /* as it is */ }
  if (/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-/i.test(s)) return true;
  return (s.match(/[A-Za-z0-9]{16,}/g) || []).some(r => /\d/.test(r) && /[A-Za-z]/.test(r) || /\d{20}/.test(r) || (r.match(/[a-z][A-Z]/g) || []).length > 3) ||
    s.length >= 24 && !/\s/.test(s) && /\d/.test(s) && /[a-z]/.test(s) && /[A-Z]/.test(s) && /[_+/=.~-]/.test(s);
}

// clean is how an address may leave the plugin.
export function clean(url) {
  const u = parse(url);
  if (!web(u)) return '';
  const path = u.pathname.split('/').map(p => random(p) ? '...' : p).join('/');
  const query = u.search.slice(1).split('&').filter(Boolean).map(p => {
    const [name, ...rest] = p.split('='), value = rest.join('=');
    if (!rest.length) return random(name) ? '...' : name;
    return (random(name) ? '...' : name) + '=' + (random(value) || value.length > 5 && secretName.test(name) ? '...' : value);
  }).join('&');
  return `${u.protocol}//${u.host}${path}${query ? '?' + query : ''}`.slice(0, 2000);
}

// Chrome itself stops a request of these tabs before it goes out, also after a redirect.
const all = ['main_frame', 'sub_frame', 'stylesheet', 'script', 'image', 'font', 'object', 'xmlhttprequest', 'ping', 'csp_report', 'media', 'websocket', 'webtransport', 'webbundle', 'other'];
const start = '^[a-z]+://([^/]*@)?', end = '\\.?(:[0-9]+)?/';
const never = [
  `${start}[^/.:@\\[]+${end}`,
  `${start}[^/:@]+\\.(local|localhost|internal|ts\\.net)${end}`,
  `${start}(0|10|127|192\\.168|169\\.254)\\.[0-9.]+${end}`,
  `${start}172\\.(1[6-9]|2[0-9]|3[01])\\.[0-9.]+${end}`,
  `${start}100\\.(6[4-9]|[7-9][0-9]|1[01][0-9]|12[0-7])\\.[0-9.]+${end}`,
  `${start}\\[(::|64:ff9b:|f[cd][0-9a-f][0-9a-f]:|fe[89ab][0-9a-f]:)[^/]*\\](:[0-9]+)?/`,
];
const literal = s => (s.includes(':') ? `[${s}]` : s).replace(/[.\\[\](){}*+?^$|]/g, '\\$&');

function open(at) {
  const cut = at.lastIndexOf(':'), name = literal(bare(at.slice(0, cut))), n = at.slice(cut + 1);
  const scheme = { 80: '(http|ws)', 443: '(https|wss)' }[n];
  return scheme ? `^${scheme}://([^/]*@)?${name}\\.?/` : `${start}${name}\\.?:${n}/`;
}

let last = Promise.resolve();

// guard sets the rules anew for all tabs of threads. A tab goes nowhere before it is done.
export function guard() {
  return last = last.catch(() => {}).then(async () => {
    const list = [], tabs = threads().flatMap(t => Object.keys(t.tabs).map(Number));
    const add = (priority, type, regexFilter, tabIds) => list.push({ id: list.length + 1, priority, action: { type }, condition: { regexFilter, tabIds, resourceTypes: all } });
    if (tabs.length) {
      for (const r of never) add(1, 'block', r, tabs);
      for (const name of state.leads) add(1, 'block', `${start}${literal(name)}${end}`, tabs);
    }
    for (const t of threads()) {
      const own = Object.keys(t.tabs).map(Number);
      if (t.pc && own.length) for (const at of t.lan) add(2, 'allow', open(at), own);
    }
    const old = await chrome.declarativeNetRequest.getSessionRules();
    await chrome.declarativeNetRequest.updateSessionRules({ removeRuleIds: old.map(r => r.id), addRules: list });
  });
}

// watch looks at the requests of these tabs. seen(t, tab) is called when a tab turns out to be where it may not be.
let seen = () => {};
export const watch = f => { seen = f; };

function asked(d) {
  if (threadOf(d.tabId)) loads.asked(d);
}

function answered(d) {
  const t = threadOf(d.tabId), u = parse(d.url);
  if (!t || !d.ip || !web(u) || !lanIP(bare(d.ip))) return;
  const name = bare(u.hostname);
  if (lanName(name)) return; // known by its name, and stopped by the rules
  known(name);
  if (barred(t, d.url) && (d.type === 'main_frame' || d.type === 'sub_frame' || bare(parse(d.initiator)?.hostname || '') === name)) seen(t, d.tabId);
}

function stopped(d) {
  loads.failed(d);
  const t = threadOf(d.tabId), at = t?.pc && d.error === 'net::ERR_BLOCKED_BY_CLIENT' && d.type !== 'main_frame' ? barred(t, d.url) : '';
  // What a page of the web tries to load from here is just stopped. A frame, or a part of a page that is allowed, can be asked for.
  if (!at || d.type !== 'sub_frame' && !lan(d.initiator || '')) return;
  const tab = t.tabs[d.tabId];
  if (!tab.wants.includes(at) && !t.no.includes(at) && tab.wants.length < 5) tab.wants.push(at);
}

// listen has to be called while the plugin has the right to pages: Chrome tells nothing to whoever listened before that.
export function listen(on) {
  const urls = ['http://*/*', 'https://*/*'], { onBeforeRequest, onResponseStarted, onBeforeRedirect, onCompleted, onErrorOccurred } = chrome.webRequest;
  for (const [event, f, types] of [[onBeforeRequest, asked, ['main_frame']], [onResponseStarted, loads.came], [onResponseStarted, answered], [onBeforeRedirect, answered], [onCompleted, answered], [onErrorOccurred, stopped]]) {
    event.removeListener(f);
    if (on) event.addListener(f, types ? { urls, types } : { urls });
  }
  if (!on) loads.clear();
}
