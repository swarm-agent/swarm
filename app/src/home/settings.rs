//! What the person can choose. Everything has a good value without it, and only what
//! Swarm really does is here.

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, Entity, FontWeight, Pixels, SharedString, Size, Stateful, div, px, relative};

use super::McpPage;
use super::sides::Side;
use crate::app::App;
use crate::computers::key;
use crate::kit::*;
use crate::state::Swarm;
use crate::swarm::Status;
use crate::theme::{own, themes};

/// Which commit runs, and what dev mode does about a newer one.
fn version(s: &Status, on: bool) -> String {
    let short = |c: &str| c.chars().take(9).collect::<String>();
    let mut text = match s.commit.as_str() {
        "" => "This Swarm does not know its commit.".to_string(),
        c => format!("Commit {} runs{}.", short(c), if s.changed { ", with changes that were in no commit" } else { "" }),
    };
    let Some(dev) = s.dev.as_ref().filter(|d| on && d.on) else { return text };
    let (newer, why) = (short(&dev.newer), dev.why.trim_end_matches('.'));
    text += &match dev.state.as_str() {
        "newest" if why.is_empty() => " Nothing newer is in dev.".to_string(),
        "newest" => format!(" Nothing newer is known. {why}."),
        "waits" => format!(" The newer {newer} waits, because {why}."),
        "builds" => format!(" The newer {newer} is being built and tried."),
        "restarts" => format!(" {newer} takes over now."),
        "failed" => String::new(),
        "stuck" => format!(" Dev mode cannot go on: {why}."),
        _ => " Looks for a newer one.".to_string(),
    };
    if let Some(f) = &dev.failed {
        // The rest is in `swarm status`.
        let (all, some) = (f.why.trim(), f.why.trim().lines().take(5).collect::<Vec<_>>().join("\n").chars().take(400).collect::<String>());
        text += &format!(" {} was not taken and is not tried again: {some}{}", short(&f.commit), if some.len() < all.len() { " …" } else { "" });
    }
    text
}

impl App {
    pub fn settings(&self, space: Size<Pixels>, cx: &Context<Self>) -> AnyElement {
        let on = self.tab.as_ref().unwrap_or(&self.swarm);
        let s = on.read(cx);
        // In numbers: else a field in it whose text goes over more than one line gets no width. The agents are not beside this page.
        let width = (space.width + px(self.holds(Side::Agents) - 56.)).max(px(0.)).min(px(720.));
        let page = col().w(width).gap(px(26.)).child(self.part("Look", "", self.looks(cx))).child(self.part("Companion", "", self.character_line(cx))).children(self.learned_about(cx).map(|about| self.part("What the companion learned by itself", about, self.learned(cx)))).child(self.part("Keys from any program", "They work while this window is open, also hidden or behind others.", self.any_keys(cx))).child(self.part("Your Chrome", "With a plugin, a thread can ask to use the Chrome on this PC. You allow it in Chrome, for that thread alone, and can end it at any time.", self.chrome_part(cx))).when(!self.all.servers().is_empty(), |d| d.child(self.tabs(on, cx)));
        let page = match self.no_way(on, cx) {
            Some(why) => page.child(why),
            None => page
                .when(!s.refused.is_empty() && self.delivering.is_none(), |d| d.child(small(&self.theme, s.refused.clone()).text_color(self.theme.err)))
                .child(self.part("Providers", format!("Who the models come from. This is for {}; one is enough.", s.place.computer()), self.providers(on, false, cx)))
                .child(self.part("Models", format!("Threads that your companion begins on {} use the Orchestrator\u{2019}s model, and so does the companion there until you choose another one in its box. What runs now keeps its model.", s.place.computer()), self.roles(on, cx)))
                .child(self.part("Voice", format!("Who hears you and who reads aloud, for threads on {}. The sound goes there, and to that provider. Swarm keeps none of it. What the provider keeps is up to the provider: what is known about that is said above, under Providers.", s.place.computer()), self.voice(on, cx)))
                .child(self.part("Commands of agents", format!("They run on {}, as you. A change counts at once, also for what waits now.", s.place.computer()), self.permissions(on, None, cx)))
                .when(s.example.is_none(), |d| d.child(self.part("MCP servers", format!("An MCP server lets Swarm on {} use another program or service, such as your notes or your calendar.", s.place.computer()), self.mcp_servers(on, cx))))
                .child(self.part("Projects", "To add or change one, just tell your companion.", self.projects(on, cx)))
                .child(self.part("What Swarm knows about you", format!("Say \u{201c}remember that…\u{201d} in any thread{0}, and every thread{0} knows it.", self.which(on, cx)), self.memory(on, cx)))
                .when(!self.trial && on == self.all.here(), |d| d.child(self.part("Start with the computer", "So automations and unfinished work go on without opening this window.", self.starts(cx))))
                .children(self.release_part(on, cx).filter(|_| !self.trial).map(|what| self.part("Updates", format!("Swarm on {} looks for a newer release every few hours, and loads and tries it. It goes over only when you click. Agents go on afterwards where they were.", s.place.computer()), what)))
                .when(!self.trial, |d| d.child(self.part("Dev mode", format!("Swarm on {} goes over to every new commit of its branch dev by itself. Agents go on afterwards where they were.", s.place.computer()), self.dev_mode(on, cx)))),
        };
        div().id("settings").size_full().overflow_y_scroll().track_scroll(&self.scroll).child(row().justify_center().px(px(28.)).py(px(26.)).child(page)).into_any_element()
    }

