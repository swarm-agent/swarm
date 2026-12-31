//! A file from the folder for files that is shown where somebody wrote of it: a picture as a picture, any other as a card with
//! its name and kind. One click opens it beside the conversation, whoever made it. The card asks the Swarm it is given, so it
//! can stand anywhere, also for a file on another computer. It follows the file, and all it keeps ends with it. A web page has a
//! small picture of itself on its card, once there is one: see cover.rs.

use std::sync::Arc;
use std::time::{Duration, Instant};

use gpui::prelude::*;
use gpui::{App, Bounds, Context, ElementId, Entity, FontWeight, Image, ImageFormat, ObjectFit, RenderImage, SharedString, Window, canvas, div, img, px};

use crate::beside::{Kind, kind, picture_of};
use crate::block::frame;
use crate::cover::{self, Cover, Used};
use crate::files::{File, List};
use crate::home::much;
use crate::kit::*;
use crate::leads::{Kept, To, files_of};
use crate::opening::known;
use crate::picture::{self, Picture};
use crate::played::{self, How};
use crate::select::{leads, words};
use crate::sent::{self, Shot};
use crate::state::Swarm;
use crate::swarm::{Api, Message};

/// A picture is not shown larger than this.
const WIDE: f32 = 420.;
const HIGH: f32 = 300.;
/// The name below a small picture has at least so much room.
const NAME: f32 = 200.;
/// So many dots of it are kept to each side, for screens with twice as many.
const DOTS: u32 = 840;
/// A picture is read when it is so near to what is in sight, and freed so long after it was.
const NEAR: f32 = 400.;
const KEPT: Duration = Duration::from_secs(60);

/// That of a web page, as wide as its card is inside.
const PAGE: (f32, f32) = (394., 246.);
/// A page that changes is drawn anew once nothing of it changed for so long.
const CALM: Duration = Duration::from_secs(5);

/// What Swarm says about its files.
pub enum Filed {
    Changed(File),
    /// The person wants to see it beside what is open.
    Open(Arc<File>),
    /// They want to hear it, or no more if it plays.
    Play(Arc<File>),
    /// Something may have been missed.
    Again,
}

/// The paths in the folder for files that an address can mean. None if it leads out of it.
pub fn places(address: &str, folder: &str) -> Vec<String> {
    let folder = folder.trim_end_matches('/');
    let path = match address.strip_prefix(folder).filter(|_| !folder.is_empty()).and_then(|p| p.strip_prefix('/')) {
        Some(below) => below,
        None => address.strip_prefix("./").unwrap_or(address),
    };
    let good = |p: &str| !p.contains("://") && !p.starts_with(['~', '#']) && p.split('/').all(|d| !matches!(d, "" | "." | ".."));
    let mut all = vec![path.to_string()];
    // Some write a space as in an address.
    all.extend(decoded(path).filter(|d| d != path));
    all.retain(|p| good(p));
    all
}

pub fn decoded(path: &str) -> Option<String> {
    let mut out = vec![];
    let mut rest = path.as_bytes();
    while let [c, after @ ..] = rest {
        rest = after;
        if *c == b'%' && after.len() >= 2 {
            let hex = std::str::from_utf8(&after[..2]).ok()?;
            out.push(u8::from_str_radix(hex, 16).ok()?);
            rest = &after[2..];
        } else {
            out.push(*c);
        }
    }
    String::from_utf8(out).ok()
}

/// What an address leads to there. None if that Swarm is too old for files.
fn look(api: &Api, address: &str) -> Result<Option<(List, Vec<String>)>, String> {
    let mut paths = places(address, "");
    if paths.is_empty() {
        let Some(l) = api.some_files("", 1, None)? else { return Ok(None) };
        paths = places(address, &l.folder);
        if paths.is_empty() {
            return Ok(Some((List::default(), paths)));
        }
    }
    Ok(api.kept_at(&paths)?.map(|l| (l, paths)))
}

