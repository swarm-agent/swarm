//! Voice mode in the window: a thread that somebody talks with, without typing or clicking. Who has
//! the turn is decided in turns.rs. Here the thread, the box to write in, the microphone and the
//! loudspeaker do what that says. It is on in one thread at most, whatever else is looked at.

use std::collections::{HashMap, HashSet, VecDeque};
use std::sync::mpsc::{Sender, channel};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::{Duration, Instant};

use futures::StreamExt;
use futures::channel::mpsc::unbounded;
use gpui::prelude::*;
use gpui::{Context, Div, Entity, Focusable, FontWeight, Hsla, Pixels, Size, Stateful, Window, canvas, div, px};
use serde_json::Value;

use crate::aloud::{aloud, leaves_out};
use crate::app::App;
use crate::asked::{Act, Asked, Asking, Moment, Reply, Then, UNHEARD};
use crate::avatar::State;
use crate::chat::COMPOSER_MAX;
use crate::finished::{Answer, Finished, words};
use crate::heard::word;
use crate::home::Page;
use crate::ears::{Ears, Whose};
use crate::kit::*;
use crate::over::{Over, about, after, join, next};
use crate::reel::How;
use crate::state::{Swarm, Told};
use crate::swarm::Manner;
use crate::spoken::{BEAT, LINES, Look, NARROW, WORDS, hints};
use crate::talk::{MOMENTS, bars};
use crate::turns::{Do, FORGOTTEN, Phase, Turns};
use crate::unmarked::unmarked;
use crate::voice::{self, Heard, Hearing, Room, Speaking, Spoke, Trouble};

/// In seconds, in place of `FORGOTTEN`: bench/app cannot wait that long.
const SOONER: &str = "SWARM_APP_FORGOTTEN";
/// A file with so many ms, by which it is known later whether the person has finished, as on a busy computer: also for
/// bench/app, which has it there only for a while.
const LATER: &str = "SWARM_APP_JUDGES_LATER";
/// A microphone can be late: what is heard after Swarm spoke can still be its own, from so many bytes of its text.
const TAILS: usize = 60;
/// Without a voice for so long the person pauses, see `ears.rs`.
const PAUSED: Duration = Duration::from_millis(200);
/// After the last voice the companion waits for so long before it says something by itself.
const SILENCE: Duration = Duration::from_millis(1500);
/// While somebody thinks for longer than this, a question can be asked.
const LONG: Duration = Duration::from_secs(10);
/// A microphone that is this late, or as late as is known, can still hear the end of a file that was played. And so much longer what
/// waits on the way to the loudspeaker is heard, and the room.
const LATE: Duration = Duration::from_millis(1500);
const ROOM: Duration = Duration::from_millis(500);
/// So many words say where an answer was cut off, and in a language without spaces so many letters.
const LAST: usize = 8;
const LETTERS: usize = 80;

pub struct Mode {
    pub on: Entity<Swarm>,
    id: String,
    turns: Turns,
    /// What the microphone knows of the loudspeaker, and whether the person wants to say something over it.
    pub room: Room,
    over: Over,
    /// The person stopped Swarm.
    stopped: bool,
    /// What Swarm says now has begun to sound.
    sounds: bool,
    /// The person was told that they were not heard, and nothing was heard since.
    unheard: bool,
    /// Judges whether they have finished: the number of the last question, its sound, and the words it had.
    judge: Finished,
    asked_n: u64,
    pause: Vec<i16>,
    pause_words: String,
    /// Tell what comes too late from what is wanted now, of the microphone and of the voice.
    n: usize,
    says: usize,
    ear: Option<Hearing>,
    /// The microphone is on.
    hears: bool,
    loud: VecDeque<f32>,
    /// Of the sound that who hears wants, from the last time.
    rate: Option<u32>,
    mouth: Option<(Speaking, Option<Sender<String>>)>,
    /// What spoke when it was opened.
    voice: Value,
    /// The thread is in sight, so its box has the words.
    here: bool,
    /// What the box had after the last words: what is different since then was typed.
    seen: String,
    /// What was heard while something else is in sight: what stays, and the guess.
    away: (String, String),
    /// A message is on its way, and the number of the last one that arrived.
    sending: bool,
    sent: i64,
    /// The answer to it is not wanted, so it is stopped once it can be, and that goes on now.
    stop: bool,
    stopping: bool,
    /// The guess that the person sent before it was final: it comes again.
    skip: String,
    /// Up to where an answer was heard that was cut off, for the next message, and what the last one had.
    cut_at: Option<String>,
    cut_sent: Option<String>,
    /// The commands that wait for an OK and were told.
    asks: HashSet<String>,
    /// What the companion wants to say by itself, once nobody speaks or waits for something.
    news: VecDeque<String>,
    /// Why it pauses.
    why: Option<Trouble>,
    /// It only pauses while a file plays, and goes on by itself then.
    for_sound: bool,
    /// The microphone goes on when nothing of that can be heard any more. The number is that of the last one who waits for it.
    opens: Option<usize>,
    /// The person writes, so the box is there and not the words.
    typing: bool,
    /// What the person said last, what Swarm says, how far that was heard, and what was said before.
    asked: String,
    asked_before: String,
    saying: String,
    heard: usize,
    before: String,
    /// Which answers have something that is only in the thread.
    more: HashMap<i64, bool>,
}

/// Bars like a voice, drawn here as the microphone is.
pub fn wave(color: Hsla) -> Div {
    let bars = [6., 12., 17., 9., 13., 6.].map(|h| div().flex_none().w(px(2.)).h(px(h)).rounded(px(1.)).bg(color));
    row().flex_none().h(px(18.)).gap(px(2.)).children(bars)
}

impl Mode {
    /// It is on in this one.
    pub fn is_in(&self, on: &Entity<Swarm>, id: &str) -> bool {
        self.on == *on && self.id == id
    }

    /// It pauses for a reason that is no trouble, or not at all.
    pub fn is_well(&self) -> bool {
        self.why.is_none()
    }

    pub fn is_paused(&self) -> bool {
        self.turns.phase == Phase::Paused
    }

    pub fn waits_for_sound(&self) -> bool {
        self.for_sound
    }

    /// This answer was read aloud already, and all before it.
    pub fn knows(&mut self, step: i64) {
        self.turns.knows(step);
    }

    /// Nobody speaks, and nothing is being thought about.
    fn is_free(&self) -> bool {
        let t = &self.turns;
        t.phase == Phase::Listening && self.hears && !(t.heard() || t.is_held() || t.is_busy() || t.has_rest() || self.typing || self.sending || self.stopping) && self.ear.as_ref().is_some_and(|e| e.voice().is_none_or(|v| v.elapsed() > SILENCE))
    }

    /// A question can be asked now, also while somebody works on an answer.
    fn is_calm(&self) -> bool {
        let t = &self.turns;
        t.can_ask() && self.hears && !(self.typing || self.sending || self.stopping) && self.ear.as_ref().is_some_and(|e| e.voice().is_none_or(|v| v.elapsed() > SILENCE))
    }

    /// What the avatar shows of the talk, or nothing while it pauses.
    pub fn state(&self) -> Option<State> {
        match self.turns.phase {
            Phase::Listening => self.hears.then_some(State::Listening),
            Phase::Speaking if self.sounds => Some(State::Speaking),
            Phase::Thinking | Phase::Speaking => Some(State::Thinking),
            Phase::Paused => self.why.is_some().then_some(State::Trouble),
        }
    }

