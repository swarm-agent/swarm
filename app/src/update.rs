//! A newer build of the app: seeing that it is on the disk, saying so, and going over to it.
//!
//! The new one is started beside this one, and both talk over a socket, one line of JSON at
//! a time. It is told where the person is, says when it shows that, and only then does this
//! one end. Until then nothing here has changed, so if it does not start, the person goes on.

use std::fs::{File, Metadata};
use std::io::{BufRead, BufReader, Read, Write};
use std::os::fd::{AsFd, AsRawFd, OwnedFd};
use std::os::unix::fs::MetadataExt;
use std::os::unix::net::UnixStream;
use std::os::unix::process::CommandExt;
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::time::{Duration, Instant, SystemTime};

use gpui::prelude::*;
use gpui::{AnyElement, Bounds, Context, Div, Entity, Window, WindowBounds, point, px, size};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};

use crate::app::App;
use crate::home::Page;
use crate::home::sides::Side;
use crate::kit::*;
use crate::place::Place;
use crate::state::Swarm;

/// How often the program file is looked at.
const LOOK: Duration = Duration::from_secs(2);
/// How long the new build may take for each step until it shows the same as this one.
const PATIENCE: Duration = Duration::from_secs(20);
/// How long a click on a release still counts for the app that comes with it. Swarm may have to copy much first.
const CLICKED: Duration = Duration::from_secs(15 * 60);

/// Which file is there, and in which state.
#[derive(Clone, Copy, PartialEq)]
struct Stamp {
    file: (u64, u64),
    size: u64,
    written: Option<SystemTime>,
}

impl Stamp {
    fn of(m: &Metadata) -> Stamp {
        Stamp { file: (m.dev(), m.ino()), size: m.len(), written: m.modified().ok() }
    }
}

/// A build that is newer than this one, and can be started.
#[derive(Clone, PartialEq)]
pub struct Newer {
    program: PathBuf,
    stamp: Stamp,
}

/// What the person sees of it.
#[derive(Default)]
pub enum Update {
    #[default]
    None,
    Here(Newer),
    Opening,
    Failed(Newer, String),
}

/// The program file, and the build that runs. That one stays open, so it can still be read
/// when another one is in its place.
struct Program {
    path: PathBuf,
    runs: File,
    seen: Option<Stamp>,
    judged: Option<(Stamp, bool)>,
}

impl Program {
    fn new() -> Option<Program> {
        let path = std::env::current_exe().ok()?;
        let runs = File::open(if cfg!(target_os = "linux") { Path::new("/proc/self/exe") } else { &path }).ok()?;
        Some(Program { path, runs, seen: None, judged: None })
    }

    fn look(&mut self) -> Option<Newer> {
        let own = Stamp::of(&self.runs.metadata().ok()?);
        let now = std::fs::metadata(&self.path).ok().map(|m| Stamp::of(&m));
        // One that changed since the last look may still be being written.
        if std::mem::replace(&mut self.seen, now) != now {
            return None;
        }
        let stamp = now.filter(|s| *s != own)?;
        if self.judged.is_none_or(|(s, _)| s != stamp) {
            let good = stamp.written > own.written && !self.is_same().ok()? && starts(&self.path)?;
            self.judged = Some((stamp, good));
        }
        self.judged.filter(|(_, good)| *good).map(|_| Newer { program: self.path.clone(), stamp })
    }

    /// Building again without a change makes a new file with the same in it.
    fn is_same(&self) -> std::io::Result<bool> {
        use std::os::unix::fs::FileExt;
        let mut new = File::open(&self.path)?;
        if new.metadata()?.len() != self.runs.metadata()?.len() {
            return Ok(false);
        }
        let (mut a, mut b, mut at) = (vec![0; 1 << 16], vec![0; 1 << 16], 0);
        loop {
            let n = new.read(&mut a)?;
            if n == 0 {
                return Ok(true);
            }
            self.runs.read_exact_at(&mut b[..n], at)?;
            if a[..n] != b[..n] {
                return Ok(false);
            }
            at += n as u64;
        }
    }
}

