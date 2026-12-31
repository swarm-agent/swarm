//! What the app knows of the Swarm on one computer, and what it can do there. There is one of
//! these for each computer, and none knows of the others; `computers.rs` has all of them.

use std::collections::{BTreeMap, HashMap, HashSet};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use futures::StreamExt;
use futures::channel::{mpsc::unbounded, oneshot};
use gpui::{Context, EventEmitter, Task};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};

use crate::dropped::{Dropped, are};
use crate::home::sides::{Panel, Side};
use crate::here::{Found, Look as Seek};
use crate::learned::Learning;
use crate::look::{KeptStyle, Style};
use crate::mcp::Connected;
use crate::place::Place;
use crate::providers::Connecting;
use crate::remote::{Home, Line, Remote};
use crate::swarm::*;
use crate::theme::hex;
use crate::world::{HOUR, Hour, OLD, World, clock};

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
    /// When Git last did something there, if that is known.
    #[serde(skip)]
    pub used: i64,
    #[serde(skip)]
    pub error: String,
}

/// What the thread was called in which somebody set Swarm up, when that was a conversation.
const SETTING_UP: &str = "Setting up";

/// The step that is being written now.
#[derive(Default)]
pub struct Live {
    pub step: i64,
    attempt: i64,
    pub text: String,
}

/// A theme that the person made. Its colors are "#rrggbb", and all others follow from them, see theme.rs.
#[derive(Clone, Debug, Default, PartialEq, Deserialize, Serialize)]
#[serde(default)]
pub struct Own {
    pub id: String,
    pub name: String,
    pub bg: String,
    pub text: String,
    pub accent: String,
}

/// How many of them there can be, and how many letters a name can have.
pub const OWN: usize = 20;
pub const OWN_NAME: usize = 24;

/// How the window looks. The app keeps it, so it is the same whatever computer is open. The first three Swarm keeps too, see look.rs.
#[derive(Clone, Default, PartialEq, Deserialize, Serialize)]
#[serde(default)]
pub struct Look {
    /// The ID of a theme; empty for the usual one.
    pub theme: String,
    /// "lato" or "jetbrains"; empty for the one that the theme has.
    pub font: String,
    /// The themes that the person made.
    pub own: Vec<Own>,
    /// The threads are folded away, and the agents.
    pub no_left: bool,
    pub no_right: bool,
    pub threads: Panel,
    pub agents: Panel,
    /// How wide that one is while it shows a file. 0 is the usual width.
    pub file: f32,
    /// All threads are listed at the left, and not only what waits and what works.
    pub list: bool,
    /// Before that the left side was this wide with "Only the companion", which was a choice. Only read, in `fits`.
    #[serde(skip_serializing)]
    only: bool,
    #[serde(skip_serializing)]
    slim: f32,
    /// The first start was skipped, so it does not come back.
    pub skipped: bool,
}

impl Look {
    /// Only themes that can be shown are kept. Who had only the companion keeps the width of that. What it showed is how the left side is for everybody now.
    pub fn fits(mut self) -> Look {
        if std::mem::take(&mut self.only) {
            self.threads.wide = if self.slim > 0. { self.slim } else { 220. };
        }
        self.own.retain_mut(|o| {
            o.name = o.name.trim().chars().take(OWN_NAME).collect();
            !o.id.is_empty() && !o.name.is_empty() && [&o.bg, &o.text, &o.accent].iter().all(|c| hex(c).is_some())
        });
        Look { slim: 0., ..self }
    }

    pub fn panel(&mut self, side: Side) -> &mut Panel {
        match side {
            Side::Threads => &mut self.threads,
            Side::Agents => &mut self.agents,
        }
    }
}

/// Who a model is chosen for.
#[derive(Clone, Copy, PartialEq)]
pub enum Role {
    Orchestrator,
    Agents,
}

impl Role {
    pub fn key(self) -> &'static str {
        match self {
            Role::Orchestrator => "orchestrator",
            Role::Agents => "tasks",
        }
    }
}

/// Where a choice goes.
#[derive(Clone, PartialEq)]
pub enum ModelFor {
    Setting(Role),
    Lead(String),
    NextAgents(String),
    Agent(String),
    /// It alone: new threads keep theirs.
    Companion(String),
}

impl ModelFor {
    pub fn role(&self) -> Role {
        match self {
            Self::Setting(role) => *role,
            Self::Lead(_) | Self::Companion(_) => Role::Orchestrator,
            Self::NextAgents(_) | Self::Agent(_) => Role::Agents,
        }
    }

    fn session(&self) -> Option<&str> {
        match self {
            Self::Lead(id) | Self::Agent(id) | Self::Companion(id) if !id.is_empty() => Some(id),
            _ => None,
        }
    }

    fn setting(&self) -> Option<&'static str> {
        (!matches!(self, Self::Agent(_) | Self::Companion(_))).then(|| self.role().key())
    }
}

/// An answer to a question that Swarm did not confirm. Sent again it has the same key, so it counts once.
pub struct Answer {
    body: Value,
    pub said: String,
    /// Why it did not arrive or was not taken. Empty while it is on its way.
    pub wrong: String,
}

/// What leads to Swarm, and ends when it is dropped.
enum Way {
    Here(Daemon),
    There(Remote),
}

/// Who began the last turn of the companion. What it does by itself is not shown until it is known whether that is for
/// the person.
#[derive(Clone, Copy)]
pub struct Turn {
    pub woken: bool,
    over: bool,
}

impl Turn {
    const NONE: Turn = Turn { woken: false, over: true };

    /// The next message.
    fn goes_on(&mut self, m: &Message) {
        match m.role.as_str() {
            "user" => *self = Turn { woken: false, over: false },
            "update" if self.over => *self = Turn { woken: true, over: false },
            "assistant" if m.calls.is_empty() => self.over = true,
            _ => {}
        }
    }
}

/// A message that Swarm did not confirm. Sent again it has the same key, so it arrives once.
struct Unsent {
    open: String,
    /// The newest message there at that time.
    after: i64,
    text: String,
    files: Vec<Dropped>,
    key: String,
    /// The person has it back in the box. If not, they were somewhere else.
    told: bool,
    /// Something else was in the box, so it is shown above that.
    apart: bool,
}

pub struct Swarm {
    pub place: Place,
    way: Option<Way>,
    pub line: Line,
    home: Home,
    /// Looks for Swarm on this PC, or starts it.
    seek: Task<()>,
    /// Swarm on this PC is silent because it is being updated.
    pub updates: bool,
    /// What that found, until it is the way.
    found: Arc<Mutex<Option<Daemon>>>,
    /// What goes on by itself as soon as Swarm has answered once.
    watched: bool,
    unsent: Vec<Unsent>,
    /// Ends what still runs for an earlier start.
    pub stop: Arc<AtomicBool>,
    pub problem: String,
    /// Why something in the settings could not be changed.
    pub refused: String,
    /// Counts clicks on a release, and the answers to them.
    clicks: u32,
    /// Why a goal could not be changed.
    pub goal_problem: String,
    /// The character of the companion; an older Swarm has none. And why Swarm did not take one.
    pub designs: Option<Designs>,
    /// The person's answers to questions, by the ID of the question, until Swarm has them.
    pub answers: BTreeMap<String, Answer>,
    pub design_problem: Option<String>,
    /// How the app looks, as Swarm keeps it; an older one has none. And why it did not take one.
    pub look: Option<KeptStyle>,
    pub look_problem: Option<String>,
    /// What the companion learned about the person by itself.
    pub learning: Learning,
    /// The MCP servers that the person connected.
    pub mcp: Connected,
    /// A choice in the bar that Swarm said no to, and whether one is on its way.
    pub model_problem: String,
    pub changing_model: bool,
    pub providers: BTreeMap<String, Provider>,
    /// Who hears and who speaks, or why that is not known. None until it was asked.
    pub voices: Option<Result<Voices, String>>,
    /// How often that was asked, and which time this answer is from.
    pub voices_asked: (u64, u64),
    /// Only while trying things out: show the providers as if nobody had signed in.
    pub signed_out: bool,
    pub connecting: Connecting,
    /// For models that are paid for each use: dollars for a million tokens, read and written.
    pub prices: HashMap<String, (f64, f64)>,
    pub folders: Option<Vec<Folder>>,
    /// Whether it is known if there are projects.
    pub loaded: bool,
    world: World,
    settings: BTreeMap<String, Value>,
    /// Only while trying things out: an example of a busy day, shown instead of what is
    /// really there.
    pub example: Option<World>,
    /// The automation whose runs are shown, and they.
    pub runs: (String, Vec<Session>),
    /// Whether Swarm starts with the computer, once that is known.
    pub starts: Option<bool>,
    pub status: Status,
    /// Something was used since the totals were read.
    used: bool,
    /// The person wants to see the old threads.
    pub shows_old: bool,
    /// The archive is open, so all that is in it has to be there.
    pub shows_archive: bool,
    /// Whether Swarm would count the end of a first start here, once that was asked.
    pub counts: bool,
    /// The thread or agent that is open. Empty while the companion is not known, and on the first start.
    pub open: String,
    /// What was open before an example was shown.
    before: String,
    pub running: bool,
    /// Without a gap up to the newest one that is known. The older ones come when the person scrolls up to them.
    pub messages: Vec<Message>,
    /// Where the open one was compacted, the first one first.
    pub shortened: Vec<Shortened>,
    /// Older ones are on their way.
    older: bool,
    /// The last ones of the companion while something else is open: they are there also if its computer does not answer.
    kept: Vec<Message>,
    /// What was sent and is not among the messages yet.
    pub sending: Option<String>,
    /// Those that go with it.
    pub sending_files: Vec<Dropped>,
    /// The thread in voice mode, also while another one is open, and the newest message that is read there.
    pub voiced: Option<(String, i64)>,
    /// Of the companion, as far as it is known, and as far as it was read for voice mode.
    pub turn: Turn,
    voiced_turn: Turn,
    lives: HashMap<String, Live>,
    /// Of the open one: text of earlier steps whose messages were not read yet.
    written: Vec<Live>,
    pub cards: Vec<Card>,
    cards_from: String,
    pub adding: bool,
    /// What agents and chats made, once somebody looked.
    pub files: crate::files::Shelf,
    /// Which Chromes are connected there.
    pub chromes: crate::chrome::Chromes,
    /// Those that were made in what is open, and the one that is shown beside it.
    pub made: crate::beside::Made,
    pub beside: Option<crate::beside::Beside>,
}

