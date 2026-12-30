//! Questions that are asked aloud in voice mode: which one is said when, and whether what the person says then answers it.
//! It knows no window, no sound and no model. Nobody guesses here: a choice counts if they say it or its number, and is said
//! back before it goes. Other words go to the one who asked only after the person said that they are the answer. All else is
//! no answer, and the question stays open. Of a command that the person can run it is only said that it waits for a click.

use std::collections::HashSet;
use std::time::{Duration, Instant};

use serde_json::{Value, json};

use crate::over::join;
use crate::swarm::Question;
use crate::unmarked::unmarked;

/// Nobody spoke for so long before a question is asked.
const SILENCE: Duration = Duration::from_millis(1500);
/// So long the next one waits for an answer to this one, and after an offer.
const ANSWER: Duration = Duration::from_secs(30);
const OFFER: Duration = Duration::from_secs(10);
/// So long after somebody talked over Swarm their words can still come.
const LATE: Duration = Duration::from_secs(4);
/// An answer goes at the latest so long after it was said back, also in a loud room.
const GOES: Duration = Duration::from_secs(8);
/// For so long after something else was said "the second one" can still mean this question.
const RECENT: Duration = Duration::from_secs(120);

/// Said once when the person spoke over something and their words are lost.
pub const UNHEARD: &str = "I did not hear you while I spoke.";

const YES: &str = "yes yeah yep yup sure ok okay right correct exactly please do ja jawohl genau richtig gerne klar stimmt passt oui si sí";
const NO: &str = "no nope not wait stop cancel wrong that nein nee halt stopp falsch nicht warte non";
/// They say nothing about which choice it is.
const FILLS: &str = "um uh uhm ähm äh well so then please just maybe i i'd i'll we let's take use choose pick want like would prefer go with it it's is my the a an one \
    dann bitte also ich wir nehmen nehme nimm lieber mit der die das den dem ein eine einen";
const FIRST: &str = "1 first former erste ersten erstes eins";
const SECOND: &str = "2 two second latter zweite zweiten zweites zwei";
const NUMBERS: &str = "number option choice answer nummer antwort variante";

/// An open question, and how it is called when it is said.
#[derive(Clone)]
pub struct Asking<C> {
    pub on: C,
    pub q: Question,
    /// The thread that it comes from, with its computer.
    pub from: String,
}

/// What goes to the one who asked.
#[derive(Clone, PartialEq, Debug)]
pub enum Reply {
    /// 1 or 2
    Choice(usize),
    Words(String),
}

impl Reply {
    /// As Swarm wants it.
    pub fn body(&self) -> Value {
        match self {
            Reply::Choice(i) => json!({"choice": i, "spoken": true}),
            Reply::Words(text) => json!({"text": text, "spoken": true}),
        }
    }
}

/// What to do with what the person said.
#[derive(PartialEq, Debug)]
pub enum Then {
    /// It is for the question, and Swarm says this.
    Say(String),
    /// It is for the question, and there is nothing to say.
    Nothing,
    /// This is a message: what was said, maybe with what was said before it.
    Tell(String),
}

pub enum Act<C> {
    Say(String),
    Answer(Asking<C>, Reply),
    /// Words that are no answer after all.
    Tell(String),
    /// The question that is said now was answered elsewhere.
    Hush,
}

enum Step {
    /// It was asked, and nothing was said since.
    Open,
    /// Something else was said since.
    Aside(Instant),
    /// The person was asked whether this is their answer. If it is not, `tells`: the words are a message.
    Unsure { reply: Reply, words: String, tells: bool },
    /// It was said back, and goes if they do not object.
    Goes { reply: Reply, words: String },
}

struct Now<C> {
    of: Asking<C>,
    step: Step,
    /// What was said last about it, whether all of that was heard, and whether something else was said after it.
    line: String,
    whole: bool,
    lost: bool,
    /// It was cut off by a noise, and asked once more.
    again: bool,
    /// The person spoke while it was said, and nobody heard their words. They are told that once.
    missed: bool,
    told: bool,
    /// Since when nothing about it is said any more.
    ended: Option<Instant>,
}

