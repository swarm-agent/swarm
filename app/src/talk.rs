//! Speaking to Swarm and hearing it, in the window: the microphone in the bar, what it hears, and
//! the button that reads an answer aloud. One thing at a time: what is read aloud ends when
//! somebody begins to speak. See voice.rs for how it is done.

use std::collections::VecDeque;
use std::sync::mpsc::channel;
use std::time::{Duration, Instant};

use futures::StreamExt;
use futures::channel::mpsc::{UnboundedSender, unbounded};
use gpui::prelude::*;
use gpui::{Context, Div, ElementId, Entity, Focusable, Hsla, Stateful, Window, div, px};

use crate::aloud::aloud;
use crate::app::App;
use crate::chat::working;
use crate::computers::key;
use crate::home::Page;
use crate::kit::*;
use crate::permit::sentence;
use crate::state::Swarm;
use crate::swarm::Api;
use crate::voice::{self, Heard, Hearing, Speaking, Spoke, Trouble};
use crate::world::until;

/// So many moments of how loud it was are shown, and how long each is.
pub const MOMENTS: usize = 28;
pub const MOMENT: Duration = Duration::from_millis(70);

/// Where the words go.
#[derive(Clone, PartialEq)]
pub enum To {
    /// The box to write in, at the cursor.
    Box,
    /// The settings of a computer, to try who hears there.
    Trial(Entity<Swarm>),
}

struct Ear {
    n: usize,
    hearing: Hearing,
    to: To,
    /// The microphone is on.
    on: bool,
    /// The person has finished, and the last words are still to come.
    ending: bool,
    loud: VecDeque<f32>,
}

struct Mouth {
    n: usize,
    /// Which answer it is.
    what: String,
    speaking: Speaking,
    /// There is sound already.
    sounds: bool,
    /// It is a file, see played.rs.
    file: bool,
}

#[derive(Default)]
pub struct Talk {
    /// Tells what comes too late from what is wanted now.
    n: usize,
    ear: Option<Ear>,
    mouth: Option<Mouth>,
    /// When a file was heard last.
    pub played_at: Option<Instant>,
    /// What went wrong, or is to be known.
    said: Option<Trouble>,
    /// In the settings: the words that stay, and the guess.
    pub tried: (String, String),
    /// The person was sent to the settings because of it.
    pub wanted: bool,
}

impl Talk {
    pub fn hears(&self, to: &To) -> bool {
        self.ear.as_ref().is_some_and(|e| e.to == *to)
    }

    pub fn speaks(&self, what: &str) -> bool {
        self.mouth.as_ref().is_some_and(|m| m.what == what)
    }

    /// The same, also before the first sound.
    pub fn is_speaking(&self) -> bool {
        self.mouth.is_some()
    }

    /// Something is read aloud now.
    pub fn sounds(&self) -> bool {
        self.mouth.as_ref().is_some_and(|m| m.sounds)
    }

    /// How loud the person and what is read aloud are now, from 0 to 1.
    pub fn loud(&self) -> (f32, f32) {
        (self.ear.as_ref().map_or(0., |e| e.hearing.level()), self.mouth.as_ref().map_or(0., |m| m.speaking.level()))
    }

    /// How far the file is that plays now, and how long it is.
    pub fn played(&self) -> Option<(f32, f32)> {
        self.mouth.as_ref().filter(|m| m.file && m.sounds).map(|m| m.speaking.passed())
    }

    pub fn trouble(&self) -> Option<String> {
        self.said.as_ref().map(told)
    }

    pub fn trouble_is_known(&mut self) {
        self.said = None;
    }

    pub fn next(&mut self) -> usize {
        self.n += 1;
        self.n
    }
}

/// What went wrong, for the person.
pub fn told(e: &Trouble) -> String {
    let when = if e.until > 0 { format!(" It can go on at {}.", until(e.until)) } else { String::new() };
    sentence(&e.text) + &when
}

/// How loud it was, the last moment at the right.
pub fn bars(t: &Theme, loud: &VecDeque<f32>) -> Div {
    row().flex_none().h(px(24.)).gap(px(2.)).children(loud.iter().map(|v| div().flex_none().w(px(3.)).h(px(3. + 21. * v)).rounded(px(1.5)).bg(t.accent)))
}

