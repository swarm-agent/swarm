//! Swarm's API: HTTP and JSON over a socket that only this user can open. Nothing
//! here knows about windows.

use std::collections::{BTreeMap, HashMap};
use std::io::{BufRead, BufReader, Read, Write};
use std::os::unix::net::UnixStream;
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Condvar, Mutex, MutexGuard, PoisonError};
use std::time::{Duration, Instant};

use futures::channel::mpsc::UnboundedSender;
use serde::{Deserialize, Serialize};
use serde::de::DeserializeOwned;
use serde_json::{Value, json};

use crate::chrome::Browser;
use crate::look::{KeptStyle, Style};
use crate::sent::Takes;

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Provider {
    pub name: String,
    pub about: String,
    pub ready: bool,
    pub problem: String,
    pub fix: Option<Fix>,
    /// How a person connects it: "program", "key" or "page". Empty from an older Swarm.
    pub connect: String,
    /// There is a key or a sign-in, which does not mean that it can be used.
    pub connected: bool,
    pub key_page: String,
    /// Who is signed in, if that is known.
    pub account: String,
    #[serde(rename = "use")]
    pub in_use: Option<Use>,
    pub recommended: BTreeMap<String, Agent>,
    pub models: Vec<Model>,
    /// "hear" and "speak", also while it is not connected.
    pub can: Vec<String>,
    pub hears: Vec<VoiceModel>,
    pub speaks: Vec<VoiceModel>,
    pub voices: Vec<Voice>,
    /// It has no models for agents.
    pub voice_only: bool,
}

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct VoiceModel {
    pub id: String,
    pub name: String,
}

/// One that a provider can speak with.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Voice {
    pub id: String,
    pub name: String,
    pub about: String,
}

/// Who hears and who speaks on this Swarm.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Voices {
    pub hear: VoiceState,
    pub speak: VoiceState,
}

/// Who would do it now, or why nobody can.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct VoiceState {
    pub ready: bool,
    pub provider: String,
    pub model: String,
    pub voice: String,
    pub problem: String,
}

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Model {
    pub id: String,
    pub name: String,
    pub efforts: Vec<String>,
    /// How many tokens it holds, or 0.
    pub context: i64,
    /// Other IDs of it, which a thread or a setting can have.
    pub also: Vec<String>,
    /// Its place in the price list, or empty.
    pub price: String,
    /// Which files it gets itself. An older Swarm does not say it, and knows of no files in messages.
    pub takes: Option<Takes>,
}

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Fix {
    /// "key" or "page", or empty for a command or a link.
    #[serde(rename = "do")]
    pub what: String,
    pub label: String,
    pub command: Vec<String>,
    pub link: String,
}

/// What a person is told while agents use a provider, such as whose plan that is.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Use {
    pub text: String,
    /// Of the link.
    pub label: String,
    pub link: String,
    /// Said once, after the first sign-in.
    pub title: String,
    pub about: String,
}

/// A page to sign in on, and where on this computer it leads back to.
#[derive(Default, Deserialize)]
#[serde(default)]
pub struct SignIn {
    pub link: String,
    pub back: String,
}

#[derive(Clone, Default, PartialEq, Deserialize, Serialize)]
#[serde(default)]
pub struct Agent {
    pub model: String,
    pub effort: String,
}

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Folder {
    pub path: String,
    pub name: String,
    pub used: i64,
    pub git: bool,
}

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Project {
    pub id: String,
    pub name: String,
    pub about: String,
    pub folders: Vec<String>,
}

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Session {
    pub id: String,
    pub model: String,
    pub effort: String,
    /// A program gave it this model. In an older Swarm every session has its own, which is not said there.
    #[serde(default = "yes")]
    pub own: bool,
    /// Of a thread: the model that only its agents have, because the person asked the companion for it.
    pub agents: Option<Agent>,
    pub kind: String,
    pub chat: String,
    pub project: String,
    pub title: String,
    pub status: String,
    pub error: String,
    pub branch: String,
    /// The branch that finished work goes into, whether it goes there now, and the commit
    /// once it is there.
    pub into: String,
    pub merging: bool,
    pub merged: String,
    /// Why it cannot go in yet.
    pub waits: String,
    /// Whose run it is, or belongs to.
    pub automation: String,
    pub unfinished: bool,
    /// Until when a working one waits, because there is no room; error says why.
    pub rests: i64,
    /// Nobody said that there is room again then, so Swarm only tries.
    pub tries: bool,
    /// The risky command that it waits with, until the person says yes or no.
    pub asks: Option<Ask>,
    /// Number of the newest message.
    pub messages: i64,
    /// The list price of all it did, of a thread without its agents.
    pub cost_nanos: i64,
    /// When it came into its status.
    pub since: i64,
    pub updated: i64,
    /// Of the companion: the number of its last message that is for the person.
    pub news: i64,
    /// How full its model is. None while nothing of that is known, and from an older Swarm.
    pub context: Option<Fill>,
    /// Of a thread: what the companion has to do with it.
    pub lead: Option<Lead>,
    /// Of a thread, or of an agent without one: that it asks for the person's Chrome, or uses it.
    pub browser: Option<Browser>,
}

/// How full a model is, in tokens. 0 is not known.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Fill {
    /// What the conversation took after the last answer.
    pub used: i64,
    pub holds: i64,
    /// From how many on the conversation is compacted. Only Swarm's own is certain.
    pub shortens: i64,
    /// Who named that: "swarm", or the provider that does it by itself. An older Swarm does not say it.
    pub by: String,
    /// That happens now.
    pub shortening: bool,
}

