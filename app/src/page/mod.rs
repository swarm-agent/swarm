//! A web page as it really looks, in a part of the window. The Chrome of this PC draws it without a window of its own, and this
//! paints the picture like any other part of the app, so menus go over it and it is the same with X11 and Wayland. The mouse and the
//! keys go to Chrome. chrome.rs has the wall that keeps the page away from everything else; app/README.md says what it can do.
//!
//! Make one view, give it a box, and tell it with `show` what is new. Chrome runs from when the box is first painted until the view is dropped.

mod chrome;
pub mod shot;

use std::net::Ipv4Addr;
use std::ops::Range;
use std::sync::Arc;
use std::time::{Duration, Instant};

use futures::StreamExt;
use futures::channel::mpsc::unbounded;
use gpui::prelude::*;
use gpui::{
    Bounds, ClipboardItem, Context, CursorStyle, Div, ElementInputHandler, EntityInputHandler, FocusHandle, Focusable, Hsla, KeyDownEvent, KeyUpEvent, Keystroke, Modifiers, MouseButton, MouseDownEvent, MouseMoveEvent,
    MouseUpEvent, Pixels, Point, RenderImage, ScrollWheelEvent, SharedString, Stateful, Subscription, Task, UTF16Selection, Window, anchored, canvas, deferred, div, point, px, size, white,
};
use serde_json::{Value, json};

use chrome::{Chrome, Told};

/// What gives a file of a site by its path: nothing if there is none, or why it could not be read. It is asked on threads of
/// its own, a few at the same time, and may take its time.
pub type Files = Arc<dyn Fn(&str) -> Result<Option<Vec<u8>>, String> + Send + Sync>;

/// A page with all that lies beside it.
#[derive(Clone)]
pub struct Site {
    /// Which one it is. What a page keeps in the browser is only for sites with the same one.
    pub id: String,
    /// The path of the page, such as "report/index.html". Everything that `files` gives can be read by it.
    pub start: String,
    pub files: Files,
    /// Only for a page that the app itself wrote.
    pub video: Option<Video>,
}

/// A video for the page. It can be large, so Chrome gets it in pieces, and only a site with one has sound.
#[derive(Clone)]
pub struct Video {
    /// The path that it has for the page. Another content needs another one.
    pub path: String,
    pub size: u64,
    /// Gives so many bytes from there on.
    pub piece: Arc<dyn Fn(u64, u64) -> Result<Vec<u8>, String> + Send + Sync>,
}

/// For what the app itself says and shows here.
#[derive(Clone, Copy, PartialEq)]
pub struct Colors {
    pub ground: Hsla,
    pub text: Hsla,
    pub faint: Hsla,
    pub card: Hsla,
    pub line: Hsla,
    pub hover: Hsla,
}

/// Chrome shows at most so many pictures: the next one comes so long after the last.
const FRAME: Duration = Duration::from_millis(30);
/// While the box is made wider or smaller, the page follows so often.
const FITS: Duration = Duration::from_millis(80);
/// A page that has not answered for so long hangs.
const HANGS: Duration = Duration::from_secs(5);
/// A link is opened only so long after a click.
const CLICKED: Duration = Duration::from_secs(1);
/// What a click copied is there after so long.
const COPIED: Duration = Duration::from_millis(200);
/// Chrome says how far it scrolls with one line.
const LINE: Pixels = px(20.);
const LARGEST: f32 = 4096.;

/// The list of a <select>.
struct List {
    options: Vec<(SharedString, bool, SharedString)>,
    /// Which options they are for the page.
    nth: Vec<usize>,
    on: usize,
    at: Point<Pixels>,
    width: Pixels,
    world: i64,
}

/// Something that the page or the app says, and that waits for the person.
struct Asked {
    text: SharedString,
    /// The page waits for the answer, and this is what it gets for "OK".
    page: Option<String>,
    can_refuse: bool,
}