/// A microphone, drawn here as the mark is.
fn microphone(color: Hsla) -> Div {
    let at = |x: f32, y: f32, w: f32, h: f32| div().absolute().left(px(x)).top(px(y)).w(px(w)).h(px(h));
    div()
        .relative()
        .flex_none()
        .w(px(16.))
        .h(px(18.))
        .child(at(5., 0., 6., 10.).rounded(px(3.)).bg(color))
        .child(at(2., 6., 12., 7.).border_color(color).border_l_2().border_r_2().border_b_2().rounded_bl(px(6.)).rounded_br(px(6.)))
        .child(at(7., 13., 2., 3.).bg(color))
        .child(at(4., 16., 8., 2.).rounded(px(1.)).bg(color))
}

impl App {
    /// The open one first, then the others that answer.
    fn who_can(&self, cx: &Context<Self>) -> Vec<Api> {
        self.who_can_from(&self.swarm, cx)
    }

    pub fn who_can_from(&self, first: &Entity<Swarm>, cx: &Context<Self>) -> Vec<Api> {
        let others = self.all.iter().filter(|on| *on != first);
        [first].into_iter().chain(others).map(|on| on.read(cx)).filter(|s| s.is_up()).filter_map(Swarm::api).collect()
    }

    /// Turns the microphone on, or off if it is on. A click while the last words are awaited does
    /// not wait for them.
    pub fn listen(&mut self, to: To, window: &mut Window, cx: &mut Context<Self>) {
        if to == To::Box {
            window.focus(&self.input.focus_handle(cx));
        }
        if self.talk.hears(&to) {
            if self.talk.ear.as_ref().is_some_and(|e| e.on && !e.ending) { self.finish_listening(cx) } else { self.stop_listening(cx) }
            return;
        }
        self.request_yields(cx);
        self.stop_listening(cx);
        self.stop_speaking(cx);
        self.pause_voice(cx);
        let on = match &to {
            To::Box => {
                self.input.update(cx, |i, cx| i.begin_hearing(cx));
                self.who_can(cx)
            }
            To::Trial(on) => {
                self.talk.tried = Default::default();
                on.read(cx).api().into_iter().collect()
            }
        };
        let (tell, mut news) = unbounded();
        self.talk.n += 1;
        let n = self.talk.n;
        self.talk.said = None;
        self.talk.ear = Some(Ear { n, hearing: voice::hear(on, None, None, tell), to, on: false, ending: false, loud: VecDeque::from([0.; MOMENTS]) });
        cx.spawn(async move |this, cx| {
            while let Some(x) = news.next().await {
                if !this.update(cx, |a, cx| a.heard(n, x, cx)).unwrap_or(false) {
                    return;
                }
            }
        })
        .detach();
        cx.notify();
    }

    /// Whether somebody still wants to know.
    fn heard(&mut self, n: usize, news: Heard, cx: &mut Context<Self>) -> bool {
        let Some(e) = self.talk.ear.as_mut().filter(|e| e.n == n) else { return false };
        match news {
            Heard::Begun => {
                e.on = true;
                self.show_level(n, cx);
            }
            Heard::Words { text, last } => match &e.to {
                To::Box => self.input.update(cx, |i, cx| i.hear(&text, last, cx)),
                To::Trial(_) if last => {
                    self.talk.tried.0 += &text;
                    self.talk.tried.1.clear();
                }
                To::Trial(_) => self.talk.tried.1 = text,
            },
            // Here only the person says when it is over.
            Heard::Pause(_) | Heard::Over | Heard::Turn => {}
            Heard::Silence => self.talk.said = Some("Nobody said anything for a while, so the microphone is off.".into()),
            Heard::Ended(how) => {
                if let Err(why) = how {
                    self.went_wrong(why, cx);
                }
                self.stop_listening(cx);
            }
        }
        cx.notify();
        true
    }

    /// Moves the bars while the microphone is on.
    fn show_level(&self, n: usize, cx: &mut Context<Self>) {
        cx.spawn(async move |this, cx| {
            loop {
                cx.background_executor().timer(MOMENT).await;
                let go_on = this.update(cx, |a, cx| {
                    let Some(e) = a.talk.ear.as_mut().filter(|e| e.n == n && !e.ending) else { return false };
                    e.loud.pop_front();
                    e.loud.push_back(e.hearing.level());
                    cx.notify();
                    true
                });
                if !go_on.unwrap_or(false) {
                    return;
                }
            }
        })
        .detach();
    }

