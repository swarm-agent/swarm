//! Talking over Swarm: whether the person wants to say something, or only shows that they listen. It is told
//! when a voice was noticed, for which Swarm became quiet, and which words were heard. It knows no sound
//! and no window. Swarm must never stop for its own voice, so its own words do not count, and where the sound does not say whose
//! they are, none do.

use std::time::{Duration, Instant};

use crate::ears::Whose;
use crate::own::{persons, sounds_like};

/// One of these is enough.
const STOPS: &str = "stop wait no hey swarm hold cancel enough shh nope stopp warte nein halt moment sekunde genug arrête attends non para espera ferma aspetta";
/// These only say that somebody listens, alone and together.
const LISTENS: &str = "uh huh uh-huh uhhuh mhm mm hm hmm mmhmm mm-hmm hm-hm aha ah oh okay ok right yeah yep yes sure nice great good cool wow i see alright all got it fine \
    exactly true interesting ja genau gut okay klar alles aha achso ach so stimmt richtig schön super";

/// Without a word it goes on so long after the voice, and sooner after one that only shows that somebody listens.
const NOTHING: Duration = Duration::from_millis(1000);
const HEARD: Duration = Duration::from_millis(400);
/// After one word another one can come.
const MORE: Duration = Duration::from_millis(1300);
/// But never longer than this without a word, however much somebody coughs.
const MOST: Duration = Duration::from_millis(3000);
/// So often it may become quiet for nothing in one talk.
const TIMES: usize = 3;
/// Words that it does not take, and for which it did not become quiet, count as one of these at most so often.
const APART: Duration = Duration::from_secs(4);
/// Words that were said before Swarm began to speak are known this much later at most.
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
}

#[derive(Default)]
pub struct Over {
    /// Since when Swarm is quiet for it.
    since: Option<Instant>,
    /// The words that are final since then, and the last guess.
    sure: String,
    raw: String,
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
    /// When words of the person were heard last. They can be known a moment before one is told that it is quiet for them.
    theirs: Option<Instant>,
    /// Words were not taken, because nobody knows whose they are: when that was counted last, and that of these it was.
    refused: Option<Instant>,
    counted: bool,
}

