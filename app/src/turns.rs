//! Taking turns in a conversation that is spoken: who listens, who thinks and who speaks, and when it
//! goes on. It knows no window, no thread and no sound. Whoever uses it says what happened, and does
//! what comes back, in that order. Only one of the two speaks at a time.

use std::collections::VecDeque;
use std::time::{Duration, Instant};

use crate::growing::Growing;

/// So long after the last voice what was said is sent, if the person does not seem to have finished.
pub const OPEN: Duration = Duration::from_secs(4);
/// The same if nobody can judge that.
pub const UNKNOWN: Duration = Duration::from_secs(2);
/// So long before that the last words are asked for, because they take a moment.
const ASKS: Duration = Duration::from_millis(500);
/// If they do not come in this time, what was heard until then counts.
const OWED: Duration = Duration::from_millis(2500);
/// So long the microphone is open without a word from the person before it pauses.
pub const FORGOTTEN: Duration = Duration::from_secs(5 * 60);
/// After something was read aloud the person has at least this long for an answer.
const ANSWER: Duration = Duration::from_secs(10);
/// Words that were said just before Swarm began to speak are known this much later at most.
const LATE: Duration = Duration::from_secs(2);

#[derive(Clone, Copy, PartialEq, Debug)]
pub enum Phase {
    Listening,
    /// The person has finished, and nothing is there to be said yet.
    Thinking,
    Speaking,
    /// Nothing goes on until the person says so.
    Paused,
}

#[derive(PartialEq, Debug)]
pub enum Do {
    /// The microphone on, if it is not, and off at once. What was heard stays.
    Listen,
    Deaf,
    /// The turn is over: the last words are wanted now.
    Over,
    /// The words that were heard are a message.
    Send,
    /// Something will be said soon. If nothing is after all, `Hush` comes.
    Ready,
    /// Begin to speak; the words follow, and then their end.
    Speak,
    Words(String),
    Whole,
    /// The person hears no more of the answer that is said now. `Hush` follows.
    Cut,
    /// Stop speaking at once.
    Hush,
    /// The person had not finished: nobody is to work on an answer yet.
    Stop,
    /// Nobody said a word for long.
    Forgotten,
}

/// Something to be said. Its text can still grow.
struct Saying {
    /// Answers have a number that grows. What is said beside them has none.
    n: Option<i64>,
    growing: Growing,
    /// What can be said and is not on its way.
    ready: String,
    whole: bool,
    /// It is about a question to the person. What they say then is no rest of what they said before, and stops nothing else.
    asks: bool,
}

/// An answer that the person talked over, until their next message is sent. They can have the rest of it.
struct Kept {
    /// What nobody heard of it.
    rest: String,
    sayings: VecDeque<Saying>,
    past: i64,
    asked: bool,
    goes_on: bool,
}

impl Kept {
    /// It is still written.
    fn grow(&mut self, n: i64, text: &str, whole: bool) {
        if n <= self.past {
            return;
        }
        let i = self.sayings.iter().position(|s| s.n == Some(n)).unwrap_or_else(|| {
            let i = (1..self.sayings.len()).find(|i| self.sayings[*i].n.is_some_and(|m| m > n)).unwrap_or(self.sayings.len());
            self.sayings.insert(i, Saying { n: Some(n), growing: Growing::default(), ready: String::new(), whole: false, asks: false });
            i
        });
        let s = &mut self.sayings[i];
        if !s.whole {
            s.ready += &s.growing.more(text, whole);
            s.whole = whole;
        }
    }
}

