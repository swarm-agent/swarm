//! Where a click on text leads: to a page in the browser, or to a file of this PC, which opens as
//! on the page Files and never runs. Whether a file is there is looked up beside the window,
//! because a disk can be slow.

use std::cell::{Cell, RefCell};
use std::collections::HashMap;
use std::ops::Range;
use std::path::PathBuf;
use std::time::{Duration, Instant};

use gpui::{App, SharedString, Window};

use crate::opening;
use crate::providers::open_page;
use crate::written::{is_page, link, path};

#[derive(Clone, PartialEq)]
pub enum To {
    Page(SharedString),
    /// As it was written, so perhaps with "~".
    File(SharedString),
    /// Only its address is shown.
    Nowhere(SharedString),
}

/// After so long it is looked up again whether a file is there.
const FRESH: Duration = Duration::from_secs(5);
/// So long the file says under the mouse how it was opened.
const SAID: Duration = Duration::from_secs(10);

thread_local! {
    /// The text that is made now is of Swarm on this PC. A path on a server is none here.
    static HERE: Cell<bool> = const { Cell::new(false) };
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
pub fn begin(here: bool) {
    HERE.set(here);
}

/// After it: the paths in it that have to be looked up.
pub fn end() -> Vec<String> {
    HERE.set(false);
    ASKED.take()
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
            a if is_file(a) => To::File(a.to_string().into()),
            a => To::Nowhere(a.to_string().into()),
        }
    }

    pub fn opens(&self) -> bool {
        !matches!(self, To::Nowhere(_))
    }

    /// What is shown under the mouse.
    pub fn about(&self) -> SharedString {
        match self {
            To::File(p) => OPENED.with_borrow(|o| o.as_ref().filter(|o| o.0 == *p && o.2.elapsed() < SAID).map_or(p.clone(), |o| o.1.clone().into())),
            To::Page(a) | To::Nowhere(a) => a.clone(),
        }
    }

    pub fn open(&self, window: &mut Window, cx: &mut App) {
        let path = match self {
            To::Page(a) => return open_page(a, cx),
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
