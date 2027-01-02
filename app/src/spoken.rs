//! What a talk looks like: the words that are said, large, and below them the sound of the whole talk,
//! which runs from right to left. It is given the words, how loud it is and whose turn it is, and knows
//! no thread and no sound. It is a view of its own, so that nothing else is drawn again when it moves,
//! and it only moves when something in it does.

use std::cell::Cell;
use std::collections::VecDeque;
use std::ops::Range;
use std::rc::Rc;
use std::time::{Duration, Instant};

use gpui::prelude::*;
use gpui::{
    AnyView, App, Bounds, BoxShadow, Context, Corners, Div, Entity, Font, FontWeight, Hsla, LineFragment, Pixels, Rgba, SharedString, StyleRefinement, TextRun, Window, canvas, div, fill, linear_color_stop,
    linear_gradient, point, px, rgb, size,
};

use crate::kit::*;
use crate::theme::{Voice, mix};
use crate::turns::Phase;

/// Between two pictures: about 30 in a second.
const FRAME: Duration = Duration::from_millis(33);
/// The words come and go, and move on by a line, in this time.
const SOFT: f32 = 0.25;
/// A word lights up in this time.
const LIGHT: f32 = 0.12;
/// A bar is so much of the time, and so wide with the gap to the next one.
pub const BEAT: Duration = Duration::from_millis(55);
const GAP: f32 = 6.;
/// More than the widest window shows.
const BARS: usize = 600;
/// What is softer is a point, as silence is.
const SILENT: f32 = 0.06;
/// At most so many lines are there.
pub const LINES: usize = 4;
/// From the lower edge: the last line of the words, and the middle of the bars.
pub const WORDS: f32 = 206.;
const SOUND: f32 = 116.;
/// In a middle less wide than this the hints need three lines, so the bars are lower.
pub const NARROW: f32 = 300.;
/// Of the letters.
const HEIGHT: f32 = 1.16;

/// What is to be seen.
#[derive(Clone, PartialEq)]
pub struct Look {
    pub theme: Theme,
    pub phase: Phase,
    /// Swarm's words, or else the person's.
    pub swarms: bool,
    pub text: SharedString,
    /// Of the person's words: what is still a guess.
    pub guess: Range<usize>,
    /// Of Swarm's: up to here they are lit, which is the end of the word that is heard.
    pub heard: usize,
    /// What was said before this.
    pub before: SharedString,
    /// The answer has something that is not said.
    pub more: bool,
    /// Something is above the words, so there is only room for some lines.
    pub lines: usize,
}

/// How loud it was, and who that was. None while Swarm thinks.
struct Bar {
    level: Option<f32>,
    swarms: bool,
    /// Its number: no two beside each other are the same for the eye.
    n: usize,
}

/// How far something is that began then and takes so many seconds, from 0 to 1.
fn eased(since: Instant, long: f32) -> f32 {
    let k = (since.elapsed().as_secs_f32() / long).min(1.);
    k * k * (3. - 2. * k)
}

/// A number on its way to another one.
#[derive(Clone, Copy)]
struct Soft {
    from: f32,
    to: f32,
    since: Instant,
}

impl Soft {
    fn at(v: f32) -> Soft {
        Soft { from: v, to: v, since: Instant::now() }
    }

    fn go(&mut self, to: f32) {
        if self.to != to {
            *self = Soft { from: self.now(), to, since: Instant::now() };
        }
    }

    fn moves(&self) -> bool {
        self.from != self.to && self.since.elapsed().as_secs_f32() < SOFT
    }

    fn now(&self) -> f32 {
        self.from + (self.to - self.from) * eased(self.since, SOFT)
    }
}

/// The lines of the words, for one text and one width.
struct Lines {
    of: (SharedString, Pixels, Pixels),
    swarms: bool,
    all: Vec<Range<usize>>,
    /// How many lines went out of sight above.
    up: Soft,
    shown: Soft,
    /// Since when words of this one are there.
    since: Instant,
}