struct Tail {
    until: Instant,
    said: String,
    /// The person stopped Swarm, so it is their turn.
    theirs: bool,
    /// What was heard when nobody could know whose it is.
    known: String,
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
pub fn about(said: &str, heard: usize) -> String {
    let near = |at: usize| (0..=at.min(said.len())).rev().find(|i| said.is_char_boundary(*i)).unwrap_or(0);
    let (from, to) = (near(heard.saturating_sub(EARLIER)), near(heard + LATER));
    let from = said[..from].rfind(char::is_whitespace).unwrap_or(0);
    let to = said[to..].find(char::is_whitespace).map_or(said.len(), |n| to + n);
    said[from..to].to_string()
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

/// A word that says stop and does not sound like one that Swarm said.
fn surely_stops(own: &str, said: &str) -> bool {
    small(own).iter().any(|w| has(STOPS, w) && !small(said).iter().any(|s| sounds_like(w, s)))
}

/// A word that says stop, more often than Swarm has just said it.
fn says_stop(raw: &str, said: &str) -> bool {
    let (raw, said) = (small(raw), small(said));
    raw.iter().any(|w| has(STOPS, w) && raw.iter().filter(|x| *x == w).count() > said.iter().filter(|x| *x == w).count())
}

impl Over {
    /// Swarm begins to speak, and the person spoke last at that time. `open`: more of their words can still come.
    pub fn begins(&mut self, voice: Option<Instant>, open: bool, now: Instant) {
        self.early = (open || voice.is_some_and(|v| now.saturating_duration_since(v) < NOTHING)).then_some(now);
        (self.since, self.sure, self.rest, self.tail, self.late) = (None, String::new(), None, None, false);
    }

    /// Somebody else makes the words from now on, so none of those before come again.
    pub fn anew(&mut self) {
        (self.rest, self.raw, self.past, self.late) = (None, String::new(), String::new(), false);
    }

    /// Swarm became quiet, because there is a voice. `apart`: it cannot have been its own.
    pub fn quiet(&mut self, apart: bool, now: Instant) {
        (self.since, self.apart) = (Some(now), apart);
        self.theirs = self.theirs.filter(|t| now < *t + NOTHING);
    }

    pub fn is_quiet(&self) -> bool {
        self.since.is_some()
    }

    /// Words were heard while Swarm speaks, or is quiet for them. `said` is what it says about now, and `whose`
    /// what the sound says about them. If they stop Swarm, this is what the person said.
    pub fn words(&mut self, text: &str, last: bool, said: &str, whose: Whose, now: Instant) -> Option<String> {
        let past = self.past.clone();
        let new = after(text, &past);
        (self.raw, self.past) = if last { (String::new(), String::new()) } else { (text.to_string(), std::mem::take(&mut self.past)) };
        let raw = join(&self.sure, &new);
        let early = self.early.is_some_and(|e| now < e + LATE);
        let mut own = part(&raw, said);
        let mut said = said;
        let surely = whose == Whose::Persons;
        let all = small(&own);
        // One word that says nothing can be Swarm's, wrongly heard.
        if surely && (all.len() > 1 || all.iter().any(|w| has(LISTENS, w))) {
            self.theirs = Some(now);
        }
        let wanted = wants(&own) || early && all.iter().any(|w| !has(LISTENS, w));
        let stops = wanted && (surely || whose == Whose::Maybe && self.since.is_some() && surely_stops(&own, said));
        let stops = stops || surely && says_stop(&raw, said) && {
            (own, said) = (raw.clone(), "");
            true
        };
        if wanted && !stops && self.since.is_none() && !self.counted && self.refused.is_none_or(|r| now >= r + APART) {
            // It goes on speaking, but it cannot tell whom it hears.
            self.times += 1;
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
        let before = part(&self.sure, said);
        self.rest = (!last).then(|| Piece { own: before, past, said: said.to_string() });
        (self.since, self.sure, self.early) = (None, String::new(), None);
        Some(own)
    }

    /// Time has passed, and the last voice was then. True if Swarm goes on.
    pub fn goes_on(&mut self, voice: Option<Instant>, now: Instant) -> bool {
        let Some(since) = self.since else { return false };
        let heard = small(&join(&self.sure, &after(&self.raw, &self.past)));
        let wait = if heard.is_empty() { NOTHING } else if heard.iter().all(|w| has(LISTENS, w)) { HEARD } else { MORE };
        if now < voice.map_or(since, |v| v.max(since)) + wait && (now < since + MOST || !heard.is_empty()) {
            return false;
        }
        self.times += usize::from(self.theirs.take().is_none() && !self.apart);
        self.refused = Some(now);
        (self.since, self.sure, self.past) = (None, String::new(), self.raw.clone());
        true
    }

    /// It became quiet for nothing too often: then it does not listen any more while it speaks.
    pub fn is_too_much(&self) -> bool {
        self.times >= TIMES
    }

    /// Nothing is left of the words for which it stopped, so it was for nothing.
    pub fn was_nothing(&mut self) {
        self.times += usize::from(!self.apart);
    }

    /// Swarm said all, or was stopped. What it said last can still be heard, if its voice is in the sound: not if it is `apart`.
    /// `theirs`: the person stopped it with words.
    pub fn ends(&mut self, said: &str, apart: bool, theirs: bool, now: Instant) {
        if self.since.take().is_none() {
            // It was Swarm, or nothing that counts.
            self.past = std::mem::take(&mut self.raw);
        }
        self.sure.clear();
        self.early = None;
        self.tail = (!apart).then(|| Tail { until: now + LATE, said: said.to_string(), theirs, known: String::new() });
        self.late = false;
    }

    /// The person's part of what is heard now that it is their turn.
    pub fn rest(&mut self, text: &str, last: bool, whose: Whose, now: Instant) -> String {
        let new = after(text, &self.past);
        // What began in time stays late until it is final.
        self.late |= self.tail.as_ref().is_some_and(|t| now < t.until);
        let out = if let Some(r) = &self.rest {
            join(&r.own, &part(&after(text, &r.past), &r.said))
        } else {
            match &mut self.tail {
                Some(t) if self.late => {
                    t.theirs |= whose == Whose::Persons;
                    if !t.theirs && whose == Whose::Nobody {
                        t.known = new.clone();
                    }
                    let out = if t.theirs { part(&after(&new, &t.known), &t.said) } else { String::new() };
                    if last {
                        t.known.clear();
                    }
                    out
                }
                _ => new,
            }
        };
        if last {
            self.late = false;
            (self.rest, self.past, self.raw) = (None, String::new(), String::new());
        } else {
            self.raw = text.to_string();
        }
        out
    }
}
