//! The files that were made in the open thread, task or conversation with the companion, and the one of them that is shown
//! beside it: what Swarm says of them, and what changes meanwhile. See "The files of a chat" in docs/api.md. home/beside.rs
//! shows them, and files.rs has all files of a computer.

use std::collections::BTreeMap;
use std::sync::{Arc, Mutex, PoisonError};

use gpui::{Context, Image, ImageFormat, RenderImage};

use crate::document::{Piece, pieces};
use crate::files::{File, Its, List, Version, Versions};
use crate::opening::{self, TEXT};
use crate::page::Site;
use crate::picture::{self, Picture};
use crate::state::Swarm;
use crate::swarm::Api;
use crate::video::Video;

/// A text with more bytes is not shown: all of it is laid out again whenever something moves.
const MOST_TEXT: u64 = 300_000;
/// Of Markdown each paragraph is laid out alone, which takes longer.
const MOST_MARKDOWN: u64 = 150_000;
const MOST_DRAWING: u64 = 3_000_000;
const MOST_PICTURE: u64 = 40_000_000;
/// For a page and for each file beside it: all of them stay in memory while it is open.
const MOST_PAGE: u64 = 40_000_000;

/// The files of what is open.
#[derive(Default)]
pub struct Made {
    of: String,
    pub read: bool,
    /// The Swarm there is too old to say it.
    pub old: bool,
    /// Why they could not be read.
    pub failed: String,
    /// Those that changed last first. Deleted ones too: they can come back.
    all: Vec<File>,
    /// What the list that was read has in it.
    seq: i64,
    /// How often the list was asked for, and whether an answer is on its way. What changes meanwhile waits for it.
    asked: u64,
    reading: bool,
    early: Vec<(i64, File)>,
}

impl Made {
    pub fn files(&self) -> impl Iterator<Item = &File> {
        self.all.iter().filter(|f| !f.now.deleted)
    }

    /// Like KeepFile in the Go client.
    fn put(&mut self, mut f: File) {
        let old = self.all.iter().position(|o| o.id == f.id).map(|i| self.all.remove(i));
        let mut its = old.and_then(|o| o.its).unwrap_or_default();
        // This one can be a new state of the same version.
        its.by.retain(|n| *n != f.now.n);
        its.maybe.retain(|n| *n != f.now.n);
        if f.now.by.as_ref().is_some_and(|m| m.is_of(&self.of)) {
            its.by.push(f.now.n);
        } else if f.now.maybe.iter().any(|m| m.is_of(&self.of)) {
            its.maybe.push(f.now.n);
        }
        if its.by.is_empty() && its.maybe.is_empty() {
            return;
        }
        f.its = Some(its);
        self.all.push(f);
        self.all.sort_by(|a, b| (b.now.at, &a.id).cmp(&(a.now.at, &b.id)));
    }
}

/// What the app can do with a file, by its name.
#[derive(Clone, Copy, PartialEq)]
pub enum Kind {
    Picture,
    Drawing,
    Markdown,
    /// Also what no name says: then its content decides.
    Text,
    Page,
    Video,
    Other,
}

impl Kind {
    /// Whether one with so many bytes is shown.
    pub fn fits(self, size: u64) -> bool {
        size <= match self {
            Kind::Picture => MOST_PICTURE,
            Kind::Drawing => MOST_DRAWING,
            Kind::Markdown => MOST_MARKDOWN,
            Kind::Text => MOST_TEXT,
            Kind::Page => MOST_PAGE,
            // It is read in pieces while it plays, so nothing is too large, and of another kind nothing is read.
            Kind::Video | Kind::Other => u64::MAX,
        }
    }
}

pub fn kind(path: &str) -> Kind {
    match opening::known(path) {
        ["image/svg+xml", ..] => Kind::Drawing,
        ["image/png" | "image/jpeg" | "image/gif" | "image/webp" | "image/bmp" | "image/tiff" | "image/vnd.microsoft.icon"] => Kind::Picture,
        ["text/html" | "application/xhtml+xml", ..] => Kind::Page,
        [t, ..] if t.starts_with("video/") => Kind::Video,
        ["text/markdown", ..] => Kind::Markdown,
        [] | [.., TEXT] => Kind::Text,
        _ => Kind::Other,
    }
}

