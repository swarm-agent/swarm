//! The small sign over all programs that says how a request to the companion stands, see request.rs. It never takes the
//! keyboard: with X11 it is a window that no window manager looks after. A program cannot open such a window with Wayland,
//! so there it is a notification of the desktop.

use std::collections::VecDeque;
use std::process::Command;
use std::sync::mpsc::{Sender, channel};

use gpui::prelude::*;
use gpui::{AnyWindowHandle, Bounds, Context, FontWeight, SharedString, WeakEntity, Window, WindowBounds, WindowHandle, WindowKind, WindowOptions, div, point, px, size};

use crate::app::App;
use crate::hotkey::corner;
use crate::kit::*;
use crate::mode::wave;
use crate::talk::bars;

const WIDTH: f32 = 440.;
/// With two lines of text, and so much more for each other one.
const HEIGHT: f32 = 84.;
const LINE: f32 = 18.;
/// So many letters are in a line at least, and at most so many lines are shown.
const LETTERS: usize = 48;
const LINES: usize = 9;
/// So far from the top of the screen.
const TOP: f32 = 48.;

#[derive(Clone, Copy, PartialEq)]
pub enum Sign {
    Busy,
    /// How loud the person is.
    Loud,
    Speaks,
    /// Something to read.
    Note,
}

#[derive(Clone, PartialEq)]
pub struct Look {
    pub sign: Sign,
    pub word: SharedString,
    pub text: SharedString,
    /// What the button does.
    pub ends: &'static str,
}

impl Look {
    /// It stays small while something goes on. A note has room to be read.
    fn lines(&self) -> usize {
        if self.sign != Sign::Note {
            return 2;
        }
        self.text.lines().map(|l| l.chars().count().div_ceil(LETTERS).max(1)).sum::<usize>().clamp(2, LINES)
    }

    fn height(&self) -> f32 {
        HEIGHT + LINE * (self.lines() - 2) as f32
    }
}

pub struct Pill {
    look: Look,
    theme: Theme,
    loud: VecDeque<f32>,
    app: WeakEntity<App>,
    /// The one of the app.
    window: AnyWindowHandle,
}

impl Render for Pill {
    fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let (t, look) = (self.theme, &self.look);
        let sign = match look.sign {
            Sign::Busy => busy(&t, "request-busy"),
            Sign::Loud => bars(&t, &self.loud).into_any_element(),
            Sign::Speaks => wave(t.accent).into_any_element(),
            Sign::Note => div().flex_none().size(px(9.)).rounded(px(2.)).bg(t.accent).into_any_element(),
        };
        let app = self.app.clone();
        let ends = link(&t, "request-ends", look.ends).flex_none().on_click(move |_, _, cx| {
            cx.stop_propagation();
            let _ = app.update(cx, |a, cx| a.request_stops(cx));
        });
        let words = col()
            .flex_1()
            .min_w_0()
            .child(div().text_size(px(14.)).line_height(px(20.)).font_weight(FontWeight::BOLD).child(look.word.clone()))
            .child(div().text_size(px(13.)).line_height(px(LINE)).text_color(t.muted).line_clamp(look.lines()).child(look.text.clone()));
        row()
            .id("request")
            .size_full()
            .px(px(16.))
            .gap(px(14.))
            .bg(t.card)
            .border_1()
            .border_color(t.accent)
            .font_family(t.font())
            .text_color(t.text)
            .cursor_pointer()
            .child(row().flex_none().w(px(48.)).justify_center().child(sign))
            .child(words)
            .child(ends)
            .on_click(cx.listener(|p, _, _, cx| {
                let (app, window) = (p.app.clone(), p.window);
                // This window can be gone after it.
                cx.defer(move |cx| {
                    let _ = window.update(cx, |_, window, cx| app.update(cx, |a, cx| a.request_opens(window, cx)));
                });
            }))
    }
}

pub enum Shown {
    Window(WindowHandle<Pill>),
    /// Takes the next text, or nothing to take it away.
    Desktop(Sender<Option<Look>>),
}