/// The model got all that was before the answer of this step in short.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Shortened {
    pub session: String,
    pub step: i64,
    /// "swarm", or the provider that did it by itself.
    pub by: String,
    /// What the conversation had before, or 0.
    pub tokens: i64,
}

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Lead {
    /// It began the thread.
    pub started: bool,
    /// The number of the message with which the person took it over, or 0.
    pub taken: i64,
    /// The person stopped the thread, so the companion goes on there only if they say so.
    pub stopped: bool,
    /// The companion of another computer that has it. In the companion itself: that one works for this Swarm, and it rests.
    pub afar: String,
    /// Only there: what the person calls that one.
    pub name: String,
}

/// Something that the person wants to get done.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Goal {
    pub id: String,
    pub want: String,
    /// What counts as done. Empty if nobody said.
    pub done_when: String,
    pub stands: String,
    /// What waits for the person.
    pub waits: String,
    pub threads: Vec<GoalThread>,
    /// open or done
    pub status: String,
    pub created: i64,
    pub updated: i64,
    pub ended: i64,
}

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct GoalThread {
    pub id: String,
}

/// Something that an agent, an Orchestrator or the companion wants to know, or with `offer` two next steps. See "Questions"
/// in docs/api.md.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Question {
    pub id: String,
    /// The chat that it comes from, and what that was called then.
    pub thread: String,
    pub title: String,
    pub text: String,
    /// Two, the one that is recommended first.
    pub choices: Vec<String>,
    /// What there is to look at: paths in the folder for files of the computer that has the question.
    pub files: Vec<String>,
    /// Who asked cannot go on without the answer.
    pub waits: bool,
    pub offer: bool,
    /// It is no question, but a command that only the person can run, and `text` says why.
    pub run: Option<Run>,
    /// Who has it now.
    pub with: String,
    /// Who asked, and then everybody who got it.
    pub way: Vec<Hand>,
    pub status: String,
    pub why: String,
    pub answer: Option<Answered>,
    pub created: i64,
    pub updated: i64,
    pub ended: i64,
}

/// See "Commands for the person" in docs/api.md.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Run {
    pub command: String,
    /// waits, running, ended, declined, closed, killed or lost
    pub state: String,
    /// The exit code, once it ended.
    pub code: i64,
    pub started: i64,
}

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Hand {
    pub who: String,
    pub session: String,
    pub title: String,
}

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Answered {
    pub by: String,
    pub text: String,
}

impl Question {
    /// The person has to answer it.
    pub fn is_theirs(&self) -> bool {
        self.status == "open" && self.with == "person"
    }

    /// It is a command that nobody has begun.
    pub fn waits_to_run(&self) -> bool {
        self.is_theirs() && self.run.as_ref().is_some_and(|r| r.state == "waits")
    }
}

/// How much goes on. A thread counts as one with all its agents.
#[derive(Clone, Copy, Default, Deserialize)]
#[serde(default)]
pub struct Counts {
    pub working: usize,
    /// For the person.
    pub waits: usize,
}

/// The companion, and how things are.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Now {
    pub session: Session,
    /// What the companion is called, which is the title of its session too. None from a Swarm where it has no name of its own.
    pub name: Option<String>,
    /// Why it is not told now what happened in its threads.
    pub held: String,
    #[serde(flatten)]
    pub counts: Counts,
}

fn yes() -> bool {
    true
}

impl Session {
    pub fn agent(&self) -> Agent {
        Agent { model: self.model.clone(), effort: self.effort.clone() }
    }
}

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Ask {
    pub call: String,
    pub command: String,
    pub why: String,
    /// Since when it waits.
    pub at: i64,
}

/// Work that starts by itself.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Automation {
    pub id: String,
    pub name: String,
    pub note: String,
    pub chat: String,
    pub project: String,
    /// The project whose work starts it, in place of the clock.
    pub after: String,
    /// With `after`: how long nothing more has to go in before a run begins.
    pub wait: i64,
    /// With `after`: pieces of work that went in and that no run was told of yet.
    pub new: usize,
    /// The next time, or 0. With `after` 0 only means that nothing is due, and a time that
    /// is over that the run begins as soon as nothing holds it up.
    pub at: i64,
    pub every: i64,
    pub days: Vec<String>,
    /// Runs in a day at most, and how many there were on `day`.
    pub most: i64,
    pub today: i64,
    pub day: String,
    pub paused: bool,
    /// The person wants a run, and it begins once its thread is idle.
    pub soon: bool,
    pub why: String,
    pub last: String,
    pub last_at: i64,
    /// Of the last run: running, failed, stopped, quiet, news or question.
    pub state: String,
    pub said: String,
    /// The person had it made through the companion, or had it changed so last.
    pub made: Option<Through>,
    pub changed: Option<Through>,
    /// It is a wait: Swarm looks there, and wakes the thread once something changed or the time is over.
    pub look: Option<Outside>,
    /// The end of a wait.
    pub until: i64,
}

/// What a thread waits for outside Swarm.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Outside {
    pub url: String,
    /// When Swarm last looked, or 0.
    pub seen: i64,
    /// Why that failed, or empty.
    pub error: String,
}

/// How the person had something done through the companion.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Through {
    /// What they called that companion.
    pub name: String,
    /// What they had said to it.
    pub words: String,
    pub at: i64,
}

/// A computer that agents work on.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Machine {
    pub name: String,
    /// Such as "linux".
    pub system: String,
    pub cores: usize,
    pub cpu: Option<f32>,
    pub memory: Option<f64>,
    pub memory_used: Option<f64>,
}

/// Which Swarm runs, and how dev mode is.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Status {
    /// Empty until it was asked.
    pub version: String,
    pub commit: String,
    pub changed: bool,
    /// None from a Swarm that is older than dev mode.
    pub dev: Option<Dev>,
    /// Only of a Swarm that was installed ready-built, while its dev mode is off.
    pub release: Option<Release>,
    /// Of the projects for which it was ever set up.
    pub deliveries: Vec<Delivery>,
}

