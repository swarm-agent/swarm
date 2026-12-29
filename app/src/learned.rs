//! What the companion learned about the person by itself, the picture of them now the diary of what they did,
//! and what it keeps of its own work: getting it from Swarm, putting an entry right, having one forgotten, and turning it off. See "What it learned" in docs/api.md. The page of it is home/learned.rs.

use std::collections::{HashMap, HashSet};

use gpui::{Context, Task};
use serde::Deserialize;
use serde_json::json;

use crate::state::Swarm;
use crate::swarm::{Api, SILENT};

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Learned {
    pub on: bool,
    /// The picture of the person now, what matters most first.
    pub items: Vec<Item>,
    /// How much there is of what they did. None from a Swarm that keeps no diary yet.
    pub did: Option<usize>,
    /// How much there is of what the companion keeps of its own work. None from a Swarm that does not say it yet.
    pub kept: Option<usize>,
    /// Up to when their old messages are read, while there are more.
    pub behind: i64,
    /// Why nothing is learned now.
    pub held: String,
    /// When it last began to learn, and why it learned nothing then.
    pub last: i64,
    pub failed: String,
    pub cost_nanos: i64,
    /// How often it learned at a price that nobody knows.
    pub unpriced: usize,
}

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Item {
    pub id: String,
    pub text: String,
    /// When and in which thread they wrote what it is from.
    pub at: i64,
    pub thread: String,
    /// Both are empty for the computer of this companion.
    pub computer: String,
    pub name: String,
    pub corrected: i64,
}

/// Where an entry is.
#[derive(Clone, Copy, Default, PartialEq, Eq, Hash)]
pub enum Part {
    /// The picture of the person now.
    #[default]
    Now,
    /// The diary of what they did.
    Did,
    /// What the companion keeps of its own work. It is no word of the person and not about them.
    Kept,
}

/// What else went with an entry that was forgotten. An older Swarm does not say it.
#[derive(Default, Deserialize)]
#[serde(default)]
struct Forgotten {
    /// Notes of the companion on its work.
    kept: usize,
    /// Lines of the picture and of the diary.
    learned: usize,
}

/// Some of what they did, or of what the companion keeps.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Did {
    /// The newest first. With words, those with most of them first.
    pub did: Vec<Item>,
    /// How many fit too.
    pub more: usize,
}

/// So many entries of a diary are shown at first.
const FEW: usize = 10;

/// The diary, or what the companion keeps, while it is open.
pub struct Diary {
    /// What is looked for in it. Empty for all.
    pub words: String,
    /// So many are shown, if there are.
    pub most: usize,
    /// None until Swarm has answered.
    pub known: Option<Result<Did, String>>,
    /// Which time this answer is from, see `Learning::leafed`.
    from: u64,
}

/// What the app knows of it on one computer.
#[derive(Default)]
pub struct Learning {
    /// None until Swarm was asked. Nothing is in it if that is too old to learn.
    pub known: Option<Result<Option<Learned>, String>>,
    /// How often it was asked, and which time this answer is from.
    asked: (u64, u64),
    /// Those that are open.
    pub diaries: HashMap<Part, Diary>,
    /// How often one of them was asked for.
    leafed: u64,
    /// Its page is in sight.
    pub shown: bool,
    /// Why an entry could not be forgotten, or it could not be turned on or off.
    pub problem: String,
    /// So many entries of what the companion keeps, and of the picture and the diary, went with the last one that was forgotten.
    pub went: (usize, usize),
    /// Where that was, or the problem.
    pub changed: Part,
    /// Why the last correction was not taken. Empty if it was.
    pub refused: String,
    /// The threads that were looked for, because they are named on the page.
    sought: HashSet<String>,
}

impl Learning {
    pub fn get(&self) -> Option<&Learned> {
        self.known.as_ref()?.as_ref().ok()?.as_ref()
    }

    fn change(&mut self) -> Option<&mut Learned> {
        self.known.as_mut()?.as_mut().ok()?.as_mut()
    }

    /// The entries that are loaded, of all parts.
    fn lists(&mut self) -> impl Iterator<Item = &mut Vec<Item>> {
        let now = self.known.iter_mut().flatten().flatten().map(|l| &mut l.items);
        now.chain(self.diaries.values_mut().filter_map(|d| Some(&mut d.known.as_mut()?.as_mut().ok()?.did)))
    }

    /// What was said about the last change is over.
    pub fn quiet(&mut self) {
        self.problem.clear();
        self.went = (0, 0);
    }

    pub fn is_too_old(&self) -> bool {
        matches!(self.known, Some(Ok(None)))
    }

    /// The way to Swarm was lost and is there again, and it can be a newer one.
    pub fn again(&mut self) {
        self.quiet();
        self.sought.clear();
    }
}

impl Api {
    /// None from a Swarm that is too old to learn.
    fn learned(&self) -> Result<Option<Learned>, String> {
        match self.ask("GET", "/learned", None)? {
            (404, _) => Ok(None),
            got => Api::read(got, "/learned").map(Some),
        }
    }