/// What there is to see of a version.
pub enum What {
    Reading,
    Text(Vec<Piece>),
    Picture(Picture),
    Page(Paper),
    Video(Video),
    TooLarge,
    /// Why it is not shown.
    Not(String),
}

/// What the Chrome of this PC draws.
#[derive(Clone)]
pub enum Drawn {
    Page(Paper),
    Video(Video),
}

impl What {
    pub fn drawn(&self) -> Option<Drawn> {
        match self {
            What::Page(p) => Some(Drawn::Page(p.clone())),
            What::Video(v) => Some(Drawn::Video(v.clone())),
            _ => None,
        }
    }
}

impl Drawn {
    pub fn site(&self) -> Site {
        match self {
            Drawn::Page(p) => p.site(),
            Drawn::Video(v) => v.site(),
        }
    }

    pub fn is(&self, other: &Drawn) -> bool {
        match (self, other) {
            (Drawn::Page(a), Drawn::Page(b)) => a.is(b),
            (Drawn::Video(a), Drawn::Video(b)) => a.is(b),
            _ => false,
        }
    }
}

/// A web page in one state, with the files beside it that it asked for. What it has does not change: a new state is another one, so the
/// page is only drawn anew once all of that is here.
#[derive(Clone)]
pub struct Paper {
    api: Api,
    id: String,
    path: String,
    /// By their paths in the folder of all files. None while one is on its way, and if it did not arrive.
    files: Arc<Mutex<BTreeMap<String, Option<Sheet>>>>,
    failed: Arc<Mutex<String>>,
}

/// A file as the page got it. Without a body it is not there, or too large.
#[derive(Clone, Default)]
struct Sheet {
    hash: String,
    body: Option<Arc<Vec<u8>>>,
}

impl Sheet {
    fn read(api: &Api, f: Option<&File>) -> Result<Sheet, String> {
        let Some(f) = f else { return Ok(Sheet::default()) };
        let body = (f.now.size <= MOST_PAGE).then(|| {
            let mut got = vec![];
            api.content(&f.id, &f.now, &mut got).map(|()| Arc::new(got))
        });
        Ok(Sheet { hash: f.now.hash.clone(), body: body.transpose()? })
    }
}

impl Paper {
    /// Reads the page and what it used before, or gives nothing if all of that is the same. `old` is the older version to show.
    pub fn read(api: Api, file: &File, old: Option<&Version>, was: Option<Paper>) -> Result<Option<Paper>, String> {
        let had = was.as_ref().map(|w| lock(&w.files).clone()).unwrap_or_default();
        let mut paths: Vec<String> = had.keys().filter(|p| **p != file.path).cloned().collect();
        let mut files = BTreeMap::new();
        match old {
            Some(v) => {
                let page = match had.get(&file.path) {
                    Some(Some(page)) => page.clone(),
                    _ => Sheet::read(&api, Some(&File { now: v.clone(), ..file.clone() }))?,
                };
                files.insert(file.path.clone(), Some(page));
            }
            None => paths.push(file.path.clone()),
        }
        let now = if paths.is_empty() { vec![] } else { api.files_at(&paths)? };
        let mut same = was.is_some();
        for path in paths {
            let f = now.iter().find(|f| f.path == path);
            let sheet = match had.get(&path) {
                Some(Some(s)) if s.hash == f.map_or("", |f| &f.now.hash) => s.clone(),
                _ => {
                    same = false;
                    Sheet::read(&api, f)?
                }
            };
            files.insert(path, Some(sheet));
        }
        if files.get(&file.path).is_none_or(|p| p.as_ref().is_none_or(|p| p.body.is_none())) {
            return Err("The page is not there now, or it is too large.".into());
        }
        Ok((!same).then(|| Paper { api, id: file.id.clone(), path: file.path.clone(), files: Arc::new(Mutex::new(files)), failed: Default::default() }))
    }

