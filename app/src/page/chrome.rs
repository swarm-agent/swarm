//! The Chrome that draws a page: starting it without a window, the wall around it, and what it says. The app and Chrome talk
//! through two pipes, so there is no port that another program could use. Nothing here knows about windows.

use std::collections::hash_map::DefaultHasher;
use std::fs::{self, DirBuilder, File};
use std::hash::{Hash, Hasher};
use std::io::{Read, Write, pipe};
use std::os::fd::AsRawFd;
use std::os::unix::fs::DirBuilderExt;
use std::os::unix::process::CommandExt;
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::mpsc::{Receiver, Sender, channel};
use std::sync::{Arc, Mutex, PoisonError};
use std::thread;
use std::time::{Duration, Instant};

use futures::channel::mpsc::UnboundedSender;
use image::{ImageFormat, RgbaImage};
use serde::Deserialize;
use serde_json::{Value, json};

use super::Site;

/// Those that can do it. The first one that is here counts.
const PROGRAMS: [&str; 7] = ["google-chrome-stable", "google-chrome", "chromium", "brave-browser", "microsoft-edge-stable", "microsoft-edge", "chromium-browser"];

/// The only computers that a page can reach: those that give libraries and letters to everybody. It cannot send anything to anybody there.
const LIBRARIES: [&str; 10] = [
    "cdn.jsdelivr.net",
    "cdnjs.cloudflare.com",
    "unpkg.com",
    "esm.sh",
    "cdn.tailwindcss.com",
    "code.jquery.com",
    "cdn.plot.ly",
    "d3js.org",
    "fonts.googleapis.com",
    "fonts.gstatic.com",
];

const FLAGS: [&str; 24] = [
    "--headless=new",
    "--remote-debugging-pipe",
    // The wall. With --host-resolver-rules nothing else has an address, also if it is written as a number.
    // A proxy would look for addresses itself, and WebRTC does not ask for any.
    "--no-proxy-server",
    "--disable-quic",
    "--force-webrtc-ip-handling-policy=disable_non_proxied_udp",
    "--webrtc-ip-handling-policy=disable_non_proxied_udp",
    "--block-new-web-contents",
    // Chrome itself: it asks nobody, looks for nothing and keeps nothing.
    "--no-first-run",
    "--no-default-browser-check",
    "--no-pings",
    "--disable-background-networking",
    "--disable-breakpad",
    "--disable-client-side-phishing-detection",
    "--disable-component-extensions-with-background-pages",
    "--disable-component-update",
    "--disable-crash-reporter",
    "--disable-default-apps",
    "--disable-domain-reliability",
    "--disable-extensions",
    "--disable-features=MediaRouter,DialMediaRouteProvider,Translate,OptimizationHints",
    "--disable-sync",
    "--password-store=basic",
    "--metrics-recording-only",
    // Without a window it has no graphics card for WebGL, and draws it like this only if it is told to.
    "--enable-unsafe-swiftshader",
];

/// What a page may never ask for. Some of these questions would also stop it, because nobody sees them.
const RIGHTS: &str = "camera=(), microphone=(), display-capture=(), geolocation=(), usb=(), serial=(), hid=(), bluetooth=(), midi=(), local-fonts=(), \
    local-network-access=(), local-network=(), loopback-network=(), publickey-credentials-get=(), publickey-credentials-create=(), payment=(), idle-detection=(), window-management=()";

/// Runs beside the page, where its own scripts cannot see or change it.
const BESIDE: &str = include_str!("beside.js");
pub const WORLD: &str = "swarm";
/// So many files are read at the same time.
const READERS: usize = 4;
/// Chrome has so long to end by itself.
const ENDS: Duration = Duration::from_secs(2);
/// So much of a video is given at once: soon there, also from another computer.
const PIECE: u64 = 1 << 20;
const PROFILE: &str = "swarm-page-";

/// What Chrome says.
pub enum Told {
    /// What the page looks like now. Its colors are in the order that GPUI has. Chrome waits until it hears of the number.
    Looks(RgbaImage, i64),
    /// One of the things that `BESIDE` tells, and in which place it runs.
    Beside(Value, i64),
    Answer(u64, Value),
    /// The page wants to go to this address.
    Leaves(String),
    /// The page shows a message, and waits.
    Asks { kind: String, text: String, usual: String },
    /// Chrome is gone, or was never there. Nothing comes after that.
    Ended(String),
}