/// Where checked work of a project goes, and how that is.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Delivery {
    pub project: String,
    pub on: bool,
    pub check: String,
    /// Its quick part, before work goes in. Mostly empty.
    pub quick: String,
    pub remote: String,
    pub branch: String,
    /// Only the path.
    pub key: String,
    pub folder: String,
    pub from: String,
    pub state: String,
    pub commit: String,
    pub since: i64,
    pub why: String,
    pub failed: i64,
    /// The last commit that is there.
    pub done: String,
}

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Dev {
    pub on: bool,
    pub state: String,
    /// The commit that is to run.
    pub newer: String,
    pub why: String,
    pub failed: Option<NotTaken>,
}

/// How it is with newer releases.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Release {
    pub runs: String,
    /// looks, newest, loads, ready, restarts, failed or stuck
    pub state: String,
    pub newer: String,
    pub why: String,
    pub failed: Option<NotTaken>,
}

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct NotTaken {
    pub commit: String,
    pub why: String,
    pub at: i64,
}

/// A total of finished steps.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Usage {
    pub group: BTreeMap<String, String>,
    pub steps: i64,
    pub input: i64,
    pub output: i64,
    pub cost_nanos: i64,
    pub plan_nanos: i64,
    pub unpriced: i64,
}

/// What a message was in a talk, see "Messages that are spoken" in docs/api.md.
#[derive(Clone, Default, Serialize)]
pub struct Manner {
    /// The person said it, and wants to hear the answer to it.
    pub spoken: bool,
    /// It is the rest of the message before it.
    pub goes_on: bool,
    /// What was heard last of an answer that was cut off.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub cut_at: Option<String>,
}

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Message {
    pub session: String,
    pub n: i64,
    pub step: i64,
    pub role: String,
    pub text: String,
    pub calls: Vec<Call>,
    /// The end of a turn of the companion in which nothing was for the person.
    pub quiet: bool,
    /// Why a turn of the companion failed here.
    pub failed: String,
    /// The ID of the question that this is the answer to.
    pub answers: String,
    /// Those that the person sent with it.
    pub files: Vec<crate::sent::File>,
    pub at: i64,
}

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Call {
    pub id: String,
    pub name: String,
    pub input: Value,
    pub failed: bool,
}

#[derive(Default, Deserialize)]
#[serde(default)]
pub struct Frame {
    pub reset: bool,
    pub text: Vec<Delta>,
    pub events: Vec<Event>,
    pub draw: Option<Drawing>,
}

/// A design of the companion that this app is asked to draw.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Drawing {
    pub id: String,
    pub text: String,
}

#[derive(Default, Deserialize)]
#[serde(default)]
pub struct Delta {
    pub session: String,
    pub step: i64,
    #[serde(rename = "try")]
    pub attempt: i64,
    pub think: bool,
    pub off: usize,
    pub text: String,
}

#[derive(Default, Deserialize)]
#[serde(default)]
pub struct Event {
    pub seq: i64,
    pub session: Option<Session>,
    pub message: Option<Message>,
    pub step: Option<Value>,
    pub shortened: Option<Shortened>,
    pub project: Option<Project>,
    pub automation: Option<Automation>,
    pub goal: Option<Goal>,
    pub question: Option<Question>,
    pub design: Option<Design>,
    pub look: Option<Style>,
    pub gone: Option<Gone>,
    pub counts: Option<Counts>,
    pub setting: Option<Setting>,
    /// What the companion learned has changed. What it is has to be asked for.
    pub learned: bool,
    /// An MCP server has changed, or how one is. The list has to be asked for.
    pub mcp: bool,
    pub file: Option<crate::files::File>,
}

/// Something the person chose for this Swarm. It is the same in every client.
#[derive(Default, Deserialize)]
#[serde(default)]
pub struct Setting {
    pub key: String,
    pub value: Value,
}

/// A character of the companion: one text, see docs/avatar.md.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Design {
    pub id: String,
    pub name: String,
    pub text: String,
    pub at: i64,
}

/// The one that it wears, nothing for Pip, and those before it, the last one first.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Designs {
    pub worn: Option<Design>,
    pub before: Vec<Design>,
}

impl Designs {
    /// As Swarm does it.
    pub fn put_on(&mut self, d: Design) {
        if self.worn.as_ref().is_some_and(|w| w.at > d.at) {
            return; // the answer to a request can come after the news of a later one
        }
        self.before.retain(|b| b.id != d.id);
        let id = d.id.clone();
        if let Some(old) = self.worn.replace(d).filter(|o| o.id != id) {
            self.before.insert(0, old);
        }
        self.before.truncate(10);
    }
}

#[derive(Default, Deserialize)]
#[serde(default)]
pub struct Gone {
    pub kind: String,
    pub id: String,
}

/// What the stream tells the window.
pub enum News {
    Frame(Frame),
    /// Swarm does not answer any more. It is asked again until it does.
    Lost,
    /// The connection was lost and is there again, or Swarm says that too much was
    /// missed: this is everything, read again. What the stream tells after it is newer.
    Reload(Result<All, String>),
}

/// The sessions with the number to follow from, and all that does not belong to one of them.
pub struct All {
    pub sessions: Vec<Session>,
    pub seq: i64,
    pub projects: Vec<Project>,
    pub settings: Vec<Setting>,
    pub automations: Vec<Automation>,
    /// An older Swarm has none.
    pub now: Option<Now>,
    pub goals: Option<Vec<Goal>>,
    pub questions: Option<Vec<Question>>,
    pub designs: Option<Designs>,
    pub look: Option<KeptStyle>,
}

#[derive(Deserialize)]
pub struct Threads {
    pub sessions: Vec<Session>,
    pub older: Vec<String>,
}