    /// How loud the person and Swarm are now, from 0 to 1. Who only listens to Swarm is silent.
    pub fn loud(&self) -> (f32, f32) {
        let ear = self.ear.as_ref();
        match self.turns.phase {
            // Softer than a voice is silence here.
            Phase::Listening => (ear.map_or(0., |e| if e.quiet().is_some() { 0. } else { e.level() }), 0.),
            Phase::Speaking => (ear.filter(|_| self.is_talked_over()).map_or(0., Hearing::level), self.mouth.as_ref().map_or(0., |(mouth, _)| mouth.level())),
            Phase::Thinking | Phase::Paused => (0., 0.),
        }
    }

    /// What Swarm said is over, and is what was said before the next words.
    fn said_all(&mut self) {
        if !self.saying.is_empty() {
            self.before = std::mem::take(&mut self.saying);
        }
        self.heard = 0;
    }

    /// The person sends this.
    fn asks_for(&mut self, text: String) {
        self.said_all();
        self.asked_before = self.asked.clone();
        self.asked = if self.turns.went_on() { join(&self.asked, &text) } else { text };
        self.before = self.asked.clone();
    }

    /// What the message is that was just sent.
    fn manner(&mut self, spoken: bool) -> Manner {
        self.cut_sent = self.cut_at.take();
        Manner { spoken, goes_on: self.turns.went_on(), cut_at: self.cut_sent.clone() }
    }

    /// It did not arrive.
    fn take_back(&mut self) {
        self.turns.unsent();
        self.cut_at = self.cut_at.take().or(self.cut_sent.take());
        self.asked = std::mem::take(&mut self.asked_before);
        self.stop = false;
    }

    fn ears(&self) -> MutexGuard<'_, Ears> {
        self.room.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// Swarm speaks no more, but a late microphone can still hear its last words.
    fn falls_silent(&mut self) {
        let stopped = std::mem::take(&mut self.stopped);
        // The loudspeaker is told first, so nothing is played after this.
        let Some(heard) = self.mouth.take().and_then(|(mouth, _)| mouth.heard()) else { return };
        let end = word(&self.saying, heard);
        let from = (0..=end.saturating_sub(TAILS)).rev().find(|i| self.saying.is_char_boundary(*i)).unwrap_or(0);
        let (theirs, later) = {
            let e = self.ears();
            (e.is_theirs(Instant::now()), e.late())
        };
        self.over.ends(&self.saying[from..end], next(&self.saying, end), theirs, later, Instant::now());
        if stopped { self.ears().stopped(Instant::now()) } else { self.ears().ends(Instant::now()) }
    }

    /// What of these words is the person's. None if they do not count, because Swarm speaks and goes on.
    fn persons(&mut self, text: &str, last: bool) -> Option<String> {
        let now = Instant::now();
        // Before the first sound nobody hears Swarm, so all is still theirs.
        if self.turns.phase != Phase::Speaking || !self.sounds {
            let (spoke, all) = { let e = self.ears(); (e.spoke(now), e.is_theirs(now)) };
            let own = self.over.rest(text, last, spoke, all, now);
            // Its first sound can be on its way already.
            self.stopped = self.turns.phase == Phase::Speaking && !own.trim().is_empty();
            return Some(own);
        }
        let quiet = self.over.is_quiet();
        let (theirs, whose, clearly, learns) = {
            let e = self.ears();
            (e.is_theirs(now), e.whose(now), e.is_clearly(now), e.learns())
        };
        self.over.learns(learns);
        // The microphone is only on to notice that somebody speaks: no word counts.
        let (theirs, whose, clearly) = if self.turns.is_alone() { (false, Whose::Nobody, false) } else { (theirs, whose, clearly) };
        let heard = self.mouth.as_ref().and_then(|(mouth, _)| mouth.heard());
        let said = if theirs { String::new() } else { about(&self.saying, heard.unwrap_or(0), quiet) };
        let own = self.over.words(text, last, &said, whose, clearly, now)?;
        if quiet {
            self.turns.talks_over();
        }
        self.stopped = true;
        Some(own)
    }

    /// It was a noise, or somebody who only listens, so Swarm speaks again. After three times for what can have been its own voice
    /// it does not listen any more while it speaks.
    fn goes_on(&mut self) {
        let (voice, clearly) = {
            let e = self.ears();
            (e.voice(), e.is_clearly(Instant::now()))
        };
        if self.turns.phase != Phase::Speaking {
            return;
        }
        let goes_on = self.over.goes_on(voice, clearly, Instant::now());
        // Also if it did not become quiet for what it heard.
        let much = self.over.is_too_much();
        if !goes_on && (!much || self.turns.is_alone() || self.over.is_quiet()) {
            return;
        }
        let mut e = self.ears();
        e.go_on(Instant::now());
        e.is_deaf(much);
        drop(e);
        if much {
            self.turns.speaks_alone();
        }
    }

    /// The person spoke while Swarm said what it said last, all of which was heard, and their words are lost.
    fn is_missed(&self) -> bool {
        (self.turns.is_alone() || self.over.is_unheard()) && self.ears().is_beside()
    }

    /// The person speaks while Swarm does, as far as one can hear that.
    fn is_talked_over(&self) -> bool {
        let e = self.ears();
        e.how() != How::Loud && e.voice().is_some_and(|v| v.elapsed() < Duration::from_millis(200))
    }

    /// Keeps up to where the answer was heard.
    fn cut_off(&mut self) {
        self.turns.unheard("");
        let Some((mouth, words)) = &self.mouth else { return };
        self.heard = self.heard.max(mouth.heard().unwrap_or(0));
        let end = word(&self.saying, self.heard);
        self.turns.unheard(&self.saying[end..]);
        let all = words.is_none() && self.saying[end..].trim().is_empty();
        if !all && (end > 0 || !self.turns.goes_on()) {
            self.cut_at = Some(last_words(&self.saying[..end]));
        }
    }
}

pub fn last_words(text: &str) -> String {
    let words: Vec<&str> = text.split_whitespace().collect();
    let last = words[words.len().saturating_sub(LAST)..].join(" ");
    let from = last.char_indices().rev().nth(LETTERS - 1).map_or(0, |(i, _)| i);
    last[from..].to_string()
}

/// Nothing that is said allows it.
pub fn waits_line(task: Option<String>) -> String {
    task.map_or("Something here waits for your OK, on the screen.".into(), |name| format!("A command waits for your OK, in the task {}.", unmarked(&name)))
}

/// What Swarm said last in the open thread, as it would be read aloud.
fn said_last(s: &Swarm) -> String {
    let all = s.messages.iter().rev().filter(|m| m.role == "assistant");
    all.map(|m| aloud(&m.text).collect::<Vec<_>>().join(" ")).find(|text| !text.is_empty()).unwrap_or_default()
}

/// In one line, with one space where there are more.
fn flat(text: &str) -> String {
    let mut out = String::with_capacity(text.len());
    for c in text.chars() {
        let c = if c.is_whitespace() { ' ' } else { c };
        if c != ' ' || !out.ends_with(' ') {
            out.push(c);
        }
    }
    out
}

impl App {
    /// Voice mode is on in what is in sight now.
    pub fn is_voiced(&self, cx: &Context<Self>) -> bool {
        self.mode.as_ref().is_some_and(|m| self.page == Page::Thread && self.swarm == m.on && self.swarm.read(cx).open == m.id)
    }

    /// Space is for voice mode, and not for the box.
    pub fn has_space(&self, cx: &Context<Self>) -> bool {
        self.mode.is_some() && self.input.read(cx).is_empty()
    }

