//! The way to Swarm on other computers. Swarm on this PC holds the connections and the one list of
//! these computers, and the app asks through it. Where none runs, or an older one, the app starts the
//! program `swarm` only for that: see docs/companion.md. The keys are up to `ssh`; the app never sees any.

use std::collections::{HashMap, HashSet};
use std::fs::DirBuilder;
use std::io::{BufRead, ErrorKind, Read};
use std::os::unix::fs::DirBuilderExt;
use std::os::unix::process::CommandExt;
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::{Duration, Instant};

use futures::channel::mpsc::{UnboundedReceiver, UnboundedSender, unbounded};
use serde::Deserialize;
use serde_json::{Value, json};

use crate::place::Known;
use crate::swarm::{Api, program, wait};

/// How the connection is.
#[derive(Clone, PartialEq)]
pub enum Line {
    Connecting,
    /// Swarm answers.
    Up(Home),
    /// Why there is none, in words for the person.
    Lost(String),
    /// No Swarm runs on this PC, and none was asked for.
    Off,
}

/// What the app has to know about a computer before it can show what is there.
#[derive(Clone, Default, PartialEq)]
pub struct Home {
    /// The person's home folder there.
    pub folder: PathBuf,
    /// How far the time of day there is ahead of the one here, in milliseconds.
    pub ahead: i64,
}

/// How far a time zone such as "+0530" is ahead of the one here, in milliseconds.
fn ahead(zone: &str) -> i64 {
    zone.trim().parse::<i64>().map_or(0, |z| (z / 100 * 60 + z % 100) * 60_000 - crate::world::zone())
}

/// A name for `ssh`, from what a person types.
pub fn host(text: &str) -> Option<String> {
    let name = text.trim();
    let name = name.strip_prefix("ssh ").unwrap_or(name).trim();
    let good = !name.is_empty() && !name.starts_with('-') && !name.contains(|c: char| c.is_whitespace() || c.is_control());
    good.then(|| name.to_string())
}

/// A computer in the list, as whoever holds it says.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
struct There {
    id: String,
    address: String,
    /// What the companion calls it. An older Swarm does not say it.
    name: String,
    state: String,
    why: String,
    home: PathBuf,
    zone: String,
    /// Only in the file: it was taken out of the list, and Swarm there has not been told.
    gone: bool,
}

impl There {
    fn line(&self) -> Line {
        match self.state.as_str() {
            "up" => Line::Up(Home { folder: self.home.clone(), ahead: ahead(&self.zone) }),
            "lost" => Line::Lost(self.why.clone()),
            _ => Line::Connecting,
        }
    }
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct List {
    computers: Vec<There>,
}

/// The list in Swarm's folder, for the start: nobody has to answer for that.
pub fn listed(dir: &Path) -> Vec<String> {
    let list: List = std::fs::read(dir.join("computers.json")).ok().and_then(|b| serde_json::from_slice(&b).ok()).unwrap_or_default();
    list.computers.into_iter().filter(|c| !c.gone).map(|c| c.address).collect()
}

/// The list has another computer now, or one less.
pub enum Change {
    New(String),
    Gone(String),
}

/// The way to one server. It stays in the list when this is dropped.
pub struct Remote {
    pub api: Api,
    address: String,
    ways: Arc<Ways>,
}

impl Remote {
    pub fn open(address: String, ways: Arc<Ways>, tell: UnboundedSender<Line>) -> Remote {
        let api = Api::nowhere();
        let mut all = ways.all();
        all.removed.remove(&address);
        all.seats.insert(address.clone(), Seat { api: api.clone(), tell, id: None, told: None });
        let at = all.at.clone();
        drop(all);
        if let Some(at) = at {
            let (ways, address) = (ways.clone(), address.clone());
            std::thread::spawn(move || ways.add(&at, &address));
        }
        Remote { api, address, ways }
    }

