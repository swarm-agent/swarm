//! Which Swarm the window shows, going over to another one, and what is said while there is
//! no way to it.

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, Entity, Focusable, FontWeight, Stateful, Window, div, px};

use crate::app::App;
use crate::chat::working;
use crate::home::Page;
use crate::kit::*;
use crate::place::Known;
use crate::reading::Reading;
use crate::remote::host;
use crate::text_input::TextInput;

/// What is open below the name of the Swarm.
#[derive(Clone, Copy, Default, PartialEq)]
pub enum Menu {
    #[default]
    Closed,
    List,
    /// The box for the name of a new server.
    Add,
}

pub struct Switch {
    menu: Menu,
    known: Known,
    /// A server that is kept once it has answered. One that never did is not worth a place.
    new: Option<String>,
    name: Entity<TextInput>,
}

impl Switch {
    pub fn new(colors: crate::text_input::InputColors, cx: &mut Context<App>) -> Switch {
        Switch { menu: Menu::Closed, known: Known::read(), new: None, name: cx.new(|cx| TextInput::new("SSH name", colors, cx).one_line()) }
    }

    pub fn set_colors(&self, colors: crate::text_input::InputColors, cx: &mut Context<App>) {
        self.name.update(cx, |i, _| i.set_colors(colors));
    }

    pub fn is_open(&self) -> bool {
        self.menu != Menu::Closed
    }
}

impl App {
    fn go_to(&mut self, server: Option<String>, window: &mut Window, cx: &mut Context<Self>) {
        self.close_menu(window, cx);
        if self.swarm.read(cx).place.server == server {
            return;
        }
        self.switch.new = server.clone().filter(|s| !self.switch.known.servers.contains(s));
        if self.switch.new.is_none() {
            self.switch.known.keep(server.as_deref());
        }
        // What is written in the box stays: it may be meant for the other one.
        (self.inside, self.copied, self.page, self.reading) = (false, false, Page::Thread, Reading::default());
        self.swarm.update(cx, |s, cx| {
            s.place.server = server;
            s.restart(cx)
        });
    }

    /// Something changed in Swarm: a new server that answers is one to come back to.
    pub fn arrived(&mut self, cx: &Context<Self>) {
        if self.switch.new.is_some() && self.swarm.read(cx).is_up() {
            let new = self.switch.new.take();
            self.switch.known.keep(new.as_deref());
        }
    }

    pub fn close_menu(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.switch.menu = Menu::Closed;
        window.focus(&self.input.focus_handle(cx));
        cx.notify();
    }

    fn add_server(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if let Some(name) = host(&self.switch.name.read(cx).text()) {
            self.go_to(Some(name), window, cx);
        }
    }

    /// At the top left: which Swarm this is. A click shows the others.
    pub fn which(&self, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let bar = row().id("which").min_w_0().h(px(30.)).px(px(6.)).gap(px(9.)).rounded(t.round(8.)).child(mark(20.)).child(div().flex_none().text_size(px(16.)).font_weight(FontWeight::BOLD).child("Swarm"));
        if self.trial {
            return bar;
        }
        bar.cursor_pointer()
            .hover(move |s| s.bg(t.hover))
            .child(small(&t, self.swarm.read(cx).place.name().to_string()).min_w_0().truncate())
            .child(small(&t, "▾").flex_none())
            .on_click(cx.listener(|a, _, _, cx| {
                a.switch.menu = Menu::List;
                cx.notify();
            }))
    }