/// Nothing was asked.
pub const SILENT: &str = "Swarm does not answer.";
/// It was asked, and nobody knows whether it was done.
pub const CUT: &str = "The connection was lost before Swarm answered.";

#[derive(Clone)]
pub struct Api {
    /// The socket, and what stands before each path there: a server is reached through Swarm here. None while
    /// nobody leads there, and it can change.
    to: Arc<Mutex<Option<(PathBuf, String)>>>,
    /// A connection that nothing was asked on yet, and since when it is there; see `knock`.
    open: Arc<Mutex<Option<((UnixStream, String), Instant)>>>,
}

/// Swarm hangs up when nothing is asked for ten seconds. Before that another one is opened, and one
/// that could be too old when the question arrives is not used.
const FRESH: Duration = Duration::from_secs(4);
const STALE: Duration = Duration::from_secs(7);

impl Api {
    pub fn new(dir: &Path) -> Api {
        Api::at(dir.join("swarm.sock"))
    }

    pub fn at(socket: PathBuf) -> Api {
        let api = Api::nowhere();
        api.lead(Some((socket, String::new())));
        api
    }

    pub fn nowhere() -> Api {
        Api { to: Default::default(), open: Default::default() }
    }

    /// From now on it leads there, also for who uses it already.
    pub fn lead(&self, to: Option<(PathBuf, String)>) {
        *self.to.lock().unwrap_or_else(PoisonError::into_inner) = to;
        *self.open.lock().unwrap_or_else(PoisonError::into_inner) = None;
    }

    /// Where something behind this path is, for `lead`.
    pub fn to(&self, path: &str) -> (PathBuf, String) {
        let (socket, before) = self.to.lock().unwrap_or_else(PoisonError::into_inner).clone().unwrap_or_default();
        (socket, before + path)
    }

    pub fn is(&self, other: &Api) -> bool {
        Arc::ptr_eq(&self.to, &other.to)
    }

    fn connect(&self) -> Result<(UnixStream, String), String> {
        let (socket, before) = self.to.lock().unwrap_or_else(PoisonError::into_inner).clone().ok_or(SILENT)?;
        Ok((UnixStream::connect(socket).map_err(|_| SILENT)?, before))
    }

    /// Asks once. A request that got no answer may have been done, so only the person asks again.
    /// HTTP/1.0, so that the answer is not cut into chunks and ends with the connection.
    pub fn ask(&self, method: &str, path: &str, body: Option<&Value>) -> Result<(u16, BufReader<UnixStream>), String> {
        Api::ask_on(self.connect()?, method, path, body)
    }

    /// Asks for so many bytes of something large, only as long as it is still the one with this `ETag`.
    pub fn ask_part(&self, path: &str, tag: &str, from: u64, size: u64) -> Result<(u16, BufReader<UnixStream>), String> {
        let (mut s, before) = self.connect()?;
        let last = from + size.max(1) - 1;
        write!(s, "GET /v1{before}{path} HTTP/1.0\r\nHost: swarm\r\nIf-Match: \"{tag}\"\r\nRange: bytes={from}-{last}\r\n\r\n").map_err(|_| CUT)?;
        Api::answer_of(s)
    }

    /// Something will be sent soon. To a Swarm on another computer it takes a whole way there and back
    /// until a new connection takes anything, so one is opened now for `send`.
    pub fn knock(&self) {
        let mut open = self.open.lock().unwrap_or_else(PoisonError::into_inner);
        if open.as_ref().is_none_or(|(_, at)| at.elapsed() > FRESH) {
            *open = self.connect().ok().map(|s| (s, Instant::now()));
        }
    }

    fn ask_on((mut s, before): (UnixStream, String), method: &str, path: &str, body: Option<&Value>) -> Result<(u16, BufReader<UnixStream>), String> {
        let lost = |_| CUT;
        let body = body.map(Value::to_string).unwrap_or_default();
        write!(s, "{method} /v1{before}{path} HTTP/1.0\r\nHost: swarm\r\nContent-Type: application/json\r\nContent-Length: {}\r\n\r\n{body}", body.len()).map_err(lost)?;
        Api::answer_of(s)
    }

    /// Begins to send something whose end nobody knows yet, in chunks. The answer can come before
    /// that; see voice.rs.
    pub fn pour(&self, path: &str) -> Result<UnixStream, String> {
        let (mut s, before) = self.connect()?;
        write!(s, "POST /v1{before}{path} HTTP/1.1\r\nHost: swarm\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n").map_err(|_| CUT)?;
        Ok(s)
    }

    /// Begins to send something with so many bytes, as it is.
    pub fn give(&self, path: &str, size: u64) -> Result<UnixStream, String> {
        let (mut s, before) = self.connect()?;
        write!(s, "POST /v1{before}{path} HTTP/1.0\r\nHost: swarm\r\nContent-Type: application/octet-stream\r\nContent-Length: {size}\r\n\r\n").map_err(|_| CUT)?;
        Ok(s)
    }

    /// The status, and what comes after the head.
    pub fn answer_of(s: UnixStream) -> Result<(u16, BufReader<UnixStream>), String> {
        let lost = |_| CUT;
        let mut r = BufReader::new(s);
        let mut line = String::new();
        if r.read_line(&mut line).map_err(lost)? == 0 {
            return Err(CUT.into());
        }
        let code = line.split(' ').nth(1).and_then(|c| c.parse().ok()).ok_or("Swarm gave no proper answer")?;
        while line.trim() != "" {
            line.clear();
            r.read_line(&mut line).map_err(lost)?;
        }
        Ok((code, r))
    }

    pub fn call<T: DeserializeOwned>(&self, method: &str, path: &str, body: Option<Value>) -> Result<T, String> {
        Api::read(self.ask(method, path, body.as_ref())?, path)
    }

