//! Text that can be selected with the mouse and copied. `Words` is a piece of text that wraps
//! at the width it really gets. Inside a thread each piece says where it is, and `Select` does
//! the rest: what is chosen, across all pieces, and the small "Copy" under the mouse.

use std::cell::RefCell;
use std::ops::Range;
use std::rc::Rc;

use gpui::prelude::*;
use gpui::{
    AnyElement, App, AvailableSpace, Bounds, ClipboardItem, CursorStyle, Element, ElementId, FocusHandle, GlobalElementId, HighlightStyle, Hitbox, HitboxBehavior, InspectorElementId, LayoutId, MouseButton, MouseDownEvent, MouseMoveEvent, MouseUpEvent,
    Pixels, Point, ScrollHandle, SharedString, Size, Style, TextRun, Window, WrappedLine, div, fill, point, px, size,
};
use unicode_segmentation::UnicodeSegmentation;

use crate::kit::Theme;
use crate::reading::Part;

/// Text as it is laid out: one line for each line break in it, each wrapped into rows.
pub struct Laid {
    pub lines: Vec<WrappedLine>,
    pub line_height: Pixels,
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
    /// Each line with where its text begins and how far down it is.
    fn each(&self) -> impl Iterator<Item = (&WrappedLine, usize, Pixels)> {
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
            let _ = l.paint(at + point(px(0.), top), self.line_height, gpui::TextAlign::Left, None, window, cx);
        }
    }

    /// Where a letter is, from the top left of the text.
    pub fn position(&self, index: usize) -> Point<Pixels> {
        for (l, start, top) in self.each() {
            if index <= start + l.len() {
                let p = l.position_for_index(index.saturating_sub(start), self.line_height).unwrap_or_default();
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
        let rows = rows(l);
        let row = &rows[(((p.y - top) / self.line_height) as usize).min(rows.len() - 1)];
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
    /// A block of code, with room of its own around it.
    Code,
    /// All of a message of the person, in its bubble.
    Bubble,
}

/// Room between the text and the edge.
pub const CODE: f32 = 12.;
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
    kind: Kind,
}

pub fn words(text: impl Into<SharedString>) -> Words {
    Words { text: text.into(), marks: vec![], lead: "".into(), apart: false, kind: Kind::Plain }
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

    pub fn kind(mut self, kind: Kind) -> Self {
        self.kind = kind;
        self
    }
}

pub struct Shape {
    text: SharedString,
    runs: Vec<TextRun>,
    size: Pixels,
    line_height: Pixels,
    /// What it needs at a width.
    sizes: RefCell<Vec<(Option<Pixels>, Size<Pixels>)>>,
}

impl Shape {
    fn at(&self, width: Option<Pixels>, window: &Window) -> Laid {
        let lines = window.text_system().shape_text(self.text.clone(), self.size, &self.runs, width.map(|w| w.max(px(1.))), None).map(|l| l.into_vec()).unwrap_or_default();
        Laid { lines, line_height: self.line_height }
    }

    fn size(&self, width: Option<Pixels>, window: &Window) -> Size<Pixels> {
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
        let shape = Rc::new(Shape { text: self.text.clone(), runs, size: size_, line_height: window.line_height(), sizes: RefCell::default() });
        if let Some(s) = here() {
            s.measure(&shape);
        }
        let own = shape.clone();
        let id = window.request_measured_layout(Style::default(), move |known, available, window, _| match (known.width, available.width) {
            (Some(w), _) | (None, AvailableSpace::Definite(w)) => shape.size(Some(w), window),
            (None, AvailableSpace::MaxContent) => shape.size(None, window),
            // It can break anywhere if it has to.
            (None, AvailableSpace::MinContent) => size(px(0.), shape.line_height),
        });
        (id, own)
    }

    fn prepaint(&mut self, _: Option<&GlobalElementId>, _: Option<&InspectorElementId>, bounds: Bounds<Pixels>, shape: &mut Rc<Shape>, window: &mut Window, _: &mut App) -> Placed {
        let seen = window.content_mask().bounds.intersects(&bounds).then(|| {
            let fits = |s: Size<Pixels>| (s.height - bounds.size.height).abs() < px(1.) && s.width <= bounds.size.width + px(1.);
            let width = shape.sizes.borrow().iter().find(|s| fits(s.1)).map_or(Some(bounds.size.width), |s| s.0);
            (Rc::new(shape.at(width, window)), window.insert_hitbox(bounds, HitboxBehavior::Normal))
        });
        let of = here().map(|s| {
            let n = s.add(Piece { at: (Part::Passing, 0), text: self.text.clone(), lead: self.lead.clone(), apart: self.apart, kind: self.kind, laid: seen.as_ref().map(|s| s.0.clone()), bounds });
            (s, n)
        });
        Placed { of, seen }
    }

    fn paint(&mut self, _: Option<&GlobalElementId>, _: Option<&InspectorElementId>, bounds: Bounds<Pixels>, _: &mut Rc<Shape>, placed: &mut Placed, window: &mut Window, cx: &mut App) {
        let Some((laid, hitbox)) = &placed.seen else { return };
        if let Some((select, n)) = &placed.of {
            window.set_cursor_style(CursorStyle::IBeam, hitbox);
            if let Some((part, color)) = select.chosen(*n) {
                for m in laid.marks(&part) {
                    window.paint_quad(fill(Bounds::new(bounds.origin + m.origin, m.size), color));
                }
            }
        }
        laid.paint(bounds.origin, window, cx);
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
    kind: Kind,
    /// None out of view.
    laid: Option<Rc<Laid>>,
    bounds: Bounds<Pixels>,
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
}

/// What the mouse is over, and could be copied with one click.
#[derive(Clone, Copy, PartialEq)]
enum Over {
    Code(Spot),
    Message(Part),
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
    over: Option<Over>,
    copied: bool,
    button: Option<Bounds<Pixels>>,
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
        let x = self.pieces.get(near)?;
        let b = x.bounds;
        let last = near + 1 == self.pieces.len();
        let i = match () {
            _ if near == 0 && p.y < b.top() => 0,
            _ if last && p.y >= b.bottom() => x.text.len(),
            _ => match &x.laid {
                Some(laid) => laid.index(point(p.x - b.left(), (p.y - b.top()).clamp(px(0.), b.size.height - px(1.))), clicks > 1),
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
            if part.is_empty() && from.0 != to.0 {
                continue;
            }
            if !all.is_empty() {
                all += if p.apart || p.at.1 == 0 { "\n\n" } else { "\n" };
            }
            if part.start == 0 && from.0 != to.0 {
                all += &p.lead;
            }
            all += &p.text[part];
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

    fn over(&self, p: Point<Pixels>) -> Option<Over> {
        if self.button.is_some_and(|b| b.contains(&p)) {
            return self.over;
        }
        let i = self.pieces.partition_point(|x| x.bounds.bottom() + px(CODE) <= p.y);
        if let Some(x) = self.pieces.get(i).filter(|x| x.kind == Kind::Code && x.bounds.dilate(px(CODE)).contains(&p)) {
            return Some(Over::Code(x.at));
        }
        let i = self.parts.partition_point(|x| x.1.bottom() <= p.y);
        let (part, _) = self.parts.get(i).filter(|x| x.1.top() <= p.y)?;
        let bubble = || self.pieces.iter().skip(self.pieces.partition_point(|x| x.bounds.bottom() <= p.y)).find(|x| x.at.0 == *part).is_some_and(|x| x.kind == Kind::Bubble);
        (matches!(part, Part::Text(_)) || bubble()).then_some(Over::Message(*part))
    }

    /// What the small button copies, and where its text is.
    fn target(&self) -> Option<(String, Bounds<Pixels>)> {
        let (a, b) = match self.over? {
            Over::Code(spot) => self.pieces.iter().position(|p| p.at == spot).map(|i| (i, i))?,
            Over::Message(part) => self.of(part)?,
        };
        let (first, last) = (&self.pieces[a], &self.pieces[b]);
        let mut bounds = Bounds::from_corners(first.bounds.origin, last.bounds.bottom_right());
        bounds.size.width += px(match first.kind {
            Kind::Bubble => BUBBLE,
            Kind::Code if a == b => CODE,
            _ => 0.,
        });
        Some((self.text((a, 0), (b, last.text.len())), bounds))
    }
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
        s.reach(point(mouse.x, mouse.y.clamp(view.top(), view.bottom() - px(1.))));
        s.button = None;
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
                let now = if area.is_hovered(window) && s.drag.is_none() { s.over(window.mouse_position()) } else { None };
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
        window.on_mouse_event(move |e: &MouseDownEvent, phase, window, _| {
            let mut s = me.0.borrow_mut();
            if !phase.bubble() || e.button != MouseButton::Left || s.button.is_some_and(|b| b.contains(&e.position)) {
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
                match &mut s.chosen {
                    Some(c) if e.modifiers.shift => c.to = at,
                    c => *c = Some(Chosen { from: at.clone(), to: at }),
                }
                s.drag = Some(Drag { clicks, down: e.position, moved: false });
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
                s.reach(point(e.position.x, e.position.y.clamp(view.top(), view.bottom() - px(1.))));
                s.drag = None;
                drop(s);
                if let Some(text) = me.text() {
                    offer(text, cx);
                }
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
