// Runs beside each page, in a world of its own: the page can neither see nor change it. It tells the app what the picture of
// a page does not show: which cursor belongs there, and the list of a <select>, which Chrome would open in a window of its own.
(() => {
    const tell = what => swarmTold(JSON.stringify(what));
    let cursor = '', list = null;

    if (window === window.top) tell({ begins: true });

    const at = e => e.composedPath()[0];
    const near = (e, what) => at(e)?.closest?.(what);

    addEventListener('mousemove', e => {
        const on = at(e);
        if (!(on instanceof Element)) return;
        let now = getComputedStyle(on).cursor;
        if (now === 'auto') now = [...on.childNodes].some(n => n.nodeType === 3 && n.data.trim()) ? 'text' : 'default';
        if (now !== cursor) tell({ cursor: cursor = now });
    }, true);

    const opens = (e, s) => {
        if (!s || s.disabled || s.multiple || s.size > 1 || getComputedStyle(s).appearance === 'base-select') return;
        e.preventDefault();
        s.focus();
        list = s;
        let { left, bottom, width } = s.getBoundingClientRect();
        for (let w = window; w !== w.top; w = w.parent) {
            const frame = w.frameElement?.getBoundingClientRect();
            if (!frame) break;
            left += frame.left;
            bottom += frame.top;
        }
        const options = [...s.options].slice(0, 2000).map(o => ({
            text: o.label.slice(0, 300),
            off: o.disabled || !!o.closest('optgroup')?.disabled,
            group: o.closest('optgroup')?.label ?? '',
            hidden: o.hidden,
        }));
        tell({ list: options, chosen: s.selectedIndex, left, bottom, width });
    };
    addEventListener('mousedown', e => e.button === 0 && opens(e, near(e, 'select')), true);
    addEventListener('keydown', e => {
        if (e.key === ' ' || e.altKey && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) opens(e, near(e, 'select'));
    }, true);
    // The calendar and the colors would open where nobody sees them. The keys still work there.
    addEventListener('click', e => near(e, 'input:is([type=date], [type=time], [type=datetime-local], [type=month], [type=week], [type=color])') && e.preventDefault(), true);

    globalThis.choose = i => {
        if (!list?.isConnected || list.selectedIndex === i) return;
        list.selectedIndex = i;
        list.dispatchEvent(new Event('input', { bubbles: true, composed: true }));
        list.dispatchEvent(new Event('change', { bubbles: true }));
    };
    // What the page or the person copied goes to the app once, and is gone here.
    globalThis.copied = async () => {
        const text = await navigator.clipboard.readText();
        if (text) await navigator.clipboard.writeText('');
        return text;
    };
})();
