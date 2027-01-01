//! Work that starts by itself: what there is, what starts it and when, how it went, and the
//! switches for it. New ones are made by asking for them in a thread, and all runs go on there.
//! What a thread waits for outside Swarm is among them, as Swarm keeps it in the same way.

use gpui::prelude::*;
use gpui::{AnyElement, ClickEvent, Context, Div, Entity, FontWeight, div, px};

use super::parts::sign;
use crate::app::App;
use crate::computers::key;
use crate::icons::icon;
use crate::kit::*;
use crate::state::{Swarm, now};
use crate::swarm::{Automation, Outside};
use crate::world::{State, World, clock, dollars, since, until};

const MINUTE: i64 = 60_000;
const DAY: i64 = 24 * 60 * MINUTE;
/// What Swarm wrote when all were paused. It stays there for a while after they go on.
const PAUSED: &str = "The next run waits: all automations are paused";
const LIMIT: &str = "The next run waits: it reached its limit of runs for the day";

impl Automation {
    /// It can start again by itself, once it is not off.
    pub fn lives(&self) -> bool {
        self.at > 0 || !self.after.is_empty() || self.look.is_some()
    }

    /// Why Swarm does not look for a wait now, or empty.
    pub fn rests(&self, all_paused: bool) -> String {
        if all_paused { "It rests: all automations are paused".into() } else { self.why.replace("the person", "you") }
    }

    /// Until when a wait goes on.
    pub fn ends(&self, all_paused: bool) -> String {
        let at = since(self.until);
        if self.rests(all_paused).is_empty() { format!("until {at}") } else { format!("rests, ends {at}") }
    }

    /// A run begins at its time, as far as one can tell.
    pub fn comes(&self, all_paused: bool) -> bool {
        self.look.is_none() && self.at > 0 && !self.paused && (self.after.is_empty() || self.at > now() && self.reason(all_paused).is_empty())
    }

    /// Why the run for the work that went in cannot begin at its time.
    fn held(&self, all_paused: bool) -> &str {
        match () {
            _ if self.after.is_empty() || self.paused || self.new == 0 || self.at == 0 => "",
            _ if all_paused => PAUSED,
            // Swarm looks at it in the moment they go on.
            _ if self.at <= now() && self.why == PAUSED => "",
            _ if self.at <= now() => &self.why,
            // Swarm says it only once the time is there.
            _ if self.most > 0 && self.today >= self.most && self.day == clock(self.at).0[..10] => LIMIT,
            _ => "",
        }
    }

    /// Why it is off, left out a turn, or has to wait.
    fn reason(&self, all_paused: bool) -> &str {
        match self.held(all_paused) {
            "" if self.after.is_empty() || self.paused => &self.why,
            // More went in since it had to wait, which gave it a new time.
            "" if self.new > 0 && self.why != PAUSED => &self.why,
            held => held,
        }
    }

    /// A project of one that starts after work was removed, so it cannot be turned on.
    fn lost(&self, w: &World) -> bool {
        !self.after.is_empty() && (w.project(&self.after).is_none() || !self.project.is_empty() && w.project(&self.project).is_none())
    }

    /// The same at the left, where there is little room.
    pub fn next_in_short(&self, all_paused: bool) -> String {
        match (self.at - now() + MINUTE - 1) / MINUTE {
            _ if self.soon || !self.lives() => String::new(),
            _ if self.paused => "off".into(),
            _ if all_paused => "paused".into(),
            // It waits for new work, or for its thread.
            _ if self.at <= now() || !self.held(false).is_empty() => String::new(),
            min @ 0..60 => format!("in {min}m"),
            min @ 60..1440 => format!("in {}h", min / 60),
            min => format!("in {}d", min / 1440),
        }
    }

    /// What it wants from the person, in one line.
    pub fn wants(&self) -> String {
        let said = || self.said.lines().find(|l| !l.trim().is_empty()).map(|l| l.replace("**", ""));
        match self.state.as_str() {
            _ if self.paused && !self.why.is_empty() => self.why.clone(),
            "question" => said().unwrap_or_else(|| self.result()),
            _ => self.result(),
        }
    }