/// What it is, for a person.
fn called(path: &str) -> String {
    let end = path.rsplit('/').next().and_then(|n| n.rsplit_once('.')).map_or("", |(_, end)| end);
    let first = known(path).first().copied().unwrap_or_default();
    match kind(path) {
        Kind::Picture | Kind::Drawing => "Picture".into(),
        Kind::Page => "Web page".into(),
        Kind::Video => "Video".into(),
        _ if first.starts_with("image/") => "Picture".into(),
        _ if first.starts_with("audio/") => "Sound".into(),
        Kind::Markdown => "Text".into(),
        _ if matches!(end, "txt" | "log") => "Text".into(),
        _ if end.is_empty() || end.len() > 8 => "File".into(),
        _ => format!("{} file", end.to_uppercase()),
    }
}

/// What a card knows of its file.
struct Held {
    on: Entity<Swarm>,
    address: SharedString,
    /// Where it can be. Empty until that is known.
    places: Vec<String>,
    folder: String,
    file: Option<File>,
    /// Swarm has answered. Without a file there is none then.
    looked: bool,
    old: bool,
    /// Why a click did not open it, if it lies outside of the folder for files.
    unopened: Entity<Option<String>>,
    /// Why Swarm did not answer, or the picture could not be shown.
    failed: String,
    wrong: String,
    /// How often it was looked for, and how often its picture was asked for. An answer to an earlier time does not count.
    asked: u64,
    drawn: u64,
    /// The content that is on its way or was read last.
    hash: String,
    /// The person sent it, and this is the picture that Swarm kept then. It is shown, whatever became of the file.
    shot: Option<Shot>,
    picture: Option<Picture>,
    /// Stays while the picture itself is freed, so that nothing moves.
    size: Option<(f32, f32)>,
    /// Since when it is far from what is in sight.
    away: Option<Instant>,
    /// Only for a web page: what its picture shows, whether that has to be drawn, whether the card is in sight, and when something of it changed.
    used: Used,
    undrawn: bool,
    seen: bool,
    changed: Option<Instant>,
}

impl Held {
    fn new(on: Entity<Swarm>, address: SharedString, shot: Option<Shot>, cx: &mut Context<Held>) -> Held {
        cx.subscribe(&on, |h: &mut Held, _, e: &Filed, cx| match e {
            Filed::Changed(f) if h.places.contains(&f.path) => {
                h.changed = Some(Instant::now());
                h.is(f.clone(), cx);
            }
            Filed::Changed(f) => {
                if h.used.iter().any(|(path, hash)| *path == f.path && *hash != f.now.hash) {
                    h.changed = Some(Instant::now());
                    h.hash.clear();
                    cx.notify();
                }
            }
            Filed::Open(_) | Filed::Play(_) => {}
            Filed::Again => h.look(cx),
        })
        .detach();
        cx.on_release(|h, cx| {
            if let Some(p) = h.picture.take() {
                cx.drop_image(p.image, None);
            }
        })
        .detach();
        let size = shot.as_ref().map(|s| (s.width as f32, s.height as f32));
        let mut h = Held {
            on, address, places: vec![], folder: String::new(), file: None, looked: false, old: false, unopened: cx.new(|_| None), failed: String::new(), wrong: String::new(), asked: 0, drawn: 0, hash: String::new(), shot, picture: None, size, away: None, used: vec![], undrawn: false, seen: false, changed: None,
        };
        h.look(cx);
        h
    }

    fn look(&mut self, cx: &mut Context<Held>) {
        self.asked += 1;
        let (nth, address, me) = (self.asked, self.address.clone(), cx.weak_entity());
        self.on.clone().update(cx, |s, cx| {
            let ask = move |api: Api| look(&api, &address);
            s.asked(cx, ask, move |_, got, cx| {
                let _ = me.update(cx, |h, cx| {
                    if h.asked == nth {
                        h.found(got, cx);
                    }
                });
            })
            .detach();
        });
    }