    /// For the view. It gets what lies in the folder of the page or below, and nothing else.
    pub fn site(&self) -> Site {
        let (folder, name) = self.path.rsplit_once('/').map_or((String::new(), self.path.as_str()), |(f, n)| (format!("{f}/"), n));
        let (id, start, paper) = (self.id.clone(), name.to_string(), self.clone());
        Site { id, start, files: Arc::new(move |path| paper.give(format!("{folder}{path}"))), video: None }
    }

    fn give(&self, path: String) -> Result<Option<Vec<u8>>, String> {
        // From now on a change of it counts.
        let had = lock(&self.files).entry(path.clone()).or_default().clone();
        let sheet = match had {
            Some(sheet) => sheet,
            None => {
                let got = self.api.files_at(std::slice::from_ref(&path)).and_then(|l| Sheet::read(&self.api, l.first()));
                let sheet = got.inspect_err(|why| *lock(&self.failed) = why.clone())?;
                lock(&self.files).insert(path, Some(sheet.clone()));
                sheet
            }
        };
        Ok(sheet.body.map(|b| b.to_vec()))
    }

    /// The page asked for this file, and got another state of it.
    fn misses(&self, f: &File) -> bool {
        lock(&self.files).get(&f.path).is_some_and(|s| s.as_ref().is_none_or(|s| s.hash != f.now.hash))
    }

    /// The paths of what it asked for and got an answer to, and the hashes of that.
    pub fn used(&self) -> Vec<(String, String)> {
        lock(&self.files).iter().filter_map(|(path, s)| Some((path.clone(), s.as_ref()?.hash.clone()))).collect()
    }

    /// It has something from beside it.
    pub fn has_more(&self) -> bool {
        lock(&self.files).iter().any(|(path, s)| *path != self.path && s.as_ref().is_some_and(|s| s.body.is_some()))
    }

    /// Why something beside it did not arrive.
    pub fn failed(&self) -> String {
        lock(&self.failed).clone()
    }

    pub fn is(&self, other: &Paper) -> bool {
        Arc::ptr_eq(&self.files, &other.files)
    }
}

fn lock<T>(of: &Mutex<T>) -> std::sync::MutexGuard<'_, T> {
    of.lock().unwrap_or_else(PoisonError::into_inner)
}

/// The file that is shown.
pub struct Beside {
    /// The thread, task or companion that it is shown beside.
    of: String,
    /// As it is now.
    pub file: File,
    pub versions: Versions,
    /// The older version that is shown. None for the file as it is now.
    pub old: Option<Version>,
    pub what: What,
    /// Why the content is not there, or is not the newest.
    pub failed: String,
    /// The person folded it away.
    pub folded: bool,
    /// How often the content was asked for, whether an answer is on its way, and whether it changed meanwhile.
    asked: u64,
    loading: bool,
    again: bool,
}

impl Beside {
    pub fn version(&self) -> &Version {
        self.old.as_ref().unwrap_or(&self.file.now)
    }

    pub fn is_page(&self) -> bool {
        kind(&self.file.path) == Kind::Page
    }

    /// Why the content, or something that a page needs beside it, is not there or not the newest.
    pub fn trouble(&self) -> String {
        match &self.what {
            What::Page(p) if self.failed.is_empty() => p.failed(),
            _ => self.failed.clone(),
        }
    }
}

/// Not in the window: a large one takes long.
pub fn picture_of(bytes: Vec<u8>, kind: Kind, draw: impl FnOnce(Vec<u8>) -> Result<Arc<RenderImage>, String>) -> Result<Picture, String> {
    if kind == Kind::Drawing { picture::drawn(bytes, draw) } else { picture::read(&bytes) }
}