    /// Turns it on in the open thread, or off there.
    pub fn toggle_voice(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let here = self.is_voiced(cx);
        self.leave_voice(cx);
        window.focus(&self.input.focus_handle(cx));
        if here {
            return;
        }
        self.request_yields(cx);
        self.stop_listening(cx);
        self.stop_speaking(cx);
        self.talk.trouble_is_known();
        let on = self.swarm.clone();
        let (id, past) = on.update(cx, |s, _| {
            let id = s.open.clone();
            let n = s.world().session(&id).map_or(0, |x| x.messages);
            s.voice_in(&id, n);
            (id, (s.messages.iter().filter(|m| m.role == "assistant").map(|m| m.step).max().unwrap_or(0), said_last(s)))
        });
        let (past, before) = past;
        let forgotten = std::env::var(SOONER).ok().and_then(|s| s.parse().ok()).map_or(FORGOTTEN, Duration::from_secs);
        let (turns, to) = Turns::new(past, forgotten, Instant::now());
        let (tell, mut answers) = unbounded();
        let judge = Finished::new(move |a| {
            let _ = tell.unbounded_send(a);
        });
        // It ends with the judge.
        cx.spawn(async move |this, cx| {
            let later = std::env::var_os(LATER);
            while let Some(x) = answers.next().await {
                if let Some(ms) = later.as_ref().and_then(|f| std::fs::read_to_string(f).ok()?.parse().ok()) {
                    cx.background_executor().timer(Duration::from_millis(ms)).await;
                }
                if this.update(cx, |a, cx| a.voice_judged(x, cx)).is_err() {
                    return;
                }
            }
        })
        .detach();
        // Swarm's last words can still be on their way, and its echo is where it was.
        let (room, over) = self.left.take().unwrap_or_else(|| (Arc::new(Mutex::new(Ears::new())), Over::default()));
        room.lock().unwrap_or_else(PoisonError::into_inner).again();
        self.mode = Some(Mode { on: on.clone(), id, turns, judge, asked_n: 0, pause: vec![], pause_words: String::new(), n: self.talk.next(), says: 0, room, over, stopped: false, sounds: false, unheard: false, ear: None, hears: false, loud: VecDeque::from([0.; MOMENTS]), rate: None, mouth: None, voice: Value::Null, here: true, seen: String::new(), away: Default::default(), sending: false, sent: 0, stop: false, stopping: false, skip: String::new(), cut_at: None, cut_sent: None, asks: HashSet::new(), news: VecDeque::new(), why: None, for_sound: false, opens: None, typing: false, asked: String::new(), asked_before: String::new(), saying: String::new(), heard: 0, before, more: HashMap::new() });
        self.asked.begin(Instant::now());
        self.spoken.update(cx, |s, _| s.begin());
        // Whoever leaves sees all that was said.
        self.reading.follow();
        self.do_voice(to, cx);
        self.voice_changed(&on, cx);
        self.show_voice(cx);
        self.pass_time(cx);
        cx.notify();
    }

    /// It ends. What was heard and not sent is in the box.
    pub fn leave_voice(&mut self, cx: &mut Context<Self>) {
        let Some(mut m) = self.mode.take() else { return };
        m.falls_silent();
        let (answer, unsent) = self.asked.end(true);
        if let Some((of, reply)) = answer {
            self.reply(of, reply, cx);
        }
        self.left = Some((m.room.clone(), std::mem::take(&mut m.over).again()));
        m.on.update(cx, |s, _| s.voiced = None);
        self.input.update(cx, |i, cx| {
            i.end_hearing(cx);
            let away = join(&unsent, &(m.away.0 + &m.away.1));
            if !away.trim().is_empty() {
                i.set_text(join(&i.text(), &away), cx);
            }
        });
        self.show_voice(cx);
        cx.notify();
    }

    /// Escape cuts off what is said, or else ends it where it is in sight. True if it did something.
    pub fn escape_voice(&mut self, cx: &mut Context<Self>) -> bool {
        match &self.mode {
            Some(m) if m.turns.phase == Phase::Speaking => self.press_voice(cx),
            Some(_) if self.is_voiced(cx) => self.leave_voice(cx),
            _ => return false,
        }
        true
    }

    /// The person wants to speak now, or goes on after a pause.
    pub fn press_voice(&mut self, cx: &mut Context<Self>) {
        self.stop_speaking(cx);
        self.asked.pressed();
        self.turn(cx, |t, now| t.press(now));
    }

    /// The microphone or the loudspeaker is for something else now.
    pub fn pause_voice(&mut self, cx: &mut Context<Self>) {
        if let Some(m) = &mut self.mode {
            m.for_sound = false;
        }
        self.turn(cx, |t, now| t.pause(now));
    }

    /// A file is played now. Nothing of it may be taken for words, so the microphone is off meanwhile.
    pub fn wait_for_sound(&mut self, cx: &mut Context<Self>) {
        let goes_on = self.mode.as_ref().is_some_and(|m| m.for_sound || !m.is_paused());
        self.pause_voice(cx);
        if let Some(m) = &mut self.mode {
            m.for_sound = goes_on;
        }
    }

    /// It ended, or somebody stopped it. What comes in its place, such as another file, says so first.
    pub fn sound_is_over(&mut self, cx: &mut Context<Self>) {
        self.talk.played_at = Some(Instant::now());
        let app = cx.entity().downgrade();
        cx.defer(move |cx| {
            let _ = app.update(cx, |a, cx| {
                if !a.talk.is_speaking() && a.mode.as_ref().is_some_and(|m| m.for_sound) {
                    a.press_voice(cx);
                }
            });
        });
    }

    fn fail_voice(&mut self, why: Trouble, cx: &mut Context<Self>) {
        self.pause_voice(cx);
        if let Some(m) = &mut self.mode {
            m.why = Some(why);
            // It can be about a provider that worked when the app last asked.
            m.on.clone().update(cx, |s, cx| s.look_at_providers(cx)).detach();
        }
        cx.notify();
    }

    fn turn(&mut self, cx: &mut Context<Self>, what: impl FnOnce(&mut Turns, Instant) -> Vec<Do>) {
        let Some(m) = &mut self.mode else { return };
        let was = (m.turns.phase, m.turns.is_held());
        let to = what(&mut m.turns, Instant::now());
        let why = m.why.is_some();
        if m.turns.phase != Phase::Paused {
            (m.why, m.for_sound) = (None, false);
        }
        // The clock asks often, and most of the time nothing is different.
        let new = !to.is_empty() || was != (m.turns.phase, m.turns.is_held()) || why != m.why.is_some();
        self.do_voice(to, cx);
        if self.mode.as_ref().is_some_and(|m| m.turns.phase == Phase::Paused)
            && let (Some((of, reply)), _) = self.asked.end(false)
        {
            self.reply(of, reply, cx);
        }
        if new {
            self.show_voice(cx);
            cx.notify();
        }
    }