/// Where the look was kept before.
/// The setting with the provider in use.
const IN_USE: &str = "provider";
const LOOK: &str = "app";
/// Before the ID of a thread: whether the person pinned it.
const PINNED: &str = "pinned:";
/// The same for whether it is in the archive. If it was taken out it is false.
const ARCHIVED: &str = "archived:";

pub enum Told {
    /// The person opened something or said something, and wants to see the end of it.
    End,
    /// All cards that were on are projects now.
    Added,
    /// This may not have arrived.
    Unsent(String, Vec<Dropped>),
    /// It had arrived.
    Arrived(String, Vec<Dropped>),
    /// A message for the thread `from` is in the thread `to`, with this number and the step that answers it, or it is not.
    Sent { from: String, to: String, n: Option<(i64, i64)> },
    /// Nobody answers in this thread any more, or it could not be stopped.
    Stopped(String),
    /// An answer in the thread in voice mode, by its step. It can still grow.
    Writes { step: i64, text: String, whole: bool },
    /// The companion says this by itself, in voice mode.
    News(String),
    /// The companion wants to see this design.
    Draw(Drawing),
}

impl EventEmitter<Told> for Swarm {}
impl EventEmitter<crate::attached::Filed> for Swarm {}

fn take(found: &Mutex<Option<Daemon>>) -> Option<Daemon> {
    found.lock().unwrap_or_else(|e| e.into_inner()).take()
}

pub fn now() -> i64 {
    SystemTime::now().duration_since(UNIX_EPOCH).map(|d| d.as_millis() as i64).unwrap_or(0)
}

impl Swarm {
    pub fn new(place: Place, cx: &mut Context<Self>) -> Swarm {
        let mut s = Swarm::at(place);
        s.start(cx);
        s
    }

    /// A made-up computer. Nothing leads to it.
    pub fn made_up(place: Place, world: World) -> Swarm {
        Swarm { line: Line::Up(Home::default()), loaded: true, example: Some(world), ..Swarm::at(place) }
    }

    fn at(place: Place) -> Swarm {
        Swarm {
            home: Home { folder: place.home.clone().or_else(std::env::home_dir).unwrap_or_default(), ahead: 0 },
            place,
            way: None,
            seek: Task::ready(()),
            updates: false,
            found: Default::default(),
            watched: false,
            line: Line::Connecting,
            unsent: vec![],
            stop: Default::default(),
            problem: String::new(),
            refused: String::new(),
            clicks: 0,
            goal_problem: String::new(),
            designs: None,
            answers: BTreeMap::new(),
            design_problem: None,
            look: None,
            look_problem: None,
            model_problem: String::new(),
            changing_model: false,
            providers: Default::default(),
            voices: None,
            voices_asked: (0, 0),
            learning: Learning::default(),
            mcp: Connected::default(),
            signed_out: false,
            connecting: Connecting::default(),
            prices: Default::default(),
            folders: None,
            loaded: false,
            world: World::default(),
            settings: Default::default(),
            example: None,
            used: true,
            runs: Default::default(),
            starts: None,
            shows_old: false,
            shows_archive: false,
            status: Default::default(),
            counts: false,
            open: String::new(),
            before: String::new(),
            running: false,
            shortened: vec![],
            messages: vec![],
            older: false,
            kept: vec![],
            sending: None,
            sending_files: vec![],
            voiced: None,
            turn: Turn::NONE,
            voiced_turn: Turn::NONE,
            lives: Default::default(),
            written: vec![],
            cards: vec![],
            cards_from: String::new(),
            adding: false,
            files: Default::default(),
            chromes: Default::default(),
            made: Default::default(),
            beside: None,
        }
    }

    /// Only while trying things out: everything from the beginning, with an empty Swarm.
    pub fn restart(&mut self, cx: &mut Context<Self>) {
        let old = self.end();
        cx.background_executor().spawn(async move { drop(old) }).detach();
        *self = Swarm { signed_out: self.signed_out, ..Swarm::new(self.place.clone(), cx) };
        cx.notify();
    }

    /// Nothing comes from here any more. The way there ends when what this returns is dropped,
    /// which can take a moment, and a Swarm to try things out ends with it.
    pub fn end(&mut self) -> impl Send + use<> {
        self.stop.store(true, Ordering::Relaxed);
        (self.connecting.signing, self.mcp.signing) = (None, None);
        (self.seek, self.line) = (Task::ready(()), Line::Connecting);
        (self.way.take(), take(&self.found))
    }

    fn start(&mut self, cx: &mut Context<Self>) {
        match self.place.server.clone() {
            Some(host) => self.connect(host, cx),
            None => self.start_here(self.place.starts, cx),
        }
    }

