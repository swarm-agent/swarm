//! What goes on now: how many work, for whom, what they do and what it costs. Stopping them is
//! in does.rs. What stands of it at the left is in list.rs.

use std::collections::HashSet;

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, Entity, FontWeight, SharedString, div, px};

use super::parts::{Tip, heading, stat};
use crate::app::App;
use crate::computers::key;
use crate::kit::*;
use crate::state::{Swarm, now};
use crate::swarm::Session;
use crate::world::{State, World, dollars, until};

/// Most agents of one thread that the page shows.
const MOST: usize = 60;

/// Everything of one thread that counts for how it stands.
pub struct Thread {
    pub agents: usize,
    pub working: usize,
    pub asks: usize,
    /// The Orchestrator itself is busy.
    pub leads: bool,
    /// With its agents.
    pub cost: i64,
}

impl Thread {
    pub fn runs(&self) -> usize {
        self.working + self.asks + self.leads as usize
    }

    /// The Orchestrator sleeps while its agents work: it wakes up when one has ended.
    pub fn lead(&self) -> &'static str {
        match () {
            _ if self.leads => "Orchestrator working",
            _ if self.runs() > 0 => "Orchestrator asleep",
            _ => "Orchestrator done",
        }
    }

    pub fn agents(&self) -> String {
        match (self.agents, self.working) {
            (0, _) => "No agents".into(),
            (n, 0) => count(n, "agent"),
            (n, on) => format!("{on} of {} working", count(n, "agent")),
        }
    }
}

impl World {
    pub fn thread(&self, chat: &Session) -> Thread {
        let mut t = Thread { agents: 0, working: 0, asks: 0, leads: false, cost: self.spent.get(&chat.id).copied().unwrap_or(0) };
        for s in &self.sessions {
            let state = s.state();
            if s.id == chat.id {
                t.leads = s.runs();
            } else if s.is_agent() && s.chat == chat.id {
                t.agents += 1;
                t.working += (state == State::Working) as usize;
                t.asks += (state == State::Asks) as usize;
            }
        }
        t
    }

    /// Threads in which something works, the busiest first.
    pub fn busy(&self) -> Vec<(&Session, Thread)> {
        let on: HashSet<&str> = self.sessions.iter().filter(|s| s.runs()).map(|s| if s.is_agent() { s.chat.as_str() } else { s.id.as_str() }).collect();
        let mut list: Vec<_> = self.sessions.iter().filter(|s| s.kind == "chat" && on.contains(s.id.as_str())).map(|s| (s, self.thread(s))).filter(|(_, t)| t.runs() > 0).collect();
        list.sort_by_key(|(s, t)| (std::cmp::Reverse(t.asks), std::cmp::Reverse(t.runs()), -s.updated));
        list
    }

    /// Threads that the companion began and the person did not take over, in which the Orchestrator or an agent works.
    pub fn led(&self) -> usize {
        let own = self.sessions.iter().filter(|s| s.is_led() && s.taken().is_none());
        own.filter(|s| s.state() == State::Working || self.working(|a| a.chat == s.id) > 0).count()
    }

    pub fn failed_today(&self) -> usize {
        self.sessions.iter().filter(|s| s.is_agent() && s.state() == State::Failed && s.since >= crate::world::clock(now()).1).count()
    }
}

/// How long something takes already: "4m", "1h 12m".
fn long(since: i64) -> String {
    let s = (now() - since).max(0) / 1000;
    match s {
        0..60 => format!("{s}s"),
        60..3600 => format!("{}m", s / 60),
        _ => format!("{}h {}m", s / 3600, s / 60 % 60),
    }
}

impl App {
    /// Nothing else says what comes next, if nothing works.
    fn next(&self, cx: &Context<Self>) -> Option<String> {
        let (_, a) = self.all.automations(cx).into_iter().find(|(on, a)| {
            let s = on.read(cx);
            s.is_up() && !s.all_paused() && a.comes(false)
        })?;
        Some(format!("Next: {}, {}", until(a.at), a.name))
    }

