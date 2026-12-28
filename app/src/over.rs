//! Talking over Swarm: whether the person wants to say something, or only shows that they listen. It is told
//! when a voice was noticed, for which Swarm became quiet, and which words were heard. It knows no sound
//! and no window. Swarm must never stop for its own voice, so its own words do not count, and where the sound does not say whose
//! they are, none do.

use std::time::{Duration, Instant};

use crate::ears::Whose;
use crate::own::{persons, sounds_like};

/// One of these is enough.
const STOPS: &str = "stop wait no hey swarm hold cancel enough shh nope stopp warte nein halt moment sekunde genug arrête attends non para espera ferma aspetta";
/// These are no words: they only show that somebody listens, alone and together.
const LISTENS: &str = "uh huh uh-huh uhhuh mhm mm mmm hm hmm mmhmm mm-hmm mm-hm hm-hm um aha ah oh";

/// It goes on so long after a voice that only shows that somebody listens.
const HEARD: Duration = Duration::from_millis(400);
/// Without a word it waits as long as words usually take, and this much longer. That is no shorter and no longer than this.
const SPARE: Duration = Duration::from_millis(500);
const USUAL: (Duration, Duration) = (Duration::from_millis(1500), Duration::from_millis(3500));
/// Until words came for the first time. What takes longer than the last of these does not belong to that voice.
const UNKNOWN: Duration = Duration::from_millis(2500);
const OTHER: Duration = Duration::from_secs(5);
/// A sound that never ends is no voice.
const MOST: Duration = Duration::from_millis(1500);
/// Who spoke this long before Swarm did can still have words on their way.
const EARLY: Duration = Duration::from_secs(1);
/// An answer has just begun as long as it has no more words than this.
const BEGUN: usize = 5;
/// So often it may become quiet for nothing in one talk.
const TIMES: usize = 3;
/// Words that it does not take, and for which it did not become quiet, count as one of these at most so often.
const APART: Duration = Duration::from_secs(4);
/// Words that were said before Swarm began to speak are known this much later at most, and its own last words so much later than usual.
const LATE: Duration = Duration::from_secs(2);

/// So many bytes of what Swarm says before the one that is heard, and after it, can be in the words: some seconds.
const EARLIER: usize = 90;
const LATER: usize = 30;

/// What was heard so far, and which of that is the person's. More of it can come.
struct Piece {
    /// What was heard before it, in final words, and of the person in that.
    own: String,
    /// What is still in the guess and does not count.
    past: String,
    /// What Swarm said, or nothing if that cannot be in it.
    said: String,
    /// All that was heard since the voice, in final words, and what was in the guess before it. That is theirs if the voice lasts.
    all: String,
    before: String,
}

#[derive(Default)]
pub struct Over {
    /// Since when Swarm is quiet for it.
    since: Option<Instant>,
    /// The words that are final since then, and the last guess.
    sure: String,
    raw: String,
    /// The person's words stopped it.
    stopped: bool,
    /// So many words of the last guess were given to the person already.
    given: usize,
    /// What was heard and does not count is still in the next guess.
    past: String,
    /// The person speaks now, and the first of the words that are not final yet were heard before that.
    rest: Option<Piece>,
    /// Until then words can be Swarm's although it is quiet, with what it said last.
    tail: Option<Tail>,
    /// The words that are not final yet began before that.
    late: bool,
    /// The person spoke right before Swarm did.
    early: Option<Instant>,
    times: usize,
    /// Nothing of Swarm is in the microphone, so whatever is heard is no mistake.
    apart: bool,
    /// The person's voice was surely in it, so it was not quiet for its own.
    theirs: bool,
    /// How long after a voice its words came, the longest lately.
    takes: Option<Duration>,
    /// Words were not taken, because nobody knows whose they are: when that was counted last, and that of these it was.
    refused: Option<Instant>,
    counted: bool,
    /// The same since Swarm began to speak, if the echo was known.
    unheard: bool,
    /// What it takes for a voice does not count yet.
    learns: bool,
    /// Swarm asked something, and the person spoke after its last sound: they may say again what it said last.
    answers: bool,
}