    fn do_voice(&mut self, to: Vec<Do>, cx: &mut Context<Self>) {
        for x in to {
            let Some(m) = &mut self.mode else { return };
            match x {
                Do::Listen if m.ear.is_some() => {}
                Do::Listen => self.open_ear(cx),
                Do::Deaf => {
                    m.rate = m.ear.take().and_then(|e| e.rate()).or(m.rate);
                    (m.hears, m.opens) = (false, None);
                    self.input.update(cx, |i, cx| i.end_hearing(cx));
                }
                Do::Over => {
                    if let Some(ear) = &m.ear {
                        ear.turn_over();
                    }
                }
                Do::Send => self.send_heard(cx),
                // It is not wanted any more if the message could not be sent.
                Do::Ready if m.turns.phase == Phase::Thinking => self.open_mouth(cx),
                Do::Ready => {}
                Do::Speak => {
                    m.sounds = false;
                    m.said_all();
                    if m.turns.says().is_some() {
                        m.cut_at = None;
                    }
                    if !m.turns.asks() {
                        self.asked.other(Instant::now());
                    }
                    // The companion can have saved a new voice since it was opened, and the answer is already said with that.
                    if m.mouth.is_none() || m.voice != m.on.read(cx).speaks_with() {
                        self.open_mouth(cx);
                    }
                }
                Do::Words(text) => {
                    m.saying += &text;
                    if let Some((_, Some(words))) = &m.mouth {
                        let _ = words.send(text);
                    }
                }
                Do::Whole => {
                    if let Some((_, words)) = &mut m.mouth {
                        *words = None;
                    }
                }
                Do::Cut => m.cut_off(),
                Do::Hush => {
                    m.falls_silent();
                    m.mouth = None;
                }
                // Before it arrived there is nothing to stop.
                Do::Stop if m.sending => m.stop = true,
                Do::Stop => self.stop_answer(cx),
                Do::Forgotten => m.why = Some("Nobody has said anything for 5 minutes, so voice mode pauses and the microphone is off".into()),
            }
        }
    }

    fn stop_answer(&mut self, cx: &mut Context<Self>) {
        let Some(m) = &mut self.mode else { return };
        (m.stop, m.stopping) = (false, true);
        let id = m.id.clone();
        m.on.clone().update(cx, |s, cx| s.wait_for_more(id, cx));
    }

    /// The next message has to wait: a stop that comes after it would stop the answer to it.
    pub fn voice_waits(&self, cx: &Context<Self>) -> bool {
        self.mode.as_ref().is_some_and(|m| (m.sending || m.stopping) && self.is_voiced(cx))
    }

    fn open_ear(&mut self, cx: &mut Context<Self>) {
        self.stop_speaking(cx);
        let n = self.talk.next();
        let Some(m) = &mut self.mode else { return };
        let late = m.ears().known_late().unwrap_or(LATE) + ROOM;
        let wait = self.talk.played_at.map_or(Duration::ZERO, |at| late.saturating_sub(at.elapsed()));
        m.opens = (!wait.is_zero()).then_some(n);
        if m.opens.is_some() {
            m.hears = false;
            cx.spawn(async move |this, cx| {
                cx.background_executor().timer(wait).await;
                let _ = this.update(cx, |a, cx| {
                    if a.mode.as_ref().is_some_and(|m| m.opens == Some(n)) {
                        a.open_ear(cx);
                    }
                });
            })
            .detach();
            return;
        }
        let Some(on) = self.mode.as_ref().map(|m| self.who_can_from(&m.on, cx)) else { return };
        let Some(m) = &mut self.mode else { return };
        let (tell, mut news) = unbounded();
        (m.n, m.hears, m.ear) = (n, false, Some(voice::hear(on, m.rate, Some(m.room.clone()), tell)));
        if let (Some((mouth, _)), Some(ear)) = (&m.mouth, &m.ear) {
            mouth.minds(ear);
        }
        m.skip.clear();
        m.over.anew();
        m.loud = VecDeque::from([0.; MOMENTS]);
        if m.here {
            m.seen = self.input.update(cx, |i, cx| {
                i.begin_hearing(cx);
                i.text()
            });
        }
        cx.spawn(async move |this, cx| {
            while let Some(x) = news.next().await {
                if !this.update(cx, |a, cx| a.voice_heard(n, x, cx)).unwrap_or(false) {
                    return;
                }
            }
        })
        .detach();
    }

    /// Whether somebody still wants to know.
    fn voice_heard(&mut self, n: usize, news: Heard, cx: &mut Context<Self>) -> bool {
        self.look_at_box(cx);
        let Some(m) = self.mode.as_mut().filter(|m| m.n == n && m.ear.is_some()) else { return false };
        match news {
            Heard::Begun => m.hears = true,
            Heard::Words { text, last } => {
                let sent = if last { std::mem::take(&mut m.skip) } else { m.skip.clone() };
                let text = if sent.is_empty() { text } else { after(&text, &sent) };
                let speaking = m.turns.phase == Phase::Speaking;
                // How long words take says how long to wait for them when somebody talks over Swarm.
                let voice = m.ears().voice();
                if m.turns.phase == Phase::Listening && !text.trim().is_empty() && let Some(voice) = voice {
                    m.over.took(voice.elapsed());
                }
                let after = m.ears().is_after(Instant::now());
                m.over.answers(after && self.asked.is_asked());
                let Some(text) = m.persons(&text, last) else { return true };
                m.unheard &= text.trim().is_empty();
                // They are sent soon.
                if let Some(api) = m.on.read(cx).api() {
                    api.knock();
                }
                if m.here {
                    m.seen = self.input.update(cx, |i, cx| {
                        i.hear(&text, last, cx);
                        i.text()
                    });
                } else if last {
                    m.away.0 = join(&m.away.0, &text);
                    m.away.1.clear();
                } else {
                    m.away.1 = text.clone();
                }
                if !m.here && join(&m.away.0, &m.away.1).trim().is_empty() {
                    m.turns.held(false, true);
                }
                m.turns.voiced(m.ear.as_ref().and_then(Hearing::voice));
                let to = m.turns.words(&text, last, Instant::now());
                self.do_voice(to, cx);
                // Their pause can have been before Swarm was stopped. If they go on, there comes another one.
                if !speaking {
                    self.judge_words(cx);
                } else if self.mode.as_ref().is_some_and(|m| !m.pause.is_empty() && m.ears().voice().is_some_and(|v| v.elapsed() > PAUSED)) {
                    self.judge(cx);
                }
                self.voice_when_due(cx);
            }
            Heard::Pause(turn) => {
                m.pause = turn;
                m.turns.voiced(m.ear.as_ref().and_then(Hearing::voice));
                self.judge(cx);
            }
            Heard::Over if m.turns.phase == Phase::Speaking => {
                let (apart, learns) = { let e = m.ears(); (e.is_apart(), e.learns()) };
                m.over.learns(learns);
                m.over.quiet(apart, Instant::now());
            }
            Heard::Turn if m.turns.phase == Phase::Speaking => {
                m.stopped = true;
                self.turn(cx, |t, now| t.interrupted(now));
            }
            Heard::Turn => {}
            Heard::Over => m.ears().ends(Instant::now()),
            Heard::Silence => {}
            Heard::Ended(Ok(())) => {
                m.rate = m.ear.take().and_then(|e| e.rate()).or(m.rate);
                self.turn(cx, |t, _| t.silence());
            }
            // If it is still broken when it is the person's turn, that says so.
            Heard::Ended(Err(_)) if m.turns.phase != Phase::Listening => {
                m.ear = None;
                m.turns.is_deaf();
                self.input.update(cx, |i, cx| i.end_hearing(cx));
            }
            Heard::Ended(Err(why)) => self.fail_voice(why, cx),
        }
        self.show_voice(cx);
        cx.notify();
        true
    }

    /// All words of this turn, as far as they are known.
    fn voice_words(&self, cx: &Context<Self>) -> String {
        let Some(m) = &self.mode else { return String::new() };
        let now = if m.here { self.input.read(cx).text() } else { join(&m.away.0, &m.away.1) };
        if m.turns.goes_on() { join(&m.asked, &now) } else { now }
    }

