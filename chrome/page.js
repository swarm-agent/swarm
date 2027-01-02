// What the plugin does inside a page: reading, looking at one thing, and using it. It runs apart from the scripts of
// the page, which can neither see nor call it, and gives nothing to them. It says what a step would do; whether that asks the person is decided in steps.js.
(() => {
  if (globalThis.swarmPage) return;
  const numbers = new WeakMap(), things = new Map(), secrets = new WeakSet();
  let bar = null;

  const clean = (s, n = 100) => {
    s = String(s ?? '').replace(/[\p{Cc}\p{Cf}\s]+/gu, ' ').trim();
    return s.length > n ? s.slice(0, n) + '…' : s;
  };
  const quote = (s, n) => `"${clean(s, n).replace(/"/g, "'")}"`;
  const plain = s => s.replace(/\[(\d+)\]/g, '($1)'); // only the plugin gives numbers
  const role = el => (el.getAttribute('role') || '').toLowerCase().split(' ')[0];
  const seenAt = (el, faint) => el.checkVisibility({ checkVisibilityCSS: true, checkOpacity: !faint });
  const rich = el => el.isContentEditable && !el.parentElement?.isContentEditable;
  const field = el => el.matches('input,textarea,select') || rich(el);
  const presses = el => el.matches('button,input[type=submit],input[type=button],input[type=image],input[type=reset]');

  const roles = new Set(['button', 'link', 'checkbox', 'radio', 'switch', 'tab', 'menuitem', 'menuitemcheckbox', 'menuitemradio', 'option', 'combobox', 'textbox', 'searchbox', 'slider', 'spinbutton', 'treeitem']);
  const usable = (el, style) => el.matches('a[href],area[href],button,input:not([type=hidden]),select,textarea,summary,[onclick]') || rich(el) || roles.has(role(el)) ||
    style.cursor === 'pointer' && (!el.parentElement || getComputedStyle(el.parentElement).cursor !== 'pointer') && !el.matches('html,body,label');

  // name is what a person would call a thing.
  function name(el) {
    const by = (el.getAttribute('aria-labelledby') || '').split(/\s+/).map(id => id && el.getRootNode().getElementById?.(id)).filter(Boolean).map(e => e.innerText).join(' ');
    const label = field(el) && el.labels?.length ? [...el.labels].map(l => l.innerText).join(' ') : '';
    const pressed = el.matches('input[type=submit],input[type=button],input[type=reset],input[type=image]') ? el.value || el.alt || el.type : '';
    const own = field(el) ? '' : el.innerText;
    const inner = field(el) ? '' : [...el.querySelectorAll('img[alt],svg title,[aria-label]')].slice(0, 3).map(e => e.alt || e.getAttribute('aria-label') || e.textContent).join(' ');
    const got = [by, el.getAttribute('aria-label'), label, pressed, own, el.getAttribute('placeholder'), el.getAttribute('title'), inner, el.getAttribute('data-testid'), el.getAttribute('name'), field(el) ? '' : el.id];
    return clean(got.find(s => clean(s)) || '', 300);
  }

  // secret says whether only the person may see and fill a field. One that was a password stays that.
  const secretWord = /passw|pwd|passphrase|passcode|kennwort|contrase|senha|mot de passe|card.?(num|no\b)|cc.?(num|exp|csc|cvc|name)|kartennummer|\bcv[cv]2?\b|\bcsc\b|security.?code|(one.?time|verif\w*|auth\w*|sms|2fa|mfa|login).?(code|pin|pass)|\b(otp|totp|pin|tan|2fa|mfa)\b|recovery.?code|seed.?phrase|private.?key|secret/i;
  function secret(el) {
    if (secrets.has(el)) return true;
    if (!el.matches('input,textarea,select')) return false;
    const auto = (el.getAttribute('autocomplete') || '').toLowerCase();
    const words = [el.name, el.id, el.getAttribute('aria-label'), el.getAttribute('placeholder'), name(el)].join(' ').replace(/[_-]+/g, ' ');
    const yes = el.type === 'password' || /(^|\s)(cc-|one-time-code|current-password|new-password)/.test(auto) || el.maxLength === 1 ||
      getComputedStyle(el).webkitTextSecurity !== 'none' || !/^(checkbox|radio|submit|button|image|reset|file)$/.test(el.type) && secretWord.test(words);
    if (yes) secrets.add(el);
    return yes;
  }
  new MutationObserver(list => {
    for (const m of list) if (m.oldValue?.toLowerCase() === 'password') secrets.add(m.target);
  }).observe(document, { subtree: true, attributes: true, attributeFilter: ['type'], attributeOldValue: true });

  function cardLike(s) { // a card number in a field that does not say so
    const d = s.replace(/[ -]/g, '');
    if (!/^\d{13,19}$/.test(d)) return false;
    return [...d].reverse().reduce((sum, c, i) => sum + (i % 2 ? (c * 2 > 9 ? c * 2 - 9 : c * 2) : +c), 0) % 10 === 0;
  }

  function value(el, n = 500) {
    if (el.type === 'file') return el.files.length ? '(files chosen)' : '(no file)';
    const v = el.matches('select') ? [...el.selectedOptions].map(o => o.label).join(', ') : rich(el) ? el.innerText : el.value;
    if (secret(el) || cardLike(v)) return v ? '(filled in, and not shown to agents)' : '(empty, only the person fills this in)';
    return clean(v) ? quote(v, n) : '(empty)';
  }

  const checked = el => el.matches('input[type=checkbox],input[type=radio]') ? el.checked : el.hasAttribute('aria-checked') ? el.getAttribute('aria-checked') === 'true' : null;

  function kind(el) {
    const r = role(el);
    if (el.matches('select')) return 'list';
    if (el.matches('input')) {
      if (presses(el)) return 'button';
      if (el.type === 'checkbox' || el.type === 'radio') return el.type;
      return el.type === 'file' ? 'file field' : 'field';
    }
    if (field(el)) return 'field';
    if (roles.has(r)) return { textbox: 'field', searchbox: 'field', option: 'choice', menuitem: 'menu item' }[r] || r;
    return el.matches('a,area') ? 'link' : el.matches('button,summary') ? 'button' : 'area';
  }

  function describe(el, n) {
    const k = kind(el), on = checked(el);
    let s = `[${n}] ${k} ${quote(name(el), 200)}`;
    if (field(el) && !presses(el) && on === null) s += ` = ${value(el)}`;
    if (el.matches('select') && !secret(el)) s += `, of: ${[...el.options].slice(0, 60).map(o => clean(o.label, 60)).join(' | ')}${el.options.length > 60 ? ' | …' : ''}`;
    if (on !== null) s += on ? ' (on)' : ' (off)';
    if (el.getAttribute('aria-expanded')) s += el.getAttribute('aria-expanded') === 'true' ? ' (open)' : ' (closed)';
    if (el.getAttribute('aria-selected') === 'true' || el.hasAttribute('aria-current')) s += ' (chosen)';
    if (el.disabled || el.getAttribute('aria-disabled') === 'true') s += ' (cannot be used now)';
    if (k === 'link' && el.host && el.host !== location.host && /^http/.test(el.protocol)) s += ` (to ${el.host})`;
    return s;
  }

  // children are what a person sees inside, also of parts that a page built for itself.
  function children(el) {
    const root = chrome.dom.openOrClosedShadowRoot(el);
    return root ? root.childNodes : el.matches('slot') && el.assignedNodes().length ? el.assignedNodes() : el.childNodes;
  }

  function read(first) {
    const lines = [];
    let next = first, now = '';
    const point = '\x01', bare = s => s.replace(/[\x01\s]+/g, ''); // point begins a list item: no text of a page has it
    const flush = () => {
      if (!bare(now)) return now = now.includes(point) ? point : ''; // it goes before what comes next in the item
      const s = now.replace(/\x01[\x01\s]*/g, '- ').replace(/\s+/g, ' ').trim();
      for (let i = 0; i < s.length; i += 4000) lines.push(s.slice(i, i + 4000));
      now = '';
    };
    const number = el => {
      if (!numbers.has(el)) {
        numbers.set(el, next);
        things.set(next++, new WeakRef(el));
      }
      return numbers.get(el);
    };
    const inside = (el, faint) => {
      for (const c of children(el)) walk(c, faint);
    };
    const walk = (node, faint) => {
      if (node.nodeType === 3) {
        if (!faint) now += plain(node.data.replace(/[\p{Cc}\p{Cf}\s]+/gu, ' '));
        return;
      }
      if (node.nodeType !== 1 || node === bar || node.matches('script,style,noscript,template,head,iframe,frame,object,embed')) return;
      const style = getComputedStyle(node);
      if (style.display === 'none') return;
      if (style.display !== 'contents') {
        if (!seenAt(node, true) && style.visibility === 'visible') return;
        faint = faint || style.opacity === '0';
      }
      const tag = node.localName, block = !/^(inline|contents|ruby)/.test(style.display);
      if (tag === 'br') return flush();
      if (usable(node, style) && style.visibility === 'visible') {
        const long = !field(node) && ((node.innerText || '').length > 200 || node.querySelector('a[href],button,input,select,textarea'));
        if (field(node) || !faint) {
          if (block || long) flush();
          now += long ? ` [${number(node)}] ${kind(node)}: ` : ` ${plain(describe(node, '#')).replace('[#]', `[${number(node)}]`)} `;
          if (!long) return block ? flush() : undefined;
        }
      }
      if (tag === 'img' || role(node) === 'img') {
        const alt = clean(node.alt || node.getAttribute('aria-label'), 200);
        if (alt && !faint) now += ` (picture: ${plain(alt)}) `;
        if (tag === 'img') return;
      }
      if (tag === 'svg') return;
      if (block) flush();
      if (/^h[1-6]$/.test(tag)) now += '#'.repeat(+tag[1]) + ' ';
      const before = now, count = lines.length;
      if (tag === 'li') now += point;
      inside(node, faint);
      if (tag === 'li' && lines.length === count && bare(now) === bare(before)) now = `${before} `; // an empty one
      if (tag === 'td' || tag === 'th') now += ' | ';
      else if (block && style.display !== 'inline-block' && style.display !== 'inline-flex') flush();
    };
    if (document.body) walk(document.body, false);
    flush();
    // Cells stand in one line for each row.
    return { lines: rows(lines), next };
  }
  const rows = lines => lines.reduce((out, l) => {
    if (l.endsWith('|') && out.length && out.at(-1).endsWith('|') && out.at(-1).length < 1000) out[out.length - 1] += ' ' + l;
    else out.push(l);
    return out;
  }, []);

  // Names of buttons that surely pay or delete for good, whole and at the last step. They ask also if the judge of Swarm would
  // miss them. All else is for that judge, as one word such as "Send" or "Delete" does not say enough.
  const sum = '(?:[A-Z]{0,3} ?\\p{Sc} ?\\d[\\d.,\\s]*|\\d[\\d.,\\s]*(?:\\p{Sc}|EUR|USD|GBP|CHF))';
  const final = [
    ['It pays or orders.', `(?:confirm and )?(?:pay|payer|pagar|paga|betaal)(?: now)? ${sum}|(?:jetzt )?${sum} (?:be)?zahlen|place (?:your |my |the )?order|order and pay|(?:confirm|complete) (?:your |my |the )?(?:purchase|payment)|(?:zahlungs|kosten)pflichtig bestellen`],
    ['It deletes for good.', '(?:permanently (?:delete|erase)|(?:endgültig|dauerhaft) löschen)(?: .*)?|(?:delete|erase)(?: .*)? (?:forever|permanently|for good)|.*(?:endgültig|dauerhaft) löschen|supprimer(?: .*)? définitivement|eliminar(?: .*)? (?:definitivamente|permanentemente)'],
  ].map(([why, names]) => [why, new RegExp(`^(?:${names})[.!]?$`, 'iu')]);
  const ends = el => final.filter(([, names]) => ['button', 'menu item'].includes(kind(el)) && names.test(name(el))).map(([why]) => why);

  const parts = form => [...form.elements].filter(e => e.matches('input:not([type=hidden]),textarea,select') && !presses(e));
  const formName = form => form ? name(form) && form.getAttribute('aria-label') || clean(form.querySelector('legend,h1,h2,h3')?.innerText) || '' : '';
  const submitter = form => [...form.elements].find(e => sends(e) === form && !e.disabled);
  const sends = el => el.matches('button,input[type=submit],input[type=image]') && (el.type === 'submit' || el.type === 'image') ? el.form : null;

  function find(n) {
    const el = things.get(n)?.deref();
    return el?.isConnected ? el : null;
  }

  const boxes = 'dialog,[role=dialog],[role=alertdialog],[aria-modal=true]';
  let last = null; // the last step here, the box it was in, whether the person allowed it, and which one came before that box

  // around gives the text that a person sees around a thing, which is [here] in it, with its own text if its name is another. What is
  // nearest is whole, and of a long box or form its beginning is there too. What the fields hold is told apart.
  function around(at, title, box, form) {
    let before = '', after = '', past = false, first = -1;
    const walk = (node, seen) => {
      if (after.length > 300) return;
      if (node === at) return past = true;
      if (node.nodeType === 3) {
        const s = seen ? clean(node.data, 1e5) : '';
        if (s && past) after += ` ${s}`;
        else if (s) before += `${s} `;
      }
      if (node.nodeType !== 1 || node === bar || node.matches('script,style,noscript,template,iframe,frame,object,embed,select,textarea,svg') && !node.contains(at)) return;
      const { display } = getComputedStyle(node);
      if (display === 'none') return;
      if (node === (box || form)) first = before.length;
      const inside = display === 'contents' ? seen : seenAt(node);
      const alt = inside && node.matches('img') ? clean(node.alt) : '';
      if (alt && past) after += ` ${alt}`;
      else if (alt) before += `${alt} `;
      for (const c of children(node)) walk(c, inside);
    };
    walk(box || document.body, true);
    const from = before.length - 2000;
    if (from > 0) before = `${first >= 0 && first < from ? before.slice(first, Math.min(first + 300, from)) : ''}… ${before.slice(from)}`;
    const own = field(at) ? '' : clean(at.innerText, 300);
    return `${before}[here${own && own !== clean(title) ? `: ${own}` : ''}] ${clean(after, 300)}`.trim();
  }

  // look says what a step would do, and does nothing. It gives null if the number is not from this page.
  function look(n, step) {
    if (!things.has(n)) return null;
    const el = find(n);
    if (!el || !seenAt(el, true)) return { error: 'That is not on the page any more. Read it again.' };
    // What counts is all that a click reaches, also around the thing.
    const at = el.closest('a[href],area[href],button,input,select,textarea,summary,[role=button],[role=link],[role=menuitem]') || el;
    if (el.disabled || at.disabled) return { error: 'It cannot be used now.' };
    if (el.type === 'file') return { error: 'Only the person chooses files.' };
    const k = kind(el), title = name(el), form = at.form || at.closest('form'), needs = [], leads = [];
    const box = at.closest(boxes);
    const inForm = form && formName(form) ? ` in the form ${quote(formName(form))}` : '';
    let what, goes = null;
    if (step.do === 'click') {
      what = `click the ${k} ${quote(title)}${inForm}`;
      needs.push(...ends(at));
      const link = at.closest('a[href],area[href]');
      if (link) leads.push(link.href);
      // A drawing that leads nowhere else: nobody can tell what it does.
      if (link && !name(link) && (!/^https?:$/.test(link.protocol) || link.href.split('#')[0] === location.href.split('#')[0])) needs.push('This link has no name, so nobody can say what it does.');
      goes = sends(at);
    } else if (step.do === 'type') {
      if (!field(el) && !['textbox', 'searchbox', 'combobox'].includes(role(el)) || el.matches('select,[type=checkbox],[type=radio]') || presses(el)) return { error: 'Nothing can be typed there.' };
      if (secret(el)) return { error: 'Only the person fills in passwords, cards and codes. Ask them to do it in this tab.' };
      if (el.readOnly || el.getAttribute('aria-readonly') === 'true') return { error: 'It cannot be changed.' };
      const full = !rich(el) && el.value;
      what = `type ${step.text.length} characters into the field ${quote(title)}${full ? ', in place of what is there' : ''}${inForm}`;
      if (step.enter) {
        what += ', and press Enter';
        if (el.matches('input') && form) goes = form;
      }
    } else {
      if (!el.matches('select')) return { error: 'This is no list to choose from. Click it, read the page, and click the choice.' };
      if (secret(el)) return { error: 'Only the person fills in passwords, cards and codes. Ask them to do it in this tab.' };
      if (!option(el, step.text)) return { error: 'The list has no such choice.' };
      what = `choose ${quote(option(el, step.text).label)} in the list ${quote(title)}${inForm}`;
    }
    if (goes) {
      const by = sends(at) ? at : submitter(goes);
      if (step.do === 'type' && by) {
        what += `, which does the same as ${quote(name(by))}`;
        needs.push(...ends(by));
      }
      leads.push(by?.hasAttribute('formaction') ? by.formAction : goes.hasAttribute('action') ? new URL(goes.getAttribute('action'), document.baseURI).href : location.href);
    }
    const fields = (goes || form ? parts(goes || form) : []).slice(0, 40).map(e => ({ name: clean(name(e)), value: checked(e) === null ? value(e, 2000) : checked(e) ? 'on' : 'off' }));
    const near = around(at, title, box, form);
    // A box that comes up right after a step that the person allowed often only asks whether they are sure: the judge sees both, and
    // says whether it is the same. The names of final buttons ask there too.
    const fresh = last && box && box !== last.box, after = fresh && last.yes ? last.what : '';
    // One that went through without a question is told too, as the box may not say what it is about.
    const prior = fresh ? last.yes ? '' : last.what : last && box ? last.prior : '';
    const mark = JSON.stringify([location.origin + location.pathname, el.localName, el.type, what, needs, after, prior, box ? near.replace(/\d+/g, '#') : '', leads, field(el) ? value(el, 1e5) : title, form ? parts(form).map(e => [e.name, value(e, 1e5), checked(e)]) : 0]);
    return { what, needs, near, after, prior, leads, sends: !!goes, fields, mark };
  }

  const option = (el, text) => {
    const list = [...el.options].filter(o => !o.disabled), t = clean(text).toLowerCase();
    return list.find(o => clean(o.label).toLowerCase() === t) || list.find(o => o.value === text);
  };

  // stay keeps what a click opens in this tab: only there is Chrome told what may not be opened.
  function stay(el) {
    if (!el?.target || /^_(self|parent|top)$/i.test(el.target) || document.getElementsByName(el.target).length) return;
    el.target = '_self';
  }
  function stays(el, form) {
    const link = el.closest('a[href],area[href]'), base = document.querySelector('base[target]');
    if (base && !/^_(self|parent|top)$/i.test(base.target)) base.target = '_self';
    stay(link);
    stay(form);
    if (el.hasAttribute('formtarget')) el.setAttribute('formtarget', '_self');
  }

  const incomplete = form => {
    if (form.noValidate || submitter(form)?.formNoValidate) return '';
    const bad = parts(form).find(e => e.willValidate && !e.validity.valid);
    return bad ? `The form was not sent: ${quote(name(bad))} is not filled in as it has to be.` : '';
  };

  function key(el, type, k, code) {
    return el.dispatchEvent(new KeyboardEvent(type, { key: k, code: k === 'Enter' ? 'Enter' : '', keyCode: code, which: code, bubbles: true, cancelable: true, composed: true }));
  }
  const tell = el => {
    el.dispatchEvent(new InputEvent('input', { bubbles: true, composed: true }));
    el.dispatchEvent(new Event('change', { bubbles: true }));
  };

  // act does the step if everything is still as it was looked at. Nothing of the page runs in between. yes: the person allowed it.
  function act(n, step, mark, yes) {
    const now = look(n, step);
    if (!now || now.error) return now || { changed: true };
    if (now.mark !== mark) return { changed: true };
    const el = find(n);
    const own = el.closest(boxes);
    last = { what: now.what, box: own, yes, prior: !own || !last ? '' : own === last.box ? last.prior : last.what };
    el.scrollIntoView({ block: 'center', behavior: 'instant' });
    if (step.do === 'choose') {
      option(el, step.text).selected = true;
      tell(el);
      return {};
    }
    if (step.do === 'click') {
      const form = sends(el.closest('button,input') || el);
      if (form && incomplete(form)) return { error: incomplete(form) };
      stays(el, form);
      const box = el.getBoundingClientRect(), where = { bubbles: true, cancelable: true, composed: true, view: null, button: 0, clientX: box.x + box.width / 2, clientY: box.y + box.height / 2 };
      const mouse = { ...where, pointerId: 1, pointerType: 'mouse', isPrimary: true };
      el.dispatchEvent(new PointerEvent('pointerover', mouse));
      el.dispatchEvent(new MouseEvent('mouseover', where));
      el.dispatchEvent(new PointerEvent('pointerdown', { ...mouse, buttons: 1 }));
      if (el.dispatchEvent(new MouseEvent('mousedown', { ...where, buttons: 1, detail: 1 }))) el.focus({ preventScroll: true });
      el.dispatchEvent(new PointerEvent('pointerup', mouse));
      el.dispatchEvent(new MouseEvent('mouseup', { ...where, detail: 1 }));
      if (el.isConnected) typeof el.click === 'function' ? el.click() : el.dispatchEvent(new MouseEvent('click', { ...where, detail: 1 }));
      return {};
    }
    el.focus({ preventScroll: true });
    key(el, 'keydown', 'Unidentified', 229);
    if (el.matches('input,textarea')) {
      el.select?.();
      if (!step.text || !document.execCommand('insertText', false, step.text) || el.value !== step.text) {
        el.value = step.text; // from here this goes past what frameworks put in its way
        tell(el);
      } else el.dispatchEvent(new Event('change', { bubbles: true }));
      if (step.text && !el.value) return { error: `The field did not take that. It is of the kind ${el.type}.` };
    } else {
      getSelection().selectAllChildren(el);
      getSelection().collapseToEnd();
      if (step.text && !document.execCommand('insertText', false, step.text)) return { error: 'The field did not take that.' };
    }
    key(el, 'keyup', 'Unidentified', 229);
    if (!step.enter) return {};
    const form = el.matches('input') ? el.form : null;
    if (form && incomplete(form)) return { error: incomplete(form) };
    stays(el, form);
    if (key(el, 'keydown', 'Enter', 13) && key(el, 'keypress', 'Enter', 13)) {
      const by = form && submitter(form);
      if (by) {
        stays(by, form);
        by.click();
      } else if (form) form.requestSubmit();
      else if (el.matches('textarea')) document.execCommand('insertText', false, '\n');
      else if (rich(el)) document.execCommand('insertParagraph');
    }
    key(el, 'keyup', 'Enter', 13);
    return {};
  }

  function scroll(up) {
    const can = e => e.scrollHeight > e.clientHeight + 10;
    let el = document.scrollingElement || document.documentElement;
    if (!can(el)) {
      el = [...document.querySelectorAll('*')].filter(e => can(e) && /auto|scroll/.test(getComputedStyle(e).overflowY))
        .sort((a, b) => b.clientHeight * b.clientWidth - a.clientHeight * a.clientWidth)[0] || el;
    }
    el.scrollBy({ top: (up ? -0.8 : 0.8) * el.clientHeight, behavior: 'instant' });
    if (document.hidden) (el === document.scrollingElement ? document : el).dispatchEvent(new Event('scroll', { bubbles: true })); // Chrome tells a page nothing while its tab is behind
    const all = el.scrollHeight - el.clientHeight;
    return all <= 10 ? 'All of the page is in view.' : `At ${Math.round(100 * el.scrollTop / all)}% of the page.`;
  }

  // The bar that says that this tab is in use. The page cannot see into it, and can only take it away: then it comes back.
  const css = (el, s) => { el.style.cssText = s; return el; };
  function mark(title, on) {
    if (self !== top) return;
    if (bar) return show();
    bar = css(document.createElement('div'), 'all:initial!important');
    const root = bar.attachShadow({ mode: 'closed' });
    const edge = css(document.createElement('div'), 'position:fixed;inset:0;border:3px solid #2f7bff;pointer-events:none;box-sizing:border-box');
    const box = css(document.createElement('div'), 'position:fixed;bottom:16px;left:50%;transform:translateX(-50%);max-width:90vw;display:flex;gap:12px;align-items:center;padding:8px 8px 8px 16px;border-radius:12px;background:#10192b;color:#fff;font:14px system-ui,sans-serif;box-shadow:0 4px 20px #0006;pointer-events:auto');
    const text = css(document.createElement('span'), 'overflow:hidden;text-overflow:ellipsis;white-space:nowrap');
    text.textContent = `Swarm uses this tab: ${title} (${on})`;
    const end = css(document.createElement('button'), 'all:unset;cursor:pointer;background:#fff;color:#10192b;border-radius:8px;padding:6px 14px;font-weight:600');
    end.textContent = 'End';
    end.addEventListener('click', e => { if (e.isTrusted) chrome.runtime.sendMessage({ end: true }); });
    box.append(text, end);
    root.append(edge, box);
    show();
    watcher.observe(document.documentElement, { childList: true });
  }
  let times = 0;
  function show() {
    if (!bar) return;
    if (!bar.isConnected) document.documentElement?.append(bar);
    css(bar, 'all:initial!important;position:fixed!important;inset:0!important;width:auto!important;height:auto!important;border:0!important;background:none!important;pointer-events:none!important;z-index:2147483647!important');
    try {
      bar.popover = 'manual'; // above all that the page has
      if (!bar.matches(':popover-open')) bar.showPopover();
    } catch { /* it is still on top of nearly everything */ }
  }
  const watcher = new MutationObserver(() => { if (bar && !bar.isConnected && times++ < 200) show(); });
  function unmark() {
    watcher.disconnect();
    bar?.remove();
    bar = null;
  }

  globalThis.swarmPage = { read, look, act, scroll, mark, unmark };
})();