    /// Over everything else, below the name at the top left.
    pub fn menu(&self, cx: &Context<Self>) -> Option<AnyElement> {
        let t = self.theme;
        let now = &self.swarm.read(cx).place.server;
        let line = |id: usize, name: String, on: bool| {
            row().id(("swarm", id)).px(px(10.)).py(px(7.)).gap(px(10.)).rounded(t.round(8.)).cursor_pointer().text_size(px(14.)).hover(move |s| s.bg(t.hover)).child(div().flex_1().min_w_0().truncate().child(name)).when(on, |d| d.child(div().text_color(t.accent).child("✓")))
        };
        let inside = match self.switch.menu {
            Menu::Closed => return None,
            Menu::List => {
                let others = self.switch.known.servers.iter().chain(now.iter().filter(|s| !self.switch.known.servers.contains(s)));
                let all = std::iter::once(None).chain(others.cloned().map(Some)).enumerate();
                col()
                    .children(all.map(|(i, server)| {
                        let name = server.clone().unwrap_or("This PC".into());
                        line(i, name, server == *now).on_click(cx.listener(move |a, _, window, cx| a.go_to(server.clone(), window, cx)))
                    }))
                    .child(div().my(px(5.)).h(px(1.)).bg(t.line))
                    .child(line(usize::MAX, "Add a server".into(), false).text_color(t.muted).on_click(cx.listener(|a, _, window, cx| {
                        a.switch.menu = Menu::Add;
                        a.switch.name.update(cx, |i, cx| i.set_text("", cx));
                        window.focus(&a.switch.name.focus_handle(cx));
                        cx.notify();
                    })))
            }
            Menu::Add => {
                let good = host(&self.switch.name.read(cx).text()).is_some();
                col()
                    .p(px(6.))
                    .gap(px(8.))
                    .key_context("Composer")
                    .on_action(cx.listener(|a, _: &crate::app::Send, window, cx| a.add_server(window, cx)))
                    .child(small(&t, "The name you give ssh, such as you@server"))
                    .child(
                        row()
                            .gap(px(8.))
                            .child(div().flex_1().min_w_0().px(px(10.)).py(px(8.)).rounded(t.round(8.)).bg(t.bg).border_1().border_color(t.strong).text_size(px(14.)).child(self.switch.name.clone()))
                            .child(button(&t, "connect", "Connect", true, good).on_click(cx.listener(|a, _, window, cx| a.add_server(window, cx)))),
                    )
            }
        };
        let list = panel(&t).absolute().top(px(46.)).left(px(12.)).w(px(if self.switch.menu == Menu::Add { 320. } else { 240. })).p(px(5.)).border_color(t.strong).occlude().child(inside);
        // A click beside it closes it.
        let behind = div().id("behind").absolute().size_full().occlude().on_click(cx.listener(|a, _, window, cx| a.close_menu(window, cx)));
        Some(div().absolute().size_full().child(behind).child(list).into_any_element())
    }

    /// The whole window until Swarm has answered.
    pub fn waiting(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let what = match s.trouble() {
            Some(why) => col().items_center().gap(px(16.)).child(body(&t, why.clone()).text_center()).child(self.try_again(true, cx)),
            None => working(&t, "way", if s.place.server.is_some() { format!("Connecting to {}", s.place.name()) } else { "Starting Swarm".into() }),
        };
        col()
            .size_full()
            .child(row().flex_none().px(px(12.)).pt(px(12.)).child(self.which(cx)))
            .child(col().flex_1().items_center().justify_center().gap(px(20.)).px(px(28.)).pb(px(60.)).child(mark(42.)).child(div().max_w(px(560.)).child(what)))
            .into_any_element()
    }

    /// Below everything, when the way to a server that is shown was lost.
    pub fn lost(&self, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let line = match s.trouble().filter(|_| s.loaded) {
            Some(why) => row().gap(px(10.)).child(div().flex_none().text_color(t.err).font_weight(FontWeight::BOLD).child("!")).child(small(&t, why.clone()).text_color(t.text).flex_1().min_w_0()).child(self.try_again(false, cx)),
            None if s.loaded && !s.is_up() => working(&t, "way", format!("Connecting to {}", s.place.name())),
            None => return None,
        };
        Some(line.flex_none().min_h(px(42.)).px(px(18.)).py(px(5.)).bg(t.panel).border_t_1().border_color(t.line))
    }

    fn try_again(&self, main: bool, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let b = if main { button(&t, "again", "Try again", true, true) } else { link(&t, "again", "Try again").text_color(t.accent) };
        b.on_click(cx.listener(|a, _, _, cx| a.swarm.update(cx, |s, cx| s.again(cx))))
    }
}
