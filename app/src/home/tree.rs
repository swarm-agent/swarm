//! Version 2: every thread has its agents under it, so all that goes on is in one list.

use gpui::prelude::*;
use gpui::{AnyElement, Context, FontWeight, div, px};

use crate::app::App;
use crate::kit::*;
use crate::world::State;

/// How many agents of a thread are listed before the rest is a number.
const SOME: usize = 5;

impl App {
    pub fn tree_side(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let w = self.swarm.read(cx).world();
        let mut list = col().gap(px(1.));
        for (i, x) in w.threads().into_iter().enumerate() {
            list = list.child(self.thread_row(i, x, cx));
            let agents = w.agents(|a| a.chat == x.id);
            let working = agents.iter().filter(|a| a.state() == State::Working).count();
            let all = self.unfolded.contains(&x.id);
            // Those that work are what matters; a finished thread is one line.
            let show = if all { agents.len() } else { working.min(SOME) };
            if agents.is_empty() {
                continue;
            }
            let rest = agents.len() - show;
            let label = match (all, show) {
                (true, _) => "Show less".to_string(),
                (_, 0) => count(rest, "agent"),
                _ => format!("{rest} more"),
            };
            let id = x.id.clone();
            list = list.child(
                col()
                    .ml(px(16.))
                    .pl(px(4.))
                    .mb(px(6.))
                    .border_l_1()
                    .border_color(t.line)
                    .children(agents.into_iter().take(show).map(|a| self.agent_row("tree", a, true, cx)))
                    .when(all || rest > 0, |d| d.child(link(&t, ("rest", i), label).ml(px(24.)).on_click(cx.listener(move |a, _, _, cx| a.unfold(&id, cx))))),
            );
        }
        let (cost, _) = w.cost();
        let foot = self.machines(cx).child(row().justify_between().child(small(&t, format!("{} working", w.working(|_| true)))).child(small(&t, format!("{cost} today"))));
        self.side(300., self.side_top(cx), list, foot)
    }

    pub fn tree_start(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let w = self.swarm.read(cx).world();
        let ended = w.agents(|a| a.state() != State::Working);
        let mut page = col().w_full().min_w_0().max_w(px(720.)).gap(px(18.)).child(col().gap(px(6.)).child(title(&t, "Ready when you are")).child(body(&t, self.now_line(cx))));
        if ended.is_empty() {
            page = page.children(w.projects.iter().take(6).map(|p| {
                col().child(div().text_size(px(15.)).font_weight(FontWeight::BOLD).child(p.name.clone())).child(small(&t, p.about.clone()))
            }));
        } else {
            page = page.child(col().gap(px(6.)).child(super::parts::heading(&t, "Finished last")).child(panel(&t).p(px(5.)).children(ended.into_iter().take(6).map(|a| self.agent_row("ended", a, false, cx)))));
        }
        col()
            .size_full()
            .child(div().id("start").flex_1().min_h_0().overflow_y_scroll().child(col().items_center().px(px(28.)).pt(px(32.)).pb(px(20.)).child(page.child(self.project_chips(cx)))))
            .child(self.foot(720., cx))
            .into_any_element()
    }
}