pub struct Page {
    site: Site,
    colors: Colors,
    focus: FocusHandle,
    chrome: Option<Chrome>,
    /// Tells what this Chrome says from what the one before it said.
    turn: usize,
    /// Why nothing is shown.
    wrong: Option<SharedString>,
    scale: f32,
    /// What Chrome was told, in pixels, and when.
    size: (u32, u32),
    fitted: Instant,
    fits: bool,
    place: Bounds<Pixels>,
    looks: Option<Arc<RenderImage>>,
    /// The graphics can still be busy with the one before.
    before: Option<Arc<RenderImage>>,
    used: Vec<Arc<RenderImage>>,
    /// Pictures that Chrome waits for, and when it heard of the last one.
    seen: Vec<i64>,
    told: Instant,
    /// How many things Chrome has not answered yet, and since when it says nothing.
    open: usize,
    silent: Instant,
    watch: Option<Task<()>>,
    /// The site was put in the place of another, and has not begun yet.
    fresh: bool,
    /// The mouse goes there one step at a time, so a slow page is not flooded.
    step: Option<u64>,
    moved: Option<Value>,
    rolled: Option<(Point<Pixels>, Point<Pixels>, Modifiers)>,
    pressed: bool,
    clicked: Option<Instant>,
    /// Where `beside.js` runs in this page, and the number of the question for what was copied.
    world: i64,
    copies: Option<u64>,
    cursor: CursorStyle,
    list: Option<List>,
    asked: Option<Asked>,
    marked: Option<Range<usize>>,
    _subscriptions: [Subscription; 3],
}

impl Page {
    pub fn new(site: Site, colors: Colors, window: &mut Window, cx: &mut Context<Self>) -> Self {
        let focus = cx.focus_handle();
        let subscriptions = [
            // Without it no cursor blinks there, which would be a new picture twice a second.
            cx.on_focus(&focus, window, |p, _, cx| p.has_keys(true, cx)),
            cx.on_blur(&focus, window, |p, _, cx| p.has_keys(false, cx)),
            cx.on_release(|p, cx| {
                for old in p.looks.take().into_iter().chain(p.before.take()).chain(p.used.drain(..)) {
                    cx.drop_image(old, None);
                }
            }),
        ];
        let now = Instant::now();
        Self {
            site,
            colors,
            focus,
            chrome: None,
            turn: 0,
            wrong: None,
            scale: 0.,
            size: (0, 0),
            fitted: now,
            fits: false,
            place: Bounds::default(),
            looks: None,
            before: None,
            used: vec![],
            seen: vec![],
            told: now,
            open: 0,
            silent: now,
            watch: None,
            fresh: false,
            step: None,
            moved: None,
            rolled: None,
            pressed: false,
            clicked: None,
            world: 0,
            copies: None,
            cursor: CursorStyle::Arrow,
            list: None,
            asked: None,
            marked: None,
            _subscriptions: subscriptions,
        }
    }

    /// Shows this in the same place. A new state of the same page stays where it was scrolled to.
    pub fn show(&mut self, site: Site, cx: &mut Context<Self>) {
        // Whether there is sound is told to Chrome only once.
        let other = self.site.video.is_some() != site.video.is_some();
        self.site = site.clone();
        if other || self.chrome.is_none() || self.open > 0 && self.silent.elapsed() > FRAME * 30 && self.asked.is_none() {
            return self.again(cx);
        }
        self.answer(false, cx);
        self.list = None;
        self.fresh = true;
        if let Some(c) = &self.chrome {
            c.show(site);
            self.open += 1;
        }
        // Chrome answers for a page that hangs too, so it counts only that the new one has begun.
        self.silent = Instant::now();
        self.ask("Runtime.evaluate", json!({"expression": "1"}), cx);
        cx.notify();
    }

    /// The theme is another one.
    pub fn on(&mut self, colors: Colors, cx: &mut Context<Self>) {
        if self.colors != colors {
            self.colors = colors;
            cx.notify();
        }
    }

    /// Escape closes a list or a question of the page, if there is one. The app can have a use of its own for that key, so it asks here first.
    pub fn escapes(&mut self, cx: &mut Context<Self>) -> bool {
        let had = self.list.take().is_some() || self.asked.is_some();
        self.answer(false, cx);
        had
    }

    /// Begins with a new Chrome, as soon as this is painted.
    fn again(&mut self, cx: &mut Context<Self>) {
        self.end(None, cx);
    }

    fn end(&mut self, wrong: Option<SharedString>, cx: &mut Context<Self>) {
        self.chrome = None;
        self.turn += 1;
        (self.wrong, self.open, self.fresh, self.step, self.moved, self.rolled, self.pressed) = (wrong, 0, false, None, None, None, false);
        (self.list, self.asked, self.copies, self.watch, self.cursor) = (None, None, None, None, CursorStyle::Arrow);
        self.seen.clear();
        cx.notify();
    }

