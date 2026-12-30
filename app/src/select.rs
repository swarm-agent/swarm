//! Text that can be selected with the mouse and copied. `Words` is a piece of text that wraps
//! at the width it really gets. Inside a thread each piece says where it is, and `Select` does
//! the rest: what is chosen, across all pieces, the small "Copy" under the mouse, and the menu at it.

mod menu;

use std::cell::{Cell, RefCell};
use std::ops::Range;
use std::rc::Rc;

use gpui::prelude::*;
use gpui::{
    AnyElement, AnyTooltip, App, AvailableSpace, Bounds, ClipboardItem, CursorStyle, Element, ElementId, FocusHandle, GlobalElementId, HighlightStyle, Hitbox, HitboxBehavior, InspectorElementId, LayoutId, MouseButton, MouseDownEvent, MouseMoveEvent, MouseUpEvent,
    Pixels, Point, ScrollHandle, ScrollWheelEvent, SharedString, Size, Style, TextRun, Window, WrappedLine, canvas, div, fill, point, px, size,
};
use unicode_segmentation::UnicodeSegmentation;

use self::menu::Menu;
pub use self::menu::{float, offer_line};
use crate::bidi::{Mixed, begins_right, code_in, is_mixed};
use crate::home::Tip;
use crate::kit::Theme;
use crate::leads::To;
use crate::reading::Part;

/// Text as it is laid out: one line for each line break in it, each wrapped into rows.
pub struct Laid {
    lines: Vec<Line>,
    pub line_height: Pixels,
    /// How wide its place is. A line that begins at the right begins there.
    pub wide: Pixels,
}

enum Line {
    Plain(WrappedLine),
    /// With letters in it that are read from the right.
    Mixed(Mixed),
}

impl Line {
    fn len(&self) -> usize {
        match self {
            Line::Plain(l) => l.len(),
            Line::Mixed(l) => l.len(),
        }
    }

    fn size(&self, line_height: Pixels) -> Size<Pixels> {
        match self {
            Line::Plain(l) => l.size(line_height),
            Line::Mixed(l) => size(l.width(), line_height * l.rows() as f32),
        }
    }
}

/// A row of a wrapped line: its text, and where it begins and ends in the line before wrapping.
struct Row {
    text: Range<usize>,
    from: Pixels,
    to: Pixels,
}

fn rows(line: &WrappedLine) -> Vec<Row> {
    let mut all = vec![];
    let (mut at, mut from) = (0, px(0.));
    for b in line.wrap_boundaries() {
        let glyph = &line.runs()[b.run_ix].glyphs[b.glyph_ix];
        all.push(Row { text: at..glyph.index, from, to: glyph.position.x });
        (at, from) = (glyph.index, glyph.position.x);
    }
    all.push(Row { text: at..line.len(), from, to: line.unwrapped_layout.width });
    all
}

impl Laid {
    /// `code` is what stays from left to right within a line, and with `straight` all of it begins at the left.
    pub fn new(text: &SharedString, font_size: Pixels, runs: &[TextRun], wrap: Option<Pixels>, line_height: Pixels, code: &[Range<usize>], straight: bool, window: &Window) -> Laid {
        let shape = |text: SharedString, runs: &[TextRun]| window.text_system().shape_text(text, font_size, runs, wrap, None).map(|l| l.into_vec()).unwrap_or_default().into_iter().map(Line::Plain);
        let mut laid = Laid { lines: vec![], line_height, wide: wrap.unwrap_or_default() };
        if !is_mixed(text) {
            laid.lines.extend(shape(text.clone(), runs));
            return laid;
        }
        let mut start = 0;
        for line in text.split('\n') {
            let part = start..start + line.len();
            let (mut own, mut at) = (vec![], 0);
            for run in runs {
                let len = (at + run.len).min(part.end).saturating_sub(at.max(part.start));
                if len > 0 {
                    own.push(TextRun { len, ..run.clone() });
                }
                at += run.len;
            }
            if is_mixed(line) {
                let code: Vec<_> = code.iter().filter(|c| c.start >= part.start && c.end <= part.end).map(|c| c.start - start..c.end - start).collect();
                let code = if straight { vec![0..line.len()] } else { code_in(line, &code) };
                laid.lines.push(Line::Mixed(Mixed::new(line, &own, font_size, wrap, &code, !straight && begins_right(line, &code), window)));
            } else {
                laid.lines.extend(shape(line.to_string().into(), &own));
            }
            start = part.end + 1;
        }
        laid
    }

    /// Whether the line with this place in the text begins at the right.
    pub fn begins_right(&self, index: usize) -> bool {
        self.each().find(|(l, start, _)| index <= start + l.len()).is_some_and(|(l, ..)| matches!(l, Line::Mixed(l) if l.begins_right()))
    }

    /// Each line with where its text begins and how far down it is.
    fn each(&self) -> impl Iterator<Item = (&Line, usize, Pixels)> {
        let (mut start, mut top) = (0, px(0.));
        self.lines.iter().map(move |l| {
            let one = (l, start, top);
            start += l.len() + 1;
            top += l.size(self.line_height).height;
            one
        })
    }

    pub fn size(&self) -> Size<Pixels> {
        self.lines.iter().map(|l| l.size(self.line_height)).fold(size(px(0.), px(0.)), |a, b| size(a.width.max(b.width.ceil()), a.height + b.height))
    }