    /// Everything that works, thread by thread.
    pub fn now_page(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let (busy, asks) = (self.all.busy(cx), self.all.asking(cx).len());
        let (cost, about) = self.all.used_today(cx).cost();
        let tile = |d: Div| panel(&t).flex_1().min_w_0().px(px(16.)).py(px(13.)).child(d);
        let failed = self.all.failed_today(cx);
        let tiles = div()
            .flex()
            .gap(px(12.))
            .child(tile(stat(&t, "Agents working", self.all.working(cx).to_string(), if asks == 0 { "none waits for you".into() } else { format!("{asks} more for you to look at") })))
            .child(tile(stat(&t, "Finished today", self.all.finished_today(cx).to_string(), if failed == 0 { "none failed".into() } else { format!("{failed} failed") })))
            .child(tile(stat(&t, "Cost today", cost, about)));
        let alone = self.all.alone(cx);
        let problems = self.all.iter().map(|on| on.read(cx).problem.clone()).filter(|p| !p.is_empty());
        let page = col()
            .w_full()
            .min_w_0()
            .max_w(px(840.))
            .gap(px(16.))
            .child(tiles)
            .children(problems.map(|p| small(&t, p).text_color(t.err)))
            .when(busy.is_empty() && alone.is_empty(), |d| d.child(panel(&t).p(px(16.)).child(small(&t, self.next(cx).unwrap_or("Nothing is running. Agents show up here as soon as they work.".into())))))
            .children(busy.iter().map(|(on, (chat, x))| {
                let (to, id) = ((*on).clone(), chat.id.clone());
                let name = SharedString::from(chat.name());
                let mine = on.read(cx).world().agents(|a| a.chat == chat.id && a.runs());
                let more = mine.len().saturating_sub(MOST);
                let head = row()
                    .gap(px(12.))
                    .px(px(10.))
                    .child(
                        row()
                            .id(gpui::ElementId::Name(format!("busy-{}", key(on, &id)).into()))
                            .flex_1()
                            .min_w_0()
                            .cursor_pointer()
                            .hover(move |s| s.text_color(t.accent))
                            .child(cut(15., chat.name()).font_weight(FontWeight::BOLD))
                            .when_some(self.does_hint(on, chat, x.runs(), cx), |d, hint| d.tooltip(move |_, cx| cx.new(|_| Tip(t, vec![name.clone(), hint.clone()])).into()))
                            .on_click(cx.listener(move |a, _, window, cx| a.open(&to, &id, window, cx))),
                    )
                    .children(self.tag(on, cx))
                    .child(small(&t, format!("{} · {}", x.lead(), x.agents())).flex_none())
                    .child(small(&t, dollars(x.cost)).flex_none().text_color(t.text));
                let head = self.with_does(head, on, &chat.id, cx);
                panel(&t).px(px(6.)).py(px(11.)).gap(px(6.)).child(head.pb(px(4.))).gap(px(0.)).children(mine.into_iter().take(MOST).map(|a| self.agent_row("now", on, a, cx))).when(more > 0, |d| d.child(small(&t, format!("and {more} more")).px(px(34.))))
            }))
            .when(!alone.is_empty(), |d| d.child(panel(&t).px(px(6.)).py(px(11.)).gap(px(6.)).child(heading(&t, "Without a thread").px(px(10.))).children(alone.iter().map(|(on, a)| self.agent_row("alone", on, a, cx)))));
        div().id("now-page").size_full().overflow_y_scroll().child(row().justify_center().px(px(28.)).py(px(24.)).child(page)).into_any_element()
    }

    /// The numbers at the end of an agent's row: how long it works, and what it has cost.
    pub fn agent_end(&self, on: &Entity<Swarm>, x: &Session, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let runs = x.runs() && on.read(cx).is_up();
        row().flex_none().gap(px(10.)).when(runs, |d| d.child(small(&t, long(x.since)))).when(x.cost_nanos > 0, |d| d.child(small(&t, dollars(x.cost_nanos))))
    }
}
