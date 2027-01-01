//! What all blocks in an answer have in common: a frame with a name and buttons that are always in sight.

use std::ops::Range;

use gpui::prelude::*;
use gpui::{AnyElement, App, ClipboardItem, Div, ElementId, HighlightStyle, MouseButton, SharedString, Window, canvas, div, px};

use crate::kit::{Theme, chip, cut, row};
use crate::select::is_block;

/// A block: its name at the left, its buttons at the right, and below them what is in it.
pub fn frame(t: &Theme, name: impl Into<SharedString>, buttons: Vec<AnyElement>, inside: impl IntoElement) -> Div {
    let head = row().h(px(34.)).pl(px(12.)).pr(px(6.)).gap(px(6.)).text_size(px(12.5)).line_height(px(20.)).text_color(t.faint).child(cut(12.5, name)).children(buttons);
    let place = canvas(|bounds, _, _| is_block(bounds), |_, _, _, _| {}).absolute().top_0().left_0().size_full();
    div().relative().rounded(t.round(8.)).bg(t.card).border_1().border_color(t.frame).child(place).child(head).child(div().px(px(12.)).pb(px(12.)).child(inside))
}

/// The button that copies what is in a block. It says that it did until the mouse leaves it.
#[derive(IntoElement)]
pub struct Copy {
    theme: Theme,
    id: ElementId,
    text: SharedString,
}

impl Copy {
    pub fn new(t: &Theme, id: impl Into<ElementId>, text: SharedString) -> Copy {
        Copy { theme: *t, id: id.into(), text }
    }
}

impl RenderOnce for Copy {
    fn render(self, window: &mut Window, cx: &mut App) -> impl IntoElement {
        let copied = window.use_keyed_state(self.id.clone(), cx, |_, _| false);
        let (left, text) = (copied.clone(), self.text);
        let set = |to: bool| move |c: &mut bool, cx: &mut gpui::Context<bool>| {
            if std::mem::replace(c, to) != to {
                cx.notify();
            }
        };
        chip(&self.theme, self.id, if *copied.read(cx) { "Copied" } else { "Copy" })
            .py(px(1.))
            .text_size(px(12.))
            // The conversation would begin to select.
            .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
            .on_hover(move |on, _, cx| {
                if !on {
                    left.update(cx, set(false));
                }
            })
            .on_click(move |_, _, cx| {
                cx.write_to_clipboard(ClipboardItem::new_string(text.to_string()));
                copied.update(cx, set(true));
            })
    }
}

/// If a block of code is changes, "diff" or "diff main.rs", what it is called and the colors of its lines.
pub fn changes<'a>(t: &Theme, name: &'a str, lines: &[&str]) -> Option<(&'a str, Vec<(Range<usize>, HighlightStyle)>)> {
    let (kind, file) = name.split_once(' ').unwrap_or((name, ""));
    if !matches!(kind, "diff" | "patch") {
        return None;
    }
    let (mut marks, mut at) = (vec![], 0);
    for (i, l) in lines.iter().enumerate() {
        // The names of the file before and after stand above its changes, one below the other.
        let names = l.starts_with("--- ") && lines.get(i + 1).is_some_and(|n| n.starts_with("+++ ")) || l.starts_with("+++ ") && i > 0 && lines[i - 1].starts_with("--- ");
        let color = match l.chars().next() {
            Some('+' | '-') if names => t.faint,
            Some('+') => t.ok,
            Some('-') => t.err,
            Some('@') => t.faint,
            _ => t.text,
        };
        if color != t.text {
            marks.push((at..at + l.len(), HighlightStyle { color: Some(color), ..Default::default() }));
        }
        at += l.len() + 1;
    }
    Some((if file.trim().is_empty() { "Changes" } else { file.trim() }, marks))
}
