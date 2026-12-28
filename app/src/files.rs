//! The files that agents and chats made on one computer, with their versions: what Swarm there says of them, and what
//! changes while somebody looks. See docs/files.md, and "Files" in docs/api.md. home/files.rs shows them.

use std::time::Duration;

use gpui::{Context, Task};
use serde::Deserialize;

use crate::state::Swarm;
use crate::swarm::Api;

/// Swarm gives at most so many files at once.
const MOST: usize = 1000;
/// Versions are read so many at a time.
const SOME: usize = 100;
/// What no event tells, such as that the disk is full, is asked so often while the page is open.
const AGAIN: Duration = Duration::from_secs(5);

/// A file with its newest version.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct File {
    pub id: String,
    /// In the folder.
    pub path: String,
    pub tags: Vec<String>,
    #[serde(flatten)]
    pub now: Version,
}

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Version {
    /// 1 is the oldest.
    pub n: i64,
    /// When Swarm saw it, and when it was changed by what the file itself says, or 0.
    pub at: i64,
    pub modified: i64,
    pub size: u64,
    /// Of the content. That of the newest version can still change.
    pub hash: String,
    /// The file was deleted then, so there is no content.
    pub deleted: bool,
    /// Who made it. That is certain.
    pub by: Option<Maker>,
    /// Agents that can have made it, or somebody else.
    pub maybe: Vec<Maker>,
    /// States that it replaced, but that can have been somebody else's. Swarm keeps them.
    pub aside: usize,
}

#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Maker {
    pub kind: String,
    pub title: String,
}

impl Version {
    /// When it was changed. It cannot be later than Swarm saw it.
    pub fn when(&self) -> i64 {
        if self.modified > 0 { self.modified.min(self.at) } else { self.at }
    }
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct List {
    seq: i64,
    folder: String,
    files: Vec<File>,
    wrong: String,
}

#[derive(Default, Deserialize)]
#[serde(default)]
struct Kept {
    versions: Vec<Version>,
}

/// The versions of one file, the newest first.
#[derive(Default)]
pub struct Versions {
    pub id: String,
    pub list: Vec<Version>,
    pub reading: bool,
    pub failed: String,
    /// How often the newest ones were asked for. An answer that comes late has an old state of the newest.
    asked: u64,
}

impl Versions {
    /// There are older ones that were not read.
    pub fn has_more(&self) -> bool {
        self.list.last().is_some_and(|v| v.n > 1)
    }
}

/// All files of a computer.
#[derive(Default)]
pub struct Shelf {
    /// The page is open.
    shown: bool,
    /// They were read once, and follow what changes.
    pub read: bool,
    /// The Swarm there is too old to have any.
    pub old: bool,
    /// Why they could not be read.
    pub failed: String,
    /// Why some changes are not kept there now.
    pub wrong: String,
    /// Where they are on that computer.
    pub folder: String,
    /// Also those that were deleted.
    pub all: Vec<File>,
    pub versions: Versions,
    /// What the list that was read has in it.
    seq: i64,
    /// How often the list was asked for, and whether an answer is on its way. What changes meanwhile waits for it.
    asked: u64,
    reading: bool,
    early: Vec<(i64, File)>,
    look: Option<Task<()>>,
}

impl Shelf {
    fn put(&mut self, f: File) {
        match self.all.iter_mut().find(|o| o.id == f.id) {
            Some(o) => *o = f,
            None => self.all.push(f),
        }
    }
}

/// It goes into a path of the API, and a server can say anything.
fn good(id: &str) -> bool {
    !id.is_empty() && id.bytes().all(|b| b.is_ascii_alphanumeric())
}

impl Api {
    /// One page of files, deleted ones too. None from a Swarm that is too old.
    fn some_files(&self, limit: usize, after: Option<&File>) -> Result<Option<List>, String> {
        let after = match after {
            Some(f) if good(&f.id) => format!("&before={}&before_id={}", f.now.at, f.id),
            Some(_) => return Err("Swarm gave a file without a proper ID.".into()),
            None => String::new(),
        };
        let path = format!("/files?deleted=true&limit={limit}{after}");
        match self.ask("GET", &path, None)? {
            (404, _) => Ok(None),
            got => Api::read(got, "/files").map(Some),
        }
    }

    /// All of them, however many there are. What changes meanwhile comes with the stream, after the `seq` of the first page.
    fn all_files(&self) -> Result<Option<List>, String> {
        let Some(mut all) = self.some_files(MOST, None)? else { return Ok(None) };
        let mut got = all.files.len();
        while got == MOST {
            let Some(more) = self.some_files(MOST, all.files.last())? else { break };
            got = more.files.len();
            all.files.extend(more.files);
        }
        Ok(Some(all))
    }

    fn versions(&self, id: &str, before: i64) -> Result<Kept, String> {
        if !good(id) {
            return Err("Swarm gave a file without a proper ID.".into());
        }
        self.call("GET", &format!("/files/{id}?before={before}&limit={SOME}"), None)
    }

