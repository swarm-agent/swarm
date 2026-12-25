//! Swarm on another computer, over SSH. One `ssh` holds the connection, and a socket here
//! leads through it to Swarm's own there, so everything else is the same as on this PC.
//! `ssh` does keys, users and names by itself; the app never sees any of them.

use std::fs::{DirBuilder, File};
use std::io::{BufRead, BufReader};
use std::os::unix::fs::DirBuilderExt;
use std::os::unix::process::CommandExt;
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::sync::mpsc::{Receiver, RecvTimeoutError, Sender, channel};
use std::sync::{Arc, Mutex};
use std::thread::JoinHandle;
use std::time::{Duration, Instant};

use futures::channel::mpsc::UnboundedSender;

use crate::swarm::{Api, ends_with_app};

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

/// How long `ssh` may take until it is in. Somebody may have to touch a key.
const PATIENCE: Duration = Duration::from_secs(60);
/// The pause before the next try. It doubles up to the second one.
const PAUSE: (Duration, Duration) = (Duration::from_secs(1), Duration::from_secs(30));

/// Never asks anything, notices within 20 seconds that the other side is gone, and does
/// nothing else that the person's own settings may want for this server.
const OPTIONS: &[&str] = &["BatchMode=yes", "ConnectTimeout=20", "ServerAliveInterval=5", "ServerAliveCountMax=3", "ControlPersist=no", "ClearAllForwardings=yes", "RemoteCommand=none", "PermitLocalCommand=no"];

/// Says which time zone it has and where the home folder is, and then waits. It ends when the
/// app does, however that happens, because its input ends then.
const THERE: &str = r#"date +'swarm-zone %z'; printf 'swarm-home %s\n' "$HOME"; exec cat"#;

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

/// The connection. It ends, with its `ssh`, when this is dropped.
pub struct Remote {
    pub api: Api,
    orders: Sender<Order>,
    hold: Arc<Mutex<Hold>>,
    thread: Option<JoinHandle<()>>,
}

enum Order {
    /// `ssh` of this try is in.
    In(u32, Home),
    /// `ssh` of this try has ended.
    Out(u32),
    /// The person wants it to try now.
    Again,
    Stop,
}

/// What both sides have to agree on: nothing is started any more once it is over.
#[derive(Default)]
struct Hold {
    ssh: Option<i32>,
    over: bool,
}

impl Hold {
    /// All of it: a server can be reached through another program that `ssh` starts.
    fn kill(&self, how: i32) {
        if let Some(pid) = self.ssh {
            unsafe { libc::kill(-pid, how) };
        }
    }
}

impl Remote {
    pub fn open(host: String, tell: UnboundedSender<Line>) -> Result<Remote, String> {
        let dir = folder()?;
        let api = Api::at(dir.join("s"));
        let (orders, heard) = channel();
        let hold = Arc::<Mutex<Hold>>::default();
        let mut keeper = Keeper { host, dir, api: api.clone(), hold: hold.clone(), orders: orders.clone(), heard, tell, tries: 0 };
        let thread = std::thread::spawn(move || {
            keeper.run();
            let _ = std::fs::remove_dir_all(&keeper.dir);
        });
        Ok(Remote { api, orders, hold, thread: Some(thread) })
    }

    pub fn again(&self) {
        let _ = self.orders.send(Order::Again);
    }
}