    /// When the next run begins, in a few words.
    pub fn next(&self, all_paused: bool) -> String {
        match () {
            _ if self.soon => "Waits for its thread".into(),
            _ if !self.lives() => "Ended".into(),
            _ if self.paused => "Off".into(),
            _ if all_paused => "Paused".into(),
            _ if self.after.is_empty() && self.at > now() => format!("Next: {}", until(self.at)),
            _ if self.after.is_empty() => if self.why.is_empty() { "Starting now" } else { "Waits for its thread" }.into(),
            _ if self.new == 0 || self.at == 0 => "Waits for new work".into(),
            _ if !self.held(false).is_empty() => "Held up".into(),
            _ if self.at <= now() => "Starting now".into(),
            _ if !self.reason(false).is_empty() => format!("Next try: {}", until(self.at)),
            _ => format!("Next: {}", until(self.at)),
        }
    }

    /// The work that no run was told of yet.
    fn waiting(&self, w: &World) -> Option<String> {
        let what = match self.new {
            0 => return None,
            1 => "1 new piece of work waits".into(),
            n => format!("{n} new pieces of work wait"),
        };
        Some(match () {
            _ if self.lost(w) => what,
            _ if self.paused => format!("{what} until it is turned on"),
            // Its run could not even begin.
            _ if self.at == 0 => format!("{what} until more goes in or you run it"),
            _ => format!("{what} for the next run"),
        })
    }

    /// What starts it, and where it works.
    pub fn starts(&self, w: &World) -> String {
        let name = |id: &str| w.project(id).map(|p| p.name.clone());
        let gone = || "a project that was removed".to_string();
        let (start, place) = match self.after.is_empty() {
            true => (self.times(), name(&self.project).unwrap_or_default()),
            false => (
                format!("Starts after work went into {}", name(&self.after).unwrap_or_else(gone)),
                match self.project.as_str() {
                    p if p.is_empty() || p == self.after => String::new(),
                    p => format!("works in {}", name(p).unwrap_or_else(gone)),
                },
            ),
        };
        if place.is_empty() { start } else { format!("{start} · {place}") }
    }

    /// When it runs, such as "Weekdays at 07:00".
    fn times(&self) -> String {
        let at = if self.at == 0 { String::new() } else { format!(" at {}", until(self.at).split(' ').next_back().unwrap_or_default()) };
        let days: Vec<_> = self.days.iter().map(|d| d[..1].to_uppercase() + &d[1..]).collect();
        let weekend = self.days.iter().any(|d| d == "sat" || d == "sun");
        match self.every {
            _ if days.len() == 5 && !weekend => format!("Weekdays{at}"),
            _ if days.len() == 7 => format!("Every day{at}"),
            _ if !days.is_empty() => format!("{}{at}", days.join(", ")),
            0 => "Once".into(),
            DAY => format!("Every day{at}"),
            e if e % DAY == 0 => format!("Every {} days{at}", e / DAY),
            e if e == 60 * MINUTE => "Every hour".into(),
            e if e % (60 * MINUTE) == 0 => format!("Every {} hours", e / 60 / MINUTE),
            e if e == MINUTE => "Every minute".into(),
            e => format!("Every {} minutes", e / MINUTE),
        }
    }

    /// That it was made or changed through the companion, for the person. With `all`, from which words, in full.
    fn through(&self, all: bool) -> impl Iterator<Item = String> + '_ {
        [("Made", &self.made), ("Changed", &self.changed)].into_iter().filter_map(move |(did, by)| {
            let by = by.as_ref()?;
            let words = if all { by.words.clone() } else { by.words.split_whitespace().collect::<Vec<_>>().join(" ") };
            Some(format!("{did} through {} for you, {}: \u{201c}{words}\u{201d}", by.name, ago(by.at)))
        })
    }

    /// The person should look at it.
    pub fn calls(&self) -> bool {
        matches!(self.state.as_str(), "failed" | "question") || self.paused && !self.why.is_empty()
    }

    pub fn sign_of(&self, t: &Theme) -> Div {
        sign(t, self.sign())
    }

    fn sign(&self) -> State {
        match self.state.as_str() {
            "running" => State::Working,
            "failed" => State::Failed,
            "question" => State::Waiting,
            "" | "stopped" => State::Stopped,
            _ => State::Done,
        }
    }

    /// How the last run went, in one line.
    pub fn result(&self) -> String {
        let when = if self.last_at == 0 { String::new() } else { ago(self.last_at) };
        let said = self.said.lines().find(|l| !l.trim().is_empty()).unwrap_or("").replace("**", "");
        match self.state.as_str() {
            "running" => "Running now".into(),
            "quiet" => format!("Nothing to report, {when}"),
            "failed" => format!("Failed {when}: {said}"),
            "question" => format!("Needs you, {when}: {said}"),
            "stopped" => format!("Stopped, {when}"),
            "news" => format!("{when}: {said}"),
            _ if self.last_at == 0 => "Has not run yet".into(),
            _ => format!("Ran in its thread, {when}"),
        }
    }
}