/// How things are at the moment.
pub struct Moment {
    pub now: Instant,
    /// Nobody speaks, writes or waits for a message to arrive.
    pub calm: bool,
    /// Something about a question is said now.
    pub asks: bool,
    /// The person said something that is not sent.
    pub heard: bool,
}

pub struct Asked<C> {
    /// Each is asked aloud once, also if voice mode is left and opened again.
    said: HashSet<String>,
    now: Option<Now<C>>,
    /// Since when it is calm.
    rest: Instant,
}

#[derive(PartialEq, Debug)]
enum Meant {
    /// They said it.
    Named(usize),
    /// They said its number.
    Number(usize),
    /// Yes or no, and that is how one of the two begins.
    Plain(usize),
    /// They said a part of it.
    Part(usize),
    Else,
}

fn small(text: &str) -> Vec<String> {
    let text = text.to_lowercase().replace('’', "'");
    text.split(|c: char| !c.is_alphanumeric() && c != '\'').map(|w| w.trim_matches('\'').to_string()).filter(|w| !w.is_empty()).collect()
}

fn has(list: &str, word: &str) -> bool {
    list.split_whitespace().any(|w| w == word)
}

fn all(list: &str, words: &[String]) -> bool {
    !words.is_empty() && words.iter().all(|w| has(list, w))
}

/// Without the words that say nothing.
fn bare(words: &[String]) -> Vec<String> {
    words.iter().filter(|w| !has(FILLS, w)).cloned().collect()
}

fn meant(choices: &[String], words: &str) -> Meant {
    let said = small(words);
    let two: Vec<Vec<String>> = choices.iter().map(|c| small(c)).collect();
    let [a, b] = &two[..] else { return Meant::Else };
    let only = |is: &dyn Fn(&Vec<String>) -> bool| match (is(a), is(b)) {
        (true, false) => Some(1),
        (false, true) => Some(2),
        _ => None,
    };
    if said.is_empty() {
        return Meant::Else;
    }
    if let Some(i) = only(&|c| *c == said) {
        return if all(YES, &said) || all(NO, &said) { Meant::Plain(i) } else { Meant::Named(i) };
    }
    for list in [YES, NO] {
        if all(list, &said) {
            return only(&|c| c.first().is_some_and(|w| has(list, w))).map_or(Meant::Else, Meant::Plain);
        }
    }
    // "No, the old one."
    let from = said.iter().take_while(|w| has(YES, w) || ["no", "nein"].contains(&w.as_str())).count();
    let said = &said[from..];
    let number: Vec<_> = bare(said).into_iter().filter(|w| !has(NUMBERS, w)).collect();
    if let [w] = &number[..] {
        for (i, list) in [(1, FIRST), (2, SECOND)] {
            if has(list, w) && !a.contains(w) && !b.contains(w) {
                return Meant::Number(i);
            }
        }
    }
    if said == ["one"] || said.len() == 2 && has(NUMBERS, &said[0]) && said[1] == "one" {
        return Meant::Number(1);
    }
    if let Some(i) = only(&|c| c == said) {
        return Meant::Named(i);
    }
    let said = bare(said);
    if said.is_empty() {
        return Meant::Else;
    }
    if let Some(i) = only(&|c| bare(c) == said) {
        return Meant::Named(i);
    }
    only(&|c| said.iter().all(|w| c.contains(w))).map_or(Meant::Else, Meant::Part)
}

/// Who asks something does not answer. Who hears writes the sign for it.
fn asks_back(words: &str) -> bool {
    words.trim_end().ends_with(['?', '？'])
}

/// What somebody said who was just asked this and nothing else. None if they ask something themselves.
pub fn answers(q: &Question, words: &str) -> Option<Reply> {
    match meant(&q.choices, words) {
        Meant::Named(i) | Meant::Number(i) | Meant::Plain(i) => Some(Reply::Choice(i)),
        _ if asks_back(words) => None,
        _ => Some(Reply::Words(words.trim().into())),
    }
}

fn agrees(words: &str) -> bool {
    all(YES, &small(words))
}