    pub fn paint(&self, at: Point<Pixels>, window: &mut Window, cx: &mut App) {
        for (l, _, top) in self.each() {
            let at = at + point(px(0.), top);
            match l {
                Line::Plain(l) => _ = l.paint(at, self.line_height, gpui::TextAlign::Left, None, window, cx),
                Line::Mixed(l) => l.paint(at, self.line_height, self.wide, window, cx),
            }
        }
    }

    /// Where a letter is, from the top left of the text.
    pub fn position(&self, index: usize) -> Point<Pixels> {
        for (l, start, top) in self.each() {
            if index <= start + l.len() {
                let index = index.saturating_sub(start);
                let p = match l {
                    Line::Plain(l) => l.position_for_index(index, self.line_height).unwrap_or_default(),
                    Line::Mixed(l) => {
                        let (row, x) = l.position(index, self.wide);
                        point(x, self.line_height * row as f32)
                    }
                };
                return point(p.x, top + p.y);
            }
        }
        point(px(0.), px(0.))
    }

    /// The place in the text at a point: the nearest one between two letters, or with
    /// `under` the letter there.
    pub fn index(&self, p: Point<Pixels>, under: bool) -> usize {
        if p.y < px(0.) {
            return 0;
        }
        let Some((l, start, top)) = self.each().find(|(l, _, top)| p.y < *top + l.size(self.line_height).height) else {
            return self.each().last().map_or(0, |(l, start, _)| start + l.len());
        };
        let row = ((p.y - top) / self.line_height) as usize;
        let l = match l {
            Line::Plain(l) => l,
            Line::Mixed(l) => return start + l.index(row, p.x, under, self.wide),
        };
        let rows = rows(l);
        let row = &rows[row.min(rows.len() - 1)];
        let x = p.x.max(px(0.)) + row.from;
        let mut best = (row.text.start, row.from);
        let places = l.runs().iter().flat_map(|r| &r.glyphs).map(|g| (g.index, g.position.x)).filter(|g| row.text.contains(&g.0));
        for (i, at) in places.chain([(row.text.end, row.to)]) {
            if if under { at <= x } else { (at - x).abs() < (best.1 - x).abs() } {
                best = (i, at);
            }
        }
        start + best.0
    }

    /// What to paint behind a part of the text. A line break that is in it shows too.
    pub fn marks(&self, part: &Range<usize>) -> Vec<Bounds<Pixels>> {
        let mut all = vec![];
        for (l, start, top) in self.each().filter(|(l, start, _)| part.start <= start + l.len() && part.end > *start) {
            let l = match l {
                Line::Plain(l) => l,
                Line::Mixed(l) => {
                    let there = l.marks(&(part.start.saturating_sub(start)..part.end - start), self.wide);
                    all.extend(there.into_iter().map(|(row, a, b)| Bounds::new(point(a, top + self.line_height * row as f32), size(b - a, self.line_height))));
                    continue;
                }
            };
            let rows = rows(l);
            for (i, r) in rows.iter().enumerate() {
                let (a, b) = (part.start.saturating_sub(start).max(r.text.start), (part.end - start).min(r.text.end));
                let more = if i + 1 == rows.len() && part.end > start + l.len() { px(5.) } else { px(0.) };
                if a < b || a == b && more > px(0.) {
                    let x = |i: usize| if i >= r.text.end { r.to } else { l.unwrapped_layout.x_for_index(i) } - r.from;
                    all.push(Bounds::new(point(x(a), top + self.line_height * i as f32), size(x(b) - x(a) + more, self.line_height)));
                }
            }
        }
        all
    }
}

/// What a click chooses: once the place, twice the word, three times the line.
pub fn around(text: &str, at: usize, clicks: usize) -> Range<usize> {
    match clicks {
        0 | 1 => at..at,
        2 => {
            // At the end of a line it is the word before.
            let at = if text[at..].chars().next().is_none_or(|c| c == '\n') { text[..at].char_indices().next_back().filter(|c| c.1 != '\n').map_or(at, |c| c.0) } else { at };
            text.split_word_bound_indices().map(|(i, w)| i..i + w.len()).find(|r| r.contains(&at)).unwrap_or(at..at)
        }
        _ => text[..at].rfind('\n').map_or(0, |i| i + 1)..text[at..].find('\n').map_or(text.len(), |i| at + i),
    }
}

/// On Linux, what is chosen can be pasted with the middle button.
pub fn offer(text: String, cx: &App) {
    #[cfg(any(target_os = "linux", target_os = "freebsd"))]
    cx.write_to_primary(ClipboardItem::new_string(text));
    #[cfg(not(any(target_os = "linux", target_os = "freebsd")))]
    let _ = (text, cx);
}

#[derive(Clone, Copy, PartialEq)]
pub enum Kind {
    Plain,
    /// A block of code.
    Code,
    /// All of a message of the person, in its bubble.
    Bubble,
}

/// Room between the text and the edge.
pub const BUBBLE: f32 = 16.;

/// A piece of text. Text of GPUI 0.2.2 keeps the rows of the width it was measured with last,
/// which need not be the width it gets, and does not say that it can be narrower than
/// one long line. This one takes the rows that fit into its place, and only when it is in view.
pub struct Words {
    text: SharedString,
    marks: Vec<(Range<usize>, HighlightStyle)>,
    /// What comes before it in copied text, such as the sign of a point.
    lead: SharedString,
    /// An empty line is before it.
    apart: bool,
    /// In how many quotes it is, and that empty line.
    quoted: (usize, usize),
    /// In copied text it is in the line of the piece before it, and this comes after it.
    beside: bool,
    /// In copied text it is the next line, also if a part begins with it.
    close: bool,
    tail: SharedString,
    kind: Kind,
    links: Vec<(Range<usize>, To)>,
    /// What is code in it, and stays from left to right in Hebrew too.
    code: Vec<Range<usize>>,
    theme: Option<Theme>,
}