    /// The avatar moves with what is read aloud, and the card of a file says how far it is.
    fn show_loud(&self, n: usize, cx: &mut Context<Self>) {
        cx.spawn(async move |this, cx| {
            loop {
                cx.background_executor().timer(MOMENT).await;
                let go_on = this.update(cx, |a, cx| {
                    a.show_companion(cx);
                    a.show_played(cx);
                    a.talk.mouth.as_ref().is_some_and(|m| m.n == n)
                });
                if !go_on.unwrap_or(false) {
                    return;
                }
            }
        })
        .detach();
    }

    /// The last words still come.
    pub fn finish_listening(&mut self, cx: &mut Context<Self>) {
        if let Some(e) = &mut self.talk.ear {
            e.hearing.finish();
            e.ending = true;
            cx.notify();
        }
    }

    /// At once. What was heard stays.
    pub fn stop_listening(&mut self, cx: &mut Context<Self>) {
        if let Some(e) = self.talk.ear.take() {
            if e.to == To::Box {
                self.input.update(cx, |i, cx| i.end_hearing(cx));
            } else {
                self.talk.tried.0 += &std::mem::take(&mut self.talk.tried.1);
            }
            cx.notify();
        }
    }

    pub fn stop_speaking(&mut self, cx: &mut Context<Self>) {
        if let Some(m) = self.talk.mouth.take() {
            if m.file {
                self.played(cx);
            }
            cx.notify();
        }
    }

    /// Escape ends the one that goes on. True if there was one.
    pub fn hush(&mut self, cx: &mut Context<Self>) -> bool {
        match (&self.talk.ear, &self.talk.mouth) {
            (Some(e), _) if e.on && !e.ending => self.finish_listening(cx),
            (Some(_), _) => self.stop_listening(cx),
            (_, Some(_)) => self.stop_speaking(cx),
            _ => return false,
        }
        true
    }

    /// Another page or thread is there now: nothing goes on that has no button in sight.
    pub fn left_talk(&mut self, page: Page, cx: &mut Context<Self>) {
        self.stop_speaking(cx);
        if self.talk.ear.as_ref().is_some_and(|e| e.to != To::Box || page != Page::Thread) {
            self.stop_listening(cx);
        }
        (self.talk.said, self.talk.wanted) = (None, false);
    }

    /// Reads something aloud, or stops if that is what is read now. `only` is the computer that is
    /// to do it, if it is not to be another one.
    pub fn speak(&mut self, what: String, text: &str, only: Option<&Entity<Swarm>>, cx: &mut Context<Self>) {
        let same = self.talk.speaks(&what);
        self.stop_speaking(cx);
        if same {
            return;
        }
        self.request_yields(cx);
        self.stop_listening(cx);
        self.pause_voice(cx);
        let on = only.map_or_else(|| self.who_can(cx), |on| on.read(cx).api().into_iter().collect());
        let (pieces, text_) = channel();
        let _ = pieces.send(aloud(text).collect::<Vec<_>>().join("\n"));
        self.talk.said = None;
        self.sounds_now(what, false, |tell| voice::speak(on, text_, None, tell), cx);
    }

    /// This is heard now, until it ends or somebody stops it.
    pub fn sounds_now(&mut self, what: String, file: bool, begin: impl FnOnce(UnboundedSender<Spoke>) -> Speaking, cx: &mut Context<Self>) {
        let (tell, mut news) = unbounded();
        self.talk.n += 1;
        let n = self.talk.n;
        self.talk.mouth = Some(Mouth { n, what, speaking: begin(tell), sounds: false, file });
        cx.spawn(async move |this, cx| {
            while let Some(x) = news.next().await {
                let go_on = this.update(cx, |a, cx| {
                    let Some(m) = a.talk.mouth.as_mut().filter(|m| m.n == n) else { return false };
                    match x {
                        Spoke::Begun => {
                            m.sounds = true;
                            a.show_loud(n, cx);
                        }
                        Spoke::Ended(how) => {
                            a.talk.mouth = None;
                            match how {
                                Err(why) if file => a.not_played(why, cx),
                                Err(why) => a.went_wrong(why, cx),
                                Ok(()) if file => a.played(cx),
                                Ok(()) => {}
                            }
                        }
                    }
                    cx.notify();
                    true
                });
                if !go_on.unwrap_or(false) {
                    return;
                }
            }
        })
        .detach();
        cx.notify();
    }

