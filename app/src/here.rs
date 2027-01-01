//! The Swarm of this PC: whether it runs, is on its way or is gone, and who may start it. Never two in one folder come of
//! that: Swarm itself has a lock on its folder, and the windows of the app take turns.

use std::fs::File;
use std::os::fd::AsRawFd;
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use std::time::{Duration, Instant};

use crate::place::Place;
use crate::swarm::{Daemon, program};

/// In an update that went wrong systemd, or who watches it, starts Swarm again. So long the app leaves that to them.
const AGAIN: Duration = Duration::from_secs(15);
/// How long one that has the folder may say nothing, as while it starts or ends.
const SILENCE: Duration = Duration::from_secs(60);

pub enum Found {
    Up(Daemon),
    /// Somebody else starts it, or it ends just now. Whether that is an update.
    Comes(bool),
    Gone,
}

/// Looks at the Swarm in one folder again and again.
pub struct Look {
    dir: PathBuf,
    /// Since when it has the folder and does not answer.
    silent: Option<Instant>,
    /// Since when nobody has the folder, in the middle of an update.
    left: Option<Instant>,
}

impl Look {
    pub fn new(dir: &Path) -> Look {
        Look { dir: dir.to_path_buf(), silent: None, left: None }
    }

    /// How it is now. If it is gone and `may` says so, this starts it.
    pub fn find(&mut self, at: &Place, may: bool) -> Result<Found, String> {
        if at.trial {
            return Daemon::start(&at.dir, at.home.as_deref(), true).map(Found::Up);
        }
        match self.now()? {
            Found::Gone if may => self.start(at),
            found => Ok(found),
        }
    }

    fn now(&mut self) -> Result<Found, String> {
        let has = is_taken(&self.dir); // before it is asked: it can come up in between
        if let Some(d) = Daemon::running(&self.dir) {
            (self.silent, self.left) = (None, None);
            return Ok(Found::Up(d));
        }
        let updates = is_updated(&self.dir);
        if has {
            self.left = None;
            let silent = self.silent.get_or_insert_with(Instant::now).elapsed();
            return if updates || silent < SILENCE { Ok(Found::Comes(updates)) } else { Err("Swarm runs on this PC, but it does not answer.".into()) };
        }
        self.silent = None;
        if updates && self.left.get_or_insert_with(Instant::now).elapsed() < AGAIN {
            return Ok(Found::Comes(true));
        }
        Ok(Found::Gone)
    }

    fn start(&mut self, at: &Place) -> Result<Found, String> {
        std::fs::create_dir_all(&at.dir).map_err(|e| format!("{}: {e}", at.dir.display()))?;
        let _turn = turn(&at.dir);
        // Another window can have done it meanwhile.
        match self.now()? {
            Found::Gone => {}
            found => return Ok(found),
        }
        if service(&at.dir)? {
            return self.now();
        }
        match Daemon::start(&at.dir, at.home.as_deref(), false) {
            // Somebody else was quicker, such as in a terminal.
            Err(_) if is_taken(&at.dir) => Ok(Found::Comes(false)),
            started => started.map(Found::Up),
        }
    }
}

fn lock(f: &File, how: i32) -> bool {
    unsafe { libc::flock(f.as_raw_fd(), how | libc::LOCK_NB) == 0 }
}

/// Whether a Swarm has the folder: it does from its first moment to its last, and all through an update.
fn is_taken(dir: &Path) -> bool {
    File::open(dir.join("lock")).is_ok_and(|f| !lock(&f, libc::LOCK_SH))
}

/// Whether an update is on its way: see internal/dev/plan.go. Not if somebody ended Swarm in the middle of it.
fn is_updated(dir: &Path) -> bool {
    let of = dir.join("dev");
    of.join("plan.json").exists() && !of.join("ended").exists()
}

/// Of all windows only one starts Swarm at a time. This is over when it is dropped. Where a folder cannot be locked there is
/// only the lock of Swarm itself.
fn turn(dir: &Path) -> Option<File> {
    let f = File::open(dir).ok()?;
    let from = Instant::now();
    while !lock(&f, libc::LOCK_EX) {
        if from.elapsed() > 2 * SILENCE || std::io::Error::last_os_error().kind() != std::io::ErrorKind::WouldBlock {
            return None;
        }
        std::thread::sleep(Duration::from_millis(50));
    }
    Some(f)
}

/// Starts the service of `swarm autostart`, if there is one for this folder.
fn service(dir: &Path) -> Result<bool, String> {
    let out = Command::new(program()).arg("start-service").arg("--dir").arg(dir).stdin(Stdio::null()).output().map_err(|e| format!("Swarm could not be started: {e}"))?;
    match out.status.code() {
        Some(0) => Ok(out.stdout.starts_with(b"started")),
        Some(2) => Ok(false), // it is older and knows no such command
        _ => Err(format!("Swarm did not start: {}", String::from_utf8_lossy(&out.stderr).trim().trim_start_matches("swarm: "))),
    }
}
