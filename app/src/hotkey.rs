//! The keys that work from any program, also while the window is hidden or on another workspace: one is held to say a request
//! to the companion, and one brings the window to the front. How a system gives such keys is in a file of its own with the same
//! things in it, `Keys` and `corner`, which give nothing where it cannot be. `swarm-app --request` does the same as the first key, for a
//! desktop that gives no program such a key. What they do is decided in `App::key` alone.

use std::io::{Read, Write};
use std::os::unix::net::{UnixListener, UnixStream};
use std::path::PathBuf;
use std::rc::Rc;
use std::sync::mpsc::Sender;
use std::time::Duration;

use futures::StreamExt;
use futures::channel::mpsc::{UnboundedSender, unbounded};
use gpui::{Context, Keystroke, Subscription, Window};

use crate::app::App;
use crate::place::Known;

#[cfg(target_os = "linux")]
#[path = "hotkey_x11.rs"]
mod system;
#[cfg(not(target_os = "linux"))]
#[path = "hotkey_other.rs"]
mod system;

pub use system::corner;

#[derive(Clone, Copy, PartialEq, Debug)]
pub enum Which {
    /// Held while the person says one request to the companion.
    Request,
    /// Opens the window with the companion.
    Open,
}

pub const BOTH: [Which; 2] = [Which::Request, Which::Open];

impl Which {
    fn id(self) -> &'static str {
        if self == Which::Request { "request" } else { "open" }
    }

    fn usual(self) -> &'static str {
        if self == Which::Request { "ctrl-alt-enter" } else { "ctrl-alt-space" }
    }
}

/// A key with what is held down with it.
#[derive(Clone, PartialEq, Debug)]
pub struct Chord {
    pub ctrl: bool,
    pub alt: bool,
    pub shift: bool,
    pub logo: bool,
    /// As GPUI calls it.
    pub key: String,
}

impl Chord {
    /// "ctrl-alt-space", as the app keeps it.
    fn parse(text: &str) -> Option<Chord> {
        let mut c = Chord { ctrl: false, alt: false, shift: false, logo: false, key: String::new() };
        let mut rest = text;
        while let Some((held, after)) = rest.split_once('-').filter(|(_, after)| !after.is_empty()) {
            match held {
                "ctrl" => c.ctrl = true,
                "alt" => c.alt = true,
                "shift" => c.shift = true,
                "super" => c.logo = true,
                _ => return None,
            }
            rest = after;
        }
        c.key = rest.to_string();
        (!rest.is_empty()).then_some(c)
    }

    fn held(&self) -> impl Iterator<Item = &str> {
        [(self.ctrl, "ctrl"), (self.alt, "alt"), (self.shift, "shift"), (self.logo, "super")].into_iter().filter(|(on, _)| *on).map(|(_, name)| name)
    }

    fn text(&self) -> String {
        self.held().chain([self.key.as_str()]).collect::<Vec<_>>().join("-")
    }

    /// For the person: "Ctrl Alt Space".
    pub fn name(&self) -> String {
        let big = |w: &str| w.chars().take(1).flat_map(char::to_uppercase).chain(w.chars().skip(1)).collect::<String>();
        self.held().chain([self.key.as_str()]).map(big).collect::<Vec<_>>().join(" ")
    }

    /// F1 to F24. Nobody writes with them, so they can be alone.
    pub fn function(&self) -> Option<u32> {
        self.key.strip_prefix('f')?.parse().ok().filter(|n| (1..=24).contains(n))
    }

    fn of(k: &Keystroke) -> Result<Chord, &'static str> {
        let m = k.modifiers;
        let c = Chord { ctrl: m.control, alt: m.alt, shift: m.shift, logo: m.platform, key: k.key.clone() };
        match () {
            _ if !system::knows(&c) => Err("This key cannot be used. Try another one."),
            _ if !(c.ctrl || c.alt || c.logo) && c.function().is_none() => Err("You need this key to write. Hold Ctrl, Alt or Super with it, or take F1 to F24."),
            _ => Ok(c),
        }
    }
}

/// What somebody did with a key. While it is held down there is only the first one.
pub enum Told {
    /// It was pressed. The window comes to the front when it hears that the app has done what the key does.
    Down(Which, Option<Sender<()>>),
    /// It was let go, or nobody can know any more that it is held.
    Up(Which),
    /// Which of the two the app has now, in the order of `BOTH`.
    Has([bool; 2]),
    /// `swarm-app --request` ran, or `swarm-app --request stop`.
    Command { stop: bool },
}

