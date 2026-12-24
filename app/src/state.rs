//! What the app knows, and what it can do. Every screen shows this and nothing
//! else, so two screens can look different and still do the same.

use std::collections::{BTreeMap, HashSet};
use std::path::PathBuf;
use std::process::{Command, Stdio};
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use futures::StreamExt;
use futures::channel::mpsc::unbounded;
use gpui::{Context, EventEmitter};
use serde::Deserialize;

use crate::swarm::*;

/// A project that is not added yet.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Card {
    pub name: String,
    pub about: String,
    pub folders: Vec<String>,
    pub nicknames: Vec<String>,
    #[serde(skip)]
    pub off: bool,
    #[serde(skip)]
    pub added: bool,
    #[serde(skip)]
    pub error: String,
}

/// The step that is being written now.
#[derive(Default)]
pub struct Live {
    pub step: i64,
    attempt: i64,
    pub text: String,
}

/// Where Swarm is, and which home folder it looks in.
#[derive(Clone)]
pub struct Place {
    pub dir: PathBuf,
    pub home: Option<PathBuf>,
    /// A Swarm of its own that is gone when the app ends.
    pub trial: bool,
}

pub struct Swarm {
    place: Place,
    daemon: Option<Daemon>,
    /// Ends what still runs for an earlier start.
    stop: Arc<AtomicBool>,
    pub problem: String,
    pub providers: BTreeMap<String, Provider>,
    /// Only while trying things out: show the providers as if nobody had signed in.
    pub signed_out: bool,
    pub signing_in: bool,
    pub folders: Option<Vec<Folder>>,
    pub picked: HashSet<String>,
    pub projects: Vec<Project>,
    /// Whether it is known if there are projects.
    pub loaded: bool,
    pub chat: String,
    pub tasks: Vec<Session>,
    pub running: bool,
    pub messages: Vec<Message>,
    /// What was sent and is not among the messages yet.
    pub sending: Option<String>,
    pub live: Option<Live>,
    pub cards: Vec<Card>,
    cards_from: String,
    pub adding: bool,
}

pub enum Told {
    /// Something new is in the chat.
    Chat,
    /// All cards that were on are projects now.
    Added,
}

impl EventEmitter<Told> for Swarm {}

const DAY: i64 = 24 * 60 * 60 * 1000;

pub fn now() -> i64 {
    SystemTime::now().duration_since(UNIX_EPOCH).map(|d| d.as_millis() as i64).unwrap_or(0)
}

impl Swarm {
    pub fn new(place: Place, cx: &mut Context<Self>) -> Swarm {
        let mut s = Swarm {
            place,
            daemon: None,
            stop: Default::default(),
            problem: String::new(),
            providers: Default::default(),
            signed_out: false,
            signing_in: false,
            folders: None,
            picked: Default::default(),
            projects: vec![],
            loaded: false,
            chat: String::new(),
            tasks: vec![],
            running: false,
            messages: vec![],
            sending: None,
            live: None,
            cards: vec![],
            cards_from: String::new(),
            adding: false,
        };
        s.start(cx);
        s
    }

    /// Everything from the beginning. While trying out, with an empty Swarm.
    pub fn restart(&mut self, cx: &mut Context<Self>) {
        self.stop.store(true, Ordering::Relaxed);
        let old = self.daemon.take();
        cx.background_executor().spawn(async move { drop(old) }).detach();
        let signed_out = self.signed_out;
        *self = Swarm { signed_out, ..Swarm::new(self.place.clone(), cx) };
        cx.notify();
    }

    /// The app ends. A Swarm to try things out ends with it.
    pub fn end(&mut self) {
        self.stop.store(true, Ordering::Relaxed);
        self.daemon = None;
    }

    fn start(&mut self, cx: &mut Context<Self>) {
        let mut place = self.place.clone();
        if place.trial {
            place.dir = place.dir.join(format!("{}-{}", std::process::id(), now()));
        }
        let stop = self.stop.clone();
        cx.spawn(async move |this, cx| {
            let started = cx.background_executor().spawn(async move { Daemon::start(&place.dir, place.home.as_deref(), place.trial) }).await;
            let _ = this.update(cx, |s, cx| {
                if stop.load(Ordering::Relaxed) {
                    return;
                }
                match started {
                    Ok(d) => {
                        s.daemon = Some(d);
                        s.load(cx);
                        s.watch_providers(cx);
                    }
                    Err(e) => s.problem = e,
                }
                cx.notify();
            });
        })
        .detach();
    }

