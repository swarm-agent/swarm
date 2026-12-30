//! Files that the person drops onto a chat or pastes: where they go while they are held over it, and those at the box until they are sent.
//! They belong to the words in the box: both go along to another chat, wait together, and come back together if a message did not arrive.
//! A file on this PC is named to the Swarm here by its place. To a Swarm elsewhere it is brought first, and so is what was pasted; until
//! all of it is there nothing leaves the box. What a file is for a model, and how it is brought, is in sent.rs.

use std::collections::HashMap;
use std::io::Write;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::sync::atomic::Ordering::Relaxed;
use std::time::{Duration, SystemTime};

use futures::channel::oneshot;
use gpui::prelude::*;
use gpui::{AnyElement, ClipboardEntry, Context, Div, EntityId, ExternalPaths, Focusable, FontWeight, Image, ImageFormat, ObjectFit, RenderImage, ScrollHandle, Task, div, img, px};
use serde_json::{Value, json};

use crate::app::App;
use crate::beside::{Kind as Shows, kind as shows, picture_of};
use crate::home::{Page, much};
use crate::icons::icon;
use crate::kit::*;
use crate::opening;
use crate::questions::Goes;
use crate::sent::{File, Kind, MOST, Not, Way, misses};
use crate::state::{Swarm, now};
use crate::swarm::Api;
use crate::text_input::file_uris;

/// A small picture at the box is a square of this size, and has twice as many dots to each side.
const SMALL: f32 = 36.;
/// The files at the box take no more than this, and scroll.
const HIGH: f32 = 160.;
/// How far files on their way are is shown anew so often.
const TICK: Duration = Duration::from_millis(200);
/// What a file is dropped onto.
const GROUND: &str = "drop";

/// How a file is now: its size, and when it was changed.
type State = (u64, Option<SystemTime>);

/// A file at the box.
#[derive(Clone)]
pub struct Dropped {
    id: u64,
    pub name: String,
    /// On this PC. What was pasted is in a folder of the app.
    pub path: PathBuf,
    pub pasted: bool,
    state: State,
    small: Option<Arc<RenderImage>>,
    /// The Swarms that it was brought to, how it was then, and what it is there.
    there: Vec<(EntityId, State, File)>,
}

impl Dropped {
    /// For a message to this Swarm.
    pub fn on(&self, swarm: EntityId) -> Value {
        match self.there.iter().find(|t| t.0 == swarm) {
            Some((_, _, f)) => json!({"path": f.path, "from": f.from, "pasted": f.pasted}),
            None => json!({"path": self.path, "from": "", "pasted": false}),
        }
    }

    /// It has to be brought there again.
    pub fn forget(&mut self, swarm: EntityId) {
        self.there.retain(|t| t.0 != swarm);
    }

    fn is_on(&self, swarm: EntityId) -> bool {
        self.there.iter().any(|t| t.0 == swarm && state(&self.path).is_ok_and(|now| now == t.1))
    }
}

/// Whether both are the same files.
pub fn are(a: &[Dropped], b: &[Dropped]) -> bool {
    a.len() == b.len() && a.iter().zip(b).all(|(a, b)| a.id == b.id)
}

/// "a.png, b.png and 3 more"
pub fn names<'a>(all: impl Iterator<Item = &'a str>) -> String {
    let all: Vec<_> = all.collect();
    match &all[..] {
        [] => String::new(),
        [one] => one.to_string(),
        [one, two] => format!("{one} and {two}"),
        [one, two, rest @ ..] => format!("{one}, {two} and {} more", rest.len()),
    }
}

/// Files on their way to a Swarm.
struct Bringing {
    n: u64,
    way: Arc<Way>,
    name: String,
    to: String,
    size: u64,
    _tick: Task<()>,
}

impl Drop for Bringing {
    fn drop(&mut self) {
        self.way.stop.store(true, Relaxed);
    }
}

#[derive(Default)]
pub struct Dropping {
    pub files: Vec<Dropped>,
    /// Numbers for files, and for each time that some are brought.
    last: u64,
    /// Why something that was dropped is not among them.
    refused: String,
    bringing: Option<Bringing>,
    /// What waits with a draft, by its thread. See `drafts` in companion.rs.
    drafts: HashMap<String, Vec<Dropped>>,
    scroll: ScrollHandle,
}