    /// What follows is about one computer: this one.
    fn tabs(&self, now: &Entity<Swarm>, cx: &Context<Self>) -> Div {
        let one = |(i, on): (usize, &Entity<Swarm>)| {
            let to = on.clone();
            self.choice(("tab", i), self.all.name(on, cx), on == now).on_click(cx.listener(move |a, _, _, cx| {
                (a.delivering, a.keying, a.mcp) = (None, None, McpPage::default());
                to.update(cx, |s, cx| s.look_at_providers(cx)).detach();
                (a.tab, a.picking, a.removing, a.copied) = (Some(to.clone()), None, None, false);
                cx.notify();
            }))
        };
        div().flex().flex_wrap().gap(px(6.)).pt(px(20.)).border_t_1().border_color(self.theme.line).children(self.all.iter().enumerate().map(one))
    }

    fn part(&self, name: &'static str, about: impl Into<SharedString>, what: Div) -> Div {
        let (t, about) = (self.theme, about.into());
        col().gap(px(10.)).child(col().child(div().text_size(px(17.)).line_height(px(24.)).font_weight(FontWeight::BOLD).child(name)).when(!about.is_empty(), |d| d.child(small(&t, about)))).child(what)
    }

    /// One of several values that are all in sight.
    pub fn choice(&self, id: impl Into<gpui::ElementId>, name: impl Into<SharedString>, on: bool) -> Stateful<Div> {
        let t = self.theme;
        chip(&t, id, name).px(px(11.)).when(on, |d| d.bg(t.accent).border_color(t.accent).text_color(t.on_accent).hover(move |s| s.bg(t.accent).text_color(t.on_accent)))
    }