pub struct Spoken {
    theme: Theme,
    look: Look,
    /// The words that light up now, and since when. Those before them are lit.
    lights: Vec<(Range<usize>, Instant)>,
    /// Where it is drawn. Whoever leaves the room for it says so.
    pub place: Rc<Cell<Bounds<Pixels>>>,
    seen: Soft,
    bars: VecDeque<Bar>,
    /// When the last one began.
    beat: Instant,
    said: usize,
    begun: Instant,
    /// How loud it is, and how large the dot is, which follows that.
    loud: f32,
    level: f32,
    /// How much of each phase is in the colors, in the order of `shade`.
    shade: [f32; 3],
    drawn: Instant,
    lines: Option<Lines>,
    /// The next picture is on its way.
    waits: bool,
}

fn pale(c: Rgba, a: f32) -> Hsla {
    Hsla::from(c).opacity(a)
}

impl Spoken {
    pub fn new(theme: Theme) -> Spoken {
        let look = Look { theme, phase: Phase::Paused, swarms: false, text: "".into(), guess: 0..0, heard: 0, before: "".into(), more: false, lines: LINES };
        Spoken { theme, look, lights: vec![], place: Rc::default(), seen: Soft::at(0.), bars: VecDeque::new(), beat: Instant::now(), said: 0, begun: Instant::now(), loud: 0., level: 0., shade: [0.; 3], drawn: Instant::now(), lines: None, waits: false }
    }

    /// A new talk begins, and nothing was heard yet.
    pub fn begin(&mut self) {
        self.bars = (0..BARS).map(|n| Bar { level: Some(0.), swarms: false, n }).collect();
        (self.said, self.beat, self.begun, self.lines, self.loud) = (BARS, Instant::now(), Instant::now(), None, 0.);
    }

    /// It comes into sight or goes, softly or at once.
    pub fn show(&mut self, on: bool, softly: bool, cx: &mut Context<Self>) {
        let to = if on { 1. } else { 0. };
        if self.seen.to != to {
            if softly { self.seen.go(to) } else { self.seen = Soft::at(to) }
            cx.notify();
        }
    }

    /// From 0 to 1.
    pub fn seen(&self) -> f32 {
        self.seen.now()
    }

    /// It is on its way in or out.
    pub fn is_going(&self) -> bool {
        self.seen.moves()
    }

    pub fn set(&mut self, look: Look, theme: Theme, cx: &mut Context<Self>) {
        if self.look != look {
            if !look.swarms || !self.look.swarms || look.heard < self.look.heard {
                self.lights.clear();
            } else if look.heard > self.look.heard {
                self.lights.retain(|(_, since)| since.elapsed().as_secs_f32() < LIGHT);
                self.lights.push((self.look.heard..look.heard, Instant::now()));
            }
            if self.theme.font != theme.font {
                self.lines = None;
            }
            (self.look, self.theme) = (look, theme);
            cx.notify();
        }
    }

    /// Time has passed: how loud it is now and whether that is Swarm, or None while it thinks.
    pub fn hears(&mut self, level: Option<f32>, swarms: bool, cx: &mut Context<Self>) {
        self.loud = level.filter(|l| *l > SILENT).unwrap_or(0.);
        while self.beat.elapsed() >= BEAT {
            self.beat += BEAT;
            self.said += 1;
            self.bars.push_back(Bar { level, swarms, n: self.said });
            if self.bars.len() > BARS {
                self.bars.pop_front();
            }
        }
        if self.moves() && !self.waits {
            cx.notify();
        }
    }

    fn goals(&self) -> [f32; 3] {
        [Phase::Speaking, Phase::Thinking, Phase::Paused].map(|p| if self.look.phase == p { 1. } else { 0. })
    }

    fn end(&self) -> f32 {
        f32::from(self.place.get().size.width) * 0.84
    }