/// One Chrome with one page. It ends when this is dropped, and with the app.
pub struct Chrome {
    out: Sender<String>,
    next: AtomicU64,
    shared: Arc<Shared>,
}

struct Shared {
    site: Mutex<Site>,
    /// The page that was attached to; nothing is sent to it before that.
    session: Mutex<Option<String>>,
    early: Mutex<Vec<(u64, String, Value)>>,
    dropped: AtomicBool,
}

fn lock<T>(of: &Mutex<T>) -> std::sync::MutexGuard<'_, T> {
    of.lock().unwrap_or_else(PoisonError::into_inner)
}

impl Site {
    /// Each site is an own one for Chrome too, so what one keeps no other can read. Such a name exists nowhere else.
    fn origin(&self) -> String {
        let mut h = DefaultHasher::new();
        self.id.hash(&mut h);
        format!("https://p{:x}.invalid", h.finish())
    }

    fn address(&self) -> String {
        let letter = |b: u8| if b.is_ascii_alphanumeric() || b"/-._~".contains(&b) { (b as char).to_string() } else { format!("%{b:02X}") };
        format!("{}/{}", self.origin(), self.start.bytes().map(letter).collect::<String>())
    }

    fn is_like(&self, other: &Site) -> bool {
        self.id == other.id && self.start == other.start
    }
}

impl Chrome {
    /// Begins at once and answers later. `size` is in pixels of the page, and each is `scale` dots wide.
    pub fn start(site: Site, size: (u32, u32), scale: f32, tell: UnboundedSender<Told>) -> Chrome {
        let (out, lines) = channel();
        let shared = Arc::new(Shared { site: Mutex::new(site), session: Mutex::default(), early: Mutex::default(), dropped: AtomicBool::new(false) });
        let chrome = Chrome { out: out.clone(), next: AtomicU64::new(1000), shared: shared.clone() };
        // Chrome ends with the thread that started it, so this one stays as long as it runs.
        let run = move || {
            let why = match run(&shared, size, scale, out, lines, &tell) {
                Ok(()) => "Chrome ended, so the page is gone.".into(),
                Err(why) => why,
            };
            let _ = tell.unbounded_send(Told::Ended(why));
        };
        if let Err(e) = thread::Builder::new().name("page".into()).spawn(run) {
            eprintln!("No page can be shown: {e}");
        }
        chrome
    }

    /// Sends something to the page. The answer comes with this number.
    pub fn ask(&self, what: &str, with: Value) -> u64 {
        let id = self.next.fetch_add(1, Ordering::Relaxed);
        let session = lock(&self.shared.session);
        match &*session {
            Some(s) => _ = self.out.send(json!({"id": id, "method": what, "params": with, "sessionId": s}).to_string()),
            None => lock(&self.shared.early).push((id, what.into(), with)),
        }
        id
    }

    /// Puts this in the place of what is shown. The same page stays where it was scrolled to.
    pub fn show(&self, site: Site) {
        let mut now = lock(&self.shared.site);
        let same = now.is_like(&site);
        let to = site.address();
        *now = site;
        drop(now);
        match same {
            true => self.ask("Page.reload", json!({"ignoreCache": true})),
            false => self.ask("Page.navigate", json!({"url": to})),
        };
    }

    pub fn resize(&self, size: (u32, u32)) {
        self.ask("Emulation.setDeviceMetricsOverride", metrics(size));
    }
}

impl Drop for Chrome {
    fn drop(&mut self) {
        self.shared.dropped.store(true, Ordering::Relaxed);
        // The one who writes closes the pipe, and that ends Chrome.
        let _ = self.out.send(String::new());
    }
}

/// The scale is that of Chrome itself: only then what it gives is as sharp as the screen.
fn metrics((width, height): (u32, u32)) -> Value {
    json!({"width": width, "height": height, "deviceScaleFactor": 0, "mobile": false})
}

