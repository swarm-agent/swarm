//! Where a click on text leads: to a page in the browser, to a file in the folder for files, which opens beside the
//! conversation, or to another file of this PC, which opens as on the page Files and never runs. Whether a file is there is looked up beside the window,
//! because a disk can be slow.

use std::cell::{Cell, RefCell};
use std::collections::HashMap;
use std::ops::Range;
use std::path::PathBuf;
use std::sync::Arc;
use std::time::{Duration, Instant};

use gpui::{App, Entity, EntityId, SharedString, Window};

use crate::attached::{Filed, places};
use crate::files::File;
use crate::opening;
use crate::providers::open_page;
use crate::state::Swarm;
use crate::swarm::Api;
use crate::written::{is_page, link, path};

#[derive(Clone, PartialEq)]
pub enum To {
    Page(SharedString),
    /// As it was written, so perhaps with "~".
    File(SharedString),
    /// In the folder for files of a Swarm.
    Kept(Kept),
    /// Only its address is shown.
    Nowhere(SharedString),
}

/// A file in the folder for files, and the Swarm that has it.
#[derive(Clone)]
pub struct Kept {
    on: Entity<Swarm>,
    file: Arc<File>,
    /// All of its path there.
    pub full: SharedString,
}

impl Kept {
    pub fn new(on: Entity<Swarm>, file: File, folder: &str) -> Kept {
        let full = if folder.is_empty() { file.path.clone() } else { format!("{}/{}", folder.trim_end_matches('/'), file.path) };
        Kept { on, file: Arc::new(file), full: full.into() }
    }
}

impl PartialEq for Kept {
    fn eq(&self, other: &Kept) -> bool {
        self.on == other.on && self.file.id == other.file.id
    }
}

/// After so long it is looked up again whether a file is there.
const FRESH: Duration = Duration::from_secs(5);
/// So long the file says under the mouse how it was opened.
const SAID: Duration = Duration::from_secs(10);

thread_local! {
    /// The text that is made now is of Swarm on this PC. A path on a server is none here.
    static HERE: Cell<bool> = const { Cell::new(false) };
    /// Whose conversation it is, and its folder for files as far as that is known.
    static WHOSE: RefCell<Option<(Entity<Swarm>, String)>> = const { RefCell::new(None) };
    /// The file there that each address leads to, and when that was asked.
    static KEPT: RefCell<HashMap<(EntityId, String), (Option<Kept>, Instant)>> = RefCell::default();
    static WANTED: RefCell<Vec<String>> = const { RefCell::new(vec![]) };
    /// Whether each path is a file, and when that was asked.
    static FILES: RefCell<HashMap<String, (bool, Instant)>> = RefCell::default();
    static ASKED: RefCell<Vec<String>> = const { RefCell::new(vec![]) };
    static OPENED: RefCell<Option<(SharedString, String, Instant)>> = const { RefCell::new(None) };
}

fn full(path: &str) -> Option<PathBuf> {
    match path.strip_prefix("~/") {
        Some(rest) => Some(std::env::home_dir()?.join(rest)),
        None => path.starts_with('/').then(|| path.into()),
    }
}

/// Links are not followed, as on the page Files.
fn file(path: &str) -> Option<PathBuf> {
    full(path).filter(|f| f.symlink_metadata().is_ok_and(|m| m.is_file()))
}

/// Before the text of a conversation is made.
pub fn begin(here: bool, on: &Entity<Swarm>, folder: &str) {
    HERE.set(here);
    WHOSE.set(Some((on.clone(), folder.to_string())));
}

/// After it: the paths in it that have to be looked up on this PC, and those in the folder for files.
pub fn end() -> (Vec<String>, Vec<String>) {
    HERE.set(false);
    WHOSE.set(None);
    (ASKED.take(), WANTED.take())
}

/// Who has the file that a conversation shows. None elsewhere, or if it is certain that it lies outside of the folder for files.
pub fn files_of(address: &str) -> Option<Entity<Swarm>> {
    WHOSE.with_borrow(|w| w.as_ref().filter(|(_, folder)| folder.is_empty() || !places(address, folder).is_empty()).map(|(on, _)| on.clone()))
}

/// Looks for all of these at once. Nothing if that Swarm is too old for files.
pub fn look_in(api: &Api, addresses: &[String], folder: &str) -> Result<Vec<(String, Option<(File, String)>)>, String> {
    let paths: Vec<String> = addresses.iter().flat_map(|a| places(a, folder)).collect();
    let files = api.files_at(&paths)?;
    let of = |a: &String| places(a, folder).iter().find_map(|p| files.iter().find(|f| f.path == *p)).map(|f| (f.clone(), folder.to_string()));
    Ok(addresses.iter().map(|a| (a.clone(), of(a))).collect())
}

/// Whether any leads elsewhere than it did.
pub fn found_in(on: &Entity<Swarm>, all: Vec<(String, Option<(File, String)>)>) -> bool {
    KEPT.with_borrow_mut(|k| {
        all.into_iter().fold(false, |new, (address, file)| {
            let to = file.map(|(f, folder)| Kept::new(on.clone(), f, &folder));
            let old = k.insert((on.entity_id(), address), (to.clone(), Instant::now()));
            old.and_then(|o| o.0) != to || new
        })
    })
}