    fn start(&mut self, size: (u32, u32), scale: f32, focused: bool, cx: &mut Context<Self>) {
        let (tell, mut told) = unbounded();
        self.chrome = Some(Chrome::start(self.site.clone(), size, scale, tell));
        (self.size, self.scale) = (size, scale);
        self.has_keys(focused, cx);
        let turn = self.turn;
        cx.spawn(async move |this, cx| {
            while let Some(told) = told.next().await {
                let goes_on = this.update(cx, |p, cx| {
                    let same = p.turn == turn;
                    if same {
                        p.hear(told, cx);
                    }
                    same
                });
                if !goes_on.unwrap_or(false) {
                    return;
                }
            }
        })
        .detach();
    }

    fn hear(&mut self, told: Told, cx: &mut Context<Self>) {
        if !self.fresh {
            self.silent = Instant::now();
        }
        match told {
            Told::Looks(shot, nth) => {
                self.seen.push(nth);
                // One that came too quickly was never painted.
                self.used.extend(self.before.take());
                self.before = self.looks.replace(Arc::new(RenderImage::new([image::Frame::new(shot)])));
                cx.notify();
            }
            Told::Answer(id, with) => {
                self.open = self.open.saturating_sub(1);
                if self.step == Some(id) {
                    self.step = None;
                    self.steps(cx);
                }
                if self.copies == Some(id) {
                    self.copies = None;
                    if let Some(text) = with["result"]["value"].as_str().filter(|t| !t.is_empty()) {
                        cx.write_to_clipboard(ClipboardItem::new_string(text.into()));
                    }
                }
            }
            Told::Beside(what, world) => {
                if what["begins"] == true {
                    (self.world, self.fresh) = (world, false);
                    self.list = None;
                } else if let Some(name) = what["cursor"].as_str() {
                    self.cursor = cursor(name);
                } else {
                    self.list = List::read(&what, world);
                }
                cx.notify();
            }
            Told::Leaves(to) => {
                if self.clicked.take().is_none_or(|at| at.elapsed() > CLICKED) {
                    return;
                }
                if is_outside(&to) {
                    cx.open_url(&to);
                } else if self.asked.is_none() {
                    let to: String = to.chars().take(200).collect();
                    self.asked = Some(Asked { text: format!("This link is not opened, because it does not lead to a page on the internet: {to}").into(), page: None, can_refuse: false });
                    cx.notify();
                }
            }
            Told::Asks { kind, text, usual } => {
                let leaves = kind == "beforeunload";
                self.asked = Some(Asked { text: text.chars().take(2000).collect::<String>().into(), page: Some(usual), can_refuse: kind != "alert" });
                if leaves {
                    self.answer(true, cx);
                }
                cx.notify();
            }
            Told::Ended(why) => self.end(Some(why.into()), cx),
        }
    }

    fn ask(&mut self, what: &str, with: Value, cx: &mut Context<Self>) -> Option<u64> {
        let id = self.chrome.as_ref()?.ask(what, with);
        if self.open == 0 && !self.fresh {
            self.silent = Instant::now();
        }
        self.open += 1;
        if self.watch.is_none() {
            self.watch = Some(cx.spawn(async move |this, cx| {
                loop {
                    cx.background_executor().timer(Duration::from_secs(1)).await;
                    let goes_on = this.update(cx, |p, cx| p.still_answers(cx));
                    if !goes_on.unwrap_or(false) {
                        return;
                    }
                }
            }));
        }
        Some(id)
    }

    /// Whether to look again.
    fn still_answers(&mut self, cx: &mut Context<Self>) -> bool {
        if self.open == 0 && !self.fresh {
            self.watch = None;
            return false;
        }
        // While the page asks something, it waits for the person.
        if self.asked.as_ref().is_some_and(|a| a.page.is_some()) {
            self.silent = Instant::now();
        }
        if self.silent.elapsed() < HANGS {
            return true;
        }
        match self.fresh {
            // The one before it hangs, and Chrome draws both with the same program.
            true => self.again(cx),
            false => self.end(Some("The page does not answer any more.".into()), cx),
        }
        false
    }

    /// Answers what the page asked, or takes away what the app said.
    fn answer(&mut self, yes: bool, cx: &mut Context<Self>) {
        if let Some(Asked { page: Some(text), .. }) = self.asked.take() {
            self.ask("Page.handleJavaScriptDialog", json!({"accept": yes, "promptText": text}), cx);
        }
        cx.notify();
    }