pub fn program() -> Option<PathBuf> {
    let path = std::env::var_os("PATH").unwrap_or_default();
    // A snap neither gets the pipes nor may use the folder.
    let dirs: Vec<_> = std::env::split_paths(&path).chain(["/usr/bin".into(), "/usr/local/bin".into()]).filter(|d| d.is_absolute() && !d.starts_with("/snap")).collect();
    PROGRAMS.iter().find_map(|name| dirs.iter().map(|d| d.join(name)).find(|f| f.is_file()))
}

/// A new folder that only this user can open, in place of the person's profile and home folder. Goes when this is dropped.
struct Profile(PathBuf);

impl Profile {
    fn new() -> std::io::Result<Profile> {
        static NEXT: AtomicU64 = AtomicU64::new(0);
        let all = std::env::temp_dir();
        // Those of an app that was killed.
        for old in fs::read_dir(&all).into_iter().flatten().flatten() {
            let of = old.file_name().to_str().and_then(|n| n.strip_prefix(PROFILE)?.split('-').next()?.parse::<i32>().ok());
            if of.is_some_and(|pid| pid > 0 && unsafe { libc::kill(pid, 0) } != 0 && std::io::Error::last_os_error().raw_os_error() == Some(libc::ESRCH)) {
                let _ = fs::remove_dir_all(old.path());
            }
        }
        let dir = all.join(format!("{PROFILE}{}-{}", std::process::id(), NEXT.fetch_add(1, Ordering::Relaxed)));
        DirBuilder::new().mode(0o700).create(&dir)?;
        Ok(Profile(dir))
    }
}

impl Drop for Profile {
    fn drop(&mut self) {
        // What is left of Chrome can still write there for a moment.
        for _ in 0..20 {
            if fs::remove_dir_all(&self.0).is_ok() || !self.0.exists() {
                return;
            }
            thread::sleep(Duration::from_millis(50));
        }
    }
}

fn launch(program: &Path, dir: &Path, scale: f32, sound: bool, from: &impl AsRawFd, to: &impl AsRawFd) -> std::io::Result<Child> {
    let rules = LIBRARIES.iter().fold("MAP * ~NOTFOUND".to_string(), |all, one| format!("{all}, EXCLUDE {one}"));
    let mut c = Command::new(program);
    c.args(FLAGS).arg(format!("--host-resolver-rules={rules}")).arg(format!("--force-device-scale-factor={scale}")).arg(format!("--user-data-dir={}", dir.display())).arg("about:blank");
    // It gets no screen, no keyring, no clipboard and no home of the person, and none of the app's keys.
    c.env_clear().env("HOME", dir).env("DBUS_SESSION_BUS_ADDRESS", "disabled:").env("DBUS_SYSTEM_BUS_ADDRESS", "disabled:").current_dir(dir);
    for name in ["PATH", "LANG", "LANGUAGE", "LC_ALL", "TZ"] {
        if let Some(v) = std::env::var_os(name) {
            c.env(name, v);
        }
    }
    if sound {
        // Where the loudspeaker is.
        for name in ["XDG_RUNTIME_DIR", "PULSE_SERVER"] {
            if let Some(v) = std::env::var_os(name) {
                c.env(name, v);
            }
        }
    }
    c.stdin(Stdio::null()).stdout(Stdio::null()).stderr(File::create(dir.join("said"))?).process_group(0);
    let (from, to) = (from.as_raw_fd(), to.as_raw_fd());
    unsafe {
        c.pre_exec(move || {
            #[cfg(target_os = "linux")]
            libc::prctl(libc::PR_SET_PDEATHSIG, libc::SIGTERM);
            // Chrome reads from 3 and writes to 4. One of ours can have such a number already.
            let (a, b) = (libc::fcntl(from, libc::F_DUPFD_CLOEXEC, 10), libc::fcntl(to, libc::F_DUPFD_CLOEXEC, 10));
            if a < 0 || b < 0 || libc::dup2(a, 3) < 0 || libc::dup2(b, 4) < 0 {
                return Err(std::io::Error::last_os_error());
            }
            Ok(())
        });
    }
    c.spawn()
}

/// Ends all that Chrome started, if it does not do that itself.
struct Running(Child);

