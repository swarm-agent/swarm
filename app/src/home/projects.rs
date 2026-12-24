//! Version 3: sorted by project. For who thinks "what goes on in the shop?" first.

use gpui::prelude::*;
use gpui::{AnyElement, Context, FontWeight, div, px};

use super::parts::{heading, sign};
use crate::app::App;
use crate::kit::*;
use crate::world::State;

impl App {
    pub fn projects_side(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let w = self.swarm.read(cx).world();
        let mut list = col().gap(px(1.)).child(heading(&t, "Threads").px(px(10.)).pt(px(4.)).pb(px(4.)));
        list = list.children(w.threads().into_iter().take(6).enumerate().map(|(i, x)| self.thread_row(i, x, cx)));
        list = list.child(heading(&t, "Projects").px(px(10.)).pt(px(16.)).pb(px(4.)));
        for (i, p) in w.projects.iter().enumerate() {
            let agents = w.agents(|a| a.project == p.id);
            let working = w.working(|a| a.project == p.id);
            let open = self.unfolded.contains(&p.id);
            let id = p.id.clone();
            list = list.child(
                row()
                    .id(("project", i))
                    .px(px(10.))
                    .py(px(7.))
                    .gap(px(8.))
                    .rounded(px(8.))
                    .cursor_pointer()
                    .hover(move |s| s.bg(t.hover))
                    .on_click(cx.listener(move |a, _, _, cx| a.unfold(&id, cx)))
                    .child(small(&t, if open { "▾" } else { "▸" }).w(px(12.)))
                    .child(cut(14.5, p.name.clone()))
                    .map(|d| if working > 0 { d.child(small(&t, working.to_string()).text_color(t.muted)).child(sign(&t, State::Working)) } else { d.child(small(&t, agents.len().to_string())) }),
            );
            if open {
                let more = agents.len().saturating_sub(12);
                let empty = agents.is_empty();
                list = list.child(
                    col()
                        .ml(px(16.))
                        .children(agents.into_iter().take(12).map(|a| self.agent_row("in", a, true, cx)))
                        .when(more > 0, |d| d.child(small(&t, format!("and {more} more")).px(px(34.))))
                        .when(empty, |d| d.child(small(&t, "No agents yet").px(px(14.)))),
                );
            }
        }
        let foot = col().gap(px(8.)).children(w.machines.iter().map(|m| self.machine_name(m, cx)));
        self.side(270., self.side_top(cx), list, foot)
    }

    pub fn projects_start(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let w = self.swarm.read(cx).world();
        let cards = w.projects.iter().enumerate().map(|(i, p)| {
            let (all, on) = (w.agents(|a| a.project == p.id), w.working(|a| a.project == p.id));
            let last = all.iter().map(|a| a.updated).max();
            let state = match (on, last) {
                (0, None) => "Nothing done here yet".to_string(),
                (0, Some(at)) => format!("{} finished, the last {}", count(all.len(), "agent"), ago(at)),
                (n, _) => format!("{} working", count(n, "agent")),
            };
            self.about(
                panel(&t)
                    .id(("card", i))
                    .w(px(352.))
                    .p(px(18.))
                    .gap(px(6.))
                    .cursor_pointer()
                    .hover(move |s| s.border_color(t.accent))
                    .child(div().text_size(px(17.)).font_weight(FontWeight::BOLD).child(p.name.clone()))
                    .child(body(&t, p.about.clone()).flex_1().text_size(px(14.)).line_height(px(20.)))
                    .child(div().text_size(px(12.)).line_height(px(18.)).font_family(MONO).text_color(t.faint).truncate().child(p.folders.iter().map(|f| f.rsplit('/').next().unwrap_or(f)).collect::<Vec<_>>().join("  ")))
                    .child(row().pt(px(6.)).gap(px(8.)).when(on > 0, |d| d.child(sign(&t, State::Working))).child(small(&t, state).text_color(if on > 0 { t.text } else { t.faint }))),
                i,
                cx,
            )
        });
        col()
            .size_full()
            .child(
                div().id("start").flex_1().min_h_0().overflow_y_scroll().child(
                    row().justify_center().px(px(28.)).py(px(36.)).child(
                        col().w_full().min_w_0().max_w(px(720.)).gap(px(20.)).child(col().gap(px(6.)).child(title(&t, "Where do we start?")).child(body(&t, "Pick a project, or just say what you want."))).child(div().flex().flex_wrap().gap(px(14.)).children(cards)),
                    ),
                ),
            )
            .child(self.foot(720., cx))
            .into_any_element()
    }
}