    fn has_keys(&mut self, yes: bool, cx: &mut Context<Self>) {
        self.ask("Emulation.setFocusEmulationEnabled", json!({"enabled": yes}), cx);
        if !yes {
            self.list = None;
            self.ask("Runtime.evaluate", json!({"expression": "document.activeElement?.blur?.()"}), cx);
        }
        cx.notify();
    }

    /// What the page or the person just copied goes to the clipboard of this PC.
    fn takes_copied(&mut self, cx: &mut Context<Self>) {
        let turn = self.turn;
        cx.spawn(async move |this, cx| {
            cx.background_executor().timer(COPIED).await;
            let _ = this.update(cx, |p, cx| {
                if p.turn == turn {
                    p.copies = p.ask("Runtime.evaluate", json!({"expression": "copied()", "contextId": p.world, "awaitPromise": true, "returnByValue": true}), cx);
                }
            });
        })
        .detach();
    }

    fn mouse(&self, kind: &str, at: Point<Pixels>, with: Modifiers) -> Value {
        let at = at - self.place.origin;
        json!({"type": kind, "x": f32::from(at.x), "y": f32::from(at.y), "modifiers": held(with), "button": if self.pressed { "left" } else { "none" }, "buttons": u8::from(self.pressed)})
    }

    fn steps(&mut self, cx: &mut Context<Self>) {
        if self.step.is_some() {
            return;
        }
        let next = match (self.moved.take(), self.rolled.take()) {
            (Some(to), rolled) => {
                self.rolled = rolled;
                to
            }
            (None, Some((at, by, with))) => {
                let mut to = self.mouse("mouseWheel", at, with);
                (to["deltaX"], to["deltaY"]) = (f32::from(-by.x).into(), f32::from(-by.y).into());
                to
            }
            _ => return,
        };
        self.step = self.ask("Input.dispatchMouseEvent", next, cx);
    }

    fn moves(&mut self, e: &MouseMoveEvent, cx: &mut Context<Self>) {
        self.moved = Some(self.mouse("mouseMoved", e.position, e.modifiers));
        self.steps(cx);
    }

    fn rolls(&mut self, e: &ScrollWheelEvent, _: &mut Window, cx: &mut Context<Self>) {
        let mut by = e.delta.pixel_delta(LINE);
        if e.modifiers.shift && by.x == px(0.) {
            by = point(by.y, px(0.));
        }
        let so_far = self.rolled.map_or(Point::default(), |r| r.1);
        self.rolled = Some((e.position, so_far + by, Modifiers::default()));
        self.list = None;
        self.steps(cx);
        cx.stop_propagation();
    }

    fn presses(&mut self, e: &MouseDownEvent, window: &mut Window, cx: &mut Context<Self>) {
        window.focus(&self.focus);
        cx.stop_propagation();
        if self.list.take().is_some() {
            return cx.notify();
        }
        self.pressed = true;
        // The last step may still wait for its turn, and the button is pressed where it ends.
        self.moved = None;
        let mut to = self.mouse("mousePressed", e.position, e.modifiers);
        to["clickCount"] = e.click_count.into();
        self.ask("Input.dispatchMouseEvent", to, cx);
        cx.notify();
    }

    fn lets_go(&mut self, e: &MouseUpEvent, _: &mut Window, cx: &mut Context<Self>) {
        if !self.pressed {
            return;
        }
        if let Some(to) = self.moved.take() {
            self.ask("Input.dispatchMouseEvent", to, cx);
        }
        let mut to = self.mouse("mouseReleased", e.position, e.modifiers);
        (self.pressed, to["clickCount"], to["buttons"]) = (false, e.click_count.into(), 0.into());
        self.clicked = Some(Instant::now());
        self.ask("Input.dispatchMouseEvent", to, cx);
        self.takes_copied(cx);
        cx.notify();
    }