fn objects(words: &str) -> bool {
    all(NO, &small(words))
}

impl<C> Asking<C> {
    /// The question, the files to look at, its choices, and from where it comes.
    pub fn line(&self) -> String {
        let (q, bare) = (&self.q, |s: &str| s.trim().trim_end_matches(['.', '?', '!', ',']).to_string());
        if q.run.is_some() {
            return format!("{} has a command for you. It waits for your click, on the screen.", self.from);
        }
        let text = unmarked(&q.text);
        let text = if text.ends_with(['.', '?', '!', '。', '？', '！']) { text } else { format!("{text}.") };
        let names: Vec<_> = q.files.iter().map(|f| f.rsplit('/').next().unwrap_or(f)).collect();
        let text = match &names[..] {
            [] => text,
            [one] => format!("{text} There is a file to look at: {one}."),
            [all @ .., last] => format!("{text} There are {} files to look at: {} and {last}.", names.len(), all.join(", ")),
        };
        let choices = q.choices.iter().map(|c| bare(&unmarked(c))).collect::<Vec<_>>().join(", or ");
        if q.offer { format!("What next in {}? {text} {choices}?", self.from) } else { format!("{} asks: {text} {choices}?", self.from) }
    }
}

impl<C> Now<C> {
    fn says(&mut self, line: String) -> Then {
        (self.line, self.whole, self.lost, self.ended, self.missed, self.told) = (line.clone(), false, false, None, false, false);
        Then::Say(line)
    }

    fn goes(&mut self, reply: Reply, words: String) -> Then {
        let line = match &reply {
            Reply::Choice(i) => format!("Your answer to {}: {}.", self.of.from, self.of.q.choices[i - 1].trim().trim_end_matches('.')),
            Reply::Words(_) => format!("Your words go to {}.", self.of.from),
        };
        self.step = Step::Goes { reply, words };
        self.says(line)
    }

    fn unsure(&mut self, reply: Reply, words: &str, tells: bool) -> Then {
        let line = match &reply {
            Reply::Choice(i) => format!("Is that your answer to {}: {}?", self.of.from, self.of.q.choices[i - 1].trim().trim_end_matches(['.', '?'])),
            Reply::Words(_) => format!("Is that your answer to {}?", self.of.from),
        };
        self.step = Step::Unsure { reply, words: words.to_string(), tells };
        self.says(line)
    }

    /// What was just said, shorter if it was the whole question.
    fn unheard(&self) -> String {
        match self.step {
            Step::Open if self.of.q.offer => format!("{UNHEARD} What next in {}?", self.of.from),
            Step::Open => format!("{UNHEARD} What is your answer to {}?", self.of.from),
            _ => format!("{UNHEARD} {}", self.line),
        }
    }

    fn anew(&mut self) -> Then {
        self.step = Step::Open;
        let line = format!("Then what is your answer to {}?", self.of.from);
        self.says(line)
    }
}

impl<C> Asked<C> {
    pub fn new() -> Asked<C> {
        Asked { said: HashSet::new(), now: None, rest: Instant::now() }
    }

    /// Voice mode begins.
    pub fn begin(&mut self, now: Instant) {
        self.rest = now;
    }

    /// This one was asked aloud elsewhere.
    pub fn was_said(&mut self, id: &str) {
        self.said.insert(id.to_string());
    }

    pub fn is_said(&self, id: &str) -> bool {
        self.said.contains(id)
    }

    /// It ends or pauses. An answer that was said back goes now. With `leave` the words that nobody confirmed are given back.
    pub fn end(&mut self, leave: bool) -> (Option<(Asking<C>, Reply)>, String) {
        match self.now.take() {
            Some(Now { of, step: Step::Goes { reply, .. }, .. }) => (Some((of, reply)), String::new()),
            Some(Now { step: Step::Unsure { words, tells: true, .. }, .. }) if leave => (None, words),
            Some(n) if leave => {
                // Nobody heard all of it.
                if !n.whole && matches!(n.step, Step::Open) {
                    self.said.remove(&n.of.q.id);
                }
                (None, String::new())
            }
            n => {
                self.now = n;
                (None, String::new())
            }
        }
    }