pub fn words(text: impl Into<SharedString>) -> Words {
    Words { text: text.into(), marks: vec![], lead: "".into(), apart: false, quoted: (0, 0), beside: false, close: false, tail: "".into(), kind: Kind::Plain, links: vec![], code: vec![], theme: None }
}

impl Words {
    pub fn marks(mut self, marks: Vec<(Range<usize>, HighlightStyle)>) -> Self {
        self.marks = marks;
        self
    }

    pub fn after(mut self, apart: bool, lead: &str) -> Self {
        (self.apart, self.lead) = (apart, lead.to_string().into());
        self
    }

    /// In copied text its lines begin with the sign of a quote.
    pub fn quoted(mut self, quoted: (usize, usize)) -> Self {
        self.quoted = quoted;
        self
    }

    pub fn close(mut self) -> Self {
        self.close = true;
        self
    }

    /// A cell of a table.
    pub fn cell(mut self, beside: bool, tail: &str) -> Self {
        (self.beside, self.tail) = (beside, tail.to_string().into());
        self
    }

    /// Where a click leads. The address is shown under the mouse.
    pub fn links(mut self, links: Vec<(Range<usize>, To)>, theme: Theme) -> Self {
        (self.links, self.theme) = (links, Some(theme));
        self
    }

    pub fn code(mut self, code: Vec<Range<usize>>) -> Self {
        self.code = code;
        self
    }

    /// Whether it begins at the right, as Hebrew does.
    pub fn begins_right(&self) -> bool {
        is_mixed(&self.text) && begins_right(&self.text, &code_in(&self.text, &self.code))
    }

    pub fn kind(mut self, kind: Kind) -> Self {
        self.kind = kind;
        self
    }
}

pub struct Shape {
    text: SharedString,
    runs: Vec<TextRun>,
    code: Vec<Range<usize>>,
    /// All of it is code.
    straight: bool,
    size: Pixels,
    line_height: Pixels,
    /// What it needs at a width.
    sizes: RefCell<Vec<(Option<Pixels>, Size<Pixels>)>>,
    /// How wide its longest word is.
    word: Cell<Option<Pixels>>,
}

impl Shape {
    fn at(&self, width: Option<Pixels>, window: &Window) -> Laid {
        Laid::new(&self.text, self.size, &self.runs, width.map(|w| w.max(px(1.))), self.line_height, &self.code, self.straight, window)
    }

    pub fn word(&self, window: &Window) -> Pixels {
        if self.word.get().is_none() {
            let mut most = px(0.);
            for l in self.at(None, window).lines {
                let l = match l {
                    Line::Plain(l) => l,
                    Line::Mixed(l) => {
                        most = most.max(l.word());
                        continue;
                    }
                };
                let mut from = px(0.);
                for g in l.runs().iter().flat_map(|r| &r.glyphs) {
                    if l.text[g.index..].starts_with(' ') {
                        most = most.max(g.position.x - from);
                        from = g.position.x;
                    }
                }
                most = most.max(l.unwrapped_layout.width - from);
            }
            self.word.set(Some(most.ceil()));
        }
        self.word.get().unwrap_or_default()
    }

    pub fn size(&self, width: Option<Pixels>, window: &Window) -> Size<Pixels> {
        if let Some((_, size)) = self.sizes.borrow().iter().find(|s| s.0 == width) {
            return *size;
        }
        let size = self.at(width, window).size();
        self.sizes.borrow_mut().push((width, size));
        size
    }

    /// The same text needs the same room as in the last frame.
    fn like(&self, old: &Shape) {
        let same = (&self.text, &self.runs, self.size, self.line_height) == (&old.text, &old.runs, old.size, old.line_height);
        if same {
            self.word.set(old.word.get());
        }
        if same && old.sizes.borrow().len() < 8 {
            *self.sizes.borrow_mut() = old.sizes.borrow().clone();
        }
    }
}

pub struct Placed {
    /// Its number in the thread it is in.
    of: Option<(Select, usize)>,
    /// None out of view.
    seen: Option<(Rc<Laid>, Hitbox)>,
    /// The number of the link under the mouse.
    link: Option<usize>,
}

thread_local! {
    /// The link on which the button went down, and where.
    static DOWN: RefCell<Option<(To, Point<Pixels>)>> = const { RefCell::new(None) };
}

impl Words {
    pub fn shape(&mut self, window: &Window) -> Rc<Shape> {
        let style = window.text_style();
        let size_ = style.font_size.to_pixels(window.rem_size());
        let mut runs = vec![];
        let mut at = 0;
        for (r, mark) in self.marks.drain(..) {
            if at < r.start {
                runs.push(style.to_run(r.start - at));
            }
            at = r.end;
            runs.push(style.clone().highlight(mark).to_run(r.len()));
        }
        if at < self.text.len() {
            runs.push(style.to_run(self.text.len() - at));
        }
        let shape = Rc::new(Shape { text: self.text.clone(), runs, code: std::mem::take(&mut self.code), straight: self.kind == Kind::Code, size: size_, line_height: window.line_height(), sizes: RefCell::default(), word: Cell::default() });
        if let Some(s) = here() {
            s.measure(&shape);
        }
        shape
    }

