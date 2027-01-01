//! The small picture of a web page that its card shows (attached.rs). The Chrome of this PC draws it once, one page at a time,
//! and it is kept on this PC until the page or something that it used is another one.

use std::collections::HashMap;
use std::fs::{self, DirBuilder, OpenOptions};
use std::io::Write;
use std::os::unix::fs::{DirBuilderExt, OpenOptionsExt};
use std::path::{Path, PathBuf};
use std::sync::{Arc, LazyLock, Mutex, PoisonError};
use std::time::SystemTime;

use futures::lock::{Mutex as Turns, OwnedMutexGuard};

use crate::beside::Paper;
use crate::files::File;
use crate::opening::cache;
use crate::page::shot;
use crate::picture::{self, Picture};
use crate::swarm::Api;

/// All pictures together take at most so much. Those that nobody saw for longest go first.
const MOST: u64 = 30_000_000;

/// The files that a page asked for, itself too: their paths, and the hashes of what it got. Without a hash there was none.
pub type Used = Vec<(String, String)>;

/// What there is for a card. Without a picture there will be none until something of it changes.
pub struct Cover {
    pub picture: Option<Picture>,
    pub used: Used,
}

/// Pages that could not be drawn, by their IDs. They are not tried again before the app starts anew.
static FAILED: LazyLock<Mutex<HashMap<String, Used>>> = LazyLock::new(Mutex::default);

pub type Turn = OwnedMutexGuard<()>;

/// Whoever has it may start a Chrome.
pub async fn turn() -> Turn {
    static ONE: LazyLock<Arc<Turns<()>>> = LazyLock::new(Arc::default);
    ONE.clone().lock_owned().await
}

/// What is there without drawing. None if the page has to be drawn.
pub fn kept(api: &Api, file: &File) -> Result<Option<Cover>, String> {
    let failed = FAILED.lock().unwrap_or_else(PoisonError::into_inner).get(&file.id).cloned();
    if let Some(used) = failed
        && is_same(api, &used)?
    {
        return Ok(Some(Cover { picture: None, used }));
    }
    let Some(at) = place(&file.id) else { return Ok(None) };
    let Some((used, picture)) = read(&at) else { return Ok(None) };
    if !is_same(api, &used)? {
        return Ok(None);
    }
    // It was seen now.
    let _ = fs::File::open(&at).and_then(|f| f.set_modified(SystemTime::now()));
    Ok(Some(Cover { picture: Some(picture), used }))
}

/// Draws it, which takes seconds. The turn ends once its Chrome is gone.
pub fn draw(api: Api, file: &File, _turn: Turn) -> Result<Cover, String> {
    // Another card can have had the same page.
    if let Some(c) = kept(&api, file)? {
        return Ok(c);
    }
    let none = Cover { picture: None, used: vec![] };
    if !shot::can() {
        return Ok(none);
    }
    let Some(paper) = Paper::read(api, file, None, None)? else { return Ok(none) };
    let got = shot::shot(paper.site()).and_then(|jpeg| match paper.failed() {
        why if why.is_empty() => picture::read(&jpeg).map(|p| (jpeg, p)),
        why => Err(why),
    });
    let used = paper.used();
    Ok(match got {
        Ok((jpeg, picture)) => {
            if let Err(e) = keep(&file.id, &used, &jpeg) {
                eprintln!("The picture of a page could not be kept: {e}");
            }
            Cover { picture: Some(picture), used }
        }
        Err(why) => {
            eprintln!("There is no picture of the page {}: {why}", file.path);
            FAILED.lock().unwrap_or_else(PoisonError::into_inner).insert(file.id.clone(), used.clone());
            Cover { picture: None, used }
        }
    })
}

fn is_same(api: &Api, used: &Used) -> Result<bool, String> {
    let paths: Vec<_> = used.iter().map(|(path, _)| path.clone()).collect();
    let now = api.files_at(&paths)?;
    Ok(used.iter().all(|(path, hash)| now.iter().find(|f| f.path == *path).map_or("", |f| &f.now.hash) == hash))
}

fn place(id: &str) -> Option<PathBuf> {
    let name: String = id.chars().map(|c| if c.is_ascii_alphanumeric() { c } else { '-' }).collect();
    Some(cache("pages")?.join(name))
}

/// One line with what the page used, and then the picture.
fn read(at: &Path) -> Option<(Used, Picture)> {
    let all = fs::read(at).ok()?;
    let end = all.iter().position(|b| *b == b'\n')?;
    Some((serde_json::from_slice(&all[..end]).ok()?, picture::read(&all[end + 1..]).ok()?))
}

fn keep(id: &str, used: &Used, jpeg: &[u8]) -> std::io::Result<()> {
    let Some(at) = place(id) else { return Ok(()) };
    let dir = at.parent().unwrap_or(&at);
    DirBuilder::new().recursive(true).mode(0o700).create(dir)?;
    // Only one is drawn at a time, but there can be another app.
    let draft = at.with_extension(format!("{}.new", std::process::id()));
    let mut f = OpenOptions::new().write(true).create(true).truncate(true).mode(0o600).open(&draft)?;
    let mut all = serde_json::to_vec(used)?;
    all.push(b'\n');
    all.extend(jpeg);
    f.write_all(&all).and_then(|()| fs::rename(&draft, &at)).inspect_err(|_| _ = fs::remove_file(&draft))?;
    forget(dir);
    Ok(())
}

fn forget(dir: &Path) {
    let mut all: Vec<_> = fs::read_dir(dir).into_iter().flatten().flatten().filter_map(|f| f.metadata().ok().and_then(|m| Some((m.modified().ok()?, m.len(), f.path())))).collect();
    all.sort_by(|a, b| b.0.cmp(&a.0));
    let mut size = 0;
    for (_, its, at) in all {
        size += its;
        if size > MOST {
            let _ = fs::remove_file(at);
        }
    }
}