    fn key(&mut self, e: &KeyDownEvent, _: &mut Window, cx: &mut Context<Self>) {
        let k = &e.keystroke;
        cx.stop_propagation();
        if self.asked.is_some() {
            match k.key.as_str() {
                "enter" => self.answer(true, cx),
                "escape" => self.answer(false, cx),
                _ => {}
            }
            return;
        }
        if let Some(list) = &mut self.list {
            match k.key.as_str() {
                "up" => list.goes(-1),
                "down" => list.goes(1),
                "enter" | "space" => {
                    let on = list.on;
                    return self.chooses(on, cx);
                }
                _ => self.list = None,
            }
            return cx.notify();
        }
        let mods = k.modifiers;
        if mods.secondary() && !mods.alt && k.key == "v" {
            // As typed, so the page never sees the clipboard itself.
            if let Some(text) = cx.read_from_clipboard().and_then(|c| c.text()) {
                self.ask("Input.insertText", json!({"text": text}), cx);
            }
            return;
        }
        if self.marked.take().is_some() {
            // The accent that waited for this letter is in it now.
            self.ask("Input.imeSetComposition", json!({"text": "", "selectionStart": 0, "selectionEnd": 0}), cx);
        }
        let (name, code, number, text) = named(k);
        if matches!(name.as_str(), "Enter" | " ") {
            self.clicked = Some(Instant::now());
        }
        let mut to = json!({"type": if text.is_some() { "keyDown" } else { "rawKeyDown" }, "key": name, "code": code, "windowsVirtualKeyCode": number, "modifiers": held(mods), "autoRepeat": e.is_held});
        if let Some(text) = text {
            to["text"] = text.into();
        }
        self.ask("Input.dispatchKeyEvent", to, cx);
        if mods.secondary() && matches!(k.key.as_str(), "c" | "x") {
            self.takes_copied(cx);
        }
    }

    fn key_up(&mut self, e: &KeyUpEvent, _: &mut Window, cx: &mut Context<Self>) {
        let (name, code, number, _) = named(&e.keystroke);
        self.ask("Input.dispatchKeyEvent", json!({"type": "keyUp", "key": name, "code": code, "windowsVirtualKeyCode": number, "modifiers": held(e.keystroke.modifiers)}), cx);
    }

    fn chooses(&mut self, nth: usize, cx: &mut Context<Self>) {
        if let Some(list) = self.list.take()
            && let Some(nth) = list.nth.get(nth)
        {
            self.ask("Runtime.evaluate", json!({"expression": format!("choose({nth})"), "contextId": list.world}), cx);
        }
        cx.notify();
    }

    fn paint(&mut self, place: Bounds<Pixels>, window: &mut Window, cx: &mut Context<Self>) {
        self.place = place;
        for old in self.used.drain(..) {
            let _ = window.drop_image(old);
        }
        let side = |s: Pixels| f32::from(s).round().clamp(1., LARGEST) as u32;
        let (to, scale) = ((side(place.size.width), side(place.size.height)), window.scale_factor());
        if self.chrome.is_some() && self.scale != scale {
            self.again(cx); // Chrome is told only once how sharp the screen is
        }
        if self.wrong.is_none() && self.chrome.is_none() {
            self.start(to, scale, self.focus.is_focused(window), cx);
        }
        if self.size != to {
            self.fit(to, cx);
        }
        if let Some(looks) = &self.looks {
            let dots = looks.size(0);
            // GPUI rounds up, and one dot more would make all of it soft.
            let side = |dots: i32| px((dots as f32 - 0.02) / scale);
            let at = Bounds::new(place.origin, size(side(dots.width.0), side(dots.height.0)));
            let _ = window.paint_image(at, Default::default(), looks.clone(), 0, false);
        }
        if !self.seen.is_empty() {
            // The pictures of a video come so often by themselves, and none is to be missed.
            let frame = if self.site.video.is_some() { FRAME / 2 } else { FRAME };
            let wait = frame.saturating_sub(self.told.elapsed());
            self.told = Instant::now() + wait;
            let (seen, turn) = (std::mem::take(&mut self.seen), self.turn);
            cx.spawn(async move |this, cx| {
                cx.background_executor().timer(wait).await;
                let _ = this.update(cx, |p, cx| {
                    let seen = if p.turn == turn { seen } else { vec![] };
                    for nth in seen {
                        p.ask("Page.screencastFrameAck", json!({"sessionId": nth}), cx);
                    }
                });
            })
            .detach();
        }
    }

    fn fit(&mut self, to: (u32, u32), cx: &mut Context<Self>) {
        if self.fitted.elapsed() >= FITS {
            (self.size, self.fitted) = (to, Instant::now());
            if let Some(c) = &self.chrome {
                c.resize(to);
                self.open += 1;
            }
        } else if !std::mem::replace(&mut self.fits, true) {
            cx.spawn(async move |this, cx| {
                cx.background_executor().timer(FITS).await;
                let _ = this.update(cx, |p, cx| {
                    p.fits = false;
                    cx.notify();
                });
            })
            .detach();
        }
    }

