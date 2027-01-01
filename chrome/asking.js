// What waits for the person's answer, and the window that asks. A web page never gets near either.
export const waiting = [];
let shown = null, opening = false, changed = () => {};
const quiet = {}; // until when a thread that was refused opens no window

export function start(f) {
  changed = f;
  chrome.windows.onRemoved.addListener(id => {
    if (shown?.window !== id) return;
    const w = waiting.find(w => w.id === shown.item);
    if (w) w.closed = true; // that is no answer: it stays in the popup
    shown = null;
    next();
  });
}

// ask gives true, false, or null if nobody wants to know any more. item is shown to the person as it is.
export function ask(item, signal) {
  return new Promise(done => {
    const w = { ...item, id: crypto.randomUUID(), closed: item.kind === 'thread' && quiet[item.key] > Date.now() };
    w.done = v => {
      const i = waiting.indexOf(w);
      if (i < 0) return;
      waiting.splice(i, 1);
      if (v === false && item.kind === 'thread') quiet[item.key] = Date.now() + 60000;
      if (shown?.item === w.id) chrome.windows.remove(shown.window).catch(() => {});
      changed();
      done(v);
    };
    if (signal?.aborted) return done(null);
    signal?.addEventListener('abort', () => w.done(null));
    waiting.push(w);
    changed();
    next();
  });
}

export async function next(id) {
  if (id) {
    const w = waiting.find(w => w.id === id);
    if (!w) return;
    w.closed = false;
    if (shown?.item === id) return chrome.windows.update(shown.window, { focused: true });
    if (shown) { // the one there steps back
      const old = waiting.find(w => w.id === shown.item);
      if (old) old.closed = true;
      return chrome.windows.remove(shown.window).then(() => show(w));
    }
    return show(w);
  }
  const w = waiting.find(w => !w.closed);
  if (w) return show(w);
}

async function show(w) {
  if (shown || opening) return;
  opening = true;
  try {
    const win = await chrome.windows.create({ type: 'popup', url: `window.html?${w.id}`, width: 500, height: 620, focused: true });
    shown = { window: win.id, item: w.id };
  } catch {
    w.closed = true;
  } finally { opening = false; }
  if (!waiting.includes(w) && shown) chrome.windows.remove(shown.window).catch(() => {});
}
