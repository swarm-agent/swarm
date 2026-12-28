//! What the companion learned about the person by itself: getting it from Swarm, putting an entry right, having one
//! forgotten, and turning it off. See "What it learned" in docs/api.md. The page of it is home/learned.rs.

use std::collections::HashSet;

use gpui::{Context, Task};
use serde::Deserialize;
use serde_json::{Value, json};

use crate::state::Swarm;
use crate::swarm::{Api, SILENT};

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Learned {
    pub on: bool,
    /// The one with the newest words first.
    pub items: Vec<Item>,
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
    /// What the person asked to remember, if their newer words seem to go against it.
    pub note: String,
    /// When and in which thread they wrote what it is from.
    pub at: i64,
    pub thread: String,
    /// Both are empty for the computer of this companion.
    pub computer: String,
    pub name: String,
    pub corrected: i64,
}

/// What the app knows of it on one computer.
#[derive(Default)]
pub struct Learning {
    /// None until Swarm was asked. Nothing is in it if that is too old to learn.
    pub known: Option<Result<Option<Learned>, String>>,
    /// How often it was asked, and which time this answer is from.
    asked: (u64, u64),
    /// Its page is in sight.
    pub shown: bool,
    /// Why an entry could not be forgotten, or it could not be turned on or off.
    pub problem: String,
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

    pub fn is_too_old(&self) -> bool {
        matches!(self.known, Some(Ok(None)))
    }

    /// The way to Swarm was lost and is there again, and it can be a newer one.
    pub fn again(&mut self) {
        self.problem.clear();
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

    /// It is done when Swarm has answered. `learning.refused` says if it did not take the text.
    pub fn correct_learned(&mut self, id: &str, text: String, cx: &mut Context<Self>) -> Task<()> {
        self.learning.refused = SILENT.into(); // until there is an answer
        let path = format!("/learned/{id}");
        self.asked(cx, move |api| api.call::<Item>("PATCH", &path, Some(json!({ "text": text }))), |s, got, cx| {
            match got {
                Ok(now) => {
                    s.learning.refused.clear();
                    if let Some(old) = s.learning.change().and_then(|l| l.items.iter_mut().find(|i| i.id == now.id)) {
                        *old = now;
                    }
                }
                Err(why) => s.learning.refused = why,
            }
            s.look_at_learned(cx).detach();
        })
    }

    pub fn forget_learned(&mut self, id: &str, cx: &mut Context<Self>) {
        self.learning.problem.clear();
        let (id, path) = (id.to_string(), format!("/learned/{id}"));
        self.asked(cx, move |api| api.call::<Value>("DELETE", &path, None), move |s, got, cx| {
            match got {
                Ok(_) => s.learning.change().into_iter().for_each(|l| l.items.retain(|i| i.id != id)),
                Err(why) => s.learning.problem = why,
            }
            s.look_at_learned(cx).detach();
        })
        .detach();
    }

    /// Shown at once.
    pub fn set_learning(&mut self, on: bool, cx: &mut Context<Self>) {
        self.learning.problem.clear();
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