    pub fn read<T: DeserializeOwned>((code, mut r): (u16, BufReader<UnixStream>), path: &str) -> Result<T, String> {
        let mut text = String::new();
        r.read_to_string(&mut text).map_err(|e| e.to_string())?;
        if code >= 400 {
            let why = serde_json::from_str::<Value>(&text).ok().and_then(|v| v["error"].as_str().map(str::to_string));
            // It closes its database before it hangs up, and that is no sentence for a person.
            return Err(why.unwrap_or(text)).map_err(|why| if why.contains("database is closed") { CUT.into() } else { why });
        }
        serde_json::from_str(&text).map_err(|e| format!("Swarm's answer to {path} cannot be read: {e}"))
    }

    /// One field of an answer.
    fn field<T: DeserializeOwned>(&self, path: &str, field: &str) -> Result<T, String> {
        let mut v: Value = self.call("GET", path, None)?;
        serde_json::from_value(v[field].take()).map_err(|e| format!("Swarm's answer to {path} cannot be read: {e}"))
    }

    pub fn up(&self) -> bool {
        self.call::<Value>("GET", "/status", None).is_ok()
    }

    pub fn providers(&self) -> Result<BTreeMap<String, Provider>, String> {
        self.field("/providers", "providers")
    }

    pub fn voices(&self) -> Result<Voices, String> {
        self.call("GET", "/voice", None)
    }

    /// The normal price of each model: dollars for a million tokens, read and written.
    pub fn prices(&self) -> Result<HashMap<String, (f64, f64)>, String> {
        let all: Value = self.call("GET", "/prices", None)?;
        let list = all["sellers"].as_object().into_iter().flatten();
        let models = list.flat_map(|(seller, s)| s["models"].as_object().into_iter().flatten().map(move |(id, m)| (format!("{seller}/{id}"), &m["rates"][0])));
        Ok(models.filter_map(|(id, rate)| Some((id, (rate["input"].as_f64()?, rate["output"].as_f64()?)))).collect())
    }

    /// Swarm asks the service first. If that does not take the key, the one before stays.
    pub fn set_key(&self, provider: &str, key: &str) -> Result<Provider, String> {
        self.call("PUT", &format!("/providers/{provider}/key"), Some(json!({"key": key})))
    }

    /// Forgets the key or the sign-in.
    pub fn disconnect(&self, provider: &str, key: bool) -> Result<Provider, String> {
        self.call("DELETE", &format!("/providers/{provider}/{}", if key { "key" } else { "signin" }), None)
    }

    /// See signin.rs. The browser comes back to this port.
    pub fn begin_sign_in(&self, of: &str, port: u16) -> Result<SignIn, String> {
        self.call("POST", &format!("{of}/signin"), Some(json!({"port": port})))
    }

    pub fn end_sign_in<T: DeserializeOwned>(&self, of: &str, address: &str) -> Result<T, String> {
        self.call("PUT", &format!("{of}/signin"), Some(json!({"address": address})))
    }

    pub fn folders(&self) -> Result<Vec<Folder>, String> {
        self.field("/folders", "folders")
    }

    pub fn counts(&self) -> Result<bool, String> {
        self.field("/onboarded", "counts")
    }

    pub fn count(&self) -> Result<(), String> {
        self.call::<Value>("POST", "/onboarded", None).map(|_| ())
    }

    pub fn projects(&self) -> Result<Vec<Project>, String> {
        self.field("/projects", "projects")
    }

    pub fn settings(&self) -> Result<Vec<Setting>, String> {
        self.field("/settings", "settings")
    }

    pub fn set(&self, key: &str, value: Value) -> Result<(), String> {
        self.call::<Value>("PUT", &format!("/settings/{key}"), Some(value)).map(|_| ())
    }

    /// To this release Swarm goes over now.
    pub fn update(&self, version: &str) -> Result<Option<Release>, String> {
        self.call("POST", "/update", Some(json!({ "version": version })))
    }

    /// Changes only what is in it. Without anything in it, Swarm goes on after it stopped.
    pub fn deliver(&self, project: &str, change: Value) -> Result<Delivery, String> {
        self.call("PATCH", &format!("/projects/{project}/delivery"), Some(change))
    }

    pub fn remove_project(&self, id: &str) -> Result<(), String> {
        self.call::<Value>("DELETE", &format!("/projects/{id}"), None).map(|_| ())
    }

    /// All sessions, last changed first, and the number to follow the stream from.
    pub fn sessions(&self) -> Result<(Vec<Session>, i64), String> {
        let mut v: Value = self.call("GET", "/sessions?limit=1000", None)?;
        let list = serde_json::from_value(v["sessions"].take()).map_err(|e| e.to_string())?;
        Ok((list, v["seq"].as_i64().unwrap_or(0)))
    }

    /// The sessions come first, with the number to follow from: what changes while the rest
    /// is read comes with the stream.
    pub fn all(&self) -> Result<All, String> {
        let (mut sessions, seq) = self.sessions()?;
        // An older Swarm does not know this.
        let awake: Vec<Session> = self.field("/sessions/awake", "sessions").unwrap_or_default();
        let more: Vec<_> = awake.into_iter().filter(|x| sessions.iter().all(|s| s.id != x.id)).collect();
        sessions.extend(more);
        Ok(All { sessions, seq, projects: self.projects()?, settings: self.settings()?, automations: self.automations()?, now: self.now().ok(), goals: self.goals().ok(), questions: self.questions()?, designs: self.designs().ok(), look: self.look().ok() })
    }

    /// The threads that changed since then, and the IDs of the older ones. An older Swarm does not know this.
    pub fn threads(&self, since: i64) -> Result<Threads, String> {
        self.call("GET", &format!("/threads?since={since}"), None)
    }