impl Dropping {
    /// These are on their way in a message.
    pub fn gone(&mut self, files: &[Dropped], cx: &mut gpui::App) {
        for f in files {
            f.small.iter().for_each(|p| cx.drop_image(p.clone(), None));
            self.files.retain(|o| o.id != f.id);
        }
        self.refused.clear();
    }
}

fn state(path: &Path) -> Result<State, String> {
    let m = std::fs::metadata(path).map_err(|e| if e.kind() == std::io::ErrorKind::NotFound { "is not there any more".to_string() } else { format!("cannot be read: {e}") })?;
    match () {
        _ if m.is_dir() => Err("is a folder, and only files go along".into()),
        _ if !m.is_file() => Err("is no ordinary file".into()),
        _ => Ok((m.len(), m.modified().ok())),
    }
}

/// What is dropped, as far as it can go along.
fn look((path, pasted): (PathBuf, bool)) -> Result<Dropped, String> {
    let name = path.file_name().unwrap_or(path.as_os_str()).to_string_lossy().into_owned();
    if path.to_str().is_none() {
        return Err(format!("{name} cannot go along, because its name or folder has letters that are none."));
    }
    let state = state(&path).and_then(|s| std::fs::File::open(&path).map(|_| s).map_err(|e| format!("cannot be read: {e}"))).map_err(|why| format!("{name} {why}."))?;
    Ok(Dropped { id: 0, name, path, pasted, state, small: None, there: vec![] })
}

/// None if it is no picture that can be shown.
fn small(path: &Path, size: u64, draw: impl FnOnce(Vec<u8>) -> Result<Arc<RenderImage>, String>) -> Option<Arc<RenderImage>> {
    let kind = shows(&path.to_string_lossy());
    if !matches!(kind, Shows::Picture | Shows::Drawing) || !kind.fits(size) {
        return None;
    }
    let p = picture_of(std::fs::read(path).ok()?, kind, draw).ok()?;
    Some(p.smaller(SMALL as u32 * 2).image)
}

/// The files that somebody copied in a file manager.
fn copied(text: &str) -> Vec<PathBuf> {
    let all: Vec<PathBuf> = file_uris(text).iter().flat_map(|t| t.lines()).map(PathBuf::from).collect();
    // The place of a folder is text, as before.
    if all.iter().all(|p| p.is_absolute()) && all.iter().any(|p| p.is_file()) { all } else { vec![] }
}

/// What was copied has no name.
fn keep(p: &Image) -> Result<PathBuf, String> {
    let end = match p.format {
        ImageFormat::Png => "png",
        ImageFormat::Jpeg => "jpg",
        ImageFormat::Webp => "webp",
        ImageFormat::Gif => "gif",
        ImageFormat::Svg => "svg",
        ImageFormat::Bmp => "bmp",
        ImageFormat::Tiff => "tiff",
    };
    opening::copy(&format!("pasted-{}", now()), &format!("pasted.{end}"), |f| f.write_all(&p.bytes).map_err(|e| e.to_string()))
}

impl Swarm {
    /// It knows files in messages. None while its models are not known.
    fn takes_files(&self) -> Option<bool> {
        let mut all = self.providers.values().flat_map(|p| &p.models).peekable();
        all.peek()?;
        Some(all.any(|m| m.takes.is_some()))
    }
}

impl App {
    /// Neither words nor files are in the box.
    pub fn box_is_free(&self, cx: &gpui::App) -> bool {
        self.input.read(cx).is_empty() && self.dropped.files.is_empty()
    }

    pub fn nothing_to_send(&self, cx: &gpui::App) -> bool {
        self.input.read(cx).text().trim().is_empty() && self.dropped.files.is_empty()
    }

    /// The Swarm of the open chat is too old for files.
    fn is_too_old(&self, cx: &gpui::App) -> bool {
        self.swarm.read(cx).takes_files() == Some(false)
    }

