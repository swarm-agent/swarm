//! The list of threads: those with an automation, the pinned ones, the others, and at the end the line about the old ones.
//! And the archive, a page of its own.

use std::collections::HashSet;

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, Entity, Stateful, div, px};

use super::parts::heading;
use crate::app::App;
use crate::computers::{There, key};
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
        let new = self.sessions.iter().filter(|s| s.updated >= since).map(Session::thread);
        new.chain(self.stirring()).collect()
    }

    /// Those in which something works or waits for the person, also while they are in the archive.
    fn stirring(&self) -> HashSet<&str> {
        let own = self.sessions.iter().filter(|s| s.runs() || !s.waits.is_empty() || s.waits_in_chrome() || s.uses_chrome()).map(Session::thread);
        let goals = self.goals.iter().flatten().filter(|g| g.is_open() && !g.waits.is_empty()).flat_map(|g| &g.threads).map(|h| h.id.as_str());
        let asks = self.for_person().filter(|q| !q.offer).map(|q| q.thread.as_str());
        own.chain(goals).chain(asks).collect()
    }
}

impl Session {
    /// Its own ID, and of an agent that of its thread.
    fn thread(&self) -> &str {
        if self.is_agent() { &self.chat } else { &self.id }
    }
}

impl App {
    pub fn thread_list(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let (mut automated, mut pinned, mut others) = (vec![], vec![], vec![]);
        let mut old = 0;
        for (on, w) in self.all.with_threads(&self.swarm, cx) {
            let s = on.read(cx);
            let (runs, awake, stirring) = (w.automated(), w.awake(), w.stirring());
            old += w.older.iter().filter(|id| !s.is_archived(id)).count();
            let open = if self.swarm == *on { s.open_thread() } else { "" };
            for x in w.threads() {
                let id = x.id.as_str();
                match () {
                    _ if s.is_archived(id) && !stirring.contains(id) => {}
                    _ if runs.contains(id) => automated.push((on, x)),
                    _ if s.is_pinned(id) => pinned.push((on, x)),
                    _ if awake.contains(id) || id == open || s.is_taken_out(id) => others.push((on, x)),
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
                list = list.child(self.thread_row(i, on, x, cx).relative().children(self.moves(on, x, cx)));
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
    fn moves(&self, on: &Entity<Swarm>, x: &Session, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let s = on.read(cx);
        if !s.is_up() {
            return None;
        }
        let pinned = s.is_pinned(&x.id);
        let name = gpui::ElementId::Name(format!("pin-{}", key(on, &x.id)).into());
        let archive = if s.is_archived(&x.id) { self.take_out("row", on, x, cx) } else { Some(self.archives("row", on, x, true, cx)) };
        let (on, id) = (on.clone(), x.id.clone());
        let button = small_chip(&t, name, if pinned { "Unpin" } else { "Pin" }).on_click(cx.listener(move |_, _, _, cx| {
            cx.stop_propagation(); // the row opens the thread
            on.update(cx, |s, cx| s.pin(&id, !pinned, cx));
        }));
        Some(row().gap(px(4.)).absolute().top(px(7.)).right(px(10.)).rounded(t.round(6.)).bg(t.panel).invisible().group_hover("line", |s| s.visible()).children(archive).child(button))
    }

    /// Puts a thread in the archive, or takes it out. `place` tells the buttons for one thread apart.
    fn archives(&self, place: &str, on: &Entity<Swarm>, x: &Session, to: bool, cx: &Context<Self>) -> Stateful<Div> {
        let name = gpui::ElementId::Name(format!("archive-{place}-{}", key(on, &x.id)).into());
        let (on, id) = (on.clone(), x.id.clone());
        small_chip(&self.theme, name, if to { "Archive" } else { "Unarchive" }).on_click(cx.listener(move |_, _, _, cx| {
            cx.stop_propagation(); // the row opens the thread
            on.update(cx, |s, cx| s.archive(&id, to, cx));
        }))
    }

    /// The way out of the archive. None if the thread is not in it, or its Swarm cannot keep that now.
    pub fn take_out(&self, place: &str, on: &Entity<Swarm>, x: &Session, cx: &Context<Self>) -> Option<Stateful<Div>> {
        let s = on.read(cx);
        (s.is_up() && s.is_archived(&x.id)).then(|| self.archives(place, on, x, false, cx))
    }

    /// The threads in the archive, last changed first, and how many more there are of which only the ID is known.
    fn archived<'a>(&'a self, cx: &'a Context<Self>) -> (There<'a, &'a Session>, usize) {
        let (mut list, mut more) = (vec![], 0);
        for (on, w) in self.all.with_threads(&self.swarm, cx) {
            let s = on.read(cx);
            list.extend(w.threads().into_iter().filter(|x| s.is_archived(&x.id)).map(|x| (on, x)));
            more += w.older.iter().filter(|id| s.is_archived(id)).count();
        }
        list.sort_by_key(|(_, x)| -x.updated);
        (list, more)
    }

    /// What stands beside the page's name at the left.
    pub fn archive_side(&self, cx: &Context<Self>) -> String {
        let (list, more) = self.archived(cx);
        match list.len() + more {
            0 => String::new(),
            n => n.to_string(),
        }
    }

    /// The archive of all computers.
    pub fn archive_page(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let (list, more) = self.archived(cx);
        let about = match (list.len(), more) {
            (0, 0) => "Nothing is in the archive. Archive is in the row of a thread while the mouse is there: it takes the thread off the list, and stops and deletes nothing.",
            _ => "A thread is back in the list while something in it works or waits for you, and for good once you write in it.",
        };
        let rows = list.into_iter().enumerate().map(|(i, (on, x))| {
            let up = on.read(cx).is_up();
            self.line(("archived", i), on, x, cx).when(!up, |d| d.opacity(0.55)).child(cut(14.5, x.name())).children(self.tag(on, cx)).child(small(&t, ago(x.updated)).flex_none()).children(self.take_out("page", on, x, cx))
        });
        let rows: Vec<_> = rows.collect();
        let page = col()
            .w_full()
            .min_w_0()
            .max_w(px(840.))
            .gap(px(16.))
            .child(small_words(&t, about))
            .when(!rows.is_empty(), |d| d.child(panel(&t).p(px(6.)).gap(px(1.)).children(rows)))
            .when(more > 0, |d| d.child(small(&t, format!("{} not read yet", count(more, "more thread")))));
        div().id("archive-page").size_full().overflow_y_scroll().child(row().justify_center().px(px(28.)).py(px(24.)).child(page)).into_any_element()
    }
}

/// A button that fits in a row.
fn small_chip(t: &Theme, id: gpui::ElementId, label: &'static str) -> Stateful<Div> {
    chip(t, id, label).px(px(7.)).py(px(0.)).line_height(px(18.))
}
