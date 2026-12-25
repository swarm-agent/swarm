//! What the person can choose. Everything has a good value without it, and only what
//! Swarm really does is here.

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, FontWeight, SharedString, Stateful, div, px};

use crate::app::App;
use crate::kit::*;
use crate::state::Role;

impl App {
    pub fn settings(&self, cx: &Context<Self>) -> AnyElement {
        let (refused, here) = (self.swarm.read(cx).refused.clone(), self.swarm.read(cx).place.server.is_none());
        let page = col()
            .w_full()
            .min_w_0()
            .max_w(px(720.))
            .gap(px(26.))
            .when(!refused.is_empty(), |d| d.child(small(&self.theme, refused).text_color(self.theme.err)))
            .child(self.part("Models", "For new threads and new agents. What runs now keeps its model.", col().gap(px(8.)).child(self.role(Role::Orchestrator, cx)).child(self.role(Role::Agents, cx))))
            .child(self.part("Commands of agents", format!("They run on {}, as you. A change counts at once, also for what waits now.", self.swarm.read(cx).place.computer()), self.permissions(cx)))
            .child(self.part("Connected", "", self.connect(false, cx)))
            .child(self.part("Projects", "To add or change one, just tell the Orchestrator.", self.projects(cx)))
            .child(self.part("What Swarm knows about you", "Say \u{201c}remember that…\u{201d} in any thread, and every thread knows it.", self.memory(cx)))
            .when(!self.trial && here, |d| d.child(self.part("Start with the computer", "So automations and unfinished work go on without opening this window.", self.starts(cx))))
            .child(self.part("Look", "", self.colors(cx)));
        div().id("settings").size_full().overflow_y_scroll().child(row().justify_center().px(px(28.)).py(px(26.)).child(page)).into_any_element()
    }

    fn part(&self, name: &'static str, about: impl Into<SharedString>, what: Div) -> Div {
        let (t, about) = (self.theme, about.into());
        col().gap(px(10.)).child(col().child(div().text_size(px(17.)).line_height(px(24.)).font_weight(FontWeight::BOLD).child(name)).when(!about.is_empty(), |d| d.child(small(&t, about)))).child(what)
    }

    /// One of several values that are all in sight.
    fn choice(&self, id: impl Into<gpui::ElementId>, name: impl Into<SharedString>, on: bool) -> Stateful<Div> {
        let t = self.theme;
        link(&t, id, name).px(px(11.)).border_1().map(|d| if on { d.border_color(t.accent).bg(t.accent.opacity(0.14)).text_color(t.text) } else { d.border_color(t.line) })
    }

    fn role(&self, role: Role, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let (now, about) = s.agent(role);
        let (name, what, n) = match role {
            Role::Orchestrator => ("Orchestrator", "Talks to you and hands out the work", 0),
            Role::Agents => ("Agents", "Do the work", 1),
        };
        let open = self.picking == Some(role);
        let efforts = s.model(&now.model).map(|m| m.efforts.clone()).unwrap_or_default();
        let models = s.providers.values().flat_map(|p| &p.models);
        let pick = now.effort.clone();
        panel(&t)
            .p(px(16.))
            .gap(px(12.))
            .child(
                row()
                    .gap(px(12.))
                    .child(col().flex_1().min_w_0().child(div().text_size(px(15.)).font_weight(FontWeight::BOLD).child(name)).child(small(&t, what)))
                    .child(small(&t, about))
                    .child(
                        self.choice(("model", n), format!("{}  {}", s.model_name(&now.model), if open { "▴" } else { "▾" }), open).text_color(t.text).on_click(cx.listener(move |a, _, _, cx| {
                            a.picking = if a.picking == Some(role) { None } else { Some(role) };
                            cx.notify();
                        })),
                    ),
            )
            .when(open, |d| {
                d.child(div().flex().flex_wrap().gap(px(6.)).children(models.enumerate().map(|(i, m)| {
                    let id = m.id.clone();
                    self.choice(("pick", n * 1000 + i), m.name.clone(), m.id == now.model).on_click(cx.listener(move |a, _, _, cx| {
                        a.picking = None;
                        a.swarm.update(cx, |s, cx| s.choose_model(role, &id, cx));
                    }))
                })))
            })
            .when(!efforts.is_empty(), |d| {
                d.child(row().gap(px(6.)).child(small(&t, "Thinking").pr(px(6.))).children(efforts.into_iter().enumerate().map(|(i, e)| {
                    let to = e.clone();
                    self.choice(("effort", n * 100 + i), e.clone(), e == pick).on_click(cx.listener(move |a, _, _, cx| a.swarm.update(cx, |s, cx| s.choose_effort(role, &to, cx))))
                })))
            })
    }

