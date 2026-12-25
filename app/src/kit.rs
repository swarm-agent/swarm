//! Colors and the small parts that all screens are made of.

use std::ops::Range;
use std::time::Duration;

use gpui::prelude::*;
use gpui::{Animation, AnimationExt, AnyElement, canvas, Div, ElementId, FontWeight, HighlightStyle, Hsla, SharedString, Stateful, div, pulsating_between, px, rgb};

use crate::select::{CODE, Kind, Words, words};

#[derive(Clone, Copy)]
pub struct Theme {
    pub bg: Hsla,
    pub panel: Hsla,
    pub card: Hsla,
    pub hover: Hsla,
    pub line: Hsla,
    pub strong: Hsla,
    pub text: Hsla,
    pub muted: Hsla,
    pub faint: Hsla,
    pub accent: Hsla,
    pub on_accent: Hsla,
    pub ok: Hsla,
    pub err: Hsla,
}

pub const FONT: &str = "Lato";
pub const MONO: &str = "JetBrains Mono";

fn c(hex: u32) -> Hsla {
    rgb(hex).into()
}

impl Theme {
    pub fn dark() -> Theme {
        Theme {
            bg: c(0x0e1013),
            panel: c(0x13161a),
            card: c(0x181b20),
            hover: c(0x1e2228),
            line: c(0x262a31),
            strong: c(0x3a404a),
            text: c(0xe9ebee),
            muted: c(0xa3a9b3),
            faint: c(0x6d7480),
            accent: c(0x87ceeb),
            on_accent: c(0x0b1a21),
            ok: c(0x6fd39a),
            err: c(0xf08a7c),
        }
    }

    pub fn light() -> Theme {
        Theme {
            bg: c(0xf6f7f9),
            panel: c(0xeef0f3),
            card: c(0xffffff),
            hover: c(0xe9edf1),
            line: c(0xdde1e7),
            strong: c(0xb9c0ca),
            text: c(0x191c21),
            muted: c(0x545b66),
            faint: c(0x808894),
            accent: c(0x14708f),
            on_accent: c(0xffffff),
            ok: c(0x1c8650),
            err: c(0xb43d2c),
        }
    }

    pub fn input(&self) -> crate::text_input::InputColors {
        crate::text_input::InputColors { placeholder: self.faint, cursor: self.accent, selection: self.accent.opacity(0.3) }
    }
}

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
    div().text_size(px(13.)).line_height(px(19.)).text_color(t.faint).child(words(text))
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
        .rounded(px(8.))
        .text_size(px(14.5))
        .font_weight(FontWeight::BOLD)
        .border_1()
        .map(|d| if main { d.bg(t.accent).border_color(t.accent).text_color(t.on_accent) } else { d.border_color(t.strong).text_color(t.text) })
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
    div().id(id).flex_none().px(px(8.)).py(px(4.)).rounded(px(6.)).text_size(px(13.)).text_color(t.muted).cursor_pointer().hover(move |s| s.bg(t.hover).text_color(t.text)).child(label.into())
}

pub fn tick(t: &Theme, on: bool) -> Div {
    row()
        .flex_none()
        .size(px(20.))
        .justify_center()
        .rounded(px(6.))
        .border_1()
        .text_size(px(13.))
        .font_weight(FontWeight::BOLD)
        .map(|d| if on { d.bg(t.accent).border_color(t.accent).text_color(t.on_accent).child("✓") } else { d.border_color(t.strong) })
}

pub fn panel(t: &Theme) -> Div {
    col().bg(t.card).border_1().border_color(t.line).rounded(px(12.))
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

/// Text of a model: paragraphs, points, **bold**, `code` and blocks of code.
pub fn prose(t: &Theme, text: &str) -> Div {
    // Not a column of GPUI: that one measures all of its text again and again.
    let mut all = div().text_size(px(15.)).line_height(px(23.)).text_color(t.text);
    let mut code: Option<Vec<String>> = None;
    let mut apart = false; // an empty line was before this one
    let mut first = true;
    let mut next = |d: Div| if std::mem::take(&mut first) { d } else { d.mt(px(8.)) };
    let block = |lines: Vec<String>, apart: bool| div().p(px(CODE)).rounded(px(8.)).bg(t.card).border_1().border_color(t.line).font_family(MONO).text_size(px(13.)).line_height(px(20.)).child(words(lines.join("\n")).kind(Kind::Code).after(apart, ""));
    for whole in text.lines() {
        let l = whole.trim_end();
        let inner = l.trim_start();
        if inner.starts_with("```") {
            match code.take() {
                Some(lines) => all = all.child(next(block(lines, std::mem::take(&mut apart)))),
                None => code = Some(vec![]),
            }
            continue;
        }
        if let Some(lines) = &mut code {
            lines.push(whole.to_string());
            continue;
        }
        if inner.is_empty() {
            apart = true;
            continue;
        }
        let point = inner.strip_prefix("- ").or_else(|| inner.strip_prefix("* "));
        let head = inner.trim_start_matches('#');
        let line = match point {
            Some(p) => div().flex().gap(px(9.)).child(div().flex_none().text_color(t.faint).child("•")).child(div().flex_1().min_w_0().child(styled(t, p, false).after(apart, &l[..l.len() - p.len()]))),
            None => div().child(styled(t, head.trim_start(), head.len() < inner.len()).after(apart, "")),
        };
        apart = false;
        all = all.child(next(line));
    }
    // Still being written.
    all.children(code.map(|lines| next(block(lines, apart))))
}

fn styled(t: &Theme, line: &str, heavy: bool) -> Words {
    let mut out = String::new();
    let mut marks: Vec<(Range<usize>, HighlightStyle)> = vec![];
    // Code keeps its colour inside bold text.
    let mut rest = line;
    let mut strong = false;
    while !rest.is_empty() {
        let name = rest.strip_prefix('`').and_then(|i| i.split_once('`')).filter(|(name, _)| !name.is_empty());
        let after = rest.strip_prefix("**").filter(|r| strong || r.find("**").is_some_and(|e| e > 0));
        let from = out.len();
        let mut color = None;
        if let Some((name, after)) = name {
            out.push_str(name);
            color = Some(t.accent);
            rest = after;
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
        match marks.last_mut() {
            _ if style == HighlightStyle::default() => {}
            Some((r, s)) if r.end == from && *s == style => r.end = out.len(),
            _ => marks.push((from..out.len(), style)),
        }
    }
    words(out).marks(marks)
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

/// Swarm's mark. It is drawn here because GPUI 0.2.2 swaps red and blue in SVG pictures.
pub fn mark(size: f32) -> Div {
    let sky = |o: f32| c(0x87ceeb).opacity(o);
    let ring = |d: Div, part: f32, o: f32| div().flex_none().flex().items_center().justify_center().size(px(size * part)).rounded(px(size * part / 4.)).bg(sky(o)).child(d);
    ring(ring(ring(div().size(px(size * 0.33)).rounded(px(size * 0.075)).bg(sky(0.85)), 0.55, 0.6), 0.78, 0.35), 1., 0.15)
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