    /// `own` is false for what is shown once more, and cannot be selected there.
    pub fn place(&self, bounds: Bounds<Pixels>, shape: &Rc<Shape>, own: bool, window: &mut Window, cx: &mut App) -> Placed {
        // Without a height it is not shown, only copied.
        let seen = (bounds.size.height > px(0.) && window.content_mask().bounds.intersects(&bounds)).then(|| {
            let fits = |s: Size<Pixels>| (s.height - bounds.size.height).abs() < px(1.) && s.width <= bounds.size.width + px(1.);
            let width = shape.sizes.borrow().iter().find(|s| fits(s.1)).map_or(Some(bounds.size.width), |s| s.0);
            let mut laid = shape.at(width, window);
            laid.wide = bounds.size.width;
            (Rc::new(laid), window.insert_hitbox(bounds, HitboxBehavior::Normal))
        });
        let of = here().filter(|_| own).map(|s| {
            let laid = seen.as_ref().map(|s| s.0.clone());
            let n = s.add(Piece { at: (Part::Passing, 0), text: self.text.clone(), lead: self.lead.clone(), apart: self.apart, quoted: self.quoted, beside: self.beside, close: self.close, tail: self.tail.clone(), kind: self.kind, links: self.links.clone(), laid, bounds });
            (s, n)
        });
        let mouse = window.mouse_position();
        let free = window.content_mask().bounds.contains(&mouse) && !of.as_ref().is_some_and(|(s, _)| s.is_busy(mouse));
        let found = seen.as_ref().filter(|_| free).and_then(|(laid, _)| under(&self.links, laid, mouse - bounds.origin));
        if let Some(((n, b), t)) = found.zip(self.theme) {
            let address = self.links[n].1.about();
            window.set_tooltip(AnyTooltip { view: cx.new(|_| Tip(t, vec![address])).into(), mouse_position: bounds.origin + b.bottom_left(), check_visible_and_update: Rc::new(|_, _, _| true) });
        }
        Placed { of, seen, link: found.map(|f| f.0) }
    }

    pub fn draw(&self, bounds: Bounds<Pixels>, placed: &Placed, window: &mut Window, cx: &mut App) {
        let Some((laid, hitbox)) = &placed.seen else { return };
        if placed.link.is_some_and(|n| self.links[n].1.opens()) {
            window.set_cursor_style(CursorStyle::PointingHand, hitbox);
        } else if placed.of.is_some() {
            window.set_cursor_style(CursorStyle::IBeam, hitbox);
        }
        if let Some((select, n)) = &placed.of
            && let Some((part, color)) = select.chosen(*n)
        {
            for m in laid.marks(&part) {
                window.paint_quad(fill(Bounds::new(bounds.origin + m.origin, m.size), color));
            }
        }
        laid.paint(bounds.origin, window, cx);
        if !self.links.is_empty() {
            self.listen(bounds.origin, laid.clone(), hitbox.clone(), placed, window);
        }
    }

    fn listen(&self, origin: Point<Pixels>, laid: Rc<Laid>, hitbox: Hitbox, placed: &Placed, window: &mut Window) {
        let (links, select) = (self.links.clone(), placed.of.as_ref().map(|o| o.0.clone()));
        let find = move |at: Point<Pixels>, window: &Window| {
            let free = hitbox.is_hovered(window) && !select.as_ref().is_some_and(|s| s.is_busy(at));
            under(&links, &laid, at - origin).filter(|_| free).map(|(n, _)| (n, links[n].1.clone()))
        };
        clicks(find, placed.link, window);
    }
}

/// Opens what `find` says is at the mouse, by its number. `shown` is the one that this frame shows there.
fn clicks(find: impl Fn(Point<Pixels>, &Window) -> Option<(usize, To)> + 'static, shown: Option<usize>, window: &mut Window) {
    let find = Rc::new(find);
    let at = find.clone();
    window.on_mouse_event(move |e: &MouseMoveEvent, phase, window, _| {
        if phase.bubble() && at(e.position, window).map(|l| l.0) != shown {
            window.refresh();
        }
    });
    let at = find.clone();
    // Before the thread hears of it, which then begins to select.
    window.on_mouse_event(move |e: &MouseDownEvent, phase, window, _| {
        if phase.capture() && let Some((_, to)) = at(e.position, window) {
            let one = e.button == MouseButton::Left && e.click_count == 1 && !e.modifiers.shift;
            DOWN.set(one.then_some((to, e.position)));
        }
    });
    window.on_mouse_event(move |e: &MouseUpEvent, phase, window, cx| {
        if !phase.capture() || e.button != MouseButton::Left {
            return;
        }
        let Some((_, to)) = pressed(e.position).and_then(|down| find(e.position, window).filter(|l| l.1 == down)) else { return };
        DOWN.set(None);
        to.open(window, cx);
    });
}

/// Lies over something, as its last child, that leads somewhere as a whole. Text in it can still be selected.
pub fn leads(t: Theme, to: To) -> impl IntoElement {
    let about = to.clone();
    let place = move |bounds: Bounds<Pixels>, window: &mut Window, cx: &mut App| {
        let select = here();
        if let Some(s) = &select {
            s.0.borrow_mut().areas.push((bounds, about.clone()));
        }
        let (hitbox, mouse) = (window.insert_hitbox(bounds, HitboxBehavior::Normal), window.mouse_position());
        let over = hitbox.bounds.contains(&mouse) && window.content_mask().bounds.contains(&mouse) && !select.as_ref().is_some_and(|s| s.is_busy(mouse));
        if over {
            window.set_tooltip(AnyTooltip { view: cx.new(|_| Tip(t, vec![about.about()])).into(), mouse_position: mouse, check_visible_and_update: Rc::new(|_, _, _| true) });
        }
        (hitbox, select, over)
    };
    let draw = move |_: Bounds<Pixels>, (hitbox, select, over): (Hitbox, Option<Select>, bool), window: &mut Window, _: &mut App| {
        if over && to.opens() {
            window.set_cursor_style(CursorStyle::PointingHand, &hitbox);
        }
        let find = move |at: Point<Pixels>, window: &Window| {
            let free = hitbox.is_hovered(window) && !select.as_ref().is_some_and(|s| s.is_busy(at));
            free.then(|| (0, to.clone()))
        };
        clicks(find, over.then_some(0), window);
    };
    canvas(place, draw).absolute().top_0().left_0().size_full()
}