/// Reads a version and makes of it what can be shown.
fn see(api: &Api, id: &str, v: &Version, kind: Kind, draw: impl FnOnce(Vec<u8>) -> Result<Arc<RenderImage>, String>) -> Result<What, String> {
    let mut got = vec![];
    api.content(id, v, &mut got)?;
    let picture = match kind {
        Kind::Drawing | Kind::Picture => picture_of(got, kind, draw),
        _ => {
            let text = std::str::from_utf8(&got).ok().filter(|t| !t.contains('\0'));
            return Ok(match text {
                Some(t) => What::Text(pieces(t.trim_start_matches('\u{feff}'), kind == Kind::Markdown)),
                None => What::Not("This is no text, and of no kind that can be shown here.".into()),
            });
        }
    };
    Ok(picture.map_or_else(|why| What::Not(format!("This picture cannot be shown here: {why}.")), What::Picture))
}

impl Swarm {
    /// Something else can be open now.
    pub fn look_at_made(&mut self, cx: &mut Context<Self>) {
        let of = if self.example.is_some() { String::new() } else { self.open.clone() };
        if self.made.of != of {
            self.made = Made { of, asked: self.made.asked, ..Made::default() };
            self.read_made(cx);
        }
    }

    /// Something may have been missed.
    pub fn made_again(&mut self, cx: &mut Context<Self>) {
        self.read_made(cx);
        if let Some(b) = &mut self.beside {
            b.loading = false;
            // What lies beside a page can have changed meanwhile.
            if !b.failed.is_empty() || matches!(b.what, What::Reading | What::Page(_)) {
                self.read_beside(false, cx);
            }
            self.versions_beside(false, cx);
        }
    }

    pub fn read_made(&mut self, cx: &mut Context<Self>) {
        let m = &mut self.made;
        // What was asked before does not count any more.
        (m.asked, m.reading) = (m.asked + 1, false);
        m.early.clear();
        if m.of.is_empty() || self.api().is_none() {
            return;
        }
        let m = &mut self.made;
        m.reading = true;
        let (nth, of) = (m.asked, m.of.clone());
        let ask = move |api: Api| match api.all_files(&of)? {
            Some(l) => Ok(Some(l)),
            // Without this thread Swarm says the same as one that knows no files.
            None if api.some_files("", 1, None)?.is_some() => Ok(Some(List::default())),
            None => Ok(None),
        };
        self.asked(cx, ask, move |s, got, _| {
            let m = &mut s.made;
            if m.asked != nth {
                return;
            }
            m.reading = false;
            let early = std::mem::take(&mut m.early);
            let l = match got {
                Ok(Some(l)) => l,
                Ok(None) => return (m.read, m.old, m.failed) = (false, true, String::new()),
                Err(why) => return m.failed = why,
            };
            // One that does not know what belongs to a chat gives all files.
            let its = |f: &File| f.its.as_ref().is_some_and(|i: &Its| !i.by.is_empty() || !i.maybe.is_empty());
            m.old = !l.files.is_empty() && !l.files.iter().any(its);
            (m.read, m.failed, m.seq) = (!m.old, String::new(), l.seq);
            m.all = l.files.into_iter().filter(its).collect();
            for (_, x) in early.into_iter().filter(|(seq, _)| *seq > l.seq) {
                m.put(x);
            }
            // To open one with a program, also if the page with all files was never open.
            if !l.folder.is_empty() {
                s.files.folder = l.folder;
            }
        })
        .detach();
    }

    /// The stream told of a file.
    pub fn made_changed(&mut self, seq: i64, x: &File, cx: &mut Context<Self>) {
        let m = &mut self.made;
        if m.reading {
            m.early.push((seq, x.clone()));
        } else if m.read && seq > m.seq {
            m.put(x.clone());
        }
        if self.beside.as_ref().is_some_and(|b| b.file.id == x.id) {
            self.beside_is(x.clone(), cx);
            self.versions_beside(false, cx);
        } else if self.beside.as_ref().is_some_and(|b| matches!(&b.what, What::Page(p) if p.misses(x))) {
            self.read_beside(false, cx);
        }
    }

    /// The file that is shown beside what is open.
    pub fn beside(&self) -> Option<&Beside> {
        self.beside.as_ref().filter(|b| b.of == self.open && self.example.is_none())
    }