impl Drop for Running {
    fn drop(&mut self) {
        let from = Instant::now();
        while from.elapsed() < ENDS && matches!(self.0.try_wait(), Ok(None)) {
            thread::sleep(Duration::from_millis(10));
        }
        unsafe { libc::kill(-(self.0.id() as i32), libc::SIGKILL) };
        let _ = self.0.wait();
    }
}

fn run(shared: &Arc<Shared>, size: (u32, u32), scale: f32, out: Sender<String>, lines: Receiver<String>, tell: &UnboundedSender<Told>) -> Result<(), String> {
    let program = program().ok_or("Pages and videos are shown with Chrome or Chromium, and neither is installed on this PC. A Chromium that is a snap cannot be used.")?;
    let wrong = |e: std::io::Error| format!("Chrome could not be started: {e}");
    let profile = Profile::new().map_err(wrong)?;
    let ((from, its_out), (its_in, mut to)) = (pipe().map_err(wrong)?, pipe().map_err(wrong)?);
    let video = lock(&shared.site).video.is_some();
    let running = Running(launch(&program, &profile.0, scale, video, &its_in, &its_out).map_err(wrong)?);
    drop((its_in, its_out));

    let group = running.0.id() as i32;
    let gone = Arc::new(AtomicBool::new(false));
    let (ended, of) = (gone.clone(), shared.clone());
    thread::spawn(move || {
        while let Ok(line) = lines.recv() {
            if line.is_empty() || to.write_all(line.as_bytes()).and_then(|()| to.write_all(b"\0")).is_err() {
                break;
            }
        }
        drop(to);
        // One that hangs does not notice.
        thread::sleep(ENDS);
        if of.dropped.load(Ordering::Relaxed) && !ended.load(Ordering::Relaxed) {
            unsafe { libc::kill(-group, libc::SIGKILL) };
        }
    });
    let mut talk = Talk { from, held: vec![], out: out.clone() };
    let result = begin(&mut talk, shared, size, video).and_then(|session| follow(&mut talk, shared, &session, if video { ImageFormat::Jpeg } else { ImageFormat::Png }, tell));
    gone.store(true, Ordering::Relaxed);
    let _ = out.send(String::new());
    drop(running);
    // Only one who never began says why, and in its own words.
    result.map_err(|why| match fs::read_to_string(profile.0.join("said")).ok().and_then(|t| Some(t.lines().rfind(|l| l.contains("FATAL") || l.contains("rror"))?.chars().take(200).collect::<String>())) {
        Some(said) if !lock(&shared.session).is_some() => format!("{why} It said: {said}"),
        _ => why,
    })
}

struct Talk<R> {
    from: R,
    held: Vec<u8>,
    out: Sender<String>,
}

impl<R: Read> Talk<R> {
    /// The next message, or nothing if Chrome is gone.
    fn next(&mut self) -> Option<Vec<u8>> {
        let mut looked = 0;
        loop {
            if let Some(end) = self.held[looked..].iter().position(|b| *b == 0) {
                let rest = self.held.split_off(looked + end + 1);
                let mut one = std::mem::replace(&mut self.held, rest);
                one.pop();
                return Some(one);
            }
            looked = self.held.len();
            self.held.resize(looked + (1 << 18), 0);
            let n = loop {
                match self.from.read(&mut self.held[looked..]) {
                    Err(e) if e.kind() == std::io::ErrorKind::Interrupted => {}
                    got => break got.unwrap_or(0),
                }
            };
            self.held.truncate(looked + n);
            if n == 0 {
                return None;
            }
        }
    }

    /// Asks and waits, only before the page is there.
    fn ask(&mut self, id: u64, what: &str, with: Value, session: Option<&str>) -> Result<Value, String> {
        let mut line = json!({"id": id, "method": what, "params": with});
        if let Some(s) = session {
            line["sessionId"] = s.into();
        }
        let _ = self.out.send(line.to_string());
        loop {
            let said = self.next().ok_or("Chrome ended before it showed anything.")?;
            let mut said: Value = serde_json::from_slice(&said).map_err(|e| format!("Chrome gave no proper answer: {e}"))?;
            if said["id"] == id {
                return match said["error"]["message"].as_str() {
                    Some(why) => Err(format!("This Chrome cannot show pages here ({what}: {why}).")),
                    None => Ok(said["result"].take()),
                };
            }
        }
    }
}