    pub fn now(&self) -> Result<Now, String> {
        self.call("GET", "/companion", None)
    }

    pub fn goals(&self) -> Result<Vec<Goal>, String> {
        self.field("/goals", "goals")
    }

    /// None from a Swarm that is too old to have any.
    fn questions(&self) -> Result<Option<Vec<Question>>, String> {
        match self.ask("GET", "/questions", None)? {
            (404, _) => Ok(None),
            got => {
                let mut v: Value = Api::read(got, "/questions")?;
                serde_json::from_value(v["questions"].take()).map(Some).map_err(|e| format!("Swarm's answer to /questions cannot be read: {e}"))
            }
        }
    }

    /// The person's answer: a choice, or their own words.
    pub fn reply(&self, question: &str, body: Value) -> Result<Question, String> {
        self.call("POST", &format!("/questions/{question}/answer"), Some(body))
    }

    /// Puts an offer away.
    pub fn put_away(&self, question: &str) -> Result<Question, String> {
        self.call("POST", &format!("/questions/{question}/withdraw"), Some(json!({})))
    }

    /// Changes what is in it, or without an ID makes a new one.
    pub fn set_goal(&self, id: Option<&str>, body: Value) -> Result<Goal, String> {
        match id {
            Some(id) => self.call("PATCH", &format!("/goals/{id}"), Some(body)),
            None => self.call("POST", "/goals", Some(body)),
        }
    }

    pub fn designs(&self) -> Result<Designs, String> {
        self.call("GET", "/designs", None)
    }

    pub fn look(&self) -> Result<KeptStyle, String> {
        self.call("GET", "/look", None)
    }

    /// Asks for it again, as only that says with which event it goes.
    pub fn keep_look(&self, look: &Style) -> Result<KeptStyle, String> {
        self.call::<Value>("PUT", "/look", Some(json!(look)))?;
        self.look()
    }

    /// With `text` or the `id` of one from before.
    pub fn wear(&self, body: Value) -> Result<Design, String> {
        self.call("POST", "/designs", Some(body))
    }

    pub fn session(&self, id: &str) -> Result<Session, String> {
        self.call("GET", &format!("/sessions/{id}"), None)
    }

    /// The thread is the companion's again.
    pub fn work_again(&self) -> Result<Now, String> {
        self.call("POST", "/companion/work_again", Some(json!({})))
    }

    pub fn give_back(&self, id: &str) -> Result<Session, String> {
        self.call("POST", &format!("/sessions/{id}/give_back"), Some(json!({})))
    }

    pub fn automations(&self) -> Result<Vec<Automation>, String> {
        self.field("/automations", "automations")
    }

    pub fn runs(&self, automation: &str) -> Result<Vec<Session>, String> {
        self.field(&format!("/automations/{automation}/runs"), "sessions")
    }

    pub fn pause_automation(&self, id: &str, paused: bool) -> Result<(), String> {
        self.call::<Value>("PATCH", &format!("/automations/{id}"), Some(json!({"paused": paused}))).map(|_| ())
    }

    pub fn run_automation(&self, id: &str) -> Result<(), String> {
        self.call::<Value>("POST", &format!("/automations/{id}/run"), None).map(|_| ())
    }

    pub fn remove_automation(&self, id: &str) -> Result<(), String> {
        self.call::<Value>("DELETE", &format!("/automations/{id}"), None).map(|_| ())
    }

    pub fn machine(&self) -> Result<Machine, String> {
        self.call("GET", "/computer", None)
    }

    pub fn status(&self) -> Result<Status, String> {
        self.call("GET", "/status", None)
    }

    /// What was used since then; `by` splits it.
    pub fn usage(&self, since: i64, by: &str) -> Result<Vec<Usage>, String> {
        self.field(&format!("/usage?since={since}&by={by}"), "usage")
    }

    /// All after this number, however many there are.
    pub fn messages(&self, session: &str, after: i64) -> Result<Vec<Message>, String> {
        let mut all = self.some_messages(session, after, MOST)?;
        let mut got = all.len() as i64;
        while got == MOST {
            let more = self.some_messages(session, all.last().map_or(0, |m| m.n), MOST)?;
            got = more.len() as i64;
            all.extend(more);
        }
        Ok(all)
    }

    fn some_messages(&self, session: &str, after: i64, limit: i64) -> Result<Vec<Message>, String> {
        self.field(&format!("/sessions/{session}/messages?after={after}&limit={limit}"), "messages")
    }

    /// Where the conversation was compacted.
    pub fn shortened(&self, session: &str) -> Result<Vec<Shortened>, String> {
        self.field(&format!("/sessions/{session}/shortened"), "shortened")
    }

    /// The last ones up to this number, and with `on` all after it too. They begin where nothing is torn apart, so there
    /// can be some more or less of them than `PAGE`. Swarm numbers the messages of a session from 1 on without a gap.
    pub fn last_messages(&self, session: &str, end: i64, on: bool, of_companion: bool) -> Result<Vec<Message>, String> {
        let mut from = (end - PAGE).max(0);
        let mut all = if on { self.messages(session, from)? } else { self.some_messages(session, from, end - from)? };
        while from > 0 && !begin_whole(&mut all, of_companion) && end - from < MOST {
            let next = (from - PAGE).max(0);
            let mut more = self.some_messages(session, next, from - next)?;
            more.append(&mut all);
            (all, from) = (more, next);
        }
        Ok(all)
    }

    /// A chat on the model that is chosen or recommended for the Orchestrator. Without a
    /// title Swarm names it after its first message. The same key again is the same chat.
    pub fn new_chat(&self, key: &str, title: &str) -> Result<Session, String> {
        self.call("POST", "/sessions", Some(json!({"key": key, "kind": "chat", "title": title})))
    }