    pub fn show_beside(&mut self, file: &File, cx: &mut Context<Self>) {
        self.beside = Some(Beside {
            of: self.open.clone(),
            file: file.clone(),
            versions: Versions::of(&file.id),
            old: None,
            what: What::Reading,
            failed: String::new(),
            folded: false,
            asked: self.beside.as_ref().map_or(0, |b| b.asked),
            loading: false,
            again: false,
        });
        self.read_beside(true, cx);
        self.versions_beside(false, cx);
        cx.notify();
    }

    pub fn close_beside(&mut self, cx: &mut Context<Self>) {
        self.beside = None;
        cx.notify();
    }

    /// Shows this version of it.
    pub fn show_version(&mut self, v: &Version, cx: &mut Context<Self>) {
        let Some(b) = &mut self.beside else { return };
        if b.version().n != v.n {
            b.old = (v.n != b.file.now.n).then(|| v.clone());
            self.read_beside(true, cx);
        }
        cx.notify();
    }

    /// How the file is now.
    fn beside_is(&mut self, f: File, cx: &mut Context<Self>) {
        let Some(b) = &mut self.beside else { return };
        let same = b.file.now.hash == f.now.hash && b.file.now.deleted == f.now.deleted;
        b.file = f;
        if !same && b.old.is_none() {
            self.read_beside(false, cx);
        }
    }

    /// Reads its versions: the newest ones, or those before the ones that are there.
    pub fn versions_beside(&mut self, older: bool, cx: &mut Context<Self>) {
        let Some(b) = &mut self.beside else { return };
        let (id, before, nth) = b.versions.begin(older);
        let of = id.clone();
        self.asked(cx, move |api| api.versions(&id, before), move |s, got, cx| {
            let Some(b) = &mut s.beside else { return };
            // The stream can have said something newer already.
            if let Some(f) = b.versions.take(&of, older, nth, got).filter(|f| (f.now.at, f.now.n) >= (b.file.now.at, b.file.now.n)) {
                s.beside_is(f, cx);
            }
        })
        .detach();
    }

    /// Reads the content of the version that is shown. With `anew` it is another one than before; if not, what is there stays until
    /// the new state has come.
    pub fn read_beside(&mut self, anew: bool, cx: &mut Context<Self>) {
        let api = self.api();
        let there = api.is_some();
        let Some(b) = &mut self.beside else { return };
        if b.loading && !anew {
            b.again = true;
            return;
        }
        if anew {
            b.what = What::Reading;
        }
        (b.asked, b.loading, b.again) = (b.asked + 1, false, false);
        b.failed.clear();
        let (v, kind) = (b.version().clone(), kind(&b.file.path));
        let at_once = match kind {
            _ if v.deleted => Some(What::Reading),
            _ if !kind.fits(v.size) => Some(What::TooLarge),
            Kind::Other => Some(What::Not("This kind of file cannot be shown here.".into())),
            Kind::Video => api.map(|api| What::Video(Video::new(api, &b.file.id, &v))),
            _ => None,
        };
        if let Some(what) = at_once {
            return b.what = what;
        }
        if !there {
            return b.failed = crate::swarm::SILENT.into();
        }
        b.loading = true;
        let (nth, id, svg) = (b.asked, b.file.id.clone(), cx.svg_renderer());
        let draw = move |bytes| Image::from_bytes(ImageFormat::Svg, bytes).to_image_data(svg).map_err(|e| e.to_string());
        let (file, old) = (b.file.clone(), b.old.clone());
        let was = if let What::Page(p) = &b.what { Some(p.clone()) } else { None };
        let ask = move |api: Api| match kind {
            Kind::Page => Ok(Paper::read(api, &file, old.as_ref(), was)?.map(What::Page)),
            _ => see(&api, &id, &v, kind, draw).map(Some),
        };
        self.asked(cx, ask, move |s, got, cx| {
            let Some(b) = s.beside.as_mut().filter(|b| b.asked == nth) else { return };
            b.loading = false;
            match got {
                Ok(Some(what)) => b.what = what,
                Ok(None) => {}
                Err(why) => b.failed = why,
            }
            if b.again {
                s.read_beside(false, cx);
            }
        })
        .detach();
    }
}
