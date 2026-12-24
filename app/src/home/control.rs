//! Version 4: numbers first. What runs, what it uses and where, on one page.

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, div, px, relative};

use super::parts::{Tip, heading, stat};
use crate::app::App;
use crate::kit::*;
use crate::world::{State, World, dollars, short};

impl App {
    pub fn control_side(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let w = self.swarm.read(cx).world();
        let list = col()
            .gap(px(1.))
            .child(heading(&t, if w.machines.len() == 1 { "Computer" } else { "Computers" }).px(px(10.)).pt(px(4.)).pb(px(8.)))
            .child(self.machines(cx).px(px(10.)))
            .child(heading(&t, "Threads").px(px(10.)).pt(px(22.)).pb(px(4.)))
            .children(w.threads().into_iter().enumerate().map(|(i, x)| self.thread_row(i, x, cx)));
        let (cost, about) = w.cost();
        let foot = row().justify_between().child(small(&t, format!("{cost} today"))).child(small(&t, about));
        self.side(280., self.side_top(cx), list, foot)
    }

    pub fn control_start(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let w = self.swarm.read(cx).world();
        let working = w.agents(|a| a.state() == State::Working);
        let failed = w.agents(|a| a.state() == State::Failed).len();
        let (cost, about) = w.cost();
        let tile = |d: Div| panel(&t).flex_1().min_w_0().px(px(16.)).py(px(13.)).child(d);
        let tiles = div()
            .flex()
            .gap(px(12.))
            .child(tile(stat(&t, "Working now", working.len().to_string(), count(w.projects.len(), "project"))))
            .child(tile(stat(&t, "Finished today", w.finished_today().to_string(), if failed == 0 { "none failed".into() } else { format!("{failed} failed in all") })))
            .child(tile(stat(&t, "Tokens today", w.tokens(), format!("{} written", short(w.today.output)))))
            .child(tile(stat(&t, "Cost today", cost, about)));
        let more = working.len().saturating_sub(8);
        let rows = panel(&t)
            .p(px(5.))
            .when(working.is_empty(), |d| d.child(small(&t, "Nothing is running. Agents show up here as soon as you ask for something.").p(px(12.))))
            .children(working.into_iter().take(8).map(|a| self.agent_row("now", a, false, cx)))
            .when(more > 0, |d| d.child(small(&t, format!("and {more} more, in their threads")).px(px(34.)).py(px(6.))));
        let page = col()
            .w_full()
            .min_w_0()
            .max_w(px(840.))
            .gap(px(18.))
            .child(tiles)
            .child(panel(&t).p(px(16.)).gap(px(12.)).child(heading(&t, "Cost by hour, last 24 hours")).child(chart(&t, w)))
            .child(col().gap(px(6.)).child(heading(&t, "Working now")).child(rows));
        col()
            .size_full()
            .child(div().id("start").flex_1().min_h_0().overflow_y_scroll().child(row().justify_center().px(px(28.)).py(px(24.)).child(page)))
            .child(self.foot(840., cx))
            .into_any_element()
    }
}

/// One bar for each hour. The highest one has its number; the others say it under the mouse.
fn chart(t: &Theme, w: &World) -> Div {
    let t = *t;
    let most = w.hours.iter().map(|h| h.used.cost_nanos).max().unwrap_or(0);
    if most == 0 {
        return small(&t, "Nothing used yet.");
    }
    let top = w.hours.iter().position(|h| h.used.cost_nanos == most);
    let bars = w.hours.iter().enumerate().map(|(i, h)| {
        let tip = vec![h.name.clone().into(), dollars(h.used.cost_nanos).into(), format!("{} tokens", short(h.used.input + h.used.output)).into()];
        col()
            .id(("hour", i))
            .flex_1()
            .h_full()
            .justify_end()
            .items_center()
            .hover(move |s| s.bg(t.hover))
            .tooltip(move |_, cx| cx.new(|_| Tip(t, tip.clone())).into())
            .when(Some(i) == top, |d| d.child(small(&t, dollars(most)).whitespace_nowrap()))
            .child(div().w_full().min_w_0().max_w(px(22.)).h(relative(0.8 * h.used.cost_nanos as f32 / most as f32)).when(h.used.cost_nanos > 0, |d| d.min_h(px(2.))).rounded_t(px(4.)).bg(t.accent))
    });
    let names = w.hours.iter().enumerate().map(|(i, h)| div().flex_1().min_w_0().child(if i % 6 == 0 { small(&t, h.name.clone()).whitespace_nowrap() } else { div() }));
    col().gap(px(5.)).child(row().h(px(120.)).items_end().gap(px(2.)).border_b_1().border_color(t.line).children(bars)).child(row().gap(px(2.)).children(names))
}