    /// Gives the number of the message, and the step that answers it.
    pub fn send(&self, key: &str, session: &str, text: &str, files: &[Value], how: &Manner) -> Result<(i64, i64), String> {
        let mut body = json!(how);
        (body["key"], body["text"]) = (key.into(), text.into());
        if !files.is_empty() {
            body["files"] = json!(files);
        }
        let path = format!("/sessions/{session}/messages");
        let open = self.open.lock().unwrap_or_else(PoisonError::into_inner).take().filter(|(_, at)| at.elapsed() < STALE);
        // If that one was cut, asking again does no harm: the same key is the same message.
        let got = open.and_then(|(s, _)| Api::ask_on(s, "POST", &path, Some(&body)).ok());
        got.map_or_else(|| self.call("POST", &path, Some(body)), |a| Api::read(a, &path)).map(|m: Message| (m.n, m.step))
    }

    pub fn stop(&self, session: &str) -> Result<(), String> {
        self.call::<Value>("POST", &format!("/sessions/{session}/stop"), Some(json!({}))).map(|_| ())
    }

    /// Stops a thread with its agents, or with "" everything.
    pub fn stop_all(&self, chat: &str) -> Result<(), String> {
        self.call::<Value>("POST", "/stop", Some(json!({"chat": chat}))).map(|_| ())
    }

    pub fn answer(&self, session: &str, call: &str, allow: bool) -> Result<(), String> {
        self.call::<Value>("POST", &format!("/sessions/{session}/answer"), Some(json!({"call": call, "allow": allow}))).map(|_| ())
    }

    pub fn add_project(&self, name: &str, about: &str, folders: &[String], nicknames: &[String]) -> Result<Project, String> {
        self.call("POST", "/projects", Some(json!({"name": name, "about": about, "folders": folders, "nicknames": nicknames})))
    }

    /// A picture of a design, or what is wrong with it.
    pub fn drawn(&self, id: &str, got: Result<Vec<u8>, String>) -> Result<(), String> {
        let body = match got {
            Ok(png) => json!({"png": base64(&png)}),
            Err(why) => json!({"wrong": why}),
        };
        self.call::<Value>("POST", &format!("/drawings/{id}"), Some(body)).map(|_| ())
    }

    /// Follows everything that changes until `stop` is set. With `draws`, Swarm can ask for drawings.
    pub fn follow(self, mut seq: i64, draws: bool, stop: Arc<AtomicBool>, to: UnboundedSender<News>) {
        let mut missed = 0;
        while !stop.load(Ordering::Relaxed) {
            if let Ok((200, r)) = self.ask("GET", &format!("/events?after={seq}&text=all&draws={draws}"), None) {
                // All is read here, while the stream waits: an answer that comes beside it could be older
                // than what the stream has told, and would stay.
                if std::mem::take(&mut missed) > 0 && to.unbounded_send(News::Reload(self.all())).is_err() {
                    return;
                }
                for line in r.lines() {
                    if stop.load(Ordering::Relaxed) {
                        return;
                    }
                    let Ok(line) = line else { break };
                    if let Some(id) = line.strip_prefix("id:") {
                        seq = id.trim().parse().unwrap_or(seq);
                    } else if let Some(data) = line.strip_prefix("data:") {
                        let Ok(f) = serde_json::from_str::<Frame>(data) else { continue };
                        let news = if f.reset { News::Reload(self.all()) } else { News::Frame(f) };
                        if to.unbounded_send(news).is_err() {
                            return;
                        }
                    }
                }
            }
            // Once can be Swarm cutting off who is too slow.
            missed += 1;
            if missed == 2 && to.unbounded_send(News::Lost).is_err() {
                return;
            }
            std::thread::sleep(Duration::from_millis(300 * missed.min(7)));
        }
    }
}

/// Swarm gives at most so many messages at once.
const MOST: i64 = 1000;
/// So many are read when something is opened, and each time the person comes near the first of them: more than a window
/// shows, and few enough to be there at once.
pub const PAGE: i64 = 200;

/// Leaves out the first ones up to where a call and its answer stay together, and of the companion a whole turn: only
/// then it is known who began that. False if there is no such place.
pub fn begin_whole(all: &mut Vec<Message>, of_companion: bool) -> bool {
    let at = match of_companion {
        true => all.iter().position(|m| m.role == "assistant" && m.calls.is_empty()).map(|i| i + 1).filter(|i| *i < all.len()),
        false => all.iter().position(|m| !["tools", "update"].contains(&m.role.as_str())),
    };
    all.drain(..at.unwrap_or(0));
    at.is_some()
}

fn base64(bytes: &[u8]) -> String {
    const LETTERS: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    let mut text = String::with_capacity(bytes.len().div_ceil(3) * 4);
    for three in bytes.chunks(3) {
        let held = (0..3).fold(0, |held, i| held << 8 | three.get(i).map_or(0, |b| *b as usize));
        for i in 0..4 {
            text.push(if i <= three.len() { LETTERS[held >> (18 - 6 * i) & 63] as char } else { '=' });
        }
    }
    text
}

/// Something that must not outlast the app: a Swarm to try things out, or the way to a server.
/// Some of them start or end away from the window, so all are counted until they are gone.
pub struct Held(());

/// How many there are, and whether the app ends.
static HELD: Mutex<(usize, bool)> = Mutex::new((0, false));
static LET_GO: Condvar = Condvar::new();

fn held() -> MutexGuard<'static, (usize, bool)> {
    HELD.lock().unwrap_or_else(PoisonError::into_inner)
}

impl Held {
    /// None once the app ends: then nothing begins any more.
    pub fn new() -> Option<Held> {
        let mut all = held();
        if all.1 {
            return None;
        }
        all.0 += 1;
        Some(Held(()))
    }

