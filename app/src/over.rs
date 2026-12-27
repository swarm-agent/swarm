//! Talking over Swarm: whether the person wants to say something, or only shows that they listen. It is told
//! when a voice was noticed, for which Swarm became quiet, and which words were heard. It knows no sound
//! and no window. Swarm must never stop for its own voice, so its own words do not count.

use std::time::{Duration, Instant};

use crate::own::persons;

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
/// Words that were said before Swarm began to speak are known this much later at most.
const LATE: Duration = Duration::from_secs(2);

/// So many bytes of what Swarm says before the one that is heard, and after it, can be in the words: some seconds.
const EARLIER: usize = 90;
const LATER: usize = 30;

/// What was heard so far, and which of that is the person's. More of it can come.
struct Piece {
    raw: String,
    own: String,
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
    /// The person speaks now, and the first of these words were heard before that.
    rest: Option<Piece>,
    /// Until then words can be Swarm's although it is quiet, with what it said last.
    tail: Option<(Instant, String)>,
    /// The person spoke right before Swarm did.
    early: Option<Instant>,
    times: usize,
    /// Nothing of Swarm is in the microphone, so whatever is heard is no mistake.
    apart: bool,
    /// Words of the person were heard since it is quiet.
    theirs: bool,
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

/// A word that says stop, more often than Swarm has just said it.
fn says_stop(raw: &str, said: &str) -> bool {
    let (raw, said) = (small(raw), small(said));
    raw.iter().any(|w| has(STOPS, w) && raw.iter().filter(|x| *x == w).count() > said.iter().filter(|x| *x == w).count())
}

impl Over {
    /// Swarm begins to speak, and the person spoke last at that time. `open`: more of their words can still come.
    pub fn begins(&mut self, voice: Option<Instant>, open: bool, now: Instant) {
        self.early = (open || voice.is_some_and(|v| now.saturating_duration_since(v) < NOTHING)).then_some(now);
        (self.since, self.sure, self.rest, self.tail) = (None, String::new(), None, None);
    }

    /// Somebody else makes the words from now on, so none of those before come again.
    pub fn anew(&mut self) {
        (self.rest, self.raw, self.past) = (None, String::new(), String::new());
    }

    /// Swarm became quiet, because there is a voice. `apart`: it cannot have been its own.
    pub fn quiet(&mut self, apart: bool, now: Instant) {
        (self.since, self.apart, self.theirs) = (Some(now), apart, false);
    }

    pub fn is_quiet(&self) -> bool {
        self.since.is_some()
    }

    /// Words were heard while Swarm speaks, or is quiet for them. `said` is what it says about now, and `clean`
    /// whether its voice is not in the sound. If they stop Swarm, this is what the person said.
    pub fn words(&mut self, text: &str, last: bool, said: &str, clean: bool, now: Instant) -> Option<String> {
        let new = after(text, &self.past);
        (self.raw, self.past) = if last { (String::new(), String::new()) } else { (text.to_string(), std::mem::take(&mut self.past)) };
        let raw = join(&self.sure, &new);
        let early = self.early.is_some_and(|e| now < e + LATE);
        let mut own = persons(&raw, said);
        self.theirs |= !small(&own).is_empty();
        let stops = wants(&own) || early && small(&own).iter().any(|w| !has(LISTENS, w));
        let stops = stops || clean && says_stop(&raw, said) && {
            own = raw.clone();
            true
        };
        if !stops {
            if last {
                // It can be the first half of what somebody says.
                self.sure = if self.since.is_some() { raw } else { String::new() };
            }
            return None;
        }
        // Later guesses have the same words at their beginning. The person's can be heard better then, and the last one
        // can be half a word.
        self.rest = (!last).then(|| {
            let (mut raw, mut mine): (Vec<&str>, Vec<&str>) = (text.split_whitespace().collect(), own.split_whitespace().collect());
            while raw.last().is_some() && raw.last() == mine.last() {
                (raw.pop(), mine.pop());
            }
            Piece { raw: raw.join(" "), own: mine.join(" ") }
        });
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
        self.times += usize::from(!self.theirs && !self.apart);
        (self.since, self.sure, self.past) = (None, String::new(), self.raw.clone());
        true
    }

    /// It became quiet for nothing too often: then it does not listen any more while it speaks.
    pub fn is_too_much(&self) -> bool {
        self.times >= TIMES
    }

    /// Swarm said all, or was stopped with a key. What it said last can still be heard, if its voice is in the sound.
    pub fn ends(&mut self, said: &str, clean: bool, now: Instant) {
        let quiet = self.since.take().is_some();
        if !quiet {
            // It was Swarm, or nothing that counts.
            self.past = std::mem::take(&mut self.raw);
        }
        self.sure.clear();
        self.early = None;
        self.tail = (!clean && !quiet).then(|| (now + LATE, said.to_string()));
    }

    /// The person's part of what is heard now that it is their turn.
    pub fn rest(&mut self, text: &str, last: bool, now: Instant) -> String {
        let out = if let Some(r) = &self.rest {
            join(&r.own, &after(text, &r.raw))
        } else {
            let new = after(text, &self.past);
            match &self.tail {
                Some((until, said)) if now < *until => persons(&new, said),
                _ => new,
            }
        };
        if last {
            (self.rest, self.past, self.raw) = (None, String::new(), String::new());
        } else {
            self.raw = text.to_string();
        }
        out
    }
}