    /// Asks whether the person has finished with the pause that is now.
    fn judge(&mut self, cx: &mut Context<Self>) {
        let words = self.voice_words(cx);
        let Some(m) = self.mode.as_mut().filter(|m| matches!(m.turns.phase, Phase::Listening | Phase::Thinking)) else { return };
        m.asked_n += 1;
        m.judge.ask(m.asked_n, m.pause.clone(), words.clone());
        m.pause_words = words;
    }

    /// Words of this pause came after it was judged: they can say something else.
    fn judge_words(&mut self, cx: &mut Context<Self>) {
        let now = self.voice_words(cx);
        let Some(m) = self.mode.as_mut().filter(|m| m.pause_words != now) else { return };
        match m.turns.seems_finished() {
            // Nobody stops after "because", and it takes no time to see that.
            Some(true) if words::ends(&now).is_some_and(|e| e <= words::FIRST) => {
                m.pause_words = now;
                m.turns.judged(Some(false), Instant::now());
            }
            Some(false) => self.judge(cx),
            _ => {}
        }
    }

    fn voice_judged(&mut self, x: Answer, cx: &mut Context<Self>) {
        let Some(m) = self.mode.as_mut().filter(|m| m.asked_n == x.n) else { return };
        let voice = m.ear.as_ref().and_then(Hearing::voice);
        if voice.is_some_and(|v| v.elapsed() < Duration::from_millis(150)) {
            return; // they go on already
        }
        m.turns.voiced(voice);
        let finished = x.wrong.is_none().then_some(x.sure >= 0.5);
        self.turn(cx, |t, now| t.judged(finished, now));
        self.judge_words(cx); // more can have come since it was asked
        self.voice_when_due(cx);
    }

    /// Sends at that time, and not with the next look at the clock.
    fn voice_when_due(&mut self, cx: &mut Context<Self>) {
        let Some(due) = self.mode.as_ref().and_then(|m| m.turns.due()) else { return };
        cx.spawn(async move |this, cx| {
            cx.background_executor().timer(due.saturating_duration_since(Instant::now())).await;
            let _ = this.update(cx, |a, cx| a.voice_tick(cx));
        })
        .detach();
    }

    /// What the person changes in the box they also send themselves.
    fn look_at_box(&mut self, cx: &mut Context<Self>) {
        let now = self.input.read(cx).text();
        let Some(m) = self.mode.as_mut().filter(|m| m.here) else { return };
        if now.trim().is_empty() {
            m.turns.held(false, true);
        } else if now.trim() != m.seen.trim() {
            m.turns.held(true, false);
        }
    }

    fn voice_tick(&mut self, cx: &mut Context<Self>) {
        self.look_at_box(cx);
        let Some(m) = &self.mode else { return };
        let voice = m.ear.as_ref().and_then(Hearing::voice);
        let waits = m.sending || m.stopping || m.on.read(cx).sending.is_some();
        self.turn(cx, |t, now| {
            t.waits(waits);
            t.voiced(voice);
            t.tick(now)
        });
        self.ask_aloud(cx);
        let awaits = self.asked.awaits(Instant::now());
        if let Some(m) = self.mode.as_mut().filter(|m| m.is_free() && !awaits)
            && let Some(text) = m.news.pop_front()
        {
            self.turn(cx, |t, now| t.say(&text, now));
        }
    }

    /// The person changed what is in the box: then it is there, until that is sent or gone.
    pub fn voice_typed(&mut self, cx: &mut Context<Self>) {
        let now = self.input.read(cx).text();
        let Some(m) = self.mode.as_mut().filter(|m| m.here) else { return };
        let typing = !now.trim().is_empty() && (m.typing || now.trim() != m.seen.trim());
        if std::mem::replace(&mut m.typing, typing) != typing {
            cx.notify();
        }
        self.look_at_box(cx);
        self.show_voice(cx);
    }

    /// The words are in sight, and not the thread and the box.
    fn is_spoken(&self, cx: &Context<Self>) -> bool {
        self.mode.as_ref().is_some_and(|m| !m.typing) && self.is_voiced(cx)
    }

    /// Something is above the words.
    pub fn is_crowded(&self, cx: &Context<Self>) -> bool {
        !self.all.asking(cx).is_empty() || self.has_sounds(cx) || self.voice_trouble(cx).is_some() || self.talk.trouble().is_some() || self.kept.is_some() || !self.swarm.read(cx).model_problem.is_empty()
    }

    /// Says what is to be seen of the talk.
    pub fn show_voice(&mut self, cx: &mut Context<Self>) {
        let (on, theme, crowded) = (self.is_spoken(cx), self.theme, self.is_crowded(cx));
        // The avatar is above the words.
        let companion = self.in_companion(cx);
        // Who writes, or looks at something else, does not wait.
        let softly = self.mode.as_ref().is_none_or(|m| !m.typing) && self.page == Page::Thread;
        let look = self.mode.as_mut().filter(|_| on).map(|m| {
            let phase = m.turns.phase;
            if phase == Phase::Listening {
                m.said_all();
            }
            if let Some((mouth, _)) = &m.mouth
                && phase == Phase::Speaking
            {
                m.heard = m.heard.max(mouth.heard().unwrap_or(0));
            }
            let input = self.input.read(cx);
            let goes_on = m.turns.goes_on();
            let (swarms, text, guess) = match phase {
                Phase::Speaking => (true, m.saying.clone(), 0..0),
                Phase::Thinking => (false, m.asked.clone(), 0..0),
                Phase::Paused if input.is_empty() => (true, m.saying.clone(), 0..0),
                // Both messages are one for the person too.
                _ => {
                    let (all, guess) = (if goes_on { join(&m.asked, &input.text()) } else { input.text() }, input.guess());
                    let from = all.len() - input.text().len();
                    (false, all, from + guess.start..from + guess.end)
                }
            };
            let guess = flat(&text[..guess.start]).len()..flat(&text[..guess.end]).len();
            let before = if phase == Phase::Thinking || goes_on { "" } else { &m.before };
            // Before the microphone is on nobody should think that they are heard.
            let phase = if phase == Phase::Listening && !m.hears { Phase::Paused } else { phase };
            Look { theme, phase, swarms, text: flat(&text).into(), guess, heard: flat(&m.saying[..word(&m.saying, m.heard)]).len(), before: flat(before).into(), more: swarms && m.turns.says().is_some_and(|n| m.more.get(&n) == Some(&true)), lines: if crowded { 2 } else if companion { LINES - 1 } else { LINES } }
        });
        self.spoken.update(cx, |s, cx| {
            if let Some(look) = look {
                s.set(look, theme, cx);
            }
            s.show(on, softly, cx);
        });
    }

    /// Looks at the clock and moves the bars, until voice mode ends or is begun anew.
    fn pass_time(&self, cx: &mut Context<Self>) {
        let of = self.mode.as_ref().map(|m| (m.on.clone(), m.id.clone()));
        cx.spawn(async move |this, cx| {
            loop {
                cx.background_executor().timer(BEAT).await;
                let go_on = this.update(cx, |a, cx| {
                    let Some(m) = a.mode.as_mut().filter(|m| of.as_ref().is_some_and(|(on, id)| m.on == *on && m.id == *id)) else { return false };
                    let phase = m.turns.phase;
                    // Who talks over Swarm sees that they are heard.
                    let theirs = phase == Phase::Speaking && m.is_talked_over();
                    let (person, own) = m.loud();
                    let level = match phase {
                        Phase::Listening => Some(person),
                        Phase::Speaking => Some(if theirs { person } else { own }),
                        Phase::Thinking => None,
                        Phase::Paused => Some(0.),
                    };
                    if phase == Phase::Listening {
                        m.loud.pop_front();
                        m.loud.push_back(m.ear.as_ref().map_or(0., Hearing::level));
                    }
                    m.goes_on();
                    if phase != Phase::Paused {
                        a.voice_tick(cx);
                    }
                    a.show_companion(cx);
                    if a.is_spoken(cx) {
                        if phase == Phase::Speaking {
                            a.show_voice(cx);
                        }
                        a.spoken.update(cx, |s, cx| s.hears(level, phase == Phase::Speaking && !theirs, cx));
                    } else if phase == Phase::Listening {
                        cx.notify(); // the bars in the line are of the app
                    }
                    true
                });
                if !go_on.unwrap_or(false) {
                    return;
                }
            }
        })
        .detach();
    }