    /// Puts files at the box, each with whether it was pasted.
    pub fn take_files(&mut self, all: Vec<(PathBuf, bool)>, cx: &mut Context<Self>) {
        self.dropped.refused.clear();
        cx.notify();
        let looked = cx.background_executor().spawn(async move { all.into_iter().map(look).collect::<Vec<_>>() });
        cx.spawn(async move |this, cx| {
            let looked = looked.await;
            let _ = this.update(cx, |a, cx| a.put_files(looked, cx));
        })
        .detach();
    }

    fn put_files(&mut self, all: Vec<Result<Dropped, String>>, cx: &mut Context<Self>) {
        let (mut refused, mut over) = (vec![], 0);
        for f in all {
            match f {
                Err(why) => refused.push(why),
                Ok(f) if self.dropped.files.iter().any(|o| o.path == f.path) => {}
                Ok(_) if self.dropped.files.len() == MOST => over += 1,
                Ok(f) => {
                    self.dropped.last += 1;
                    let id = self.dropped.last;
                    self.show_small(id, f.path.clone(), f.state.0, cx);
                    self.dropped.files.push(Dropped { id, ..f });
                }
            }
        }
        if over > 0 {
            refused.push(format!("At most {MOST} files go with one message, so {over} {} left out.", if over == 1 { "was" } else { "were" }));
        }
        let more = refused.len().saturating_sub(3);
        refused.truncate(3);
        refused.extend((more > 0).then(|| format!("{more} more cannot go along either.")));
        self.dropped.refused = refused.join(" ");
        cx.notify();
    }

    fn show_small(&self, id: u64, path: PathBuf, size: u64, cx: &mut Context<Self>) {
        let svg = cx.svg_renderer();
        let draw = move |bytes| Image::from_bytes(ImageFormat::Svg, bytes).to_image_data(svg).map_err(|e| e.to_string());
        let drawn = cx.background_executor().spawn(async move { small(&path, size, draw) });
        cx.spawn(async move |this, cx| {
            let Some(p) = drawn.await else { return };
            let _ = this.update(cx, |a, cx| {
                if let Some(f) = a.dropped.files.iter_mut().find(|f| f.id == id) {
                    f.small = Some(p);
                    cx.notify();
                }
            });
        })
        .detach();
    }

    /// What was copied goes to the box if it is a picture, or files. If it is text, this says no.
    pub fn paste_files(&mut self, cx: &mut Context<Self>) -> bool {
        let Some(item) = cx.read_from_clipboard() else { return false };
        let files = item.text().map(|t| copied(&t)).unwrap_or_default();
        if !files.is_empty() {
            self.take_files(files.into_iter().map(|p| (p, false)).collect(), cx);
            return true;
        }
        let Some(p) = item.into_entries().find_map(|e| if let ClipboardEntry::Image(p) = e { Some(p) } else { None }) else { return false };
        let kept = cx.background_executor().spawn(async move { keep(&p) });
        cx.spawn(async move |this, cx| {
            let kept = kept.await;
            let _ = this.update(cx, |a, cx| match kept {
                Ok(path) => a.take_files(vec![(path, true)], cx),
                Err(why) => {
                    a.dropped.refused = format!("The picture could not be pasted. {why}");
                    cx.notify();
                }
            });
        })
        .detach();
        true
    }

    fn take_away(&mut self, id: u64, cx: &mut Context<Self>) {
        self.dropped.bringing = None;
        let gone: Vec<_> = self.dropped.files.iter().filter(|f| f.id == id).cloned().collect();
        self.dropped.gone(&gone, cx);
        if self.box_is_free(cx) {
            self.kept = None;
        }
        cx.notify();
    }

    /// They wait with the draft of this thread.
    pub fn leave_files(&mut self, of: String) {
        self.dropped.bringing = None;
        let files = std::mem::take(&mut self.dropped.files);
        self.dropped.drafts.insert(of, files);
    }

    pub fn find_files(&mut self, of: &str) {
        self.dropped.files = self.dropped.drafts.remove(of).unwrap_or_default();
    }

