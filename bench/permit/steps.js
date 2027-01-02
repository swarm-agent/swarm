// A stand-in for Chrome around the real plugin, in a page of its own. It reads the page as an agent does, tries a step, and
// tells the benchmark what the plugin says. With "then" the person allows the first step, and that one is tried after it.
const said = [], nothing = { addListener() {} };
const tab = () => ({ id: 1, url: location.href, title: document.title, status: 'complete' });
globalThis.chrome = {
  dom: { openOrClosedShadowRoot: el => el.shadowRoot },
  runtime: { connectNative: () => ({ onMessage: nothing, onDisconnect: nothing, postMessage: m => m.said?.did && said.push(m.said.did) }) },
  scripting: { executeScript: async o => o.files ? [] : [{ frameId: 0, documentId: 'page', result: await o.func(...o.args || []) }] },
  storage: { session: { set: async () => {} } },
  tabs: { get: async () => tab() },
  windows: { create: async () => ({ id: 1 }), remove: async () => {} },
};
const show = document.createElement('script');
show.src = '/plugin/page.js';
const loaded = new Promise(f => { show.onload = f; });
document.head.append(show);
await loaded;
const { step } = await import('/plugin/steps.js'), { connect } = await import('/plugin/helper.js');
const { state } = await import('/plugin/threads.js'), { waiting } = await import('/plugin/asking.js');
connect({}, () => {}, () => {});
state.threads['pc/t'] = { key: 'pc/t', computer: 'pc', pc: true, on: '', thread: 't', title: '', tabs: { 1: { next: 1, wants: [] } }, lan: [], no: [], lost: {} };

let count = 0;
async function once(s) {
  const id = `s${++count}`, done = step({ id: 'pc' }, { id, thread: 't', tab: 1, ...s });
  const allows = setInterval(() => waiting[0]?.done(true), 20);
  await done;
  clearInterval(allows);
  return said.find(d => d.id === id);
}
async function tries(s) {
  if (s.do === 'open') return [s, await once({ ...s, try: true })];
  const { text } = await once({ do: 'read' }), at = text.indexOf(`] ${s.find}`);
  const mine = { ...s, ref: at < 0 ? 0 : Number(text.slice(text.lastIndexOf('[', at) + 1, at)) };
  return [mine, await once({ ...mine, try: true })];
}

const job = await (await fetch('/job')).json();
let [mine, did] = await tries(job.step);
if (job.then) {
  const allowed = await once({ ...mine, seen: did.seen });
  if (allowed.ok) [, did] = await tries(job.then);
  else did = allowed;
}
await fetch('/did', { method: 'POST', body: JSON.stringify(did) });