    fn button(&self, id: &'static str, label: &'static str) -> Stateful<Div> {
        let c = self.colors;
        div().id(id).flex_none().px(px(12.)).py(px(5.)).border_1().border_color(c.line).rounded(px(6.)).cursor_pointer().hover(move |s| s.bg(c.hover)).child(label)
    }

    /// What the app says over the page.
    fn says(&self, text: SharedString) -> Div {
        let c = self.colors;
        div().absolute().inset_0().bg(c.ground).text_color(c.faint).text_size(px(14.)).flex().flex_col().items_center().justify_center().gap(px(12.)).p(px(24.)).child(div().max_w(px(420.)).text_center().child(text))
    }

    fn shows_list(&self, list: &List, cx: &mut Context<Self>) -> impl IntoElement + use<> {
        let c = self.colors;
        let mut group = SharedString::default();
        let mut all = div().id("list").occlude().min_w(list.width).max_w(px(500.)).max_h(px(320.)).overflow_y_scroll().py(px(4.)).bg(c.card).text_color(c.text).text_size(px(14.)).border_1().border_color(c.line).rounded(px(6.));
        for (nth, (text, off, of)) in list.options.iter().enumerate() {
            if *of != group {
                group = of.clone();
                all = all.child(div().px(px(10.)).py(px(3.)).text_color(c.faint).child(group.clone()));
            }
            let line = div().id(nth).px(px(10.)).py(px(3.)).min_h(px(26.)).child(text.clone()).when(nth == list.on, |d| d.bg(c.hover));
            all = all.child(match off {
                true => line.text_color(c.faint),
                false => line.cursor_pointer().hover(move |s| s.bg(c.hover)).on_click(cx.listener(move |p, _, _, cx| p.chooses(nth, cx))),
            });
        }
        deferred(anchored().position(self.place.origin + list.at).snap_to_window().child(all.on_mouse_down_out(cx.listener(|p, _, _, cx| {
            p.list = None;
            cx.notify();
        }))))
    }
}

impl List {
    fn read(what: &Value, world: i64) -> Option<List> {
        let number = |key: &str| what[key].as_f64().map(|n| px(n as f32));
        let text = |of: &Value| SharedString::from(of.as_str().unwrap_or_default().to_string());
        let all: Vec<_> = what["list"].as_array()?.iter().enumerate().filter(|(_, o)| o["hidden"] != true).collect();
        let chosen = what["chosen"].as_u64().map(|n| n as usize);
        Some(List {
            on: all.iter().position(|(i, _)| Some(*i) == chosen).unwrap_or(0),
            nth: all.iter().map(|(i, _)| *i).collect(),
            options: all.iter().map(|(_, o)| (text(&o["text"]), o["off"] == true, text(&o["group"]))).collect(),
            at: point(number("left")?, number("bottom")?),
            width: number("width")?,
            world,
        })
    }

    /// To the next one that can be chosen.
    fn goes(&mut self, by: isize) {
        let mut to = self.on;
        while let Some(next) = to.checked_add_signed(by).filter(|n| *n < self.options.len()) {
            to = next;
            if !self.options[to].1 {
                self.on = to;
                return;
            }
        }
    }
}

