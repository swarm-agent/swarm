//! Where a click on text leads: to a page in the browser, to a file in the folder for files, which opens beside the
//! conversation, or to another file of this PC, which opens as on the page Files and never runs. Whether a file is there is looked up beside the window,
//! because a disk can be slow.

use std::cell::{Cell, RefCell};
use std::collections::HashMap;
use std::ops::Range;
use std::path::PathBuf;
use std::sync::Arc;
use std::time::{Duration, Instant};

use gpui::{App, Entity, EntityId, SharedString, WeakEntity, Window};

use crate::attached::{Filed, decoded, places};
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
    /// The same on a card, where nobody has looked whether it is there: only a click does. Why it was not opened is noted for the card.
    Unseen(SharedString, WeakEntity<Option<String>>),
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

/// Begins the address of a file on another computer, "swarm://box/site/logo.svg": the name of that one, and the path in its folder for
/// files. No path in a folder can look like that. See FarFile in wire/servers.go.
const FAR: &str = "swarm://";

/// Another computer, as the companion of this PC calls it, and its folder for files as far as that is known.
#[derive(Clone)]
pub struct Far {
    pub name: String,
    pub on: Entity<Swarm>,
    pub folder: String,
}

/// The computer that such an address names, and the path there.
fn far<'a>(address: &str, all: &'a [Far]) -> Option<(&'a Far, String)> {
    let (name, path) = address.strip_prefix(FAR)?.split_once('/')?;
    let name = decoded(name)?.to_lowercase();
    all.iter().find(|f| f.name.to_lowercase() == name).map(|f| (f, path.to_string()))
}

/// After so long it is looked up again whether a file is there.
const FRESH: Duration = Duration::from_secs(5);
/// So long the file says under the mouse how it was opened.
const SAID: Duration = Duration::from_secs(10);

/// Addresses that have to be looked up in the folder for files of one Swarm.
pub struct Wanted {
    pub on: Entity<Swarm>,
    pub folder: String,
    pub addresses: Vec<String>,
}

thread_local! {
    /// The text that is made now is of Swarm on this PC. A path on a server is none here.
    static HERE: Cell<bool> = const { Cell::new(false) };
    /// Whose conversation it is, and its folder for files as far as that is known.
    static WHOSE: RefCell<Option<(Entity<Swarm>, String)>> = const { RefCell::new(None) };
    /// The other computers, only while a text of the companion of this PC is made: nothing else can name one.
    static OTHERS: RefCell<Vec<Far>> = const { RefCell::new(vec![]) };
    /// The file there that each address leads to, and when that was asked.
    static KEPT: RefCell<HashMap<(EntityId, String), (Option<Kept>, Instant)>> = RefCell::default();
    static WANTED: RefCell<Vec<Wanted>> = const { RefCell::new(vec![]) };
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

/// Why there is no such file, once somebody clicked.
fn missing(path: &str) -> String {
    match full(path).map(|f| f.symlink_metadata()) {
        Some(Ok(_)) => "This is a folder, a link or no ordinary file, so it is not opened.".into(),
        Some(Err(e)) if e.kind() != std::io::ErrorKind::NotFound => format!("This file cannot be opened: {e}."),
        _ => "This file was not found on this PC.".into(),
    }
}

/// Before the text of a conversation is made.
pub fn begin(here: bool, on: &Entity<Swarm>, folder: &str) {
    HERE.set(here);
    WHOSE.set(Some((on.clone(), folder.to_string())));
}

/// Makes a text in which these other computers can be named. That is only for what the companion of this PC wrote: a thread, or a server,
/// must lead nobody to the files of another computer.
pub fn naming<T>(others: &[Far], make: impl FnOnce() -> T) -> T {
    OTHERS.set(others.to_vec());
    let made = make();
    OTHERS.take();
    made
}

/// The computer that has a file of a question, and the address there. `on` has the question, and `others` are those that it can name.
pub fn asked_about(address: &str, on: &Entity<Swarm>, others: &[Far]) -> (Entity<Swarm>, String) {
    far(address, others).map_or((on.clone(), address.to_string()), |(f, path)| (f.on.clone(), path))
}

/// After it: the paths in it that have to be looked up on this PC, and those in a folder for files.
pub fn end() -> (Vec<String>, Vec<Wanted>) {
    HERE.set(false);
    WHOSE.set(None);
    (ASKED.take(), WANTED.take())
}

/// Who has the file that a conversation shows, its folder, and the address there. None elsewhere.
fn whose(address: &str) -> Option<(Entity<Swarm>, String, String)> {
    if address.starts_with(FAR) {
        OTHERS.with_borrow(|all| far(address, all).map(|(f, path)| (f.on.clone(), f.folder.clone(), path)))
    } else {
        WHOSE.with_borrow(|w| w.as_ref().map(|(on, folder)| (on.clone(), folder.clone(), address.to_string())))
    }
}

/// The same, for a card, and whether a click may look for it on this PC, as for a link: it is a full path outside of the folder for
/// files, as far as that is known. It is not looked up here. None for what is no file, such as "#top".
pub fn files_of(address: &str) -> Option<(Entity<Swarm>, String, bool)> {
    let (on, folder, path) = whose(address)?;
    let path = path.strip_prefix("file://").filter(|p| p.starts_with('/')).unwrap_or(&path).to_string();
    let outside = HERE.get() && full(address).is_some() && places(&path, &folder).is_empty();
    (!path.starts_with('#') && !path.contains("://")).then_some((on, path, outside))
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
    let (on, folder, address) = whose(address)?;
    if places(&address, &folder).is_empty() {
        return None;
    }
    KEPT.with_borrow_mut(|k| {
        let key = (on.entity_id(), address.clone());
        let (to, asked) = k.get(&key).cloned().unzip();
        let to = to.flatten();
        if asked.is_none_or(|a| a.elapsed() > FRESH) {
            k.insert(key, (to.clone(), Instant::now()));
            WANTED.with_borrow_mut(|w| match w.iter_mut().find(|w| w.on == on) {
                Some(w) => w.addresses.push(address),
                None => w.push(Wanted { on, folder, addresses: vec![address] }),
            });
        }
        to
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
            To::File(p) | To::Unseen(p, _) => OPENED.with_borrow(|o| o.as_ref().filter(|o| o.0 == *p && o.2.elapsed() < SAID).map_or(p.clone(), |o| o.1.clone().into())),
            To::Kept(k) => k.file.path.clone().into(),
            To::Page(a) | To::Nowhere(a) => a.clone(),
        }
    }

    pub fn open(&self, window: &mut Window, cx: &mut App) {
        let path = match self {
            To::Page(a) => return open_page(a, cx),
            To::Kept(k) => return k.on.update(cx, |_, cx| cx.emit(Filed::Open(k.file.clone()))),
            To::File(p) | To::Unseen(p, _) => p.clone(),
            To::Nowhere(_) => return,
        };
        let (done, got) = futures::channel::oneshot::channel();
        let name = path.to_string();
        let card = if let To::Unseen(_, card) = self { Some(card.clone()) } else { None };
        let gone = if card.is_some() { missing } else { |_: &str| "It is not there any more.".to_string() };
        std::thread::spawn(move || done.send(file(&name).ok_or_else(|| gone(&name)).and_then(|f| opening::open(&f))));
        let say = async move |cx: &mut gpui::AsyncWindowContext| {
            let Ok(got) = got.await else { return };
            if let Some(card) = card {
                let _ = card.update(cx, |c, _| *c = got.as_ref().err().cloned());
            }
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
