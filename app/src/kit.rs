//! The small parts that all screens are made of.

use std::ops::Range;
use std::sync::{Arc, OnceLock};
use std::time::Duration;

use gpui::prelude::*;
use gpui::{Animation, AnimationExt, AnyElement, App, canvas, Corners, Div, ElementId, FontWeight, HighlightStyle, Pixels, RenderImage, SharedString, Stateful, UnderlineStyle, Window, div, font, pulsating_between, px};

use crate::attached::Attached;
use crate::block::{Copy, changes, frame};
use crate::leads::{To, file_at, files_of, within};
use crate::select::{Kind, Words, words};
use crate::table::table;
use crate::written::{Block, blocks, link as link_at, point};

pub use crate::theme::{MONO, Theme};

pub fn row() -> Div {
    div().flex().flex_row().items_center()
}

pub fn col() -> Div {
    div().flex().flex_col()
}

pub fn title(t: &Theme, text: impl Into<SharedString>) -> Div {
    div().text_size(px(28.)).line_height(px(36.)).font_weight(FontWeight::BOLD).text_color(t.text).child(text.into())
}

pub fn small(t: &Theme, text: impl Into<SharedString>) -> Div {
    div().text_size(px(13.)).line_height(px(19.)).text_color(t.faint).child(text.into())
}

/// The same in a thread, where it can be selected.
pub fn small_words(t: &Theme, text: impl Into<SharedString>) -> Div {
    div().text_size(px(13.)).line_height(px(19.)).text_color(t.faint).child(plain(t, text))
}

/// Text as it is, with the addresses in it to click.
pub fn plain(t: &Theme, text: impl Into<SharedString>) -> Words {
    let text = text.into();
    let links = within(&text);
    let marks = links.iter().map(|(r, _)| (r.clone(), linked(t))).collect();
    words(text).marks(marks).links(links, *t)
}

pub fn body(t: &Theme, text: impl Into<SharedString>) -> Div {
    div().text_size(px(15.)).line_height(px(23.)).text_color(t.muted).child(text.into())
}

pub fn button(t: &Theme, id: impl Into<ElementId>, label: impl Into<SharedString>, main: bool, on: bool) -> Stateful<Div> {
    let t = *t;
    row()
        .id(id)
        .flex_none()
        .h(px(38.))
        .px(px(18.))
        .justify_center()
        .rounded(t.round(8.))
        .text_size(px(14.5))
        .font_weight(FontWeight::BOLD)
        .border_1()
        .map(|d| if main { d.bg(t.accent).border_color(t.accent).text_color(t.on_accent) } else { d.bg(t.fill).border_color(t.frame).text_color(t.text) })
        .map(|d| match (on, main) {
            (true, true) => d.cursor_pointer().hover(move |s| s.bg(t.accent.opacity(0.85))),
            (true, false) => d.cursor_pointer().hover(move |s| s.bg(t.hover)),
            (false, _) => d.opacity(0.4),
        })
        .child(label.into())
}

/// A quiet button in a line of text.
pub fn link(t: &Theme, id: impl Into<ElementId>, label: impl Into<SharedString>) -> Stateful<Div> {
    let t = *t;
    div().id(id).flex_none().px(px(8.)).py(px(4.)).rounded(t.round(6.)).text_size(px(13.)).text_color(t.muted).cursor_pointer().hover(move |s| s.bg(t.hover).text_color(t.text)).child(label.into())
}

pub fn tick(t: &Theme, on: bool) -> Div {
    row()
        .flex_none()
        .size(px(20.))
        .justify_center()
        .rounded(t.round(6.))
        .border_1()
        .text_size(px(13.))
        .font_weight(FontWeight::BOLD)
        .map(|d| if on { d.bg(t.accent).border_color(t.accent).text_color(t.on_accent).child("✓") } else { d.border_color(t.strong) })
}

pub fn panel(t: &Theme) -> Div {
    col().bg(t.card).border_1().border_color(t.frame).rounded(t.round(12.))
}

/// A quiet button that is always in sight: it has an area, or a line around it.
pub fn chip(t: &Theme, id: impl Into<ElementId>, label: impl Into<SharedString>) -> Stateful<Div> {
    link(t, id, label).bg(t.fill).border_1().border_color(t.frame)
}