/// The link on which the button went down, if the mouse did not go away from there: whoever pulls
/// selects.
fn pressed(at: Point<Pixels>) -> Option<To> {
    DOWN.with_borrow(|d| d.as_ref().filter(|(_, from)| (at.x - from.x).abs() + (at.y - from.y).abs() <= px(3.)).map(|d| d.0.clone()))
}

/// The number of the link at a point, and its row there.
fn under(links: &[(Range<usize>, To)], laid: &Laid, at: Point<Pixels>) -> Option<(usize, Bounds<Pixels>)> {
    links.iter().enumerate().find_map(|(n, (r, _))| Some((n, laid.marks(r).into_iter().find(|b| b.contains(&at))?)))
}

impl IntoElement for Words {
    type Element = Self;

    fn into_element(self) -> Self {
        self
    }
}

impl Element for Words {
    type RequestLayoutState = Rc<Shape>;
    type PrepaintState = Placed;

    fn id(&self) -> Option<ElementId> {
        None
    }

    fn source_location(&self) -> Option<&'static std::panic::Location<'static>> {
        None
    }

    fn request_layout(&mut self, _: Option<&GlobalElementId>, _: Option<&InspectorElementId>, window: &mut Window, _: &mut App) -> (LayoutId, Rc<Shape>) {
        let shape = self.shape(window);
        let own = shape.clone();
        let id = window.request_measured_layout(Style::default(), move |known, available, window, _| match (known.width, available.width) {
            (Some(w), _) | (None, AvailableSpace::Definite(w)) => shape.size(Some(w), window),
            (None, AvailableSpace::MaxContent) => shape.size(None, window),
            // It can break anywhere if it has to.
            (None, AvailableSpace::MinContent) => size(px(0.), shape.line_height),
        });
        (id, own)
    }

    fn prepaint(&mut self, _: Option<&GlobalElementId>, _: Option<&InspectorElementId>, bounds: Bounds<Pixels>, shape: &mut Rc<Shape>, window: &mut Window, cx: &mut App) -> Placed {
        self.place(bounds, shape, true, window, cx)
    }

    fn paint(&mut self, _: Option<&GlobalElementId>, _: Option<&InspectorElementId>, bounds: Bounds<Pixels>, _: &mut Rc<Shape>, placed: &mut Placed, window: &mut Window, cx: &mut App) {
        self.draw(bounds, placed, window, cx);
    }
}

thread_local! {
    /// The thread whose parts are placed right now. Text elsewhere is only shown.
    static HERE: RefCell<Option<Select>> = const { RefCell::new(None) };
}

fn here() -> Option<Select> {
    HERE.with_borrow(|s| s.clone())
}

/// Names a piece in the next frame: its part, and which one in it.
type Spot = (Part, usize);

struct Piece {
    at: Spot,
    text: SharedString,
    lead: SharedString,
    apart: bool,
    quoted: (usize, usize),
    kind: Kind,
    links: Vec<(Range<usize>, To)>,
    /// None out of view.
    laid: Option<Rc<Laid>>,
    bounds: Bounds<Pixels>,
    beside: bool,
    close: bool,
    tail: SharedString,
}

/// From where to where: where the button went down, and where the mouse is now.
#[derive(Clone)]
struct Chosen {
    from: (Spot, Range<usize>),
    to: (Spot, Range<usize>),
}

struct Drag {
    clicks: usize,
    down: Point<Pixels>,
    moved: bool,
    /// It went down on what is marked, here. That stays until the mouse pulls, which marks anew.
    keeps: Option<(Spot, Range<usize>)>,
    /// Then a click opens the menu, but not the click that closed it.
    asks: bool,
}

/// Whoever is over this block has its own buttons there, and gets none for the message.
pub fn is_block(bounds: Bounds<Pixels>) {
    if let Some(s) = here() {
        s.0.borrow_mut().blocks.push(bounds);
    }
}

#[derive(Default)]
struct State {
    who: String,
    theme: Option<Theme>,
    /// Of the last frame and of this one, from the top down.
    old: Vec<Rc<Shape>>,
    shapes: Vec<Rc<Shape>>,
    /// Of the last frame, from the top down.
    pieces: Vec<Piece>,
    parts: Vec<(Part, Bounds<Pixels>)>,
    chosen: Option<Chosen>,
    /// The same as numbers in `pieces`, for this frame.
    shown: Option<((usize, usize), (usize, usize))>,
    drag: Option<Drag>,
    blocks: Vec<Bounds<Pixels>>,
    /// What leads somewhere as a whole.
    areas: Vec<(Bounds<Pixels>, To)>,
    /// The message under the mouse, which can be copied with one click.
    over: Option<Part>,
    copied: bool,
    /// What was written in the message under the mouse, as it came.
    written: Option<(Part, String)>,
    button: Option<Bounds<Pixels>>,
    menu: Option<Menu>,
    /// The button that is down now closed it.
    closed: bool,
}

#[derive(Clone, Default)]
pub struct Select(Rc<RefCell<State>>);

