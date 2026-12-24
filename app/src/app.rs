//! The window: which screen it shows, and the box to write in that they share.

use std::collections::HashSet;

use gpui::prelude::*;
use gpui::{Context, Entity, Focusable, ScrollHandle, Window, actions, div, px};

use crate::home::View;
use crate::kit::*;
use crate::state::{Place, Swarm, Told};
use crate::text_input::TextInput;

actions!(app, [Send, New]);

pub struct App {
    pub swarm: Entity<Swarm>,
    pub theme: Theme,
    light: bool,
    pub input: Entity<TextInput>,
    pub scroll: ScrollHandle,
    pub view: View,
    /// The first start is over.
    inside: bool,
    /// Threads or projects whose agents are all shown.
    pub unfolded: HashSet<String>,
    /// With the bar to go through the versions.
    trial: bool,
}

impl App {
    pub fn new(place: Place, view: View, window: &mut Window, cx: &mut Context<Self>) -> App {
        let theme = Theme::dark();
        let trial = place.trial;
        let swarm = cx.new(|cx| Swarm::new(place, cx));
        let input = cx.new(|cx| TextInput::new("", theme.input(), cx));
        cx.observe(&swarm, |a, s, cx| {
            // Who has projects and no open suggestion is not new here, or not any more:
            // projects can also be added by just saying so.
            let s = s.read(cx);
            if !a.inside && s.loaded && !s.world().projects.is_empty() && !s.running && s.cards.iter().all(|c| c.off || c.added) {
                a.enter(cx);
            }
            cx.notify();
        })
        .detach();
        cx.subscribe(&swarm, |a, _, told, cx| {
            match told {
                Told::Chat => a.scroll.scroll_to_bottom(),
                Told::Added if !a.inside => a.enter(cx),
                Told::Added => {}
            }
            cx.notify();
        })
        .detach();
        cx.on_app_quit(|a, cx| {
            a.swarm.update(cx, |s, _| s.end());
            async {}
        })
        .detach();
        window.focus(&input.focus_handle(cx));
        App { swarm, theme, light: false, input, scroll: ScrollHandle::new(), view, inside: false, unfolded: Default::default(), trial }
    }

    pub fn send(&mut self, _: &mut Window, cx: &mut Context<Self>) {
        let s = self.swarm.read(cx);
        if !s.is_ready() || s.example.is_some() || s.sending.is_some() || self.input.read(cx).text().trim().is_empty() {
            return;
        }
        let text = self.input.update(cx, |i, cx| i.take_text(cx));
        self.swarm.update(cx, |s, cx| s.send(text, cx));
    }

    /// Opens a thread or an agent; nothing for a new thread.
    pub fn open(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
        self.swarm.update(cx, |s, cx| s.open(id, cx));
        window.focus(&self.input.focus_handle(cx));
        cx.notify();
    }

    /// Puts the beginning of a message in the box.
    pub fn start_with(&mut self, text: &str, window: &mut Window, cx: &mut Context<Self>) {
        self.input.update(cx, |i, cx| i.set_text(text.to_string(), cx));
        window.focus(&self.input.focus_handle(cx));
        cx.notify();
    }

    pub fn unfold(&mut self, id: &str, cx: &mut Context<Self>) {
        if !self.unfolded.remove(id) {
            self.unfolded.insert(id.to_string());
        }
        cx.notify();
    }

    /// From the first start into the app. If agents work already it stays with them; if
    /// not, everything is ready for the first thing to do.
    fn enter(&mut self, cx: &mut Context<Self>) {
        self.inside = true;
        self.swarm.update(cx, |s, cx| {
            s.first = false;
            if s.world().agents(|a| a.chat == s.open).is_empty() {
                s.open("", cx);
            }
        });
        cx.notify();
    }

    /// Straight into the app, without projects.
    pub fn skip(&self, cx: &Context<Self>) -> impl IntoElement + use<> {
        link(&self.theme, "skip", "Skip for now").on_click(cx.listener(|a, _, _, cx| a.enter(cx)))
    }

    fn again(&mut self, cx: &mut Context<Self>) {
        self.inside = false;
        self.unfolded.clear();
        self.input.update(cx, |i, cx| i.set_text("", cx));
        self.swarm.update(cx, |s, cx| s.restart(cx));
        cx.notify();
    }

    fn turn(&mut self, cx: &mut Context<Self>) {
        self.light = !self.light;
        self.theme = if self.light { Theme::light() } else { Theme::dark() };
        self.input.update(cx, |i, _| i.set_colors(self.theme.input()));
        cx.notify();
    }

    /// Only with --try.
    fn trial_bar(&self, cx: &Context<Self>) -> impl IntoElement + use<> {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let (out, example) = (s.signed_out, s.example.is_some());
        let on = move |d: gpui::Stateful<gpui::Div>| d.bg(t.accent.opacity(0.16)).text_color(t.text);
        let mut bar = row().flex_none().h(px(44.)).px(px(12.)).gap(px(2.)).bg(t.panel).border_t_1().border_color(t.line);
        bar = bar.child(link(&t, "again", "First start").when(!self.inside, on).on_click(cx.listener(|a, _, _, cx| a.again(cx)))).child(small(&t, "|").px(px(4.)));
        for (i, v) in View::ALL.into_iter().enumerate() {
            bar = bar.child(link(&t, ("view", i), format!("{}  {}", i + 1, v.name())).when(self.inside && v == self.view, on).on_click(cx.listener(move |a, _, _, cx| {
                a.view = v;
                if !a.inside {
                    a.enter(cx);
                }
                cx.notify();
            })));
        }
        bar.child(div().flex_1())
            .when(self.inside, |d| {
                d.child(link(&t, "example", if example { "Example: on" } else { "Show a busy example" }).when(example, on).on_click(cx.listener(|a, _, _, cx| {
                    a.unfolded.clear();
                    a.swarm.update(cx, |s, cx| s.show_example(s.example.is_none(), cx));
                })))
            })
            .when(!self.inside, |d| {
                d.child(link(&t, "out", if out { "As signed in" } else { "As not signed in" }).on_click(cx.listener(|a, _, _, cx| {
                    a.swarm.update(cx, |s, _| s.signed_out = !s.signed_out);
                    a.again(cx);
                })))
            })
            .child(link(&t, "light", if self.light { "Dark" } else { "Light" }).on_click(cx.listener(|a, _, _, cx| a.turn(cx))))
    }
}

impl Render for App {
    fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let t = self.theme;
        let screen = if self.inside { self.home(cx).into_any_element() } else { self.onboarding(cx).into_any_element() };
        let trial = self.trial.then(|| self.trial_bar(cx).into_any_element());
        col()
            .size_full()
            .key_context("App")
            .on_action(cx.listener(|a, _: &New, window, cx| {
                if a.inside {
                    a.open("", window, cx);
                }
            }))
            .bg(t.bg)
            .font_family(FONT)
            .text_color(t.text)
            .child(div().flex_1().min_h_0().child(screen))
            .children(trial)
    }
}