/// A dot that breathes while something goes on.
pub fn busy(t: &Theme, id: impl Into<ElementId>) -> AnyElement {
    div()
        .flex_none()
        .size(px(8.))
        .rounded_full()
        .bg(t.accent)
        .with_animation(id, Animation::new(Duration::from_millis(1400)).repeat().with_easing(pulsating_between(0.25, 1.)), |d, v| d.opacity(v))
        .into_any_element()
}

/// Text of a model: paragraphs, points, **bold**, `code`, links, tables, notes, quotes, files and blocks of code.
/// `id` is one that nothing beside it has, and `live` is text that is still being written.
pub fn prose(t: &Theme, id: impl Into<ElementId>, text: &str, live: bool) -> Stateful<Div> {
    prose_in(t, id, text, live, (0, 0), false)
}

/// The same in so many quotes, and in how many of them what is before its first piece is. `apart` says that this is an empty line.
fn prose_in(t: &Theme, id: impl Into<ElementId>, text: &str, live: bool, (deep, mut before): (usize, usize), mut apart: bool) -> Stateful<Div> {
    // Not a column of GPUI: that one measures all of its text again and again.
    let mut all = div().id(id).text_size(px(15.)).line_height(px(23.)).text_color(t.text);
    let mut quoted = || (deep, std::mem::replace(&mut before, deep));
    let mut first = true;
    let mut next = |d: Div| if std::mem::take(&mut first) { d } else { d.mt(px(8.)) };
    let mut parts = blocks(text, live).enumerate().peekable();
    while let Some((n, part)) = parts.next() {
        let live = live && parts.peek().is_none();
        let l = match part {
            Block::Code(name, lines) => {
                let code: SharedString = lines.join("\n").into();
                let (name, marks) = changes(t, name, &lines).unwrap_or((name, vec![]));
                let inside = div().font_family(MONO).text_size(px(13.)).line_height(px(20.)).child(words(code.clone()).marks(marks).kind(Kind::Code).after(std::mem::take(&mut apart), "").quoted(quoted()));
                all = all.child(next(frame(t, name.to_string(), vec![Copy::new(t, ("copy", n), code).into_any_element()], inside)));
                continue;
            }
            Block::Note(note, text) => {
                let color = if note.warns { t.err } else { t.accent };
                let name = div().text_size(px(13.)).line_height(px(20.)).font_weight(FontWeight::BOLD).text_color(color).child(words(note.name).after(std::mem::take(&mut apart), "").quoted(quoted()));
                all = all.child(next(div().pl(px(12.)).border_l_2().border_color(color).child(name).child(prose_in(t, ("note", n), &text, live, (deep, deep), false))));
                continue;
            }
            Block::Quote(text) => {
                let inside = prose_in(t, ("quote", n), &text, live, (deep + 1, quoted().1), std::mem::take(&mut apart)).text_color(t.muted);
                all = all.child(next(div().pl(px(12.)).border_l_2().border_color(t.strong).child(inside)));
                continue;
            }
            Block::Table(rows) => {
                let columns = rows[0].len();
                let rule = format!(" |\n|{}", "---|".repeat(columns));
                let last = rows.len() * columns - 1;
                let quoted = quoted();
                let cells = rows.iter().flatten().enumerate().map(|(i, c)| {
                    let tail = if i + 1 == columns { &rule } else if i % columns + 1 == columns { " |" } else { "" };
                    styled(t, c, i < columns, live && i == last).after(apart && i == 0, "| ").quoted(quoted).cell(i % columns > 0, tail)
                });
                all = all.child(next(div().child(table(cells.collect(), columns, t.line))));
                apart = false;
                continue;
            }
            Block::File(f) => match files_of(f.address) {
                Some((on, address, outside)) => {
                    all = all.child(next(div().child(Attached::new(t, ("file", n), on, f.name, &address).outside(outside).after(std::mem::take(&mut apart)).quoted(quoted()))));
                    continue;
                }
                None => f.line.trim_end(),
            },
            Block::Line(l) => l.trim_end(),
        };
        let inner = l.trim_start();
        if inner.is_empty() {
            apart = true;
            continue;
        }
        let head = inner.trim_start_matches('#');
        let line = match point(l, live) {
            Some(p) => {
                let words = styled(t, p.text, false, live).after(apart, &l[..l.len() - p.text.len()]).quoted(quoted());
                let sign = match p.done {
                    Some(done) => div().flex_none().py(px(3.5)).child(tick(t, done).size(px(16.)).rounded(t.round(4.)).text_size(px(11.)).line_height(px(14.))),
                    None => div().flex_none().text_color(t.faint).child("•"),
                };
                div().flex().when(words.begins_right(), |d| d.flex_row_reverse()).gap(px(9.)).child(sign).child(div().flex_1().min_w_0().when(p.done == Some(true), |d| d.text_color(t.muted)).child(words))
            }
            None => div().child(styled(t, head.trim_start(), head.len() < inner.len(), live).after(apart, "").quoted(quoted())),
        };
        apart = false;
        all = all.child(next(line));
    }
    all
}