/// Whether a build is whole and fits this computer: it can say its name. None if it cannot be
/// known yet: Linux starts no program that somebody still writes to.
fn starts(program: &Path) -> Option<bool> {
    let mut child = Command::new(program).arg("--version").stdin(Stdio::null()).stdout(Stdio::piped()).stderr(Stdio::null()).spawn().ok()?;
    let from = Instant::now();
    while from.elapsed() < Duration::from_secs(5) {
        if let Ok(Some(how)) = child.try_wait() {
            let mut said = String::new();
            let _ = child.stdout.take()?.take(100).read_to_string(&mut said);
            return Some(how.success() && said.starts_with("swarm-app "));
        }
        std::thread::sleep(Duration::from_millis(20));
    }
    end(&mut child);
    Some(false)
}

/// The first line of a reason. All of it is in `swarm status`.
fn first(why: &str) -> String {
    let line = why.trim().lines().next().unwrap_or("");
    let short: String = line.chars().take(200).collect();
    if short.len() < why.trim().len() { format!("{} …", short.trim_end_matches(':')) } else { short }
}

fn end(child: &mut Child) {
    let _ = child.kill();
    let _ = child.wait();
}

/// Where the person is. Builds of different age read it, so all of it can be missing.
#[derive(Clone, Default, PartialEq, Deserialize, Serialize)]
#[serde(default)]
pub struct Spot {
    /// The first start is over.
    inside: bool,
    page: Value,
    /// The server that it is on, or "" for this PC. Older builds do not say it.
    on: Option<String>,
    open: String,
    /// The servers that are shown are only for this time.
    pub once: bool,
    /// Where the person reads in it, if not at the end.
    place: Value,
    draft: String,
    cursor: usize,
    /// How the window is, and its place and size.
    window: (String, [f32; 4]),
}

impl Spot {
    pub fn window(&self) -> Option<WindowBounds> {
        let (how, [x, y, w, h]) = &self.window;
        let at = Bounds::new(point(px(*x), px(*y)), size(px(*w), px(*h)));
        match how.as_str() {
            "windowed" => Some(WindowBounds::Windowed(at)),
            "maximized" => Some(WindowBounds::Maximized(at)),
            "fullscreen" => Some(WindowBounds::Fullscreen(at)),
            _ => None,
        }
    }
}

/// The socket between the two builds.
struct Link(BufReader<UnixStream>);

impl Link {
    fn say(&mut self, what: impl Serialize) -> Result<(), String> {
        writeln!(self.0.get_mut(), "{}", json!(what)).map_err(|e| e.to_string())
    }

    /// None if the other one is gone.
    fn hear<T: serde::de::DeserializeOwned>(&mut self) -> Result<Option<T>, String> {
        let mut line = String::new();
        match self.0.read_line(&mut line) {
            Ok(0) => Ok(None),
            Ok(_) => serde_json::from_str(&line).map(Some).map_err(|e| e.to_string()),
            Err(e) if e.kind() == std::io::ErrorKind::WouldBlock => Err("It took too long.".into()),
            Err(_) => Ok(None),
        }
    }
}

/// The new build, as the old one sees it.
struct Next {
    child: Child,
    link: Link,
}

impl Next {
    fn start(program: &Path, place: &Place, servers: &[String]) -> Result<Next, String> {
        let (mine, its) = UnixStream::pair().map_err(|e| e.to_string())?;
        mine.set_read_timeout(Some(PATIENCE)).map_err(|e| e.to_string())?;
        mine.set_write_timeout(Some(PATIENCE)).map_err(|e| e.to_string())?;
        let mut c = Command::new(program);
        c.arg("--take-over").arg("--dir").arg(&place.dir);
        if let Some(home) = &place.home {
            c.arg("--home").arg(home);
        }
        for server in servers {
            c.arg("--server").arg(server);
        }
        // A process group of its own: what ends this one does not end it.
        let child = c.stdin(OwnedFd::from(its)).process_group(0).spawn().map_err(|e| e.to_string())?;
        Ok(Next { child, link: Link(BufReader::new(mine)) })
    }