    /// Whether the next picture is another one than this.
    fn moves(&self) -> bool {
        let there = self.seen.to > 0.;
        let bars = (self.end() / GAP) as usize;
        self.seen.moves()
            || there
                && (self.bars.iter().rev().take(bars).any(|b| b.level.is_none_or(|l| l > SILENT))
                    || (self.loud - self.level).abs() > 0.01
                    || self.lights.last().is_some_and(|(_, since)| since.elapsed().as_secs_f32() < LIGHT)
                    || self.shade.iter().zip(self.goals()).any(|(a, b)| (a - b).abs() > 0.01)
                    || self.lines.as_ref().is_some_and(|l| l.up.moves() || l.shown.moves() || l.since.elapsed().as_secs_f32() < SOFT))
    }

    /// Of the dot and its glow.
    fn color(&self) -> Rgba {
        let t = &self.theme;
        let [speaks, thinks, pauses] = self.shade;
        let calm = if t.is_dark() { rgb(0xcddaeb) } else { rgb(0x5a6a80) };
        mix(mix(mix(t.person.top, t.swarm.top, speaks), calm, thinks * 0.7), t.faint.into(), pauses)
    }

    fn paint(&mut self, window: &mut Window, cx: &mut App) {
        let passed = self.drawn.elapsed().as_secs_f32().min(0.2);
        self.drawn = Instant::now();
        let goals = self.goals();
        for (now, to) in self.shade.iter_mut().zip(goals) {
            *now += (to - *now) * (passed * 5.).min(1.);
        }
        self.level += (self.loud - self.level) * (passed * 16.).min(1.);
        let place = self.place.get();
        if place.size.width <= px(0.) {
            return;
        }
        let edge = |part: f32, most: f32| (f32::from(place.size.width) * part).clamp(22., most);
        let (left, right) = (px(edge(0.08, 90.)), px(edge(0.06, 70.)));
        let room = Bounds::new(point(place.left() + left, place.top()), size(place.size.width - left - right, place.size.height));
        self.paint_before(room, window, cx);
        self.paint_words(room, window, cx);
        self.paint_sound(place, window);
    }

    fn font(&self, weight: FontWeight) -> Font {
        Font { weight, ..gpui::font(self.theme.font()) }
    }

    fn run(&self, len: usize, weight: FontWeight, color: Hsla) -> TextRun {
        TextRun { len, font: self.font(weight), color, background_color: None, underline: None, strikethrough: None }
    }

    /// One line at the top, cut with dots.
    fn paint_before(&self, room: Bounds<Pixels>, window: &mut Window, cx: &mut App) {
        if self.look.before.is_empty() {
            return;
        }
        let mut runs = vec![self.run(self.look.before.len(), FontWeight::NORMAL, self.theme.text.opacity(0.36))];
        let text = window.text_system().line_wrapper(self.font(FontWeight::NORMAL), px(17.)).truncate_line(self.look.before.clone(), room.size.width, "…", &mut runs);
        let _ = window.text_system().shape_line(text, px(17.), &runs, None).paint(room.origin + point(px(0.), px(26.)), px(25.5), window, cx);
    }

