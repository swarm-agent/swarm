//! The window: which screen it shows, and the box to write in that they share.

use gpui::prelude::*;
use gpui::{Context, Entity, FocusHandle, Focusable, Window, actions, div, px};

use crate::home::Page;
use crate::home::sides::{Pull, Side};
use crate::kit::*;
use crate::reading::Reading;
use crate::place::Place;
use crate::state::{Role, Swarm, Told};
use crate::switch::Switch;
use crate::text_input::TextInput;
use crate::theme::themes;
use crate::update::Update;

actions!(app, [Send, New, FoldLeft, FoldRight, Settings, Back]);

pub struct App {
    pub swarm: Entity<Swarm>,
    pub theme: Theme,
    pub input: Entity<TextInput>,
    pub reading: Reading,
    /// Has the keys while there is no box to write in.
    pub focus: FocusHandle,
    pub page: Page,
    /// A panel that is pulled wider or to another side now.
    pub pull: Pull,
    /// Whose models are shown to choose from.
    pub picking: Option<Role>,
    /// The project that is about to be removed, if the person is sure.
    pub removing: Option<String>,
    /// The button that stops more than one was clicked once: which one.
    pub stopping: Option<String>,
    /// The first start is over.
    pub inside: bool,
    /// A newer build of the app.
    pub update: Update,
    /// Which Swarm this is, and the others.
    pub switch: Switch,
    /// The command to sign in on a server was copied.
    pub copied: bool,
    /// With the bar to try things out.
    pub trial: bool,
}

