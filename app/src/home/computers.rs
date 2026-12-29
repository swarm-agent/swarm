//! The computers in short: how each one is, adding a server and taking it out again, and where
//! a new thread goes.

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, Entity, Focusable, FontWeight, Stateful, Window, deferred, div, px};

use super::parts::{Tip, heading};
use crate::app::App;
use crate::chat::working;
use crate::computers::key;
use crate::kit::*;
use crate::remote::{Line, host};
use crate::state::Swarm;
use crate::text_input::TextInput;

/// What is open besides the page.
#[derive(Default, PartialEq)]
pub enum Menu {
    #[default]
    Closed,
    /// Where a new thread goes.
    Where,
    /// The box for the name of a new server.
    Add(Entity<TextInput>),
}

impl App {
    /// At the bottom right: every computer, and a way to add one.
    pub fn computers(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let add = link(&t, "add", "Add a server").ml(px(-8.)).on_click(cx.listener(|a, _, window, cx| a.ask_server(window, cx)));
        col()
            .gap(px(6.))
            .child(row().h(px(22.)).child(heading(&t, "Computers")))
            .children(self.all.iter().enumerate().map(|(i, on)| self.computer(i, on, cx)))
            .map(|d| match &self.menu {
                _ if self.trial => d,
                Menu::Add(name) => d.child(self.add_box(name, cx)),
                _ => d.child(row().child(add)),
            })
    }

    fn computer(&self, i: usize, on: &Entity<Swarm>, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = on.read(cx);
        let (why, server) = (s.trouble(), s.place.server.is_some());
        let sign = row().flex_none().size(px(14.)).justify_center().child(match why {
            Some(_) if s.line == Line::Off => div().size(px(8.)).rounded_full().border_1().border_color(t.faint).into_any_element(),
            Some(_) => div().text_size(px(12.)).font_weight(FontWeight::BOLD).text_color(t.err).child("!").into_any_element(),
            None if s.is_up() => div().size(px(8.)).rounded_full().bg(t.ok).into_any_element(),
            None => busy(&t, ("way", i)),
        });
        let gb = |b: f64| b / 1024f64.powi(3);
        let machine = s.world().machine.as_ref().filter(|_| s.is_up());
        let cpu = machine.and_then(|m| m.cpu).map(|c| format!("CPU {:.0}%", c * 100.));
        let memory = machine.and_then(|m| m.memory_used.zip(m.memory)).map(|(used, all)| format!("{:.0}/{:.0} GB", gb(used), gb(all)));
        let state = match why {
            Some(_) => String::new(),
            None if !s.is_up() => "connecting".into(),
            None if cpu.is_none() && memory.is_none() => "online".into(),
            None => cpu.into_iter().chain(memory).collect::<Vec<_>>().join("  "),
        };
        let mut tip = vec![s.place.name().to_string().into()];
        tip.extend(machine.map(|m| format!("Online as {}, {}", m.name, count(m.cores, "core")).into()));
        let (this, sure) = (key(on, ""), self.removing.as_ref() == Some(&key(on, "")));
        let remove = link(&t, ("forget", i), "Remove").on_click(cx.listener(move |a, _, _, cx| {
            a.removing = Some(this.clone());
            cx.notify();
        }));
        let may = server && !self.trial && !sure;
        // The one that the line at the left does not lead to: it rests, or works only there.
        let other = s.world().companion().filter(|_| on != self.companion_on(cx)).map(|x| x.id.clone());
        let to = on.clone();
        let chat = other.map(|id| link(&t, ("its-companion", i), "Its companion").on_click(cx.listener(move |a, _, window, cx| a.open(&to, &id, window, cx))));
        let has = may || chat.is_some();
        let line = row()
            .id(("computer", i))
            .group("computer")
            .relative()
            .h(px(24.))
            .gap(px(8.))
            .child(sign)
            .child(cut(13.5, self.all.name(on, cx)))
            .child(small(&t, state).flex_none().when(has, |d| d.group_hover("computer", |s| s.invisible())))
            .when(has, |d| d.child(row().absolute().right_0().bg(t.panel).invisible().group_hover("computer", |s| s.visible()).children(chat).when(may, |d| d.child(remove))))
            .tooltip(move |_, cx| cx.new(|_| Tip(t, tip.clone())).into());
        let gone = on.clone();
        col()
            .child(line)
            .when_some(why, |d, why| d.child(row().pl(px(22.)).items_end().gap(px(6.)).child(small(&t, why).flex_1().min_w_0()).child(self.try_again(("again", i), on, cx))))
            .when(s.is_up() && s.loaded && s.world().questions.is_none(), |d| d.child(small(&t, "Needs a newer Swarm before its questions can be shown").pl(px(22.))))
            .when(sure, |d| {
                d.child(
                    col()
                        .pl(px(22.))
                        .child(small(&t, "Its threads stay there, and its own companion looks after them again."))
                        .child(row().ml(px(-8.)).child(link(&t, ("forget-sure", i), "Remove it").text_color(t.err).on_click(cx.listener(move |a, _, _, cx| a.forget_server(&gone, cx)))).child(link(&t, ("forget-keep", i), "Keep").on_click(cx.listener(|a, _, _, cx| {
                            a.removing = None;
                            cx.notify();
                        })))),
                )
            })
    }

