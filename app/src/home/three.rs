//! Version 5: threads on the left, the thread in the middle, and its agents always on
//! the right.

use gpui::prelude::*;
use gpui::{AnyElement, Context, div, px};

use super::parts::heading;
use crate::app::App;
use crate::kit::*;
use crate::world::State;

impl App {
    pub fn three_side(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let w = self.swarm.read(cx).world();
        let list = col().gap(px(1.)).children(w.threads().into_iter().enumerate().map(|(i, x)| self.thread_row(i, x, cx)));
        let foot = row().justify_between().child(small(&t, count(w.projects.len(), "project"))).child(small(&t, format!("{} today", w.cost().0)));
        self.side(230., self.side_top(cx), list, foot)
    }

    pub fn three_start(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        col()
            .size_full()
            .child(
                col().flex_1().min_h_0().items_center().justify_center().gap(px(12.)).px(px(28.)).child(mark(42.)).child(title(&t, "Ready").text_size(px(24.))).child(body(&t, self.now_line(cx))).child(div().pt(px(8.)).child(self.project_chips(cx).justify_center())),
            )
            .child(self.foot(720., cx))
            .into_any_element()
    }

    pub fn three_right(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let w = s.world();
        // With a thread open its agents, also when one of them is open; if not, all.
        let of = w.session(&s.open).map(|x| if x.is_agent() { x.chat.clone() } else { x.id.clone() });
        let agents = w.agents(|a| of.as_ref().is_none_or(|c| *c == a.chat));
        let working = agents.iter().filter(|a| a.state() == State::Working).count();
        let more = agents.len().saturating_sub(40);
        let (cost, about) = w.cost();
        let head = |text: &'static str, side: String| row().px(px(18.)).justify_between().child(heading(&t, text)).child(small(&t, side));
        col()
            .flex_none()
            .w(px(290.))
            .h_full()
            .py(px(16.))
            .gap(px(8.))
            .bg(t.panel)
            .border_l_1()
            .border_color(t.line)
            .child(head(if of.is_some() { "Agents of this thread" } else { "Agents" }, if agents.is_empty() { String::new() } else { format!("{working} of {} working", agents.len()) }))
            .child(
                div().id("agents").flex_1().min_h_0().overflow_y_scroll().px(px(8.)).child(
                    col()
                        .when(agents.is_empty(), |d| d.child(small(&t, "Agents show up here when you ask for something.").px(px(10.))))
                        .children(agents.into_iter().take(40).map(|a| self.agent_row("right", a, true, cx).tooltip({
                            let tip = vec![a.name().into(), self.what(a, cx).into()];
                            move |_, cx| cx.new(|_| super::parts::Tip(t, tip.clone())).into()
                        })))
                        .when(more > 0, |d| d.child(small(&t, format!("and {more} more")).px(px(34.)))),
                ),
            )
            .child(col().px(px(18.)).pt(px(14.)).gap(px(14.)).border_t_1().border_color(t.line).child(self.machines(cx)).child(
                col().gap(px(2.)).child(row().justify_between().child(small(&t, "Tokens today")).child(div().text_size(px(14.)).child(w.tokens()))).child(row().justify_between().child(small(&t, "Cost today")).child(div().text_size(px(14.)).child(cost))).child(small(&t, about)),
            ))
            .into_any_element()
    }
}
