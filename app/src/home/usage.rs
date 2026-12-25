//! What was used, when, and for what.

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, div, px, relative};

use super::parts::{Tip, heading, stat};
use crate::app::App;
use crate::kit::*;
use crate::world::{State, World, dollars, short};

impl App {
    pub fn usage(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let w = self.swarm.read(cx).world();
        let failed = w.agents(|a| a.state() == State::Failed).len();
        let (cost, about) = w.cost();
        let tile = |d: Div| panel(&t).flex_1().min_w_0().px(px(16.)).py(px(13.)).child(d);
        let tiles = div()
            .flex()
            .gap(px(12.))
            .child(tile(stat(&t, "Cost today", cost, about)))
            .child(tile(stat(&t, "Tokens today", w.tokens(), format!("{} written", short(w.today.output)))))
            .child(tile(stat(&t, "Agents finished today", w.finished_today().to_string(), if failed == 0 { "none failed".into() } else { format!("{failed} failed in all") })));
        let page = col()
            .w_full()
            .min_w_0()
            .max_w(px(840.))
            .gap(px(18.))
            .child(tiles)
            .child(panel(&t).p(px(16.)).gap(px(12.)).child(heading(&t, "Cost by hour, last 24 hours")).child(chart(&t, w)))
            .child(panel(&t).p(px(16.)).gap(px(12.)).child(heading(&t, "Cost by project, last 30 days")).child(projects(&t, w)))
            .child(small(&t, "Costs are list prices. What your plan covers is not on a bill."));
        div().id("usage").size_full().overflow_y_scroll().child(row().justify_center().px(px(28.)).py(px(24.)).child(page)).into_any_element()
    }
}

/// One line for each project, the most expensive first. Talking to the Orchestrator belongs
/// to no project.
fn projects(t: &Theme, w: &World) -> Div {
    let mut list: Vec<_> = w.month.iter().filter(|u| u.input + u.output > 0).collect();
    if list.is_empty() {
        return small(t, "Nothing used yet.");
    }
    list.sort_by_key(|u| -u.cost_nanos);
    let most = list[0].cost_nanos.max(1) as f32;
    col().gap(px(9.)).children(list.into_iter().map(|u| {
        let id = u.group.get("project").map_or("", String::as_str);
        let name = match w.project(id) {
            Some(p) => p.name.clone(),
            None if id.is_empty() => "Orchestrator".into(),
            None => "A removed project".into(),
        };
        row()
            .gap(px(14.))
            .child(div().flex().flex_none().w(px(160.)).child(cut(14., name)))
            .child(div().flex().flex_1().h(px(10.)).child(div().h_full().rounded_r(t.round(4.)).bg(t.accent).w(relative((u.cost_nanos as f32 / most).max(0.004)))))
            .child(small(t, format!("{} tokens", short(u.input + u.output))).flex_none().w(px(100.)).text_right())
            .child(div().flex_none().w(px(84.)).text_right().text_size(px(14.)).child(dollars(u.cost_nanos)))
    }))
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
            .child(div().w_full().min_w_0().max_w(px(22.)).h(relative(0.8 * h.used.cost_nanos as f32 / most as f32)).when(h.used.cost_nanos > 0, |d| d.min_h(px(2.))).rounded_t(t.round(4.)).bg(t.accent))
    });
    let names = w.hours.iter().enumerate().map(|(i, h)| div().flex_1().min_w_0().child(if i % 6 == 0 { small(&t, h.name.clone()).whitespace_nowrap() } else { div() }));
    col().gap(px(5.)).child(row().h(px(120.)).items_end().gap(px(2.)).border_b_1().border_color(t.line).children(bars)).child(row().gap(px(2.)).children(names))
}