    /// Tells it where the person is, and waits until it shows that.
    fn show(&mut self, spot: &Spot) -> Result<(), String> {
        let told = self.link.say(spot);
        match self.link.hear::<String>()? {
            Some(problem) if problem.is_empty() => told,
            Some(problem) => Err(problem),
            None => Err(match self.child.wait() {
                Ok(how) => format!("It ended at once ({how})."),
                Err(e) => e.to_string(),
            }),
        }
    }
}

/// What the new build got from the old one.
pub struct Arrival {
    link: Link,
    pub spot: Spot,
}

impl Arrival {
    /// The socket is where the input of a program is. It waits there until the old one has
    /// said where the person is.
    pub fn new() -> Option<Arrival> {
        let mut link = Link(BufReader::new(UnixStream::from(std::io::stdin().as_fd().try_clone_to_owned().ok()?)));
        if let Ok(null) = File::open("/dev/null") {
            unsafe { libc::dup2(null.as_raw_fd(), 0) };
        }
        let spot = link.hear().ok()??;
        Some(Arrival { link, spot })
    }

    /// The computer that the person is on. An older build shows only one, and names it if it
    /// is a server.
    pub fn on(&mut self, servers: &[String]) -> &str {
        self.spot.on.get_or_insert_with(|| servers.first().cloned().unwrap_or_default())
    }
}

impl App {
    /// Looks for a newer build as long as the app runs. Not while trying things out: that
    /// Swarm ends with this window, so there would be nothing to go on with.
    pub fn watch_program(&self, window: &Window, cx: &mut Context<Self>) {
        let Some(mut program) = Program::new().filter(|_| !self.trial) else { return };
        cx.spawn_in(window, async move |this, cx| {
            loop {
                let newer;
                (program, newer) = cx
                    .background_executor()
                    .spawn(async move {
                        let newer = program.look();
                        (program, newer)
                    })
                    .await;
                let seen = this.update_in(cx, |a, window, cx| {
                    let next = match (&a.update, newer) {
                        (Update::Opening, _) | (Update::None, None) | (Update::Failed(..), None) => return,
                        (Update::Here(old) | Update::Failed(old, _), Some(new)) if *old == new => return,
                        (_, Some(new)) => Update::Here(new),
                        (Update::Here(_), None) => Update::None,
                    };
                    a.update = next;
                    // It came with the release that was clicked, so this is the same click.
                    if let Update::Here(to) = &a.update
                        && a.updating.take().is_some_and(|(_, since)| since.elapsed() < CLICKED)
                    {
                        a.go_over(to.clone(), window, cx);
                    }
                    cx.notify();
                });
                if seen.is_err() {
                    return;
                }
                cx.background_executor().timer(LOOK).await;
            }
        })
        .detach();
    }

    fn spot(&self, window: &Window, cx: &Context<Self>) -> Spot {
        let (how, at) = match window.window_bounds() {
            WindowBounds::Windowed(b) => ("windowed", b),
            WindowBounds::Maximized(b) => ("maximized", b),
            WindowBounds::Fullscreen(b) => ("fullscreen", b),
        };
        let input = self.input.read(cx);
        Spot {
            inside: self.inside,
            page: json!(self.page),
            on: Some(self.swarm.read(cx).place.server.clone().unwrap_or_default()),
            open: self.swarm.read(cx).open.clone(),
            once: self.once,
            place: json!(self.reading.place()),
            draft: input.text(),
            cursor: input.cursor(),
            window: (how.into(), [at.origin.x, at.origin.y, at.size.width, at.size.height].map(f32::from)),
        }
    }

