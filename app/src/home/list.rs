//! The list of threads: those with an automation, the pinned ones, the others, and at the end the line about the old ones.

use std::collections::HashSet;

use gpui::prelude::*;
use gpui::{Context, Div, Entity, Stateful, px};

use super::parts::heading;
use crate::app::App;
use crate::computers::key;
use crate::kit::*;
use crate::state::{Swarm, now};
use crate::swarm::Session;
use crate::world::{OLD, World};

impl World {
    /// The chats with an automation that can run again, also while it is paused.
    fn automated(&self) -> HashSet<&str> {
        self.automations.iter().filter(|a| a.lives()).map(|a| a.chat.as_str()).collect()
    }

    /// The threads that are not old, or in which something works or waits for the person. What an agent does counts for its thread.
    pub fn awake(&self) -> HashSet<&str> {
        let since = now() - OLD;
        let own = self.sessions.iter().filter(|s| s.updated >= since || s.runs() || !s.waits.is_empty()).map(|s| if s.is_agent() { &s.chat } else { &s.id });
        let goals = self.goals.iter().flatten().filter(|g| g.is_open() && !g.waits.is_empty()).flat_map(|g| &g.threads).map(|h| &h.id);
        let asks = self.for_person().filter(|q| !q.offer).map(|q| &q.thread);
        own.chain(goals).chain(asks).map(String::as_str).collect()
    }
}

impl App {
    pub fn thread_list(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let (mut automated, mut pinned, mut others) = (vec![], vec![], vec![]);
        let mut old = 0;
        for (on, w) in self.all.with_threads(&self.swarm, cx) {
            let s = on.read(cx);
            let (runs, awake) = (w.automated(), w.awake());
            old += w.older.len();
            let open = if self.swarm == *on { s.open_thread() } else { "" };
            for x in w.threads() {
                let id = x.id.as_str();
                match () {
                    _ if runs.contains(id) => automated.push((on, x)),
                    _ if s.is_pinned(id) => pinned.push((on, x)),
                    _ if awake.contains(id) || id == open => others.push((on, x)),
                    _ => {
                        old += 1;
                        if self.old_threads {
                            others.push((on, x));
                        }
                    }
                }
            }
        }
        let plain = automated.is_empty() && pinned.is_empty();
        let (mut list, mut i) = (col().gap(px(1.)), 0);
        for (name, mut part) in [("Automations", automated), ("Pinned", pinned), ("Threads", others)] {
            if part.is_empty() {
                continue;
            }
            part.sort_by_key(|(_, x)| -x.updated);
            list = list.when(!plain, |d| d.child(heading(&t, name).px(px(10.)).pt(px(if i == 0 { 0. } else { 10. })).pb(px(3.))));
            for (on, x) in part {
                list = list.child(self.thread_row(i, on, x, cx).relative().children(self.pin(on, x, cx)));
                i += 1;
            }
        }
        list.when(old > 0, |d| d.child(self.old_line(old, cx)))
    }

    /// How many are old, and the way to see them or not.
    fn old_line(&self, n: usize, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let (about, does) = if self.old_threads { (count(n, "old thread"), "Hide") } else { (format!("{} hidden", count(n, "old thread")), "Show") };
        row()
            .id("old-threads")
            .px(px(10.))
            .py(px(7.))
            .justify_between()
            .rounded(t.round(8.))
            .cursor_pointer()
            .hover(move |s| s.bg(t.hover))
            .child(small(&t, about))
            .child(small(&t, does))
            .on_click(cx.listener(|a, _, _, cx| {
                a.old_threads = !a.old_threads;
                for on in a.all.iter() {
                    on.update(cx, |s, cx| s.show_old(a.old_threads, cx));
                }
                cx.notify();
            }))
    }

    /// In place of the time while the mouse is on the row. None if its Swarm cannot keep it now.
    fn pin(&self, on: &Entity<Swarm>, x: &Session, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let s = on.read(cx);
        if !s.is_up() {
            return None;
        }
        let pinned = s.is_pinned(&x.id);
        let name = gpui::ElementId::Name(format!("pin-{}", key(on, &x.id)).into());
        let (on, id) = (on.clone(), x.id.clone());
        let button = chip(&t, name, if pinned { "Unpin" } else { "Pin" }).px(px(7.)).py(px(0.)).line_height(px(18.)).on_click(cx.listener(move |_, _, _, cx| {
            cx.stop_propagation(); // the row opens the thread
            on.update(cx, |s, cx| s.pin(&id, !pinned, cx));
        }));
        Some(row().absolute().top(px(7.)).right(px(10.)).rounded(t.round(6.)).bg(t.panel).invisible().group_hover("line", |s| s.visible()).child(button))
    }
}
