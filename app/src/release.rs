//! Newer releases of Swarm, on this PC and on servers: the line at the left, the part of the settings, and what
//! becomes of a click. What Swarm reports is in docs/api.md.

use std::time::{Duration, Instant};

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, Entity, EntityId, px};

use crate::app::App;
use crate::kit::*;
use crate::state::Swarm;
use crate::swarm::Release;
use crate::update::{Newer, Update};

/// How long Swarm may be silent while it goes over. It may have to copy much first.
const SILENCE: Duration = Duration::from_secs(15 * 60);
/// How long after that the app may need to see the build that came with it. It lies there already.
const SEEN: Duration = Duration::from_secs(30);

/// A click on a release, until there is something newer to say about that computer.
pub struct Click {
    on: EntityId,
    version: String,
    how: How,
    /// When that was last known.
    at: Instant,
    /// When this version did not work here before, by the clock there.
    failed: i64,
    /// The newer build of the app that was there already.
    had: Option<Newer>,
}

enum How {
    /// Swarm has not answered yet.
    Asked,
    Goes,
    /// That version runs. Only the app still has to follow.
    Runs,
    /// It did not work here, for this reason.
    Failed(String),
    /// Swarm did not take the click.
    Refused(String),
}

impl Click {
    /// What Swarm says now. False if the click does not count any more.
    fn hear(&mut self, r: &Release) -> bool {
        let its = r.newer == self.version;
        let failed = r.failed.as_ref().filter(|f| f.commit == self.version);
        let new = failed.filter(|f| f.at != self.failed);
        let goes = matches!(self.how, How::Goes);
        let why = match r.state.as_str() {
            "restarts" if its => {
                // What is still there is from the time before.
                self.failed = failed.map_or(self.failed, |f| f.at);
                (self.how, self.at) = (How::Goes, Instant::now());
                return true;
            }
            "loads" if its && goes => {
                self.at = Instant::now();
                return true;
            }
            "restarts" => return false,
            _ if r.runs == self.version => {
                if !matches!(self.how, How::Runs) {
                    (self.how, self.at) = (How::Runs, Instant::now());
                }
                return self.at.elapsed() < SEEN;
            }
            "ready" if !its => return false,
            _ if new.is_some() => new.map_or("", |f| &f.why),
            "ready" | "failed" | "stuck" if its && goes => failed.filter(|_| r.why.is_empty()).map_or(r.why.as_str(), |f| &f.why),
            _ => return true,
        };
        self.how = How::Failed(why.into());
        self.failed = new.map_or(self.failed, |f| f.at);
        !why.is_empty()
    }

    /// Whether Swarm goes over to it now. While it does not answer, that is what it said last.
    fn goes(&self, r: Option<&Release>, up: bool) -> bool {
        match self.how {
            How::Asked => true,
            How::Goes if !up => self.at.elapsed() < SILENCE,
            How::Goes => r.is_some_and(|r| r.state == "looks" || r.newer == self.version && ["loads", "restarts"].contains(&r.state.as_str())),
            _ => false,
        }
    }
}

/// The first line of a reason. All of it is in `swarm status`.
fn first(why: &str) -> String {
    let line = why.trim().lines().next().unwrap_or("");
    let short: String = line.chars().take(200).collect();
    if short.len() < why.trim().len() { format!("{} …", short.trim_end_matches(':')) } else { short }
}

/// Whether Swarm would take a click on this version now.
fn can_have(r: &Release, version: &str) -> bool {
    r.newer == version && ["ready", "failed"].contains(&r.state.as_str())
}

impl App {
    /// Lets Swarm on a computer go over to a newer release. The app of this PC comes with the one here.
    fn take_release(&mut self, on: &Entity<Swarm>, version: &str, cx: &mut Context<Self>) {
        let id = on.entity_id();
        if self.clicks.iter().any(|c| c.on == id && matches!(c.how, How::Asked)) {
            return;
        }
        let failed = on.read(cx).status.release.as_ref().and_then(|r| r.failed.as_ref()).filter(|f| f.commit == version).map_or(0, |f| f.at);
        let had = match &self.update {
            Update::Here(n) | Update::Failed(n, _) => Some(n.clone()),
            _ => None,
        };
        self.clicks.retain(|c| c.on != id);
        self.clicks.push(Click { on: id, version: version.into(), how: How::Asked, at: Instant::now(), failed, had });
        let (on, asked) = (on.clone(), on.update(cx, |s, cx| s.update(version, cx)));
        cx.spawn(async move |this, cx| {
            asked.await;
            let _ = this.update(cx, |a, cx| {
                let no = on.read(cx).refused.clone();
                if let Some(c) = a.clicks.iter_mut().find(|c| c.on == id) {
                    (c.how, c.at) = (if no.is_empty() { How::Goes } else { How::Refused(no) }, Instant::now());
                }
                a.hear_release(&on, cx);
                cx.notify();
            });
        })
        .detach();
        cx.notify();
    }

    /// Swarm on that computer may have said something new.
    pub fn hear_release(&mut self, on: &Entity<Swarm>, cx: &Context<Self>) {
        let s = on.read(cx);
        if s.is_up() {
            self.clicks.retain_mut(|c| c.on != on.entity_id() || matches!(c.how, How::Asked) || s.status.release.as_ref().is_some_and(|r| c.hear(r)));
        }
    }

    /// Asks more often while Swarm here goes over: the app follows it.
    pub fn follow_clicks(&self, cx: &mut Context<Self>) {
        let here = self.all.here();
        if self.clicks.iter().any(|c| c.on == here.entity_id() && matches!(c.how, How::Goes)) {
            here.clone().update(cx, |s, cx| s.look_at_status(cx)).detach();
        }
    }

