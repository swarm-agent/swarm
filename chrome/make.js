// make builds a piece of a page. What it is given is only ever shown as text.
export function make(tag, set = {}, ...inside) {
  const el = Object.assign(document.createElement(tag), set);
  el.append(...inside.flat().filter(i => i !== null && i !== undefined && i !== ''));
  return el;
}
export const send = m => chrome.runtime.sendMessage(m);