    fn projects(&self, on: &Entity<Swarm>, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = on.read(cx);
        let real = s.example.is_none();
        let list = &s.world().projects;
        let line = list.iter().enumerate().map(|(i, p)| {
            let below = real.then(|| self.delivery(on, i, p, cx));
            let (ask, yes, on) = (key(on, &p.id), p.id.clone(), on.clone());
            let sure = self.removing.as_ref() == Some(&ask);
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
                        .child(div().text_size(px(12.)).line_height(px(18.)).font_family(MONO).text_color(t.faint).child(p.folders.iter().map(|f| s.tidy(f)).collect::<Vec<_>>().join("   ")))
                        .children(below),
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
                            on.update(cx, |s, cx| s.remove_project(&yes, cx));
                        })))
                        .child(link(&t, ("keep", i), "Keep").on_click(cx.listener(|a, _, _, cx| {
                            a.removing = None;
                            cx.notify();
                        })))
                })
        });
        panel(&t).when(list.is_empty(), |d| d.child(small(&t, "None yet.").p(px(16.)))).children(line)
    }

    /// Which computer it is about, if there are more.
    fn which(&self, on: &Entity<Swarm>, cx: &Context<Self>) -> String {
        if self.all.servers().is_empty() { String::new() } else { format!(" on {}", self.all.there(on, cx)) }
    }

    fn memory(&self, on: &Entity<Swarm>, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let notes = on.read(cx).remembered();
        let empty = notes.is_empty();
        panel(&t).when(empty, |d| d.child(small(&t, format!("Nothing yet{}.", self.which(on, cx))).p(px(16.)))).children(notes.into_iter().enumerate().map(|(i, note)| {
            let (on, gone) = (on.clone(), note.clone());
            row()
                .px(px(16.))
                .py(px(9.))
                .gap(px(12.))
                .when(i > 0, |d| d.border_t_1().border_color(t.line))
                .child(div().flex_1().min_w_0().text_size(px(14.)).line_height(px(20.)).child(note))
                .child(link(&t, ("forget", i), "Forget").on_click(cx.listener(move |_, _, _, cx| on.update(cx, |s, cx| s.forget(&gone, cx)))))
        }))
    }

    fn starts(&self, cx: &Context<Self>) -> Div {
        let now = self.all.here().read(cx).starts;
        row().gap(px(6.)).children([("On", true), ("Off", false)].map(|(name, to)| self.choice(name, name, now == Some(to)).on_click(cx.listener(move |a, _, _, cx| a.start_with_computer(Some(to), cx)))))
    }

    fn dev_mode(&self, on: &Entity<Swarm>, cx: &Context<Self>) -> Div {
        let s = on.read(cx);
        if s.status.version.is_empty() || s.status.dev.is_none() {
            let text = if s.status.version.is_empty() { "" } else { "This Swarm is older than dev mode. It has to be built newer once by hand." };
            return col().child(small(&self.theme, text));
        }
        let now = s.dev_mode();
        let choices = [("On", true), ("Off", false)].map(|(name, to)| {
            let on = on.clone();
            self.choice(("dev", to as usize), name, now == to).on_click(cx.listener(move |_, _, _, cx| on.update(cx, |s, cx| s.set_dev_mode(to, cx))))
        });
        row().items_start().gap(px(6.)).children(choices).child(small(&self.theme, version(&s.status, now)).flex_1().min_w_0().pl(px(8.)).pt(px(5.)))
    }

    /// The themes as small pictures of the window, the font, and where the panels are.
    fn looks(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let look = self.look();
        let ready = themes().map(|x| (gpui::ElementId::from(x.id), x.id.to_string(), SharedString::from(x.name), x));
        let own = look.own.iter().enumerate().map(|(i, o)| (("own", i).into(), o.id.clone(), o.name.clone().into(), own(o)));
        let tiles = ready.into_iter().chain(own).map(|(id, to, name, x)| {
            let on = if t.id.is_empty() { to == look.theme } else { to == t.id };
            let bar = |w: f32, color| div().h(px(4.)).w(relative(w)).rounded(x.round(2.)).bg(color);
            let picture = row()
                .h(px(74.))
                .overflow_hidden()
                .rounded(t.round(8.))
                .border_1()
                .border_color(if on { t.accent } else { t.line })
                .bg(x.bg)
                .child(col().w(relative(0.32)).h_full().p(px(7.)).gap(px(6.)).bg(x.panel).border_r_1().border_color(x.edge).child(bar(0.9, x.muted)).child(bar(0.6, x.faint)).child(bar(0.75, x.faint)))
                .child(col().flex_1().h_full().p(px(8.)).gap(px(6.)).child(bar(0.8, x.text)).child(bar(0.55, x.muted)).child(div().flex_1()).child(row().h(px(14.)).px(px(4.)).justify_end().rounded(x.round(4.)).bg(x.card).border_1().border_color(x.frame).child(div().size(px(6.)).rounded(x.round(2.)).bg(x.accent))));
            col()
                .id(id)
                .w(px(130.))
                .gap(px(6.))
                .cursor_pointer()
                .child(picture)
                .child(cut(13., name).font_family(x.font()).text_color(if on { t.text } else { t.muted }))
                .on_click(cx.listener(move |a, _, _, cx| a.set_look(|l| l.theme = to.clone(), cx)))
        });
        let place = |side: Side, name: &'static str| {
            let left = self.is_left(side);
            let one = |label: &'static str, to: bool| self.choice((name, to as usize), label, left == to).on_click(cx.listener(move |a, _, _, cx| a.set_left(side, to, cx)));
            row().gap(px(6.)).child(small(&t, name).w(px(76.))).child(one("Left", true)).child(one("Right", false))
        };
        col()
            .gap(px(16.))
            .child(div().flex().flex_wrap().gap(px(14.)).children(tiles))
            .child(col().gap(px(8.)).child(self.own_line(cx)).children(self.own_form(cx)).child(self.font_line(cx)).children(self.look_refused().map(|why| small(&t, why).text_color(t.err))).child(place(Side::Threads, "Threads")).child(place(Side::Agents, "Agents")).child(small(&t, "You can also pull a panel by its head to the other side, and pull its edge to make it wider.")))
    }
}