struct Tail {
    until: Instant,
    said: String,
    /// What was heard before the person said anything.
    known: String,
    /// And what was in the guess before their voice.
    before: String,
    /// It had said only these when the person's words stopped it, and each can still be heard once. Of the guess so many words are
    /// known already, and these of them were Swarm's.
    begun: Vec<String>,
    seen: usize,
    own: Vec<(usize, String)>,
    /// No voice was noticed until then, so Swarm's words can only come before theirs.
    first: bool,
}

fn small(text: &str) -> Vec<String> {
    let text = text.to_lowercase().replace('’', "'");
    text.split(|c: char| !c.is_alphanumeric() && c != '\'' && c != '-').map(|w| w.trim_matches('-').to_string()).filter(|w| !w.is_empty()).collect()
}

fn has(list: &str, word: &str) -> bool {
    list.split_whitespace().any(|w| w == word)
}

/// What comes after the words that are known already. Those can be heard a bit differently now. From
/// U+2E80 on are the languages without spaces.
pub fn after(text: &str, known: &str) -> String {
    if let Some(rest) = text.trim_start().strip_prefix(known.trim()).filter(|r| !r.starts_with(char::is_alphanumeric) || r.starts_with(|c| c >= '\u{2e80}')) {
        return rest.to_string();
    }
    let mut rest = text;
    for _ in known.split_whitespace() {
        rest = rest.trim_start();
        rest = &rest[rest.find(char::is_whitespace).unwrap_or(rest.len())..];
    }
    rest.to_string()
}

pub fn join(a: &str, b: &str) -> String {
    let apart = a.is_empty() || b.is_empty() || a.ends_with(char::is_whitespace) || b.starts_with(char::is_whitespace);
    format!("{a}{}{b}", if apart { "" } else { " " })
}

/// What Swarm says about now, when this place in its text is heard: a microphone and who makes words of it are late.
/// If it is `quiet`, nothing after that place was heard.
pub fn about(said: &str, heard: usize, quiet: bool) -> String {
    let near = |at: usize| (0..=at.min(said.len())).rev().find(|i| said.is_char_boundary(*i)).unwrap_or(0);
    let (from, to) = (near(heard.saturating_sub(EARLIER)), near(heard + if quiet { 0 } else { LATER }));
    let from = said[..from].rfind(char::is_whitespace).unwrap_or(0);
    let to = said[to..].find(char::is_whitespace).map_or(said.len(), |n| to + n);
    said[from..to].to_string()
}

/// The word after this place: if Swarm is stopped there, what the loudspeaker holds goes on into it.
pub fn next(said: &str, end: usize) -> &str {
    said[end..].split_whitespace().next().unwrap_or("")
}

/// Whether these words want Swarm to stop: one that says so, or two of any kind.
fn wants(own: &str) -> bool {
    let all = small(own);
    // Signs of languages without spaces are part of a word each.
    let wide = own.chars().filter(|c| *c >= '\u{2e80}').count();
    all.iter().any(|w| has(STOPS, w)) || all.iter().filter(|w| !has(LISTENS, w)).count() >= 2 || wide >= 3
}

/// What of a text the person said, with the signs after its last word. One word that says nothing, among more of Swarm's, was
/// heard wrongly.
fn part(text: &str, said: &str) -> String {
    if said.is_empty() {
        return text.to_string();
    }
    let own = persons(text, said);
    if small(&own).len() == 1 && small(text).len() > 3 && !small(&own).iter().any(|w| has(STOPS, w)) {
        return String::new();
    }
    let bare = text.trim_end_matches(|c: char| !c.is_alphanumeric());
    if !own.is_empty() && bare.ends_with(&own) { own + text[bare.len()..].trim_end() } else { own }
}

/// Swarm's words before the first one of the person's.
fn lead<'a>(text: &'a str, own: &str) -> &'a str {
    text.trim_end().strip_suffix(own.trim_end()).unwrap_or("")
}