/// Everything that has to be there before the first page. If any of it does not work, no page is shown.
fn begin(talk: &mut Talk<impl Read>, shared: &Shared, size: (u32, u32), video: bool) -> Result<String, String> {
    let mut id = 0;
    let mut nth = || {
        id += 1;
        id
    };
    let target = loop {
        let n = nth();
        let all = talk.ask(n, "Target.getTargets", json!({}), None)?;
        if let Some(page) = all["targetInfos"].as_array().into_iter().flatten().find(|t| t["type"] == "page") {
            break page["targetId"].clone();
        } else if n > 500 {
            return Err("Chrome started, but without a page.".into());
        }
        thread::sleep(Duration::from_millis(10));
    };
    let session = talk.ask(nth(), "Target.attachToTarget", json!({"targetId": target, "flatten": true}), None)?["sessionId"].as_str().unwrap_or_default().to_string();
    talk.ask(nth(), "Browser.setDownloadBehavior", json!({"behavior": "deny"}), None)?;
    // Chrome's own clipboard, which is not that of the person: it is empty, and only this Chrome has it.
    talk.ask(nth(), "Browser.grantPermissions", json!({"permissions": ["clipboardReadWrite", "clipboardSanitizedWrite"]}), None)?;
    for (what, with) in [
        ("Fetch.enable", json!({"patterns": [{"urlPattern": "*"}]})),
        ("Page.enable", json!({})),
        ("Inspector.enable", json!({})),
        ("Runtime.enable", json!({})),
        ("Page.setInterceptFileChooserDialog", json!({"enabled": true})),
        ("Page.addScriptToEvaluateOnNewDocument", json!({"source": "delete window.RTCPeerConnection; delete window.webkitRTCPeerConnection"})),
        ("Runtime.addBinding", json!({"name": "swarmTold", "executionContextName": WORLD})),
        ("Page.addScriptToEvaluateOnNewDocument", json!({"source": BESIDE, "worldName": WORLD})),
        ("Emulation.setDeviceMetricsOverride", metrics(size)),
        ("Page.startScreencast", if video { json!({"format": "jpeg", "quality": 90}) } else { json!({"format": "png"}) }),
    ] {
        talk.ask(nth(), what, with, Some(&session))?;
    }
    let line = |id: u64, what: &str, with: Value| json!({"id": id, "method": what, "params": with, "sessionId": session}).to_string();
    let _ = talk.out.send(line(nth(), "Page.navigate", json!({"url": lock(&shared.site).address()})));
    let mut now = lock(&shared.session);
    for (id, what, with) in lock(&shared.early).drain(..) {
        let _ = talk.out.send(line(id, &what, with));
    }
    *now = Some(session.clone());
    drop(now);
    Ok(session)
}

#[derive(Deserialize)]
struct Cast<'a> {
    #[serde(borrow)]
    params: Shot<'a>,
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct Shot<'a> {
    data: &'a str,
    session_id: i64,
}

