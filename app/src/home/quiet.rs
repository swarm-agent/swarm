//! Version 1: as little as possible. The threads, and one box in the middle.

use gpui::prelude::*;
use gpui::{AnyElement, Context, div, px};

use crate::app::App;
use crate::kit::*;
use crate::state::now;
use crate::world::clock;

impl App {
    pub fn quiet_side(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let w = self.swarm.read(cx).world();
        let midnight = clock(now()).1;
        let mut list = col().gap(px(1.));
        let mut last = "";
        for (i, x) in w.threads().into_iter().enumerate() {
            let day = if x.updated >= midnight { "Today" } else { "Earlier" };
            if day != last {
                list = list.child(super::parts::heading(&t, day).px(px(10.)).pt(px(12.)).pb(px(4.)));
                last = day;
            }
            list = list.child(self.thread_row(i, x, cx));
        }
        let n = w.working(|_| true);
        let foot = col()
            .gap(px(4.))
            .children(w.machines.iter().map(|m| self.machine_name(m, cx)))
            .child(row().justify_between().child(small(&t, if n == 0 { "No agents working".into() } else { format!("{} working", count(n, "agent")) })).child(small(&t, format!("{} today", w.cost().0))));
        self.side(250., self.side_top(cx), list, foot)
    }

    pub fn quiet_start(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        col()
            .size_full()
            .items_center()
            .justify_center()
            .px(px(28.))
            .pb(px(60.))
            .child(
                col()
                    .w_full()
                    .min_w_0()
                    .max_w(px(680.))
                    .gap(px(22.))
                    .child(col().items_center().gap(px(12.)).child(mark(46.)).child(title(&t, "What should we do?")).child(body(&t, self.now_line(cx))))
                    .child(self.write(cx))
                    .child(div().flex().justify_center().child(self.project_chips(cx).justify_center())),
            )
            .into_any_element()
    }
}