/// What follows Swarm's last words: from the first word of the person's on all is theirs, also what Swarm had said too.
fn from_theirs(text: &str, said: &str) -> String {
    let own = part(text, said);
    let Some(first) = own.split_whitespace().next() else { return own };
    let mut from = 0;
    while let Some(i) = text[from..].find(first).map(|i| from + i) {
        if !text[..i].ends_with(char::is_alphanumeric) {
            return text[i..].to_string();
        }
        from = i + first.len();
    }
    own
}

/// A word that says stop and does not sound like one that Swarm said.
fn surely_stops(own: &str, said: &str) -> bool {
    small(own).iter().any(|w| has(STOPS, w) && !small(said).iter().any(|s| sounds_like(w, s)))
}

/// A word that says stop, more often than Swarm has just said it.
fn says_stop(raw: &str, said: &str) -> bool {
    let (raw, said) = (small(raw), small(said));
    raw.iter().any(|w| has(STOPS, w) && raw.iter().filter(|x| *x == w).count() > said.iter().filter(|x| *x == w).count())
}

impl Tail {
    /// An answer that has just begun has few words, and a single one among the person's sounds like theirs. So each is decided as it
    /// comes, and stays Swarm's whatever follows.
    fn without_begun(&mut self, text: String, last: bool, now: Instant) -> String {
        let words: Vec<&str> = text.split_whitespace().collect();
        // Of a guess the last word can be half of another: "the" is not Swarm's if it becomes "then".
        for (i, word) in std::mem::take(&mut self.own) {
            if words.get(i).is_some_and(|w| small(w) == [word.as_str()]) {
                self.own.push((i, word));
            } else {
                self.begun.push(word);
                self.seen = self.seen.min(i);
            }
        }
        if now < self.until {
            for (i, word) in words.iter().enumerate().skip(self.seen) {
                if let Some(n) = self.begun.iter().position(|w| small(word) == [w.as_str()]) {
                    self.own.push((i, self.begun.remove(n)));
                }
            }
        }
        self.seen = self.seen.max(words.len());
        let out = if self.own.is_empty() { text } else { words.iter().enumerate().filter(|(i, _)| self.own.iter().all(|o| o.0 != *i)).map(|(_, w)| *w).collect::<Vec<_>>().join(" ") };
        if last {
            (self.seen, self.own) = (0, vec![]);
        }
        out
    }
}

impl Over {
    /// Swarm begins to speak, and the person spoke last at that time. `open`: more of their words can still come.
    pub fn begins(&mut self, voice: Option<Instant>, open: bool, now: Instant) {
        self.early = (open || voice.is_some_and(|v| now.saturating_duration_since(v) < EARLY)).then_some(now);
        (self.since, self.sure, self.rest, self.late, self.theirs, self.given, self.unheard) = (None, String::new(), None, false, false, 0, false);
    }

    /// Whether Swarm is still learning how it sounds in this room: see `Ears::learns`. For what it is quiet already that stays as it was.
    pub fn learns(&mut self, learns: bool) {
        if self.since.is_none() {
            self.learns = learns;
        }
    }

    /// Words were heard while Swarm speaks and went to nobody.
    pub fn is_unheard(&self) -> bool {
        self.unheard
    }

    /// Somebody else makes the words from now on, so none of those before come again.
    pub fn anew(&mut self) {
        (self.rest, self.raw, self.past, self.late) = (None, String::new(), String::new(), false);
        self.tail.iter_mut().for_each(|t| (t.known, t.before) = (String::new(), String::new()));
    }

    /// Voice mode was left and is there again: what Swarm said last can still be heard.
    pub fn again(self) -> Over {
        Over { tail: self.tail, takes: self.takes, ..Over::default() }
    }

    /// Swarm became quiet, because there is a voice. `apart`: it cannot have been its own.
    pub fn quiet(&mut self, apart: bool, now: Instant) {
        (self.since, self.apart, self.theirs) = (Some(now), apart, false);
    }

    /// New words came so long after the last voice.
    pub fn took(&mut self, time: Duration) {
        if time < OTHER {
            // A slow time can come again, so it is forgotten slowly.
            self.takes = Some(self.takes.map_or(time, |t| time.max(t.mul_f32(0.9))));
        }
    }