pub struct Turns {
    pub phase: Phase,
    /// Words were heard that are not sent.
    heard: bool,
    /// When the last of them became final, if nothing came after it.
    sure: Option<Instant>,
    /// When the words last changed, and when there was a voice last.
    new: Option<Instant>,
    voice: Option<Instant>,
    /// Whether the person seems to have finished with this pause, once that is judged.
    finished: Option<bool>,
    /// When the last words of this pause were asked for.
    over: Option<Instant>,
    /// The person changes them, so only they send them.
    held: bool,
    /// The microphone was open without a new word for this long, and is again since then.
    quiet: Duration,
    since: Option<Instant>,
    forgotten: Duration,
    /// Somebody works on an answer.
    busy: bool,
    /// What is to be said, the next one first. While somebody speaks it is that.
    sayings: VecDeque<Saying>,
    /// Answers up to this one were said, or nobody wants to hear them any more.
    past: i64,
    /// The person cut an answer off: the rest of it is not said.
    cut: bool,
    kept: Option<Kept>,
    /// `Ready` was said, and nothing came of it yet.
    ready: bool,
    /// The microphone is on, or what it heard last is still on its way.
    open: bool,
    /// Since when that is so without a word from the person, while somebody thinks or speaks.
    idle: Option<Instant>,
    /// A message of the person was sent, and nothing of an answer to it was heard.
    asked: bool,
    /// What is heard now belongs to the message before it, and whether that was so with the last one that was sent.
    goes_on: bool,
    went_on: bool,
    /// Nobody can talk over Swarm in this talk, so the microphone is off while it speaks.
    alone: bool,
    /// Nothing can be sent at the moment.
    waits: bool,
    /// Answers to what was said before the last message can still come, and it is not known yet which these are.
    unsure: bool,
}

impl Turns {
    /// Begins to listen. Answers up to `past` are old.
    pub fn new(past: i64, forgotten: Duration, now: Instant) -> (Turns, Vec<Do>) {
        let mut t = Turns { phase: Phase::Paused, heard: false, sure: None, new: None, voice: None, finished: None, over: None, held: false, quiet: Duration::ZERO, since: None, forgotten, busy: false, sayings: VecDeque::new(), past, cut: false, kept: None, ready: false, open: false, idle: None, asked: false, goes_on: false, went_on: false, alone: false, waits: false, unsure: false };
        let to = t.listen(now);
        (t, to)
    }

    /// Words were heard that are not sent.
    pub fn heard(&self) -> bool {
        self.heard
    }

    /// They did not arrive, so they are there again.
    pub fn unsent(&mut self) {
        (self.heard, self.busy, self.asked, self.unsure) = (true, false, false, false);
        self.goes_on = self.went_on;
    }

    /// They arrived. What is written from this step on is an answer to them.
    pub fn arrived(&mut self, step: i64, now: Instant) -> Vec<Do> {
        if std::mem::take(&mut self.unsure) {
            self.past = self.past.max(step - 1);
            self.sayings.retain(|s| s.n.is_none_or(|n| n >= step));
        }
        self.settle(now)
    }

    /// The message that is sent next is the rest of the one before.
    pub fn goes_on(&self) -> bool {
        self.goes_on
    }

    /// That was so with the last one that was sent.
    pub fn went_on(&self) -> bool {
        self.went_on
    }

    /// Whether something has to be over before the next message can go.
    pub fn waits(&mut self, waits: bool) {
        self.waits = waits;
    }

    /// The number of the answer that is said now.
    pub fn says(&self) -> Option<i64> {
        self.sayings.front().filter(|_| self.phase == Phase::Speaking)?.n
    }

    /// Answers up to this one were heard elsewhere while it paused.
    pub fn knows(&mut self, n: i64) {
        self.past = self.past.max(n);
        self.sayings.retain(|s| s.n.is_none_or(|m| m > n));
    }

    pub fn is_busy(&self) -> bool {
        self.busy
    }

    /// Only the person sends them.
    pub fn is_held(&self) -> bool {
        self.held
    }

    /// When the words that were heard are sent, if nothing more is said.
    pub fn due(&self) -> Option<Instant> {
        let ends = self.ends().filter(|_| !self.held && !self.waits)?;
        match (self.sure, self.over) {
            (Some(sure), _) => Some(ends.max(sure)),
            (_, Some(over)) => Some(ends.max(over.max(self.new?) + OWED)),
            _ => None,
        }
    }

    /// When this pause is long enough.
    fn ends(&self) -> Option<Instant> {
        let new = self.new.filter(|_| self.heard && self.phase == Phase::Listening)?;
        let wait = match self.finished {
            Some(true) => Duration::ZERO,
            Some(false) => OPEN,
            None => UNKNOWN,
        };
        // Words are known some time after they are said. If there was no voice for longer, it was not noticed.
        let voice = self.voice.filter(|v| *v + UNKNOWN > new).unwrap_or(new);
        // A voice that never pauses is not the person's, if there are no words in it.
        Some((voice + wait).min(new + OPEN))
    }

