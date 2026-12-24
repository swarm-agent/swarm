//! Work that starts by itself: what there is, when it runs next, how it went, and the
//! switches for it. New ones are made by asking for them in a thread.

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, FontWeight, div, px};

use super::parts::sign;
use crate::app::App;
use crate::kit::*;
use crate::swarm::Automation;
use crate::world::{State, World, dollars, until};

const MINUTE: i64 = 60_000;
const DAY: i64 = 24 * 60 * MINUTE;

impl Automation {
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

    /// The person should look at it.
    fn calls(&self) -> bool {
        matches!(self.state.as_str(), "failed" | "question") || self.paused && !self.why.is_empty()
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
    fn result(&self) -> String {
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

impl App {
    /// What stands beside the page's name at the left.
    pub fn automations_side(&self, cx: &Context<Self>) -> String {
        let s = self.swarm.read(cx);
        let list = &s.world().automations;
        let on = list.iter().filter(|a| a.at > 0 && !a.paused).count();
        match list.iter().filter(|a| a.calls()).count() {
            0 if s.all_paused() && on > 0 => "paused".into(),
            0 if on > 0 => format!("{on} on"),
            0 => String::new(),
            1 => "1 needs you".into(),
            n => format!("{n} need you"),
        }
    }

    pub fn automations(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let w = s.world();
        let (paused, real) = (s.all_paused(), s.example.is_none());
        let about = match (w.automations.is_empty(), paused) {
            (true, _) => "Nothing runs by itself yet. Say it in any thread, such as \u{201c}every weekday at 7, run the tests of my shop and fix what broke\u{201d}.",
            (_, true) => "All are paused. Nothing starts by itself.",
            _ => "To add or change one, just tell the Orchestrator.",
        };
        let top = row().gap(px(12.)).child(small(&t, about).flex_1().min_w_0()).when(real && !w.automations.is_empty(), |d| {
            d.child(button(&t, "pause-all", if paused { "Go on" } else { "Pause all" }, paused, true).on_click(cx.listener(move |a, _, _, cx| a.swarm.update(cx, |s, cx| s.pause_all(!paused, cx)))))
        });
        let list = w.automations.iter().enumerate().map(|(i, a)| self.automation(i, a, w, cx));
        let page = col()
            .w_full()
            .min_w_0()
            .max_w(px(840.))
            .gap(px(16.))
            .child(top)
            .when(!s.refused.is_empty(), |d| d.child(small(&t, s.refused.clone()).text_color(t.err)))
            .when(!w.automations.is_empty(), |d| d.child(panel(&t).children(list)))
            .when(real && !self.trial && s.starts == Some(false), |d| {
                d.child(
                    panel(&t).p(px(16.)).child(
                        row()
                            .gap(px(12.))
                            .child(small(&t, "Automations run only while Swarm does. It is not set to start with your computer.").flex_1().min_w_0())
                            .child(button(&t, "autostart", "Start with computer", false, true).on_click(cx.listener(|a, _, _, cx| a.start_with_computer(Some(true), cx)))),
                    ),
                )
            });
        div().id("automations").size_full().overflow_y_scroll().child(row().justify_center().px(px(28.)).py(px(24.)).child(page)).into_any_element()
    }

    fn automation(&self, i: usize, a: &Automation, w: &World, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let real = s.example.is_none();
        let open = s.runs.0 == a.id;
        let ended = a.at == 0;
        let next = match () {
            _ if ended => "Ended".to_string(),
            _ if a.paused => "Off".into(),
            _ if s.all_paused() => "Paused".into(),
            _ => format!("Next: {}", until(a.at)),
        };
        let place = if a.same { "in its thread".into() } else { w.project(&a.project).map(|p| p.name.clone()).unwrap_or_default() };
        let times = if place.is_empty() { a.times() } else { format!("{} · {place}", a.times()) };
        let id = a.id.clone();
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
                    .child(row().gap(px(10.)).child(cut(14.5, a.name.clone()).font_weight(FontWeight::BOLD)).child(small(&t, next).flex_none()))
                    .child(line(times))
                    .child(line(a.result()).when(a.calls(), |d| d.text_color(t.text)))
                    .when(!a.why.is_empty(), |d| d.child(line(a.why.clone()))),
            )
            .on_click(cx.listener(move |x, _, _, cx| x.swarm.update(cx, |s, cx| s.show_runs(&id, cx))));
        let (run, pause, ask, yes, off) = (a.id.clone(), a.id.clone(), a.id.clone(), a.id.clone(), a.paused);
        let sure = self.removing.as_ref() == Some(&a.id);
        let buttons = row()
            .flex_none()
            .when(!sure && a.state != "running", |d| {
                d.child(link(&t, ("run", i), "Run now").on_click(cx.listener(move |x, _, _, cx| {
                    let id = run.clone();
                    x.swarm.update(cx, |s, cx| s.automate(cx, move |api| api.run_automation(&id)))
                })))
            })
            .when(!sure && !ended, |d| {
                d.child(link(&t, ("pause", i), if off { "Turn on" } else { "Turn off" }).on_click(cx.listener(move |x, _, _, cx| {
                    let id = pause.clone();
                    x.swarm.update(cx, |s, cx| s.automate(cx, move |api| api.pause_automation(&id, !off)))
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
                    x.swarm.update(cx, |s, cx| s.automate(cx, move |api| api.remove_automation(&id)))
                })))
                .child(link(&t, ("drop-keep", i), "Keep").on_click(cx.listener(|x, _, _, cx| {
                    x.removing = None;
                    cx.notify();
                })))
            });
        let runs = &s.runs.1;
        col().when(i > 0, |d| d.border_t_1().border_color(t.line)).child(row().px(px(16.)).py(px(12.)).gap(px(12.)).child(head).when(real, |d| d.child(buttons))).when(open, |d| {
            d.child(
                col()
                    .pl(px(40.))
                    .pr(px(16.))
                    .pb(px(14.))
                    .gap(px(8.))
                    .child(small(&t, a.note.clone()).text_color(t.muted))
                    .when(a.said.trim().chars().count() > 90 || a.said.trim().contains('\n'), |d| d.child(prose(&t, &a.said)))
                    .children(w.automated.iter().find(|u| u.group.get("automation") == Some(&a.id)).map(|u| small(&t, format!("{} at list price in the last 30 days", dollars(u.cost_nanos)))))
                    .child(match runs.is_empty() {
                        true => small(&t, if a.same { "It goes on in its thread, so its runs are there." } else { "No runs to show." }),
                        false => col().children(runs.iter().take(20).map(|r| self.agent_row("run", r, false, cx))),
                    }),
            )
        })
    }

    /// Reads whether Swarm starts with the computer, or changes it.
    pub fn start_with_computer(&mut self, to: Option<bool>, cx: &mut Context<Self>) {
        if !self.trial {
            self.swarm.update(cx, |s, cx| s.autostart(to, cx));
        }
    }
}