    /// The person has said this. `here` is the thread that they talk with, and `open` has the questions that are open.
    pub fn hears(&mut self, words: &str, here: &str, open: Vec<Asking<C>>, now: Instant) -> Then {
        let tell = || Then::Tell(words.to_string());
        if let Some(n) = &mut self.now {
            let is = meant(&n.of.q.choices, words);
            match std::mem::replace(&mut n.step, Step::Aside(now)) {
                Step::Open => {
                    return match is {
                        Meant::Named(i) | Meant::Number(i) | Meant::Plain(i) => n.goes(Reply::Choice(i), words.into()),
                        Meant::Part(i) => n.unsure(Reply::Choice(i), words, false),
                        // What somebody writes there is the answer to an offer.
                        Meant::Else if asks_back(words) || n.of.q.offer && n.of.q.thread == here => tell(),
                        Meant::Else => n.unsure(Reply::Words(words.trim().into()), words, true),
                    };
                }
                Step::Goes { reply, words: before } => {
                    if agrees(words) {
                        (n.step, n.whole) = (Step::Goes { reply, words: before }, true);
                        return Then::Nothing;
                    }
                    if objects(words) {
                        return n.anew();
                    }
                    return match is {
                        Meant::Named(i) | Meant::Number(i) | Meant::Plain(i) => n.goes(Reply::Choice(i), words.into()),
                        _ if asks_back(words) => {
                            n.step = Step::Goes { reply, words: before };
                            tell()
                        }
                        _ => {
                            let all = join(&before, words);
                            n.unsure(Reply::Words(all.trim().into()), &all, true)
                        }
                    };
                }
                Step::Unsure { reply, words: before, tells } => {
                    if n.lost {
                        // A "yes" can be for what was said since.
                        n.step = Step::Unsure { reply, words: before, tells };
                        return tell();
                    }
                    if agrees(words) {
                        return n.goes(reply, before);
                    }
                    if objects(words) {
                        return if tells { Then::Tell(before) } else { n.anew() };
                    }
                    return match is {
                        Meant::Named(i) | Meant::Number(i) => n.goes(Reply::Choice(i), words.into()),
                        // "Yes, but not today."
                        _ if !asks_back(words) && small(words).first().is_some_and(|w| has(YES, w)) => {
                            let all = join(&before, words);
                            n.goes(Reply::Words(all.trim().into()), all)
                        }
                        _ => Then::Tell(join(&before, words)),
                    };
                }
                Step::Aside(since) => {
                    n.step = Step::Aside(since);
                    match is {
                        Meant::Named(i) => return n.unsure(Reply::Choice(i), words, true),
                        Meant::Number(i) if now < since + RECENT => return n.unsure(Reply::Choice(i), words, true),
                        _ => {}
                    }
                }
            }
        }
        // One from before, if they say all of a choice. A single word says too little.
        if small(words).len() < 2 {
            return tell();
        }
        for of in open.into_iter().filter(|x| x.q.run.is_none() && self.said.contains(&x.q.id)) {
            if let Meant::Named(i) = meant(&of.q.choices, words) {
                let n = self.now.insert(Now { of, step: Step::Open, line: String::new(), whole: true, lost: false, again: true, missed: false, told: false, ended: None });
                return n.unsure(Reply::Choice(i), words, true);
            }
        }
        tell()
    }

    /// Something else is said, or was sent.
    pub fn other(&mut self, now: Instant) {
        if let Some(n) = &mut self.now {
            match n.step {
                Step::Open => n.step = Step::Aside(now),
                Step::Unsure { .. } => n.lost = true,
                _ => {}
            }
        }
    }

    /// The person cuts it off with a key, and does not want to hear the rest. If it is their answer, they may want another one.
    pub fn pressed(&mut self) {
        if self.now.as_ref().is_some_and(|n| !matches!(n.step, Step::Goes { .. })) {
            self.heard_all();
        }
    }

    /// All that was to be said about it was heard.
    pub fn heard_all(&mut self) {
        if let Some(n) = &mut self.now {
            n.whole = true;
        }
    }