    fn paint_words(&mut self, room: Bounds<Pixels>, window: &mut Window, cx: &mut App) {
        let text = self.look.text.clone();
        if text.is_empty() {
            self.lines = None;
            return;
        }
        let letters = (f32::from(window.viewport_size().width) * 0.036).clamp(26., 50.).round();
        let high = letters * HEIGHT;
        let of = (text.clone(), px(letters), room.size.width);
        if self.lines.as_ref().is_none_or(|l| l.of != of) {
            let mut all = vec![];
            let mut from = 0;
            let parts = [LineFragment::text(&text)];
            for b in window.text_system().line_wrapper(self.font(FontWeight::BOLD), px(letters)).wrap_line(&parts, room.size.width) {
                all.push(from..b.ix);
                from = b.ix;
            }
            all.push(from..text.len());
            // Words that go on move from where they are. A guess can be another word at any time.
            let swarms = self.look.swarms;
            let old = self.lines.take().filter(|l| l.of.1 == of.1 && l.of.2 == of.2 && l.swarms == swarms && (!swarms || text.starts_with(l.of.0.as_ref())));
            self.lines = Some(match old {
                Some(l) => Lines { of, all, ..l },
                None => Lines { of, swarms, all, up: Soft::at(-1.), shown: Soft::at(0.), since: Instant::now() },
            });
        }
        let free = f32::from(room.size.height) - WORDS - 60.;
        let most = self.look.lines.min((free / high) as usize).max(1);
        let Some(mut l) = self.lines.take() else { return };
        let count = l.all.len();
        let shown = count.min(most);
        // The word that is heard has a line above it and what comes next below it.
        let at = if self.look.swarms { l.all.iter().rposition(|r| r.start < self.look.heard.max(1)).unwrap_or(0).saturating_sub(1) } else { count };
        let up = at.min(count - shown) as f32;
        if l.up.to < 0. {
            (l.up, l.shown) = (Soft::at(up), Soft::at(shown as f32));
        }
        l.up.go(up);
        l.shown.go(shown as f32);
        let (up, shown) = (l.up.now(), l.shown.now());
        let new = (l.since.elapsed().as_secs_f32() / SOFT).min(1.);
        let voice = if self.look.swarms { self.theme.swarm } else { self.theme.person };
        let whole = if self.look.phase == Phase::Thinking && !self.look.swarms { 0.45 } else { 1. } * new;
        let bottom = room.bottom() - px(WORDS);
        for (i, line) in l.all.iter().enumerate() {
            // Those that go or come are paler the further away they are.
            let i = i as f32 - up;
            let near = (1. - (-i).max(i + 1. - shown)).clamp(0., 1.);
            if near <= 0. {
                continue;
            }
            let color = |c: Hsla| c.opacity(whole * near);
            let words = text[line.clone()].trim_end();
            let end = line.start + words.len();
            let mut runs = vec![];
            let mut add = |to: usize, from: &mut usize, c: Hsla| {
                let to = to.clamp(*from, end);
                if to > *from {
                    runs.push(self.run(to - *from, FontWeight::BOLD, color(c)));
                    *from = to;
                }
            };
            let mut from = line.start;
            if self.look.swarms {
                let (lit, dark) = (Rgba::from(voice.words), Rgba::from(self.theme.text.opacity(0.32)));
                add(self.lights.first().map_or(self.look.heard, |(r, _)| r.start), &mut from, lit.into());
                for (r, since) in &self.lights {
                    let k = eased(*since, LIGHT);
                    add(r.end, &mut from, Rgba { a: dark.a + (lit.a - dark.a) * k, ..mix(dark, lit, k) }.into());
                }
                add(end, &mut from, dark.into());
            } else {
                add(self.look.guess.start, &mut from, voice.words.into());
                add(self.look.guess.end, &mut from, pale(voice.words, 0.6));
                add(end, &mut from, voice.words.into());
            }
            let origin = point(room.left(), bottom - px((shown - i) * high));
            let _ = window.text_system().shape_line(words.to_string().into(), px(letters), &runs, None).paint(origin, px(high), window, cx);
        }
        self.lines = Some(l);
        if self.look.more {
            let text = "There is more in the thread";
            let run = self.run(text.len(), FontWeight::NORMAL, self.theme.faint.opacity(new));
            let _ = window.text_system().shape_line(text.into(), px(14.), &[run], None).paint(point(room.left(), bottom + px(8.)), px(20.), window, cx);
        }
    }