    fn found(&mut self, got: Result<Option<(List, Vec<String>)>, String>, cx: &mut Context<Held>) {
        cx.notify();
        self.failed.clear();
        // It is read again if that failed before, or if something beside a page can have changed.
        if self.picture.is_none() || !self.used.is_empty() {
            self.hash.clear();
        }
        match got {
            Ok(Some((l, places))) => {
                (self.looked, self.old, self.places, self.folder) = (true, false, places, l.folder);
                // One that is there counts more than one that was deleted.
                let file = l.files.into_iter().filter(|f| self.places.contains(&f.path)).min_by_key(|f| f.now.deleted);
                if let Some(f) = file {
                    self.is(f, cx);
                }
            }
            Ok(None) => self.old = true,
            Err(why) => self.failed = why,
        }
    }

    /// How the file is now.
    fn is(&mut self, f: File, cx: &mut Context<Held>) {
        // The stream can have said something newer already.
        if self.file.as_ref().is_some_and(|o| o.id == f.id && (o.now.at, o.now.n) > (f.now.at, f.now.n)) {
            return;
        }
        self.file = Some(f);
        cx.notify();
    }

    /// Reads the picture if it is to be seen and is not there as it is now. What is there stays until the new one has come.
    fn read(&mut self, cx: &mut Context<Held>) {
        self.away = None;
        if let Some(shot) = self.shot.clone() {
            if self.hash != shot.id && self.on.read(cx).is_up() {
                (self.drawn, self.hash) = (self.drawn + 1, shot.id.clone());
                self.ask(move |api| Ok(picture::read(&api.shot(&shot)?).map(|p| p.smaller(DOTS))), cx);
            }
            return;
        }
        let Some(f) = self.file.as_ref().filter(|f| !f.now.deleted && self.hash != f.now.hash) else { return };
        let kind = kind(&f.path);
        if !matches!(kind, Kind::Picture | Kind::Drawing | Kind::Page) || !kind.fits(f.now.size) || !self.on.read(cx).is_up() {
            return;
        }
        (self.drawn, self.hash) = (self.drawn + 1, f.now.hash.clone());
        if kind == Kind::Page {
            let f = f.clone();
            return self.cover(move |api| cover::kept(&api, &f), cx);
        }
        let (id, v, svg) = (f.id.clone(), f.now.clone(), cx.svg_renderer());
        let draw = move |bytes| Image::from_bytes(ImageFormat::Svg, bytes).to_image_data(svg).map_err(|e| e.to_string());
        let ask = move |api: Api| {
            let mut got = vec![];
            api.content(&id, &v, &mut got)?;
            Ok(picture_of(got, kind, draw).map(|p| p.smaller(DOTS)))
        };
        self.ask(ask, cx);
    }

    fn ask(&mut self, ask: impl FnOnce(Api) -> Result<Result<Picture, String>, String> + Send + 'static, cx: &mut Context<Self>) {
        let (nth, me) = (self.drawn, cx.weak_entity());
        self.on.clone().update(cx, |s, cx| {
            s.asked(cx, ask, move |_, got, cx| {
                let _ = me.update(cx, |h, cx| {
                    if h.drawn == nth {
                        h.drew(got, cx);
                    }
                });
            })
            .detach();
        });
    }

    /// Asks for the picture of a page. None as an answer means that it has to be drawn. If it cannot be read, the card only goes without.
    fn cover(&mut self, ask: impl FnOnce(Api) -> Result<Option<Cover>, String> + Send + 'static, cx: &mut Context<Held>) {
        self.undrawn = false;
        let (nth, me) = (self.drawn, cx.weak_entity());
        self.on.clone().update(cx, |s, cx| {
            s.asked(cx, ask, move |_, got, cx| {
                let _ = me.update(cx, |h, cx| {
                    if h.drawn != nth {
                        return;
                    }
                    match got {
                        Ok(Some(c)) => {
                            (h.used, h.size) = (c.used, c.picture.as_ref().map(|p| p.size));
                            h.put(c.picture, None, cx);
                        }
                        Ok(None) => h.undrawn = true,
                        Err(_) => {}
                    }
                    cx.notify();
                });
            })
            .detach();
        });
    }