impl App {
    pub fn new(place: Place, window: &mut Window, cx: &mut Context<Self>) -> App {
        let theme = Theme::of("");
        let trial = place.trial;
        let swarm = cx.new(|cx| Swarm::new(place, cx));
        let input = cx.new(|cx| TextInput::new("", theme.input(), cx));
        cx.observe(&swarm, |a, s, cx| {
            // Who has projects and no open suggestion is not new here, or not any more:
            // projects can also be added by just saying so.
            let theme = Theme::of(&s.read(cx).look().theme);
            if theme.id != a.theme.id {
                a.wear(theme, cx);
            }
            a.arrived(cx);
            let s = s.read(cx);
            let done = !s.world().projects.is_empty() && !s.running && s.cards.iter().all(|c| c.off || c.added);
            if !a.inside && s.loaded && (done || s.look().skipped) {
                a.enter(cx);
            }
            cx.notify();
        })
        .detach();
        cx.subscribe(&swarm, |a, _, told, cx| {
            match told {
                Told::End => a.reading.follow(),
                Told::Added if !a.inside => a.enter(cx),
                Told::Added => {}
                // The person decides whether to send it again. What is typed since stays.
                Told::Unsent(text) => a.input.update(cx, |i, cx| {
                    if i.is_empty() {
                        i.set_text(text.clone(), cx);
                    }
                }),
                Told::Arrived(text) => a.input.update(cx, |i, cx| {
                    if i.text() == *text {
                        i.set_text("", cx);
                    }
                }),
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
        let switch = Switch::new(theme.input(), cx);
        App { switch, copied: false, swarm, theme, input, reading: Reading::default(), focus: cx.focus_handle(), page: Page::Thread, pull: Pull::default(), picking: None, removing: None, stopping: None, inside: false, update: Update::None, trial }
    }

    pub fn send(&mut self, _: &mut Window, cx: &mut Context<Self>) {
        let s = self.swarm.read(cx);
        if !s.is_up() || !s.is_ready() || s.example.is_some() || s.sending.is_some() || self.input.read(cx).text().trim().is_empty() {
            return;
        }
        let text = self.input.update(cx, |i, cx| i.take_text(cx));
        self.swarm.update(cx, |s, cx| s.send(text, cx));
    }

    /// Opens a thread or an agent; nothing for a new thread.
    pub fn open(&mut self, id: &str, window: &mut Window, cx: &mut Context<Self>) {
        self.swarm.update(cx, |s, cx| s.open(id, cx));
        self.show(Page::Thread, window, cx);
    }

    /// Puts the beginning of a message in the box.
    pub fn start_with(&mut self, text: &str, window: &mut Window, cx: &mut Context<Self>) {
        self.input.update(cx, |i, cx| i.set_text(text.to_string(), cx));
        window.focus(&self.input.focus_handle(cx));
        cx.notify();
    }

    pub fn show(&mut self, page: Page, window: &mut Window, cx: &mut Context<Self>) {
        (self.page, self.picking, self.removing, self.stopping) = (page, None, None, None);
        if matches!(page, Page::Automations | Page::Settings) {
            self.start_with_computer(None, cx);
        }
        if page == Page::Thread {
            window.focus(&self.input.focus_handle(cx));
        } else {
            window.focus(&self.focus);
        }
        cx.notify();
    }

    pub fn fold_side(&mut self, side: Side, cx: &mut Context<Self>) {
        if self.inside {
            let fold = move |l: &mut crate::state::Look| match side {
                Side::Threads => l.no_left = !l.no_left,
                Side::Agents => l.no_right = !l.no_right,
            };
            self.swarm.update(cx, |s, cx| s.set_look(fold, cx));
        }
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
    pub fn skip(&self, id: &'static str, label: &'static str, cx: &Context<Self>) -> impl IntoElement + use<> {
        link(&self.theme, id, label).on_click(cx.listener(|a, _, _, cx| {
            a.swarm.update(cx, |s, cx| s.set_look(|l| l.skipped = true, cx));
            a.enter(cx);
        }))
    }

    fn again(&mut self, cx: &mut Context<Self>) {
        self.inside = false;
        self.page = Page::Thread;
        self.reading = Reading::default();
        self.input.update(cx, |i, cx| i.set_text("", cx));
        self.swarm.update(cx, |s, cx| s.restart(cx));
        cx.notify();
    }

    fn wear(&mut self, theme: Theme, cx: &mut Context<Self>) {
        self.theme = theme;
        self.input.update(cx, |i, _| i.set_colors(self.theme.input()));
        self.switch.set_colors(self.theme.input(), cx);
        cx.notify();
    }

    /// Only with --try.
    fn trial_bar(&self, cx: &Context<Self>) -> impl IntoElement + use<> {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let (out, example) = (s.signed_out, s.example.is_some());
        let on = move |d: gpui::Stateful<gpui::Div>| d.bg(t.pick).text_color(t.text);
        let mut bar = row().flex_none().h(px(44.)).px(px(12.)).gap(px(2.)).bg(t.panel).border_t_1().border_color(t.edge);
        bar = bar.child(link(&t, "again", "First start").when(!self.inside, on).on_click(cx.listener(|a, _, _, cx| a.again(cx))));
        bar.child(div().flex_1())
            .when(self.inside, |d| {
                d.child(link(&t, "example", if example { "Example: on" } else { "Show a busy example" }).when(example, on).on_click(cx.listener(|a, _, _, cx| {
                    a.page = Page::Thread;
                    a.swarm.update(cx, |s, cx| s.show_example(s.example.is_none(), cx));
                })))
            })
            .when(!self.inside, |d| {
                d.child(link(&t, "out", if out { "As signed in" } else { "As not signed in" }).on_click(cx.listener(|a, _, _, cx| {
                    a.swarm.update(cx, |s, _| s.signed_out = !s.signed_out);
                    a.again(cx);
                })))
            })
            .children(themes().map(|x| link(&t, x.id, x.name).when(x.id == t.id, on).on_click(cx.listener(move |a, _, _, cx| a.swarm.update(cx, |s, cx| s.set_look(|l| l.theme = x.id.into(), cx))))))
    }
}

impl Render for App {
    fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let t = self.theme;
        let screen = match () {
            _ if self.inside => self.home(cx).into_any_element(),
            _ if !self.trial && !self.swarm.read(cx).loaded => self.waiting(cx),
            _ => self.onboarding(cx).into_any_element(),
        };
        let trial = self.trial.then(|| self.trial_bar(cx).into_any_element());
        col()
            .size_full()
            .relative()
            .key_context("App")
            .on_action(cx.listener(|a, _: &New, window, cx| {
                if a.inside {
                    a.open("", window, cx);
                }
            }))
            .on_action(cx.listener(|a, _: &FoldLeft, _, cx| a.fold_side(Side::Threads, cx)))
            .on_action(cx.listener(|a, _: &FoldRight, _, cx| a.fold_side(Side::Agents, cx)))
            .on_action(cx.listener(|a, _: &Settings, window, cx| {
                if a.inside {
                    a.show(Page::Settings, window, cx);
                }
            }))
            .on_action(cx.listener(|a, _: &Back, window, cx| {
                if a.switch.is_open() {
                    a.close_menu(window, cx);
                } else if a.page != Page::Thread {
                    a.show(Page::Thread, window, cx);
                }
            }))
            .bg(t.bg)
            .font_family(t.font())
            .text_color(t.text)
            .child(div().flex_1().min_h_0().child(screen))
            .children(self.lost(cx))
            .children(self.notice(false, cx))
            .children(trial)
            .children(self.menu(cx))
    }
}