/// One line of such a text.
pub fn styled(t: &Theme, line: &str, heavy: bool, live: bool) -> Words {
    let mut out = String::new();
    let mut links = vec![];
    let mut code = vec![];
    // The link that is being written out: where it began, its address, and what comes after it.
    let mut open: Option<(usize, &str, bool, &str)> = None;
    let mut marks: Vec<(Range<usize>, HighlightStyle)> = vec![];
    // Code keeps its colour inside bold text.
    let mut rest = line;
    let mut strong = false;
    loop {
        if rest.is_empty() {
            let Some((from, address, _, after)) = open.take() else { break };
            if !address.is_empty() {
                links.push((from..out.len(), To::of(address)));
            }
            rest = after;
            continue;
        }
        if open.is_none() && let Some(l) = link_at(rest, out.ends_with(char::is_alphanumeric), live) {
            // While it is written it looks like a link already, but leads nowhere yet.
            let page = !l.whole || To::of(l.address).opens();
            if l.name != l.address {
                open = Some((out.len(), if l.whole { l.address } else { "" }, page, l.rest));
                rest = l.name;
                continue;
            }
            let from = out.len();
            out.push_str(l.name);
            if page {
                let style = HighlightStyle { font_weight: (strong || heavy).then_some(FontWeight::BOLD), ..linked(t) };
                marks.push((from..out.len(), style));
                if l.whole {
                    links.push((from..out.len(), To::of(l.address)));
                }
            }
            rest = l.rest;
            continue;
        }
        if open.is_none() && let Some(path) = file_at(rest, out.chars().next_back(), live) {
            let from = out.len();
            out.push_str(path);
            marks.push((from..out.len(), HighlightStyle { font_weight: (strong || heavy).then_some(FontWeight::BOLD), ..linked(t) }));
            links.push((from..out.len(), To::of(path)));
            rest = &rest[path.len()..];
            continue;
        }
        let name = rest.strip_prefix('`').and_then(|i| i.split_once('`')).filter(|(name, _)| !name.is_empty());
        let after = rest.strip_prefix("**").filter(|r| strong || r.find("**").is_some_and(|e| e > 0));
        let from = out.len();
        let mut color = None;
        if let Some((name, after)) = name {
            out.push_str(name);
            code.push(from..out.len());
            color = Some(t.accent);
            rest = after;
            let inner = if open.is_none() { within(name) } else { vec![] };
            if !inner.is_empty() {
                let font_weight = (strong || heavy).then_some(FontWeight::BOLD);
                let mut at = from;
                for (r, to) in inner {
                    let r = from + r.start..from + r.end;
                    if at < r.start {
                        marks.push((at..r.start, HighlightStyle { font_weight, color, ..Default::default() }));
                    }
                    at = r.end;
                    marks.push((r.clone(), HighlightStyle { font_weight, ..linked(t) }));
                    links.push((r, to));
                }
                if at < out.len() {
                    marks.push((at..out.len(), HighlightStyle { font_weight, color, ..Default::default() }));
                }
                continue;
            }
        } else if let Some(after) = after {
            strong = !strong;
            rest = after;
            continue;
        } else {
            let c = rest.chars().next().unwrap();
            out.push(c);
            rest = &rest[c.len_utf8()..];
        }
        let style = HighlightStyle { font_weight: (strong || heavy).then_some(FontWeight::BOLD), color, ..Default::default() };
        let style = if open.is_some_and(|o| o.2) { HighlightStyle { font_weight: style.font_weight, ..linked(t) } } else { style };
        match marks.last_mut() {
            _ if style == HighlightStyle::default() => {}
            Some((r, s)) if r.end == from && *s == style => r.end = out.len(),
            _ => marks.push((from..out.len(), style)),
        }
    }
    words(out).marks(marks).code(code).links(links, *t)
}