    /// The person sends what is in the box. Says what of a talk it is.
    pub fn voice_sends(&mut self, cx: &mut Context<Self>) -> Manner {
        if !self.is_voiced(cx) {
            return Manner::default();
        }
        let Some(m) = &mut self.mode else { return Manner::default() };
        let spoken = m.turns.heard();
        self.asked.other(Instant::now());
        m.sending = true;
        let (text, guess) = (self.input.read(cx).text(), self.input.read(cx).guess());
        m.skip = text[guess].to_string();
        self.turn(cx, |t, now| t.sent(now));
        let Some(m) = &mut self.mode else { return Manner::default() };
        m.asks_for(text);
        let how = m.manner(spoken);
        self.show_voice(cx);
        how
    }

    /// What was in the box is on its way, and the next words come there.
    pub fn voice_took(&mut self, cx: &mut Context<Self>) {
        let Some(m) = self.mode.as_mut().filter(|m| m.here) else { return };
        m.seen.clear();
        if m.ear.is_some() {
            self.input.update(cx, |i, cx| i.begin_hearing(cx));
        }
    }

    /// The person has finished.
    fn send_heard(&mut self, cx: &mut Context<Self>) {
        let Some(m) = &self.mode else { return };
        let (on, id, went_on) = (m.on.clone(), m.id.clone(), m.turns.went_on());
        let words = if m.here { self.input.read(cx).text() } else { join(&m.away.0, &m.away.1) };
        let mut all = words.clone();
        if went_on {
            self.asked.other(Instant::now());
        } else {
            let open = self.open_questions(cx);
            match self.asked.hears(&words, &id, open, Instant::now()) {
                Then::Tell(text) => all = text,
                Then::Say(line) => return self.took_answer(Some(line), cx),
                Then::Nothing => return self.took_answer(None, cx),
            }
        }
        let ready = self.can_tell(cx);
        let Some(m) = &mut self.mode else { return };
        if !ready {
            m.turns.unsent();
            if all != words {
                self.keep_words(all, cx);
            }
            self.fail_voice("What you said could not be sent now. It is still there: Enter sends it".into(), cx);
            return;
        }
        m.sending = true;
        let text = self.take_words(cx);
        let text = if all == words { text } else { all };
        let Some(m) = &mut self.mode else { return };
        m.asks_for(text.clone());
        let how = m.manner(true);
        self.voice_took(cx);
        on.update(cx, |s, cx| s.send_to(id, text, how, cx));
    }

    /// Whether a message can go to the thread now.
    fn can_tell(&self, cx: &Context<Self>) -> bool {
        let Some(m) = &self.mode else { return false };
        let s = m.on.read(cx);
        s.is_up() && s.world().session(&m.id).map_or(s.is_ready(), |x| !s.model_unavailable(&x.model)) && !s.changing_model && s.sending.is_none()
    }

    /// What was heard, which is not in the box any more then.
    fn take_words(&mut self, cx: &mut Context<Self>) -> String {
        let Some(m) = &mut self.mode else { return String::new() };
        // A guess that did not become final in time goes as it is, and comes again.
        if m.here {
            let (text, guess) = (self.input.read(cx).text(), self.input.read(cx).guess());
            m.skip = text[guess].to_string();
            self.input.update(cx, |i, cx| i.take_text(cx))
        } else {
            m.skip = std::mem::take(&mut m.away.1);
            join(&std::mem::take(&mut m.away.0), &m.skip)
        }
    }

    /// These are there in place of what was heard, for the person to send.
    fn keep_words(&mut self, text: String, cx: &mut Context<Self>) {
        let Some(m) = &mut self.mode else { return };
        if m.here {
            m.seen = text.clone();
            self.input.update(cx, |i, cx| i.set_text(text, cx));
        } else {
            m.away = (text, String::new());
        }
    }

    /// The questions that are with the person, of all computers, and the commands that wait for their click.
    fn open_questions(&self, cx: &Context<Self>) -> Vec<Asking<Entity<Swarm>>> {
        let list = self.all.questions(cx).into_iter().filter(|(on, q)| on.read(cx).example.is_none() && (q.run.is_none() || q.waits_to_run()));
        list.map(|(on, q)| {
            let title = if q.title.is_empty() { "A thread" } else { &q.title };
            let from = self.all.label(on, cx).map_or(title.to_string(), |place| format!("{title} on {place}"));
            Asking { on: on.clone(), q: q.clone(), from }
        }).collect()
    }

    /// Asks the next question once nobody speaks, and does what became of the last one.
    fn ask_aloud(&mut self, cx: &mut Context<Self>) {
        let Some(m) = &self.mode else { return };
        let (now, t) = (Instant::now(), &m.turns);
        let free = t.phase == Phase::Listening && !t.is_busy() || t.thinks(now) >= LONG;
        let moment = Moment { now, calm: m.is_calm(), asks: t.asks(), heard: t.heard() };
        let mut asked = std::mem::replace(&mut self.asked, Asked::new());
        let is_open = |x: &Asking<Entity<Swarm>>| x.on.read(cx).world().questions.as_ref().is_none_or(|all| all.iter().any(|q| q.id == x.q.id && q.is_theirs()));
        let act = asked.tick(moment, is_open, || if free { self.open_questions(cx) } else { vec![] });
        self.asked = asked;
        match act {
            None => {}
            Some(Act::Say(line)) => self.turn(cx, |t, now| t.ask(&line, now)),
            Some(Act::Answer(of, reply)) => self.reply(of, reply, cx),
            Some(Act::Tell(words)) => self.tell(words, cx),
            Some(Act::Hush) => self.press_voice(cx),
        }
    }

    /// What was just heard is about a question, and no message.
    fn took_answer(&mut self, line: Option<String>, cx: &mut Context<Self>) {
        let text = self.take_words(cx);
        let Some(m) = &mut self.mode else { return };
        m.asks_for(text);
        let on = m.on.clone();
        self.voice_took(cx);
        self.turn(cx, |t, now| t.takes(line.as_deref(), now));
        // Whether somebody still works on an answer to something else.
        self.voice_changed(&on, cx);
    }

    /// Words that were heard before and are no answer are a message after all.
    fn tell(&mut self, words: String, cx: &mut Context<Self>) {
        if !self.can_tell(cx) {
            return self.keep_words(words, cx);
        }
        let Some(m) = &mut self.mode else { return };
        m.sending = true;
        self.turn(cx, |t, now| t.sent(now));
        let Some(m) = &mut self.mode else { return };
        m.asks_for(words.clone());
        let (on, id, how) = (m.on.clone(), m.id.clone(), m.manner(true));
        self.show_voice(cx);
        on.update(cx, |s, cx| s.send_to(id, words, how, cx));
    }