    /// What they did or what the companion keeps, at least so many if there are. Swarm gives some at a time.
    fn did(&self, part: Part, words: &str, most: usize) -> Result<Did, String> {
        let text: String = words.bytes().map(|b| format!("%{b:02X}")).collect();
        let at = if part == Part::Kept { "kept" } else { "did" };
        let (mut all, mut to) = (Did::default(), 0);
        loop {
            let got: Did = self.call("GET", &format!("/learned/{at}?text={text}&to={to}"), None)?;
            let had = all.did.len();
            for x in got.did {
                if all.did.iter().all(|o| o.id != x.id) {
                    all.did.push(x);
                }
            }
            all.more = got.more;
            // With words the best come first, so no time leads to the rest.
            if all.more == 0 || !words.is_empty() || all.did.len() >= most || all.did.len() == had {
                return Ok(all);
            }
            // More than one can be from the same message, so that moment is asked for again.
            to = all.did.last().map_or(0, |x| x.at + 1);
        }
    }
}

impl Swarm {
    pub fn look_at_learned(&mut self, cx: &mut Context<Self>) -> Task<()> {
        self.learning.asked.0 += 1;
        let n = self.learning.asked.0;
        self.asked(cx, |api| api.learned(), move |s, got, _| {
            // Answers can overtake each other. What is known stays if one fails.
            if n > s.learning.asked.1 && (got.is_ok() || s.learning.get().is_none()) {
                (s.learning.asked.1, s.learning.known) = (n, Some(got));
            }
        })
    }

    /// Something in it can be different.
    pub fn learned_changed(&mut self, cx: &mut Context<Self>) {
        self.look_at_learned(cx).detach();
        for part in [Part::Did, Part::Kept] {
            self.look_at_did(part, cx);
        }
    }

    pub fn open_diary(&mut self, part: Part, open: bool, cx: &mut Context<Self>) {
        self.learning.diaries.remove(&part);
        if open {
            self.learning.diaries.insert(part, Diary { words: String::new(), most: FEW, known: None, from: self.learning.leafed });
        }
        self.look_at_did(part, cx);
        cx.notify();
    }

    pub fn find_did(&mut self, part: Part, words: &str, cx: &mut Context<Self>) {
        let Some(d) = self.learning.diaries.get_mut(&part).filter(|d| d.words != words) else { return };
        (d.words, d.most) = (words.to_string(), FEW);
        self.look_at_did(part, cx);
    }

    pub fn more_did(&mut self, part: Part, cx: &mut Context<Self>) {
        self.learning.diaries.entry(part).and_modify(|d| d.most *= 2);
        self.look_at_did(part, cx);
        cx.notify();
    }

    fn look_at_did(&mut self, part: Part, cx: &mut Context<Self>) {
        let Some(d) = self.learning.diaries.get(&part) else { return };
        let (words, most) = (d.words.clone(), d.most);
        self.learning.leafed += 1;
        let n = self.learning.leafed;
        self.asked(cx, move |api| api.did(part, &words, most), move |s, got, _| {
            if let Some(d) = s.learning.diaries.get_mut(&part).filter(|d| n > d.from) {
                (d.from, d.known) = (n, Some(got));
            }
        })
        .detach();
    }

    /// It is done when Swarm has answered. `learning.refused` says if it did not take the text.
    pub fn correct_learned(&mut self, id: &str, text: String, cx: &mut Context<Self>) -> Task<()> {
        self.learning.refused = SILENT.into(); // until there is an answer
        let path = format!("/learned/{id}");
        self.asked(cx, move |api| api.call::<Item>("PATCH", &path, Some(json!({ "text": text }))), |s, got, cx| {
            match got {
                Ok(now) => {
                    s.learning.refused.clear();
                    if let Some(old) = s.learning.lists().flatten().find(|i| i.id == now.id) {
                        *old = now;
                    }
                }
                Err(why) => s.learning.refused = why,
            }
            s.learned_changed(cx);
        })
    }

    /// `part` is where the entry is.
    pub fn forget_learned(&mut self, id: &str, part: Part, cx: &mut Context<Self>) {
        self.learning.quiet();
        self.learning.changed = part;
        let (id, path) = (id.to_string(), format!("/learned/{id}"));
        self.asked(cx, move |api| api.call::<Forgotten>("DELETE", &path, None), move |s, got, cx| {
            match got {
                Ok(also) => {
                    s.learning.went = (also.kept, also.learned);
                    s.learning.lists().for_each(|l| l.retain(|i| i.id != id));
                }
                Err(why) => s.learning.problem = why,
            }
            s.learned_changed(cx);
        })
        .detach();
    }

    /// Shown at once.
    pub fn set_learning(&mut self, on: bool, cx: &mut Context<Self>) {
        self.learning.quiet();
        self.learning.changed = Part::Now;
        if let Some(l) = self.learning.change() {
            l.on = on;
            l.held.clear(); // why it is held back then comes with the answer
        }
        cx.notify();
        self.asked(cx, move |api| api.set("learning", json!(on)), |s, got, cx| {
            s.learning.problem = got.err().unwrap_or_default();
            s.look_at_learned(cx).detach();
        })
        .detach();
    }

    /// An entry can be from a thread that is too old to be among those that were loaded.
    pub fn seek_thread(&mut self, id: &str, cx: &mut Context<Self>) {
        if !self.is_up() || self.world().session(id).is_some() || !self.learning.sought.insert(id.to_string()) {
            return;
        }
        let id = id.to_string();
        self.asked(cx, move |api| api.session(&id), |s, got, _| {
            if let Ok(x) = got {
                s.put_missing(x);
            }
        })
        .detach();
    }
}
