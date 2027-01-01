//! What the left side says of today, over all computers: how much works and what it cost, each thread and agent that works
//! now, and the last things that were done. All of it is what Swarm says anyway; no model sums it up.

use gpui::prelude::*;
use gpui::{Context, Div, ElementId, Entity, SharedString, Stateful, div, px};

use super::Page;
use super::list::{Stand, part};
use super::parts::{brief, sign};
use super::sides::Side;
use crate::app::App;
use crate::computers::{There, key};
use crate::kit::*;
use crate::state::{Swarm, now};
use crate::swarm::{Automation, Session};
use crate::world::{State, World, clock, dollars};

/// So many threads that work have a line. The page Running now has them all.
const THREADS: usize = 8;
/// With no more agents at work than this, each has a line that says what it does. If not, only the first of each thread have one.
const ALL: usize = 8;
const FIRST: usize = 3;
/// With more threads than this only one agent of each has a line, so that what comes below is not far away.
const CLOSE: usize = 3;
/// So much of what was done is there without a click, and with one.
const DONE: [usize; 2] = [4, 60];
/// Agents stand so much further in than their thread.
const IN: f32 = 14.;

impl World {
    /// What works for a thread now. What waits for the person is above.
    fn workers(&self, chat: &str) -> Vec<&Session> {
        self.agents(|a| a.chat == chat && a.state() == State::Working && !a.waits_in_chrome())
    }
}

impl App {
    /// How many work at this moment, and what today cost.
    pub fn status(&self, all: &Stand, cx: &Context<Self>) -> Option<Stateful<Div>> {
        let t = self.theme;
        if !self.all.iter().any(|on| on.read(cx).loaded) {
            return None;
        }
        let (agents, threads) = (self.all.working(cx), all.works.len());
        let works = match (agents, threads) {
            (0, 0) => "Nothing running".into(),
            (0, n) => format!("{} working", count(n, "thread")),
            (n, _) => format!("{} working", count(n, "agent")),
        };
        let (cost, about) = self.all.used_today(cx).cost();
        let tip = vec!["Cost today, on all computers".into(), about.into(), "Click to see all that runs".into()];
        let room = self.width(Side::Threads) - 17. - 38.;
        let fits = |cost: &str| f32::from(wide(&t, 12.5, &works, cx) + wide(&t, 12.5, cost, cx)) + 8. <= room;
        // The line above says "today" too.
        let (long, beside) = (format!("{cost} today"), fits(&cost));
        let cost = if !beside || fits(&long) { long } else { cost };
        let d = if beside { row().justify_between() } else { col() };
        let d = d.id("status").flex_none().pl(px(30.)).pr(px(8.)).pb(px(5.)).rounded(t.round(7.)).cursor_pointer().hover(move |s| s.bg(t.hover)).text_size(px(12.5)).line_height(px(20.));
        let one = |text: String| div().flex_none().h(px(20.)).child(text);
        Some(d.child(one(works).text_color(if threads > 0 { t.accent } else { t.muted })).child(one(cost).text_color(t.muted)).tooltip(self.tip_beside(tip)).on_click(cx.listener(|a, _, window, cx| a.show(Page::Now, window, cx))))
    }

    /// Each thread that works, with its agents that do. Those of automations are in the section of those.
    pub fn working_now(&self, all: &Stand, routines: &There<&Automation>, first: bool, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let works: Vec<_> = all.works.iter().filter(|(on, x)| !routines.iter().any(|(o, a)| o == on && a.chat == x.id)).collect();
        if works.is_empty() {
            return None;
        }
        let more = works.len().saturating_sub(THREADS);
        let d = col().child(part(&t, "Working now", first)).children(works.into_iter().take(THREADS).flat_map(|(on, x)| {
            let own = (!x.is_agent()).then(|| self.workers(on, &x.id, all.works.len(), cx)).into_iter().flatten();
            [self.thread_line(on, x, true, cx)].into_iter().chain(own)
        }));
        Some(d.when(more > 0, |d| d.child(self.more_line("works-more", more, 0., cx).on_click(cx.listener(|a, _, window, cx| a.show(Page::Now, window, cx))))))
    }

