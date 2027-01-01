//! The keys with X11. A thread with a connection of its own asks the X server for them and sleeps
//! until the server says that one was pressed. It tells the app. For the one that opens the window it then brings that to the front by itself, with
//! the time of the press: a window manager may refuse who cannot say when the person did something.

use std::error::Error;
use std::io::{ErrorKind, Read, Write};
use std::os::fd::AsRawFd;
use std::os::unix::net::UnixStream;
use std::sync::mpsc::channel;
use std::sync::{Arc, Mutex, PoisonError};
use std::time::Duration;

use futures::channel::mpsc::UnboundedSender;
use x11rb::connection::Connection;
use x11rb::errors::ReplyError;
use x11rb::protocol::randr::ConnectionExt as _;
use x11rb::protocol::xkb::{self, ConnectionExt as _};
use x11rb::protocol::xproto::{AtomEnum, ClientMessageEvent, ConnectionExt as _, EventMask, GrabMode, Mapping, ModMask, Window};
use x11rb::protocol::{ErrorKind as Refused, Event};
use x11rb::rust_connection::RustConnection;

use super::{BOTH, Chord, Told, Which};

type Of<T> = Result<T, Box<dyn Error>>;

/// When a key that another program has is tried again, in milliseconds. That can be the app before a
/// newer build, which ends just then. After that it is only tried when somebody asks.
const AGAIN: [i32; 4] = [200, 500, 1000, 3000];
/// How often it looks whether a key that is held down still is, because its end can get lost.
const LOOK: i32 = 250;

// The numbers that X11 has for keys, left and right.
const ALT: [u32; 2] = [0xffe9, 0xffea];
const LOGO: [u32; 2] = [0xffeb, 0xffec];
const NUM_LOCK: [u32; 2] = [0xff7f, 0xff7f];

/// So long the window waits for the app to open what the key opens. An app that hangs comes to the front too.
const OPENS: Duration = Duration::from_millis(200);

/// The number that X11 has for a key without Shift.
fn number(key: &Chord) -> Option<u32> {
    let mut letters = key.key.chars();
    if let (Some(c), None) = (letters.next(), letters.next()) {
        return match u32::from(c) {
            n @ (0x21..=0x7e | 0xa1..=0xff) => Some(n),
            n if n > 0xff => Some(0x0100_0000 | n),
            _ => None,
        };
    }
    let named = [("space", 0x20), ("enter", 0xff0d), ("tab", 0xff09), ("backspace", 0xff08), ("delete", 0xffff), ("insert", 0xff63), ("home", 0xff50), ("end", 0xff57), ("pageup", 0xff55), ("pagedown", 0xff56), ("left", 0xff51), ("up", 0xff52), ("right", 0xff53), ("down", 0xff54), ("pause", 0xff13), ("menu", 0xff67)];
    key.function().map(|n| 0xffbd + n).or_else(|| named.iter().find(|(name, _)| *name == key.key).map(|(_, n)| *n))
}

pub fn knows(key: &Chord) -> bool {
    number(key).is_some()
}

/// The top left of the monitor that the mouse is on, and how wide that is, if a window dot is so many of its dots.
pub fn corner(scale: f32) -> Option<(f32, f32, f32)> {
    let (x, screen) = x11rb::connect(None).ok()?;
    let root = x.setup().roots[screen].root;
    let mouse = x.query_pointer(root).ok()?.reply().ok()?;
    let all = x.randr_get_monitors(root, true).ok()?.reply().ok()?.monitors;
    let has = |from: i16, size: u16, at: i16| (i32::from(from)..i32::from(from) + i32::from(size)).contains(&i32::from(at));
    let m = all.iter().find(|m| has(m.x, m.width, mouse.root_x) && has(m.y, m.height, mouse.root_y)).or(all.first())?;
    Some((f32::from(m.x) / scale, f32::from(m.y) / scale, f32::from(m.width) / scale))
}

type Wants = Arc<Mutex<[Option<Chord>; 2]>>;

/// Dropping it gives the keys back.
pub struct Keys(UnixStream, Wants);

impl Keys {
    /// None if there are no such keys here. As GPUI does, it takes Wayland if there are both.
    pub fn new(want: [Option<Chord>; 2], tell: UnboundedSender<Told>) -> Option<Keys> {
        let there = |name| std::env::var_os(name).is_some_and(|v| !v.is_empty());
        if there("WAYLAND_DISPLAY") || !there("DISPLAY") {
            return None;
        }
        let (mine, its) = UnixStream::pair().ok()?;
        its.set_nonblocking(true).ok()?;
        let wants = Arc::new(Mutex::new(want));
        let own = wants.clone();
        let work = move || {
            if let Err(e) = run(its, &own, &tell) {
                eprintln!("The keys from any program do not work: {e}");
                let _ = tell.unbounded_send(Told::Has([false; 2]));
            }
        };
        std::thread::Builder::new().name("hotkey".into()).spawn(work).ok()?;
        Some(Keys(mine, wants))
    }