impl State {
    /// The piece at a point and the place in it. Between two pieces it is the nearer one.
    fn hit(&self, p: Point<Pixels>, clicks: usize) -> Option<(Spot, Range<usize>)> {
        let first = self.pieces.partition_point(|x| x.bounds.bottom() <= p.y);
        let near = match first {
            0 => 0,
            n if n == self.pieces.len() || p.y - self.pieces[n - 1].bounds.bottom() < self.pieces[n].bounds.top() - p.y => n - 1,
            n => n,
        };
        let last = near + 1 == self.pieces.len();
        // Of the cells in a row it is the one at this place.
        let side = |i: &usize| self.pieces.get(*i).is_some_and(|x| x.beside && x.bounds.top() == self.pieces[near].bounds.top());
        let from = (1..=near).rev().take_while(side).last().map_or(near, |i| i - 1);
        let near = if last && p.y >= self.pieces[near].bounds.bottom() { near } else { (from + 1..self.pieces.len()).take_while(side).take_while(|i| self.pieces[*i].bounds.left() <= p.x).last().unwrap_or(from) };
        let x = self.pieces.get(near)?;
        let b = x.bounds;
        let i = match () {
            _ if near == 0 && p.y < b.top() => 0,
            _ if last && p.y >= b.bottom() => x.text.len(),
            _ => match &x.laid {
                Some(laid) => laid.index(point(p.x - b.left(), inside(p.y - b.top(), px(0.), b.size.height)), clicks > 1),
                None if p.y < b.top() => 0,
                None => x.text.len(),
            },
        };
        Some((x.at, around(&x.text, i, clicks)))
    }

    /// What is chosen now reaches to the mouse, once it has moved.
    fn reach(&mut self, mouse: Point<Pixels>) {
        let to = self.drag.as_ref().filter(|d| d.moved).and_then(|d| self.hit(mouse, d.clicks));
        if let Some((c, to)) = self.chosen.as_mut().zip(to) {
            c.to = to;
        }
        self.settle();
    }

    /// Finds the pieces again that were chosen. If one is gone, nothing is chosen any more.
    fn settle(&mut self) {
        self.shown = None;
        let Some(c) = &self.chosen else { return };
        let find = |(spot, r): &(Spot, Range<usize>)| {
            let i = self.pieces.iter().position(|p| p.at == *spot)?;
            let text = &self.pieces[i].text;
            let whole = |at: usize| (0..=at.min(text.len())).rev().find(|a| text.is_char_boundary(*a)).unwrap_or(0);
            Some(((i, whole(r.start)), (i, whole(r.end))))
        };
        match find(&c.from).zip(find(&c.to)) {
            Some((a, b)) => self.shown = Some((a.0.min(b.0), a.1.max(b.1))).filter(|(from, to)| from != to),
            None => self.chosen = None,
        }
    }

    /// Pieces as a person writes them: an empty line between paragraphs, code as it was.
    fn text(&self, from: (usize, usize), to: (usize, usize)) -> String {
        let mut all = String::new();
        for i in from.0..=to.0 {
            let p = &self.pieces[i];
            let part = if i == from.0 { from.1 } else { 0 }..if i == to.0 { to.1 } else { p.text.len() };
            let cell = !p.lead.is_empty() && p.text.is_empty();
            if part.is_empty() && from.0 != to.0 && !cell {
                continue;
            }
            let sign = "> ".repeat(if from.0 == to.0 { 0 } else { p.quoted.0 });
            if !all.is_empty() {
                if !p.beside && !p.close && (p.apart || p.at.1 == 0) {
                    all += "\n";
                    all += "> ".repeat(if p.at.1 == 0 { 0 } else { p.quoted.1 }).trim_end();
                }
                all += if p.beside { " " } else { "\n" };
            }
            if part.start == 0 && from.0 != to.0 {
                all += if p.beside { "" } else { &sign };
                all += &p.lead;
            }
            let end = part.end == p.text.len();
            let next = format!("\n{sign}");
            all += &p.text[part].replace('\n', &next);
            if end && i != to.0 || end && from.0 != to.0 && !p.tail.contains('\n') {
                all += &p.tail.replace('\n', &next);
            }
        }
        all
    }

    fn all(&self) -> Option<((usize, usize), (usize, usize))> {
        let last = self.pieces.len().checked_sub(1)?;
        Some(((0, 0), (last, self.pieces[last].text.len())))
    }

    /// The first and last piece of a part.
    fn of(&self, part: Part) -> Option<(usize, usize)> {
        Some((self.pieces.iter().position(|p| p.at.0 == part)?, self.pieces.iter().rposition(|p| p.at.0 == part)?))
    }

    fn over(&self, p: Point<Pixels>) -> Option<Part> {
        if self.button.is_some_and(|b| b.contains(&p)) {
            return self.over;
        }
        if self.blocks.iter().any(|b| b.contains(&p)) {
            return None;
        }
        self.message_at(p)
    }

    /// What the small button copies, and where its text is.
    fn target(&self) -> Option<(String, Bounds<Pixels>)> {
        let part = self.over?;
        let (a, b) = self.of(part)?;
        let (first, last) = (&self.pieces[a], &self.pieces[b]);
        let mut bounds = Bounds::from_corners(first.bounds.origin, last.bounds.bottom_right());
        let whole = self.written.as_ref().filter(|w| w.0 == part).map(|w| w.1.clone());
        if first.kind == Kind::Bubble {
            bounds.size.width += px(BUBBLE);
        } else if let Some((_, all)) = self.parts.iter().find(|p| p.0 == part) {
            // A cell at the end does not reach to the right edge, nor the code of a block to its upper one.
            bounds = Bounds::from_corners(all.origin, point(all.right(), bounds.bottom()));
        }
        Some((whole.unwrap_or_else(|| self.text((a, 0), (b, last.text.len()))), bounds))
    }
}