    /// Opens the newer build, and ends this one once the other shows the same.
    fn go_over(&mut self, to: Newer, window: &mut Window, cx: &mut Context<Self>) {
        self.update = Update::Opening;
        cx.notify();
        let (program, place) = (to.program.clone(), self.all.here().read(cx).place.clone());
        let servers: Vec<_> = self.all.servers().iter().filter(|_| self.ways.as_ref().is_some_and(|w| w.is_once())).filter_map(|on| on.read(cx).place.server.clone()).collect();
        let mut spot = self.spot(window, cx);
        cx.spawn_in(window, async move |this, cx| {
            let work = cx.background_executor().clone();
            let mut next = work.spawn(async move { Next::start(&program, &place, &servers) }).await;
            let from = Instant::now();
            // What the person does here in the meantime goes along too.
            let problem = loop {
                let mut n = match next {
                    Ok(n) => n,
                    Err(e) => break e,
                };
                let told = spot.clone();
                next = work
                    .spawn(async move {
                        let shown = n.show(&told);
                        if shown.is_err() {
                            end(&mut n.child);
                        }
                        shown.map(|_| n)
                    })
                    .await;
                if next.is_err() {
                    continue;
                }
                // A message that is on its way has to arrive first.
                while from.elapsed() < PATIENCE && this.read_with(cx, |a, cx| a.swarm.read(cx).sending.is_some()).unwrap_or(false) {
                    work.timer(Duration::from_millis(30)).await;
                }
                let same = this.update_in(cx, |a, window, cx| {
                    let now = a.spot(window, cx);
                    let same = Spot { window: spot.window.clone(), ..now.clone() } == spot;
                    if same {
                        cx.quit();
                    }
                    spot = now;
                    same
                });
                if same.unwrap_or(true) {
                    return;
                }
            };
            let _ = this.update(cx, |a, cx| {
                a.update = Update::Failed(to, problem);
                cx.notify();
            });
        })
        .detach();
    }

    /// Takes over from the older build: shows the same, says so, and hears what changed there
    /// until that one ends.
    pub fn arrive(&self, arrival: Arrival, window: &mut Window, cx: &mut Context<Self>) {
        let Arrival { mut link, spot } = arrival;
        cx.spawn_in(window, async move |this, cx| {
            let work = cx.background_executor().clone();
            let from = Instant::now();
            loop {
                let there = |s: &Swarm| (s.loaded, s.trouble());
                let Ok((mine, all)) = this.read_with(cx, |a, cx| {
                    let on = a.all.find(spot.on.as_deref().unwrap_or(""), cx).unwrap_or(a.all.here());
                    (there(on.read(cx)), a.all.iter().all(|on| there(on.read(cx)) != (false, None)))
                }) else {
                    return;
                };
                match mine {
                    (false, None) => {}
                    (false, Some(problem)) if !spot.open.is_empty() => {
                        let _ = link.say(problem); // the old one ends this one then
                        return;
                    }
                    // The others too, but a slow one does not hold it up for long.
                    _ if all || from.elapsed() > Duration::from_secs(5) => break,
                    _ => {}
                }
                work.timer(Duration::from_millis(20)).await;
            }
            let (mut old, mut next) = (None, spot);
            loop {
                if this.update_in(cx, |a, window, cx| a.settle(&next, old.as_ref(), window, cx)).is_err() {
                    return;
                }
                // Only now: what was opened goes to its end first.
                if old.as_ref().is_none_or(|o| (&o.on, &o.open, &o.place) != (&next.on, &next.open, &next.place)) {
                    let _ = this.update(cx, |a, cx| {
                        match serde_json::from_value(next.place.clone()) {
                            Ok(place) => a.reading.go(place),
                            Err(_) if old.is_some() => a.reading.follow(),
                            Err(_) => {}
                        }
                        cx.notify();
                    });
                }
                // A window that is behind another one may not be drawn. Then it goes to the place
                // when it is, after the old one has ended.
                let from = Instant::now();
                let waits = |a: &App, cx: &gpui::App| a.swarm.read(cx).is_opening() || a.page == Page::Thread && a.reading.is_going() && from.elapsed() < Duration::from_secs(1);
                while from.elapsed() < Duration::from_secs(2) && this.read_with(cx, waits).unwrap_or(false) {
                    work.timer(Duration::from_millis(20)).await;
                }
                work.timer(Duration::from_millis(100)).await; // it is on the screen
                old = Some(next);
                let heard = work
                    .spawn(async move {
                        let heard = link.say("").and_then(|_| link.hear::<Spot>());
                        (link, heard)
                    })
                    .await;
                link = heard.0;
                match heard.1 {
                    Ok(Some(spot)) => next = spot,
                    _ => break,
                }
            }
            let _ = this.update_in(cx, |_, window, _| window.activate_window());
        })
        .detach();
    }