/// The file in the folder for files that a link leads to, once that is known.
fn kept(address: &str) -> Option<Kept> {
    WHOSE.with_borrow(|w| {
        let (on, folder) = w.as_ref()?;
        if places(address, folder).is_empty() {
            return None;
        }
        KEPT.with_borrow_mut(|k| {
            let key = (on.entity_id(), address.to_string());
            let (to, asked) = k.get(&key).cloned().unzip();
            let to = to.flatten();
            if asked.is_none_or(|a| a.elapsed() > FRESH) {
                k.insert(key, (to.clone(), Instant::now()));
                WANTED.with_borrow_mut(|w| w.push(address.into()));
            }
            to
        })
    })
}

pub fn look_up(paths: Vec<String>) -> Vec<(String, bool)> {
    paths.into_iter().map(|p| (file(&p).is_some(), p)).map(|(there, p)| (p, there)).collect()
}

/// Whether anything is other than it was.
pub fn found(all: Vec<(String, bool)>) -> bool {
    FILES.with_borrow_mut(|f| all.into_iter().fold(false, |new, (path, there)| f.insert(path, (there, Instant::now())).is_some_and(|old| old.0 != there) || new))
}

fn is_file(path: &str) -> bool {
    if !HERE.get() || full(path).is_none() {
        return false;
    }
    FILES.with_borrow_mut(|f| {
        let (there, asked) = f.get(path).copied().unzip();
        if asked.is_none_or(|a| a.elapsed() > FRESH) {
            f.insert(path.into(), (there.unwrap_or(false), Instant::now()));
            ASKED.with_borrow_mut(|a| a.push(path.into()));
        }
        there.unwrap_or(false)
    })
}

impl To {
    pub fn of(address: &str) -> To {
        match address {
            a if is_page(a) => To::Page(a.to_string().into()),
            a if a.starts_with("www.") => To::Page(format!("https://{a}").into()),
            a => match kept(a) {
                Some(k) => To::Kept(k),
                None if is_file(a) => To::File(a.to_string().into()),
                None => To::Nowhere(a.to_string().into()),
            },
        }
    }

    pub fn opens(&self) -> bool {
        !matches!(self, To::Nowhere(_))
    }

    /// What is shown under the mouse.
    pub fn about(&self) -> SharedString {
        match self {
            To::File(p) => OPENED.with_borrow(|o| o.as_ref().filter(|o| o.0 == *p && o.2.elapsed() < SAID).map_or(p.clone(), |o| o.1.clone().into())),
            To::Kept(k) => k.file.path.clone().into(),
            To::Page(a) | To::Nowhere(a) => a.clone(),
        }
    }

    pub fn open(&self, window: &mut Window, cx: &mut App) {
        let path = match self {
            To::Page(a) => return open_page(a, cx),
            To::Kept(k) => return k.on.update(cx, |_, cx| cx.emit(Filed::Open(k.file.clone()))),
            To::File(p) => p.clone(),
            To::Nowhere(_) => return,
        };
        let (done, got) = futures::channel::oneshot::channel();
        let name = path.to_string();
        std::thread::spawn(move || done.send(file(&name).ok_or("It is not there any more.".to_string()).and_then(|f| opening::open(&f))));
        let say = async move |cx: &mut gpui::AsyncWindowContext| {
            let Ok(got) = got.await else { return };
            let text = match got {
                Ok(o) if o.copy => format!("Opened with {}, which may not read the folder. So it has a copy that can only be read.", o.with),
                Ok(o) => format!("Opened with {}.", o.with),
                Err(why) => why,
            };
            OPENED.set(Some((path, text, Instant::now())));
            let _ = cx.update(|window, _| window.refresh());
        };
        window.spawn(cx, say).detach();
    }
}

/// The path of a file at the beginning of a text, after this letter.
pub fn file_at(text: &str, before: Option<char>, live: bool) -> Option<&str> {
    path(text, before, live).filter(|p| is_file(p))
}

/// The addresses and paths in text that is shown as it is: what a person wrote, or code in a line.
pub fn within(text: &str) -> Vec<(Range<usize>, To)> {
    if is_file(text) {
        return vec![(0..text.len(), To::of(text))]; // also with a space in it
    }
    let (mut all, mut at, mut before) = (vec![], 0, None::<char>);
    while let Some(c) = text[at..].chars().next() {
        let rest = &text[at..];
        let found = match c {
            'h' | 'w' => link(rest, before.is_some_and(char::is_alphanumeric), false).map(|l| l.address),
            '/' | '~' => file_at(rest, before, false),
            _ => None,
        };
        let len = found.map_or(c.len_utf8(), str::len);
        if let Some(address) = found {
            all.push((at..at + len, To::of(address)));
        }
        at += len;
        before = text[..at].chars().next_back();
    }
    all
}