    /// These are the keys now. It tries once more to get one that another program had.
    pub fn want(&self, want: [Option<Chord>; 2]) {
        *self.1.lock().unwrap_or_else(PoisonError::into_inner) = want;
        let _ = (&self.0).write_all(b".");
    }
}

fn run(mut asks: UnixStream, wants: &Wants, tell: &UnboundedSender<Told>) -> Of<()> {
    let (x, screen) = x11rb::connect(None)?;
    let root = x.setup().roots[screen].root;
    // A key that is held down repeats itself. With this it is never said to be let go meanwhile.
    x.xkb_use_extension(1, 0)?.reply()?;
    let (once, none) = (xkb::PerClientFlag::DETECTABLE_AUTO_REPEAT, xkb::BoolCtrl::from(0u32));
    x.xkb_per_client_flags(xkb::ID::USE_CORE_KBD.into(), once, once, none, none, none)?.reply()?;

    let (mut has, mut held): ([Places; 2], Option<(u8, Which)>) = Default::default();
    let mut told = None;
    let (mut tries, mut wait, mut anew) = (AGAIN.iter(), -1, true);
    loop {
        while let Some(event) = x.poll_for_event()? {
            match event {
                Event::KeyPress(e) if held.is_none() => {
                    // Beside what is held down the state can say which letters the keyboard has now.
                    let is = |(code, with): &(u8, ModMask)| *code == e.detail && u16::from(*with) == u16::from(e.state) & 0xff;
                    let Some(which) = BOTH.into_iter().zip(&has).find(|(_, places)| places.iter().any(is)).map(|(w, _)| w) else { continue };
                    held = Some((e.detail, which));
                    if which == Which::Request {
                        tell.unbounded_send(Told::Down(which, None))?;
                        continue;
                    }
                    // What is typed right after it must not go where the app was before.
                    let (opened, is_open) = channel();
                    tell.unbounded_send(Told::Down(which, Some(opened)))?;
                    let _ = is_open.recv_timeout(OPENS);
                    front(&x, root, e.time)?;
                }
                Event::KeyRelease(e) => {
                    if let Some((_, which)) = held.take_if(|(code, _)| *code == e.detail) {
                        tell.unbounded_send(Told::Up(which))?;
                    }
                }
                // Another keyboard, or other letters on it: a key can be in another place.
                Event::MappingNotify(e) => anew |= e.request != Mapping::POINTER,
                _ => {}
            }
        }
        match asks.read(&mut [0; 64]) {
            Ok(0) => return Ok(()),
            Ok(_) => (anew, tries) = (true, AGAIN.iter()),
            Err(e) if e.kind() == ErrorKind::WouldBlock => {}
            Err(e) => return Err(e.into()),
        }
        if std::mem::take(&mut anew) {
            wait = -1;
            let want = wants.lock().unwrap_or_else(PoisonError::into_inner).clone();
            let mut wanted: [Places; 2] = Default::default();
            for i in 0..2 {
                wanted[i] = want[i].as_ref().map_or(Ok(vec![]), |key| places(&x, key))?;
                // First all that go, because one can take the place of the other.
                if wanted[i] != has[i] {
                    give_back(&x, root, std::mem::take(&mut has[i]))?;
                }
            }
            for (has, wanted) in has.iter_mut().zip(wanted) {
                if !has.is_empty() || wanted.is_empty() {
                } else if grab(&x, root, &wanted)? {
                    *has = wanted;
                } else {
                    wait = tries.next().map_or(-1, |ms| *ms);
                }
            }
            let now = [0, 1].map(|i| !has[i].is_empty());
            if told.replace(now) != Some(now) {
                tell.unbounded_send(Told::Has(now))?;
            }
            // Something may have come together with an answer, and nothing would wake us for that.
            continue;
        }
        x.flush()?;
        let of = |fd| libc::pollfd { fd, events: libc::POLLIN, revents: 0 };
        let mut both = [of(x.stream().as_raw_fd()), of(asks.as_raw_fd())];
        let quiet = unsafe { libc::poll(both.as_mut_ptr(), 2, if held.is_some() { LOOK } else { wait }) } == 0;
        match held {
            Some((code, which)) if quiet => {
                // The answer can bring the end of it along, which is then no second one.
                if x.query_keymap()?.reply()?.keys[code as usize / 8] >> (code % 8) & 1 == 0 {
                    held = None;
                    tell.unbounded_send(Told::Up(which))?;
                }
            }
            _ => anew = quiet,
        }
    }
}

