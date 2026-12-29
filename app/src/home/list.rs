//! The list of threads: the pinned ones, those of today, and at the end the line that leads to the older ones.
//! And the archive, a page of its own.

use std::collections::HashSet;

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, ElementId, Entity, SharedString, Stateful, div, px};

use super::Page;
use super::parts::{brief, heading, sign};
use crate::app::App;
use crate::computers::{There, key};
use crate::icons::icon;
use crate::kit::*;
use crate::state::{Swarm, now};
use crate::swarm::{Automation, Session};
use crate::world::{OLD, State, World, clock, dollars};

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

    /// Threads in which the Orchestrator or an agent works, and agents that work without one. What waits for the person does not.
    fn at_work(&self) -> Vec<&Session> {
        let works = |s: &&Session| s.state() == State::Working && !s.waits_in_chrome();
        let on: HashSet<&str> = self.sessions.iter().filter(works).map(Session::thread).collect();
        self.sessions.iter().filter(|s| s.kind == "chat" && on.contains(s.id.as_str())).chain(self.alone().filter(works)).collect()
    }

    /// Those in which something works or waits for the person, also while they are in the archive.
    fn stirring(&self) -> HashSet<&str> {
        let own = self.sessions.iter().filter(|s| s.runs() || !s.waits.is_empty() || s.waits_in_chrome() || s.uses_chrome()).map(Session::thread);
        let goals = self.goals.iter().flatten().filter(|g| g.is_open() && !g.waits.is_empty()).flat_map(|g| &g.threads).map(|h| h.id.as_str());
        let asks = self.for_person().filter(|q| !q.offer).map(|q| q.thread.as_str());
        own.chain(goals).chain(asks).collect()
    }
}

/// The threads at the left, over all computers. Agents without a thread are among them while they work.
#[derive(Default)]
pub struct Stand<'a> {
    pub works: There<'a, &'a Session>,
    pinned: There<'a, &'a Session>,
    /// Something happened in them today, or they work or wait.
    today: There<'a, &'a Session>,
    older: There<'a, &'a Session>,
    /// Older ones of which only the ID is known.
    unread: usize,
    /// In how many something works or happened today, pinned or not.
    pub active: usize,
}

/// The word above a part of the left side.
pub fn part(t: &Theme, name: &'static str, first: bool) -> Div {
    heading(t, name).text_size(px(12.)).px(px(8.)).pt(px(if first { 6. } else { 10. })).pb(px(3.))
}

impl Session {
    /// Its own ID, and of an agent that of its thread.
    fn thread(&self) -> &str {
        if self.is_agent() { &self.chat } else { &self.id }
    }
}