    /// Whether this build of the app came with the release that was clicked. Then that click is used up.
    pub fn came_with_click(&mut self, to: &Newer) -> bool {
        let here = self.all.here().entity_id();
        let at = self.clicks.iter().position(|c| c.on == here && matches!(c.how, How::Runs) && c.at.elapsed() < SEEN && c.had.as_ref() != Some(to));
        at.map(|i| self.clicks.remove(i)).is_some()
    }

    /// Whether the app here may still follow a click.
    pub fn is_going_over(&self, cx: &Context<Self>) -> bool {
        let here = self.all.here();
        let s = here.read(cx);
        self.clicks.iter().filter(|c| c.on == here.entity_id()).any(|c| c.goes(s.status.release.as_ref(), s.is_up()) || matches!(c.how, How::Runs) && c.at.elapsed() < SEEN)
    }

    /// What became of the clicks, and one release that can be had.
    pub fn release_lines(&self, left: bool, cx: &Context<Self>) -> Option<AnyElement> {
        if self.trial {
            return None;
        }
        let (mut lines, mut offers) = (vec![], false);
        for on in self.all.iter() {
            let s = on.read(cx);
            let (r, up) = (s.status.release.as_ref(), s.is_up());
            let name = (on != self.all.here()).then(|| self.all.name(on, cx));
            let place = |word: &str| name.as_ref().map_or(String::new(), |n| format!(" {word} {n}"));
            let going = |version: &str| (format!("Going over to Swarm {version}{}. Agents go on afterwards.", place("on")), None);
            let again = |version: &str| r.filter(|r| up && can_have(r, version)).map(|_| (on.clone(), version.to_string(), "Try again"));
            let here = name.clone().map_or("here".into(), |n| format!("on {n}"));
            let line = match self.clicks.iter().find(|c| c.on == on.entity_id()) {
                Some(c) if c.goes(r, up) => Some(going(&c.version)),
                Some(Click { version, how: How::Failed(why), .. }) => Some((format!("Swarm {version} did not work {here}, so the one from before runs. The reason: {}", first(why)), again(version))),
                Some(Click { version, how: How::Refused(why), .. }) => Some((format!("The click on Swarm {version}{} did not work. The reason: {}", place("for"), first(why)), again(version))),
                _ => match r.filter(|_| up) {
                    Some(r) if r.state == "restarts" => Some(going(&r.newer)),
                    Some(r) if r.state == "ready" && !offers => {
                        offers = true;
                        Some((format!("Swarm {} is there{}", r.newer, place("for")), Some((on.clone(), r.newer.clone(), "Update"))))
                    }
                    _ => None,
                },
            };
            lines.extend(line);
        }
        let t = self.theme;
        let line = |(i, (text, to)): (usize, (String, Option<(Entity<Swarm>, String, &'static str)>))| {
            let to = to.map(|(on, version, label)| link(&t, ("release-over", i), label).text_color(t.accent).on_click(cx.listener(move |a, _, _, cx| a.take_release(&on, &version, cx))));
            // A reason is long, and there is little room at the left.
            let line = if left && text.len() > 60 && to.is_some() { col().items_start().child(small(&t, text)).children(to.map(|l| l.ml(px(-8.)))) } else { row().gap(px(6.)).child(small(&t, text).flex_1().min_w_0()).children(to) };
            line.flex_none().min_h(px(38.)).pl(px(18.)).pr(px(10.)).py(px(5.)).border_t_1().border_color(t.line)
        };
        (!lines.is_empty()).then(|| col().flex_none().when(!left, |d| d.bg(t.panel)).children(lines.into_iter().enumerate().map(line)).into_any_element())
    }

    /// The part of the settings about releases of one computer.
    pub fn release_part(&self, on: &Entity<Swarm>, cx: &Context<Self>) -> Option<Div> {
        let r = on.read(cx).status.release.as_ref()?;
        let why = r.why.trim_end_matches('.');
        let mut text = format!("Swarm {} runs.", r.runs);
        text += &match r.state.as_str() {
            "newest" if why.is_empty() => " There is no newer one.".to_string(),
            "newest" => format!(" Whether there is a newer one is not known: {why}."),
            "loads" => format!(" {} is being loaded and tried.", r.newer),
            "ready" if why.is_empty() => format!(" {} is ready.", r.newer),
            "ready" => format!(" {} is ready, but the last try did not work: {why}.", r.newer),
            "restarts" => format!(" {} takes over now.", r.newer),
            "failed" if !why.is_empty() => format!(" {} could not be tried again: {why}.", r.newer),
            "stuck" => format!(" {} is there, but cannot be taken: {why}.", r.newer),
            _ => String::new(),
        };
        // While that one is tried again, nobody knows yet.
        let tried = |version: &str| r.newer == version && ["loads", "restarts"].contains(&r.state.as_str());
        if let Some(f) = r.failed.as_ref().filter(|f| !tried(&f.commit)) {
            text += &format!(" {} did not work here: {}", f.commit, first(&f.why));
        }
        let label = match r.state.as_str() {
            "ready" => Some("Update"),
            "failed" => Some("Try again"),
            _ => None,
        };
        let (on, version) = (on.clone(), r.newer.clone());
        let button = label.map(|l| chip(&self.theme, "release", l).on_click(cx.listener(move |a, _, _, cx| a.take_release(&on, &version, cx))));
        Some(row().items_start().gap(px(10.)).children(button).child(small(&self.theme, text).flex_1().min_w_0().pt(px(5.))))
    }
}