    /// The files for the message that is sent now. None if it cannot go yet: then all of it stays in the box, and the person is told.
    pub fn files_along(&mut self, cx: &mut Context<Self>) -> Option<Vec<Dropped>> {
        let words = !self.input.read(cx).text().trim().is_empty();
        if self.dropped.files.is_empty() {
            return Some(vec![]);
        }
        if let Some(why) = self.stay(cx) {
            // The words go without them.
            if !words {
                self.keep(format!("Not sent: {why}"), None, cx);
            }
            return words.then(Vec::new);
        }
        if self.dropped.bringing.is_some() {
            return None;
        }
        if self.is_too_old(cx) {
            let there = self.all.there(&self.swarm, cx);
            self.keep(format!("Not sent: Swarm on {there} is too old for files. Everything is still in the box."), None, cx);
            return None;
        }
        let (on, here) = (self.swarm.entity_id(), self.swarm.read(cx).place.server.is_none());
        let missing: Vec<_> = self.dropped.files.iter().filter(|f| (f.pasted || !here) && !f.is_on(on)).cloned().collect();
        if missing.is_empty() {
            return Some(self.dropped.files.clone());
        }
        self.bring(missing, cx);
        None
    }

    /// Why files stay in the box although words go.
    fn stay(&self, cx: &Context<Self>) -> Option<&'static str> {
        match self.box_goes(cx) {
            Goes::Answer(..) => Some("files cannot go along with an answer. They stay here for your next message."),
            _ if self.is_voiced(cx) => Some("files do not go along in voice mode. They stay here until you leave it."),
            _ => None,
        }
    }

    /// Brings these to the open Swarm, and then sends what is in the box if that is still the same.
    fn bring(&mut self, files: Vec<Dropped>, cx: &mut Context<Self>) {
        let on = self.swarm.clone();
        let Some(api) = on.read(cx).api() else { return };
        self.dropped.last += 1;
        self.kept = None;
        let (n, way) = (self.dropped.last, Arc::new(Way::default()));
        let tick = cx.spawn(async move |this, cx| {
            loop {
                cx.background_executor().timer(TICK).await;
                if this.update(cx, |_, cx| cx.notify()).is_err() {
                    return;
                }
            }
        });
        self.dropped.bringing = Some(Bringing { n, way: way.clone(), name: names(files.iter().map(|f| f.name.as_str())), to: self.all.there(&on, cx), size: files.iter().map(|f| f.state.0).sum(), _tick: tick });
        cx.notify();
        let was = (on.read(cx).open.clone(), self.input.read(cx).text(), self.dropped.files.clone());
        let (done, got) = oneshot::channel();
        std::thread::spawn(move || {
            let mut there = vec![];
            for f in files {
                match one(&api, &f, &way) {
                    Ok((state, file)) => there.push((f.id, state, file)),
                    Err(why) => return done.send((there, Some(format!("{} did not arrive. {why}", f.name)))),
                }
            }
            done.send((there, None))
        });
        cx.spawn(async move |this, cx| {
            let (there, wrong) = got.await.unwrap_or((vec![], Some("They did not arrive.".into())));
            let _ = this.update(cx, |a, cx| {
                for (id, state, file) in there {
                    if let Some(f) = a.dropped.files.iter_mut().find(|f| f.id == id) {
                        f.forget(on.entity_id());
                        f.there.push((on.entity_id(), state, file));
                    }
                }
                // Stopped, or on the way to another one already.
                if a.dropped.bringing.as_ref().is_none_or(|b| b.n != n) {
                    return;
                }
                a.dropped.bringing = None;
                cx.notify();
                let same = a.swarm == on && on.read(cx).open == was.0 && a.input.read(cx).text() == was.1 && are(&a.dropped.files, &was.2);
                match wrong {
                    Some(why) => a.keep(format!("Not sent: {why} Everything is still in the box, and Enter tries it again."), None, cx),
                    None if same => a.send_box(cx),
                    None => a.keep("Not sent, because something changed while the files were on their way. Everything is still in the box, and Enter sends it.".into(), None, cx),
                }
            });
        })
        .detach();
    }

    /// Where files that are dropped now go, or why they cannot.
    fn drop_goes(&self, cx: &Context<Self>) -> Result<(String, Option<String>), &'static str> {
        let s = self.swarm.read(cx);
        if s.example.is_some() {
            return Err("This is an example, so nothing can be sent here.");
        }
        if s.is_resting() {
            return Err("This companion rests, so nothing can be sent here.");
        }
        if self.is_voiced(cx) {
            return Err("Files do not go along in voice mode. Leave it first.");
        }
        let to = match s.world().session(&s.open) {
            Some(x) if x.is_companion() => s.world().companion_name(),
            Some(x) if x.is_agent() => format!("the agent “{}”", x.name()),
            Some(x) => format!("“{}”", x.name()),
            None if self.companion.awaited => "your companion".into(),
            None => "a new thread".into(),
        };
        let to = match self.all.label(&self.swarm, cx) {
            Some(place) => format!("{to} on {place}"),
            None => to,
        };
        let but = match () {
            _ if self.is_too_old(cx) => Some(format!("Swarm on {} is too old for files, so they cannot be sent there.", self.all.there(&self.swarm, cx))),
            _ if matches!(self.box_goes(cx), Goes::Answer(..)) => Some("Files cannot go along with an answer. They wait at the box for your next message.".into()),
            _ => None,
        };
        Ok((to, but))
    }

    /// Files can be dropped anywhere on this. While they are held over it, it says where they go.
    pub fn takes_drops(&self, on: Div, cx: &Context<Self>) -> Div {
        if self.page != Page::Thread {
            return on;
        }
        let t = self.theme;
        let goes = self.drop_goes(cx);
        let can = goes.is_ok();
        let (head, about) = match goes {
            Ok((to, but)) => (format!("Drop them into your message to {to}"), Some(but.unwrap_or("They go to the box first. Nothing is sent yet.".into()))),
            Err(why) => (why.to_string(), None),
        };
        let words = col().min_w_0().items_center().gap(px(8.)).max_w(px(460.)).px(px(24.)).text_center().child(icon("files", 34., if can { t.accent } else { t.faint })).child(div().text_size(px(18.)).line_height(px(25.)).font_weight(FontWeight::BOLD).child(head)).children(about.map(|a| crate::kit::small(&t, a).w(px(300.))));
        let frame = row().size_full().justify_center().rounded(t.round(14.)).border_2().border_dashed().border_color(if can { t.accent } else { t.strong }).child(words);
        let place = div()
            .absolute()
            .top_0()
            .left_0()
            .size_full()
            .p(px(14.))
            .overflow_hidden()
            .bg(t.bg.opacity(0.93))
            .invisible()
            .group_drag_over::<ExternalPaths>(GROUND, |s| s.visible())
            .on_drop(cx.listener(move |a, files: &ExternalPaths, window, cx| {
                if can {
                    a.take_files(files.paths().iter().map(|p| (p.clone(), false)).collect(), cx);
                    window.focus(&a.input.focus_handle(cx));
                }
            }))
            .child(frame);
        on.relative().group(GROUND).child(place)
    }

    /// In the box, above the words: the files that go along, how they go, and what is in the way.
    pub fn files_line(&self, cx: &Context<Self>) -> Option<Div> {
        let (t, d) = (self.theme, &self.dropped);
        if d.files.is_empty() && d.refused.is_empty() {
            return None;
        }
        let tiles = d.files.iter().map(|f| {
            let id = f.id;
            let away = link(&t, ("take-away", id as usize), "×").text_size(px(16.)).px(px(6.)).tooltip(self.tip("Take it away")).on_click(cx.listener(move |a, _, _, cx| a.take_away(id, cx)));
            tile(&t, f).child(away)
        });
        let list = div().id("dropped").w_full().max_h(px(HIGH)).overflow_y_scroll().track_scroll(&d.scroll).child(div().flex().flex_wrap().gap(px(6.)).children(tiles));
        let mut lines: Vec<AnyElement> = vec![];
        if !d.refused.is_empty() {
            lines.push(small_text(&t, d.refused.clone()).text_color(t.err).into_any_element());
        }
        if let Some(b) = &d.bringing {
            let line = format!("Bringing {} to {}: {} of {}", b.name, b.to, much(b.way.done.load(Relaxed).min(b.size)), much(b.size));
            let stop = link(&t, "stop-bringing", "Stop").on_click(cx.listener(|a, _, _, cx| {
                a.dropped.bringing = None;
                cx.notify();
            }));
            lines.push(row().w_full().gap(px(8.)).child(working(&t, line).flex_1().min_w_0()).child(stop).into_any_element());
        } else if !d.files.is_empty() {
            lines.extend(self.how_they_go(cx).into_iter().map(|l| small_text(&t, l).into_any_element()));
        }
        Some(col().w_full().gap(px(5.)).px(px(7.)).py(px(3.)).when(!d.files.is_empty(), |c| c.child(list)).children(lines))
    }

    fn how_they_go(&self, cx: &Context<Self>) -> Vec<String> {
        let s = self.swarm.read(cx);
        if let Some(why) = self.stay(cx) {
            let mut why = why.to_string();
            why[..1].make_ascii_uppercase();
            return vec![why];
        }
        if self.is_too_old(cx) {
            return vec![format!("Swarm on {} is too old for files. It has to be newer before these can be sent there.", self.all.there(&self.swarm, cx))];
        }
        let id = s.chosen_model(&s.composer_model()).model;
        // While the models are still being read, nothing can be sent either.
        if id.is_empty() || s.takes_files().is_none() {
            return vec![];
        }
        let (model, takes) = (s.model_name(&id), s.model(&id).and_then(|m| m.takes.as_ref()));
        let mut all: Vec<(Kind, Not, Vec<&str>)> = vec![];
        let mut read = vec![]; // PDFs that the model gets
        for f in &self.dropped.files {
            let kind = Kind::of(&f.name);
            let Some(not) = misses(takes, &f.name, f.state.0) else {
                if kind == Kind::Pdf {
                    read.push(f.name.as_str());
                }
                continue;
            };
            match all.iter_mut().find(|x| (x.0, x.1) == (kind, not)) {
                Some(x) => x.2.push(&f.name),
                None => all.push((kind, not, vec![&f.name])),
            }
        }
        let paid = takes.and_then(|t| t.paid_pdf()).filter(|_| !read.is_empty());
        let paid = paid.map(|price| format!("{model} cannot read PDFs itself, so a paid service will read {}. That costs {price}.", names(read.into_iter())));
        all.into_iter()
            .map(|(kind, not, files)| {
                let goes = if files.len() == 1 { "goes along as a file" } else { "go along as files" };
                format!("{}, so {} {goes}.", not.why(kind, &model), names(files.into_iter()))
            })
            .chain(paid)
            .collect()
    }

    /// Whether something is on its way that the box waits for.
    pub fn is_bringing(&self) -> bool {
        self.dropped.bringing.is_some()
    }
}