    /// When there was a voice last. After a new one the next pause counts.
    pub fn voiced(&mut self, at: Option<Instant>) {
        if at != self.voice {
            (self.voice, self.finished, self.over) = (at, None, None);
        }
    }

    /// Whether the person seems to have finished. None if nobody can say that.
    pub fn judged(&mut self, finished: Option<bool>, now: Instant) -> Vec<Do> {
        self.finished = finished;
        // The words can still be on their way, also those of who goes on while Swarm thinks.
        let theirs = matches!(self.phase, Phase::Listening | Phase::Thinking);
        if finished == Some(true) && theirs && self.over.is_none() {
            self.over = Some(now);
            return vec![Do::Over];
        }
        vec![]
    }

    /// Whether they were judged to have finished.
    pub fn seems_finished(&self) -> Option<bool> {
        self.finished
    }

    fn listen(&mut self, now: Instant) -> Vec<Do> {
        (self.phase, self.since, self.open) = (Phase::Listening, Some(now), true);
        self.quiet = self.quiet.min(self.forgotten.saturating_sub(ANSWER));
        let mut to = self.not_ready();
        to.push(Do::Listen);
        to
    }

    /// Nothing will be said now.
    fn not_ready(&mut self) -> Vec<Do> {
        if std::mem::take(&mut self.ready) { vec![Do::Hush] } else { vec![] }
    }

    /// Nobody listens to the person now, but the microphone stays on: they may not have finished.
    fn leave(&mut self, phase: Phase, now: Instant) {
        self.quiet += self.since.take().map_or(Duration::ZERO, |s| now - s);
        (self.phase, self.idle) = (phase, None);
    }

    fn deaf(&mut self) -> Vec<Do> {
        self.idle = None;
        if std::mem::take(&mut self.open) { vec![Do::Deaf] } else { vec![] }
    }

    /// These words take the place of the guess before them, and stay if they are final.
    pub fn words(&mut self, text: &str, last: bool, now: Instant) -> Vec<Do> {
        if text.trim().is_empty() || self.phase == Phase::Paused {
            return vec![];
        }
        let to = if self.phase != Phase::Listening || !self.heard && self.asked { self.speaks_on(now) } else { vec![] };
        (self.heard, self.quiet, self.since) = (true, Duration::ZERO, Some(now));
        self.sure = last.then_some(now);
        // Final words are no new ones.
        if !last || self.new.is_none() {
            self.new = Some(now);
        }
        to
    }

    /// The person says more although it was not their turn any more. If nothing of the answer was heard, it still is.
    fn speaks_on(&mut self, now: Instant) -> Vec<Do> {
        let (past, asked, goes_on) = (self.past, self.asked, self.goes_on);
        let mut to = vec![];
        if self.says().is_some() {
            let (sayings, others) = std::mem::take(&mut self.sayings).into_iter().partition(|s| s.n.is_some());
            let kept = Kept { rest: String::new(), sayings, past, asked, goes_on };
            self.past = kept.sayings.iter().filter_map(|s| s.n).fold(self.past, i64::max);
            (self.kept, self.sayings, self.cut) = (Some(kept), others, self.busy);
            to = vec![Do::Cut, Do::Hush];
        } else {
            to.extend(self.hush());
        }
        if std::mem::take(&mut self.asked) {
            self.goes_on = true;
            if self.phase != Phase::Speaking {
                self.drop_answers();
            }
            self.cut = self.busy;
            if self.busy {
                to.push(Do::Stop);
            }
        }
        to.extend(self.listen(now));
        to
    }

    /// Whatever is said now is over.
    fn hush(&mut self) -> Vec<Do> {
        if self.phase != Phase::Speaking {
            return vec![];
        }
        if self.asks() {
            self.sayings.pop_front();
            self.asked = false;
            return vec![Do::Hush];
        }
        let answer = self.says().is_some();
        self.drop_answers();
        self.cut = self.busy;
        if answer { vec![Do::Cut, Do::Hush] } else { vec![Do::Hush] }
    }

    /// What nobody heard of the answer that was just cut off.
    pub fn unheard(&mut self, rest: &str) {
        if let Some(k) = &mut self.kept {
            k.rest = rest.to_string();
        }
    }