impl Shown {
    /// None if there is no way to show it.
    pub fn new(look: Look, theme: Theme, app: WeakEntity<App>, window: AnyWindowHandle, scale: f32, cx: &mut gpui::App) -> Option<Shown> {
        if cfg!(target_os = "linux") && std::env::var_os("WAYLAND_DISPLAY").is_some_and(|v| !v.is_empty()) {
            let (to, looks) = channel();
            std::thread::spawn(move || notify(looks));
            let _ = to.send(Some(look));
            return Some(Shown::Desktop(to));
        }
        let (x, y, wide) = corner(scale).or_else(|| {
            let at = cx.primary_display()?.bounds();
            Some((at.origin.x.into(), at.origin.y.into(), at.size.width.into()))
        })?;
        let at = Bounds::new(point(px(x + (wide - WIDTH) / 2.), px(y + TOP)), size(px(WIDTH), px(look.height())));
        let options = WindowOptions { window_bounds: Some(WindowBounds::Windowed(at)), titlebar: None, focus: false, kind: WindowKind::PopUp, is_movable: false, app_id: Some("swarm-request".into()), ..Default::default() };
        let pill = cx.open_window(options, |_, cx| cx.new(|_| Pill { look, theme, loud: VecDeque::from([0.; 9]), app, window }));
        pill.inspect_err(|e| eprintln!("The sign of a request cannot be shown: {e}")).ok().map(Shown::Window)
    }

    pub fn show(&self, look: Look, cx: &mut gpui::App) {
        match self {
            Shown::Desktop(to) => drop(to.send(Some(look))),
            Shown::Window(w) => {
                let _ = w.update(cx, |p, window, cx| {
                    if p.look.height() != look.height() {
                        window.resize(size(px(WIDTH), px(look.height())));
                    }
                    p.look = look;
                    cx.notify();
                });
            }
        }
    }

    /// The theme is another one.
    pub fn on(&self, t: Theme, cx: &mut gpui::App) {
        if let Shown::Window(w) = self {
            let _ = w.update(cx, |p, _, cx| {
                p.theme = t;
                cx.notify();
            });
        }
    }

    pub fn hears(&self, level: f32, cx: &mut gpui::App) {
        if let Shown::Window(w) = self {
            let _ = w.update(cx, |p, _, cx| {
                p.loud.pop_front();
                p.loud.push_back(level);
                cx.notify();
            });
        }
    }

    pub fn close(self, cx: &mut gpui::App) {
        match self {
            Shown::Desktop(to) => drop(to.send(None)),
            Shown::Window(w) => drop(w.update(cx, |_, window, _| window.remove_window())),
        }
    }
}

/// Shows each as the same notification, over the bus of the desktop. `gdbus` comes with GLib, which every desktop with GTK has.
fn notify(looks: std::sync::mpsc::Receiver<Option<Look>>) {
    let mut id = 0u32;
    let call = |method: &str, args: &[String]| {
        let to = ["call", "--session", "--timeout", "2", "--dest", "org.freedesktop.Notifications", "--object-path", "/org/freedesktop/Notifications", "--method"];
        let out = Command::new("gdbus").args(to).arg(format!("org.freedesktop.Notifications.{method}")).args(args).output();
        out.ok().filter(|o| o.status.success()).map(|o| String::from_utf8_lossy(&o.stdout).into_owned())
    };
    let quoted = |text: &str| format!("\"{}\"", text.replace('\\', "\\\\").replace('"', "\\\"").replace('\n', "\\n"));
    let plain = |text: &str| text.replace('&', "&amp;").replace('<', "&lt;").replace('>', "&gt;");
    let mut last = None;
    while let Ok(mut look) = looks.recv() {
        // Only the newest counts.
        while let Ok(newer) = looks.try_recv() {
            look = newer;
        }
        let Some(look) = look else { break };
        // The words come often, and a desktop would show each as new.
        let what = (look.word.clone(), if look.sign == Sign::Note { look.text.clone() } else { "".into() });
        if last.replace(what.clone()) == Some(what) {
            continue;
        }
        let args = [quoted("Swarm"), format!("uint32 {id}"), quoted(""), quoted(&look.word), quoted(&plain(&look.text)), "@as []".into(), "@a{sv} {\"transient\": <true>}".into(), "int32 0".into()];
        // "(uint32 7,)"
        if let Some(n) = call("Notify", &args).and_then(|s| s.split("uint32 ").nth(1)?.split(',').next()?.trim().parse().ok()) {
            id = n;
        }
    }
    if id > 0 {
        call("CloseNotification", &[format!("uint32 {id}")]);
    }
}