    /// Goes where the person is in the older build. After the first time only what changed
    /// there counts, because the person may do something here already.
    fn settle(&mut self, to: &Spot, old: Option<&Spot>, window: &mut Window, cx: &mut Context<Self>) {
        if to.inside && !self.inside {
            self.settled(cx);
        }
        let on = self.all.find(to.on.as_deref().unwrap_or(""), cx).unwrap_or(self.all.here()).clone();
        let moved = old.is_none_or(|o| (&o.on, &o.open) != (&to.on, &to.open));
        if moved && (on != self.swarm || on.read(cx).open != to.open) {
            self.go_to(&on, &to.open, cx);
        }
        if old.is_none_or(|o| o.page != to.page) {
            self.show(serde_json::from_value(to.page.clone()).unwrap_or(Page::Thread), window, cx);
        }
        let before = old.map_or("", |o| &o.draft);
        if before != to.draft {
            self.input.update(cx, |i, cx| {
                let here = i.text();
                let more = here.strip_prefix(before).unwrap_or(&here);
                i.set_text(format!("{}{more}", to.draft), cx);
                if more.is_empty() {
                    i.set_cursor(to.cursor, cx);
                }
            });
        }
        cx.notify();
    }

    /// Lets Swarm on a computer go over to a newer release. The app of this PC comes with the one here.
    pub fn take_release(&mut self, on: &Entity<Swarm>, version: &str, cx: &mut Context<Self>) {
        if on == self.all.here() {
            self.updating = Some((version.into(), Instant::now()));
        }
        on.update(cx, |s, cx| s.update(version, cx));
        cx.notify();
    }