impl Outside {
    pub fn looked(&self) -> String {
        if self.seen == 0 { "Swarm has not looked yet".into() } else { format!("Swarm last looked {}", ago(self.seen)) }
    }
}

/// Such as "2 minutes".
fn span(ms: i64) -> String {
    match (ms + 999) / 1000 {
        s if s % 3600 == 0 => count((s / 3600) as usize, "hour"),
        s if s % 60 == 0 => count((s / 60) as usize, "minute"),
        s => count(s as usize, "second"),
    }
}

impl App {
    /// What stands beside the page's name at the left.
    pub fn automations_side(&self, cx: &Context<Self>) -> String {
        let list = self.all.automations(cx);
        let on = list.iter().filter(|(_, a)| a.look.is_none() && a.lives() && !a.paused).count();
        let waits = list.iter().filter(|(_, a)| a.look.is_some()).count();
        let all_paused = self.all.with_automations(false, cx).is_empty() && !self.all.with_automations(true, cx).is_empty();
        match list.iter().filter(|(_, a)| a.calls()).count() {
            0 if all_paused && on + waits > 0 => "paused".into(),
            0 if on > 0 => format!("{on} on"),
            0 if waits > 0 => count(waits, "wait"),
            0 => String::new(),
            1 => "1 needs you".into(),
            n => format!("{n} need you"),
        }
    }

    /// On every computer that answers.
    pub fn pause_all(&mut self, paused: bool, cx: &mut Context<Self>) {
        let change: Vec<_> = self.all.with_automations(!paused, cx).into_iter().cloned().collect();
        for on in change {
            on.update(cx, |s, cx| s.pause_all(paused, cx));
        }
    }

    pub fn automations(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let (all, here) = (self.all.automations(cx), self.all.here().read(cx));
        let real = here.example.is_none();
        let (some_paused, some_go) = (!self.all.with_automations(true, cx).is_empty(), !self.all.with_automations(false, cx).is_empty());
        let about = match (all.is_empty(), some_paused && !some_go) {
            (true, _) => "Nothing runs by itself yet. Tell your companion, such as \u{201c}every weekday at 7, run the tests of my shop and fix what broke\u{201d}.",
            (_, true) if all.iter().any(|(_, a)| a.look.is_some()) => "All are paused. Nothing starts by itself, and Swarm does not look at what threads wait for.",
            (_, true) => "All are paused. Nothing starts by itself.",
            _ => "To add or change one, just tell your companion.",
        };
        let top = row().gap(px(12.)).child(small(&t, about).flex_1().min_w_0()).when(real && some_paused, |d| d.child(button(&t, "go-on-all", "Go on", true, true).on_click(cx.listener(|a, _, _, cx| a.pause_all(false, cx)))))
            .when(real && some_go, |d| d.child(button(&t, "pause-all", "Pause all", false, true).on_click(cx.listener(|a, _, _, cx| a.pause_all(true, cx)))));
        let refused = self.all.iter().map(|on| on.read(cx).refused.clone()).filter(|r| !r.is_empty());
        // With a server it only matters if something is on this PC.
        let sleeps = here.starts == Some(false) && here.is_up() && (self.all.servers().is_empty() || here.world().automations.iter().any(|a| a.lives()));
        let list = all.iter().enumerate().map(|(i, (on, a))| match &a.look {
            Some(look) => self.wait_outside(i, on, a, look, cx),
            None => self.automation(i, on, a, cx),
        });
        let page = col()
            .w_full()
            .min_w_0()
            .max_w(px(840.))
            .gap(px(16.))
            .child(top)
            .children(refused.map(|r| small(&t, r).text_color(t.err)))
            .when(!all.is_empty(), |d| d.child(panel(&t).children(list)))
            .when(real && !self.trial && sleeps, |d| {
                d.child(
                    panel(&t).p(px(16.)).child(
                        row()
                            .gap(px(12.))
                            .child(small(&t, "Automations on this PC run only while Swarm does. It is not set to start with the computer.").flex_1().min_w_0())
                            .child(button(&t, "autostart", "Start with computer", false, true).on_click(cx.listener(|a, _, _, cx| a.start_with_computer(Some(true), cx)))),
                    ),
                )
            });
        div().id("automations").size_full().overflow_y_scroll().child(row().justify_center().px(px(28.)).py(px(24.)).child(page)).into_any_element()
    }