    /// Tries now.
    pub fn again(&self) {
        let mut all = self.ways.all();
        let Some(seat) = all.seats.get_mut(&self.address) else { return };
        seat.told = None; // the same can be true again
        if let (Some(id), Some(at)) = (seat.id.clone(), all.at.clone()) {
            std::thread::spawn(move || at.call::<Value>("POST", &format!("/computers/{id}/again"), None));
        }
    }
}

impl Drop for Remote {
    fn drop(&mut self) {
        let mut all = self.ways.all();
        // Another one for the same server can be there already.
        if all.seats.get(&self.address).is_some_and(|s| s.api.is(&self.api)) {
            all.seats.remove(&self.address);
        }
    }
}

struct Seat {
    api: Api,
    tell: UnboundedSender<Line>,
    /// None until it was in the list.
    id: Option<String>,
    told: Option<Line>,
}

impl Seat {
    fn say(&mut self, line: Line) {
        if self.told.as_ref() != Some(&line) {
            self.told = Some(line.clone());
            let _ = self.tell.unbounded_send(line);
        }
    }
}

#[derive(Default)]
struct All {
    /// Who holds the connections now, if anybody does.
    at: Option<Api>,
    seats: HashMap<String, Seat>,
    /// What the companion of this PC calls each server.
    names: HashMap<String, String>,
    /// The person took them out, and that is not in the list yet.
    removed: HashSet<String>,
}

/// Who leads to the servers: one for the app.
pub struct Ways {
    /// The folder of Swarm on this PC.
    dir: PathBuf,
    /// Only these, and only for this time. Then nobody else has to do with it.
    only: Vec<String>,
    /// What an older app kept itself, and gives away now.
    old: Vec<String>,
    all: Mutex<All>,
    tell: UnboundedSender<Change>,
}

/// How long Swarm on this PC may be gone, such as for an update, before the app holds the connections itself.
const GONE: Duration = Duration::from_secs(5);

impl Ways {
    pub fn new(dir: PathBuf, only: Vec<String>, old: Vec<String>) -> (Arc<Ways>, UnboundedReceiver<Change>) {
        let (tell, changes) = unbounded();
        (Arc::new(Ways { dir, only, old, all: Default::default(), tell }), changes)
    }

    /// To be called once, when the servers that the app knows have asked for their way. `soon` is that Swarm on this PC is
    /// just being started.
    pub fn begin(self: &Arc<Ways>, soon: bool) {
        let own = self.clone();
        std::thread::spawn(move || own.run(soon));
    }

    pub fn is_once(&self) -> bool {
        !self.only.is_empty()
    }

    fn all(&self) -> MutexGuard<'_, All> {
        self.all.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// What the companion of this PC calls a server. None if an older Swarm runs here, or nothing was heard yet.
    pub fn called(&self, address: &str) -> Option<String> {
        self.all().names.get(address).cloned()
    }

    /// Takes a server out of the list.
    pub fn remove(&self, address: &str) {
        let mut all = self.all();
        all.removed.insert(address.to_string());
        let id = all.seats.remove(address).and_then(|s| s.id);
        if let (Some(id), Some(at)) = (id, all.at.clone()) {
            std::thread::spawn(move || at.call::<Value>("DELETE", &format!("/computers/{id}"), None));
        }
    }

    fn add(&self, at: &Api, address: &str) -> bool {
        let known = self.old.iter().any(|o| o == address);
        let got = at.call::<Value>("POST", "/computers", Some(json!({"address": address, "known": known})));
        if let Err(why) = &got
            && let Some(seat) = self.all().seats.get_mut(address)
            && ![crate::swarm::SILENT, crate::swarm::CUT].contains(&why.as_str())
        {
            seat.say(Line::Lost(why.clone()));
        }
        got.is_ok()
    }

    fn run(&self, soon: bool) {
        let here = Api::new(&self.dir);
        let (mut own, mut seen): (Option<Own>, _) = (None, soon.then(Instant::now));
        loop {
            if self.only.is_empty() && knows(&here) {
                own = None;
                self.stay(&here, || false);
                seen = Some(Instant::now());
            } else if self.all().seats.is_empty() || seen.is_some_and(|at| at.elapsed() < GONE) {
                // Nobody is asked for, or it comes back.
            } else if let Some(o) = own.take() {
                self.stay(&o.api, || self.only.is_empty() && knows(&here));
                own = Some(o).filter(|o| knows(&o.api)); // if it ended, another one begins
            } else {
                match Own::start(&self.dir, &self.only) {
                    Ok(o) => {
                        own = Some(o);
                        continue;
                    }
                    Err(why) => self.all().seats.values_mut().for_each(|s| s.say(Line::Lost(why.clone()))),
                }
                std::thread::sleep(Duration::from_secs(2));
            }
            std::thread::sleep(Duration::from_millis(200));
        }
    }

    /// Does what this one says about the servers, until it is gone or `enough`.
    fn stay(&self, at: &Api, enough: impl Fn() -> bool) {
        // The app knows from the desktop how `ssh` gets at the keys. A Swarm that starts with the computer does not.
        let finds: HashMap<_, _> = ["SSH_AUTH_SOCK", "KRB5CCNAME"].into_iter().filter_map(|k| Some((k, std::env::var(k).ok()?))).collect();
        let _ = at.call::<Value>("PUT", "/computers/signed_in", Some(json!(finds)));
        let Ok((200, mut lines)) = at.ask("GET", "/computers?follow=true", None) else { return };
        let _ = lines.get_ref().set_read_timeout(Some(Duration::from_secs(1)));
        let (mut line, mut first) = (vec![], true);
        loop {
            match lines.read_until(b'\n', &mut line) {
                Ok(0) => break,
                Ok(_) => {
                    let list = serde_json::from_slice::<List>(&line).unwrap_or_default();
                    line.clear();
                    self.hear(at, list.computers, std::mem::take(&mut first));
                }
                // What came of a line so far stays in it.
                Err(e) if matches!(e.kind(), ErrorKind::WouldBlock | ErrorKind::TimedOut | ErrorKind::Interrupted) => {
                    if enough() {
                        break;
                    }
                }
                Err(_) => break,
            }
        }
        let mut all = self.all();
        all.at = None;
        for seat in all.seats.values_mut() {
            seat.id = None;
            seat.api.lead(None);
            seat.say(Line::Connecting);
        }
    }