/// Brings one file, and says how it was.
fn one(api: &Api, f: &Dropped, way: &Way) -> Result<(State, File), String> {
    let was = state(&f.path).map_err(|why| format!("It {why}."))?;
    let from = if f.pasted { "" } else { f.path.to_str().unwrap_or("") };
    Ok((was, api.bring(&f.name, from, &f.path, way)?))
}

fn small_text(t: &Theme, text: impl Into<gpui::SharedString>) -> Div {
    crate::kit::small(t, text).w_full().min_w_0()
}

fn working(t: &Theme, text: String) -> Div {
    row().gap(px(10.)).child(busy(t, "bringing")).child(crate::kit::small(t, text).min_w_0().text_color(t.muted))
}

/// A file at the box, or in a message that is on its way.
pub fn tile(t: &Theme, f: &Dropped) -> Div {
    let sign = match &f.small {
        Some(p) => div().size(px(SMALL)).overflow_hidden().child(img(p.clone()).size(px(SMALL)).object_fit(ObjectFit::Cover)).into_any_element(),
        None => row().size(px(SMALL)).justify_center().rounded(t.round(5.)).bg(t.fill).child(icon("file", 18., t.muted)).into_any_element(),
    };
    let about = col().flex_1().min_w_0().child(cut(13., f.name.clone())).child(crate::kit::small(t, much(f.state.0)).text_size(px(12.)).line_height(px(16.)));
    row().flex_none().w(px(216.)).max_w_full().gap(px(8.)).p(px(5.)).rounded(t.round(8.)).border_1().border_color(t.frame).text_size(px(13.)).text_color(t.text).child(div().flex_none().child(sign)).child(about)
}