/// The nearest place between the two, before the second. There can be no room between them, if all of it went to what is around
/// a conversation: then it is the first.
fn inside(at: Pixels, from: Pixels, to: Pixels) -> Pixels {
    at.min(to - px(1.)).max(from)
}

impl Select {
    /// For each frame: whose thread it is. What was chosen in another one is forgotten.
    pub fn of(&self, who: &str, theme: Theme) {
        let mut s = self.0.borrow_mut();
        if s.who != who {
            *s = State { who: who.into(), ..Default::default() };
        }
        s.theme = Some(theme);
    }

    /// What the small button copies of a message: all of it, as it was written. For each frame, and
    /// kept only of the message under the mouse or of the menu.
    pub fn written(&self, part: Part, text: &str) {
        let mut s = self.0.borrow_mut();
        if s.over == Some(part) || s.menu.as_ref().is_some_and(|m| m.wants(part)) {
            s.written = Some((part, text.to_string()));
        }
    }

    /// Something else than a link is meant at this point.
    fn is_busy(&self, at: Point<Pixels>) -> bool {
        let s = self.0.borrow();
        s.drag.as_ref().is_some_and(|d| d.moved) || s.menu.is_some() || s.button.is_some_and(|b| b.contains(&at))
    }

    /// What `parts` lays out belongs to this thread.
    pub fn lay_out<T>(&self, parts: impl FnOnce() -> T) -> T {
        let mut s = self.0.borrow_mut();
        s.old = std::mem::take(&mut s.shapes);
        drop(s);
        HERE.set(Some(self.clone()));
        let all = parts();
        HERE.set(None);
        all
    }

    fn measure(&self, shape: &Rc<Shape>) {
        let mut s = self.0.borrow_mut();
        if let Some(old) = s.old.get(s.shapes.len()) {
            shape.like(old);
        }
        s.shapes.push(shape.clone());
    }

    /// The parts are placed from here on, until `end`.
    pub fn begin(&self) {
        let mut s = self.0.borrow_mut();
        s.pieces.clear();
        s.blocks.clear();
        s.areas.clear();
        s.parts.clear();
        HERE.set(Some(self.clone()));
    }

    pub fn part(&self, part: Part, bounds: Bounds<Pixels>) {
        self.0.borrow_mut().parts.push((part, bounds));
    }

    fn add(&self, mut piece: Piece) -> usize {
        let mut s = self.0.borrow_mut();
        let part = s.parts.last().map_or(Part::Passing, |p| p.0);
        piece.at = (part, s.pieces.last().filter(|p| p.at.0 == part).map_or(0, |p| p.at.1 + 1));
        s.pieces.push(piece);
        s.pieces.len() - 1
    }

    /// All parts are there. The rest of the frame is drawn with what this finds, and with
    /// the button that it gives back.
    pub fn end(&self, view: Bounds<Pixels>, window: &mut Window, cx: &mut App) -> Option<AnyElement> {
        HERE.set(None);
        let mut s = self.0.borrow_mut();
        let mouse = window.mouse_position();
        // The text can also move under the mouse.
        s.reach(point(mouse.x, inside(mouse.y, view.top(), view.bottom())));
        s.button = None;
        if let Some(t) = s.theme.filter(|_| s.menu.is_some()) {
            drop(s);
            self.show_menu(t, window, cx);
            return None;
        }
        if s.drag.is_some() {
            return None;
        }
        let ((text, at), t) = s.target().zip(s.theme)?;
        let me = self.clone();
        let mut button = div()
            .id("copy-this")
            .px(px(8.))
            .rounded(t.round(6.))
            .bg(t.card)
            .border_1()
            .border_color(t.strong)
            .text_size(px(12.))
            .line_height(px(18.))
            .text_color(t.muted)
            .cursor_pointer()
            .hover(move |s| s.bg(t.hover).text_color(t.text))
            .child(if s.copied { "Copied" } else { "Copy" })
            .on_click(move |_, window, cx| {
                cx.write_to_clipboard(ClipboardItem::new_string(text.clone()));
                me.0.borrow_mut().copied = true;
                window.refresh();
            })
            .into_any_element();
        drop(s);
        // Above its first line, or at the top of the view if that is further up.
        let size = button.layout_as_root(AvailableSpace::min_size(), window, cx);
        let top = (at.top() - size.height + px(2.)).max(view.top() + px(4.)).min(at.bottom() - size.height);
        let origin = point(at.right() - size.width, top);
        button.prepaint_at(origin, window, cx);
        self.0.borrow_mut().button = Some(Bounds::new(origin, size));
        Some(button)
    }