    /// How long after a voice words are awaited.
    fn usual(&self) -> Duration {
        self.takes.unwrap_or(UNKNOWN).clamp(USUAL.0, USUAL.1) + SPARE
    }

    pub fn is_quiet(&self) -> bool {
        self.since.is_some()
    }

    /// What Swarm says, and what it said last before that if words of it can still come.
    fn lately(&self, said: &str, now: Instant) -> String {
        match &self.tail {
            Some(t) if now < t.until && !said.is_empty() => join(&t.said, said),
            _ => said.to_string(),
        }
    }

    /// Words were heard while Swarm speaks, or is quiet for them. `said` is what it says about now, and `whose`
    /// what the sound says about them. `clearly`: there was a voice that cannot have been Swarm's, so each word counts.
    /// If they stop Swarm, this is what the person said.
    pub fn words(&mut self, text: &str, last: bool, said: &str, whose: Whose, clearly: bool, now: Instant) -> Option<String> {
        let said = &self.lately(said, now);
        let past = self.past.clone();
        let new = after(text, &past);
        (self.raw, self.past) = if last { (String::new(), String::new()) } else { (text.to_string(), std::mem::take(&mut self.past)) };
        let raw = join(&self.sure, &new);
        let early = self.early.is_some_and(|e| now < e + LATE);
        let mut own = part(&raw, said);
        let mut sure = false;
        let surely = whose == Whose::Persons;
        let clearly = clearly || self.apart && self.since.is_some();
        self.theirs |= clearly;
        // One word that says nothing can be Swarm's, wrongly heard.
        let wanted = wants(&own) || (early || clearly) && small(&own).iter().any(|w| !has(LISTENS, w));
        let stops = wanted && (surely || whose == Whose::Maybe && self.since.is_some() && surely_stops(&own, said));
        let stops = stops || surely && says_stop(&raw, said) && {
            (own, sure) = (raw.clone(), true);
            true
        };
        self.unheard |= wanted && !stops && whose == Whose::Maybe;
        if wanted && !stops && self.since.is_none() && !self.counted && self.refused.is_none_or(|r| now >= r + APART) {
            // It goes on speaking, but it cannot tell whom it hears.
            self.times += usize::from(!self.learns);
            (self.refused, self.counted) = (Some(now), true);
        }
        self.counted &= !last;
        if !stops {
            if last {
                // It can be the first half of what somebody says.
                let nothing = part(&new, said).is_empty();
                self.sure = if self.since.is_none() { String::new() } else if nothing { std::mem::take(&mut self.sure) } else { raw };
            }
            return None;
        }
        // Later guesses have the same words at their beginning, and the person's can be heard better then. More of Swarm's can come too.
        self.rest = (!last).then(|| {
            if sure {
                return Piece { all: raw.clone(), own: raw, past: text.to_string(), said: said.to_string(), before: text.to_string() };
            }
            // Swarm's words before the person's first one stay its own, whatever follows.
            Piece { own: part(&self.sure, said), past: join(&past, lead(&new, &own)), said: said.to_string(), all: self.sure.clone(), before: past.clone() }
        });
        (self.since, self.sure, self.early, self.stopped) = (None, String::new(), None, true);
        self.given = if last { 0 } else { small(&own).len() };
        Some(own)
    }

    /// Time has passed, and the last voice was then. True if Swarm goes on: it was a noise, or somebody who only listens.
    pub fn goes_on(&mut self, voice: Option<Instant>, clearly: bool, now: Instant) -> bool {
        let Some(since) = self.since else { return false };
        self.theirs |= clearly;
        let heard = small(&join(&self.sure, &after(&self.raw, &self.past)));
        let wait = if !heard.is_empty() && heard.iter().all(|w| has(LISTENS, w)) { HEARD } else { self.usual() };
        if now < voice.map_or(since, |v| v.max(since)) + wait && now < since + wait + MOST {
            return false;
        }
        self.times += usize::from(!self.theirs && !self.apart && !self.learns);
        self.refused = Some(now);
        (self.since, self.sure, self.past) = (None, String::new(), self.raw.clone());
        true
    }