    /// The person spoke while it was said, and what they said is lost.
    pub fn missed(&mut self) {
        if let Some(n) = self.now.as_mut().filter(|n| !n.told) {
            n.missed = true;
        }
    }

    /// Something was asked, or said back, and nothing else since.
    pub fn is_asked(&self) -> bool {
        self.now.as_ref().is_some_and(|n| !n.lost && !matches!(n.step, Step::Aside(_)))
    }

    /// The person has a moment to answer, so nothing else begins.
    pub fn awaits(&self, now: Instant) -> bool {
        self.now.as_ref().is_some_and(|n| !n.of.q.offer && matches!(n.step, Step::Open | Step::Unsure { .. })) && now < self.rest + OFFER
    }

    /// Time has passed. `is_open` says whether a question still is, and `open` which ones are.
    pub fn tick(&mut self, m: Moment, is_open: impl Fn(&Asking<C>) -> bool, open: impl FnOnce() -> Vec<Asking<C>>) -> Option<Act<C>>
    where
        C: Clone,
    {
        let now = m.now;
        if !m.calm {
            self.rest = now;
        }
        let quiet = now - self.rest;
        if let Some(n) = &mut self.now {
            if m.asks {
                n.ended = None;
            } else {
                n.ended.get_or_insert(now);
            }
            let goes = matches!(n.step, Step::Goes { .. });
            if !goes && !is_open(&n.of) {
                if m.heard {
                    return None; // their words come first
                }
                return match self.now.take()?.step {
                    Step::Unsure { words, tells: true, .. } => Some(Act::Tell(words)),
                    _ => m.asks.then_some(Act::Hush),
                };
            }
            let ended = n.ended.map_or(Duration::ZERO, |e| now - e);
            // Their last words can still come, and then they were heard. An answer that was said back waits: they may have said no.
            if n.missed && !n.lost && !m.asks && !matches!(n.step, Step::Aside(_)) && ended < GOES {
                if !m.calm || m.heard || quiet < SILENCE {
                    return None;
                }
                (n.missed, n.told, n.whole, n.ended) = (false, true, false, None);
                return Some(Act::Say(n.unheard()));
            }
            if goes {
                if m.asks || m.heard || !(m.calm && (n.whole || quiet >= LATE) || ended >= GOES) {
                    return None;
                }
                let Some(Now { of, step: Step::Goes { reply, .. }, .. }) = self.now.take() else { return None };
                return Some(Act::Answer(of, reply));
            }
            if !m.calm {
                return None;
            }
            let unsure = matches!(n.step, Step::Unsure { .. });
            // A noise cut it off, or something else came after it.
            if unsure && n.lost && quiet >= SILENCE || !n.whole && !n.again && quiet >= LATE && !matches!(n.step, Step::Aside(_)) {
                (n.lost, n.whole, n.again) = (false, false, true);
                return Some(Act::Say(n.line.clone()));
            }
            if quiet < if n.of.q.offer && !unsure { OFFER } else { ANSWER } {
                return None;
            }
            if unsure {
                // Nobody said that it is the answer, so it is what it would have been without the question.
                if let Step::Unsure { words, tells: true, .. } = std::mem::replace(&mut n.step, Step::Aside(now)) {
                    return Some(Act::Tell(words));
                }
            }
        }
        if !m.calm || quiet < SILENCE {
            return None;
        }
        let of = open().into_iter().find(|x| !self.said.contains(&x.q.id))?;
        self.said.insert(of.q.id.clone());
        let line = of.line();
        if of.q.run.is_some() {
            self.other(now); // and nothing that is said is an answer to it
            return Some(Act::Say(line));
        }
        self.now = Some(Now { of, step: Step::Open, line: line.clone(), whole: false, lost: false, again: false, missed: false, told: false, ended: None });
        Some(Act::Say(line))
    }

    /// It could not be said.
    pub fn takes_back(&mut self) {
        if self.now.as_ref().is_some_and(|n| !n.whole && matches!(n.step, Step::Open)) {
            self.end(true);
        }
    }
}
