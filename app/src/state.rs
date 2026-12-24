//! What the app knows, and what it can do. Every screen shows this and nothing
//! else, so two screens can look different and still do the same.

use std::collections::{BTreeMap, HashMap, HashSet};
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
use crate::world::{HOUR, Hour, State, World, clock};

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
    /// Whether it is known if there are projects.
    pub loaded: bool,
    world: World,
    /// Only while trying things out: an example of a busy day, shown instead of what is
    /// really there.
    pub example: Option<World>,
    /// Something was used since the totals were read.
    used: bool,
    /// The first start is not over: a new thread is about setting up.
    pub first: bool,
    /// The thread or agent that is open. Empty for a new thread.
    pub open: String,
    /// What was open before an example was shown.
    before: String,
    pub running: bool,
    pub messages: Vec<Message>,
    /// What was sent and is not among the messages yet.
    pub sending: Option<String>,
    lives: HashMap<String, Live>,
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
            loaded: false,
            world: World::default(),
            example: None,
            used: true,
            first: true,
            open: String::new(),
            before: String::new(),
            running: false,
            messages: vec![],
            sending: None,
            lives: Default::default(),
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
                        s.watch_use(cx);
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

    /// What there is to see: what is really there, or the example.
    pub fn world(&self) -> &World {
        self.example.as_ref().unwrap_or(&self.world)
    }

    fn load(&mut self, cx: &mut Context<Self>) {
        self.ask(cx, |api| Ok((api.projects()?, api.sessions()?)), |s, got, cx| {
            let Some((projects, (sessions, seq))) = s.fail(got) else { return };
            (s.world.projects, s.world.sessions) = (projects, sessions);
            s.loaded = true;
            s.follow(seq, cx);
            // Setting up was not finished the last time: go on there.
            if s.world.projects.is_empty()
                && let Some(id) = s.world.threads().first().map(|c| c.id.clone())
            {
                s.open(&id, cx);
            }
        });
        self.ask(cx, |api| api.folders(), |s, got, _| s.folders = s.fail(got));
    }

    /// Opens a thread or an agent; nothing for a new thread.
    pub fn open(&mut self, id: &str, cx: &mut Context<Self>) {
        self.open = id.to_string();
        self.running = self.world().session(id).is_some_and(|s| s.state() == State::Working);
        self.problem = self.world().session(id).map(|s| s.error.clone()).unwrap_or_default();
        (self.messages, self.sending) = (vec![], None);
        (self.cards, self.cards_from) = (vec![], String::new());
        if self.example.is_some() {
            self.messages = self.world().session(id).map(|s| crate::example::messages(self.world(), s)).unwrap_or_default();
        }
        self.read_messages(cx);
        cx.emit(Told::Chat);
        cx.notify();
    }

    pub fn show_example(&mut self, on: bool, cx: &mut Context<Self>) {
        if on {
            self.before = std::mem::take(&mut self.open);
            self.example = Some(crate::example::world());
            self.open("", cx);
        } else {
            self.example = None;
            let id = std::mem::take(&mut self.before);
            self.open(&id, cx);
        }
    }

    /// Reads how busy the computer is every few seconds, and the totals when an agent
    /// has used something.
    fn watch_use(&mut self, cx: &mut Context<Self>) {
        let stop = self.stop.clone();
        cx.spawn(async move |this, cx| {
            while !stop.load(Ordering::Relaxed) {
                let asked = this.update(cx, |s, cx| {
                    s.ask(cx, |api| api.machine(), |s, got, _| s.world.machines = got.into_iter().collect());
                    if !std::mem::take(&mut s.used) {
                        return;
                    }
                    let (at, midnight) = (now(), clock(now()).1);
                    let ask = move |api: Api| Ok((api.usage(midnight, "")?, api.usage(at - 23 * HOUR, "hour")?));
                    s.ask(cx, ask, move |s, got, _| {
                        let Ok((today, hours)) = got else { return };
                        s.world.today = today.into_iter().next().unwrap_or_default();
                        let hour = |i: i64| {
                            let name = clock(at - i * HOUR).0;
                            let used = hours.iter().find(|u| u.group.get("hour") == Some(&name)).cloned().unwrap_or_default();
                            Hour { name: name[11..].to_string(), used }
                        };
                        s.world.hours = (0..24).rev().map(hour).collect();
                    });
                });
                if asked.is_err() {
                    return;
                }
                cx.background_executor().timer(Duration::from_secs(3)).await;
            }
        })
        .detach();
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
            (s.world.projects, s.used) = (projects, true);
            for x in sessions {
                s.session(x);
            }
            s.read_messages(cx);
        });
    }

    fn session(&mut self, x: Session) {
        let working = x.state() == State::Working;
        if !working {
            self.lives.remove(&x.id);
        }
        if x.id == self.open && self.example.is_none() {
            self.running = working;
            if !working {
                self.problem = x.error.clone();
            }
        }
        self.world.put(x);
    }

    fn apply(&mut self, f: Frame, cx: &mut Context<Self>) {
        for d in f.text {
            if d.think {
                continue;
            }
            let mine = d.session == self.open;
            let l = self.lives.entry(d.session).or_default();
            if (d.step, d.attempt) != (l.step, l.attempt) {
                *l = Live { step: d.step, attempt: d.attempt, text: String::new() };
            }
            // Text whose beginning is missing comes whole with the message.
            if l.text.is_char_boundary(d.off) {
                l.text.truncate(d.off);
                l.text.push_str(&d.text);
            }
            if mine {
                cx.emit(Told::Chat);
            }
        }
        for e in f.events {
            self.used |= e.step.is_some();
            if let Some(x) = e.session {
                self.session(x);
            }
            if let Some(m) = e.message {
                if let Some(line) = crate::chat::did(&m.calls, false).pop().filter(|_| m.role == "assistant") {
                    self.world.doing.insert(m.session.clone(), line);
                }
                if m.session == self.open {
                    self.read_messages(cx);
                } else if m.role == "assistant" {
                    self.lives.remove(&m.session);
                }
            }
            if let Some(p) = e.project {
                self.world.put_project(p);
                self.mark_added();
            }
            if let Some(g) = e.gone {
                self.world.projects.retain(|p| g.kind != "project" || p.id != g.id);
            }
        }
    }

    /// What the open one is writing now.
    pub fn live(&self) -> Option<&Live> {
        self.lives.get(&self.open).filter(|l| self.running && self.example.is_none() && !l.text.trim().is_empty())
    }

    fn read_messages(&mut self, cx: &mut Context<Self>) {
        if self.open.is_empty() || self.example.is_some() {
            return;
        }
        let (open, after) = (self.open.clone(), self.messages.iter().map(|m| m.n).max().unwrap_or(0));
        let asked = open.clone();
        self.ask(cx, move |api| api.messages(&asked, after), move |s, got, cx| {
            // Something else was opened in the meantime.
            if s.open != open || s.example.is_some() {
                return;
            }
            for m in s.fail(got).unwrap_or_default() {
                if s.messages.iter().any(|o| o.n == m.n) {
                    continue;
                }
                if m.role == "user" {
                    s.sending = None;
                }
                if m.role == "assistant" && s.lives.get(&open).is_some_and(|l| l.step <= m.step) {
                    s.lives.remove(&open);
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
            c.added = self.world.projects.iter().any(|p| p.name == c.name);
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

    /// Repositories that are on no card and in no project.
    pub fn left_out(&self) -> Vec<Folder> {
        let used: HashSet<&String> = self.cards.iter().flat_map(|c| &c.folders).chain(self.world.projects.iter().flat_map(|p| &p.folders)).collect();
        self.folders.iter().flatten().filter(|f| !used.contains(&f.path) && !used.contains(&f.name)).cloned().collect()
    }

    pub fn send(&mut self, text: String, cx: &mut Context<Self>) {
        let text = text.trim().to_string();
        if text.is_empty() || self.sending.is_some() || self.example.is_some() {
            return;
        }
        self.problem.clear();
        self.sending = Some(text.clone());
        self.running = true;
        cx.emit(Told::Chat);
        cx.notify();
        let (open, title) = (self.open.clone(), if self.first { "Setting up" } else { "" });
        let to = open.clone();
        self.ask(
            cx,
            move |api| {
                let to = if to.is_empty() { api.new_chat(title)?.id } else { to };
                Ok((to.clone(), api.send(&to, &text)))
            },
            move |s, got, cx| {
                if s.open != open || s.sending.is_none() {
                    return; // the person went on to something else
                }
                let sent = got.and_then(|(to, sent)| {
                    s.open = to;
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
        let open = self.open.clone();
        self.ask(cx, move |api| api.stop(&open), |s, got, _| {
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
                            s.world.put_project(p);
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
