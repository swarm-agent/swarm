//! What was used, when, and for what.

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, div, px, relative};

use super::parts::{Tip, heading, stat};
use crate::app::App;
use crate::computers::total;
use crate::kit::*;
use crate::swarm::Usage;
use crate::world::{Hour, dollars, short};

impl App {
    pub fn usage(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let today = self.all.used_today(cx);
        let failed = self.all.failed_today(cx);
        let (cost, about) = today.cost();
        let computers = self.all.iter().map(|on| (self.all.name(on, cx), total(on.read(cx).world().month.iter()))).collect();
        let tile = |d: Div| panel(&t).flex_1().min_w_0().px(px(16.)).py(px(13.)).child(d);
        let tiles = div()
            .flex()
            .gap(px(12.))
            .child(tile(stat(&t, "Cost today", cost, about)))
            .child(tile(stat(&t, "Tokens today", short(today.input + today.output), format!("{} written", short(today.output)))))
            .child(tile(stat(&t, "Agents finished today", self.all.finished_today(cx).to_string(), if failed == 0 { "none failed".into() } else { format!("{failed} failed") })));
        let page = col()
            .w_full()
            .min_w_0()
            .max_w(px(840.))
            .gap(px(18.))
            .child(tiles)
            .children(self.all_in_use(cx))
            .child(panel(&t).p(px(16.)).gap(px(12.)).child(heading(&t, "Cost by hour, last 24 hours")).child(chart(&t, &self.all.hours(cx))))
            .when(self.all.is_mixed(cx), |d| d.child(panel(&t).p(px(16.)).gap(px(12.)).child(heading(&t, "Cost by computer, last 30 days")).child(lines(&t, computers))))
            .child(panel(&t).p(px(16.)).gap(px(12.)).child(heading(&t, "Cost by project, last 30 days")).child(lines(&t, self.by_project(cx))))
            .child(small(&t, "Costs are list prices. What your plan covers is not on a bill."));
        div().id("usage").size_full().overflow_y_scroll().child(row().justify_center().px(px(28.)).py(px(24.)).child(page)).into_any_element()
    }

    /// A project is what one computer calls so. Talking to an Orchestrator and voice belong
    /// to none.
    fn by_project(&self, cx: &Context<Self>) -> Vec<(String, Usage)> {
        let mut list: Vec<(String, Usage)> = vec![];
        let (mut leads, mut removed, mut voice) = (Usage::default(), Usage::default(), Usage::default());
        for on in self.all.iter() {
            let w = on.read(cx).world();
            let from = list.len();
            for u in &w.month {
                let id = u.group.get("project").map_or("", String::as_str);
                match w.project(id) {
                    _ if u.group.get("kind").is_some_and(|k| k == "voice") => voice.add(u),
                    Some(p) => {
                        let name = self.all.label(on, cx).map_or(p.name.clone(), |c| format!("{} · {c}", p.name));
                        // Its agents and its chats are one line.
                        match list[from..].iter_mut().find(|(n, _)| *n == name) {
                            Some((_, all)) => all.add(u),
                            None => list.push((name, u.clone())),
                        }
                    }
                    None if id.is_empty() => leads.add(u),
                    None => removed.add(u),
                }
            }
        }
        list.extend([("Threads and companion".to_string(), leads), ("Removed projects".to_string(), removed), ("Voice".to_string(), voice)]);
        list
    }
}

/// One line for each, the most expensive first.
fn lines(t: &Theme, mut list: Vec<(String, Usage)>) -> Div {
    list.retain(|(_, u)| u.input + u.output > 0 || u.steps > 0);
    list.sort_by_key(|(_, u)| -u.cost_nanos);
    let Some(most) = list.first().map(|(_, u)| u.cost_nanos.max(1) as f32) else { return small(t, "Nothing used yet.") };
    col().gap(px(9.)).children(list.into_iter().map(|(name, u)| {
        // Some who hear or speak count no tokens, and some prices are not known.
        let much = if u.input + u.output > 0 { format!("{} tokens", short(u.input + u.output)) } else { count(u.steps as usize, "time") };
        let cost = if u.cost_nanos == 0 && u.unpriced > 0 { "no price".into() } else { dollars(u.cost_nanos) };
        row()
            .gap(px(14.))
            .child(div().flex().flex_none().w(px(160.)).child(cut(14., name)))
            .child(div().flex().flex_1().h(px(10.)).child(div().h_full().rounded_r(t.round(4.)).bg(t.accent).w(relative((u.cost_nanos as f32 / most).max(0.004)))))
            .child(small(t, much).flex_none().w(px(100.)).text_right())
            .child(div().flex_none().w(px(84.)).text_right().text_size(px(14.)).child(cost))
    }))
}

/// One bar for each hour. The highest one has its number; the others say it under the mouse.
fn chart(t: &Theme, hours: &[Hour]) -> Div {
    let t = *t;
    let most = hours.iter().map(|h| h.used.cost_nanos).max().unwrap_or(0);
    if most == 0 {
        return small(&t, "Nothing used yet.");
    }
    let top = hours.iter().position(|h| h.used.cost_nanos == most);
    let bars = hours.iter().enumerate().map(|(i, h)| {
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
    let names = hours.iter().enumerate().map(|(i, h)| div().flex_1().min_w_0().child(if i % 6 == 0 { small(&t, h.name.clone()).whitespace_nowrap() } else { div() }));
    col().gap(px(5.)).child(row().h(px(120.)).items_end().gap(px(2.)).border_b_1().border_color(t.line).children(bars)).child(row().gap(px(2.)).children(names))
}