/// The keys as the settings show them.
#[derive(Default)]
pub struct Hotkeys {
    keys: Option<Rc<system::Keys>>,
    pub has: Option<[bool; 2]>,
    /// The person presses a new one, and what was wrong with the last one they tried.
    pub choosing: Option<(Which, &'static str)>,
    listens: Option<Subscription>,
}

impl Hotkeys {
    /// This system gives the app keys.
    pub fn are_there(&self) -> bool {
        self.keys.is_some()
    }
}

impl Known {
    /// None if the person wants none.
    pub fn chord(&self, which: Which) -> Option<Chord> {
        Chord::parse(self.keys.get(which.id()).map_or(which.usual(), String::as_str))
    }
}

/// Where the command finds the app.
fn door() -> Option<PathBuf> {
    std::env::var_os("XDG_RUNTIME_DIR").filter(|d| !d.is_empty()).map(|d| PathBuf::from(d).join("swarm-app.sock"))
}

/// `swarm-app --request`: tells the app whose window is open.
pub fn command(stop: bool) -> Result<(), String> {
    let mut app = door().and_then(|f| UnixStream::connect(f).ok()).ok_or("Swarm's window is not open. Open it first.")?;
    app.write_all(if stop { b"stop" } else { b"request" }).map_err(|e| e.to_string())
}

/// The app that began last hears the commands: a newer build that takes over begins while the old one is still there.
fn hear_commands(tell: UnboundedSender<Told>) {
    let Some(file) = door() else { return };
    let _ = std::fs::remove_file(&file);
    let Ok(all) = UnixListener::bind(file) else { return };
    std::thread::spawn(move || {
        for mut one in all.incoming().flatten() {
            let mut said = String::new();
            let _ = one.set_read_timeout(Some(Duration::from_secs(1)));
            if one.read_to_string(&mut said).is_ok() && tell.unbounded_send(Told::Command { stop: said == "stop" }).is_err() {
                return;
            }
        }
    });
}

impl App {
    /// From the start of the app until it ends.
    pub fn watch_key(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let (tell, mut news) = unbounded();
        self.requests.window = Some(window.window_handle());
        if !self.trial {
            hear_commands(tell.clone());
        }
        self.hotkeys.keys = system::Keys::new(self.chords(), tell).map(Rc::new);
        // If another program had a key, that may have ended when the person comes back here.
        cx.observe_window_activation(window, move |a, window, _| {
            if let Some(keys) = a.hotkeys.keys.as_ref().filter(|_| window.is_window_active()) {
                keys.want(a.chords());
            }
        })
        .detach();
        // For bench/app, which cannot see that it was let go.
        let says = std::env::var_os("SWARM_APP_SAYS_KEY").is_some();
        cx.spawn_in(window, async move |this, cx| {
            while let Some(told) = news.next().await {
                match told {
                    Told::Down(Which::Open, _) if says => eprintln!("key Down"),
                    Told::Up(Which::Open) if says => eprintln!("key Up"),
                    _ => {}
                }
                if this.update_in(cx, |a, window, cx| a.key(told, window, cx)).is_err() {
                    return;
                }
            }
        })
        .detach();
    }

    fn chords(&self) -> [Option<Chord>; 2] {
        BOTH.map(|w| self.known.chord(w))
    }

    /// The one place that decides what the keys do. One is held for a request, see request.rs. The other opens the
    /// companion, to talk with it if somebody can hear and speak here, and it leaves voice mode, wherever that is on.
    fn key(&mut self, told: Told, window: &mut Window, cx: &mut Context<Self>) {
        self.requests.scale = window.scale_factor();
        match told {
            Told::Has(has) => {
                self.hotkeys.has = Some(has);
                cx.notify();
            }
            // Who chooses a key can press one that the app has already: then the window does not get it.
            Told::Down(which, opened) if self.hotkeys.choosing.is_some() => {
                if let Some(c) = self.known.chord(which) {
                    self.choose_key(Ok(c), cx);
                }
                drop(opened);
            }
            Told::Down(Which::Request, _) => self.request_begins(true, cx),
            Told::Up(Which::Request) => self.request_let_go(cx),
            Told::Command { stop: true } => self.request_stops(cx),
            Told::Command { stop: false } => self.request_pressed(cx),
            Told::Down(Which::Open, opened) => {
                if self.inside {
                    if self.mode.is_some() { self.leave_voice(cx) } else { self.call_companion(window, cx) }
                }
                if let Some(opened) = opened {
                    let _ = opened.send(());
                }
            }
            Told::Up(Which::Open) => {}
        }
    }

    /// The next key that is pressed in the window is the new one. Escape leaves the old one.
    pub fn new_key(&mut self, which: Which, cx: &mut Context<Self>) {
        let app = cx.entity().downgrade();
        self.hotkeys.choosing = Some((which, ""));
        self.hotkeys.listens = Some(cx.intercept_keystrokes(move |e, _, cx| {
            cx.stop_propagation();
            let k = e.keystroke.clone();
            let _ = app.update(cx, |a, cx| if k.key == "escape" { a.leave_key(cx) } else { a.choose_key(Chord::of(&k), cx) });
        }));
        cx.notify();
    }

    pub fn leave_key(&mut self, cx: &mut Context<Self>) {
        (self.hotkeys.choosing, self.hotkeys.listens) = (None, None);
        cx.notify();
    }

    fn choose_key(&mut self, key: Result<Chord, &'static str>, cx: &mut Context<Self>) {
        let Some((which, _)) = self.hotkeys.choosing else { return };
        let other = BOTH.into_iter().find(|w| *w != which).and_then(|w| self.known.chord(w));
        match key {
            Ok(c) if Some(&c) == other.as_ref() => self.hotkeys.choosing = Some((which, "That is the other key here already.")),
            Ok(c) => {
                self.keep_key(which, &c.text(), cx);
                self.leave_key(cx);
            }
            Err(why) => self.hotkeys.choosing = Some((which, why)),
        }
        cx.notify();
    }

    /// Nothing is no key.
    pub fn keep_key(&mut self, which: Which, key: &str, cx: &mut Context<Self>) {
        self.known.change(|k| {
            k.keys.insert(which.id().into(), key.into());
        });
        if let Some(keys) = &self.hotkeys.keys {
            keys.want(self.chords());
        }
        cx.notify();
    }
}
