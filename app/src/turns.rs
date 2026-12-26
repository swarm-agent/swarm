//! Taking turns in a conversation that is spoken: who listens, who thinks and who speaks, and when it
//! goes on. It knows no window, no thread and no sound. Whoever uses it says what happened, and does
//! what comes back, in that order. Only one of the two speaks at a time.

use std::collections::VecDeque;
use std::time::{Duration, Instant};

use crate::growing::Growing;

/// So long after the last final words without new ones, the person has finished, however loud it is.
pub const PAUSE: Duration = Duration::from_millis(1000);
/// Or sooner: once the words are final and it was quiet for this long.
pub const QUIET: Duration = Duration::from_millis(1200);
/// So long the microphone is open without a word from the person before it pauses.
pub const FORGOTTEN: Duration = Duration::from_secs(5 * 60);
/// After something was read aloud the person has at least this long for an answer.
const ANSWER: Duration = Duration::from_secs(10);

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
    /// The microphone on, and off at once. What was heard stays.
    Listen,
    Deaf,
    /// The words that were heard are a message.
    Send,
    /// Something will be said soon. If nothing is after all, `Hush` comes.
    Ready,
    /// Begin to speak; the words follow, and then their end.
    Speak,
    Words(String),
    Whole,
    /// Stop speaking at once.
    Hush,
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
}

pub struct Turns {
    pub phase: Phase,
    /// Words were heard that are not sent.
    heard: bool,
    /// When the last of them became final, if nothing came after it.
    sure: Option<Instant>,
    /// Since when it is quiet, if it is.
    still: Option<Instant>,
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
    /// `Ready` was said, and nothing came of it yet.
    ready: bool,
}

impl Turns {
    /// Begins to listen. Answers up to `past` are old.
    pub fn new(past: i64, forgotten: Duration, now: Instant) -> (Turns, Vec<Do>) {
        let mut t = Turns { phase: Phase::Paused, heard: false, sure: None, still: None, held: false, quiet: Duration::ZERO, since: None, forgotten, busy: false, sayings: VecDeque::new(), past, cut: false, ready: false };
        let to = t.listen(now);
        (t, to)
    }

    /// Words were heard that are not sent.
    pub fn heard(&self) -> bool {
        self.heard
    }

    /// They did not arrive, so they are there again.
    pub fn unsent(&mut self) {
        (self.heard, self.busy) = (true, false);
    }

    /// The number of the answer that is said now.
    pub fn says(&self) -> Option<i64> {
        self.sayings.front().filter(|_| self.phase == Phase::Speaking)?.n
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
        let sure = self.sure.filter(|_| !self.held && self.phase == Phase::Listening)?;
        let late = sure + PAUSE;
        Some(self.still.map_or(late, |s| late.min(sure.max(s + QUIET))))
    }

    /// Since when the microphone hears nobody, or None while there is a sound.
    pub fn quiet(&mut self, since: Option<Instant>) {
        self.still = since;
    }

    fn listen(&mut self, now: Instant) -> Vec<Do> {
        (self.phase, self.since, self.still) = (Phase::Listening, Some(now), None);
        self.quiet = self.quiet.min(self.forgotten.saturating_sub(ANSWER));
        let mut to = self.not_ready();
        to.push(Do::Listen);
        to
    }

    /// Nothing will be said now.
    fn not_ready(&mut self) -> Vec<Do> {
        if std::mem::take(&mut self.ready) { vec![Do::Hush] } else { vec![] }
    }

    fn deaf(&mut self, phase: Phase, now: Instant) -> Vec<Do> {
        self.quiet += self.since.take().map_or(Duration::ZERO, |s| now - s);
        let was = std::mem::replace(&mut self.phase, phase);
        if was == Phase::Listening { vec![Do::Deaf] } else { vec![] }
    }

    /// These words take the place of the guess before them, and stay if they are final.
    pub fn words(&mut self, text: &str, last: bool, now: Instant) {
        if text.trim().is_empty() {
            return;
        }
        (self.heard, self.quiet, self.since) = (true, Duration::ZERO, self.since.map(|_| now));
        self.sure = last.then_some(now);
    }

    /// The person changes what was heard, or has emptied it.
    pub fn held(&mut self, held: bool, empty: bool) {
        self.held = held && !empty;
        if empty {
            (self.heard, self.sure) = (false, None);
        }
    }