    /// The agents that work for a thread: what each has to do, what it does now, and what it cost. `threads` is how many work.
    pub fn workers(&self, on: &Entity<Swarm>, chat: &str, threads: usize, cx: &Context<Self>) -> Vec<Stateful<Div>> {
        let t = self.theme;
        let s = on.read(cx);
        if !s.is_up() || chat.is_empty() {
            return vec![];
        }
        let few = self.all.working(cx) <= ALL;
        let list = s.world().workers(chat);
        let more = if few { 0 } else { list.len().saturating_sub(if threads > CLOSE { 1 } else { FIRST }) };
        let shown = list.len() - more;
        let mut lines: Vec<_> = list.into_iter().take(shown).map(|x| {
            let cost = (x.cost_nanos > 0).then(|| dollars(x.cost_nanos));
            let beside = cost.as_ref().map_or(0., |c| self.takes(c, cx));
            let does = self.what(on, x, cx);
            let mut tip: Vec<SharedString> = vec![x.name().into(), does.clone().into()];
            tip.extend(self.does_hint(on, x, 1, cx));
            let open = self.page == Page::Thread && self.swarm == *on && s.open == x.id;
            let (to, id) = (on.clone(), x.id.clone());
            let words = self.words_and(13., &x.name(), Some(does).filter(|does| few && does != "Working"), beside, IN, cx).text_color(t.muted);
            let line = self.left_line(ElementId::Name(format!("works-{}", key(on, &x.id)).into()), sign(&t, State::Working));
            self.with_does(line, on, &x.id, cx).ml(px(IN)).min_h(px(25.)).py(px(3.))
                .when(open, |d| d.bg(t.pick))
                .child(words)
                .children(cost.map(|c| small(&t, c).text_size(px(12.)).flex_none()))
                .tooltip(self.tip_beside(tip))
                .on_click(cx.listener(move |a, _, window, cx| a.open(&to, &id, window, cx)))
        }).collect();
        if more > 0 {
            let (to, id) = (on.clone(), chat.to_string());
            // They are all beside their thread.
            lines.push(self.more_line(ElementId::Name(format!("more-{}", key(on, chat)).into()), more, IN, cx).on_click(cx.listener(move |a, _, window, cx| a.open(&to, &id, window, cx))));
        }
        lines
    }

    /// Says how many have no line.
    fn more_line(&self, id: impl Into<ElementId>, more: usize, inside: f32, cx: &Context<Self>) -> Stateful<Div> {
        self.left_line(id, div()).ml(px(inside)).min_h(px(25.)).py(px(3.)).child(self.words(12.5, &format!("and {more} more"), inside, cx).text_color(self.theme.faint))
    }

    /// The last things that were done today: agents, and threads that did it without one. The open list has the threads of today, so
    /// this is not there with it.
    pub fn done_today(&self, routines: &There<&Automation>, first: bool, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let day = clock(now()).1;
        if self.look().list {
            return None;
        }
        let mut done: There<&Session> = vec![];
        let mut failed = 0;
        for (on, w) in self.all.with_threads(&self.swarm, cx) {
            let s = on.read(cx);
            failed += w.failed_today();
            let alone = |x: &Session| x.kind == "chat" && x.automation.is_empty() && !s.is_archived(&x.id) && !x.waits_in_chrome() && !w.has_question(&x.id)
                && !w.sessions.iter().any(|a| a.chat == x.id) && !routines.iter().any(|(o, a)| *o == on && a.chat == x.id);
            done.extend(w.sessions.iter().filter(|x| x.state() == State::Done && x.since >= day && (x.is_agent() || alone(x))).map(|x| (on, x)));
        }
        if done.is_empty() && failed == 0 {
            return None;
        }
        done.sort_by_key(|(_, x)| -x.since);
        let n = done.len();
        let most = DONE[self.all_done as usize];
        let sum = if failed > 0 { format!("{n}, {failed} failed") } else { n.to_string() };
        let head = row().justify_between().items_end().pr(px(8.)).child(part(&t, "Done today", first)).child(small(&t, sum).text_size(px(12.)).pb(px(3.)));
        let lines = done.into_iter().take(most).map(|(on, x)| {
            let age = brief(x.since);
            let open = self.page == Page::Thread && self.swarm == *on && s_open(on, cx) == x.id;
            let (to, id) = (on.clone(), x.id.clone());
            let mut tip: Vec<SharedString> = vec![x.name().into(), self.what(on, x, cx).into()];
            tip.extend(self.all.label(on, cx).map(|c| format!("On {c}").into()));
            tip.extend(self.does_hint(on, x, 0, cx));
            let line = self.left_line(ElementId::Name(format!("done-{}", key(on, &x.id)).into()), sign(&t, State::Done));
            self.with_does(line, on, &x.id, cx).min_h(px(26.)).py(px(3.))
                .when(open, |d| d.bg(t.pick))
                .child(self.words(13., &x.name(), self.takes(&age, cx), cx).text_color(t.muted))
                .child(small(&t, age).text_size(px(12.)).flex_none())
                .tooltip(self.tip_beside(tip))
                .on_click(cx.listener(move |a, _, window, cx| a.open(&to, &id, window, cx)))
        });
        let d = col().child(head).children(lines);
        let more = n.saturating_sub(most);
        Some(d.when(more > 0 || self.all_done && n > DONE[0], |d| {
            let line = if self.all_done && more == 0 { self.left_line("done-more", div()).min_h(px(25.)).py(px(3.)).child(self.words(12.5, "Show fewer", 0., cx).text_color(t.faint)) } else { self.more_line("done-more", more, 0., cx) };
            d.child(line.on_click(cx.listener(|a, _, _, cx| {
                a.all_done = !a.all_done;
                cx.notify();
            })))
        }))
    }
}

/// What is open there: a thread or an agent.
fn s_open<'a>(on: &Entity<Swarm>, cx: &'a Context<App>) -> &'a str {
    &on.read(cx).open
}
