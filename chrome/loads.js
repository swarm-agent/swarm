// Whether the page of a tab came, and in plain words why not. It only keeps what Chrome said about the last request of a tab.
const loads = new Map();

const reasons = [
  [/NAME_NOT_RESOLVED|NAME_RESOLUTION_FAILED|NAME_COLLISION/, 'the name was not found'],
  [/^DNS_/, 'the name could not be looked up'],
  [/INTERNET_DISCONNECTED/, 'this Chrome has no connection to the internet'],
  [/ADDRESS_UNREACHABLE|NETWORK_/, 'the network did not lead there'],
  [/PROXY|TUNNEL/, 'the proxy of this Chrome did not let it through'],
  [/CONNECTION_REFUSED/, 'nothing answers at that address and port'],
  [/TIMED_OUT/, 'the site did not answer in time'],
  [/EMPTY_RESPONSE|CONNECTION_(RESET|CLOSED|ABORTED)/, 'the site ended the connection without an answer'],
  [/^CERT_/, 'Chrome does not trust the certificate of the site'],
  [/SSL|TLS|ECH_/, 'no safe connection to the site could be made'],
  [/TOO_MANY_REDIRECTS/, 'the site leads in a circle'],
  [/UNSAFE_PORT/, 'Chrome opens no pages at that port'],
  [/BLOCKED/, 'it was blocked in this Chrome'],
];

export const asked = d => { loads.set(d.tabId, { request: d.requestId, url: d.url }); };
export function came(d) {
  const l = loads.get(d.tabId);
  if (d.type === 'main_frame' && l?.request === d.requestId) Object.assign(l, { came: true, status: d.statusCode });
}
export function failed(d) {
  const l = loads.get(d.tabId); // one that a newer request took the place of says nothing
  if (d.type === 'main_frame' && l?.request === d.requestId) l.error = String(d.error || '').replace(/^net::(ERR_)?/, '');
}
export const forget = tab => loads.delete(tab);
export const clear = () => loads.clear();

function reason({ error, status } = {}) {
  if (error && error !== 'ABORTED') return reasons.find(([is]) => is.test(error))?.[1] || `Chrome says ${error.replace(/[^A-Z0-9_]/g, '').toLowerCase().replaceAll('_', ' ')}`;
  return status >= 400 ? `the site answered with the error ${status} and no page` : 'Chrome shows an error in its place';
}

// missing says why there is no page in a tab, or nothing if there is one. before: what a step that opens a page found there.
export async function missing(tab, before) {
  const l = loads.get(tab);
  if (l && !l.came && !l.error) return 'The page did not load so far: the site has not answered yet.';
  const stays = async () => ((await chrome.tabs.get(tab)).url || '') === before;
  if (before !== undefined && l && l.url !== before.split('#')[0] && await stays()) {
    return 'The page did not load: the site sent none. It may be a file, which Chrome downloads.';
  }
  const why = await chrome.scripting.executeScript({ target: { tabId: tab }, injectImmediately: true, func: () => 0 }).then(() => '', e => String(e?.message));
  return /error page/i.test(why) ? `The page did not load: ${reason(l)}.` : '';
}
