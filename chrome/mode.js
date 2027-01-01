// Whether steps ask the person: with Auto only the most critical ones, with Bypass none. Only their click in popup.html changes
// it. Nothing that a Swarm or a page sends gets here: they hear which one is on, and no more.
let mode = 'auto';
export const now = () => mode;
export const bypass = () => mode === 'bypass';

export async function load() {
  await chrome.storage.local.setAccessLevel({ accessLevel: 'TRUSTED_CONTEXTS' }).catch(() => {}); // nothing that runs in a page reads or writes it
  if ((await chrome.storage.local.get('mode')).mode === 'bypass') mode = 'bypass';
}

export async function choose(to) {
  if (to !== 'auto' && to !== 'bypass' || to === mode) return;
  await chrome.storage.local.set({ mode: to });
  mode = to;
}
