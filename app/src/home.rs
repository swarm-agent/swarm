//! After the first start: the chat, with the projects and the tasks beside it.

use gpui::prelude::*;
use gpui::{Context, FontWeight, div, px};

use crate::app::App;
use crate::kit::*;

impl App {
    pub fn home(&mut self, cx: &mut Context<Self>) -> impl IntoElement {
        let t = self.theme;
        self.input.update(cx, |i, _| i.set_placeholder("Say what you want done"));
        let chat = self.transcript(false, cx);
        let composer = self.composer(true, cx);
        let s = self.swarm.read(cx);
        let head = |text: &'static str| small(&t, text).px(px(10.)).pb(px(6.)).font_weight(FontWeight::BOLD);
        let mut side = col().id("side").flex_none().w(px(250.)).h_full().p(px(14.)).bg(t.panel).border_r_1().border_color(t.line).overflow_y_scroll().child(head("Projects"));
        for p in &s.projects {
            side = side.child(
                col().px(px(10.)).py(px(8.)).child(div().text_size(px(15.)).font_weight(FontWeight::BOLD).child(p.name.clone())).when(!p.about.is_empty(), |d| d.child(small(&t, p.about.clone()))),
            );
        }
        if !s.tasks.is_empty() {
            side = side.child(head("Agents").pt(px(18.)));
        }
        for x in &s.tasks {
            let now = match x.status.as_str() {
                "running" => "working",
                _ if !x.error.is_empty() => "failed",
                _ => "done",
            };
            side = side.child(col().px(px(10.)).py(px(8.)).child(div().text_size(px(14.)).child(x.title.clone())).child(small(&t, now)));
        }
        let ready = format!("{} ready. Say what you want done, in any of them.", count(s.projects.len(), "project").replacen("1 project", "Your project is", 1));
        let ready = if s.projects.len() > 1 { ready.replacen(" ready", " are ready", 1) } else { ready };
        row().size_full().items_start().child(side).child(
            col()
                .flex_1()
                .min_w_0()
                .h_full()
                .child(div().id("chat").flex_1().min_h_0().overflow_y_scroll().track_scroll(&self.scroll).child(
                    row().justify_center().px(px(28.)).py(px(28.)).child(col().w_full().max_w(px(720.)).gap(px(20.)).child(chat).when(self.fresh, |d| {
                        d.child(row().gap(px(10.)).child(div().text_color(t.ok).child("✓")).child(body(&t, ready)))
                    })),
                ))
                .child(row().flex_none().justify_center().px(px(28.)).pb(px(20.)).child(div().w_full().max_w(px(720.)).child(composer))),
        )
    }
}