impl Drop for Remote {
    fn drop(&mut self) {
        if let Ok(mut h) = self.hold.lock() {
            h.over = true;
            h.kill(libc::SIGTERM);
        }
        let _ = self.orders.send(Order::Stop);
        if let Some(t) = self.thread.take() {
            let _ = t.join();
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

/// Keeps the connection, on a thread of its own: `ssh` ends with the thread that started it.
struct Keeper {
    host: String,
    dir: PathBuf,
    api: Api,
    hold: Arc<Mutex<Hold>>,
    orders: Sender<Order>,
    heard: Receiver<Order>,
    tell: UnboundedSender<Line>,
    /// How often it was tried, so that news of an earlier try does not count.
    tries: u32,
}

/// Why it did not work, and whether it may the next time without the person.
struct No {
    why: String,
    hopeless: bool,
}

impl Keeper {
    fn run(&mut self) {
        let mut pause = PAUSE.0;
        self.say(Line::Connecting);
        loop {
            let (no, by_person) = match self.connect() {
                Ok(mut ssh) => {
                    pause = PAUSE.0;
                    let by_person = !matches!(self.hear(None), Some(Order::Out(_)));
                    self.end(&mut ssh);
                    (No { why: format!("The connection to {} was lost. Trying again.", self.host), hopeless: false }, by_person)
                }
                Err(no) => (no, false),
            };
            if self.hold.lock().is_ok_and(|h| h.over) {
                return;
            }
            if !by_person {
                self.say(Line::Lost(no.why));
                let until = (!no.hopeless).then(|| Instant::now() + pause);
                pause = (pause * 2).min(PAUSE.1);
                match self.hear(until) {
                    None => continue,
                    Some(Order::Stop) => return,
                    Some(_) => pause = PAUSE.0,
                }
            }
            self.say(Line::Connecting);
        }
    }

    fn say(&self, l: Line) {
        let _ = self.tell.unbounded_send(l);
    }

    /// The next thing that is about this try. None if there was nothing until then.
    fn hear(&self, until: Option<Instant>) -> Option<Order> {
        loop {
            let got = match until {
                Some(t) => self.heard.recv_timeout(t.saturating_duration_since(Instant::now())),
                None => self.heard.recv().map_err(|_| RecvTimeoutError::Disconnected),
            };
            match got {
                Ok(Order::In(n, _) | Order::Out(n)) if n != self.tries => {}
                Ok(order) => return Some(order),
                Err(RecvTimeoutError::Timeout) => return None,
                Err(RecvTimeoutError::Disconnected) => return Some(Order::Stop),
            }
        }
    }

    /// Connects, and says so once Swarm has answered.
    fn connect(&mut self) -> Result<Child, No> {
        let no = |why: String| No { why, hopeless: false };
        let mut ssh = self.start().map_err(|e| no(format!("ssh could not be started: {e}")))?;
        let until = Instant::now() + PATIENCE;
        let mut heard = self.hear(Some(until));
        while matches!(heard, Some(Order::Again)) {
            self.say(Line::Connecting); // it is on its way already
            heard = self.hear(Some(until));
        }
        let home = match heard {
            Some(Order::In(_, home)) => home,
            other => {
                let said = if matches!(other, Some(Order::Out(_))) { self.last_words(&mut ssh) } else { String::new() };
                self.end(&mut ssh);
                return Err(self.refusal(&said));
            }
        };
        let got = self.lead_to(&home.folder).and_then(|_| if self.api.up() { Ok(()) } else { Err(self.silence()) });
        if let Err(why) = got {
            self.end(&mut ssh);
            return Err(no(why));
        }
        self.say(Line::Up(home));
        Ok(ssh)
    }

    fn start(&mut self) -> Result<Child, String> {
        self.tries += 1;
        for old in ["c", "s"] {
            let _ = std::fs::remove_file(self.dir.join(old));
        }
        let said = File::create(self.dir.join("said")).map_err(|e| e.to_string())?;
        let mut c = Command::new("ssh");
        c.args(["-T", "-a", "-x", "-M", "-S"]).arg(self.dir.join("c"));
        c.args(OPTIONS.iter().flat_map(|o| ["-o", *o])).args(["--", &self.host, THERE]);
        c.stdin(Stdio::piped()).stdout(Stdio::piped()).stderr(said).process_group(0);
        ends_with_app(&mut c);
        let mut hold = self.hold.lock().map_err(|e| e.to_string())?;
        if hold.over {
            return Err("the app ends".into());
        }
        let mut ssh = c.spawn().map_err(|e| e.to_string())?;
        hold.ssh = Some(ssh.id() as i32);
        let (out, to, n) = (ssh.stdout.take(), self.orders.clone(), self.tries);
        std::thread::spawn(move || {
            let mut there = Home::default();
            for line in out.into_iter().flat_map(|o| BufReader::new(o).lines()).map_while(Result::ok) {
                if let Some(zone) = line.strip_prefix("swarm-zone ") {
                    there.ahead = ahead(zone);
                }
                if let Some(home) = line.strip_prefix("swarm-home ") {
                    there.folder = home.trim().into();
                    let _ = to.send(Order::In(n, there.clone()));
                }
            }
            let _ = to.send(Order::Out(n));
        });
        Ok(ssh)
    }

    /// Asks the `ssh` that runs to make the socket here lead to Swarm there.
    fn lead_to(&self, home: &Path) -> Result<(), String> {
        let way = format!("{}:{}", self.dir.join("s").display(), home.join(".swarm/swarm.sock").display());
        let mut c = Command::new("ssh");
        c.args(["-F", "/dev/null", "-O", "forward", "-S"]).arg(self.dir.join("c")).args(["-L", &way, "--", &self.host]);
        let out = c.stdin(Stdio::null()).output().map_err(|e| e.to_string())?;
        if out.status.success() { Ok(()) } else { Err(format!("ssh cannot lead to Swarm on {}: {}", self.host, last_line(&String::from_utf8_lossy(&out.stderr)))) }
    }

    /// `ssh` is in, but Swarm did not answer.
    fn silence(&self) -> String {
        if self.said().contains("prohibited") {
            return format!("{} does not let ssh lead to Swarm. Its setting AllowStreamLocalForwarding has to allow it.", self.host);
        }
        format!("{} is there, but Swarm does not run on it.", self.host)
    }

    fn refusal(&self, said: &str) -> No {
        let (host, line) = (&self.host, last_line(said));
        // Another try would be refused as well, and a server may lock out who tries too often.
        let hopeless = ["Permission denied", "Host key verification failed", "Too many authentication failures"].iter().any(|w| line.contains(w));
        let why = match (line.is_empty(), hopeless) {
            (true, _) => format!("{host} does not answer."),
            (_, true) => format!("Cannot reach {host}. ssh says: {line} Try \u{201c}ssh {host}\u{201d} in a terminal once."),
            _ => format!("Cannot reach {host}. ssh says: {line}"),
        };
        No { why, hopeless }
    }

    fn said(&self) -> String {
        std::fs::read(self.dir.join("said")).map(|b| String::from_utf8_lossy(&b).into_owned()).unwrap_or_default()
    }

    /// What `ssh` said when it ended by itself.
    fn last_words(&self, ssh: &mut Child) -> String {
        wait(ssh, Duration::from_secs(1));
        self.said()
    }

    fn end(&mut self, ssh: &mut Child) {
        self.tries += 1;
        let Ok(mut hold) = self.hold.lock() else { return };
        hold.kill(libc::SIGTERM);
        if !wait(ssh, Duration::from_secs(1)) {
            hold.kill(libc::SIGKILL);
        }
        let _ = ssh.wait();
        hold.ssh = None;
    }
}

/// Whether it ended in time.
fn wait(child: &mut Child, most: Duration) -> bool {
    let from = Instant::now();
    while from.elapsed() < most {
        if !matches!(child.try_wait(), Ok(None)) {
            return true;
        }
        std::thread::sleep(Duration::from_millis(10));
    }
    false
}

/// The last thing `ssh` said. If it goes through another program that failed, that one knows
/// more than `ssh`, whose last line is only that nobody is there.
fn last_line(said: &str) -> String {
    let lines: Vec<&str> = said.lines().map(str::trim).filter(|l| !l.is_empty()).collect();
    let line = lines.iter().rev().find(|l| !l.contains("UNKNOWN port")).or(lines.last());
    let line = line.map_or("", |l| l.strip_prefix("ssh: ").unwrap_or(l)).trim_end_matches('.');
    if line.is_empty() { String::new() } else { format!("{line}.") }
}