    fn try_again(&self, id: (&'static str, usize), on: &Entity<Swarm>, cx: &Context<Self>) -> Stateful<Div> {
        let (t, to) = (self.theme, on.clone());
        let label = if on.read(cx).line == Line::Off { "Start" } else { "Try again" };
        link(&t, id, label).py(px(0.)).text_color(t.accent).on_click(cx.listener(move |_, _, _, cx| to.update(cx, |s, cx| s.again(cx))))
    }

    /// Above the box to write in, while what is written there could not go anywhere.
    pub fn no_way(&self, on: &Entity<Swarm>, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let s = on.read(cx);
        match s.trouble() {
            Some(why) => Some(row().gap(px(10.)).child(div().flex_none().text_color(t.err).font_weight(FontWeight::BOLD).child("!")).child(small(&t, why).text_color(t.muted).flex_1().min_w_0()).child(self.try_again(("again-here", 0), on, cx))),
            None if !s.is_up() => Some(working(&t, "way-here", format!("Connecting to {}", s.place.name()))),
            None => None,
        }
    }

    /// The whole window until the first one has answered.
    pub fn waiting(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let what = match self.all.servers() {
            [] => match self.swarm.read(cx).trouble() {
                Some(why) => col().items_center().gap(px(16.)).child(body(&t, why).text_center()).child(button(&t, "again", "Try again", true, true).on_click(cx.listener(|a, _, _, cx| a.swarm.update(cx, |s, cx| s.again(cx))))),
                None => working(&t, "way", "Starting Swarm"),
            },
            servers => working(&t, "way", format!("Connecting to {}", servers.iter().map(|on| self.all.name(on, cx)).collect::<Vec<_>>().join(", "))),
        };
        col().size_full().items_center().justify_center().gap(px(20.)).px(px(28.)).child(mark(42.)).child(div().max_w(px(560.)).child(what)).into_any_element()
    }

    pub fn ask_server(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let colors = self.theme.input();
        let name = cx.new(|cx| TextInput::new("SSH name", colors, cx).one_line());
        window.focus(&name.focus_handle(cx));
        self.menu = Menu::Add(name);
        cx.notify();
    }

    pub fn add_box(&self, name: &Entity<TextInput>, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let good = host(&name.read(cx).text()).is_some();
        col()
            .gap(px(6.))
            .key_context("Composer")
            .on_action(cx.listener(|a, _: &crate::app::Send, window, cx| a.add_server(window, cx)))
            .child(small(&t, "The name you give ssh, such as you@server"))
            .child(row().px(px(10.)).py(px(6.)).rounded(t.round(8.)).bg(t.bg).border_1().border_color(t.frame).text_size(px(14.)).child(name.clone()))
            .child(
                row()
                    .ml(px(-8.))
                    .child(link(&t, "connect", "Connect").map(|d| if good { d.text_color(t.accent) } else { d.opacity(0.5) }).on_click(cx.listener(|a, _, window, cx| a.add_server(window, cx))))
                    .child(link(&t, "add-not", "Cancel").on_click(cx.listener(|a, _, window, cx| a.close_menu(window, cx)))),
            )
    }

    fn add_server(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let Menu::Add(name) = &self.menu else { return };
        let Some(name) = host(&name.read(cx).text()) else { return };
        self.close_menu(window, cx);
        self.add(name, cx);
    }

    pub fn close_menu(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.menu = Menu::Closed;
        window.focus(&self.input.focus_handle(cx));
        cx.notify();
    }

    /// Takes a server out of the list. Swarm there goes on.
    fn forget_server(&mut self, on: &Entity<Swarm>, cx: &mut Context<Self>) {
        self.removing = None;
        if let (Some(name), Some(ways)) = (on.read(cx).place.server.clone(), &self.ways) {
            ways.remove(&name);
            self.known.change(|k| {
                k.servers.retain(|s| *s != name);
                k.given.retain(|s| *s != name);
            });
        }
        self.lose(on, cx);
    }

    /// It is not in the list any more.
    pub fn lose(&mut self, on: &Entity<Swarm>, cx: &mut Context<Self>) {
        if self.mode.as_ref().is_some_and(|m| m.on == *on) {
            self.leave_voice(cx);
        }
        self.all.remove(on);
        let way = on.update(cx, |s, _| s.end());
        cx.background_executor().spawn(async move { drop(way) }).detach();
        if self.swarm == *on {
            let next = self.all.best(self.known.threads.as_deref(), cx).clone();
            self.go_to(&next, "", cx);
            self.moved_itself(format!("{} is not in the list any more, and this is a new thread on {}.", on.read(cx).place.short(), self.all.there(&next, cx)), cx);
        }
        cx.notify();
    }

    /// In the box to write in: which computer a new thread goes to.
    pub fn goes_to(&self, width: gpui::Pixels, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let s = self.swarm.read(cx);
        if self.all.servers().is_empty() || self.companion.awaited || !s.open.is_empty() || s.sending.is_some() {
            return None;
        }
        let open = self.menu == Menu::Where;
        let chosen = link(&t, "where", format!("on {}  ▾", self.all.there(&self.swarm, cx))).max_w(width).truncate().when(!open, |d| {
            // While it is open, a click anywhere closes it.
            d.on_click(cx.listener(|a, _, _, cx| {
                a.menu = Menu::Where;
                cx.notify();
            }))
        });
        let list = || {
            panel(&t).absolute().bottom(px(34.)).right_0().w(px(230.)).p(px(5.)).border_color(t.strong).font_family(t.font()).text_color(t.text).occlude().on_mouse_down_out(cx.listener(|a, _, window, cx| a.close_menu(window, cx))).children(self.all.iter().enumerate().map(|(i, on)| {
                let (up, to) = (on.read(cx).is_up(), on.clone());
                row()
                    .id(("goes-to", i))
                    .px(px(10.))
                    .py(px(6.))
                    .gap(px(10.))
                    .rounded(t.round(8.))
                    .child(cut(14., self.all.name(on, cx)))
                    .when(*on == self.swarm, |d| d.child(div().text_size(px(13.)).text_color(t.accent).child("✓")))
                    .map(|d| match up {
                        true => d.cursor_pointer().hover(move |s| s.bg(t.hover)).on_click(cx.listener(move |a, _, window, cx| a.send_to(&to, window, cx))),
                        false => d.text_color(t.faint).child(small(&t, "not reachable")),
                    })
            }))
        };
        Some(div().flex_none().relative().py(px(5.)).child(chosen).when(open, |d| d.child(deferred(list()))))
    }

    /// New threads go there from now on. What is written already stays in the box.
    fn send_to(&mut self, on: &Entity<Swarm>, window: &mut Window, cx: &mut Context<Self>) {
        let name = on.read(cx).place.server.clone().unwrap_or_default();
        self.known.change(|k| k.threads = Some(name.clone()));
        self.open(on, "", window, cx);
    }
}