    /// Somebody talks over Swarm, so it is their turn, whenever their words come.
    pub fn interrupted(&mut self, now: Instant) -> Vec<Do> {
        self.talks_over();
        if self.phase == Phase::Speaking { self.speaks_on(now) } else { vec![] }
    }

    /// Whether the person can have the rest of an answer that they talked over: they have said nothing since then.
    pub fn has_rest(&self) -> bool {
        !self.heard && self.kept.as_ref().is_some_and(|k| !k.sayings.is_empty())
    }

    /// They want it, so it goes on where it was.
    fn takes_up(&mut self, now: Instant) -> Vec<Do> {
        let Some(mut k) = self.kept.take() else { return vec![] };
        if let Some(s) = k.sayings.front_mut() {
            s.ready.insert_str(0, &k.rest);
        }
        k.sayings.append(&mut self.sayings);
        (self.sayings, self.past, self.asked, self.goes_on, self.cut) = (k.sayings, k.past, k.asked, k.goes_on, false);
        (self.sure, self.new, self.finished, self.over) = (None, None, None, None);
        self.settle(now)
    }

    /// It became quiet for nothing too often: from now on the microphone is off while Swarm speaks, but for a question. Then nobody hears
    /// the words, and it is only noticed that somebody spoke.
    pub fn speaks_alone(&mut self) {
        self.alone = true;
    }

    pub fn is_alone(&self) -> bool {
        self.alone
    }

    /// The person talks over what they hear, so what they say is no rest of what they said before.
    pub fn talks_over(&mut self) {
        self.asked &= self.phase != Phase::Speaking || self.says().is_none();
    }

    /// The first sound of what is said comes now.
    pub fn sounds(&mut self, now: Instant) {
        if self.phase == Phase::Speaking {
            self.idle = Some(now);
        }
    }

    /// The person changes what was heard, or has emptied it.
    pub fn held(&mut self, held: bool, empty: bool) {
        let was = std::mem::replace(&mut self.held, held && !empty);
        if empty {
            if was {
                self.kept = None; // they emptied it themselves
            }
            (self.heard, self.sure, self.new) = (false, None, None);
        }
    }

    /// Time has passed.
    pub fn tick(&mut self, now: Instant) -> Vec<Do> {
        match self.phase {
            Phase::Listening => {}
            Phase::Thinking if self.open && now - *self.idle.get_or_insert(now) >= self.forgotten => return self.deaf(),
            Phase::Speaking if self.idle.is_some_and(|i| now - i >= LATE) => {
                self.asked &= self.says().is_none();
                // Who answers a question while it is read has to be told that nobody heard it.
                return if self.alone && !self.asks() { self.deaf() } else { vec![] };
            }
            _ => return vec![],
        }
        if self.due().is_some_and(|d| d <= now) {
            let mut to = self.sent(now);
            // The message goes first.
            let ready = to.pop_if(|d| *d == Do::Ready);
            to.push(Do::Send);
            to.extend(ready);
            return to;
        }
        if self.over.is_none() && self.sure.is_none() && !self.held && self.ends().is_some_and(|e| e <= now + ASKS) {
            self.over = Some(now);
            return vec![Do::Over];
        }
        if self.quiet + self.since.map_or(Duration::ZERO, |s| now - s) >= self.forgotten {
            self.leave(Phase::Paused, now);
            let mut to = self.deaf();
            // Whoever goes on has all the time again.
            self.quiet = Duration::ZERO;
            to.push(Do::Forgotten);
            return to;
        }
        self.settle(now)
    }

    /// A message is on its way: the one that was heard, or one that was typed.
    pub fn sent(&mut self, now: Instant) -> Vec<Do> {
        self.kept = None;
        let mut to = self.hush();
        self.leave(Phase::Thinking, now);
        // Of what was cut off more can come until it is known where the message is.
        self.unsure |= self.cut;
        (self.heard, self.sure, self.held, self.busy, self.cut, self.quiet) = (false, None, false, true, false, Duration::ZERO);
        (self.new, self.finished, self.over) = (None, None, None);
        (self.asked, self.went_on, self.goes_on) = (true, self.goes_on, false);
        if !std::mem::replace(&mut self.open, true) {
            to.push(Do::Listen);
        }
        to.extend(self.get_ready());
        to
    }