    /// Leads to a server, and stays with it: the way there comes back by itself.
    fn connect(&mut self, host: String, cx: &mut Context<Self>) {
        let (tell, mut lines) = unbounded();
        self.way = self.place.ways.clone().map(|ways| Way::There(Remote::open(host, ways, tell)));
        let stop = self.stop.clone();
        cx.spawn(async move |this, cx| {
            while let Some(line) = lines.next().await {
                let go_on = this.update(cx, |s, cx| {
                    if stop.load(Ordering::Relaxed) {
                        return false;
                    }
                    match line {
                        Line::Up(home) => s.up(home, cx),
                        line => s.turn(line),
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

    /// Swarm answers.
    fn up(&mut self, home: Home, cx: &mut Context<Self>) {
        (self.home, self.line, self.updates) = (home.clone(), Line::Up(home), false);
        if !self.loaded {
            self.load(cx);
        }
        if !std::mem::replace(&mut self.watched, true) {
            self.watch_providers(cx);
            self.ask(cx, |api| api.prices(), |s, got, _| s.prices = got.unwrap_or_default());
            self.watch_use(cx);
        }
    }

    fn turn(&mut self, line: Line) {
        // That it is lost is said once, and not for each thing that was asked then.
        if (matches!(line, Line::Lost(_) | Line::Off) || self.place.server.is_none()) && [SILENT, CUT].contains(&self.problem.as_str()) {
            self.problem.clear();
        }
        self.line = line;
    }

    /// Whether Swarm answers, as far as the app knows.
    pub fn is_up(&self) -> bool {
        matches!(self.line, Line::Up(_))
    }

    /// Why there is nothing to see, or nothing new.
    pub fn trouble(&self) -> Option<String> {
        match &self.line {
            Line::Lost(why) => Some(why.clone()),
            Line::Off => Some("Swarm is not running on this PC.".into()),
            _ if !self.loaded && !self.problem.is_empty() => Some(self.problem.clone()),
            _ => None,
        }
    }

    /// What it waits for, while it neither answers nor is lost.
    pub fn awaits(&self) -> String {
        match () {
            _ if self.place.server.is_some() => format!("Connecting to {}", self.place.name()),
            _ if self.updates => "Swarm on this PC is being updated".into(),
            _ if self.loaded && !self.place.starts => "Waiting for Swarm on this PC".into(),
            _ => "Starting Swarm".into(),
        }
    }

    /// It should answer and does not. That no Swarm runs on this PC can be meant so, if there never was one.
    pub fn is_missed(&self) -> bool {
        self.trouble().is_some() && (self.line != Line::Off || self.loaded || self.place.own)
    }

    /// Tries again to reach Swarm, at once. On this PC it is started if it does not run.
    pub fn again(&mut self, cx: &mut Context<Self>) {
        self.problem.clear();
        self.line = Line::Connecting;
        match &self.way {
            Some(Way::There(r)) => r.again(),
            _ => {
                self.place.starts = true;
                self.start(cx);
            }
        }
        cx.notify();
    }

    /// Finds Swarm on this PC. If it is gone it is started once, if `may` says so. From then on it is only looked for, as
    /// somebody else can start it.
    fn start_here(&mut self, mut may: bool, cx: &mut Context<Self>) {
        let mut place = self.place.clone();
        if place.trial {
            place.dir = place.dir.join(format!("{}-{}", std::process::id(), now()));
        }
        let mut seek = Seek::new(&place.dir);
        self.seek = cx.spawn(async move |this, cx| {
            loop {
                let at = place.clone();
                let Ok(to) = this.read_with(cx, |s, _| s.found.clone()) else { return };
                let got;
                (seek, got) = cx
                    .background_executor()
                    .spawn(async move {
                        let got = seek.find(&at, may).map(|found| match found {
                            Found::Up(d) => {
                                *to.lock().unwrap_or_else(|e| e.into_inner()) = Some(d);
                                None
                            }
                            Found::Comes(updates) => Some((Line::Connecting, updates)),
                            Found::Gone => Some((Line::Off, false)),
                        });
                        // The app ended meanwhile, and may have looked there too early.
                        if Held::is_over() {
                            drop(take(&to));
                        }
                        (seek, got)
                    })
                    .await;
                let (line, updates) = match got {
                    Ok(None) => break,
                    Ok(Some(now)) => now,
                    Err(why) => {
                        may = false;
                        (Line::Lost(why), false)
                    }
                };
                let soon = line == Line::Connecting;
                let on = this.update(cx, |s, cx| {
                    // Why it did not start stays in sight.
                    let known = line == Line::Off && matches!(s.line, Line::Lost(_));
                    if !known && (s.line != line || s.updates != updates) {
                        s.updates = updates;
                        s.turn(line);
                        cx.notify();
                    }
                });
                if on.is_err() || place.trial {
                    return;
                }
                cx.background_executor().timer(Duration::from_millis(if soon { 300 } else { 1000 })).await;
            }
            let _ = this.update(cx, |s, cx| {
                s.way = take(&s.found).map(Way::Here);
                s.up(s.home.clone(), cx);
                cx.notify();
            });
        });
    }

    pub fn api(&self) -> Option<Api> {
        self.way.as_ref().map(|w| match w {
            Way::Here(d) => d.api.clone(),
            Way::There(r) => r.api.clone(),
        })
    }

    /// Asks Swarm for something away from the window, then uses the answer in it.
    fn ask<T: Send + 'static>(&mut self, cx: &mut Context<Self>, ask: impl FnOnce(Api) -> Result<T, String> + Send + 'static, then: impl FnOnce(&mut Self, Result<T, String>, &mut Context<Self>) + 'static) {
        self.asked(cx, ask, then).detach();
    }

    /// The same, for who waits until it is done.
    pub fn asked<T: Send + 'static>(&mut self, cx: &mut Context<Self>, ask: impl FnOnce(Api) -> Result<T, String> + Send + 'static, then: impl FnOnce(&mut Self, Result<T, String>, &mut Context<Self>) + 'static) -> Task<()> {
        let Some(api) = self.api() else { return Task::ready(()) };
        let stop = self.stop.clone();
        // On a thread of its own: computers that do not answer must not keep the others waiting.
        let (done, got) = oneshot::channel();
        std::thread::spawn(move || done.send(ask(api)));
        cx.spawn(async move |this, cx| {
            let Ok(got) = got.await else { return };
            let _ = this.update(cx, |s, cx| {
                if !stop.load(Ordering::Relaxed) {
                    then(s, got, cx);
                    cx.notify();
                }
            });
        })
    }

    fn fail<T>(&mut self, got: Result<T, String>) -> Option<T> {
        match got {
            Ok(v) => Some(v),
            Err(e) => {
                if !matches!(self.line, Line::Lost(_) | Line::Off) && (self.is_up() || self.place.server.is_some()) {
                    self.problem = e;
                }
                None
            }
        }
    }

    /// What there is to see: what is really there, or the example.
    pub fn world(&self) -> &World {
        self.example.as_ref().unwrap_or(&self.world)
    }

    fn load(&mut self, cx: &mut Context<Self>) {
        self.ask(cx, |api| api.all(), |s, got, cx| {
            let Some(All { sessions, seq, projects, settings, automations, now, goals, questions, designs, look }) = s.fail(got) else { return };
            s.settings.extend(settings.into_iter().map(|x| (x.key, x.value)));
            (s.world.projects, s.world.automations, s.world.sessions) = (projects, automations, sessions);
            s.companion(now, cx);
            s.world.goals = goals;
            s.world.questions = questions;
            s.designs = designs;
            s.look = look;
            s.look_for_threads(cx);
            s.look_for_old(cx);
            s.world.sort_automations();
            s.loaded = true;
            s.follow(seq, cx);
            s.files_again(cx);
            s.look_at_agents(cx);
            s.learned_changed(cx);
            s.look_at_mcp(cx);
        });
        self.ask(cx, |api| api.folders(), |s, got, _| s.folders = s.fail(got));
    }

    /// Opens a thread or an agent. Nothing is open while the companion is not known, and on the first start.
    pub fn open(&mut self, id: &str, cx: &mut Context<Self>) {
        self.go_to(id, cx);
        if let Some(x) = self.world.companion().filter(|x| x.id == id) {
            // The first message of a thread that never began: nothing leads back to that.
            for u in self.unsent.iter_mut().filter(|u| u.open.is_empty()) {
                (u.open, u.after) = (id.to_string(), x.messages);
            }
        }
        for u in self.unsent.iter_mut().filter(|u| u.open == id && !u.told) {
            u.told = true;
            cx.emit(Told::Unsent(u.text.clone(), u.files.clone()));
        }
    }

    /// What may not have arrived could not go back into the box, as something else is there.
    pub fn lies_apart(&mut self, text: &str) {
        self.unsent.iter_mut().filter(|u| u.open == self.open && u.text == text).for_each(|u| u.apart = true);
    }

    /// Those of the open one.
    pub fn apart(&self) -> impl Iterator<Item = (&str, &[Dropped])> {
        self.unsent.iter().filter(|u| u.apart && u.open == self.open).map(|u| (u.text.as_str(), &u.files[..]))
    }

    /// The person is on another computer, and gets it when they are here again.
    pub fn untold(&mut self, text: &str) {
        self.unsent.iter_mut().rev().find(|u| u.text == text).into_iter().for_each(|u| u.told = false); // the newest
    }

    /// The person goes on to another computer.
    pub fn leave(&mut self, cx: &mut Context<Self>) {
        self.go_to("", cx);
    }

    fn go_to(&mut self, id: &str, cx: &mut Context<Self>) {
        if self.example.is_none() && !self.messages.is_empty() && self.is_companion(&self.open) {
            self.kept = std::mem::take(&mut self.messages);
            self.kept.sort_by_key(|m| m.n);
            let mut last = self.kept.split_off(self.kept.len().saturating_sub(PAGE as usize));
            // Without a good place to begin all of them stay.
            if self.kept.is_empty() || begin_whole(&mut last, true) {
                self.kept = last;
            } else {
                self.kept.append(&mut last);
            }
        }
        self.open = id.to_string();
        self.model_problem.clear();
        self.goal_problem.clear();
        self.running = self.world().session(id).is_some_and(|s| s.runs());
        self.problem = self.world().session(id).map(|s| s.problem()).unwrap_or_default();
        (self.messages, self.shortened, self.written, self.sending) = (vec![], vec![], vec![], None);
        self.older = false;
        if self.is_companion(id) {
            self.messages = self.kept.clone();
            self.messages.sort_by_key(|m| (m.step, m.n));
        }
        (self.cards, self.cards_from) = (vec![], String::new());
        if self.example.is_some() {
            self.messages = self.world().session(id).map(|s| crate::example::messages(self.world(), s)).unwrap_or_default();
        }
        self.read_messages(cx);
        self.read_shortened(cx);
        self.look_at_made(cx);
        cx.emit(Told::End);
        cx.notify();
    }

    /// Something is open, and what was said in it is not there yet.
    pub fn is_opening(&self) -> bool {
        !self.open.is_empty() && self.messages.is_empty() && self.problem.is_empty() && !self.is_unused()
    }

    /// Nothing was said to the companion yet, and that is open.
    pub fn is_unused(&self) -> bool {
        self.messages.is_empty() && self.sending.is_none() && self.world().session(&self.open).is_some_and(|x| x.is_companion() && x.messages == 0)
    }

    pub fn show_example(&mut self, world: Option<World>, cx: &mut Context<Self>) {
        if world.is_some() {
            self.before = std::mem::take(&mut self.open);
            self.example = world;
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
                    let mut asked = vec![
                        s.asked(cx, |api| api.machine(), |s, got, _| s.world.machine = got.ok()),
                        // Swarm does not say by itself when this changes.
                        s.asked(cx, |api| api.now(), |s, got, _| s.world.held = got.map(|n| n.held).unwrap_or_default()),
                        s.look_at_status(cx),
                    ];
                    // Nor when something holds the companion back from learning.
                    if s.learning.shown && !s.learning.is_too_old() {
                        asked.push(s.look_at_learned(cx));
                    }
                    if s.wants_chromes() {
                        asked.push(s.look_at_chromes(cx));
                    }
                    if !std::mem::take(&mut s.used) {
                        return asked;
                    }
                    let (at, midnight) = (now(), clock(now()).1);
                    let ask = move |api: Api| Ok((api.usage(midnight, "")?, api.usage(at - 23 * HOUR, "hour")?, api.usage(at - 30 * 24 * HOUR, "project,kind")?, api.usage(at - 30 * 24 * HOUR, "automation")?, api.usage(0, "chat")?));
                    asked.push(s.asked(cx, ask, move |s, got, _| {
                        let Ok((today, hours, month, automated, chats)) = got else {
                            s.used = true;
                            return;
                        };
                        s.world.spent = chats.into_iter().map(|u| (u.group.get("chat").cloned().unwrap_or_default(), u.cost_nanos)).collect();
                        s.world.automated = automated;
                        s.world.month = month;
                        s.world.today = today.into_iter().next().unwrap_or_default();
                        let hour = |i: i64| {
                            // Swarm calls the hour as the clock there does.
                            let (name, there) = (clock(at - i * HOUR).0, clock(at - i * HOUR + s.home.ahead).0);
                            let used = hours.iter().find(|u| u.group.get("hour") == Some(&there)).cloned().unwrap_or_default();
                            Hour { name: name[11..].to_string(), used }
                        };
                        let hours = (0..24).rev().map(hour).collect();
                        s.world.hours = hours;
                    }));
                    asked
                });
                // Not the next time before this is there: a server can be slow.
                match asked {
                    Ok(asked) => futures::future::join_all(asked).await,
                    Err(_) => return,
                };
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
        std::thread::spawn(move || api.follow(seq, crate::design::DRAWS, stop, to));
        cx.spawn(async move |this, cx| {
            while let Some(n) = news.next().await {
                let go_on = this.update(cx, |s, cx| {
                    if same.load(Ordering::Relaxed) {
                        return false;
                    }
                    match n {
                        News::Frame(f) => s.apply(f, cx),
                        News::Lost if !s.is_up() || s.place.trial => {}
                        // The person may have ended it, so nobody but they start it.
                        News::Lost if s.place.server.is_none() => {
                            s.place.starts = false;
                            s.start_here(false, cx)
                        }
                        News::Lost => s.turn(Line::Lost(format!("Swarm on {} does not answer.", s.place.name()))),
                        News::Reload(got) => {
                            if !s.is_up() {
                                s.line = Line::Up(s.home.clone());
                            }
                            s.reload(got, cx)
                        }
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

    fn reload(&mut self, got: Result<All, String>, cx: &mut Context<Self>) {
        let Some(All { sessions, projects, settings, automations, now, goals, questions, designs, look, .. }) = self.fail(got) else { return };
        // What went wrong while the way was lost is over.
        self.problem.clear();
        self.refused.clear();
        self.learning.again();
        self.learned_changed(cx);
        self.look_at_mcp(cx);
        self.settings.extend(settings.into_iter().map(|x| (x.key, x.value)));
        (self.world.projects, self.world.automations, self.used) = (projects, automations, true);
        self.world.sort_automations();
        for x in sessions {
            self.session(x);
        }
        self.companion(now, cx);
        self.goal_problem.clear();
        if goals.is_some() {
            self.world.goals = goals;
        }
        self.world.questions = questions;
        if designs.is_some() {
            self.designs = designs;
        }
        if look.is_some() {
            self.look = look;
        }
        self.look_for_threads(cx);
        self.look_for_old(cx);
        self.read_messages(cx);
        self.read_shortened(cx);
        self.read_voiced(cx);
        self.files_again(cx);
    }

    fn companion(&mut self, now: Option<Now>, cx: &mut Context<Self>) {
        let Some(Now { session, name, held, counts }) = now else { return };
        (self.world.counts, self.world.held, self.world.names) = (counts, held, name.is_some());
        self.turn = Turn::NONE;
        if session.runs() {
            // Who began this turn is in its last messages.
            self.turn = Turn { woken: true, over: false };
            let (id, after) = (session.id.clone(), (session.messages - 60).max(0));
            self.ask(cx, move |api| api.messages(&id, after), |s, got, _| {
                let by = got.unwrap_or_default().into_iter().rev().find(|m| ["user", "update"].contains(&m.role.as_str()));
                if !s.turn.over && let Some(m) = by {
                    s.turn.woken = m.role == "update";
                }
            });
        }
        self.session(session);
    }

    /// The companion works by itself: nobody asked it.
    pub fn is_woken(&self) -> bool {
        self.turn.woken && self.world().companion().is_some_and(Session::runs)
    }

    /// What of the companion that is open is not for the person, or nobody knows yet, by the numbers of the messages.
    pub fn hidden(&self) -> HashSet<i64> {
        let mut all = HashSet::new();
        let Some(x) = self.world().session(&self.open).filter(|x| x.is_companion()) else { return all };
        let mut turn: Vec<&Message> = vec![];
        let woken = |turn: &[&Message]| turn.first().is_some_and(|m| m.role == "update");
        for m in &self.messages {
            turn.push(m);
            if m.role == "assistant" && m.calls.is_empty() {
                if m.quiet && woken(&turn) {
                    all.extend(turn.iter().filter(|m| m.role != "user").map(|m| m.n));
                }
                turn.clear();
            }
        }
        let read = self.messages.iter().map(|m| m.n).max().unwrap_or(0);
        if woken(&turn) && (x.runs() || x.messages > read) {
            all.extend(turn.iter().take_while(|m| m.role != "user").map(|m| m.n));
        }
        all
    }

    /// The stream only tells what changes from now on. What the agents do already is in
    /// their last messages.
    fn look_at_agents(&mut self, cx: &mut Context<Self>) {
        let running: Vec<(String, i64)> = self.world.sessions.iter().filter(|s| s.is_agent() && s.runs()).map(|s| (s.id.clone(), s.messages)).collect();
        let look = move |api: Api| {
            let last = |(id, n): (String, i64)| {
                let calls = api.messages(&id, (n - 6).max(0)).ok()?.into_iter().rev().find(|m| m.role == "assistant")?.calls;
                Some((id, crate::chat::did(&calls, false).pop()?))
            };
            Ok(running.into_iter().filter_map(last).collect::<Vec<_>>())
        };
        self.ask(cx, look, |s, got, _| {
            for (id, line) in got.unwrap_or_default() {
                if s.world.session(&id).is_some_and(|x| x.runs()) {
                    s.world.doing.entry(id).or_insert(line);
                }
            }
        });
    }

    fn session(&mut self, x: Session) {
        let working = x.runs();
        if x.is_companion() && !working && self.world.companion().is_some_and(Session::runs) {
            self.turn.over = true; // also if it was stopped
        }
        // The text of the open one stays until its message is there.
        if !working && x.id != self.open {
            self.lives.remove(&x.id);
        }
        if x.id == self.open && self.example.is_none() {
            self.running = working;
            if !working {
                self.problem = x.problem();
            }
        }
        self.world.put(x);
    }

    fn apply(&mut self, f: Frame, cx: &mut Context<Self>) {
        if let Some(d) = f.draw {
            cx.emit(Told::Draw(d));
        }
        let mut voiced = false;
        for d in f.text {
            if d.think {
                continue;
            }
            let mine = d.session == self.open;
            voiced |= self.voiced.as_ref().is_some_and(|(id, _)| *id == d.session && !(self.turn.woken && self.is_companion(id)));
            let l = self.lives.entry(d.session).or_default();
            if (d.step, d.attempt) != (l.step, l.attempt) {
                let old = std::mem::replace(l, Live { step: d.step, attempt: d.attempt, text: String::new() });
                if mine && old.step < d.step && !self.messages.iter().any(|m| m.role == "assistant" && m.step == old.step) {
                    self.written.push(old);
                }
            }
            // Text whose beginning is missing comes whole with the message.
            if l.text.is_char_boundary(d.off) {
                l.text.truncate(d.off);
                l.text.push_str(&d.text);
            }
        }
        if voiced && let Some(l) = self.voiced.as_ref().and_then(|(id, _)| self.lives.get(id)) {
            cx.emit(Told::Writes { step: l.step, text: l.text.clone(), whole: false });
        }
        for e in f.events {
            self.used |= e.step.is_some();
            if let Some(x) = e.session {
                let ended = x.id == self.open && !x.runs();
                // A task that goes to another chat takes its files along.
                let moved = self.world.session(&x.id).is_some_and(|o| o.is_agent() && o.chat != x.chat && [&o.chat, &x.chat].contains(&&self.open));
                self.session(x);
                if moved {
                    self.read_made(cx);
                }
                if ended {
                    self.read_messages(cx);
                }
            }
            if let Some(m) = e.shortened {
                self.mark_shortened(m);
            }
            if let Some(m) = e.message {
                if self.is_companion(&m.session) {
                    self.turn.goes_on(&m);
                }
                if let Some(line) = crate::chat::did(&m.calls, false).pop().filter(|_| m.role == "assistant") {
                    self.world.doing.insert(m.session.clone(), line);
                }
                if self.voiced.as_ref().is_some_and(|(id, _)| *id == m.session) {
                    self.read_voiced(cx);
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
            if let Some(a) = e.automation {
                let shown = self.runs.0 == a.id;
                self.world.put_automation(a);
                self.look_for_threads(cx);
                if shown {
                    self.read_runs(cx);
                }
            }
            if let Some(g) = e.goal {
                self.world.put_goal(g);
                self.look_for_threads(cx);
            }
            if let Some(q) = e.question {
                self.world.put_question(q);
                self.look_for_threads(cx);
            }
            if let (Some(d), Some(all)) = (e.design, &mut self.designs) {
                all.put_on(d);
            }
            if let Some(l) = e.look {
                self.look_is(KeptStyle { seq: e.seq, look: Some(l) });
            }
            if let Some(c) = e.counts {
                self.world.counts = c;
            }
            if let Some(x) = e.setting {
                if ["hear", "speak"].contains(&x.key.as_str()) {
                    self.look_at_voices(cx);
                }
                let place = x.key.starts_with(PINNED) || x.key.starts_with(ARCHIVED);
                self.settings.insert(x.key, x.value);
                if place {
                    self.look_for_threads(cx);
                    self.look_for_archived(cx);
                }
            }
            if e.learned {
                self.learned_changed(cx);
            }
            if e.mcp {
                self.look_at_mcp(cx);
            }
            if let Some(f) = e.file {
                self.file_changed(e.seq, f, cx);
            }
            if let Some(g) = e.gone {
                self.world.projects.retain(|p| g.kind != "project" || p.id != g.id);
                self.world.automations.retain(|a| g.kind != "automation" || a.id != g.id);
            }
        }
    }

    fn is_companion(&self, id: &str) -> bool {
        self.world().session(id).is_some_and(|x| x.is_companion())
    }

    /// What the open one is writing now, after what it wrote that is not among the messages yet.
    pub fn lives(&self) -> impl Iterator<Item = &Live> {
        self.written.iter().chain(self.lives.get(&self.open)).filter(|l| self.example.is_none() && !l.text.trim().is_empty() && !(self.turn.woken && self.is_companion(&self.open)))
    }

    /// A thread that is pinned, has an automation, asks something, is on a goal or has an agent that is not old can be too old
    /// to be among those that were loaded.
    fn look_for_threads(&mut self, cx: &mut Context<Self>) {
        let goals = self.world.goals.iter().flatten().flat_map(|g| &g.threads).map(|h| h.id.as_str());
        let automations = self.world.automations.iter().filter(|a| a.lives() && !a.chat.is_empty()).map(|a| a.chat.as_str());
        let pinned = self.settings.keys().filter_map(|k| k.strip_prefix(PINNED)).filter(|id| self.is_pinned(id));
        let asks = self.world.for_person().map(|q| q.thread.as_str());
        let missing: HashSet<String> = goals.chain(asks).chain(automations).chain(pinned).chain(self.world.awake()).filter(|id| !id.is_empty() && self.world.session(id).is_none()).map(str::to_string).collect();
        if missing.is_empty() {
            return;
        }
        self.ask(cx, move |api| Ok(missing.iter().filter_map(|id| api.session(id).ok()).collect::<Vec<_>>()), |s, got, _| {
            for x in got.unwrap_or_default() {
                s.put_missing(x);
            }
        });
    }

    /// What is there can be newer.
    pub fn put_missing(&mut self, x: Session) {
        if self.world.session(&x.id).is_none() {
            self.world.put(x);
        }
    }

    /// Among the newest sessions that were loaded are not all threads. The others come after them, so the start does not wait
    /// for it, and of the old ones only their IDs until the person wants to see them.
    fn look_for_old(&mut self, cx: &mut Context<Self>) {
        let since = if self.shows_old || self.shows_archive { 0 } else { now() - OLD };
        self.ask(cx, move |api| api.threads(since), |s, got, _| {
            if let Ok(all) = got {
                s.world.put_threads(all);
            }
        });
    }

    pub fn show_old(&mut self, yes: bool, cx: &mut Context<Self>) {
        self.shows_old = yes;
        if yes && !self.world.older.is_empty() {
            self.look_for_old(cx);
        }
    }

    pub fn show_archive(&mut self, yes: bool, cx: &mut Context<Self>) {
        self.shows_archive = yes;
        self.look_for_archived(cx);
    }

    /// Of an old thread in the archive only its ID can be there.
    fn look_for_archived(&mut self, cx: &mut Context<Self>) {
        if self.shows_archive && self.world.older.iter().any(|id| self.is_archived(id)) {
            self.look_for_old(cx);
        }
    }

    /// The thread that is open, also if it is one of its agents that is.
    pub fn open_thread(&self) -> &str {
        self.world().session(&self.open).filter(|x| x.is_agent()).map_or(&self.open, |x| &x.chat)
    }

    pub fn is_pinned(&self, thread: &str) -> bool {
        self.settings.get(&format!("{PINNED}{thread}")).is_some_and(|v| *v == true)
    }

    pub fn is_archived(&self, thread: &str) -> bool {
        self.settings.get(&format!("{ARCHIVED}{thread}")).is_some_and(|v| *v == true)
    }

    pub fn pin(&mut self, thread: &str, pinned: bool, cx: &mut Context<Self>) {
        self.put_thread(PINNED, thread, pinned, cx);
    }

    /// Only where it is shown: what works in it goes on.
    pub fn archive(&mut self, thread: &str, archived: bool, cx: &mut Context<Self>) {
        self.put_thread(ARCHIVED, thread, archived, cx);
    }

    /// The person writes in this thread or to one of its agents, so it is in the archive no more.
    fn wrote_in(&mut self, id: &str, cx: &mut Context<Self>) {
        let thread = self.world().session(id).filter(|x| x.is_agent()).map_or(id, |x| &x.chat).to_string();
        if self.is_archived(&thread) {
            self.archive(&thread, false, cx);
        }
    }

    /// Shown at once, and with the stream in every client. Each thread has a setting of its own, so that two clients take
    /// nothing from each other, and a Swarm that knows nothing of pins or the archive keeps them too.
    fn put_thread(&mut self, what: &str, thread: &str, yes: bool, cx: &mut Context<Self>) {
        let key = format!("{what}{thread}");
        let old = self.settings.insert(key.clone(), json!(yes));
        cx.notify();
        if self.example.is_some() {
            return;
        }
        let to = key.clone();
        self.ask(cx, move |api| api.set(&to, json!(yes)), move |s, got, _| {
            if let Err(why) = got {
                s.settings.insert(key, old.unwrap_or_default());
                s.problem = why;
            }
        });
    }

    /// Changes a goal, or without an ID makes a new one. It is done when Swarm has answered.
    pub fn set_goal(&mut self, id: Option<String>, body: Value, cx: &mut Context<Self>) -> Task<()> {
        self.goal_problem.clear();
        cx.notify();
        self.asked(cx, move |api| api.set_goal(id.as_deref(), body), |s, got, _| match got {
            Ok(g) => s.world.put_goal(g),
            Err(why) => s.goal_problem = why,
        })
    }

    /// The person's answer to a question: a choice, 1 or 2, or their own words with 0. It is gone here at once.
    pub fn answer_question(&mut self, id: &str, choice: usize, words: &str, cx: &mut Context<Self>) {
        let Some(q) = self.world().question(id) else { return };
        let said = choice.checked_sub(1).and_then(|i| q.choices.get(i).cloned()).unwrap_or_else(|| words.trim().to_string());
        let thread = q.thread.clone();
        if let Some(e) = &mut self.example {
            e.questions.iter_mut().flatten().filter(|q| q.id == id).for_each(|q| q.status = "answered".into());
            e.counts.waits = e.counts.waits.saturating_sub(1);
            return cx.notify();
        }
        let key = format!("app-{}-{}", std::process::id(), now());
        let body = if choice > 0 { json!({"key": key, "choice": choice}) } else { json!({"key": key, "text": said}) };
        self.answers.insert(id.to_string(), Answer { body, said, wrong: String::new() });
        if choice == 0 && self.open_thread() == thread {
            self.wrote_in(&thread, cx);
        }
        self.answer_again(id, cx);
    }

    /// The person answered it, and nothing went wrong with that until now.
    pub fn is_answering(&self, question: &str) -> bool {
        self.answers.get(question).is_some_and(|a| a.wrong.is_empty())
    }

    /// Sends what the person answered, also once more.
    pub fn answer_again(&mut self, id: &str, cx: &mut Context<Self>) {
        let Some(r) = self.answers.get_mut(id) else { return };
        r.wrong.clear();
        cx.notify();
        let (id, body) = (id.to_string(), r.body.clone());
        let asked = id.clone();
        self.ask(cx, move |api| api.reply(&asked, body), move |s, got, _| match got {
            Ok(q) => {
                s.answers.remove(&id);
                s.world.put_question(q);
            }
            Err(why) => {
                if let Some(r) = s.answers.get_mut(&id) {
                    r.wrong = why;
                }
            }
        });
    }

    /// The person does not want what is offered as the next step.
    pub fn put_away(&mut self, id: &str, cx: &mut Context<Self>) {
        if let Some(e) = &mut self.example {
            e.questions.iter_mut().flatten().filter(|q| q.id == id).for_each(|q| q.status = "withdrawn".into());
            return cx.notify();
        }
        let id = id.to_string();
        self.ask(cx, move |api| api.put_away(&id), |s, got, _| match got {
            Ok(q) => s.world.put_question(q),
            Err(why) => s.problem = why,
        });
    }

    /// Puts on a character for every client. It is done when Swarm has answered.
    pub fn wear(&mut self, body: Value, cx: &mut Context<Self>) -> Task<()> {
        self.design_problem = None;
        self.asked(cx, move |api| api.wear(body), |s, got, _| match got {
            Ok(d) => {
                if let Some(all) = &mut s.designs {
                    all.put_on(d);
                }
            }
            Err(why) => s.design_problem = Some(why),
        })
    }

    /// The answer to a request can come after the news of a later one.
    fn look_is(&mut self, l: KeptStyle) {
        if self.look.as_ref().is_none_or(|now| now.seq <= l.seq) {
            self.look = Some(l);
        }
    }

    /// How the app looks, for every client. It is done when Swarm has answered.
    pub fn keep_look(&mut self, look: Style, cx: &mut Context<Self>) -> Task<()> {
        self.look_problem = Some(CUT.into()); // until there is an answer
        self.asked(cx, move |api| api.keep_look(&look), |s, got, _| match got {
            Ok(l) => {
                s.look_is(l);
                s.look_problem = None;
            }
            Err(why) => s.look_problem = Some(why),
        })
    }

    /// The companion of this Swarm works again, in place of the one of another computer.
    pub fn work_again(&mut self, cx: &mut Context<Self>) {
        self.ask(cx, |api| api.work_again(), |s, got, _| match got {
            Err(why) if s.is_up() => s.problem = why,
            _ => {}
        });
    }

    /// The thread is the companion's again.
    pub fn give_back(&mut self, id: &str, cx: &mut Context<Self>) {
        let id = id.to_string();
        if let Some(e) = &mut self.example {
            if let Some(l) = e.sessions.iter_mut().find(|x| x.id == id).and_then(|x| x.lead.as_mut()) {
                (l.taken, l.stopped) = (0, false);
            }
            return cx.notify();
        }
        // What is different then comes with the stream.
        self.ask(cx, move |api| api.give_back(&id), |s, got: Result<Session, String>, _| match got {
            Ok(_) => {}
            Err(why) if s.is_up() => s.problem = why,
            Err(_) => {}
        });
    }

    /// Whether nobody did anything here yet but set it up, and its companion can be made.
    pub fn is_untouched(&self) -> bool {
        let w = self.world();
        let never = w.companion().is_some_and(|x| x.messages == 0) && w.older.is_empty() && w.threads().iter().all(|c| c.title == SETTING_UP);
        self.loaded && w.names && self.designs.is_some() && never
    }

    /// Calls the companion something else, here at once and with the stream in every client. It is done when Swarm has
    /// answered, and the old name is back if it did not take it.
    pub fn name_companion(&mut self, name: String, cx: &mut Context<Self>) -> Task<()> {
        let Some(x) = self.world.sessions.iter_mut().find(|x| x.is_companion()) else { return Task::ready(()) };
        let old = std::mem::replace(&mut x.title, name.clone());
        cx.notify();
        self.asked(cx, move |api| api.set("companion_name", json!(name)), move |s, got, _| {
            if let Err(why) = got {
                if let Some(x) = s.world.sessions.iter_mut().find(|x| x.is_companion()) {
                    x.title = old;
                }
                s.problem = why;
            }
        })
    }

    /// Shows the runs of an automation, or hides them if they are shown.
    pub fn show_runs(&mut self, id: &str, cx: &mut Context<Self>) {
        let id = if self.runs.0 == id { "" } else { id };
        self.runs = (id.to_string(), vec![]);
        self.read_runs(cx);
        cx.notify();
    }

    fn read_runs(&mut self, cx: &mut Context<Self>) {
        let id = self.runs.0.clone();
        if id.is_empty() || self.example.is_some() {
            return;
        }
        let asked = id.clone();
        self.ask(cx, move |api| api.runs(&asked), move |s, got, _| {
            if s.runs.0 == id {
                s.runs.1 = s.fail(got).unwrap_or_default();
                for r in &s.runs.1 { // an old one is not among those that were loaded
                    if s.world.session(&r.id).is_none() {
                        s.world.put(r.clone());
                    }
                }
            }
        });
    }

    /// Changes an automation. What Swarm answers comes with the stream; only a refusal
    /// is shown.
    pub fn automate(&mut self, cx: &mut Context<Self>, what: impl FnOnce(Api) -> Result<(), String> + Send + 'static) {
        self.refused.clear();
        if self.example.is_none() {
            self.ask(cx, what, |s, got, _| s.refused = got.err().unwrap_or_default());
        }
        cx.notify();
    }

    pub fn all_paused(&self) -> bool {
        self.settings.get("automations").is_some_and(|v| v["paused"] == true)
    }

    pub fn pause_all(&mut self, paused: bool, cx: &mut Context<Self>) {
        self.set("automations", json!({"paused": paused}), cx);
    }

    /// Reads whether Swarm starts with the computer, and changes it first if `to` says so.
    pub fn autostart(&mut self, to: Option<bool>, cx: &mut Context<Self>) {
        let dir = self.place.dir.clone();
        self.ask(cx, move |_| crate::swarm::autostart(&dir, to), |s, got, _| match got {
            Ok(on) => s.starts = Some(on),
            Err(e) => s.refused = e,
        });
    }

    fn read_messages(&mut self, cx: &mut Context<Self>) {
        if self.open.is_empty() || self.example.is_some() {
            return;
        }
        let (open, after) = (self.open.clone(), self.messages.iter().map(|m| m.n).max());
        let (asked, of_companion) = (open.clone(), self.is_companion(&open));
        let end = self.world.session(&open).map(|x| x.messages);
        let read = move |api: Api| match (after, end) {
            (Some(n), _) => api.messages(&asked, n),
            (None, Some(end)) => api.last_messages(&asked, end, true, of_companion),
            (None, None) => api.last_messages(&asked, api.session(&asked)?.messages, true, of_companion),
        };
        self.ask(cx, read, move |s, got, cx| {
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
                    if let Some(i) = s.unsent.iter().position(|u| u.open == open && u.after < m.n && u.text == m.text.trim() && u.files.len() == m.files.len()) {
                        let u = s.unsent.remove(i);
                        cx.emit(Told::Arrived(u.text, u.files));
                    }
                }
                if m.role == "assistant" {
                    s.written.retain(|l| l.step > m.step);
                    if s.lives.get(&open).is_some_and(|l| l.step <= m.step) {
                        s.lives.remove(&open);
                    }
                }
                s.messages.push(m);
            }
            s.messages.sort_by_key(|m| (m.step, m.n));
            // It ended and all is read: text that is left has no message.
            let read = s.messages.iter().map(|m| m.n).max().unwrap_or(0);
            if s.world.session(&open).is_some_and(|x| !x.runs() && x.messages <= read) {
                s.lives.remove(&open);
                s.written.clear();
            }
            s.find_cards();
        });
    }

    /// Swarm tells of new ones with the stream. An older one knows of none.
    fn read_shortened(&mut self, cx: &mut Context<Self>) {
        if self.open.is_empty() || self.example.is_some() {
            return;
        }
        let open = self.open.clone();
        self.ask(cx, move |api| api.shortened(&open), |s, got, _| {
            for m in got.unwrap_or_default() {
                s.mark_shortened(m);
            }
        });
    }

    fn mark_shortened(&mut self, m: Shortened) {
        if m.session == self.open && self.example.is_none() {
            self.shortened.retain(|o| o.step != m.step);
            self.shortened.push(m);
            self.shortened.sort_by_key(|m| m.step);
        }
    }

    /// The number of the first message that is there, if older ones are not.
    pub fn begins(&self) -> Option<i64> {
        self.messages.iter().map(|m| m.n).min().filter(|n| *n > 1 && self.example.is_none())
    }

    /// Reads those before the first one. If that fails it is tried again soon, while somebody is still there.
    pub fn read_older(&mut self, cx: &mut Context<Self>) {
        let Some(first) = self.begins().filter(|_| !self.older && self.is_up()) else { return };
        self.older = true;
        let (open, of_companion) = (self.open.clone(), self.is_companion(&self.open));
        let asked = open.clone();
        self.ask(cx, move |api| api.last_messages(&asked, first - 1, false, of_companion), move |s, got, cx| {
            if s.open != open || s.begins() != Some(first) {
                return;
            }
            if let Ok(more) = got {
                s.older = false;
                s.messages.extend(more);
                s.messages.sort_by_key(|m| (m.step, m.n));
                s.find_cards();
                return;
            }
            cx.spawn(async move |this, cx| {
                cx.background_executor().timer(Duration::from_secs(3)).await;
                let _ = this.update(cx, |s, cx| {
                    if s.open == open && s.begins() == Some(first) {
                        s.older = false;
                        cx.notify();
                    }
                });
            })
            .detach();
        });
    }

    /// Voice mode begins in this one, whose messages up to `n` are known.
    pub fn voice_in(&mut self, id: &str, n: i64) {
        (self.voiced, self.voiced_turn) = (Some((id.to_string(), n)), self.turn);
    }

    /// Reads what is new in the thread in voice mode, whatever is open.
    pub fn read_voiced(&mut self, cx: &mut Context<Self>) {
        let Some((id, after)) = self.voiced.clone().filter(|(id, _)| !id.is_empty()) else { return };
        let asked = id.clone();
        self.ask(cx, move |api| api.messages(&asked, after), move |s, got, cx| {
            for m in s.fail(got).unwrap_or_default() {
                let Some((now, n)) = &mut s.voiced else { return };
                if *now != id || m.n <= *n {
                    continue;
                }
                *n = m.n;
                s.voiced_turn.goes_on(&m);
                if s.voiced_turn.woken && s.is_companion(&id) {
                    if m.role == "assistant" && m.calls.is_empty() && !m.quiet {
                        cx.emit(Told::News(m.text));
                    }
                } else if m.role == "assistant" {
                    cx.emit(Told::Writes { step: m.step, text: m.text, whole: true });
                }
            }
        });
    }

    /// What is being written in a thread now, by its step.
    pub fn writes(&self, id: &str) -> Option<(i64, &str)> {
        self.lives.get(id).map(|l| (l.step, l.text.as_str()))
    }

    /// Whether nobody works in the thread in voice mode, and all that was said there, at least up to
    /// `least`, is read.
    pub fn voiced_rests(&self, least: i64) -> bool {
        self.voiced.as_ref().is_some_and(|(id, n)| *n >= least && self.world.session(id).is_none_or(|x| !x.runs() && x.messages == *n))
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

    fn setting<T: serde::de::DeserializeOwned + Default>(&self, key: &str) -> T {
        self.settings.get(key).and_then(|v| serde_json::from_value(v.clone()).ok()).unwrap_or_default()
    }

    /// Who reads aloud here, and with which voice.
    pub fn speaks_with(&self) -> Value {
        self.settings.get("speak").cloned().unwrap_or_default()
    }

    /// Shown at once; Swarm's own answer comes with the stream, also to other clients.
    fn set(&mut self, key: &'static str, value: Value, cx: &mut Context<Self>) {
        let old = self.settings.insert(key.to_string(), value.clone());
        self.refused.clear();
        cx.notify();
        self.ask(cx, move |api| api.set(key, value), move |s, got, _| {
            if let Err(e) = got {
                s.refused = e;
                s.settings.insert(key.to_string(), old.unwrap_or_default());
            }
        });
    }

    /// The look, from when Swarm kept it.
    pub fn old_look(&self) -> Option<Look> {
        self.settings.get(LOOK).and_then(|v| serde_json::from_value(v.clone()).ok())
    }

    /// The provider that new work goes to, as Swarm keeps it. Empty while there is none.
    pub fn in_use(&self) -> String {
        self.setting(IN_USE)
    }

    /// The person takes this one, with the models that it recommends in place of those that were
    /// chosen before. Swarm forgets these by itself.
    pub fn use_provider(&mut self, name: &str, cx: &mut Context<Self>) {
        let old = self.settings.clone();
        for key in ["orchestrator", "tasks", "checks"] {
            self.settings.remove(key);
        }
        self.settings.insert(IN_USE.into(), json!(name));
        self.refused.clear();
        (self.connecting.fresh, self.connecting.said) = (None, None);
        cx.notify();
        let (to, name) = (json!(name), name.to_string());
        self.ask(cx, move |api| api.set(IN_USE, to), move |s, got, _| {
            if let Err(why) = got {
                s.settings = old;
                s.connecting.said = Some((name, why));
            }
        });
    }

    pub fn recommended(&self, role: Role) -> Agent {
        self.providers.get(&self.in_use()).and_then(|p| p.recommended.get(role.key()).cloned()).unwrap_or_default()
    }

    /// Who works in this role, and why. Like in Swarm, agents follow an Orchestrator that
    /// was given another model, until they have one of their own.
    pub fn agent(&self, role: Role) -> (Agent, &'static str) {
        let (own, best): (Agent, Agent) = (self.setting(role.key()), self.recommended(role));
        if !own.model.is_empty() {
            let same = self.same_agent(&own, &best);
            return (own, if same { "Recommended" } else { "Your choice" });
        }
        if role == Role::Agents {
            let lead = self.agent(Role::Orchestrator).0;
            if !lead.model.is_empty() {
                return self.agents_of(lead);
            }
        }
        (best, "Recommended")
    }

    /// Like taskModel in the service: if nobody chose tasks, use the model of their
    /// thread, or the matching recommended pair, even on another provider.
    fn agents_of(&self, lead: Agent) -> (Agent, &'static str) {
        let pair = self.providers.values().find_map(|p| {
            p.recommended.get(Role::Orchestrator.key()).is_some_and(|best| self.same_agent(best, &lead)).then(|| p.recommended.get(Role::Agents.key())).flatten()
        });
        pair.map_or((lead, "Same as for threads"), |work| (work.clone(), "Recommended"))
    }

    pub fn composer_model(&self) -> ModelFor {
        match self.world().session(&self.open) {
            Some(x) if x.is_agent() => ModelFor::Agent(self.open.clone()),
            Some(x) if x.is_companion() => ModelFor::Companion(self.open.clone()),
            _ => ModelFor::Lead(self.open.clone()),
        }
    }

    pub fn chosen_model(&self, target: &ModelFor) -> Agent {
        // The threads of the example have no model of their own, nor has a companion that did nothing yet.
        let session = |id: &str| self.world().session(id).filter(|s| !s.model.is_empty());
        if let Some(s) = target.session().and_then(session) {
            return s.agent();
        }
        if let ModelFor::NextAgents(id) = target
            && let Some(s) = session(id)
        {
            let own: Agent = self.setting(Role::Agents.key());
            return if own.model.is_empty() { self.agents_of(s.agent()).0 } else { own };
        }
        self.agent(target.role()).0
    }

    pub fn model_unavailable(&self, model: &str) -> bool {
        !model.is_empty() && self.example.is_none() && (self.signed_out || self.provider_of(model).is_none_or(|p| !p.ready))
    }

    /// Its own companion is open, and rests because the one of another computer works here.
    pub fn is_resting(&self) -> bool {
        self.world().session(&self.open).is_some_and(|x| x.rests_for().is_some())
    }

    pub fn can_send(&self) -> bool {
        self.is_up() && !self.changing_model && !self.is_resting() && if let Some(s) = self.world().session(&self.open).filter(|s| !s.model.is_empty()) {
            !self.model_unavailable(&s.model)
        } else {
            self.is_ready()
        }
    }

    pub fn model(&self, id: &str) -> Option<&Model> {
        let all = || self.providers.values().flat_map(|p| &p.models);
        all().find(|m| m.id == id).or_else(|| all().find(|m| m.also.iter().any(|a| a == id)))
    }

    /// Whether two IDs are one model: the provider and the price are the same. Like Names in
    /// the service.
    pub fn same(&self, a: &str, b: &str) -> bool {
        let of = |id: &str| id.split('/').next().map(str::to_string);
        a == b || of(a) == of(b) && matches!((self.model(a), self.model(b)), (Some(x), Some(y)) if x.id == y.id || !x.price.is_empty() && x.price == y.price)
    }

    fn same_agent(&self, a: &Agent, b: &Agent) -> bool {
        a.effort == b.effort && self.same(&a.model, &b.model)
    }

    /// The provider of a model, which is the beginning of its ID.
    pub fn provider_of(&self, model: &str) -> Option<&Provider> {
        self.providers.get(model.split('/').next()?)
    }

    pub fn model_name(&self, id: &str) -> String {
        self.model(id).map_or(id.rsplit('/').next().unwrap_or(id).to_string(), |m| m.name.clone())
    }

    /// Keeps the thinking level if the model has it.
    pub fn choose_model(&mut self, target: &ModelFor, id: &str, cx: &mut Context<Self>) {
        let (now, best) = (self.chosen_model(target), self.recommended(target.role()));
        let has = |effort: &str| self.model(id).is_some_and(|m| m.efforts.iter().any(|e| e == effort));
        let effort = match () {
            _ if self.same(id, &now.model) => now.effort,
            _ if self.same(id, &best.model) => best.effort,
            _ if has(&now.effort) => now.effort,
            _ if has("medium") => "medium".into(),
            _ => String::new(),
        };
        self.change_model(target, Agent { model: id.into(), effort }, cx);
    }

    pub fn choose_effort(&mut self, target: &ModelFor, effort: &str, cx: &mut Context<Self>) {
        let model = self.chosen_model(target).model;
        self.change_model(target, Agent { model, effort: effort.into() }, cx);
    }

    fn change_model(&mut self, target: &ModelFor, to: Agent, cx: &mut Context<Self>) {
        if self.changing_model || !self.is_up() || self.example.is_some() || to.model.is_empty() {
            return;
        }
        let (session, setting) = (target.session().map(str::to_string), target.setting());
        let (old, old_setting) = (self.chosen_model(target), setting.and_then(|k| self.settings.get(k).cloned()));
        let (open, in_settings) = (self.open.clone(), matches!(target, ModelFor::Setting(_)));
        self.changing_model = true;
        self.model_problem.clear();
        self.refused.clear();
        cx.notify();
        // First ask about the live thread. If it is refused, leave the default alone too.
        let choice = to.clone();
        self.ask(cx, move |api| {
            let now = session.map(|id| api.change_model(&id, &to)).transpose()?;
            let saved = setting.map_or(Ok(()), |key| api.set(key, json!(to)));
            Ok((now, saved))
        }, move |s, got, cx| {
            s.changing_model = false;
            if got.is_err() {
                // Its provider may not be ready any more.
                s.look_at_providers(cx).detach();
            }
            let problem = match got {
                Ok((now, saved)) => {
                    let changed_thread = now.is_some();
                    if let Some(now) = now
                        && let Some(x) = s.world.sessions.iter_mut().find(|x| x.id == now.id && x.agent() == old)
                    {
                        (x.model, x.effort) = (now.model, now.effort);
                    }
                    match saved {
                        Ok(()) => {
                            if let Some(key) = setting && s.settings.get(key) == old_setting.as_ref() {
                                s.settings.insert(key.into(), json!(choice));
                            }
                            String::new()
                        }
                        Err(e) if changed_thread => format!("The thread changed, but not the default for new threads: {e}"),
                        Err(e) => e,
                    }
                }
                Err(e) => e,
            };
            if in_settings {
                s.refused = problem;
            } else if s.open == open {
                s.model_problem = problem;
            }
        });
    }

    /// Whether Swarm keeps itself at the newest commit of its branch dev.
    pub fn dev_mode(&self) -> bool {
        self.setting::<Dev>("dev").on
    }

    /// The setting can also name a folder and an address, which stay.
    pub fn set_dev_mode(&mut self, on: bool, cx: &mut Context<Self>) {
        let mut v = self.settings.get("dev").filter(|v| v.is_object()).cloned().unwrap_or(json!({}));
        v["on"] = json!(on);
        self.set("dev", v, cx);
    }

    pub fn look_at_status(&mut self, cx: &mut Context<Self>) -> Task<()> {
        let clicks = self.clicks;
        self.asked(cx, |api| api.status(), move |s, got, _| {
            let Ok(mut now) = got else { return };
            // What was asked before a click can be from before it.
            if s.clicks != clicks {
                now.release = s.status.release.take();
            }
            s.status = now;
        })
    }

    /// The person wants the newer release. It is done when Swarm has answered. If it says no, `refused` has why.
    pub fn update(&mut self, version: &str, cx: &mut Context<Self>) -> Task<()> {
        let version = version.to_string();
        self.clicks += 1;
        self.refused = if self.api().is_some() { String::new() } else { crate::swarm::SILENT.into() };
        self.asked(cx, move |api| api.update(&version), |s, got, _| {
            s.clicks += 1;
            match got {
                Ok(now) => s.status.release = now,
                Err(e) => s.refused = e,
            }
        })
    }

    /// Whether commands of agents run without being checked.
    pub fn bypass(&self) -> bool {
        self.setting::<String>("permissions") == "bypass"
    }

    pub fn set_bypass(&mut self, on: bool, cx: &mut Context<Self>) {
        let old = self.settings.insert("permissions".into(), json!(if on { "bypass" } else { "auto" }));
        self.refused.clear();
        self.model_problem.clear();
        cx.notify();
        self.ask(cx, move |api| api.set("permissions", json!(if on { "bypass" } else { "auto" })), move |s, got, _| {
            if let Err(e) = got {
                s.settings.insert("permissions".into(), old.unwrap_or_default());
                // In the settings, and above the box to write in.
                s.refused = format!("Auto or Bypass was not changed: {e}");
                s.model_problem = s.refused.clone();
            }
        });
    }

    /// The person's answer to the command that an agent waits with.
    pub fn decide(&mut self, id: &str, call: &str, allow: bool, cx: &mut Context<Self>) {
        let list = match &mut self.example {
            Some(e) => &mut e.sessions,
            None => &mut self.world.sessions,
        };
        let Some(asked) = list.iter_mut().find(|s| s.id == id).and_then(|s| s.asks.take_if(|a| a.call == call)) else { return };
        cx.notify();
        if self.example.is_some() {
            return;
        }
        let (id, call) = (id.to_string(), call.to_string());
        let to = id.clone();
        self.ask(cx, move |api| api.answer(&to, &call, allow), move |s, got, _| {
            // It waits on, unless the stream already brought something newer.
            if let Err(e) = got {
                s.problem = e;
                if let Some(x) = s.world.sessions.iter_mut().find(|x| x.id == id && x.runs() && x.asks.is_none()) {
                    x.asks = Some(asked);
                }
            }
        });
    }

    /// The person's answer to a question, by voice. None if it arrived, or why not.
    pub fn reply(&mut self, id: String, mut body: Value, cx: &mut Context<Self>, then: impl FnOnce(Option<String>, &mut Context<Self>) + 'static) {
        if self.api().is_none() {
            return then(Some(crate::swarm::SILENT.into()), cx);
        }
        body["key"] = json!(format!("app-{}-{}", std::process::id(), now()));
        self.ask(cx, move |api| api.reply(&id, body), move |s, got, cx| {
            let why = got.map(|q| s.world.put_question(q)).err();
            then(why, cx);
        });
    }

    /// What the Orchestrator was told to remember.
    pub fn remembered(&self) -> Vec<String> {
        self.setting("remembered")
    }

    pub fn forget(&mut self, note: &str, cx: &mut Context<Self>) {
        let left: Vec<String> = self.remembered().into_iter().filter(|n| n != note).collect();
        self.set("remembered", json!(left), cx);
    }

    /// Where the checked work of a project goes. It is done when Swarm has answered.
    pub fn deliver(&mut self, project: &str, change: Value, cx: &mut Context<Self>) -> Task<()> {
        let id = project.to_string();
        self.asked(cx, move |api| api.deliver(&id, change), |s, got, _| match got {
            Ok(now) => {
                s.refused.clear();
                s.status.deliveries.retain(|d| d.project != now.project);
                s.status.deliveries.push(now);
            }
            Err(why) => s.refused = why,
        })
    }

    /// Only the card: no file is touched.
    pub fn remove_project(&mut self, id: &str, cx: &mut Context<Self>) {
        let id = id.to_string();
        self.ask(cx, move |api| api.remove_project(&id), |s, got, _| s.refused = got.err().unwrap_or_default());
    }

    /// A folder as people write it: "~/code/shop".
    pub fn tidy(&self, path: &str) -> String {
        std::path::Path::new(path).strip_prefix(&self.home.folder).map_or(path.to_string(), |p| format!("~/{}", p.display()))
    }

    /// The whole path of that.
    pub fn full(&self, path: &str) -> String {
        let path = path.trim();
        let rest = if path == "~" { "" } else { path.strip_prefix("~/").unwrap_or(path) };
        self.home.folder.join(rest).display().to_string()
    }

    pub fn put_project(&mut self, p: Project) {
        self.world.put_project(p);
    }

    /// Whether the end of the first start would be counted here. If that is not known, it is not.
    pub fn ask_counts(&mut self, cx: &mut Context<Self>) {
        self.asked(cx, |api| api.counts(), |s, got, _| s.counts = got.unwrap_or(false)).detach();
    }

    /// Somebody got through the first start. Swarm tries once to have that counted, and nobody hears what came of it.
    pub fn count(&mut self, cx: &mut Context<Self>) {
        self.counts = false;
        self.asked(cx, |api| api.count(), |_, _, _| {}).detach();
    }

    /// Repositories that are on no card and in no project.
    pub fn left_out(&self) -> Vec<Folder> {
        let used: HashSet<&String> = self.cards.iter().flat_map(|c| &c.folders).chain(self.world.projects.iter().flat_map(|p| &p.folders)).collect();
        self.folders.iter().flatten().filter(|f| !used.contains(&f.path) && !used.contains(&f.name)).cloned().collect()
    }

    /// To a thread, also one that is not open.
    pub fn send_to(&mut self, open: String, text: String, how: Manner, cx: &mut Context<Self>) {
        self.send_with(open, text, vec![], how, cx);
    }

    /// With files that this Swarm can reach, see dropped.rs.
    pub fn send_with(&mut self, open: String, text: String, files: Vec<Dropped>, how: Manner, cx: &mut Context<Self>) {
        let text = text.trim().to_string();
        let here = self.open == open;
        if text.is_empty() && files.is_empty() || here && self.sending.is_some() || self.example.is_some() {
            return;
        }
        if here {
            self.problem.clear();
            (self.sending, self.sending_files) = (Some(text.clone()), files.clone());
            self.running = true;
            cx.emit(Told::End);
            cx.notify();
        }
        self.wrote_in(&open, cx);
        // The same once more, or what became of the one that was in the box again.
        let same = self.unsent.iter().position(|u| u.open == open && u.text == text && are(&u.files, &files));
        let again = same.or_else(|| self.unsent.iter().position(|u| u.open == open && u.told && !u.apart)).map(|i| self.unsent.remove(i));
        let key = match again {
            Some(u) if u.text == text && are(&u.files, &files) => u.key,
            _ => format!("app-{}-{}", std::process::id(), now()),
        };
        // If it was only just opened, its messages can still be on their way.
        let read = self.messages.iter().map(|m| m.n).max().filter(|_| here).unwrap_or(0);
        let after = read.max(self.world.session(&open).map_or(0, |x| x.messages));
        let (to, words, same) = (open.clone(), text.clone(), key.clone());
        let me = cx.entity_id();
        let along: Vec<Value> = files.iter().map(|f| f.on(me)).collect();
        self.ask(
            cx,
            move |api| {
                let to = if to.is_empty() { api.new_chat(&same, "")?.id } else { to };
                Ok((to.clone(), api.send(&same, &to, &words, &along, &how)))
            },
            move |s, got, cx| {
                let (to, sent) = got.unwrap_or_else(|e| (open.clone(), Err(e)));
                let waits = s.open == open && s.sending.as_ref() == Some(&text);
                if waits {
                    s.open = to.clone();
                    s.look_at_made(cx);
                    // On a slow way the news of its end can be there before this is.
                    if let Some(x) = s.world.session(&s.open).filter(|x| open.is_empty() && x.messages > 0 && !x.runs()) {
                        (s.running, s.problem) = (false, x.problem());
                    }
                }
                let mut n = sent.as_ref().ok().copied();
                let arrived = s.messages.iter().find(|m| s.open == to && m.role == "user" && m.n > after && m.text.trim() == text && m.files.len() == files.len());
                if let Some(m) = arrived {
                    n = n.or(Some((after, m.step)));
                } else if let Err(e) = sent {
                    let mut files = files;
                    if ![SILENT, CUT].contains(&e.as_str()) {
                        // Swarm said no, perhaps because a copy is gone.
                        files.iter_mut().for_each(|f| f.forget(me));
                    }
                    if waits {
                        (s.sending, s.running, s.problem) = (None, false, e);
                    }
                    // Who went on to something else gets it back there, when they return. Nothing leads back to a thread that
                    // never began, so then it waits with the companion.
                    let lost = s.world.companion().filter(|_| to.is_empty() && !s.open.is_empty()).map(|x| (x.id.clone(), x.messages));
                    let (back, after) = lost.unwrap_or((to.clone(), after));
                    let told = s.open == back;
                    if told {
                        cx.emit(Told::Unsent(text.clone(), files.clone()));
                    }
                    s.unsent.push(Unsent { open: back, after, text, files, key, told, apart: false });
                }
                cx.emit(Told::Sent { from: open, to, n });
                if waits {
                    s.read_messages(cx);
                }
            },
        );
    }

    /// Stops an agent, a thread, or with "" everything. `all` is a thread with its agents;
    /// without it only what the Orchestrator does now.
    pub fn halt(&mut self, id: &str, all: bool, cx: &mut Context<Self>) {
        self.problem.clear();
        if let Some(e) = &mut self.example {
            for s in e.sessions.iter_mut().filter(|s| s.runs() && (id.is_empty() || s.id == id || all && s.chat == id)) {
                (s.status, s.asks, s.since, s.updated) = ("stopped".into(), None, now(), now());
            }
            cx.notify();
            return;
        }
        let alone = !all || self.world.session(id).is_some_and(|s| s.kind != "chat" && !s.is_companion());
        let id = id.to_string();
        self.ask(cx, move |api| if alone { api.stop(&id) } else { api.stop_all(&id) }, |s, got, _| {
            s.fail(got);
        });
    }

    /// The person had not finished: stops what answers in a thread. Its agents go on.
    pub fn wait_for_more(&mut self, id: String, cx: &mut Context<Self>) {
        let asked = id.clone();
        self.ask(cx, move |api| api.stop(&asked), |_, _, cx| cx.emit(Told::Stopped(id)));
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
        let home = self.home.folder.clone();
        let cards: Vec<Card> = cards.into_iter().map(|c| Card { folders: c.folders.iter().map(|f| self.full(f)).collect(), ..c }).collect();
        self.ask(
            cx,
            move |api| {
                Ok(cards.into_iter().map(|c| (api.add_project(&c.name, &c.about, &c.folders, &c.nicknames), c.name)).collect::<Vec<_>>())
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