    /// Draws the page if it has to be, once it is its turn and the card is still in sight then.
    fn draw(&mut self, cx: &mut Context<Held>) {
        if !std::mem::take(&mut self.undrawn) {
            return;
        }
        let (nth, wait) = (self.drawn, self.changed.map_or(Duration::ZERO, |c| CALM.saturating_sub(c.elapsed())));
        cx.spawn(async move |me, cx| {
            cx.background_executor().timer(wait).await;
            let turn = cover::turn().await;
            let _ = me.update(cx, |h, cx| match h.file.clone() {
                _ if h.drawn != nth => {}
                Some(f) if h.seen => h.cover(move |api| cover::draw(api, &f, turn).map(Some), cx),
                _ => h.undrawn = true,
            });
        })
        .detach();
    }

    fn drew(&mut self, got: Result<Result<Picture, String>, String>, cx: &mut Context<Held>) {
        self.wrong.clear();
        match got {
            Ok(Ok(p)) => {
                self.size = Some(p.size);
                self.put(Some(p), None, cx);
            }
            Ok(Err(why)) => {
                self.wrong = format!("This picture cannot be shown here: {why}.");
                self.put(None, None, cx);
            }
            Err(why) => self.failed = why,
        }
        cx.notify();
    }

    fn put(&mut self, new: Option<Picture>, window: Option<&mut Window>, cx: &mut App) {
        if let Some(old) = std::mem::replace(&mut self.picture, new) {
            cx.drop_image(old.image, window);
        }
    }

    /// Nobody looks at it any more. It is read again when somebody does.
    fn free(&mut self, window: &mut Window, cx: &mut App) {
        if self.picture.is_some() && self.away.is_some_and(|a| a.elapsed() > KEPT) {
            self.put(None, Some(window), cx);
            self.hash.clear();
        }
    }

    /// What keeps it from being shown, in words for a person.
    fn trouble(&self, cx: &App) -> Option<String> {
        let s = self.on.read(cx);
        let there = if s.place.server.is_none() { "this PC" } else { s.place.short() };
        let large = |f: &File| !kind(&f.path).fits(f.now.size);
        Some(match &self.file {
            Some(f) if f.now.deleted => "It was deleted. What was in it before is still there.".into(),
            Some(f) if large(f) => "It is too large to be shown here.".into(),
            Some(_) if !self.wrong.is_empty() => self.wrong.clone(),
            _ if self.old => format!("The Swarm on {there} is too old to show files."),
            // Nobody looked whether it is there.
            None if self.looked && self.places.is_empty() => format!("It is not in the folder for files on {there}, so it cannot be shown here."),
            None if self.looked => format!("This file was not found in the folder for files on {there}."),
            _ if self.picture.is_some() => return None,
            _ if !s.is_up() => format!("There is no answer from {there}, so this cannot be shown now."),
            _ if !self.failed.is_empty() => format!("It could not be read: {}", self.failed),
            _ => return None,
        })
    }

    fn to(&self) -> To {
        match &self.file {
            Some(f) => To::Kept(Kept::new(self.on.clone(), f.clone(), &self.folder)),
            None => To::Nowhere(self.address.clone()),
        }
    }
}

/// `id` is one that nothing beside it has, `on` the Swarm that has the file, `name` what it was called, and `address` where it is:
/// its path in the folder for files, or the full one.
#[derive(IntoElement)]
pub struct Attached {
    theme: Theme,
    id: ElementId,
    on: Entity<Swarm>,
    name: SharedString,
    address: SharedString,
    outside: bool,
    apart: bool,
    quoted: (usize, usize),
    most: (f32, f32),
    inside: bool,
    shot: Option<Shot>,
    size: Option<u64>,
    why: SharedString,
}

impl Attached {
    pub fn new(t: &Theme, id: impl Into<ElementId>, on: Entity<Swarm>, name: &str, address: &str) -> Attached {
        Attached { theme: *t, id: id.into(), on, name: name.to_string().into(), address: address.to_string().into(), outside: false, apart: false, quoted: (0, 0), most: (WIDE, HIGH), inside: false, shot: None, size: None, why: SharedString::default() }
    }