    fn api(&self) -> Option<Api> {
        self.daemon.as_ref().map(|d| d.api.clone())
    }

    /// Asks Swarm for something away from the window, then uses the answer in it.
    fn ask<T: Send + 'static>(&mut self, cx: &mut Context<Self>, ask: impl FnOnce(Api) -> Result<T, String> + Send + 'static, then: impl FnOnce(&mut Self, Result<T, String>, &mut Context<Self>) + 'static) {
        let Some(api) = self.api() else { return };
        let stop = self.stop.clone();
        cx.spawn(async move |this, cx| {
            let got = cx.background_executor().spawn(async move { ask(api) }).await;
            let _ = this.update(cx, |s, cx| {
                if !stop.load(Ordering::Relaxed) {
                    then(s, got, cx);
                    cx.notify();
                }
            });
        })
        .detach();
    }

    fn fail<T>(&mut self, got: Result<T, String>) -> Option<T> {
        match got {
            Ok(v) => Some(v),
            Err(e) => {
                self.problem = e;
                None
            }
        }
    }

    fn load(&mut self, cx: &mut Context<Self>) {
        self.ask(cx, |api| Ok((api.projects()?, api.sessions()?)), |s, got, cx| {
            let Some((projects, (sessions, seq))) = s.fail(got) else { return };
            s.projects = projects;
            if s.chat.is_empty()
                && let Some(c) = sessions.iter().find(|c| c.kind == "chat")
            {
                s.chat = c.id.clone();
                s.running = c.status == "running";
            }
            s.tasks = sessions.into_iter().filter(|t| t.kind == "task" && t.chat == s.chat).collect();
            s.loaded = true;
            s.read_messages(cx);
            s.follow(seq, cx);
        });
        self.ask(cx, |api| api.folders(), |s, got, _| {
            let Some(folders) = s.fail(got) else { return };
            // What was used in the last month is most likely what they work on.
            let recent = |f: &&Folder| f.used > now() - 30 * DAY;
            s.picked = folders.iter().filter(recent).map(|f| f.path.clone()).collect();
            s.folders = Some(folders);
        });
    }

    fn follow(&mut self, seq: i64, cx: &mut Context<Self>) {
        let Some(api) = self.api() else { return };
        let (to, mut news) = unbounded();
        let stop = self.stop.clone();
        let same = stop.clone();
        std::thread::spawn(move || api.follow(seq, stop, to));
        cx.spawn(async move |this, cx| {
            while let Some(n) = news.next().await {
                let go_on = this.update(cx, |s, cx| {
                    if same.load(Ordering::Relaxed) {
                        return false;
                    }
                    match n {
                        News::Frame(f) => s.apply(f, cx),
                        News::Reload => s.reload(cx),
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
    }

    fn reload(&mut self, cx: &mut Context<Self>) {
        self.ask(cx, |api| Ok((api.projects()?, api.sessions()?.0)), |s, got, cx| {
            let Some((projects, sessions)) = s.fail(got) else { return };
            s.projects = projects;
            for x in sessions {
                s.session(x);
            }
            s.read_messages(cx);
        });
    }

    fn session(&mut self, x: Session) {
        if x.id == self.chat {
            self.running = x.status == "running";
            if !self.running {
                self.live = None;
                self.problem = x.error;
            }
        } else if x.kind == "task" && x.chat == self.chat {
            match self.tasks.iter_mut().find(|t| t.id == x.id) {
                Some(t) => *t = x,
                None => self.tasks.push(x),
            }
        }
    }

    fn apply(&mut self, f: Frame, cx: &mut Context<Self>) {
        for d in f.text {
            if d.session != self.chat || d.think {
                continue;
            }
            let l = self.live.get_or_insert_default();
            if (d.step, d.attempt) != (l.step, l.attempt) {
                *l = Live { step: d.step, attempt: d.attempt, text: String::new() };
            }
            if l.text.is_char_boundary(d.off.min(l.text.len())) {
                l.text.truncate(d.off);
            }
            l.text.push_str(&d.text);
            cx.emit(Told::Chat);
        }
        for e in f.events {
            if let Some(x) = e.session {
                self.session(x);
            }
            if e.message.is_some_and(|m| m.session == self.chat) {
                self.read_messages(cx);
            }
            if let Some(p) = e.project {
                match self.projects.iter_mut().find(|q| q.id == p.id) {
                    Some(q) => *q = p,
                    None => self.projects.push(p),
                }
                self.mark_added();
            }
            if let Some(g) = e.gone {
                self.projects.retain(|p| g.kind != "project" || p.id != g.id);
            }
        }
    }

    fn read_messages(&mut self, cx: &mut Context<Self>) {
        if self.chat.is_empty() {
            return;
        }
        let (chat, after) = (self.chat.clone(), self.messages.iter().map(|m| m.n).max().unwrap_or(0));
        self.ask(cx, move |api| api.messages(&chat, after), |s, got, cx| {
            for m in s.fail(got).unwrap_or_default() {
                if s.messages.iter().any(|o| o.n == m.n) {
                    continue;
                }
                if m.role == "user" {
                    s.sending = None;
                }
                if m.role == "assistant" && s.live.as_ref().is_some_and(|l| l.step <= m.step) {
                    s.live = None;
                }
                s.messages.push(m);
            }
            s.messages.sort_by_key(|m| (m.step, m.n));
            s.find_cards();
            cx.emit(Told::Chat);
        });
    }

    /// The answer to a call of a tool, if it is there.
    pub fn answer(&self, call: &str) -> Option<&Message> {
        self.messages.iter().find(|m| m.role == "tools" && m.calls.iter().any(|c| c.id == call))
    }

    /// Takes the last suggestion of the Orchestrator that Swarm accepted.
    fn find_cards(&mut self) {
        let good = |c: &&Call| c.name == "suggest_projects" && self.answer(&c.id).is_some_and(|a| a.calls.iter().all(|c| !c.failed));
        let Some(c) = self.messages.iter().flat_map(|m| &m.calls).filter(|c| !c.input.is_null()).filter(good).last() else { return };
        if c.id == self.cards_from {
            return;
        }
        let Ok(mut cards) = serde_json::from_value::<Vec<Card>>(c.input["projects"].clone()) else { return };
        let off: HashSet<String> = self.cards.iter().filter(|c| c.off).map(|c| c.name.clone()).collect();
        for c in &mut cards {
            c.off = off.contains(&c.name);
        }
        (self.cards_from, self.cards) = (c.id.clone(), cards);
        self.mark_added();
    }

    fn mark_added(&mut self) {
        for c in &mut self.cards {
            c.added = self.projects.iter().any(|p| p.name == c.name);
        }
    }

    /// Whether the last thing the Orchestrator did was to suggest these cards.
    pub fn is_shown(&self, call: &str) -> bool {
        self.cards_from == call
    }

    pub fn is_ready(&self) -> bool {
        !self.signed_out && self.providers.values().any(|p| p.ready)
    }

    fn watch_providers(&mut self, cx: &mut Context<Self>) {
        let stop = self.stop.clone();
        cx.spawn(async move |this, cx| {
            loop {
                let Ok(Some(api)) = this.update(cx, |s, _| s.api()) else { return };
                if stop.load(Ordering::Relaxed) {
                    return;
                }
                let got = cx.background_executor().spawn(async move { api.providers() }).await;
                let ready = this.update(cx, |s, cx| {
                    if let Ok(p) = got {
                        s.providers = p;
                    }
                    let ready = s.providers.values().any(|p| p.ready);
                    if ready && !s.signed_out {
                        s.signing_in = false;
                    }
                    cx.notify();
                    ready
                });
                if ready.unwrap_or(true) {
                    return;
                }
                cx.background_executor().timer(Duration::from_secs(2)).await;
            }
        })
        .detach();
    }

    /// Does what makes a provider ready. The provider's own program signs the person
    /// in; Swarm never sees a password or key.
    pub fn fix(&mut self, name: &str, cx: &mut Context<Self>) {
        self.signing_in = true;
        cx.notify();
        if self.signed_out {
            // Only to see it: nobody is signed in or out.
            cx.spawn(async move |this, cx| {
                cx.background_executor().timer(Duration::from_millis(1500)).await;
                let _ = this.update(cx, |s, cx| {
                    (s.signed_out, s.signing_in) = (false, false);
                    cx.notify();
                });
            })
            .detach();
            return;
        }
        let Some(fix) = self.providers.get(name).and_then(|p| p.fix.clone()) else { return };
        if !fix.link.is_empty() {
            cx.open_url(&fix.link);
        }
        if let Some((program, args)) = fix.command.split_first() {
            let run = Command::new(program).args(args).stdin(Stdio::null()).stdout(Stdio::null()).stderr(Stdio::null()).spawn();
            match run {
                Ok(mut child) => {
                    let ended = cx.background_executor().spawn(async move { child.wait().is_ok_and(|s| s.success()) });
                    cx.spawn(async move |this, cx| {
                        let ok = ended.await;
                        let _ = this.update(cx, |s, cx| {
                            if !ok {
                                (s.signing_in, s.problem) = (false, "The sign-in was not finished. You can try it again.".into());
                                cx.notify();
                            }
                        });
                    })
                    .detach();
                }
                Err(e) => (self.signing_in, self.problem) = (false, format!("{program} could not be started: {e}")),
            }
        }
    }

    pub fn pick(&mut self, path: &str) {
        if !self.picked.remove(path) {
            self.picked.insert(path.to_string());
        }
    }

    /// The names of the ticked repositories, used last first.
    pub fn picks(&self) -> Vec<String> {
        self.folders.iter().flatten().filter(|f| self.picked.contains(&f.path)).map(|f| f.name.clone()).collect()
    }

    /// Repositories that are on no card and in no project.
    pub fn left_out(&self) -> Vec<Folder> {
        let used: HashSet<&String> = self.cards.iter().flat_map(|c| &c.folders).chain(self.projects.iter().flat_map(|p| &p.folders)).collect();
        self.folders.iter().flatten().filter(|f| !used.contains(&f.path) && !used.contains(&f.name)).cloned().collect()
    }

    /// Asks the Orchestrator to sort the ticked repositories into projects.
    pub fn set_up(&mut self, words: &str, cx: &mut Context<Self>) {
        let mut text = format!("Suggest projects for these repositories:\n- {}", self.picks().join("\n- "));
        if !words.trim().is_empty() {
            text += &format!("\n\n{}", words.trim());
        }
        self.send(text, cx);
    }

    pub fn send(&mut self, text: String, cx: &mut Context<Self>) {
        let text = text.trim().to_string();
        if text.is_empty() || self.sending.is_some() {
            return;
        }
        self.problem.clear();
        self.sending = Some(text.clone());
        self.running = true;
        cx.emit(Told::Chat);
        cx.notify();
        let chat = self.chat.clone();
        self.ask(
            cx,
            move |api| {
                let chat = if chat.is_empty() { api.new_chat("Setting up")?.id } else { chat };
                Ok((chat.clone(), api.send(&chat, &text)))
            },
            |s, got, cx| {
                let sent = got.and_then(|(chat, sent)| {
                    s.chat = chat;
                    sent
                });
                if let Err(e) = sent {
                    (s.sending, s.running, s.problem) = (None, false, e);
                }
                s.read_messages(cx);
            },
        );
    }

    pub fn halt(&mut self, cx: &mut Context<Self>) {
        let chat = self.chat.clone();
        self.ask(cx, move |api| api.stop(&chat), |s, got, _| {
            s.fail(got);
        });
    }

    /// Puts a repository on a card of its own.
    pub fn add_card(&mut self, f: &Folder) {
        let name = f.name.rsplit('/').next().unwrap_or(&f.name).to_string();
        self.cards.push(Card { name, folders: vec![f.name.clone()], ..Default::default() });
    }

    /// Makes projects of the cards that are on.
    pub fn accept(&mut self, cx: &mut Context<Self>) {
        if self.adding {
            return;
        }
        self.adding = true;
        cx.notify();
        let cards: Vec<Card> = self.cards.iter().filter(|c| !c.off && !c.added).cloned().collect();
        let home = self.place.home.clone().or_else(std::env::home_dir).unwrap_or_default();
        let at = home.clone();
        self.ask(
            cx,
            move |api| {
                let full = |f: &String| f.strip_prefix("~/").map_or(f.clone(), |rest| at.join(rest).display().to_string());
                Ok(cards.into_iter().map(|c| (api.add_project(&c.name, &c.about, &c.folders.iter().map(full).collect::<Vec<_>>(), &c.nicknames), c.name)).collect::<Vec<_>>())
            },
            move |s, got, cx| {
                s.adding = false;
                for (made, name) in s.fail(got).unwrap_or_default() {
                    let Some(c) = s.cards.iter_mut().find(|c| c.name == name) else { continue };
                    c.error.clear();
                    match made {
                        Ok(p) => {
                            c.added = true;
                            if !s.projects.iter().any(|q| q.id == p.id) {
                                s.projects.push(p);
                            }
                        }
                        Err(e) => c.error = e.replace(&format!("{}/", home.display()), "~/"),
                    }
                }
                if s.cards.iter().all(|c| c.off || c.added) {
                    cx.emit(Told::Added);
                }
            },
        );
    }
}