    /// An answer is awaited.
    fn get_ready(&mut self) -> Option<Do> {
        let now = self.phase == Phase::Thinking && self.busy && !self.ready;
        self.ready |= now;
        now.then_some(Do::Ready)
    }

    /// Something went wrong, or the person does something else. What was heard and not sent is kept.
    pub fn pause(&mut self, now: Instant) -> Vec<Do> {
        self.asked &= self.phase != Phase::Speaking;
        self.kept = None;
        let cut = self.cut;
        let mut to = self.hush();
        self.cut = cut;
        to.extend(self.not_ready());
        self.leave(Phase::Paused, now);
        to.extend(self.deaf());
        self.sure = None;
        to
    }

    /// The person wants to speak: it cuts off what is said, and goes on after a pause.
    pub fn press(&mut self, now: Instant) -> Vec<Do> {
        match self.phase {
            Phase::Listening if self.has_rest() => self.takes_up(now),
            Phase::Listening => vec![],
            Phase::Speaking => {
                let mut to = self.hush();
                self.asked = false;
                to.extend(self.listen(now));
                to
            }
            Phase::Thinking => self.listen(now),
            Phase::Paused => {
                // Whoever goes on with half a sentence has time to say the rest.
                self.new = self.new.filter(|_| self.heard).map(|_| now);
                let mut to = self.listen(now);
                to.extend(if self.has_rest() { self.takes_up(now) } else { self.settle(now) });
                // What came meanwhile is said first.
                if self.phase == Phase::Speaking && self.alone && !self.asks() {
                    to.retain(|d| *d != Do::Listen);
                    self.open = false;
                }
                to
            }
        }
    }

    /// The microphone was closed because nobody said anything for a while. That is no end.
    pub fn silence(&mut self) -> Vec<Do> {
        match self.phase {
            Phase::Listening => vec![Do::Listen],
            Phase::Thinking if self.open => vec![Do::Listen],
            // Whoever hears a long answer can still talk over it.
            Phase::Speaking if self.open && (!self.alone || self.asks()) => vec![Do::Listen],
            _ => self.deaf(),
        }
    }

    /// The microphone broke while it was not the person's turn. It is tried again when it is.
    pub fn is_deaf(&mut self) {
        self.deaf();
    }

    /// Whether somebody works on an answer now. When nobody does, all of it was given to `answer`.
    pub fn busy(&mut self, busy: bool, now: Instant) -> Vec<Do> {
        self.busy = busy;
        let mut to = vec![];
        if !busy {
            self.cut = false;
            for s in self.kept.iter_mut().flat_map(|k| &mut k.sayings).filter(|s| !s.whole) {
                (s.ready, s.whole) = (std::mem::take(&mut s.ready) + &s.growing.more("", true), true);
            }
            // One that has no end by now gets none.
            for i in 0..self.sayings.len() {
                to.extend(self.grow(i, "", true));
            }
        }
        to.extend(self.settle(now));
        to
    }

    /// An answer as far as it is written. The same number again is the same answer.
    pub fn answer(&mut self, n: i64, text: &str, whole: bool, now: Instant) -> Vec<Do> {
        if let Some(k) = &mut self.kept {
            k.grow(n, text, whole);
        }
        if self.cut {
            self.past = self.past.max(n);
        }
        if n <= self.past {
            return vec![];
        }
        let i = self.sayings.iter().position(|s| s.n == Some(n)).unwrap_or_else(|| {
            // One that is said now stays the first.
            let from = usize::from(self.phase == Phase::Speaking);
            let i = (from..self.sayings.len()).find(|i| self.sayings[*i].n.is_some_and(|m| m > n)).unwrap_or(self.sayings.len());
            self.sayings.insert(i, Saying { n: Some(n), growing: Growing::default(), ready: String::new(), whole: false, asks: false });
            i
        });
        let mut to = self.grow(i, text, whole);
        to.extend(self.settle(now));
        to
    }

    /// Something else to be said, in between.
    pub fn say(&mut self, text: &str, now: Instant) -> Vec<Do> {
        self.sayings.push_back(Saying { n: None, growing: Growing::default(), ready: text.to_string(), whole: true, asks: false });
        self.settle(now)
    }