/// A line below it, because code has the same color.
fn linked(t: &Theme) -> HighlightStyle {
    HighlightStyle { color: Some(t.accent), underline: Some(UnderlineStyle { thickness: px(1.), color: Some(t.accent), wavy: false }), ..Default::default() }
}

pub fn count(n: usize, one: &str) -> String {
    match n {
        1 => format!("1 {one}"),
        _ => format!("{n} {one}s"),
    }
}

pub fn ago(at: i64) -> String {
    let min = (crate::state::now() - at).max(0) / 60_000;
    match min {
        0 => "just now".into(),
        1..60 => format!("{min} min ago"),
        60..1440 => count((min / 60) as usize, "hour") + " ago",
        1440..86400 => count((min / 1440) as usize, "day") + " ago",
        _ => count((min / 43200) as usize, "month") + " ago",
    }
}

macro_rules! logo {
    ($($size:literal)*) => {
        const LOGO: [(f32, [[&[u8]; 2]; 2]); [$($size),*].len()] = [$(($size as f32, [
            [include_bytes!(concat!("logo/mark-", $size, "-dark.png")), include_bytes!(concat!("logo/mark-", $size, "-dark-2x.png"))],
            [include_bytes!(concat!("logo/mark-", $size, "-light.png")), include_bytes!(concat!("logo/mark-", $size, "-light-2x.png"))],
        ])),*];
    };
}
logo!(20 38 42);

/// Swarm's logo, in one of the sizes of `LOGO`. It is a picture, because of a drawing GPUI takes only the shape, and this has many colors.
pub fn mark(t: &Theme, size: f32) -> impl IntoElement + use<> {
    let light = !t.is_dark();
    let paint = move |place, _, window: &mut Window, _: &mut App| {
        if let Some(picture) = logo(size, light, window.scale_factor() > 1.) {
            window.paint_image(place, Corners::default(), picture, 0, false).ok();
        }
    };
    canvas(|_, _, _| (), paint).flex_none().size(px(size))
}

fn logo(size: f32, light: bool, dense: bool) -> Option<Arc<RenderImage>> {
    static READ: [[[OnceLock<Option<Arc<RenderImage>>>; 2]; 2]; LOGO.len()] = [const { [const { [const { OnceLock::new() }; 2] }; 2] }; LOGO.len()];
    let n = LOGO.iter().position(|(s, _)| *s == size)?;
    let read = || crate::picture::read(LOGO[n].1[light as usize][dense as usize]).ok().map(|p| p.image);
    READ[n][light as usize][dense as usize].get_or_init(read).clone()
}

/// How wide `cut` has to be to show all of a text.
pub fn wide(t: &Theme, size: f32, text: &str, cx: &App) -> Pixels {
    wide_in(font(t.font()), size, text, cx)
}

/// The same for a text in bold.
pub fn wide_bold(t: &Theme, size: f32, text: &str, cx: &App) -> Pixels {
    wide_in(font(t.font()).bold(), size, text, cx)
}

fn wide_in(font: gpui::Font, size: f32, text: &str, cx: &App) -> Pixels {
    let of = cx.text_system();
    let font = of.resolve_font(&font);
    // Letter by letter, as GPUI counts when it cuts. A sign of another font is at most a square.
    text.chars().fold(px(0.), |all, c| all + of.advance(font, px(size), c).map_or(px(size), |a| a.width)).ceil()
}

/// One line that fills what is left of a row and ends in "…" if it is too long. The text
/// of GPUI 0.2.2 keeps the first width it was measured with, so this is painted when the
/// place is known.
pub fn cut(size: f32, text: impl Into<SharedString>) -> Div {
    let text: SharedString = text.into().replace('\n', " ").into();
    let line = canvas(
        |_, _, _| {},
        move |at, _, window, cx| {
            let style = window.text_style();
            let mut runs = vec![style.to_run(text.len())];
            let short = window.text_system().line_wrapper(style.font(), px(size)).truncate_line(text, at.size.width, "…", &mut runs);
            let _ = window.text_system().shape_line(short, px(size), &runs, None).paint(at.origin, at.size.height, window, cx);
        },
    );
    div().flex_1().min_w_0().h(px(20.)).child(line.size_full())
}
