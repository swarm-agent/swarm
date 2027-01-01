// What the plugin does inside a page: reading, looking at one thing, and using it. It runs apart from the scripts of
// the page, which can neither see nor call it, and gives nothing to them. It decides nothing about permission.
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
      const root = chrome.dom.openOrClosedShadowRoot(el);
      const list = root ? root.childNodes : el.matches('slot') && el.assignedNodes().length ? el.assignedNodes() : el.childNodes;
      for (const c of list) walk(c, faint);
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

  // Words for what cannot be undone, costs money or goes to other people. Swarm judges too: this is what holds without it.
  const start = '(?<![\\p{L}])', word = '(?![\\p{L}])';
  const weighty = new RegExp([
    start + '(?:buy|bid|pay|order|book|rent|send|post|share|reply|comment|submit|publish|invite|apply|agree|erase|leave|report|merge|deploy|install|sign(?! ?(?:in|up|on))|cancel (?=\\p{L})|log ?out|sign ?out|check ?out)' + word,
    start + '(?:purchas|place (?:an? |your )?(?:order|bid)|reserv|subscri|unsubscri|upgrad|donat|transfer|withdraw|tweet|confirm|accept|approv|delet|remov|discard|reset|deactivat|close (?:my |your )?account|authori[sz]|allow|revok|block|retweet)',
    start + '(?:kauf|bestell|bezahl|zahlungspflichtig|jetzt zahlen|buchen|reservier|abonnier|senden|absenden|abschick|schicken|spenden|überweis|veröffentlich|teilen|antworten|kommentier|einladen|bewerben|bestätig|akzeptier|zustimm|genehmig|lösch|entfern|verwerf|stornier|kündig|abmeld|unterschreib)',
    start + '(?:achet|commander|commandez|payer|payez|réserv|abonne|envoy|publier|publiez|partag|répond|supprim|effac|annuler (?=\\p{L})|valider|validez|résili|signer|signez)',
    start + '(?:comprar|pagar|pedir|suscrib|enviar|envía|publicar|compartir|responder|elimin|borrar|aceptar|acquist|compra|paga|ordina|prenot|abbon|invia|pubblica|condivid|rispondi|cancella|accett|encomend|assinar|compartilh|exclui|apagar|aceitar)',
    start + '(?:kopen|koop|bestel|betaal|boeken|verstuur|verzend|plaatsen|delen|verwijder|bevestig|accepteer|opzeg|купить|оплат|заказ|отправ|опублик|удал|подтверд|соглас)',
    '购买|支付|付款|下单|发送|提交|发布|删除|确认|同意|購入|注文|支払|送信|投稿|削除|確認|구매|결제|보내기|삭제',
  ].join('|'), 'iu');

  // Some of these words also only tell of something, as in "Reserved names". That counts for nothing but the name of a link
  // that leads to a page, and only if all of the name is clear. Each line has how such a name begins, with the word in (),
  // and what may follow. Forms that also tell somebody to do it are left out, such as "abbonati" and "prenotate" in Italian
  // and "reserviert einen Tisch" in German. So are names with a verb that is not in the list above: "Restore deleted items".
  const count = '(?: ?\\(?\\d+\\)?)?$', free = "[\\p{L}\\p{N} ,'’()-]*$";
  const english = '((?:purchas|reserv|(?:un)?subscrib|upgrad|donat|transferr|(?:re)?tweet|confirm|accept|approv|delet|remov|discard|deactivat|authori[sz]|allow|revok|block)ed|withdrawn)';
  const french = '((?:achet|réserv|envoy|partag|supprim|effac|résili|confirm|accept|retweet)ée?s?)';
  const spanish = '((?:(?:elimin|reserv|confirm|compr|pag|compartilh|encomend)ad|(?:transfer|remov)id|exclu[ií]d)[oa]s?)';
  const german = '((?:reservier|blockier|akzeptier|transferier|abonnier|kommentier|stornier|bestell|bezahl|veröffentlich|bestätig|genehmig|entfern)t';
  const some = '(?:(?:all|my|your|the|not|recently|newly|previously|already|permanently) )*';
  const alles = '(?:(?:alle|meine|nicht|bereits|kürzlich|zuletzt) )*';
  const tous = '(?:(?:tous|toutes|les|mes|vos|non|déjà|récemment) )*', todos = '(?:(?:todos|todas|los|las|os|as|mis|tus|sus|meus|minhas|no|não|ya|já) )*';
  const telling = [
    [some + english, `(?!.*${start}(?:now|and|or|to|click|tap|here|undo|un(?:block|delete|do)|restore|recover|empty|clear|get|edit|change|manage)${word})` + free],
    [some + '\\p{L}*[^\\P{L}s]s ' + english, count], // the thing first, and more than one: "All rights reserved"
    [alles + german + ')', count],
    [alles + german + '(?:e[mnrs]?))', '(?: \\p{Lu}[\\p{Ll}-]+)?' + count, 'case'], // a verb there would be small
    [tous + french, `(?!.*(?:er|ir|re|ez)${word})` + free],
    [tous + '\\p{L}*[^\\P{L}s]s ' + french + '(?<=s)', count],
    [todos + spanish, `(?!.*[aei]r${word})` + free],
    [todos + '\\p{L}*[^\\P{L}s]s ' + spanish + '(?<=s)', count],
    ['((?:elimin|cancell|prenot|acquist|compr|pag|ordin|abbon|invi|pubblic|accett)at[oa])', `(?!.*re${word})` + free],
    ['((?:verwijder|bevestig|bestel|betaal)d)', count],
    ['((?:verwijder|bevestig|bestel|betaal)de)', `(?!.*n${word})` + free], // each verb ends so, and many a thing
    ['((?:удал[её]н|отправлен|заказан|опубликован|согласован)(?:[аоы]|н(?:ый|ая|ое|ые|ых))?)', `(?!.*(?:т[ьие]|чь|ться|тесь)${word})` + free],
    ['(已(?:购买|支付|付款|下单|发送|提交|发布|删除|确认|同意))', '(?:的?(?:邮件|项目|文件|消息|内容|照片|帖子|用户|评论))?' + count, 'joined'],
    ['((?:購入|注文|支払い?|送信|投稿|削除|確認)済み?)', '(?:の?(?:アイテム|メール|ファイル|メッセージ|ユーザー|項目|商品|写真))?' + count, 'joined'],
    ['((?:구매|결제|삭제)(?:됨|된(?= )))', '(?: (?:항목|메일|파일|메시지|사진|상품|내역))?' + count, 'joined'],
  ].map(([begin, then, how]) => [new RegExp('^' + begin + (how === 'joined' ? '' : word), 'iu'), new RegExp('^' + then, how === 'case' ? 'u' : 'iu')]);

  const tells = s => telling.some(([begin, then]) => {
    const m = begin.exec(s), rest = m && s.slice(m[0].length);
    return m && then.test(rest) && !weighty.test(m[0].slice(0, -m[1].length) + rest);
  });

  // leading says whether a click on el only follows this link to another page, as far as the page shows it.
  const doing = new RegExp(start + '(?:purchase|reserve|subscribe|unsubscribe|upgrade|donate|transfer|withdraw|confirm|accept|approve|delete|remove|discard|reset|deactivate|authori[sz]e|allow|revoke|block|unblock|undo|restore|toggle|action|log ?out|sign ?out)' + word, 'iu');
  const acting = /^(on(click|(mouse|pointer|touch)\w+|key\w+|focus)|data-.*(method|confirm|action|remote|toggle|ajax)|hx-(get|post|put|patch|delete)|aria-(haspopup|expanded|pressed|checked|controls))$/;
  function leading(el, link) {
    if (!/^https?:$/.test(link.protocol) || link.href.split('#')[0] === location.href.split('#')[0] || link.hasAttribute('download')) return false;
    if (doing.test((link.pathname + link.search).replace(/%\w\w/g, ' ')) || link.closest('[onclick]')) return false;
    for (let e = el; ; e = e.parentElement) {
      if (!['', 'link', 'img', 'none', 'presentation'].includes(role(e)) || e.getAttributeNames().some(a => acting.test(a))) return false;
      if (e === link) return true;
    }
  }

  const parts = form => [...form.elements].filter(e => e.matches('input:not([type=hidden]),textarea,select') && !presses(e));
  const formName = form => form ? name(form) && form.getAttribute('aria-label') || clean(form.querySelector('legend,h1,h2,h3')?.innerText) || '' : '';
  const searches = el => el.type === 'search' || role(el) === 'searchbox' || !!el.closest('[role=search],search') || /search|suche|buscar|recherche|cerca|zoek|^q$|query/i.test(`${el.name} ${el.id} ${name(el)}`);

  // sending says why sending a form needs an OK, or nothing for a plain search.
  function sending(form) {
    const list = parts(form);
    if (list.some(e => secret(e) && e.value)) return ['It sends a form with a password, card or code in it.'];
    const words = list.filter(e => e.matches('input:not([type=checkbox]):not([type=radio]),textarea'));
    if (words.length <= 1 && words.every(searches) && !list.some(e => e.type === 'file')) return [];
    if (form.method === 'post' || list.some(e => e.matches('textarea,[type=email],[type=tel],[type=file]')) || words.length > 1) return ['It sends a form.'];
    return [];
  }
  const submitter = form => [...form.elements].find(e => sends(e) === form && !e.disabled);
  const sends = el => el.matches('button,input[type=submit],input[type=image]') && (el.type === 'submit' || el.type === 'image') ? el.form : null;

  function find(n) {
    const el = things.get(n)?.deref();
    return el?.isConnected ? el : null;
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
    const inForm = form && formName(form) ? ` in the form ${quote(formName(form))}` : '';
    let what, goes = null;
    if (step.do === 'click') {
      const names = [name(at), at === el ? '' : title, at.getAttribute('aria-label'), at.getAttribute('title')], label = clean(names.join(' '), 400);
      what = `click the ${k} ${quote(title)}${inForm}`;
      if (!clean(label)) needs.push('It has no name, so nobody can say what it does.');
      const link = at.closest('a[href],area[href]');
      const told = at === link && leading(el, link), said = told ? names.map(s => tells(clean(s, 400)) ? 'told' : s).join(' ') : label;
      if (weighty.test(clean(said, 400)) && !(link && label.split(' ').length > 8)) needs.push('Its name says that it may be final, cost money or reach other people.');
      if (link) {
        leads.push(link.href);
        if (link.hasAttribute('download')) needs.push('It downloads a file.');
      }
      goes = sends(at);
      if (!goes && form && field(el) === false && at.type !== 'reset' && parts(form).some(e => secret(e) && e.value)) needs.push('It belongs to a form with a password, card or code in it.');
    } else if (step.do === 'type') {
      if (!field(el) && !['textbox', 'searchbox', 'combobox'].includes(role(el)) || el.matches('select,[type=checkbox],[type=radio]') || presses(el)) return { error: 'Nothing can be typed there.' };
      if (secret(el)) return { error: 'Only the person fills in passwords, cards and codes. Ask them to do it in this tab.' };
      if (el.readOnly || el.getAttribute('aria-readonly') === 'true') return { error: 'It cannot be changed.' };
      const full = !rich(el) && el.value;
      what = `type ${step.text.length} characters into the field ${quote(title)}${full ? ', in place of what is there' : ''}${inForm}`;
      if (step.enter) {
        what += ', and press Enter';
        if (el.matches('input') && form) goes = form;
        else if (!searches(el)) needs.push('Enter may send it.');
      }
    } else {
      if (!el.matches('select')) return { error: 'This is no list to choose from. Click it, read the page, and click the choice.' };
      if (secret(el)) return { error: 'Only the person fills in passwords, cards and codes. Ask them to do it in this tab.' };
      if (!option(el, step.text)) return { error: 'The list has no such choice.' };
      what = `choose ${quote(option(el, step.text).label)} in the list ${quote(title)}${inForm}`;
      if (weighty.test(option(el, step.text).label)) needs.push('Its name says that it may be final, cost money or reach other people.');
    }
    if (goes) {
      const by = sends(at) ? at : submitter(goes);
      needs.push(...sending(goes));
      if (step.do === 'type' && by && weighty.test(name(by))) needs.push(`Enter does the same as ${quote(name(by))}.`);
      leads.push(by?.hasAttribute('formaction') ? by.formAction : goes.hasAttribute('action') ? new URL(goes.getAttribute('action'), document.baseURI).href : location.href);
    }
    const fields = (goes || needs.length && form ? parts(goes || form) : []).slice(0, 40).map(e => ({ name: clean(name(e)), value: checked(e) === null ? value(e, 2000) : checked(e) ? 'on' : 'off' }));
    const mark = JSON.stringify([location.origin + location.pathname, el.localName, el.type, what, needs, leads, field(el) ? value(el, 1e5) : title, form ? parts(form).map(e => [e.name, value(e, 1e5), checked(e)]) : 0]);
    return { what, needs: [...new Set(needs)], leads, sends: !!goes, fields, mark };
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

  // act does the step if everything is still as it was looked at. Nothing of the page runs in between.
  function act(n, step, mark) {
    const now = look(n, step);
    if (!now || now.error) return now || { changed: true };
    if (now.mark !== mark) return { changed: true };
    const el = find(n);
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