    /// The content of a version.
    pub fn content(&self, id: &str, v: &Version, to: &mut std::fs::File) -> Result<(), String> {
        if !good(id) {
            return Err("Swarm gave a file without a proper ID.".into());
        }
        let path = format!("/files/{id}/versions/{}", v.n);
        match self.ask("GET", &path, None)? {
            (200, from) => crate::opening::take(from, to, v.size),
            got => Err(Api::read::<serde_json::Value>(got, &path).err().unwrap_or("Swarm gave no proper answer".into())),
        }
    }
}

impl Swarm {
    /// The page with the files is open, or not any more.
    pub fn show_files(&mut self, yes: bool, cx: &mut Context<Self>) {
        self.files.shown = yes;
        if !yes {
            self.files.look = None;
        } else if self.files.look.is_none() {
            self.files.look = Some(cx.spawn(async move |this, cx| {
                while this.update(cx, |s, cx| s.look_at_files(cx)).is_ok() {
                    cx.background_executor().timer(AGAIN).await;
                }
            }));
        }
    }

    fn look_at_files(&mut self, cx: &mut Context<Self>) {
        if self.example.is_some() || !self.loaded || !self.is_up() || self.files.reading || self.files.old {
            return;
        }
        if !self.files.read {
            return self.read_files(cx);
        }
        self.asked(cx, |api| api.some_files(1, None), |s, got, _| {
            if let Ok(Some(l)) = got {
                (s.files.wrong, s.files.folder) = (l.wrong, l.folder);
            }
        })
        .detach();
    }

    /// Something may have been missed, or nothing was read yet. Nobody needs the files before the page was open once.
    pub fn files_again(&mut self, cx: &mut Context<Self>) {
        self.files.old = false;
        if self.files.shown || self.files.read {
            self.read_files(cx);
        }
    }

    fn read_files(&mut self, cx: &mut Context<Self>) {
        if self.api().is_none() {
            return;
        }
        let f = &mut self.files;
        (f.asked, f.reading) = (f.asked + 1, true);
        f.early.clear();
        let nth = f.asked;
        self.asked(cx, |api| api.all_files(), move |s, got, cx| {
            let f = &mut s.files;
            if f.asked != nth {
                return;
            }
            f.reading = false;
            let early = std::mem::take(&mut f.early);
            match got {
                Ok(Some(l)) => {
                    (f.read, f.old, f.failed) = (true, false, String::new());
                    (f.seq, f.folder, f.wrong, f.all) = (l.seq, l.folder, l.wrong, l.files);
                    for (_, x) in early.into_iter().filter(|(seq, _)| *seq > l.seq) {
                        f.put(x);
                    }
                    if !f.versions.id.is_empty() {
                        s.read_versions(false, cx);
                    }
                }
                Ok(None) => *f = Shelf { old: true, shown: f.shown, asked: f.asked, look: f.look.take(), ..Shelf::default() },
                // It is tried again while the page is open.
                Err(why) => (f.failed, f.read) = (why, false),
            }
        })
        .detach();
    }

    /// The stream told of a file.
    pub fn file_changed(&mut self, seq: i64, x: File, cx: &mut Context<Self>) {
        let f = &mut self.files;
        if f.reading {
            f.early.push((seq, x));
        } else if f.read && seq > f.seq {
            let open = f.versions.id == x.id;
            f.put(x);
            if open {
                self.read_versions(false, cx);
            }
        }
    }

    /// Shows the versions of a file, or hides them if they are shown.
    pub fn show_versions(&mut self, id: &str, cx: &mut Context<Self>) {
        let id = if self.files.versions.id == id { "" } else { id };
        self.files.versions = Versions { id: id.into(), asked: self.files.versions.asked, ..Versions::default() };
        if !id.is_empty() {
            self.read_versions(false, cx);
        }
        cx.notify();
    }

    /// Reads the newest ones, or those before the ones that are there.
    pub fn read_versions(&mut self, older: bool, cx: &mut Context<Self>) {
        let v = &mut self.files.versions;
        let before = v.list.last().filter(|_| older).map_or(0, |v| v.n);
        (v.reading, v.failed) = (true, String::new());
        let id = v.id.clone();
        let asked = id.clone();
        v.asked += !older as u64;
        let nth = v.asked;
        self.asked(cx, move |api| api.versions(&asked, before), move |s, got, _| {
            let v = &mut s.files.versions;
            if v.id != id || !older && v.asked != nth {
                return;
            }
            v.reading = false;
            match got {
                Ok(k) => {
                    // Between the new ones and those that were there none may be missing.
                    if !older && k.versions.last().is_some_and(|l| v.list.first().is_some_and(|f| f.n + 1 < l.n)) {
                        v.list.clear();
                    }
                    v.list.retain(|o| k.versions.iter().all(|x| x.n != o.n));
                    v.list.extend(k.versions);
                    v.list.sort_by_key(|x| -x.n);
                }
                Err(why) => v.failed = why,
            }
        })
        .detach();
    }
}