    /// What a thread waits for outside Swarm. A click shows all of the address.
    fn wait_outside(&self, i: usize, on: &Entity<Swarm>, a: &Automation, look: &Outside, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = on.read(cx);
        let open = s.runs.0 == a.id;
        let line = |text: String| div().flex().min_w_0().text_color(t.muted).child(cut(13., text));
        let (to, id) = (on.clone(), a.id.clone());
        let head = row()
            .id(("automation", i))
            .flex_1()
            .min_w_0()
            .gap(px(12.))
            .cursor_pointer()
            .child(icon("automations", 14., t.muted))
            .child(
                col()
                    .flex_1()
                    .min_w_0()
                    .child(row().gap(px(10.)).child(cut(14.5, format!("Waits for {}", a.name)).font_weight(FontWeight::BOLD)).child(small(&t, a.ends(s.all_paused())).flex_none()).children(self.tag(on, cx)))
                    .when(!open, |d| d.child(line(look.url.clone())))
                    .child(line(look.looked()))
                    .when(!look.error.is_empty(), |d| d.child(small(&t, format!("The last look failed: {}", look.error)).text_color(t.err)))
                    .children(Some(a.rests(s.all_paused())).filter(|r| !r.is_empty()).map(line)),
            )
            .on_click(cx.listener(move |_, _, _, cx| to.update(cx, |s, cx| s.show_runs(&id, cx))));
        let (to_thread, thread, to_end, id) = (on.clone(), a.chat.clone(), on.clone(), a.id.clone());
        let buttons = row()
            .flex_none()
            .when(!a.chat.is_empty(), |d| d.child(link(&t, ("thread", i), "Open thread").on_click(cx.listener(move |x, _, window, cx| x.open(&to_thread, &thread, window, cx)))))
            .when(s.example.is_none() && s.is_up(), |d| {
                d.child(link(&t, ("end-wait", i), "Stop waiting").on_click(cx.listener(move |_, e: &ClickEvent, _, cx| {
                    // The second click of a double click would be for the wait that came up in its place.
                    if e.click_count() < 2 {
                        let id = id.clone();
                        to_end.update(cx, |s, cx| s.automate(cx, move |api| api.remove_automation(&id)))
                    }
                })))
            });
        let more = div().pl(px(42.)).pr(px(16.)).pb(px(14.)).child(small(&t, look.url.clone()).text_color(t.muted));
        col().when(i > 0, |d| d.border_t_1().border_color(t.line)).child(row().px(px(16.)).py(px(12.)).gap(px(12.)).when(!s.is_up(), |d| d.opacity(0.55)).child(head).child(buttons)).when(open, |d| d.child(more))
    }