    /// From now on the app ends. What starts just now is told so, and gives up.
    pub fn no_more() {
        held().1 = true;
    }

    pub fn is_over() -> bool {
        held().1
    }

    /// Waits until all of them are gone. Each has a limit of its own, so this one is not
    /// reached unless something is broken.
    pub fn wait() {
        let _ = LET_GO.wait_timeout_while(held(), Duration::from_secs(10), |all| all.0 > 0);
    }
}

impl Drop for Held {
    fn drop(&mut self) {
        held().0 -= 1;
        LET_GO.notify_all();
    }
}

/// Whether it ended in time.
pub fn wait(child: &mut Child, most: Duration) -> bool {
    let from = Instant::now();
    while from.elapsed() < most {
        if !matches!(child.try_wait(), Ok(None)) {
            return true;
        }
        std::thread::sleep(Duration::from_millis(10));
    }
    false
}

/// A program that is started so ends with the thread that started it, also when the app is
/// killed. Only Linux knows this.
pub fn ends_with_app(c: &mut Command) {
    #[cfg(target_os = "linux")]
    unsafe {
        std::os::unix::process::CommandExt::pre_exec(c, || {
            libc::prctl(libc::PR_SET_PDEATHSIG, libc::SIGTERM);
            Ok(())
        });
    }
    #[cfg(not(target_os = "linux"))]
    let _ = c;
}

/// Whether Swarm starts with the computer; `set` changes it first.
pub fn autostart(dir: &Path, set: Option<bool>) -> Result<bool, String> {
    let mut c = Command::new(program());
    c.arg("autostart").arg("--dir").arg(dir);
    if let Some(on) = set {
        c.arg(if on { "on" } else { "off" });
    }
    let out = c.output().map_err(|e| e.to_string())?;
    if !out.status.success() {
        return Err(String::from_utf8_lossy(&out.stderr).trim().to_string());
    }
    Ok(out.stdout.starts_with(b"on"))
}

/// The folder in the temporary one in which each Swarm to try things out has its own.
pub const TRIALS: &str = "swarm-try";

/// Swarm in one folder: the one that is running there, or one that this starts.
pub struct Daemon {
    pub api: Api,
    /// Only a Swarm to try things out ends with the app. A real one goes on working.
    _trial: Option<Trial>,
}

/// A Swarm to try things out. It ends, and its folder goes, when this is dropped.
struct Trial {
    dir: PathBuf,
    child: Option<Child>,
    _held: Held,
}

impl Daemon {
    /// The one that runs in this folder already.
    pub fn running(dir: &Path) -> Option<Daemon> {
        let api = Api::new(dir);
        api.up().then_some(Daemon { api, _trial: None })
    }

    pub fn start(dir: &Path, home: Option<&Path>, trial: bool) -> Result<Daemon, String> {
        let api = Api::new(dir);
        // From here on, also when it does not start.
        let mut own = match trial {
            true => Some(Trial { dir: dir.to_path_buf(), child: None, _held: Held::new().ok_or("The app ends.")? }),
            false => None,
        };
        std::fs::create_dir_all(dir).map_err(|e| format!("{}: {e}", dir.display()))?;
        let log = std::fs::File::create(dir.join("app-start.log")).map_err(|e| e.to_string())?;
        let mut c = Command::new(program());
        c.arg("daemon").arg("--dir").arg(dir);
        if let Some(home) = home {
            c.arg("--home").arg(home);
        }
        if !trial {
            c.arg("--notify");
        }
        // A process group of its own: closing the terminal of the app does not end it.
        std::os::unix::process::CommandExt::process_group(&mut c, 0);
        if trial {
            ends_with_app(&mut c);
        }
        let mut child = c.stdin(Stdio::null()).stdout(Stdio::null()).stderr(log).spawn().map_err(|e| format!("Swarm could not be started: {e}"))?;
        // It may have to update a large database first.
        let from = Instant::now();
        while from.elapsed() < Duration::from_secs(60) {
            if api.up() {
                match &mut own {
                    Some(own) => own.child = Some(child),
                    // Somebody has to notice when it ends.
                    None => _ = std::thread::spawn(move || child.wait()),
                }
                return Ok(Daemon { api, _trial: own });
            }
            if matches!(child.try_wait(), Ok(Some(_))) || trial && Held::is_over() {
                break;
            }
            std::thread::sleep(Duration::from_millis(50));
        }
        let _ = child.kill();
        let _ = child.wait();
        let why = std::fs::read_to_string(dir.join("app-start.log")).unwrap_or_default();
        Err(format!("Swarm did not start. {}", why.lines().last().unwrap_or("").trim_start_matches("swarm: ")))
    }
}

impl Drop for Trial {
    fn drop(&mut self) {
        if let Some(child) = &mut self.child {
            unsafe { libc::kill(child.id() as i32, libc::SIGTERM) };
            if !wait(child, Duration::from_secs(5)) {
                let _ = child.kill();
                let _ = child.wait();
            }
        }
        let _ = std::fs::remove_dir_all(&self.dir);
        // The folder around it goes with the last one in it, but not one given with --dir.
        if let Some(all) = self.dir.parent().filter(|d| d.ends_with(TRIALS)) {
            let _ = std::fs::remove_dir(all);
        }
    }
}

/// The `swarm` program: named by SWARM_BIN, next to the app, or in PATH.
pub fn program() -> PathBuf {
    if let Some(p) = std::env::var_os("SWARM_BIN") {
        return p.into();
    }
    let beside = std::env::current_exe().ok().and_then(|p| Some(p.parent()?.join("swarm")));
    beside.filter(|p| p.exists()).unwrap_or("swarm".into())
}