    /// The person's answer goes to who asked. This answers questions only: a risky command is allowed with a click.
    fn reply(&mut self, of: Asking<Entity<Swarm>>, reply: Reply, cx: &mut Context<Self>) {
        let body = reply.body();
        let (app, on, from) = (cx.entity().downgrade(), of.on.clone(), of.from);
        let then = move |why: Option<String>, cx: &mut Context<Swarm>| {
            let Some(why) = why else { return };
            // The computer is still being changed here.
            cx.defer(move |cx| {
                let _ = app.update(cx, |a, cx| {
                    let line = format!("Your answer did not get to {from}: {}", crate::permit::sentence(&why));
                    if a.mode.is_some() {
                        a.turn(cx, |t, now| t.say(&line, now));
                    } else {
                        on.update(cx, |s, _| s.problem = line);
                    }
                });
            });
        };
        of.on.update(cx, |s, cx| s.reply(of.q.id, body, cx, then));
    }

    fn open_mouth(&mut self, cx: &mut Context<Self>) {
        let n = self.talk.next();
        let Some(on) = self.mode.as_ref().map(|m| self.who_can_from(&m.on, cx)) else { return };
        let Some(m) = &mut self.mode else { return };
        let ((words, text), (tell, mut news)) = (channel(), unbounded());
        let mouth = voice::speak(on, text, Some(m.room.clone()), tell);
        if let Some(ear) = &m.ear {
            mouth.minds(ear);
        }
        (m.says, m.mouth, m.voice) = (n, Some((mouth, Some(words))), m.on.read(cx).speaks_with());
        cx.spawn(async move |this, cx| {
            while let Some(x) = news.next().await {
                let go_on = this.update(cx, |a, cx| {
                    let Some(m) = a.mode.as_mut().filter(|m| m.says == n && m.mouth.is_some()) else { return false };
                    match x {
                        Spoke::Begun => {
                            let voice = m.ears().voice();
                            // They are, if a guess was sent that is not final yet.
                            m.over.begins(voice, !m.skip.is_empty(), Instant::now());
                            m.pause.clear();
                            m.sounds = true;
                            m.turns.sounds(Instant::now());
                        }
                        Spoke::Ended(Ok(())) => {
                            let (asks, missed) = (m.turns.asks(), m.is_missed());
                            if asks {
                                a.asked.heard_all();
                            }
                            if asks && missed {
                                a.asked.missed();
                            }
                            m.falls_silent();
                            m.mouth = None;
                            let tells = missed && !asks && !std::mem::replace(&mut m.unheard, true);
                            a.turn(cx, |t, now| t.spoke(now));
                            if tells {
                                a.turn(cx, |t, now| t.say(UNHEARD, now));
                            }
                        }
                        Spoke::Ended(Err(why)) => {
                            if m.turns.asks() {
                                a.asked.takes_back();
                            }
                            a.fail_voice(why, cx)
                        }
                    }
                    true
                });
                if !go_on.unwrap_or(false) {
                    return;
                }
            }
        })
        .detach();
    }

    /// News of a thread.
    pub fn voice_told(&mut self, on: &Entity<Swarm>, told: &Told, cx: &mut Context<Self>) {
        let Some(m) = self.mode.as_mut().filter(|m| m.on == *on) else { return };
        match told {
            Told::Writes { step, text, whole } => {
                m.more.insert(*step, leaves_out(text));
                self.turn(cx, |t, now| t.answer(*step, text, *whole, now))
            }
            Told::News(text) => m.news.push_back(aloud(text).collect::<Vec<_>>().join(" ")),
            Told::Sent { from, n, .. } if m.sending && *from == m.id => {
                m.sending = false;
                match n {
                    Some((n, step)) => {
                        m.sent = *n;
                        let stop = m.stop;
                        self.turn(cx, |t, now| t.arrived(*step, now));
                        if stop {
                            self.stop_answer(cx);
                        }
                    }
                    None => {
                        m.take_back();
                        self.fail_voice("What you said did not arrive. It is in the box again: Enter sends it".into(), cx);
                    }
                }
                self.voice_changed(on, cx);
            }
            Told::Stopped(id) if *id == m.id => m.stopping = false,
            _ => {}
        }
    }

    /// Something is different on a computer: maybe the answer is whole, or a command waits.
    pub fn voice_changed(&mut self, on: &Entity<Swarm>, cx: &mut Context<Self>) {
        self.voice_moved(cx);
        let Some(m) = self.mode.as_mut().filter(|m| m.on == *on) else { return };
        let s = on.read(cx);
        // Who opens a thread in voice mode is there before its messages are.
        let late = m.before.is_empty() && m.asked.is_empty() && m.saying.is_empty() && s.open == m.id;
        if late {
            m.before = said_last(s);
        }
        let late = late && !m.before.is_empty();
        let busy = m.sending || !s.voiced_rests(m.sent);
        let failed = s.world().session(&m.id).map(|x| x.problem()).filter(|p| !p.is_empty() && !busy && m.turns.is_busy());
        let waits: Vec<(String, Option<String>)> = s.world().asking().into_iter().filter(|x| [&x.chat, &x.id].contains(&&m.id)).filter_map(|x| Some((x.asks.as_ref()?.call.clone(), (x.id != m.id).then(|| x.name())))).filter(|(call, _)| m.asks.insert(call.clone())).collect();
        self.turn(cx, |t, now| t.busy(busy, now));
        if late {
            self.show_voice(cx);
        }
        for (_, name) in waits {
            // Without a name it is who the person talks with, and a tool of an MCP server.
            let line = waits_line(name);
            self.turn(cx, |t, now| t.say(&line, now));
        }
        if let Some(why) = failed {
            self.fail_voice(why.into(), cx);
        }
    }

    /// Another thread or page is in sight, or the one with voice mode is again: the words go along.
    pub fn voice_moved(&mut self, cx: &mut Context<Self>) {
        let here = self.is_voiced(cx);
        let Some(m) = self.mode.as_mut().filter(|m| m.here != here) else { return };
        m.here = here;
        if here {
            let (sure, guess) = std::mem::take(&mut m.away);
            let hears = m.ear.is_some();
            m.seen = self.input.update(cx, |i, cx| {
                if !sure.trim().is_empty() {
                    i.set_text(join(&i.text(), &sure), cx);
                }
                i.begin_hearing(cx);
                i.hear(&guess, false, cx);
                if !hears {
                    i.end_hearing(cx);
                }
                i.text()
            });
        } else if m.turns.heard() {
            m.away = self.input.update(cx, |i, cx| i.take_heard(cx));
        } else {
            self.input.update(cx, |i, cx| i.end_hearing(cx));
        }
        self.show_voice(cx);
        cx.notify();
    }

    /// In the bar of a thread of the Orchestrator.
    pub fn voice_button(&self, size: f32, cx: &Context<Self>) -> Option<Stateful<Div>> {
        let (t, s) = (self.theme, self.swarm.read(cx));
        if !self.inside || s.open.is_empty() || s.example.is_some() || s.world().session(&s.open).is_some_and(|x| x.is_agent()) {
            return None;
        }
        let on = self.is_voiced(cx);
        let button = row()
            .id("voice-mode")
            .flex_none()
            .size(px(size))
            .justify_center()
            .rounded(t.round(8.))
            .cursor_pointer()
            .map(|d| if on { d.bg(t.accent).hover(move |s| s.bg(t.accent.opacity(0.85))) } else { d.hover(move |s| s.bg(t.hover)) })
            .child(wave(if on { t.on_accent } else { t.muted }))
            .tooltip(self.tip(if on { "Leave voice mode" } else { "Voice mode: talk without typing" }))
            .on_click(cx.listener(|a, _, window, cx| a.toggle_voice(window, cx)));
        Some(button)
    }