    /// Something about a question to the person, before all else. See `can_ask`.
    pub fn ask(&mut self, text: &str, now: Instant) -> Vec<Do> {
        self.sayings.push_front(Saying { n: None, growing: Growing::default(), ready: text.to_string(), whole: true, asks: true });
        self.settle(now)
    }

    /// That is said now.
    pub fn asks(&self) -> bool {
        self.phase == Phase::Speaking && self.sayings.front().is_some_and(|s| s.asks)
    }

    /// Nothing else is to be said, and what is said now would be heard at once.
    pub fn can_ask(&self) -> bool {
        matches!(self.phase, Phase::Listening | Phase::Thinking) && !self.heard && !self.held && !self.unsure && self.kept.is_none() && self.sayings.is_empty()
    }

    /// For how long somebody has been thinking.
    pub fn thinks(&self, now: Instant) -> Duration {
        self.idle.filter(|_| self.phase == Phase::Thinking).map_or(Duration::ZERO, |i| now - i)
    }

    /// What was just sent was no message but about a question, and this is said to it. What went on before goes on.
    pub fn takes(&mut self, line: Option<&str>, now: Instant) -> Vec<Do> {
        self.cut = std::mem::take(&mut self.unsure);
        (self.asked, self.went_on, self.goes_on) = (false, false, false);
        match line {
            Some(line) => self.ask(line, now),
            None => self.settle(now),
        }
    }

    fn grow(&mut self, i: usize, text: &str, whole: bool) -> Vec<Do> {
        let s = &mut self.sayings[i];
        if s.whole {
            return vec![];
        }
        s.ready += &s.growing.more(text, whole);
        s.whole = whole;
        if i > 0 || self.phase != Phase::Speaking {
            return vec![];
        }
        let mut to = vec![];
        if !s.ready.is_empty() {
            to.push(Do::Words(std::mem::take(&mut s.ready)));
        }
        if whole {
            to.push(Do::Whole);
        }
        to
    }

    /// All of it was heard.
    pub fn spoke(&mut self, now: Instant) -> Vec<Do> {
        if self.phase != Phase::Speaking {
            return vec![];
        }
        self.asked &= !self.asks();
        if let Some(n) = self.sayings.pop_front().and_then(|s| s.n) {
            (self.past, self.asked) = (self.past.max(n), false);
        }
        self.leave(Phase::Thinking, now);
        let mut to = self.settle(now);
        // More of the answer can take long, and the person can speak meanwhile.
        if self.phase == Phase::Thinking {
            self.open = true;
            to.push(Do::Listen);
        }
        to
    }

    /// Of the answers. The rest waits until it can be said.
    fn drop_answers(&mut self) {
        if self.phase == Phase::Speaking && self.sayings.front().is_some_and(|s| s.n.is_none()) {
            self.sayings.pop_front();
        }
        self.past = self.sayings.iter().filter_map(|s| s.n).fold(self.past, i64::max);
        self.sayings.retain(|s| s.n.is_none());
    }

    /// Goes on with what can be done now.
    fn settle(&mut self, now: Instant) -> Vec<Do> {
        if matches!(self.phase, Phase::Speaking | Phase::Paused) || self.unsure {
            return vec![];
        }
        // Without a word in it nobody hears it.
        while let Some(s) = self.sayings.front().filter(|s| s.whole && s.ready.is_empty()) {
            self.past = self.past.max(s.n.unwrap_or(0));
            self.sayings.pop_front();
        }
        // Nobody is interrupted, also not who has said nothing yet that could be understood.
        if !self.heard && self.kept.is_none() && let Some(s) = self.sayings.front_mut().filter(|s| !s.ready.is_empty()) {
            let words = [Do::Speak, Do::Words(std::mem::take(&mut s.ready))].into_iter().chain(s.whole.then_some(Do::Whole));
            let words: Vec<Do> = words.collect();
            self.leave(Phase::Speaking, now);
            self.ready = false;
            return words;
        }
        // Then all of the answer was heard, or there was nothing to be heard in it.
        self.asked &= self.busy || !self.sayings.is_empty();
        if self.phase == Phase::Thinking && !self.busy && self.sayings.is_empty() { self.listen(now) } else { self.get_ready().into_iter().collect() }
    }
}