    fn projects(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let real = s.example.is_none();
        let list = &s.world().projects;
        let line = list.iter().enumerate().map(|(i, p)| {
            let sure = self.removing.as_ref() == Some(&p.id);
            let (ask, yes) = (p.id.clone(), p.id.clone());
            row()
                .px(px(16.))
                .py(px(10.))
                .gap(px(12.))
                .when(i > 0, |d| d.border_t_1().border_color(t.line))
                .child(
                    col()
                        .flex_1()
                        .min_w_0()
                        .child(div().text_size(px(14.5)).child(p.name.clone()))
                        .child(div().text_size(px(12.)).line_height(px(18.)).font_family(MONO).text_color(t.faint).child(p.folders.iter().map(|f| s.tidy(f)).collect::<Vec<_>>().join("   "))),
                )
                .when(real && !sure, |d| {
                    d.child(link(&t, ("remove", i), "Remove").on_click(cx.listener(move |a, _, _, cx| {
                        a.removing = Some(ask.clone());
                        cx.notify();
                    })))
                })
                .when(real && sure, |d| {
                    d.child(small(&t, "Your files stay."))
                        .child(link(&t, ("sure", i), "Remove it").text_color(t.err).on_click(cx.listener(move |a, _, _, cx| {
                            a.removing = None;
                            a.swarm.update(cx, |s, cx| s.remove_project(&yes, cx));
                        })))
                        .child(link(&t, ("keep", i), "Keep").on_click(cx.listener(|a, _, _, cx| {
                            a.removing = None;
                            cx.notify();
                        })))
                })
        });
        panel(&t).when(list.is_empty(), |d| d.child(small(&t, "None yet.").p(px(16.)))).children(line)
    }

    fn memory(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let notes = self.swarm.read(cx).remembered();
        let empty = notes.is_empty();
        panel(&t).when(empty, |d| d.child(small(&t, "Nothing yet.").p(px(16.)))).children(notes.into_iter().enumerate().map(|(i, note)| {
            let gone = note.clone();
            row()
                .px(px(16.))
                .py(px(9.))
                .gap(px(12.))
                .when(i > 0, |d| d.border_t_1().border_color(t.line))
                .child(div().flex_1().min_w_0().text_size(px(14.)).line_height(px(20.)).child(note))
                .child(link(&t, ("forget", i), "Forget").on_click(cx.listener(move |a, _, _, cx| a.swarm.update(cx, |s, cx| s.forget(&gone, cx)))))
        }))
    }

    fn starts(&self, cx: &Context<Self>) -> Div {
        let now = self.swarm.read(cx).starts;
        row().gap(px(6.)).children([("On", true), ("Off", false)].map(|(name, to)| self.choice(name, name, now == Some(to)).on_click(cx.listener(move |a, _, _, cx| a.start_with_computer(Some(to), cx)))))
    }

    fn colors(&self, cx: &Context<Self>) -> Div {
        let light = self.swarm.read(cx).look().light;
        row().gap(px(6.)).children([("Dark", false), ("Light", true)].map(|(name, to)| self.choice(name, name, light == to).on_click(cx.listener(move |a, _, _, cx| a.swarm.update(cx, |s, cx| s.set_look(|l| l.light = to, cx))))))
    }
}