impl Render for Page {
    fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let (this, c) = (cx.entity(), self.colors);
        let paint = move |place: Bounds<Pixels>, _: (), window: &mut Window, cx: &mut gpui::App| {
            this.update(cx, |p, cx| p.paint(place, window, cx));
            let p = this.read(cx);
            let (focus, pressed) = (p.focus.clone(), p.pressed);
            window.handle_input(&focus, ElementInputHandler::new(place, this.clone()), cx);
            // While the button is down the mouse counts everywhere, also outside.
            if pressed {
                window.on_mouse_event(move |e: &MouseMoveEvent, phase, _, cx| {
                    if phase.bubble() {
                        this.update(cx, |p, cx| p.moves(e, cx));
                    }
                });
            }
        };
        let shown = self.looks.is_some();
        div()
            .id("page")
            .size_full()
            .relative()
            .overflow_hidden()
            .bg(if shown { white() } else { c.ground })
            .key_context("Page")
            .track_focus(&self.focus)
            .on_key_down(cx.listener(Self::key))
            .on_key_up(cx.listener(Self::key_up))
            .child(
                div()
                    .id("looks")
                    .size_full()
                    .cursor(self.cursor)
                    .on_mouse_move(cx.listener(|p, e, _, cx| {
                        if !p.pressed {
                            p.moves(e, cx);
                        }
                    }))
                    .on_hover(cx.listener(|p, on: &bool, _, cx| {
                        // Nothing in the page may stay lit when the mouse is gone.
                        if !on && !p.pressed {
                            let mut to = p.mouse("mouseMoved", p.place.origin, Modifiers::default());
                            (to["x"], to["y"]) = ((-1).into(), (-1).into());
                            p.moved = Some(to);
                            p.steps(cx);
                        }
                    }))
                    .on_scroll_wheel(cx.listener(Self::rolls))
                    .on_mouse_down(MouseButton::Left, cx.listener(Self::presses))
                    .on_mouse_up(MouseButton::Left, cx.listener(Self::lets_go))
                    .on_mouse_up_out(MouseButton::Left, cx.listener(Self::lets_go))
                    .child(canvas(|_, _, _| {}, paint).size_full()),
            )
            .when(!shown && self.wrong.is_none(), |d| d.child(self.says("Opening it…".into())))
            .when_some(self.wrong.clone(), |d, why| {
                d.child(self.says(why).occlude().child(self.button("again", "Try again").on_click(cx.listener(|p, _, _, cx| {
                    p.again(cx);
                }))))
            })
            .when_some(self.asked.as_ref(), |d, a| {
                let text = div().id("asked").flex_1().min_w_0().max_h(px(160.)).overflow_y_scroll().child(a.text.clone());
                let no = a.can_refuse.then(|| self.button("no", "Cancel").on_click(cx.listener(|p, _, _, cx| p.answer(false, cx))));
                let yes = self.button("yes", "OK").on_click(cx.listener(|p, _, _, cx| p.answer(true, cx)));
                // The page waits, so nothing in it can be clicked.
                d.child(div().absolute().inset_0().occlude().flex().flex_col().justify_end().child(
                    div().flex().items_center().gap(px(8.)).p(px(12.)).bg(c.card).text_color(c.text).text_size(px(14.)).border_t_1().border_color(c.line).child(text).children(no).child(yes),
                ))
            })
            .children(self.list.as_ref().map(|l| self.shows_list(l, cx)))
    }
}

impl Focusable for Page {
    fn focus_handle(&self, _: &gpui::App) -> FocusHandle {
        self.focus.clone()
    }
}

/// For letters that are put together from several keys, as with Chinese. All others come as keys.
impl EntityInputHandler for Page {
    fn text_for_range(&mut self, _: Range<usize>, _: &mut Option<Range<usize>>, _: &mut Window, _: &mut Context<Self>) -> Option<String> {
        None
    }

    fn selected_text_range(&mut self, _: bool, _: &mut Window, _: &mut Context<Self>) -> Option<UTF16Selection> {
        Some(UTF16Selection { range: 0..0, reversed: false })
    }

    fn marked_text_range(&self, _: &mut Window, _: &mut Context<Self>) -> Option<Range<usize>> {
        self.marked.clone()
    }

    fn unmark_text(&mut self, _: &mut Window, _: &mut Context<Self>) {
        self.marked = None;
    }

    fn replace_text_in_range(&mut self, _: Option<Range<usize>>, text: &str, _: &mut Window, cx: &mut Context<Self>) {
        self.marked = None;
        self.ask("Input.insertText", json!({"text": text}), cx);
    }

    fn replace_and_mark_text_in_range(&mut self, _: Option<Range<usize>>, text: &str, _: Option<Range<usize>>, _: &mut Window, cx: &mut Context<Self>) {
        let end = text.encode_utf16().count();
        self.marked = (end > 0).then_some(0..end);
        self.ask("Input.imeSetComposition", json!({"text": text, "selectionStart": end, "selectionEnd": end}), cx);
    }

    fn bounds_for_range(&mut self, _: Range<usize>, place: Bounds<Pixels>, _: &mut Window, _: &mut Context<Self>) -> Option<Bounds<Pixels>> {
        // Where the page writes is not known here.
        Some(Bounds::new(point(place.left(), place.bottom() - LINE), size(px(1.), LINE)))
    }

    fn character_index_for_point(&mut self, _: Point<Pixels>, _: &mut Window, _: &mut Context<Self>) -> Option<usize> {
        None
    }
}

/// What is held down, as Chrome counts it.
fn held(m: Modifiers) -> u8 {
    u8::from(m.alt) | u8::from(m.control) << 1 | u8::from(m.platform) << 2 | u8::from(m.shift) << 3
}

