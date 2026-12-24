//! The window: which screen it shows, and the box to write in that they share.

use gpui::prelude::*;
use gpui::{Context, Entity, Focusable, ScrollHandle, Window, actions, div, px};

use crate::kit::*;
use crate::onboarding::Version;
use crate::state::{Place, Swarm, Told};
use crate::text_input::TextInput;

actions!(app, [Send]);

pub struct App {
    pub swarm: Entity<Swarm>,
    pub theme: Theme,
    pub light: bool,
    pub input: Entity<TextInput>,
    pub scroll: ScrollHandle,
    pub version: Version,
    /// Version 1 only: the step it is at.
    pub step: usize,
    /// The first start is over.
    pub inside: bool,
    /// The projects were added just now.
    pub fresh: bool,
    /// With the bar to go through the versions.
    pub trial: bool,
}

impl App {
    pub fn new(place: Place, version: Version, window: &mut Window, cx: &mut Context<Self>) -> App {
        let theme = Theme::dark();
        let trial = place.trial;
        let swarm = cx.new(|cx| Swarm::new(place, cx));
        let input = cx.new(|cx| TextInput::new("", theme.input(), cx));
        cx.observe(&swarm, |a, s, cx| {
            // Who has projects and no open suggestion is not new here, or not any more:
            // projects can also be added by just saying so.
            let s = s.read(cx);
            if s.loaded && !s.projects.is_empty() && !s.running && s.cards.iter().all(|c| c.off || c.added) {
                a.inside = true;
            }
            cx.notify();
        })
        .detach();
        cx.subscribe(&swarm, |a, _, told, cx| {
            match told {
                Told::Chat => a.scroll.scroll_to_bottom(),
                Told::Added => {
                    (a.inside, a.fresh) = (true, true);
                    a.scroll.scroll_to_bottom();
                }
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
        App { swarm, theme, light: false, input, scroll: ScrollHandle::new(), version, step: 0, inside: false, fresh: false, trial }
    }

    pub fn send(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let ready = self.swarm.read(cx).is_ready();
        if !ready || self.swarm.read(cx).sending.is_some() || self.input.read(cx).text().trim().is_empty() {
            return;
        }
        // On the first page of version 1 the words go along with the ticked list.
        if self.on_picks() {
            return self.begin(window, cx);
        }
        let text = self.input.update(cx, |i, cx| i.take_text(cx));
        self.fresh = false;
        self.swarm.update(cx, |s, cx| s.send(text, cx));
    }

    /// Lets the Orchestrator sort what is ticked, with what the person wrote about it.
    pub fn begin(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let words = self.input.update(cx, |i, cx| i.take_text(cx));
        self.swarm.update(cx, |s, cx| if s.picked.is_empty() { s.send(words, cx) } else { s.set_up(&words, cx) });
        self.step = 2;
        window.focus(&self.input.focus_handle(cx));
        cx.notify();
    }

    pub fn show(&mut self, version: Version, cx: &mut Context<Self>) {
        self.version = version;
        self.again(cx);
    }

    /// Straight to the chat, without projects.
    pub fn skip(&self, cx: &mut Context<Self>) -> impl IntoElement + use<> {
        link(&self.theme, "skip", "Skip for now").on_click(cx.listener(|a, _, _, cx| {
            a.inside = true;
            cx.notify();
        }))
    }

    pub fn again(&mut self, cx: &mut Context<Self>) {
        (self.step, self.inside) = (0, false);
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
    fn trial_bar(&self, cx: &mut Context<Self>) -> impl IntoElement {
        let t = self.theme;
        let out = self.swarm.read(cx).signed_out;
        let mut bar = row().flex_none().h(px(44.)).px(px(16.)).gap(px(4.)).bg(t.panel).border_t_1().border_color(t.line).child(small(&t, "Try a version:").pr(px(6.)));
        for (i, v) in Version::ALL.into_iter().enumerate() {
            let on = v == self.version;
            bar = bar.child(link(&t, ("version", i), format!("{}  {}", i + 1, v.name())).when(on, |d| d.bg(t.accent.opacity(0.16)).text_color(t.text)).on_click(cx.listener(move |a, _, _, cx| a.show(v, cx))));
        }
        bar.child(div().flex_1())
            .child(link(&t, "again", "Start over").on_click(cx.listener(|a, _, _, cx| a.again(cx))))
            .child(link(&t, "out", if out { "As signed in" } else { "As not signed in" }).on_click(cx.listener(|a, _, _, cx| {
                a.swarm.update(cx, |s, _| s.signed_out = !s.signed_out);
                a.again(cx);
            })))
            .child(link(&t, "light", if self.light { "Dark" } else { "Light" }).on_click(cx.listener(|a, _, _, cx| a.turn(cx))))
    }
}

impl Render for App {
    fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let t = self.theme;
        let screen = if self.inside { self.home(cx).into_any_element() } else { self.onboarding(cx).into_any_element() };
        let trial = self.trial.then(|| self.trial_bar(cx).into_any_element());
        col().size_full().bg(t.bg).font_family(FONT).text_color(t.text).child(div().flex_1().min_h_0().child(screen)).children(trial)
    }
}