    /// Follows the mouse. `area` is all of the view, and `focus` gets the keys after a click there.
    /// True if the text moved because the mouse is past the edge.
    pub fn listen(&self, area: Hitbox, focus: FocusHandle, scroll: &ScrollHandle, window: &mut Window) -> bool {
        let (view, mouse) = (scroll.bounds(), window.mouse_position());
        // Past the edge the text moves by itself, faster further out.
        let mut moved = false;
        let past = (mouse.y - view.bottom()).max(px(0.)) + (mouse.y - view.top()).min(px(0.));
        if past != px(0.) && self.0.borrow().drag.as_ref().is_some_and(|d| d.moved) {
            let mut to = scroll.offset();
            to.y = (to.y - (past / 4.).clamp(px(-40.), px(40.))).clamp(-scroll.max_offset().height, px(0.));
            if to != scroll.offset() {
                scroll.set_offset(to);
                moved = true;
                window.on_next_frame(|window, _| window.refresh());
            }
        }
        let over = Rc::new({
            let (me, area) = (self.clone(), area.clone());
            move |window: &Window| {
                let mut s = me.0.borrow_mut();
                let now = if area.is_hovered(window) && s.drag.is_none() && s.menu.is_none() { s.over(window.mouse_position()) } else { None };
                let new = now != s.over;
                if new {
                    (s.over, s.copied) = (now, false);
                }
                new
            }
        });
        // It can also be over something else because the text moved.
        if over(window) {
            window.on_next_frame(|window, _| window.refresh());
        }
        let me = self.clone();
        window.on_mouse_event(move |e: &MouseDownEvent, phase, window, cx| {
            let mut s = me.0.borrow_mut();
            if phase.capture() {
                s.closed = false; // the menu hears of it after this
            }
            if !phase.bubble() || s.menu.is_some() {
                return;
            }
            if e.button == MouseButton::Right && area.is_hovered(window) {
                if !s.is_marked(e.position) {
                    (s.chosen, s.shown) = (None, None);
                }
                s.drag = None;
                drop(s);
                me.ask(e.position, window, cx);
                window.focus(&focus);
                window.refresh();
                return;
            }
            if e.button != MouseButton::Left || s.button.is_some_and(|b| b.contains(&e.position)) {
                return;
            }
            if !area.is_hovered(window) {
                if s.chosen.take().is_some() {
                    window.refresh();
                }
                return;
            }
            let clicks = (e.click_count.max(1) - 1) % 3 + 1;
            if let Some(at) = s.hit(e.position, clicks) {
                let link = pressed(e.position).is_some_and(|to| to.opens());
                let keeps = (e.click_count == 1 && !e.modifiers.shift && !link && s.is_marked(e.position)).then(|| at.clone());
                match &mut s.chosen {
                    _ if keeps.is_some() => {}
                    Some(c) if e.modifiers.shift => c.to = at,
                    c => *c = Some(Chosen { from: at.clone(), to: at }),
                }
                s.drag = Some(Drag { clicks, down: e.position, moved: false, keeps, asks: !s.closed });
            }
            window.focus(&focus);
            window.refresh();
        });
        let me = self.clone();
        window.on_mouse_event(move |e: &MouseMoveEvent, phase, window, _| {
            if !phase.bubble() {
                return;
            }
            if me.0.borrow().drag.is_some() {
                if e.dragging() {
                    let mut s = me.0.borrow_mut();
                    let far = |d: &Drag| (e.position.x - d.down.x).abs() + (e.position.y - d.down.y).abs() > px(3.);
                    if let Some(d) = &mut s.drag {
                        d.moved |= far(d);
                        if let Some(at) = d.keeps.take_if(|_| d.moved) {
                            s.chosen = Some(Chosen { from: at.clone(), to: at });
                        }
                    }
                } else {
                    me.0.borrow_mut().drag = None;
                }
                window.refresh();
            } else if over(window) {
                window.refresh();
            }
        });
        let me = self.clone();
        window.on_mouse_event(move |e: &MouseUpEvent, phase, window, cx| {
            if phase.bubble() && e.button == MouseButton::Left && me.0.borrow().drag.is_some() {
                let mut s = me.0.borrow_mut();
                s.reach(point(e.position.x, inside(e.position.y, view.top(), view.bottom())));
                let asks = s.drag.take().is_some_and(|d| d.keeps.is_some() && d.asks);
                drop(s);
                if asks {
                    me.ask(e.position, window, cx);
                }
                if let Some(text) = me.text() {
                    offer(text, cx);
                }
                window.refresh();
            }
        });
        // It belongs to the text at the mouse, which goes away then.
        let me = self.clone();
        window.on_mouse_event(move |e: &ScrollWheelEvent, phase, window, _| {
            let mut s = me.0.borrow_mut();
            if phase.bubble() && s.menu.take_if(|m| !m.contains(e.position)).is_some() {
                window.refresh();
            }
        });
        moved
    }

    /// What is chosen of a piece, and its color.
    fn chosen(&self, n: usize) -> Option<(Range<usize>, gpui::Hsla)> {
        let s = self.0.borrow();
        let (from, to) = s.shown.filter(|(from, to)| (from.0..=to.0).contains(&n))?;
        let len = s.pieces[n].text.len();
        // One more is the line break after it, which does not count alone.
        let part = if n == from.0 { from.1 } else { 0 }..if n == to.0 { to.1 } else { len + 1 };
        (part.start < len || len == 0).then_some((part, s.theme?.input().selection))
    }

    pub fn text(&self) -> Option<String> {
        let s = self.0.borrow();
        s.shown.map(|(from, to)| s.text(from, to)).filter(|t| !t.is_empty())
    }

    pub fn copy(&self, cx: &App) {
        if let Some(text) = self.text() {
            cx.write_to_clipboard(ClipboardItem::new_string(text));
        }
    }

    pub fn all(&self, cx: &App) {
        let mut s = self.0.borrow_mut();
        let Some((from, to)) = s.all() else { return };
        s.chosen = Some(Chosen { from: (s.pieces[from.0].at, from.1..from.1), to: (s.pieces[to.0].at, to.1..to.1) });
        s.settle();
        let text = s.text(from, to);
        drop(s);
        offer(text, cx);
    }
}
