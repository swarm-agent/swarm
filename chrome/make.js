// make builds a piece of a page. What it is given is only ever shown as text.
export function make(tag, set = {}, ...inside) {
  const el = Object.assign(document.createElement(tag), set);
  el.append(...inside.flat().filter(i => i !== null && i !== undefined && i !== ''));
  return el;
}
// critical is all that asks with Auto.
export const critical = 'paying, deleting for good, publishing or sending to other people, and giving or taking access or keys';
export const send = m => chrome.runtime.sendMessage(m);