    /// It became quiet too often for what can have been its own voice: then it does not listen any more while it speaks.
    pub fn is_too_much(&self) -> bool {
        self.times >= TIMES
    }

    /// Swarm said all, or was stopped. What it said last can still be heard, if its voice is in the sound: not if it is `apart`.
    /// It is heard so much later than it is played. The beginning of the `next` word can be heard too.
    pub fn ends(&mut self, said: &str, next: &str, apart: bool, later: Duration, now: Instant) {
        let given = std::mem::take(&mut self.given);
        let stopped = std::mem::take(&mut self.stopped) || given > 0;
        let begun = Some(small(&join(said, next))).filter(|b| stopped && b.len() <= BEGUN).unwrap_or_default();
        let said = self.lately(said, now);
        let mut before = self.past.clone();
        let first = self.since.is_none() && !stopped;
        if self.since.take().is_none() {
            // It was Swarm, or nothing that counts.
            self.past = std::mem::take(&mut self.raw);
            before = self.past.clone();
            if given > 0 && self.rest.is_none() {
                // Its first sound came with their words, which stopped it, so what is still in the guess stays theirs.
                self.rest = Some(Piece { own: String::new(), past: before.clone(), said: String::new(), all: String::new(), before: before.clone() });
            }
        } else if !apart {
            let new = after(&self.raw, &self.past);
            self.past = join(&self.past, lead(&new, &part(&new, &said)));
        }
        self.sure.clear();
        self.early = None;
        self.tail = (!apart).then(|| Tail { until: now + later + self.usual() + SPARE, said, known: String::new(), before, begun, seen: given, own: vec![], first });
        self.late = false;
    }

    /// Whether what is heard now is the answer to a question, with words that were in it. See `Ears::is_after`.
    pub fn answers(&mut self, answers: bool) {
        self.answers = answers;
    }

    /// The person's part of what is heard now that it is their turn. `spoke`: there was a voice of theirs since Swarm began to
    /// speak. Without one nothing is theirs, however late it comes. `all`: it lasted, so all that was heard since then is.
    pub fn rest(&mut self, text: &str, last: bool, spoke: bool, all: bool, now: Instant) -> String {
        let new = after(text, &self.past);
        // What began in time stays late until it is final.
        self.late |= self.tail.as_ref().is_some_and(|t| now < t.until);
        let out = if let (Some(r), true) = (&self.rest, all) {
            join(&r.all, &after(text, &r.before))
        } else if let (Some(t), true) = (&self.tail, all) {
            after(text, &t.before)
        } else if let Some(r) = &self.rest {
            join(&r.own, &part(&after(text, &r.past), &r.said))
        } else if let Some(t) = &mut self.tail {
            if !spoke {
                t.known = new.clone();
            }
            let theirs = after(&new, &t.known);
            let own = if self.answers { theirs.clone() } else if self.late && t.first { from_theirs(&theirs, &t.said) } else if self.late { part(&theirs, &t.said) } else { theirs.clone() };
            if last {
                t.known.clear();
            } else {
                // Swarm's words before the person's first one stay its own, whatever follows. Of a guess the last word can be half of another:
                // "tha" is no "that" if it becomes "thank".
                let swarms = lead(&theirs, &own);
                let sure = if own.is_empty() { swarms.trim_end().rsplit_once(char::is_whitespace).map_or("", |(before, _)| before) } else { swarms };
                t.known = join(&t.known, sure);
            }
            own
        } else {
            new
        };
        let given = small(&out).len();
        let out = match &mut self.tail {
            Some(t) if !all => t.without_begun(out, last, now),
            _ => out,
        };
        if last {
            self.late = false;
            self.tail.iter_mut().for_each(|t| t.before.clear());
            (self.rest, self.past, self.raw, self.given) = (None, String::new(), String::new(), 0);
        } else {
            // Without what is the person's, or that would count as Swarm's when it ends.
            (self.raw, self.given) = (lead(text, &out).to_string(), given);
        }
        out
    }
}
