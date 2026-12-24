//! Version 6: every agent is a light. Made for hundreds of them: one look says how many
//! work, where, and whether one failed.

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, FontWeight, div, px};

use super::parts::{Tip, sign};
use crate::app::App;
use crate::kit::*;
use crate::swarm::Session;
use crate::world::State;

impl App {
    fn light(&self, place: &'static str, i: usize, x: &Session, size: f32, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let to = x.id.clone();
        let tip = vec![x.name().into(), self.what(x, cx).into()];
        let d = div().id((place, i)).flex_none().size(px(size)).rounded(px(size * 0.28)).cursor_pointer();
        let d = match x.state() {
            State::Working => d.bg(t.accent).when(size > 12., |d| d.shadow(vec![gpui::BoxShadow { color: t.accent.opacity(0.45), offset: gpui::point(px(0.), px(0.)), blur_radius: px(9.), spread_radius: px(0.) }])),
            State::Done => d.bg(t.accent.opacity(0.22)),
            State::Stopped => d.border_1().border_color(t.strong),
            // Not only another color: it has a sign, or a frame where that is too small.
            State::Failed if size > 12. => d.flex().items_center().justify_center().border_2().border_color(t.err).text_color(t.err).text_size(px(12.)).font_weight(FontWeight::BOLD).child("!"),
            State::Failed => d.border_2().border_color(t.err),
        };
        d.hover(move |s| s.bg(t.text)).tooltip(move |_, cx| cx.new(|_| Tip(t, tip.clone())).into()).on_click(cx.listener(move |a, _, window, cx| a.open(&to, window, cx))).into_any_element()
    }

    pub fn lights_side(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let w = self.swarm.read(cx).world();
        let mut list = col().gap(px(1.));
        for (i, x) in w.threads().into_iter().enumerate() {
            let agents = w.agents(|a| a.chat == x.id);
            let on = self.swarm.read(cx).open == x.id;
            list = list.child(self.thread_row(i, x, cx)).when(!agents.is_empty(), |d| {
                let place = ["l0", "l1", "l2", "l3", "l4", "l5", "l6", "l7", "l8", "l9"].get(i).copied();
                d.children(place.map(|p| div().flex().flex_wrap().gap(px(3.)).px(px(10.)).pb(px(8.)).when(!on, |d| d.opacity(0.9)).children(agents.iter().take(66).enumerate().map(|(n, a)| self.light(p, n, a, 8., cx)))))
            });
        }
        let foot = self.machines(cx).child(row().justify_between().child(small(&t, "Today")).child(small(&t, w.cost().0)));
        self.side(270., self.side_top(cx), list, foot)
    }

    pub fn lights_start(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let w = self.swarm.read(cx).world();
        let all = w.agents(|_| true);
        let n = |s: State| all.iter().filter(|a| a.state() == s).count();
        let mark = |s: State, d: Div| row().gap(px(7.)).child(d).child(small(&t, format!("{} {}", n(s), s.word().to_lowercase())).text_color(t.muted));
        let square = || div().size(px(12.)).rounded(px(3.));
        let legend = row()
            .gap(px(18.))
            .child(mark(State::Working, square().bg(t.accent)))
            .child(mark(State::Done, square().bg(t.accent.opacity(0.22))))
            .when(n(State::Failed) > 0, |d| d.child(mark(State::Failed, sign(&t, State::Failed))))
            .when(n(State::Stopped) > 0, |d| d.child(mark(State::Stopped, square().border_1().border_color(t.strong))));
        let fields = w.projects.iter().enumerate().map(|(i, p)| {
            let mine = w.agents(|a| a.project == p.id);
            let place = ["f0", "f1", "f2", "f3", "f4", "f5", "f6", "f7", "f8", "f9", "fa", "fb"].get(i).copied().unwrap_or("fz");
            let empty = mine.is_empty();
            col()
                .gap(px(8.))
                .child(row().gap(px(10.)).child(self.about(link(&t, ("field", i), p.name.clone()).px(px(0.)).text_size(px(15.)).font_weight(FontWeight::BOLD).text_color(t.text), i, cx)).child(small(&t, if empty { String::new() } else { mine.len().to_string() })))
                .child(if empty {
                    // An unlit light: this is where the first one will be.
                    div().flex().child(div().size(px(20.)).rounded(px(5.6)).border_1().border_color(t.line))
                } else {
                    div().flex().flex_wrap().gap(px(6.)).children(mine.iter().take(300).enumerate().map(|(n, a)| self.light(place, n, a, 20., cx)))
                })
        });
        let page = col()
            .w_full()
            .min_w_0()
            .max_w(px(720.))
            .gap(px(24.))
            .child(col().gap(px(6.)).child(title(&t, self.now_line(cx).trim_end_matches('.').to_string())).child(if all.is_empty() { body(&t, "Every agent you start becomes a light here, beside its project.") } else { legend }))
            .children(fields);
        col()
            .size_full()
            .child(div().id("start").flex_1().min_h_0().overflow_y_scroll().child(row().justify_center().px(px(28.)).py(px(36.)).child(page)))
            .child(self.foot(720., cx))
            .into_any_element()
    }
}