/// A key of the keyboard, with what has to be held down with it.
type Places = Vec<(u8, ModMask)>;

/// Where a key is. For the X server it is another key while Caps Lock or Num Lock is on, so those are
/// here too. Nothing if the keyboard does not have it.
fn places(x: &RustConnection, key: &Chord) -> Of<Places> {
    let (first, last) = (x.setup().min_keycode, x.setup().max_keycode);
    let board = x.get_keyboard_mapping(first, last - first + 1)?.reply()?;
    let rows = || (first..=last).zip(board.keysyms.chunks(board.keysyms_per_keycode as usize));
    let Some(sign) = number(key) else { return Ok(vec![]) };
    // With Shift or other letters it can be a sign that is not the first one there.
    let Some((code, _)) = rows().find(|(_, row)| row[0] == sign).or_else(|| rows().find(|(_, row)| row.contains(&sign))) else { return Ok(vec![]) };

    let held = x.get_modifier_mapping()?.reply()?;
    let each = held.keycodes_per_modifier() as usize;
    // Which of the eight that can be held down is the one with this key.
    let with = |signs: [u32; 2]| {
        let has = |code: &u8| rows().any(|(c, row)| c == *code && row.iter().any(|s| signs.contains(s)));
        (0..8).find(|i| held.keycodes[i * each..(i + 1) * each].iter().any(has)).map_or(0, |i| 1u16 << i)
    };
    let (alt, logo, caps, num) = (with(ALT), with(LOGO), u16::from(ModMask::LOCK), with(NUM_LOCK));
    if key.alt && alt == 0 || key.logo && logo == 0 {
        return Ok(vec![]);
    }
    let all = [(key.ctrl, u16::from(ModMask::CONTROL)), (key.shift, u16::from(ModMask::SHIFT)), (key.alt, alt), (key.logo, logo)].into_iter().filter(|(on, _)| *on).fold(0, |all, (_, m)| all | m);
    let mut list: Places = [0, caps, num, caps | num].map(|lock| (code, ModMask::from(all | lock))).into();
    if num == 0 {
        list.truncate(2);
    }
    Ok(list)
}

/// Takes all of them, or none if another program has one.
fn grab(x: &RustConnection, root: Window, wanted: &Places) -> Of<bool> {
    for (i, (code, held)) in wanted.iter().enumerate() {
        match x.grab_key(false, root, *held, *code, GrabMode::ASYNC, GrabMode::ASYNC)?.check() {
            Ok(()) => {}
            Err(ReplyError::X11Error(e)) if e.error_kind == Refused::Access => {
                give_back(x, root, wanted[..i].to_vec())?;
                return Ok(false);
            }
            Err(e) => return Err(e.into()),
        }
    }
    Ok(true)
}

fn give_back(x: &RustConnection, root: Window, has: Places) -> Of<()> {
    for (code, held) in has {
        x.ungrab_key(code, root, held)?.check()?;
    }
    Ok(())
}

/// Brings the window of this program to the front. It asks as a task bar does: what a program asks for itself, a
/// window manager may only show as a wish, above all from another workspace.
fn front(x: &RustConnection, root: Window, time: u32) -> Of<()> {
    let atom = |name: &str| -> Of<u32> { Ok(x.intern_atom(false, name.as_bytes())?.reply()?.atom) };
    let (list, owner, active) = (atom("_NET_CLIENT_LIST")?, atom("_NET_WM_PID")?, atom("_NET_ACTIVE_WINDOW")?);
    let all = x.get_property(false, root, list, AtomEnum::WINDOW, 0, 4096)?.reply()?;
    for window in all.value32().into_iter().flatten() {
        // One that is gone by now has no answer.
        let Ok(of) = x.get_property(false, window, owner, AtomEnum::CARDINAL, 0, 1)?.reply() else { continue };
        if of.value32().and_then(|mut v| v.next()) == Some(std::process::id()) {
            let ask = ClientMessageEvent::new(32, window, active, [2, time, 0, 0, 0]);
            x.send_event(false, root, EventMask::SUBSTRUCTURE_REDIRECT | EventMask::SUBSTRUCTURE_NOTIFY, ask)?;
        }
    }
    Ok(())
}