    fn automation(&self, i: usize, on: &Entity<Swarm>, a: &Automation, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = on.read(cx);
        let w = s.world();
        // On a computer that does not answer nothing can be changed.
        let real = s.example.is_none() && s.is_up();
        let open = s.runs.0 == a.id;
        // What holds up the work that waits stands with it, anything else with the last run.
        let why = Some(a.reason(s.all_paused()).to_string()).filter(|w| !w.is_empty());
        let (held, why) = if a.after.is_empty() || a.paused { (None, why) } else { (why, None) };
        let (to, id) = (on.clone(), a.id.clone());
        let line = |text: String| div().flex().min_w_0().text_color(t.muted).child(cut(13., text));
        let head = row()
            .id(("automation", i))
            .flex_1()
            .min_w_0()
            .gap(px(12.))
            .cursor_pointer()
            .child(sign(&t, a.sign()))
            .child(
                col()
                    .flex_1()
                    .min_w_0()
                    .child(row().gap(px(10.)).child(cut(14.5, a.name.clone()).font_weight(FontWeight::BOLD)).child(small(&t, a.next(s.all_paused())).flex_none()).children(self.tag(on, cx)))
                    .child(line(a.starts(w)))
                    .children(a.through(false).map(line))
                    .children(a.waiting(w).map(line))
                    .children(held.map(line))
                    .child(line(a.result()).when(a.calls(), |d| d.text_color(t.text)))
                    .children(why.map(line)),
            )
            .on_click(cx.listener(move |_, _, _, cx| to.update(cx, |s, cx| s.show_runs(&id, cx))));
        let (run, pause, ask, yes, off) = (a.id.clone(), a.id.clone(), key(on, &a.id), a.id.clone(), a.paused);
        let [to_run, to_pause, to_remove] = [on.clone(), on.clone(), on.clone()];
        let sure = self.removing.as_ref() == Some(&ask);
        let buttons = row()
            .flex_none()
            .when(!sure && a.state != "running", |d| {
                d.child(link(&t, ("run", i), "Run now").on_click(cx.listener(move |_, _, _, cx| {
                    let id = run.clone();
                    to_run.update(cx, |s, cx| s.automate(cx, move |api| api.run_automation(&id)))
                })))
            })
            .when(!sure && a.lives() && !(off && a.lost(w)), |d| {
                d.child(link(&t, ("pause", i), if off { "Turn on" } else { "Turn off" }).on_click(cx.listener(move |_, _, _, cx| {
                    let id = pause.clone();
                    to_pause.update(cx, |s, cx| s.automate(cx, move |api| api.pause_automation(&id, !off)))
                })))
            })
            .when(!sure, |d| {
                d.child(link(&t, ("drop", i), "Remove").on_click(cx.listener(move |x, _, _, cx| {
                    x.removing = Some(ask.clone());
                    cx.notify();
                })))
            })
            .when(sure, |d| {
                d.child(link(&t, ("drop-sure", i), "Remove it").text_color(t.err).on_click(cx.listener(move |x, _, _, cx| {
                    x.removing = None;
                    let id = yes.clone();
                    to_remove.update(cx, |s, cx| s.automate(cx, move |api| api.remove_automation(&id)))
                })))
                .child(link(&t, ("drop-keep", i), "Keep").on_click(cx.listener(|x, _, _, cx| {
                    x.removing = None;
                    cx.notify();
                })))
            });
        let (to_thread, thread) = (on.clone(), a.chat.clone());
        let buttons = row()
            .flex_none()
            .when(!sure && !a.chat.is_empty(), |d| d.child(link(&t, ("thread", i), "Open thread").on_click(cx.listener(move |x, _, window, cx| x.open(&to_thread, &thread, window, cx)))))
            .when(real, |d| d.child(buttons));
        let runs = &s.runs.1;
        col().when(i > 0, |d| d.border_t_1().border_color(t.line)).child(row().px(px(16.)).py(px(12.)).gap(px(12.)).when(!s.is_up(), |d| d.opacity(0.55)).child(head).child(buttons)).when(open, |d| {
            d.child(
                col()
                    .pl(px(40.))
                    .pr(px(16.))
                    .pb(px(14.))
                    .gap(px(8.))
                    .child(small(&t, a.note.clone()).text_color(t.muted))
                    .children(a.through(true).filter(|s| s.chars().count() > 90 || s.contains('\n')).map(|s| small(&t, s)))
                    .when(!a.after.is_empty(), |d| d.child(small(&t, format!("A run begins when no more work went in for {}, and at the latest {} after the first.", span(a.wait), span(5 * a.wait)))))
                    .when(a.said.trim().chars().count() > 90 || a.said.trim().contains('\n'), |d| d.child(prose(&t, ("said", i), &a.said, false)))
                    .children(w.automated.iter().find(|u| u.group.get("automation") == Some(&a.id)).map(|u| small(&t, format!("{} at list price in the last 30 days, without what was said in its thread", dollars(u.cost_nanos)))))
                    .child(match runs.is_empty() {
                        true => small(&t, "Its runs are in its thread. None of them started an agent yet."),
                        false => col().children(runs.iter().take(20).map(|r| self.agent_row("run", on, r, cx))),
                    }),
            )
        })
    }

    /// Reads whether Swarm starts with this PC, or changes it.
    pub fn start_with_computer(&mut self, to: Option<bool>, cx: &mut Context<Self>) {
        if !self.trial {
            self.all.here().update(cx, |s, cx| s.autostart(to, cx));
        }
    }
}