    /// Whose turn it is: a sign, a word, and what the person can do.
    fn whose_turn(&self, m: &Mode, empty: bool) -> (gpui::AnyElement, &'static str, &'static str) {
        let t = self.theme;
        match m.turns.phase {
            Phase::Listening if !m.hears => (busy(&t, "voice-ear"), "Turning the microphone on", ""),
            Phase::Listening => (bars(&t, &m.loud).into_any_element(), "Listening", if m.turns.has_rest() { if empty { "Space reads the rest" } else { "A click reads the rest" } } else if m.turns.is_held() { "Enter sends it" } else { "A pause sends what you say" }),
            Phase::Thinking => (busy(&t, "voice-thinks"), "Thinking", "Just go on if there is more"),
            Phase::Speaking => (wave(t.accent).into_any_element(), "Speaking", if !m.turns.is_alone() { "Talk over it to cut in" } else if empty { "Space to speak yourself" } else { "Escape to speak yourself" }),
            Phase::Paused => (div().flex_none().size(px(9.)).rounded(px(2.)).bg(t.muted).into_any_element(), "Paused", if m.for_sound { "It goes on after the sound" } else if empty { "Space goes on" } else { "Enter sends it, a click goes on" }),
        }
    }

    /// In place of the thread and the box: room for the words, see spoken.rs. What waits for the person
    /// is above them, and what one can do below.
    pub fn talking(&self, seen: f32, space: Size<Pixels>, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let wide = space.width;
        let empty = self.input.read(cx).is_empty();
        let place = self.spoken.read(cx).place.clone();
        let low = if place.get().size.width < px(NARROW) { 12. } else { 20. };
        let all = div().size_full().relative().child(canvas(move |at, _, _| place.set(at), |_, _, _, _| {}).absolute().size_full());
        let Some(m) = self.mode.as_ref().filter(|_| self.is_spoken(cx)) else { return all };
        let (state, can): (_, &[&str]) = match m.turns.phase {
            Phase::Listening if !m.hears => ("Turning the microphone on", &["[Esc] leaves"]),
            Phase::Listening if m.turns.has_rest() => ("Listening", &["Go on speaking", "[Space] reads the rest", "[Esc] leaves"]),
            Phase::Listening => ("Listening", &["A pause sends what you say", "[Esc] leaves"]),
            Phase::Thinking => ("Thinking", &["Just go on if there is more", "[Esc] leaves"]),
            Phase::Speaking if m.turns.is_alone() => ("Speaking", &["[Space] or [Esc] to cut in"]),
            Phase::Speaking => ("Speaking", &["Talk over it to cut in", "[Esc] stops it"]),
            Phase::Paused if m.for_sound => ("Paused", &["It goes on after the sound", "[Esc] stops it"]),
            Phase::Paused if empty => ("Paused", &["[Space] goes on", "[Esc] leaves"]),
            Phase::Paused => ("Paused", &["[Enter] sends it", "A click goes on", "[Esc] leaves"]),
        };
        let press = div().id("voice-turn").px(px(14.)).when(m.turns.phase != Phase::Listening || m.turns.has_rest(), |d| d.cursor_pointer().on_click(cx.listener(|a, _, _, cx| a.press_voice(cx)))).child(hints(&t, state, can));
        // It has the keys, and nobody sees it until something is written.
        let keys = div()
            .absolute()
            .left(px(28.))
            .bottom(px(28.))
            .size(px(1.))
            .overflow_hidden()
            .opacity(0.)
            .key_context(if empty { "Composer Voiced" } else { "Composer" })
            .on_action(cx.listener(|a, _: &crate::app::Speak, _, cx| a.press_voice(cx)))
            .on_action(cx.listener(|a, _: &crate::app::Send, window, cx| a.send(window, cx)))
            .child(div().w(px(400.)).child(self.input.clone()));
        all.child(row().absolute().bottom(px(low)).left_0().w_full().justify_center().opacity(seen).child(press))
            // Until then all of it is in the thread that goes.
            .when(seen == 1., |d| {
                let width = (wide - px(56.)).max(px(0.)).min(px(COMPOSER_MAX));
                let (top, bottom) = (px(64.), px(WORDS + 124.));
                let above = div().id("voice-above").absolute().top(top).left_0().w_full().bottom(bottom).overflow_y_scroll();
                d.children(self.companion_large(cx)).child(above.child(row().justify_center().px(px(28.)).child(self.known_first(width, space.height - top - bottom, cx).children(self.kept_line()).when(self.has_sounds(cx), |d| d.child(self.sounds_above(f32::from(width), cx)))))).child(keys)
            })
    }

    /// At the top of the box, where voice mode is on. A click there is like Space.
    pub fn voice_line(&self, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let m = self.mode.as_ref().filter(|_| self.is_voiced(cx))?;
        let (sign, word, hint) = self.whose_turn(m, self.input.read(cx).is_empty());
        let line = row()
            .id("voice-turn")
            .h(px(28.))
            .px(px(7.))
            .gap(px(10.))
            .min_w_0()
            .rounded(t.round(6.))
            .child(sign)
            .child(div().flex_none().text_size(px(13.)).font_weight(FontWeight::BOLD).child(word))
            .child(cut(13., hint).text_color(t.muted))
            .when(m.turns.phase != Phase::Listening || m.turns.has_rest(), |d| d.cursor_pointer().hover(move |s| s.bg(t.hover)).on_click(cx.listener(|a, _, _, cx| a.press_voice(cx))));
        Some(col().w_full().child(line))
    }

    /// Why voice mode pauses, if it is in sight.
    pub fn voice_trouble(&self, cx: &Context<Self>) -> Option<&Trouble> {
        self.mode.as_ref().filter(|_| self.is_voiced(cx))?.why.as_ref()
    }

    pub fn voice_trouble_known(&mut self) {
        if let Some(m) = &mut self.mode {
            m.why = None;
        }
    }

    /// In the list of threads.
    pub fn voice_mark(&self, on: &Entity<Swarm>, id: &str) -> Option<Div> {
        self.mode.as_ref().filter(|m| m.on == *on && m.id == id).map(|_| wave(self.theme.accent))
    }

    /// Below everything, while something else is in sight: where voice mode is on, what it does, and
    /// what it hears. A click leads back.
    pub fn voice_sign(&self, cx: &Context<Self>) -> Option<Stateful<Div>> {
        let t = self.theme;
        let m = self.mode.as_ref().filter(|_| !self.is_voiced(cx))?;
        let (sign, word, _) = self.whose_turn(m, true);
        let name = m.on.read(cx).world().session(&m.id).map_or(String::new(), |x| x.name());
        let words = match &m.why {
            Some(why) => crate::permit::sentence(&why.text),
            None => join(&m.away.0, &m.away.1),
        };
        let line = row()
            .id("voice-sign")
            .flex_none()
            .h(px(38.))
            .px(px(18.))
            .gap(px(10.))
            .bg(t.panel)
            .border_t_1()
            .border_color(t.edge)
            .cursor_pointer()
            .hover(move |s| s.bg(t.hover))
            .child(sign)
            .child(div().flex_none().text_size(px(13.)).font_weight(FontWeight::BOLD).child(word))
            .child(small(&t, name).flex_none().max_w(px(260.)).truncate())
            .child(cut(13., words).text_color(t.text))
            .child(small(&t, "Back to it").flex_none().text_color(t.accent))
            .on_click(cx.listener(|a, _, window, cx| {
                if let Some((on, id)) = a.mode.as_ref().map(|m| (m.on.clone(), m.id.clone())) {
                    a.open(&on, &id, window, cx);
                }
            }));
        Some(line)
    }
}