    /// It is on this PC, and not in the folder for files if that has no such place. Then a click opens it as a link does, and only that
    /// looks whether it is there, or what an AI wrote could tell something about private files.
    pub fn outside(mut self, outside: bool) -> Attached {
        self.outside = outside;
        self
    }

    /// The person sent it, and it was so then.
    fn sent(mut self, f: &sent::File) -> Attached {
        (self.shot, self.size, self.why) = (f.picture.clone().filter(|p| p.width > 0 && p.height > 0), Some(f.size), f.why.clone().into());
        self
    }

    /// In copied text an empty line is before it.
    pub fn after(mut self, apart: bool) -> Attached {
        self.apart = apart;
        self
    }

    /// See `Words::quoted`.
    pub fn quoted(mut self, quoted: (usize, usize)) -> Attached {
        self.quoted = quoted;
        self
    }

    /// In another card: no picture is larger than this, and a line shows where the card ends.
    pub fn within(mut self, wide: f32, high: f32) -> Attached {
        (self.most, self.inside) = ((wide.min(WIDE), high.min(HIGH)), true);
        self
    }
}

impl RenderOnce for Attached {
    fn render(self, window: &mut Window, cx: &mut App) -> impl IntoElement {
        let (t, (most_wide, most_high)) = (self.theme, self.most);
        // Another file at the same place, such as after a new attempt, is another card.
        let id = ElementId::from((self.id, SharedString::from(format!("{}-{}", self.on.entity_id(), self.address))));
        let held = window.use_keyed_state(id.clone(), cx, |_, cx| Held::new(self.on, self.address.clone(), self.shot, cx));
        held.update(cx, |h, cx| h.free(window, cx));
        let h = held.read(cx);
        let outside = self.outside && h.file.is_none() && h.places.is_empty();
        let (trouble, to) = if outside { (h.unopened.read(cx).clone(), To::Unseen(self.address.clone(), h.unopened.downgrade())) } else { (h.trouble(cx), h.to()) };
        let path = h.file.as_ref().map_or(self.address.clone(), |f| f.path.clone().into());
        let sounds = h.file.as_ref().is_some_and(|f| matches!(played::how(&h.on, f, cx), How::Reading | How::Plays(..)));
        // One that plays keeps its button, whatever becomes of the file.
        if !outside && played::is_sound(&path) && (trouble.is_none() || sounds) {
            let name = words(self.name).after(self.apart, "").quoted(self.quoted);
            return played::card(&t, (id, SharedString::from("play")).into(), &h.on, h.file.as_ref(), name, to, most_wide, cx);
        }
        let is_picture = h.shot.is_some() || matches!(kind(&path), Kind::Picture | Kind::Drawing);
        // The kept one is there also without the file, and then the reason stands below it.
        let (trouble, note) = if h.shot.is_none() {
            (trouble, None)
        } else if h.wrong.is_empty() && (h.failed.is_empty() || h.picture.is_some()) {
            (None, trouble.filter(|_| outside || h.file.is_some()))
        } else {
            (Some(if h.wrong.is_empty() { format!("The picture could not be read: {}", h.failed) } else { h.wrong.clone() }), None)
        };
        let size = h.size.filter(|_| is_picture && trouble.is_none()).map(|(w, h)| {
            let by = (most_wide / w.max(1.)).min(most_high / h.max(1.)).min(1.);
            ((w * by).max(1.), (h * by).max(1.))
        });
        let shown = h.picture.as_ref().filter(|_| trouble.is_none()).map(|p| p.image.clone());
        let near = {
            let held = held.clone();
            let look = move |at: Bounds<gpui::Pixels>, window: &mut Window, cx: &mut App| {
                let sight = window.content_mask().bounds;
                held.update(cx, |h, cx| {
                    h.seen = sight.intersects(&at);
                    if sight.intersects(&at.dilate(px(NEAR))) { h.read(cx) } else { _ = h.away.get_or_insert_with(Instant::now) }
                    if h.seen {
                        h.draw(cx);
                    }
                });
            };
            canvas(look, |_, _, _, _| {}).absolute().top_0().left_0().size_full()
        };
        let why = (!self.why.is_empty()).then(|| div().text_size(px(13.)).line_height(px(19.)).text_color(t.muted).child(format!("It went along as a file: {}.", self.why.trim_end_matches('.'))));
        let name = words(self.name).after(self.apart, "").quoted(self.quoted);
        let Some((w, high)) = size else {
            let mut about = called(&path);
            if let Some(f) = h.file.as_ref().filter(|f| !f.now.deleted) {
                about += &format!(" · {}", much(f.now.size));
            } else if let Some(size) = self.size.filter(|_| h.file.is_none()) {
                about += &format!(" · {}", much(size));
            }
            let opens = to.opens().then(|| div().flex_none().pr(px(6.)).child("Open").into_any_element());
            // Its place stays while it is freed, so that nothing moves.
            let page = h.size.filter(|_| trouble.is_none()).map(|_| {
                // In another card all of this one is to be in sight, also what is around the picture.
                let by = if self.inside { ((most_wide - 26.) / PAGE.0).min((most_high - 40.) / PAGE.1).min(1.) } else { 1. };
                let (w, h) = (PAGE.0 * by, PAGE.1 * by);
                let place = div().max_w_full().mb(px(8.)).rounded(t.round(8.)).border_1().border_color(t.frame).when(self.inside, |d| d.w(px(w)));
                match shown {
                    Some(p) => place.child(picture(&t, p, w - 2., h - 2.)),
                    None => place.h(px(h)).bg(t.fill),
                }
            });
            let below = match trouble {
                // All of the path, so that one sees what was meant.
                Some(why) if h.file.is_none() => div().child(div().text_color(t.muted).child(why)).child(path),
                Some(why) => div().text_color(t.muted).child(why),
                None if outside => div().child(path),
                None => cut(13., path),
            };
            let inside = col()
                .gap(px(2.))
                .children(page)
                .child(div().text_size(px(15.)).line_height(px(22.)).font_weight(FontWeight::BOLD).text_color(t.text).child(name))
                .child(div().text_size(px(13.)).line_height(px(20.)).text_color(t.faint).child(below))
                .children(why);
            let hand = to.opens();
            return frame(&t, about, opens.into_iter().collect(), inside).when(self.size.is_some(), |d| d.w_full()).max_w(px(WIDE)).when(self.inside, |d| d.border_color(t.line)).when(hand, |d| d.hover(move |s| s.border_color(t.strong))).child(near).child(leads(t, to));
        };
        let place = match shown {
            Some(p) => picture(&t, p, w, high),
            None => div().w(px(w)).h(px(high)).rounded(t.round(8.)).bg(t.fill),
        };
        let name = div().text_size(px(13.)).line_height(px(19.)).text_color(t.muted).child(name);
        div().relative().w(px(w.max(NAME))).max_w_full().child(place).child(name.mt(px(4.))).children(note.map(|n| small(&t, n))).children(why).child(near).child(leads(t, to))
    }
}

/// The files that the person sent with a message. To be called while the text of the conversation is made, see leads.rs.
pub fn sent_files(t: &Theme, m: &Message) -> Option<gpui::Div> {
    let files = m.files.iter().enumerate().filter_map(|(i, f)| {
        let (on, address, outside) = files_of(&f.path)?;
        let card = Attached::new(t, SharedString::from(format!("sent-{}-{i}", m.n)), on, &f.name, &address).outside(outside).sent(f);
        Some(row().w_full().justify_end().child(card))
    });
    // All of the width is given here, or a card would be as narrow as its name, and a picture in a narrow chat have room below it.
    (!m.files.is_empty()).then(|| col().w_full().gap(px(6.)).children(files))
}

fn picture(t: &Theme, p: Arc<RenderImage>, w: f32, h: f32) -> gpui::Div {
    div().max_w_full().child(img(p).w(px(w)).h(px(h)).max_w_full().rounded(t.round(8.)).object_fit(ObjectFit::ScaleDown))
}