/// A key as a page knows it: its name, its place on the keyboard, its number, and what it writes.
fn named(k: &Keystroke) -> (String, String, u32, Option<String>) {
    let plain = !k.modifiers.control && !k.modifiers.alt && !k.modifiers.platform;
    let fixed = |name: &str, number: u32| (name.to_string(), name.to_string(), number, None);
    match k.key.as_str() {
        "enter" => ("Enter".into(), "Enter".into(), 13, Some("\r".into())),
        "space" => (" ".into(), "Space".into(), 32, plain.then(|| " ".into())),
        "tab" => fixed("Tab", 9),
        "backspace" => fixed("Backspace", 8),
        "delete" => fixed("Delete", 46),
        "insert" => fixed("Insert", 45),
        "escape" => fixed("Escape", 27),
        "left" => fixed("ArrowLeft", 37),
        "up" => fixed("ArrowUp", 38),
        "right" => fixed("ArrowRight", 39),
        "down" => fixed("ArrowDown", 40),
        "home" => fixed("Home", 36),
        "end" => fixed("End", 35),
        "pageup" => fixed("PageUp", 33),
        "pagedown" => fixed("PageDown", 34),
        key => {
            if let Some(n) = key.strip_prefix('f').and_then(|n| n.parse::<u32>().ok()).filter(|n| (1..=12).contains(n)) {
                return fixed(&format!("F{n}"), 111 + n);
            }
            let name = k.key_char.clone().filter(|_| plain).unwrap_or_else(|| if k.modifiers.shift { key.to_uppercase() } else { key.into() });
            let (code, number) = match key.as_bytes() {
                [b @ b'a'..=b'z'] => (format!("Key{}", b.to_ascii_uppercase() as char), u32::from(b.to_ascii_uppercase())),
                [b @ b'0'..=b'9'] => (format!("Digit{}", *b as char), u32::from(*b)),
                _ => (String::new(), 0),
            };
            (name, code, number, k.key_char.clone().filter(|_| plain))
        }
    }
}

fn cursor(name: &str) -> CursorStyle {
    match name {
        "pointer" => CursorStyle::PointingHand,
        "text" => CursorStyle::IBeam,
        "crosshair" => CursorStyle::Crosshair,
        "grab" | "move" | "all-scroll" => CursorStyle::OpenHand,
        "grabbing" => CursorStyle::ClosedHand,
        "not-allowed" | "no-drop" => CursorStyle::OperationNotAllowed,
        "ew-resize" | "e-resize" | "w-resize" => CursorStyle::ResizeLeftRight,
        "ns-resize" | "n-resize" | "s-resize" => CursorStyle::ResizeUpDown,
        "nwse-resize" | "nw-resize" | "se-resize" => CursorStyle::ResizeUpLeftDownRight,
        "nesw-resize" | "ne-resize" | "sw-resize" => CursorStyle::ResizeUpRightDownLeft,
        "col-resize" => CursorStyle::ResizeColumn,
        "row-resize" => CursorStyle::ResizeRow,
        _ => CursorStyle::Arrow,
    }
}

/// Whether a link may be opened in the browser of the person: only what can be a page on the internet, and mail. The browser is
/// signed in and has no wall, so a click must not lead to a program on this PC or to something at home.
fn is_outside(to: &str) -> bool {
    if to.starts_with("mailto:") {
        return true;
    }
    let Some(rest) = to.strip_prefix("https://").or_else(|| to.strip_prefix("http://")) else { return false };
    let host = rest.split(['/', '?', '#', '\\']).next().unwrap_or_default();
    // Who names somebody in front of the address wants it to look like another one, and "[" begins an address of IPv6.
    if host.contains(['@', '[', '%']) {
        return false;
    }
    let host = host.split(':').next().unwrap_or_default().trim_end_matches('.').to_lowercase();
    if let Ok(ip) = host.parse::<Ipv4Addr>() {
        let [a, b, ..] = ip.octets();
        return !(ip.is_private() || ip.is_loopback() || ip.is_link_local() || a == 0 || a >= 224 || a == 100 && (64..128).contains(&b));
    }
    let Some((_, end)) = host.rsplit_once('.') else { return false };
    let at_home = ["localhost", "local", "localdomain", "lan", "home", "internal", "intranet", "corp", "private", "box", "arpa", "test", "invalid"];
    !end.is_empty() && !end.starts_with(|c: char| c.is_ascii_digit()) && !at_home.contains(&end)
}