    fn paint_sound(&self, place: Bounds<Pixels>, window: &mut Window) {
        let wide = f32::from(place.size.width);
        let middle = place.bottom() - px(SOUND);
        let end = self.end();
        let since = self.beat.elapsed().as_secs_f32() / BEAT.as_secs_f32();
        let most = if wide < NARROW { 64. } else { 88. };
        let grey: Rgba = self.theme.faint.into();
        let time = self.begun.elapsed().as_secs_f32();
        for (i, b) in self.bars.iter().rev().enumerate() {
            let x = end - (i as f32 + since) * GAP;
            if x < 20. {
                break;
            }
            let near = ((x - 20.) / (wide * 0.45)).min(1.);
            let (high, near, voice) = match b.level {
                None => (4. + 3. * (i as f32 * 0.6 - time * 6.).sin(), near * 0.4, Voice { top: grey, low: grey, words: grey }),
                Some(l) => {
                    let voice = if b.swarms { self.theme.swarm } else { self.theme.person };
                    if l > SILENT { (3. + most * l * (0.72 + 0.28 * (b.n as f32 * 2.7).sin()), near * 0.95, voice) } else { (3., near * 0.4, voice) }
                }
            };
            let at = Bounds::new(point(place.left() + px(x), middle - px(high / 2.)), size(px(3.), px(high)));
            let color = linear_gradient(180., linear_color_stop(pale(voice.top, near), 0.), linear_color_stop(pale(voice.low, near), 1.));
            window.paint_quad(fill(at, color).corner_radii(px(1.5)));
        }
        let (center, color) = (point(place.left() + px(end + 16.), middle), self.color());
        let round = |r: f32| Bounds::new(center - point(px(r), px(r)), size(px(2. * r), px(2. * r)));
        // Together they are as bright as a glow that ends 56 px away.
        for (r, blur) in [(9.6, 6.), (24., 20.)] {
            let glow = BoxShadow { color: pale(color, (0.25 + 0.45 * self.level) * 0.75), offset: point(px(0.), px(0.)), blur_radius: px(blur), spread_radius: px(0.) };
            window.paint_shadows(round(r), Corners::all(px(r)), &[glow]);
        }
        let r = 4. + 8. * self.level;
        let core = if self.theme.is_dark() { mix(color, rgb(0xffffff), 0.4) } else { color };
        window.paint_quad(fill(round(r), Hsla::from(core)).corner_radii(px(r)));
    }
}

impl Render for Spoken {
    fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let seen = self.seen();
        if seen > 0. && self.moves() && !self.waits {
            // Only who is drawn asks for the next picture: in a hidden window nobody does.
            self.waits = true;
            cx.spawn(async move |this, cx| {
                cx.background_executor().timer(FRAME).await;
                let _ = this.update(cx, |s, cx| {
                    s.waits = false;
                    cx.notify();
                });
            })
            .detach();
        }
        let this = cx.entity();
        div().absolute().size_full().opacity(seen).when(seen > 0., |d| d.child(canvas(|_, _, _| {}, move |_, _, window, cx| this.update(cx, |s, cx| s.paint(window, cx))).size_full()))
    }
}

/// The window: the app, and a talk before it. While that is all that moves, the app stays as it was drawn.
pub struct Front<T> {
    pub app: Entity<T>,
    pub spoken: Entity<Spoken>,
    /// For the bar of the window, see bar.rs: what the app looks like, and that the mouse went down on the bar.
    pub theme: fn(&T) -> Theme,
    pub held: Rc<Cell<bool>>,
}

impl<T: Render> Render for Front<T> {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let app = AnyView::from(self.app.clone());
        let app = if self.spoken.read(cx).seen() > 0. { app.cached(StyleRefinement::default().size_full()) } else { app };
        let screen = div().relative().child(app).child(self.spoken.clone());
        crate::bar::under(&(self.theme)(self.app.read(cx)), screen, &self.held, window)
    }
}

/// At the bottom: whose turn it is, and what one can do. What is in brackets is a key.
pub fn hints(t: &Theme, state: &'static str, can: &[&'static str]) -> Div {
    let t = *t;
    let key = move |k: &'static str| div().px(px(7.)).rounded(t.round(5.)).bg(t.text.opacity(0.07)).text_size(px(13.)).text_color(t.muted).child(k);
    let words = can.iter().enumerate().map(move |(i, can)| {
        let parts = can.split(['[', ']']).enumerate().filter(|(_, p)| !p.trim().is_empty());
        row().gap(px(6.)).when(i > 0, |d| d.child("·")).children(parts.map(move |(n, p)| if n % 2 == 1 { key(p) } else { div().child(p.trim()) }))
    });
    row().flex_wrap().justify_center().gap_x(px(8.)).text_size(px(14.)).line_height(px(21.)).text_color(t.faint).child(div().font_weight(FontWeight::BOLD).text_color(t.text).child(state)).children(words)
}