    /// In the bar, next to Send.
    pub fn microphone(&self, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let on = self.talk.hears(&To::Box);
        row()
            .id("microphone")
            .flex_none()
            .size(px(38.))
            .justify_center()
            .rounded(t.round(8.))
            .cursor_pointer()
            .map(|d| if on { d.bg(t.accent).hover(move |s| s.bg(t.accent.opacity(0.85))) } else { d.hover(move |s| s.bg(t.hover)) })
            .child(microphone(if on { t.on_accent } else { t.muted }))
            .tooltip(self.tip(if on { "Stop listening" } else { "Speak" }))
            .on_click(cx.listener(|a, _, window, cx| a.listen(To::Box, window, cx)))
    }

    /// That it listens, and how loud it is.
    pub fn listening(&self, to: &To) -> Option<Div> {
        let t = self.theme;
        let e = self.talk.ear.as_ref().filter(|e| e.to == *to)?;
        let line = row().h(px(28.)).gap(px(10.)).min_w_0();
        Some(match () {
            _ if e.ending => line.child(working(&t, "last-words", "Writing the last words")),
            _ if !e.on => line.child(working(&t, "ear", "Turning the microphone on")),
            _ => line.child(bars(&t, &e.loud)).child(cut(13., "Listening. Escape ends it").text_color(t.muted)),
        })
    }

    /// Below a finished answer, if there is something in it to say.
    pub fn read_button(&self, n: i64, text: &str, cx: &Context<Self>) -> Option<Div> {
        aloud(text).next()?;
        let what = key(&self.swarm, &format!("{}/{n}", self.swarm.read(cx).open));
        Some(row().ml(px(-8.)).mt(px(2.)).child(self.speaker(("aloud", n as usize), "Read aloud", what, text.to_string(), None, cx)))
    }

    /// A button that says something, and then one that stops it.
    pub fn speaker(&self, id: impl Into<ElementId>, label: &'static str, what: String, text: String, only: Option<Entity<Swarm>>, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let now = self.talk.mouth.as_ref().filter(|m| m.what == what).map(|m| m.sounds);
        link(&t, id, "")
            .flex()
            .items_center()
            .gap(px(6.))
            .text_color(t.faint)
            .when(now.is_some(), |d| d.bg(t.pick).text_color(t.text))
            .when(now == Some(false), |d| d.child(busy(&t, "speaks-soon")))
            .when(now == Some(true), |d| d.child(div().size(px(9.)).rounded(px(2.)).bg(t.accent)))
            .child(if now.is_some() { "Stop" } else { label })
            .on_click(cx.listener(move |a, _, _, cx| a.speak(what.clone(), &text, only.as_ref(), cx)))
    }

    /// It can be about a provider that worked when the app last asked.
    pub fn went_wrong(&mut self, why: Trouble, cx: &mut Context<Self>) {
        self.talk.said = Some(why);
        self.swarm.update(cx, |s, cx| s.look_at_providers(cx)).detach();
    }

    /// Above the box to write in: what went wrong, and the way to put it right.
    pub fn talk_trouble(&self, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let why = self.talk.said.as_ref().or(self.voice_trouble(cx))?;
        let text = told(why);
        let label = match why.kind.as_str() {
            // One that is connected and does not work is put right there.
            "connect" if !self.swarm.read(cx).providers.values().any(|p| p.connected && !p.ready && !p.can.is_empty()) => Some("Connect"),
            "connect" | "sign_in" => Some("Settings"),
            "choose" | "refused" => Some("Choose"),
            _ => None,
        };
        let go = label.map(|l| button(&t, "voice-settings", l, true, true).on_click(cx.listener(|a, _, window, cx| a.voice_settings(window, cx))));
        let done = link(&t, "voice-known", "Close").on_click(cx.listener(|a, _, _, cx| {
            a.talk.said = None;
            a.voice_trouble_known();
            cx.notify();
        }));
        Some(row().gap(px(10.)).child(small_words(&t, text).text_color(t.text).flex_1().min_w_0()).children(go).child(done))
    }

    /// Where somebody can be connected and chosen.
    fn voice_settings(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.talk.said = None;
        self.show(Page::Settings, window, cx);
        self.talk.wanted = true;
        cx.notify();
    }
}