impl App {
    /// The automations that the left side lists, those that need the person first. One that ended has nothing more to say there.
    pub fn routines<'a>(&'a self, cx: &'a Context<Self>) -> There<'a, &'a Automation> {
        let all = self.all.with_threads(&self.swarm, cx).into_iter().flat_map(|(on, w)| w.automations.iter().map(move |a| (on, a)));
        let mut list: Vec<_> = all.filter(|(_, a)| a.lives() || a.soon || a.calls() || a.state == "running").collect();
        list.sort_by_key(|(_, a)| (!a.calls(), a.paused, a.order()));
        list
    }

    /// All threads, and which of them work. Those of automations are only counted: they have lines of their own.
    pub fn stand<'a>(&'a self, cx: &'a Context<Self>) -> Stand<'a> {
        let day = clock(now()).1;
        let mut all = Stand::default();
        let routines = self.routines(cx);
        for (on, w) in self.all.with_threads(&self.swarm, cx) {
            let s = on.read(cx);
            // Elsewhere nobody knows what goes on.
            let works: Vec<_> = if s.is_up() { w.at_work() } else { vec![] };
            let on_it: HashSet<&str> = works.iter().map(|x| x.id.as_str()).collect();
            let today: HashSet<&str> = w.sessions.iter().filter(|x| x.updated >= day).map(Session::thread).collect();
            let stirring = w.stirring();
            let listed = w.threads();
            let automated = |id: &str| routines.iter().any(|(o, a)| *o == on && a.chat == id);
            let others = works.iter().filter(|x| !listed.iter().any(|l| l.id == x.id));
            all.active += others.clone().count();
            all.today.extend(others.map(|x| (on, *x)));
            for x in listed {
                let id = x.id.as_str();
                let now = on_it.contains(id) || stirring.contains(id);
                if s.is_archived(id) && !now {
                    continue;
                }
                all.active += (on_it.contains(id) || today.contains(id)) as usize;
                match () {
                    _ if automated(id) => {}
                    _ if s.is_pinned(id) => all.pinned.push((on, x)),
                    _ if now || today.contains(id) => all.today.push((on, x)),
                    _ => all.older.push((on, x)),
                }
            }
            all.unread += w.older.iter().filter(|id| !s.is_archived(id) && !automated(id)).count();
            all.works.extend(works.into_iter().map(|x| (on, x)));
        }
        for list in [&mut all.pinned, &mut all.today, &mut all.older] {
            list.sort_by_key(|(_, x)| -x.updated);
        }
        // They keep their places while they work.
        all.works.sort_by_key(|(_, x)| -x.since);
        all
    }

    /// `below` says that something stands above it that is not part of it. Those of `waiting`, and those that work, have a line there
    /// already.
    pub fn thread_list(&self, mut all: Stand, below: bool, waiting: &[String], cx: &Context<Self>) -> Div {
        let t = self.theme;
        for list in [&mut all.pinned, &mut all.today, &mut all.older] {
            list.retain(|(on, x)| !waiting.contains(&key(on, &x.id)) && !all.works.iter().any(|(o, w)| o == on && w.id == x.id));
        }
        let lines = |list: &There<&Session>| -> Vec<_> { list.iter().map(|(on, x)| self.thread_line(on, x, false, cx)).collect() };
        let old = all.older.len() + all.unread;
        // The open one is there also while the others are not.
        let older: There<&Session> = all.older.into_iter().filter(|(on, x)| self.old_threads || self.swarm == **on && on.read(cx).open_thread() == x.id).collect();
        let pins = !all.pinned.is_empty();
        col()
            .when(pins, |d| d.child(part(&t, "Pinned", !below)).children(lines(&all.pinned)))
            .when((pins || below) && !all.today.is_empty(), |d| d.child(part(&t, "Today", false)))
            .children(lines(&all.today))
            .when(old > 0, |d| d.child(self.old_line(old, cx).when(pins || below, |d| d.mt(px(6.)))).children(lines(&older)))
    }

    /// The way to the older ones, and how many there are.
    fn old_line(&self, n: usize, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        self.left_line("old-threads", icon(if self.old_threads { "open" } else { "closed" }, 14., t.muted)).child(cut(13.5, "Older").text_color(t.muted)).child(small(&t, n.to_string()).text_size(px(12.)).flex_none()).on_click(cx.listener(|a, _, _, cx| {
            a.old_threads = !a.old_threads;
            for on in a.all.iter() {
                on.update(cx, |s, cx| s.show_old(a.old_threads, cx));
            }
            cx.notify();
        }))
    }

    /// One thread at the left, or an agent without one: how it is, its title and how long ago something happened. One that stands
    /// under "Working now" says how many work and what it cost instead. All else is under the mouse.
    pub fn thread_line(&self, on: &Entity<Swarm>, x: &Session, works: bool, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let s = on.read(cx);
        let (w, up) = (s.world(), s.is_up());
        let about = w.thread(x);
        let runs = if up { about.runs().max(x.runs() as usize) } else { 0 };
        let mark = match x.state() {
            _ if works => sign(&t, State::Working),
            _ if up && (about.asks > 0 || x.asks.is_some() || x.waits_in_chrome()) => sign(&t, State::Asks),
            // Not the sign of a command that waits.
            _ if up && w.has_question(&x.id) => sign(&t, State::Waiting),
            _ if runs > 0 => sign(&t, State::Working),
            state @ (State::Failed | State::Stopped) => sign(&t, state),
            _ => row().size(px(14.)).justify_center().child(div().size(px(4.)).rounded_full().bg(t.faint.opacity(0.6))),
        };
        let mut tip: Vec<SharedString> = vec![x.name().into()];
        if !x.is_agent() {
            let name = w.leader_name();
            tip.push(match () {
                _ if x.is_led() && x.taken().is_some() => format!("{name} began this, and you took it over"),
                _ if x.is_led() => format!("{name} began this"),
                _ if w.automated().contains(x.id.as_str()) => "An automation runs here".into(),
                _ => "You began this".into(),
            }.into());
            tip.push(if runs > 0 { format!("{}, {}", about.agents(), about.lead()) } else { about.agents() }.into());
        }
        let at = [self.all.label(on, cx).map(|c| format!("On {c}")), (about.cost > 0).then(|| dollars(about.cost))];
        tip.extend(Some(at.into_iter().flatten().collect::<Vec<_>>().join(", ")).filter(|l| !l.is_empty()).map(Into::into));
        let open = self.page == Page::Thread && self.swarm == *on && s.open_thread() == x.id;
        let sure = self.stopping == Some(format!("row{}", key(on, &x.id)));
        let mut does: Vec<AnyElement> = vec![];
        does.extend((runs > 0).then(|| self.stop("row", Some(on), &x.id, runs, cx).into_any_element()));
        does.extend((up && !x.is_agent()).then(|| self.keeps(on, x, cx)).into_iter().flatten());
        // Its dot says it for one that works.
        let end = match works {
            true => Some(if x.is_agent() { x.cost_nanos } else { about.cost }).filter(|n| *n > 0).map(dollars),
            false => (runs == 0).then(|| brief(x.updated)),
        };
        let says = match about.working {
            _ if !works => None,
            _ if x.is_agent() => Some(self.what(on, x, cx)),
            0 => Some(about.lead().into()),
            // Its line is right below.
            1 => None,
            n if n == about.agents => Some(format!("{n} agents working")),
            _ => Some(about.agents()),
        };
        let signs = self.voice_mark(on, &x.id).is_some() as usize + (up && x.uses_chrome()) as usize;
        let beside = end.as_ref().map_or(0., |end| self.takes(end, cx)) + signs as f32 * 26.;
        let (to, id) = (on.clone(), x.id.clone());
        self.left_line(ElementId::Name(format!("thread-{}", key(on, &x.id)).into()), mark)
            .when(!up, |d| d.opacity(0.55))
            .when(open, |d| d.bg(t.pick))
            .children(self.voice_mark(on, &x.id))
            .child(self.words_and(13.5, &x.name(), says, beside, 0., cx))
            .children(self.chrome_mark(x).filter(|_| up))
            .children(end.map(|end| small(&t, end).text_size(px(12.)).flex_none()))
            .when(!does.is_empty(), |d| d.child(self.at_end(does).when(sure, |d| d.visible())))
            .tooltip(self.tip_beside(tip))
            .on_click(cx.listener(move |a, _, window, cx| a.open(&to, &id, window, cx)))
    }

    /// The buttons that archive and pin a thread.
    fn keeps(&self, on: &Entity<Swarm>, x: &Session, cx: &Context<Self>) -> [AnyElement; 2] {
        let s = on.read(cx);
        let one = |what: &str, picture, tip, does: fn(&mut Swarm, &str, &mut Context<Swarm>)| {
            let (on, id) = (on.clone(), x.id.clone());
            self.small_button(ElementId::Name(format!("{what}-{}", key(&on, &id)).into()), picture, tip).on_click(cx.listener(move |_, _, _, cx| {
                cx.stop_propagation(); // the line opens the thread
                on.update(cx, |s, cx| does(s, &id, cx));
            })).into_any_element()
        };
        // One that works is in sight although it is in the archive.
        let archive = if s.is_archived(&x.id) { one("archive", "archive", "Take out of the archive", |s, id, cx| s.archive(id, false, cx)) } else { one("archive", "archive", "Archive", |s, id, cx| s.archive(id, true, cx)) };
        let pin = if s.is_pinned(&x.id) { one("pin", "unpin", "Unpin", |s, id, cx| s.pin(id, false, cx)) } else { one("pin", "pin", "Pin", |s, id, cx| s.pin(id, true, cx)) };
        [archive, pin]
    }

    /// The way out of the archive. None if the thread is not in it, or its Swarm cannot keep that now. `place` tells the buttons
    /// for one thread apart.
    pub fn take_out(&self, place: &str, on: &Entity<Swarm>, x: &Session, cx: &Context<Self>) -> Option<Stateful<Div>> {
        let s = on.read(cx);
        let name = ElementId::Name(format!("archive-{place}-{}", key(on, &x.id)).into());
        let (to, id) = (on.clone(), x.id.clone());
        (s.is_up() && s.is_archived(&x.id)).then(|| {
            small_chip(&self.theme, name, "Unarchive").on_click(cx.listener(move |_, _, _, cx| {
                cx.stop_propagation(); // the row opens the thread
                to.update(cx, |s, cx| s.archive(&id, false, cx));
            }))
        })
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
            (0, 0) => "Nothing is in the archive. Its button is in the line of a thread while the mouse is there: it takes the thread off the list, and stops and deletes nothing.",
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