    /// The line about a release: one that can be had, or what became of a click on this PC.
    fn release_notice(&self, cx: &Context<Self>) -> Option<(String, Option<(Entity<Swarm>, String, &'static str)>)> {
        if self.trial {
            return None;
        }
        let here = self.all.here();
        if let Some((version, since)) = self.updating.as_ref().filter(|(_, since)| since.elapsed() < CLICKED) {
            let s = here.read(cx);
            let r = s.status.release.as_ref();
            let again = |why: &str| Some((format!("Swarm {version} did not work here, so the one from before runs. The reason: {}", first(why)), Some((here.clone(), version.clone(), "Try again"))));
            // The answer to the click takes a moment.
            let settled = since.elapsed() > Duration::from_secs(3);
            return match r {
                _ if !s.refused.is_empty() && settled => again(&s.refused),
                Some(r) if settled && r.state == "failed" => again(r.failed.as_ref().map_or(&r.why, |f| &f.why)),
                Some(r) if settled && r.state == "ready" && !r.why.is_empty() => again(&r.why),
                Some(r) if r.runs == *version && r.state != "restarts" => None,
                _ => Some((format!("Going over to Swarm {version}. Agents go on afterwards."), None)),
            };
        }
        self.all.iter().find_map(|on| {
            let r = on.read(cx).status.release.as_ref().filter(|r| r.state == "ready")?;
            let place = if on == here { String::new() } else { format!(" for {}", self.all.name(on, cx)) };
            Some((format!("Swarm {} is there{place}", r.newer), Some((on.clone(), r.newer.clone(), "Update"))))
        })
    }

    /// The part of the settings about releases of one computer.
    pub fn release_part(&self, on: &Entity<Swarm>, cx: &Context<Self>) -> Option<Div> {
        let r = on.read(cx).status.release.as_ref()?;
        let why = r.why.trim_end_matches('.');
        let mut text = format!("Swarm {} runs.", r.runs);
        text += &match r.state.as_str() {
            "newest" if why.is_empty() => " There is no newer one.".to_string(),
            "newest" => format!(" Whether there is a newer one is not known: {why}."),
            "loads" => format!(" {} is being loaded and tried.", r.newer),
            "ready" if why.is_empty() => format!(" {} is ready.", r.newer),
            "ready" => format!(" {} is ready, but the last try did not work: {why}.", r.newer),
            "restarts" => format!(" {} takes over now.", r.newer),
            "stuck" => format!(" {} is there, but cannot be taken: {why}.", r.newer),
            _ => String::new(),
        };
        if let Some(f) = &r.failed {
            text += &format!(" {} did not work here: {}", f.commit, first(&f.why));
        }
        let label = match r.state.as_str() {
            "ready" => Some("Update"),
            "failed" => Some("Try again"),
            _ => None,
        };
        let (on, version) = (on.clone(), r.newer.clone());
        let button = label.map(|l| chip(&self.theme, "release", l).on_click(cx.listener(move |a, _, _, cx| a.take_release(&on, &version, cx))));
        Some(row().items_start().gap(px(10.)).children(button).child(small(&self.theme, text).flex_1().min_w_0().pt(px(5.))))
    }

    /// Says that there is a newer release, or a newer build. It is at the left, or below everything while the
    /// left side is not there.
    pub fn notice(&self, left: bool, cx: &Context<Self>) -> Option<AnyElement> {
        let t = self.theme;
        if left != (self.inside && self.is_open(Side::Threads)) {
            return None;
        }
        if matches!(self.update, Update::None)
            && let Some((text, to)) = self.release_notice(cx)
        {
            let to = to.map(|(on, version, label)| link(&t, "release-over", label).text_color(t.accent).on_click(cx.listener(move |a, _, _, cx| a.take_release(&on, &version, cx))));
            // A reason is long, and there is little room at the left.
            let line = if left && text.len() > 60 && to.is_some() { col().items_start().child(small(&t, text)).children(to.map(|l| l.ml(px(-8.)))) } else { row().gap(px(6.)).child(small(&t, text).flex_1().min_w_0()).children(to) };
            let line = line.flex_none().min_h(px(38.)).pl(px(18.)).pr(px(10.)).py(px(5.)).border_t_1().border_color(t.line);
            return Some(line.when(!left, |d| d.bg(t.panel)).into_any_element());
        }
        let (text, to) = match &self.update {
            Update::None => return None,
            Update::Here(to) => ("There is a new build".to_string(), Some((to.clone(), "Open"))),
            Update::Opening => ("Opening the new build".into(), None),
            Update::Failed(to, why) => (format!("The new build did not open. You are still in the one from before. {why}"), Some((to.clone(), "Try again"))),
        };
        // A reason is long, and there is little room at the left.
        let below = left && matches!(self.update, Update::Failed(..));
        let line = if below { col().items_start().child(small(&t, text)) } else { row().gap(px(6.)).child(small(&t, text).flex_1().min_w_0()) };
        let line = line.children(to.map(|(to, label)| {
            link(&t, "go-over", label).text_color(t.accent).when(below, |d| d.ml(px(-8.))).on_click(cx.listener(move |a, _, window, cx| a.go_over(to.clone(), window, cx)))
        }));
        let line = line.flex_none().min_h(px(38.)).pl(px(18.)).pr(px(10.)).py(px(5.)).border_t_1().border_color(t.line);
        Some(line.when(!left, |d| d.bg(t.panel)).into_any_element())
    }
}