fn follow(talk: &mut Talk<impl Read>, shared: &Arc<Shared>, session: &str, looks: ImageFormat, tell: &UnboundedSender<Told>) -> Result<(), String> {
    let (wanted, all) = channel::<(Value, String, Option<String>)>();
    let all = Arc::new(Mutex::new(all));
    for _ in 0..READERS {
        let (all, shared, out, session) = (all.clone(), shared.clone(), talk.out.clone(), session.to_string());
        thread::spawn(move || {
            loop {
                let next = lock(&all).recv();
                let Ok((request, path, part)) = next else { return };
                let _ = out.send(give(&shared, request, &path, part, &session));
            }
        });
    }
    let mut main = Value::Null;
    while let Some(said) = talk.next() {
        if said.starts_with(br#"{"method":"Page.screencastFrame","#) {
            let Ok(cast) = serde_json::from_slice::<Cast>(&said) else { continue };
            let Ok(shot) = image::load_from_memory_with_format(&bytes(cast.params.data), looks) else { continue };
            let mut shot = shot.into_rgba8();
            for dot in shot.chunks_exact_mut(4) {
                dot.swap(0, 2);
            }
            let _ = tell.unbounded_send(Told::Looks(shot, cast.params.session_id));
            continue;
        }
        let Ok(mut said) = serde_json::from_slice::<Value>(&said) else { continue };
        let with = said["params"].take();
        let text = |key: &str| with[key].as_str().unwrap_or_default().to_string();
        let news = match said["method"].as_str() {
            None => Told::Answer(said["id"].as_u64().unwrap_or(0), said["result"].take()),
            Some("Fetch.requestPaused") => {
                let (id, address) = (&with["requestId"], with["request"]["url"].as_str().unwrap_or_default());
                let own = lock(&shared.site).origin();
                let to = |what: &str, more: Value| {
                    let mut line = json!({"id": 0, "method": what, "params": more, "sessionId": session});
                    line["params"]["requestId"] = id.clone();
                    let _ = talk.out.send(line.to_string());
                };
                if let Some(path) = address.strip_prefix(&own).and_then(|p| p.strip_prefix('/')) {
                    let part = with["request"]["headers"].as_object().into_iter().flatten().find(|(name, _)| name.eq_ignore_ascii_case("range")).and_then(|(_, v)| v.as_str());
                    let _ = wanted.send((id.clone(), path.split(['?', '#']).next().unwrap_or_default().into(), part.map(str::to_string)));
                } else if with["resourceType"] == "Document" {
                    // Nothing of the answer stays, so the page stays.
                    to("Fetch.fulfillRequest", json!({"responseCode": 204}));
                    if with["frameId"] == main {
                        let _ = tell.unbounded_send(Told::Leaves(address.into()));
                    }
                } else if LIBRARIES.iter().any(|l| address.strip_prefix("https://").and_then(|a| a.strip_prefix(l)).is_some_and(|rest| rest.starts_with('/'))) {
                    to("Fetch.continueRequest", json!({}));
                } else {
                    to("Fetch.failRequest", json!({"errorReason": "BlockedByClient"}));
                }
                continue;
            }
            Some("Page.frameNavigated") => {
                if with["frame"]["parentId"].is_null() {
                    main = with["frame"]["id"].clone();
                }
                continue;
            }
            Some("Page.windowOpen") => Told::Leaves(text("url")),
            // Such an address asks for nothing, so it is only seen here.
            Some("Page.frameRequestedNavigation") if text("url").starts_with("mailto:") => Told::Leaves(text("url")),
            Some("Runtime.bindingCalled") => match serde_json::from_str(&text("payload")) {
                Ok(what) => Told::Beside(what, with["executionContextId"].as_i64().unwrap_or(0)),
                Err(_) => continue,
            },
            Some("Page.javascriptDialogOpening") => Told::Asks { kind: text("type"), text: text("message"), usual: text("defaultPrompt") },
            Some("Inspector.targetCrashed") => return Err("The page crashed.".into()),
            Some("Target.detachedFromTarget") => return Ok(()),
            Some(_) => continue,
        };
        let _ = tell.unbounded_send(news);
    }
    Ok(())
}

/// Gives a file of the site to Chrome.
fn give(shared: &Shared, request: Value, path: &str, part: Option<String>, session: &str) -> String {
    let site = lock(&shared.site).clone();
    let mut place = None;
    let (code, kind, body) = match (site.video.filter(|v| v.path == path), decoded(path)) {
        (Some(v), _) => {
            let (from, end) = piece(part.as_deref(), v.size);
            match (v.piece)(from, end - from) {
                Ok(body) => {
                    place = Some(format!("bytes {from}-{}/{}", end - 1, v.size));
                    // Chrome finds out itself which kind it is.
                    (206, "video/mp4", body)
                }
                Err(why) => (502, "text/plain; charset=utf-8", why.into_bytes()),
            }
        }
        (None, Some(p)) => match (site.files)(&p) {
            Ok(Some(body)) => (200, kind(&p), body),
            Ok(None) => (404, "text/plain; charset=utf-8", b"This file is not there.".to_vec()),
            Err(why) => (502, "text/plain; charset=utf-8", why.into_bytes()),
        },
        _ => (404, "text/plain; charset=utf-8", b"This file is not there.".to_vec()),
    };
    let header = |name: &str, value: &str| json!({"name": name, "value": value});
    let mut headers = vec![header("Content-Type", kind), header("Cache-Control", "no-store"), header("Permissions-Policy", RIGHTS)];
    headers.extend(place.map(|p| header("Content-Range", &p)));
    json!({"id": 0, "method": "Fetch.fulfillRequest", "sessionId": session, "params": {"requestId": request, "responseCode": code, "responseHeaders": headers, "body": base64(&body)}}).to_string()
}

