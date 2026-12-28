//! What goes on now: how many work, for whom, what they do, what it costs, and the
//! buttons that stop them. It is in short at the left on every page, and in full on a page
//! of its own.

use std::collections::HashSet;
use std::time::Duration;

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, Entity, FontWeight, Stateful, div, px};

use super::Page;
use super::parts::{heading, sign, stat};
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

    /// Stops an agent or a thread with its agents, or without a computer everything on all of
    /// them. If it is more than one, the button first asks whether the person is sure.
    pub fn stop(&self, place: &'static str, on: Option<&Entity<Swarm>>, id: &str, n: usize, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let key = format!("{place}{}", on.map_or(String::new(), |on| key(on, id)));
        let sure = self.stopping.as_ref() == Some(&key);
        let label = match (sure, on.is_none()) {
            (true, _) => format!("Stop {n}?"),
            (_, true) => "Stop all".into(),
            _ => "Stop".into(),
        };
        let (on, to) = (on.cloned(), id.to_string());
        chip(&t, gpui::ElementId::Name(format!("stop-{key}").into()), label)
            .px(px(7.))
            .py(px(0.))
            .line_height(px(18.))
            .when(sure, |d| d.border_color(t.err).text_color(t.err))
            .on_click(cx.listener(move |a, _, _, cx| {
                cx.stop_propagation(); // it can be in a row that opens something
                if n > 1 && a.stopping.as_ref() != Some(&key) {
                    a.stopping = Some(key.clone());
                    let key = key.clone();
                    cx.spawn(async move |this, cx| {
                        cx.background_executor().timer(Duration::from_secs(4)).await;
                        let _ = this.update(cx, |a, cx| {
                            if a.stopping.as_ref() == Some(&key) {
                                a.stopping = None;
                                cx.notify();
                            }
                        });
                    })
                    .detach();
                } else {
                    a.stopping = None;
                    let all: Vec<_> = match &on {
                        Some(on) => vec![on.clone()],
                        None => a.all.iter().filter(|on| on.read(cx).is_up()).cloned().collect(),
                    };
                    for on in all {
                        on.update(cx, |s, cx| s.halt(&to, true, cx));
                    }
                }
                cx.notify();
            }))
    }

    /// The short form at the left.
    pub fn now_card(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let (working, all) = (self.all.working(cx), self.all.running(cx));
        let (asks, busy, lost) = (self.all.asking(cx), self.all.busy(cx), self.all.lost(cx));
        let leads = busy.iter().filter(|(_, (_, x))| x.leads).count();
        let first = match (working, leads, asks.len()) {
            (0, 0, 0) => "Nothing is running".to_string(),
            (0, _, _) => "None working".into(),
            (n, _, _) => format!("{n} working"),
        };
        let asleep = busy.len() - leads;
        let lead = match (leads, asleep) {
            (0, 0) => None,
            (0, 1) => Some("Orchestrator asleep".into()),
            (1, 0) => Some("Orchestrator working".into()),
            (0, n) => Some(format!("{n} Orchestrators asleep")),
            (n, 0) => Some(format!("{n} Orchestrators working")),
            (n, z) => Some(format!("{} Orchestrators, {z} asleep", n + z)),
        };
        let (finished, failed) = (self.all.finished_today(cx), self.all.failed_today(cx));
        let mut done = format!("{finished} done today");
        if failed > 0 {
            done += &format!(", {failed} failed");
        }
        // Each computer can be paused alone, such as from a terminal there.
        let (paused, go) = (self.all.with_automations(true, cx), self.all.with_automations(false, cx));
        let names = |list: &[&Entity<Swarm>]| list.iter().map(|on| self.all.there(on, cx)).collect::<Vec<_>>().join(", ");
        let rest = if go.is_empty() { "Automations are paused".to_string() } else { format!("Paused on {}", names(&paused)) };
        let line = |text: String| row().child(cut(13., text).text_color(t.faint));
        col()
            .id("now")
            .px(px(11.))
            .py(px(9.))
            .gap(px(2.))
            .rounded(t.round(9.))
            .when(self.page == Page::Now, |d| d.bg(t.pick))
            .cursor_pointer()
            .hover(move |s| s.bg(t.hover))
            .on_click(cx.listener(|a, _, window, cx| a.show(Page::Now, window, cx)))
            .child(
                row()
                    .h(px(24.))
                    .gap(px(8.))
                    .child(if all > 0 { sign(&t, State::Working) } else { sign(&t, State::Stopped) })
                    .child(cut(14., first).font_weight(FontWeight::BOLD))
                    .when(all > 0, |d| d.child(self.stop("card", None, "", all, cx))),
            )
            .children(asks.first().map(|(on, x)| {
                let (on, id) = ((*on).clone(), x.id.clone());
                let text = if asks.len() == 1 { "1 waits for you".to_string() } else { format!("{} wait for you", asks.len()) };
                row().id("wait").gap(px(8.)).cursor_pointer().text_size(px(13.)).line_height(px(21.)).text_color(t.accent).hover(|s| s.underline()).child(sign(&t, State::Asks)).child(text).on_click(cx.listener(move |a, _, window, cx| {
                    cx.stop_propagation();
                    a.open(&on, &id, window, cx)
                }))
            }))
            .when(!lost.is_empty(), |d| d.child(line(format!("No answer from {}", names(&lost)))))
            .children(lead.map(line))
            .when(finished + failed > 0, |d| d.child(line(done)))
            .children(self.next(cx).filter(|_| all == 0).map(line))
            .when(!paused.is_empty(), |d| {
                d.child(row().justify_between().child(cut(13., rest).text_color(t.faint)).child(link(&t, "go-on", "Go on").py(px(1.)).on_click(cx.listener(|a, _, _, cx| {
                    cx.stop_propagation();
                    a.pause_all(false, cx)
                }))))
            })
            .child(row().justify_between().child(small(&t, "Today")).child(small(&t, self.all.used_today(cx).cost().0).text_color(t.text)))
            .into_any_element()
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
                            .on_click(cx.listener(move |a, _, window, cx| a.open(&to, &id, window, cx))),
                    )
                    .children(self.tag(on, cx))
                    .child(small(&t, format!("{} · {}", x.lead(), x.agents())).flex_none())
                    .child(small(&t, dollars(x.cost)).flex_none().text_color(t.text))
                    .child(self.stop("page", Some(on), &chat.id, x.runs(), cx));
                panel(&t).px(px(6.)).py(px(11.)).gap(px(6.)).child(head.pb(px(4.))).gap(px(0.)).children(mine.into_iter().take(MOST).map(|a| self.agent_row("now", on, a, cx))).when(more > 0, |d| d.child(small(&t, format!("and {more} more")).px(px(34.))))
            }))
            .when(!alone.is_empty(), |d| d.child(panel(&t).px(px(6.)).py(px(11.)).gap(px(6.)).child(heading(&t, "Without a thread").px(px(10.))).children(alone.iter().map(|(on, a)| self.agent_row("alone", on, a, cx)))));
        div().id("now-page").size_full().overflow_y_scroll().child(row().justify_center().px(px(28.)).py(px(24.)).child(page)).into_any_element()
    }

    /// The numbers and the button at the end of an agent's row: how long it works, what it
    /// has cost, and stop.
    /// The button is there under the mouse, or a long list would be full of them.
    pub fn agent_end(&self, place: &'static str, on: &Entity<Swarm>, x: &Session, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let runs = x.runs() && on.read(cx).is_up();
        row()
            .flex_none()
            .gap(px(10.))
            .when(runs, |d| d.child(small(&t, long(x.since))))
            .when(x.cost_nanos > 0, |d| d.child(small(&t, dollars(x.cost_nanos))))
            .when(runs, |d| d.child(self.stop(place, Some(on), &x.id, 1, cx).invisible().group_hover("line", |s| s.visible())))
    }
}