    /// Time has passed.
    pub fn tick(&mut self, now: Instant) -> Vec<Do> {
        if self.phase != Phase::Listening {
            return vec![];
        }
        if self.due().is_some_and(|d| d <= now) {
            let mut to = self.sent(now);
            // The message goes first.
            let ready = to.pop_if(|d| *d == Do::Ready);
            to.push(Do::Send);
            to.extend(ready);
            return to;
        }
        if self.quiet + self.since.map_or(Duration::ZERO, |s| now - s) >= self.forgotten {
            let mut to = self.deaf(Phase::Paused, now);
            // Whoever goes on has all the time again.
            self.quiet = Duration::ZERO;
            to.push(Do::Forgotten);
            return to;
        }
        self.settle(now)
    }

    /// A message is on its way: the one that was heard, or one that was typed.
    pub fn sent(&mut self, now: Instant) -> Vec<Do> {
        let mut to = vec![];
        if self.phase == Phase::Speaking {
            self.drop_answers();
            to.push(Do::Hush);
        }
        to.extend(self.deaf(Phase::Thinking, now));
        (self.heard, self.sure, self.held, self.busy, self.cut, self.quiet) = (false, None, false, true, false, Duration::ZERO);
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
        let mut to = vec![];
        if self.phase == Phase::Speaking {
            self.drop_answers();
            to.push(Do::Hush);
        }
        to.extend(self.not_ready());
        to.extend(self.deaf(Phase::Paused, now));
        self.sure = None;
        to
    }

    /// The person wants to speak: it cuts off what is said, and goes on after a pause.
    pub fn press(&mut self, now: Instant) -> Vec<Do> {
        match self.phase {
            Phase::Listening => vec![],
            Phase::Speaking => {
                self.drop_answers();
                self.cut = self.busy;
                let mut to = vec![Do::Hush];
                to.extend(self.listen(now));
                to
            }
            Phase::Thinking => self.listen(now),
            Phase::Paused => {
                let mut to = self.listen(now);
                to.extend(self.settle(now));
                // What came meanwhile is said first.
                if self.phase == Phase::Speaking {
                    to.retain(|d| !matches!(d, Do::Listen | Do::Deaf));
                }
                to
            }
        }
    }

    /// The microphone was closed because nobody said anything for a while. That is no end.
    pub fn silence(&mut self) -> Vec<Do> {
        if self.phase == Phase::Listening { vec![Do::Listen] } else { vec![] }
    }

    /// Whether somebody works on an answer now. When nobody does, all of it was given to `answer`.
    pub fn busy(&mut self, busy: bool, now: Instant) -> Vec<Do> {
        self.busy = busy;
        let mut to = vec![];
        if !busy {
            self.cut = false;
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
            self.sayings.insert(i, Saying { n: Some(n), growing: Growing::default(), ready: String::new(), whole: false });
            i
        });
        let mut to = self.grow(i, text, whole);
        to.extend(self.settle(now));
        to
    }

    /// Something else to be said, in between.
    pub fn say(&mut self, text: &str, now: Instant) -> Vec<Do> {
        self.sayings.push_back(Saying { n: None, growing: Growing::default(), ready: text.to_string(), whole: true });
        self.settle(now)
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
        if let Some(n) = self.sayings.pop_front().and_then(|s| s.n) {
            self.past = self.past.max(n);
        }
        self.phase = Phase::Thinking;
        self.settle(now)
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
        if matches!(self.phase, Phase::Speaking | Phase::Paused) {
            return vec![];
        }
        // Without a word in it nobody hears it.
        while let Some(s) = self.sayings.front().filter(|s| s.whole && s.ready.is_empty()) {
            self.past = self.past.max(s.n.unwrap_or(0));
            self.sayings.pop_front();
        }
        // Nobody is interrupted.
        if !self.heard && let Some(s) = self.sayings.front_mut().filter(|s| !s.ready.is_empty()) {
            let words = [Do::Speak, Do::Words(std::mem::take(&mut s.ready))].into_iter().chain(s.whole.then_some(Do::Whole));
            let words: Vec<Do> = words.collect();
            let mut to = self.deaf(Phase::Speaking, now);
            self.ready = false;
            to.extend(words);
            return to;
        }
        if self.phase == Phase::Thinking && !self.busy && self.sayings.is_empty() { self.listen(now) } else { self.get_ready().into_iter().collect() }
    }
}
