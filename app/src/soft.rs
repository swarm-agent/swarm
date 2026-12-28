//! Text that does not all fit: it ends in "…" after two lines, or runs out softly where one can scroll on.

use gpui::prelude::*;
use gpui::{App, Bounds, Div, Font, LineFragment, Pixels, ScrollHandle, canvas, div, fill, linear_color_stop, linear_gradient, point, px, size};

use crate::theme::Theme;

/// So much of what goes on above or below is half in sight.
const SOFT: Pixels = px(24.);

/// Text that wraps and is shown whole.
pub fn whole(size: f32, text: &str) -> Div {
    div().w_full().min_w_0().text_size(px(size)).line_height(px(size + 6.)).child(text.to_string())
}

/// At most two lines, and "…" if there is more. GPUI 0.2.2 cuts by the width of all lines together, without what is
/// free at the end of the first one, so its "…" can be out of sight.
pub fn two_lines(size: f32, text: &str, font: Font, width: Pixels, cx: &App) -> Div {
    let text = text.split_whitespace().collect::<Vec<_>>().join(" ");
    let width = width - px(2.); // letters side by side can be a little wider than each alone
    let mut wrapper = cx.text_system().line_wrapper(font, px(size));
    let ends: Vec<_> = wrapper.wrap_line(&[LineFragment::text(&text)], width).take(2).map(|end| end.ix).collect();
    let text = match ends[..] {
        [first, _] => format!("{}{}", &text[..first], wrapper.truncate_line(text[first..].to_string().into(), width, "…", &mut Vec::new())),
        _ => text,
    };
    whole(size, &text).line_clamp(2)
}

/// Goes over what scrolls, in a part that is `relative` and as large as that: it runs out into the color of the card,
/// above and below, but only where there is more.
pub fn soft_ends(t: &Theme, scroll: &ScrollHandle) -> impl IntoElement + use<> {
    let (card, scroll) = (t.card, scroll.clone());
    canvas(
        |_, _, _| {},
        move |at, _, window, _| {
            let above = -scroll.offset().y;
            let below = scroll.max_offset().height - above;
            let mut soft = |top: Pixels, angle: f32| {
                let to = Bounds::new(point(at.left(), top), size(at.size.width, SOFT));
                window.paint_quad(fill(to, linear_gradient(angle, linear_color_stop(card, 0.), linear_color_stop(card.opacity(0.), 1.))));
            };
            if above > px(1.) {
                soft(at.top(), 180.);
            }
            if below > px(1.) {
                soft(at.bottom() - SOFT, 0.);
            }
        },
    )
    .absolute()
    .top_0()
    .left_0()
    .size_full()
}