    fn hear(&self, at: &Api, list: Vec<There>, first: bool) {
        let mut all = self.all();
        all.at = Some(at.clone());
        all.names = list.iter().filter(|c| !c.name.is_empty()).map(|c| (c.address.clone(), c.name.clone())).collect();
        all.removed.retain(|a| list.iter().any(|c| c.address == *a));
        let mut remove = vec![];
        for c in &list {
            if all.removed.contains(&c.address) {
                remove.push(c.id.clone());
            } else if let Some(seat) = all.seats.get_mut(&c.address) {
                if seat.id.as_ref() != Some(&c.id) {
                    seat.api.lead(Some(at.to(&format!("/computers/{}", c.id))));
                    seat.id = Some(c.id.clone());
                }
                seat.say(c.line());
            } else {
                let _ = self.tell.unbounded_send(Change::New(c.address.clone()));
            }
        }
        let mut add = vec![];
        for (address, seat) in &mut all.seats {
            if list.iter().any(|c| c.address == *address) {
                continue;
            }
            if seat.id.take().is_some() {
                let _ = self.tell.unbounded_send(Change::Gone(address.clone()));
            } else if first {
                add.push(address.clone());
            }
        }
        drop(all);
        for id in remove {
            let _ = at.call::<Value>("DELETE", &format!("/computers/{id}"), None);
        }
        // In the order in which the app had them.
        add.sort_by_key(|a| self.old.iter().position(|o| o == a));
        let mut good = true;
        for address in add {
            good &= self.add(at, &address);
        }
        if first && good && !self.old.is_empty() {
            Known::read().change(|k| k.given.extend(self.old.iter().filter(|o| !k.given.contains(o)).cloned().collect::<Vec<_>>()));
        }
    }
}

/// Whether Swarm there runs, and holds connections.
fn knows(here: &Api) -> bool {
    here.call::<Value>("GET", "/computers", None).is_ok()
}

/// The program `swarm`, only as holder. It ends when its input does, so also when the app is killed, and it
/// answers nobody but this app.
struct Own {
    api: Api,
    child: Child,
}

impl Own {
    fn start(dir: &Path, only: &[String]) -> Result<Own, String> {
        let at = folder()?;
        let socket = at.join("s");
        let mut c = Command::new(program());
        c.arg("hold").arg("--dir").arg(dir).arg("--socket").arg(&socket);
        for name in only {
            c.arg("--server").arg(name);
        }
        let child = c.stdin(Stdio::piped()).stdout(Stdio::null()).stderr(Stdio::piped()).process_group(0).spawn();
        let mut child = child.map_err(|e| {
            let _ = std::fs::remove_dir(&at);
            format!("The app reaches servers with the program swarm, which could not be started: {e}")
        })?;
        for _ in 0..1000 {
            if std::os::unix::net::UnixStream::connect(&socket).is_ok() {
                return Ok(Own { api: Api::at(socket), child });
            }
            if let Ok(Some(how)) = child.try_wait() {
                let _ = std::fs::remove_dir(&at);
                let mut said = String::new();
                let _ = child.stderr.take().map(|e| e.take(10_000).read_to_string(&mut said));
                return Err(match how.code() {
                    Some(2) => "The program swarm beside the app is too old to reach servers. Build it anew too.".into(),
                    _ => format!("The app cannot reach servers. {}", said.lines().last().unwrap_or("")),
                });
            }
            std::thread::sleep(Duration::from_millis(10));
        }
        drop(Own { api: Api::at(socket), child });
        Err("The app cannot reach servers: the program swarm does not answer.".into())
    }
}

impl Drop for Own {
    fn drop(&mut self) {
        drop(self.child.stdin.take());
        if !wait(&mut self.child, Duration::from_secs(4)) {
            let _ = self.child.kill();
            let _ = self.child.wait();
        }
    }
}

/// A new folder that only this user can open. The path of a socket may have about 100
/// letters, so it is short.
fn folder() -> Result<PathBuf, String> {
    let at = std::env::var_os("XDG_RUNTIME_DIR").map(PathBuf::from).filter(|d| d.is_dir()).unwrap_or_else(std::env::temp_dir);
    for n in 0..100 {
        let dir = at.join(format!("swarm-{}-{n}", std::process::id()));
        match DirBuilder::new().mode(0o700).create(&dir) {
            Ok(()) => return Ok(dir),
            Err(e) if e.kind() == std::io::ErrorKind::AlreadyExists => {}
            Err(e) => return Err(format!("{}: {e}", dir.display())),
        }
    }
    Err(format!("No room for a new folder in {}", at.display()))
}