/// From where to where a video is given, for what Chrome asks: "bytes=0-" or "bytes=0-99". It asks again for what comes after that.
fn piece(asked: Option<&str>, size: u64) -> (u64, u64) {
    let (from, to) = asked.and_then(|a| a.strip_prefix("bytes=")?.split_once('-')).unwrap_or_default();
    let from = from.parse().unwrap_or(0).min(size);
    let last = to.parse().unwrap_or(u64::MAX - 1);
    (from, (last + 1).min(size).min(from + PIECE))
}

/// The path of a file below the folder of the site, and never one above.
fn decoded(path: &str) -> Option<String> {
    let (mut out, mut rest) = (vec![], path.bytes());
    while let Some(b) = rest.next() {
        out.push(match b {
            b'%' => u8::from_str_radix(std::str::from_utf8(&[rest.next()?, rest.next()?]).ok()?, 16).ok()?,
            b => b,
        });
    }
    let path = String::from_utf8(out).ok()?;
    let path = if path.is_empty() || path.ends_with('/') { path + "index.html" } else { path };
    (!path.contains('\0') && path.split('/').all(|part| !["", ".", ".."].contains(&part))).then_some(path)
}

fn kind(path: &str) -> &'static str {
    match path.rsplit(['.', '/']).next().unwrap_or_default().to_lowercase().as_str() {
        "html" | "htm" => "text/html; charset=utf-8",
        "xhtml" => "application/xhtml+xml",
        "css" => "text/css; charset=utf-8",
        "js" | "mjs" => "text/javascript; charset=utf-8",
        "json" | "map" => "application/json",
        "svg" => "image/svg+xml",
        "png" => "image/png",
        "jpg" | "jpeg" => "image/jpeg",
        "gif" => "image/gif",
        "webp" => "image/webp",
        "avif" => "image/avif",
        "ico" => "image/x-icon",
        "bmp" => "image/bmp",
        "woff" => "font/woff",
        "woff2" => "font/woff2",
        "ttf" => "font/ttf",
        "otf" => "font/otf",
        "wasm" => "application/wasm",
        "mp3" => "audio/mpeg",
        "ogg" => "audio/ogg",
        "wav" => "audio/wav",
        "mp4" => "video/mp4",
        "webm" => "video/webm",
        "xml" => "text/xml",
        "pdf" => "application/pdf",
        _ => "text/plain; charset=utf-8",
    }
}

fn base64(bytes: &[u8]) -> String {
    const LETTERS: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    let mut text = String::with_capacity(bytes.len().div_ceil(3) * 4);
    for three in bytes.chunks(3) {
        let held = (0..3).fold(0, |held, i| held << 8 | three.get(i).map_or(0, |b| *b as usize));
        for i in 0..4 {
            text.push(if i <= three.len() { LETTERS[held >> (18 - 6 * i) & 63] as char } else { '=' });
        }
    }
    text
}

pub fn bytes(text: &str) -> Vec<u8> {
    let mut all = Vec::with_capacity(text.len() / 4 * 3);
    let (mut held, mut bits) = (0u32, 0);
    for c in text.bytes() {
        let v = match c {
            b'A'..=b'Z' => c - b'A',
            b'a'..=b'z' => c - b'a' + 26,
            b'0'..=b'9' => c - b'0' + 52,
            b'+' => 62,
            b'/' => 63,
            _ => break,
        };
        held = held << 6 | v as u32;
        bits += 6;
        if bits >= 8 {
            bits -= 8;
            all.push((held >> bits) as u8);
        }
    }
    all
}
