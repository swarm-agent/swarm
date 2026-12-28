// The line to Swarm's helper on this computer, which Chrome starts. Only this plugin can talk to it.
const host = 'dev.swarmagent.chrome';

export const link = { problem: 'Connecting…', computers: [] };
let port = null, tries = 0, hear = () => {}, changed = () => {};

export function connect(hello, f, g) {
  if (f) [hear, changed] = [f, g];
  if (port) return;
  const mine = port = chrome.runtime.connectNative(host);
  mine.onMessage.addListener(m => {
    tries = 0;
    if (m.found) finds.get(m.found)?.(m.ips || []);
    else if (m.computers) {
      link.problem = '';
      link.computers = m.computers;
      changed();
    } else hear(m);
  });
  mine.onDisconnect.addListener(() => {
    const why = chrome.runtime.lastError?.message || '';
    port = null;
    for (const c of link.computers) hear({ down: c.id });
    link.computers = [];
    link.problem = plain(why);
    changed();
    setTimeout(() => connect(hello), Math.min(1000 * 2 ** tries++, 30000)); // the alarm does it if Chrome puts this to sleep
  });
  mine.postMessage({ hello });
}

function plain(why) {
  if (/not found/i.test(why)) return 'Swarm’s helper is not installed for this Chrome. Run “swarm chrome” in a terminal, or use the settings of the Swarm app. A Chrome from a snap or Flatpak cannot start it.';
  if (/forbidden/i.test(why)) return 'Chrome does not let this plugin start Swarm’s helper. Run “swarm chrome” again and load the plugin from the folder it names.';
  if (/exited|error when communicating/i.test(why)) return 'Swarm’s helper ended. If this stays, run “swarm chrome” again: Swarm may have moved to another place.';
  return 'Swarm’s helper does not answer. Trying again.';
}

export const send = m => port?.postMessage(m);

// lookUp asks the helper for the addresses of a name on this computer. It gives none if that takes too long.
const finds = new Map();
let finding = 0;
export function lookUp(name) {
  return new Promise(done => {
    const id = ++finding, end = ips => {
      clearTimeout(late);
      finds.delete(id);
      done(ips);
    }, late = setTimeout(end, 4000, []);
    finds.set(id, end);
    if (port) send({ find: id, name });
    else end([]);
  });
}

export const say = (to, said) => send({ to, said });
export const computer = id => link.computers.find(c => c.id === id);
