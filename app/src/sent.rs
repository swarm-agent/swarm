//! Files in the messages of the person, as Swarm and the app speak of them: what a model takes, bringing a file to a Swarm that cannot
//! reach it by itself, and what a message says of its files. Which formats and sizes a model takes is said by Swarm alone. Nothing here
//! knows about windows; dropped.rs has the files that are still at the box.

use std::io::{ErrorKind, Read, Write};
use std::path::Path;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering::Relaxed};
use std::time::Duration;

use serde::Deserialize;

use crate::home::much;
use crate::opening::known;
use crate::swarm::{Api, CUT};

/// So many go with one message.
pub const MOST: usize = 20;

/// What a model gets itself.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Takes {
    picture: Take,
    pdf: Take,
    audio: Take,
    video: Take,
}

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
struct Take {
    /// None if nobody knows it.
    can: Option<bool>,
    types: Vec<String>,
    /// Bytes of one file, or 0.
    most: u64,
    /// What a paid service takes that reads the file for the model, or empty if none does.
    paid: String,
}

/// What a file is for a model.
#[derive(Clone, Copy, PartialEq)]
pub enum Kind {
    Picture,
    Pdf,
    Audio,
    Video,
    Other,
}

impl Kind {
    /// By its name.
    pub fn of(name: &str) -> Kind {
        match known(name).first() {
            Some(t) if t.starts_with("image/") => Kind::Picture,
            Some(&"application/pdf") => Kind::Pdf,
            Some(t) if t.starts_with("audio/") => Kind::Audio,
            Some(t) if t.starts_with("video/") => Kind::Video,
            _ => Kind::Other,
        }
    }

    /// One, and all of them.
    fn called(self) -> (&'static str, &'static str) {
        match self {
            Kind::Picture => ("picture", "pictures"),
            Kind::Pdf => ("PDF", "PDFs"),
            Kind::Audio => ("sound", "sound"),
            Kind::Video => ("video", "videos"),
            Kind::Other => ("file", "files"),
        }
    }
}

/// Why a model does not get a file itself.
#[derive(Clone, Copy, PartialEq)]
pub enum Not {
    Taken,
    /// Nobody knows it, which is treated like no.
    Known,
    ThisType,
    Larger(u64),
}

impl Not {
    /// In words for the person, up to the names of the files.
    pub fn why(self, kind: Kind, model: &str) -> String {
        let (one, all) = kind.called();
        match self {
            Not::Taken => format!("{model} does not take {all}"),
            Not::Known => format!("Nobody knows whether {model} takes {all}"),
            Not::ThisType => format!("{model} does not take this kind of {one}"),
            Not::Larger(most) => format!("{model} takes a {one} only up to {}", much(most)),
        }
    }
}

impl Takes {
    /// What it costs that a paid service reads a PDF for the model. None if none does, or if an older Swarm does not say it.
    pub fn paid_pdf(&self) -> Option<&str> {
        Some(self.pdf.paid.as_str()).filter(|p| !p.is_empty())
    }
}

/// None if the model gets it, or if it is of no kind that any model could get. Without `takes` nothing is known of the model.
pub fn misses(takes: Option<&Takes>, name: &str, size: u64) -> Option<Not> {
    let of = |t: &Take| match t.can {
        None => Some(Not::Known),
        Some(false) => Some(Not::Taken),
        _ if !t.types.is_empty() && !known(name).first().is_some_and(|n| t.types.iter().any(|t| t == n)) => Some(Not::ThisType),
        _ if t.most > 0 && size > t.most => Some(Not::Larger(t.most)),
        _ => None,
    };
    let kind = Kind::of(name);
    if kind == Kind::Other {
        return None;
    }
    let Some(t) = takes else { return Some(Not::Known) };
    of(match kind {
        Kind::Picture => &t.picture,
        Kind::Pdf => &t.pdf,
        Kind::Audio => &t.audio,
        _ => &t.video,
    })
}

/// A file of a message.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct File {
    pub name: String,
    /// On the computer of that Swarm.
    pub path: String,
    pub size: u64,
    /// Where the original is on the computer of the person, if this is a copy of one there.
    pub from: String,
    pub pasted: bool,
    /// How it was when it was sent.
    pub picture: Option<Shot>,
    /// Why the model did not get it itself although it takes the kind, in words that go on after a colon.
    pub why: String,
}

/// A picture that Swarm keeps.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Shot {
    pub id: String,
    pub width: u32,
    pub height: u32,
    pub bytes: u64,
}

/// How far files on their way are.
#[derive(Default)]
pub struct Way {
    pub done: AtomicU64,
    pub stop: AtomicBool,
}

fn coded(text: &str) -> String {
    text.bytes().map(|b| if b.is_ascii_alphanumeric() || b"-._~".contains(&b) { (b as char).to_string() } else { format!("%{b:02X}") }).collect()
}

impl Api {
    /// Brings a file there, piece by piece, and says what it is there. `from` is where the original is, or empty.
    pub fn bring(&self, name: &str, from: &str, path: &Path, way: &Way) -> Result<File, String> {
        let wrong = |e: std::io::Error| format!("It cannot be read: {e}.");
        let mut file = std::fs::File::open(path).map_err(wrong)?;
        let mut left = file.metadata().map_err(wrong)?.len();
        let to = format!("/attached?name={}&from={}", coded(name), coded(from));
        let mut s = self.give(&to, left)?;
        // So that a stop is seen also while nothing moves.
        let _ = s.set_write_timeout(Some(Duration::from_millis(500)));
        let mut piece = vec![0; 256 << 10];
        'all: while left > 0 {
            let most = left.min(piece.len() as u64) as usize;
            let n = file.read(&mut piece[..most]).map_err(wrong)?;
            if n == 0 {
                return Err("It became shorter while it was read.".into());
            }
            let mut rest = &piece[..n];
            while !rest.is_empty() {
                if way.stop.load(Relaxed) {
                    return Err("It was stopped.".into());
                }
                match s.write(rest) {
                    Ok(n) if n > 0 => {
                        rest = &rest[n..];
                        way.done.fetch_add(n as u64, Relaxed);
                    }
                    Err(e) if matches!(e.kind(), ErrorKind::WouldBlock | ErrorKind::TimedOut | ErrorKind::Interrupted) => {}
                    // Swarm can have said no already.
                    _ => break 'all,
                }
            }
            left -= n as u64;
        }
        match Api::answer_of(s)? {
            (404, _) => Err("Swarm there is too old for files.".into()),
            got => Api::read(got, "/attached"),
        }
    }

    /// The picture that Swarm kept.
    pub fn shot(&self, p: &Shot) -> Result<Vec<u8>, String> {
        let path = format!("/pictures/{}", coded(&p.id));
        match self.ask("GET", &path, None)? {
            (200, from) => {
                let mut got = vec![];
                let read = from.take(100 << 20).read_to_end(&mut got).map_err(|_| CUT)?;
                if p.bytes > 0 && read as u64 != p.bytes { Err(CUT.into()) } else { Ok(got) }
            }
            got => Err(Api::read::<serde_json::Value>(got, &path).err().unwrap_or("Swarm gave no proper answer".into())),
        }
    }
}
