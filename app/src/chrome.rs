//! The person's Chrome: that a thread asks for it or uses it, ending that, and adding the plugin. The app allows
//! nothing: only the plugin does. See "Your Chrome" in the README of the app.

use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use std::time::Duration;

use futures::channel::oneshot;
use gpui::prelude::*;
use gpui::{AnyElement, ClipboardItem, Context, Div, Entity, FontWeight, SharedString, Stateful, Window, div, px};
use serde::Deserialize;
use serde_json::{Value, json};

use crate::app::App;
use crate::home::{Page, Tip};
use crate::icons::icon;
use crate::kit::*;
use crate::opening;
use crate::permit::sentence;
use crate::state::{Swarm, now};
use crate::swarm::{Api, Session, program, wait};
use crate::world::{World, since};

/// Installing only writes some files.
const MOST: Duration = Duration::from_secs(20);
/// Where the plugin is added. Chrome opens this page only for who types or pastes it, not for another program.
const PLACE: &str = "chrome://extensions";

/// What a thread has to do with the person's Chrome.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Browser {
    /// asked, on or waits
    pub state: String,
    pub why: String,
    pub since: i64,
    /// What it does there, with the site at most.
    pub doing: String,
}

impl Browser {
    /// Something waits for the person, in Chrome.
    fn waits(&self) -> bool {
        matches!(self.state.as_str(), "asked" | "waits")
    }
}

/// One that is connected to a Swarm.
#[derive(Clone, Default, Deserialize)]
#[serde(default)]
pub struct Connected {
    pub name: String,
    pub since: i64,
    /// Whether steps there ask: auto or bypass, and nothing from a plugin or a Swarm that is too old. The app only shows
    /// it: what the app can change, a command of an agent could change too.
    pub mode: String,
}

/// The Chromes of one Swarm.
#[derive(Default)]
pub struct Chromes {
    /// The settings are open.
    pub shown: bool,
    /// None until that is known, and from a Swarm that is too old.
    connected: Option<Vec<Connected>>,
    /// The thread in which it is being ended.
    ending: Option<String>,
    /// Why that did not work, in which thread, and since when that had it: the next time is another one.
    failed: Option<(String, i64, String)>,
}

/// What `swarm chrome --json` says.
#[derive(Default, Deserialize)]
#[serde(default)]
struct Installed {
    /// What the person drags into Chrome.
    folder: PathBuf,
    /// The program of a Chrome, or nothing if none was found.
    chrome: String,
    notes: Vec<String>,
}

/// Installing the plugin on this PC.
#[derive(Default)]
pub struct Installing {
    runs: bool,
    got: Option<Result<Installed, String>>,
    /// When it was begun. A Chrome that connects later is the one.
    begun: i64,
    copied: bool,
    /// Why Chrome or the folder could not be opened.
    failed: Option<String>,
    /// How often a thread led to this part of the settings, and whether it did now.
    led: usize,
    wanted: bool,
}

impl Session {
    /// It waits for the person's answer in Chrome.
    pub fn waits_in_chrome(&self) -> bool {
        self.browser.as_ref().is_some_and(Browser::waits)
    }

    pub fn uses_chrome(&self) -> bool {
        self.browser.as_ref().is_some_and(|b| b.state == "on")
    }
}

impl World {
    /// Who has the person's Chrome for this session, or asks for it: of an agent that is its thread.
    fn in_chrome<'a>(&'a self, x: &'a Session) -> Option<(&'a Session, &'a Browser)> {
        let of = if x.browser.is_none() && x.is_agent() { self.session(&x.chat)? } else { x };
        of.browser.as_ref().filter(|b| b.waits() || b.state == "on").map(|b| (of, b))
    }
}

impl Api {
    /// None from a Swarm that is too old.
    fn chromes(&self) -> Result<Option<Vec<Connected>>, String> {
        match self.ask("GET", "/browser", None)? {
            (404, _) => Ok(None),
            got => {
                let mut v: Value = Api::read(got, "/browser")?;
                serde_json::from_value(v["connected"].take()).map_err(|e| format!("Swarm's answer to /browser cannot be read: {e}"))
            }
        }
    }

    fn end_chrome(&self, session: &str) -> Result<(), String> {
        match self.ask("POST", &format!("/sessions/{session}/browser/end"), Some(&json!({})))? {
            // It says nothing that a person understands.
            (404, _) => Err("Swarm does not know this any more.".into()),
            got => Api::read::<Value>(got, "/browser/end").map(|_| ()),
        }
    }
}

impl Swarm {
    /// No event tells which are connected, so that is asked while somebody can see it.
    pub fn wants_chromes(&self) -> bool {
        self.chromes.shown || self.world().session(&self.open).and_then(|x| self.world().in_chrome(x)).is_some_and(|(_, b)| b.state == "asked")
    }

    pub fn look_at_chromes(&mut self, cx: &mut Context<Self>) -> gpui::Task<()> {
        self.asked(cx, |api| api.chromes(), |s, got, _| s.chromes.connected = got.unwrap_or_default())
    }

    /// The person ends it, or takes away a request. That it is over comes with the stream.
    fn end_chrome(&mut self, id: &str, since: i64, cx: &mut Context<Self>) {
        cx.notify();
        if let Some(e) = &mut self.example {
            if let Some(x) = e.sessions.iter_mut().find(|x| x.id == id)
                && std::mem::take(&mut x.browser).is_some_and(|b| b.waits())
            {
                e.counts.waits = e.counts.waits.saturating_sub(1);
            }
            return;
        }
        if self.chromes.ending.is_some() {
            return;
        }
        (self.chromes.ending, self.chromes.failed) = (Some(id.to_string()), None);
        let (to, of) = (id.to_string(), id.to_string());
        self.asked(cx, move |api| api.end_chrome(&to), move |s, got, _| {
            s.chromes.ending = None;
            s.chromes.failed = got.err().map(|why| (of, since, why));
        })
        .detach();
    }
}

/// A small window, for one that uses the person's Chrome.
fn window(t: &Theme) -> Div {
    div().flex_none().w(px(14.)).h(px(11.)).rounded(t.round(2.5)).border_1().border_color(t.accent).child(div().w_full().h(px(3.)).bg(t.accent))
}

/// A small Chrome with this on its page. `address` is for where the person pastes that of the page.
fn chrome(t: &Theme, page: Div, address: bool) -> Div {
    let bar = row().h(px(28.)).px(px(8.)).border_b_1().border_color(t.line).child(row().flex_1().h(px(18.)).px(px(8.)).rounded_full().border_1().border_color(if address { t.accent } else { t.line }).font_family(MONO).text_size(px(11.)).text_color(if address { t.text } else { t.faint }).child(PLACE));
    col().flex_none().w(px(230.)).h(px(92.)).rounded(t.round(8.)).border_1().border_color(t.frame).bg(t.bg).child(bar).child(div().flex_1().child(page))
}

/// Auto or Bypass for the steps in a Chrome: its name and what it means. None if that is not known.
fn steps_ask(t: &Theme, mode: &str) -> Option<(Div, &'static str)> {
    let name = div().flex_none().text_size(px(13.)).line_height(px(19.));
    match mode {
        "auto" => Some((name.text_color(t.text).child("Auto"), "Everything just happens there. Only paying, deleting for good, publishing or sending to others, and giving or taking access or keys ask you.")),
        "bypass" => Some((name.text_color(t.err).font_weight(FontWeight::BOLD).child("Bypass"), "No step there asks you.")),
        _ => None,
    }
}

/// As it looks in Chrome, turned on.
fn developer_mode(t: &Theme) -> Div {
    row().gap(px(8.)).px(px(8.)).py(px(4.)).rounded(t.round(6.)).border_1().border_color(t.accent).child(small(t, "Developer mode").text_color(t.text)).child(knob(t, true))
}

/// Runs the program beside the app, for the Swarm in this folder. What it says is for a person.
fn install(dir: &Path) -> Result<Installed, String> {
    let ran = Command::new(program()).args(["chrome", "--json", "--dir"]).arg(dir).stdin(Stdio::null()).stdout(Stdio::piped()).stderr(Stdio::piped()).spawn();
    let mut child = ran.map_err(|e| format!("The program swarm could not be started: {e}"))?;
    if !wait(&mut child, MOST) {
        let _ = child.kill();
        let _ = child.wait();
        return Err("The program swarm did not end, so it is not known what of the plugin is installed. You can try it again.".into());
    }
    let out = child.wait_with_output().map_err(|e| e.to_string())?;
    if out.status.code() == Some(2) {
        return Err("The program swarm beside the app is too old for the plugin. Build it anew, then install again.".into());
    }
    if !out.status.success() {
        let said = String::from_utf8_lossy(&out.stderr);
        let why = said.trim().trim_start_matches("swarm: ");
        return Err(if why.is_empty() { "The plugin could not be installed, and the program swarm did not say why.".into() } else { format!("The plugin could not be installed. {}", sentence(why)) });
    }
    let got: Option<Installed> = serde_json::from_slice(&out.stdout).ok();
    got.filter(|i| i.folder.is_absolute()).ok_or("The program swarm did not say how to go on, so it is not known whether the plugin is installed.".into())
}

impl App {
    /// In the list, for a thread that uses it now.
    pub fn chrome_mark(&self, x: &Session) -> Option<Stateful<Div>> {
        x.uses_chrome().then(|| window(&self.theme).id("in-chrome").tooltip(self.tip("Uses your Chrome")))
    }

    /// Above the box, for the open thread and its agents.
    pub fn chrome_line(&self, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let (x, b) = s.world().session(&s.open).filter(|_| s.is_up()).and_then(|x| s.world().in_chrome(x))?;
        let does = if b.doing.is_empty() { String::new() } else { format!(": {}", b.doing) };
        let line = match b.state.as_str() {
            "asked" if b.why.is_empty() => "Asks for your Chrome".to_string(),
            "asked" => format!("Asks for your Chrome: {}", b.why),
            "waits" => format!("A step in your Chrome waits for your OK{does}"),
            _ => format!("Uses your Chrome since {}{does}", since(b.since)),
        };
        let mut tip: Vec<SharedString> = vec![line.clone().into()];
        tip.extend((b.state != "asked" && !b.why.is_empty()).then(|| format!("What for: {}", b.why).into()));
        // Without one nobody could answer there.
        let none = b.state == "asked" && s.chromes.connected.as_ref().is_some_and(Vec::is_empty);
        let answer = match () {
            _ if none => Some(link(&t, "to-chrome", "No Chrome is connected · Set up").text_color(t.accent).on_click(cx.listener(|a, _, window, cx| a.to_chrome(window, cx))).into_any_element()),
            _ if b.waits() => Some(small(&t, "Answer in Chrome").flex_none().text_color(t.accent).into_any_element()),
            _ => None,
        };
        let ending = s.chromes.ending.as_ref() == Some(&x.id);
        let (on, id, from) = (self.swarm.clone(), x.id.clone(), b.since);
        let end = chip(&t, "end-chrome", if b.state == "asked" { "Don't allow" } else { "End" }).py(px(1.)).when(ending, |d| d.opacity(0.4)).on_click(cx.listener(move |_, _, _, cx| on.update(cx, |s, cx| s.end_chrome(&id, from, cx))));
        let failed = s.chromes.failed.as_ref().filter(|(of, from, _)| *of == x.id && *from == b.since).map(|(_, _, why)| small(&t, format!("It could not be ended here: {} You can end it in Chrome too.", sentence(why))).text_color(t.err));
        let sign: AnyElement = if b.waits() { crate::home::sign(&t, crate::world::State::Asks).into_any_element() } else { window(&t).into_any_element() };
        let what = row().id("chrome-line").flex_1().min_w_0().gap(px(8.)).child(sign).child(cut(13., line).text_color(t.muted)).tooltip(move |_, cx| cx.new(|_| Tip(t, tip.clone())).into());
        Some(col().child(row().h(px(26.)).px(px(4.)).gap(px(8.)).child(what).children(answer).child(end)).children(failed))
    }

    /// To the part of the settings about it.
    fn to_chrome(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.show(Page::Settings, window, cx);
        (self.chrome.led, self.chrome.wanted) = (self.chrome.led + 1, true);
    }

    /// The settings open, or something else.
    pub fn chrome_shown(&mut self, page: Page, cx: &mut Context<Self>) {
        (self.chrome.wanted, self.chrome.copied, self.chrome.failed) = (false, false, None);
        for on in self.all.iter() {
            on.update(cx, |s, cx| {
                s.chromes.shown = page == Page::Settings;
                if s.chromes.shown {
                    s.look_at_chromes(cx).detach();
                }
            });
        }
    }

    /// The part of the settings, about this PC. Which computers the plugin is connected to, and installing it.
    pub fn chrome_part(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let c = &self.chrome;
        let known: Vec<_> = self.all.iter().filter(|on| on.read(cx).is_up()).filter_map(|on| Some((on, on.read(cx).chromes.connected.as_ref()?))).collect();
        let line = |(i, (on, list)): (usize, &(&Entity<Swarm>, &Vec<Connected>))| {
            let one = |b: &Connected| {
                let about = format!("{}, connected since {}", if b.name.is_empty() { "Chrome" } else { &b.name }, since(b.since));
                let mode = steps_ask(&t, &b.mode).map(|(name, _)| name.px(px(7.)).py(px(2.)).rounded(t.round(6.)).bg(if b.mode == "bypass" { t.err.opacity(0.13) } else { t.fill }));
                row().justify_end().gap(px(10.)).child(small(&t, about).min_w_0().text_color(t.ok)).children(mode)
            };
            row()
                .px(px(16.))
                .py(px(9.))
                .gap(px(12.))
                .when(i > 0, |d| d.border_t_1().border_color(t.line))
                .child(cut(14.5, self.all.name(on, cx)))
                .child(match list.is_empty() {
                    true => small(&t, "Not connected"),
                    false => col().min_w_0().gap(px(6.)).children(list.iter().map(one)),
                })
        };
        // What those that are on mean, each once.
        let modes: Vec<_> = ["auto", "bypass"].into_iter().filter(|m| known.iter().any(|(_, list)| list.iter().any(|b| b.mode == *m))).filter_map(|m| steps_ask(&t, m)).collect();
        let asks = (!modes.is_empty()).then(|| {
            col()
                .gap(px(4.))
                .children(modes.into_iter().map(|(name, about)| row().items_start().gap(px(8.)).child(name).child(small(&t, about).flex_1().min_w_0())))
                .child(small(&t, "Each thread still asks once before it may use your Chrome, and passwords, cards and codes stay yours."))
                .child(small(&t, "To change it, click the Swarm icon beside Chrome's address bar. Only you can, and only there.").text_color(t.muted))
        });
        let here = self.all.here().read(cx).chromes.connected.iter().flatten().map(|b| b.since).max();
        let added = here.is_some_and(|since| since >= c.begun);
        let (label, about) = match here {
            _ if c.runs => ("Adding…", ""),
            Some(_) => ("Add to Chrome", "This is only needed again for another Chrome or another profile."),
            None => ("Add to Chrome", "Opens Chrome and shows what to do there."),
        };
        let install = button(&t, "chrome-install", label, here.is_none(), !c.runs).on_click(cx.listener(|a, _, _, cx| a.install_chrome(cx)));
        let steps = match &c.got {
            Some(Ok(_)) if added => Some(small(&t, "Swarm is in your Chrome now. Its icon beside the address bar shows when a thread uses it.").text_color(t.ok)),
            Some(Ok(i)) => Some(self.chrome_steps(i, cx)),
            Some(Err(why)) => Some(small(&t, why.clone()).text_color(t.err)),
            None => None,
        };
        col()
            .relative()
            .gap(px(10.))
            .child(self.shown.keep(format!("chrome-{}", c.led), c.wanted, &self.scroll))
            .child(match known.is_empty() {
                true => small(&t, "No computer that answers has a Swarm that can use it yet."),
                false => panel(&t).children(known.iter().enumerate().map(line)),
            })
            .children(asks)
            .child(match self.trial {
                // It would stay when the Swarm that it is for is gone.
                true => small(&t, "It cannot be added while trying things out."),
                false => row().gap(px(10.)).child(install).child(small(&t, about).flex_1().min_w_0()),
            })
            .children(steps)
    }

    /// What the person does in Chrome, each with a picture of what they look for there.
    fn chrome_steps(&self, i: &Installed, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let step = |n: usize, text: Div, picture: Div| {
            let text = row().items_start().flex_1().min_w(px(240.)).gap(px(10.)).child(div().flex_none().w(px(18.)).text_size(px(15.)).line_height(px(22.)).text_color(t.accent).child(format!("{n}."))).child(text.flex_1().min_w_0().gap(px(8.)));
            row().flex_wrap().gap(px(16.)).child(text).child(picture)
        };
        let words = |text: String| div().text_size(px(14.5)).line_height(px(22.)).child(text);
        let first = if i.chrome.is_empty() { "Open Chrome, and click its address bar." } else { "Chrome opens with an empty tab." };
        let copy = link(&t, "chrome-copy", if self.chrome.copied { "Copied" } else { "Copy it again" }).on_click(cx.listener(|a, _, _, cx| {
            cx.write_to_clipboard(ClipboardItem::new_string(PLACE.into()));
            a.chrome.copied = true;
            cx.notify();
        }));
        let folder = i.folder.clone();
        let name = i.folder.file_name().unwrap_or_default().to_string_lossy().into_owned();
        let show = chip(&t, "chrome-folder", "Show the folder").on_click(cx.listener(move |a, _, _, cx| {
            let folder = folder.clone();
            a.beside(move || opening::show_inside(&folder), |a, got, _| a.chrome.failed = got.err(), cx);
        }));
        panel(&t)
            .p(px(16.))
            .gap(px(18.))
            .child(step(
                1,
                col().child(words(format!("{first} Press {} and then Enter there. The address is already copied.", if cfg!(target_os = "macos") { "Cmd+V" } else { "Ctrl+V" }))).child(row().child(copy)),
                chrome(&t, row().size_full().justify_center().child(small(&t, "Extensions")), true),
            ))
            .child(step(2, col().child(words("Turn on “Developer mode” at the top right of that page.".into())), chrome(&t, row().size_full().items_start().justify_end().p(px(8.)).child(developer_mode(&t)), false)))
            .child(step(
                3,
                col().child(words(format!("Drag the folder “{name}” onto that page."))).child(row().child(show)).child(small(&t, format!("Or click “Load unpacked” on the page, then Home, and choose “{name}”."))),
                chrome(&t, row().size_full().justify_center().gap(px(10.)).child(icon("files", 34., t.accent)).child(div().text_color(t.accent).child("→")).child(small(&t, "Drop to install").px(px(8.)).py(px(6.)).border_1().border_dashed().border_color(t.accent).rounded(t.round(6.))), false),
            ))
            .child(row().gap(px(10.)).child(busy(&t, "chrome-waits")).child(small(&t, "Waits for your Chrome, and says so here once it is connected. Leave “Developer mode” on and the folder where it is: without either, Chrome turns Swarm off.").flex_1().min_w_0()))
            .children(i.notes.iter().map(|n| small(&t, n.clone())))
            .children(self.chrome.failed.as_ref().map(|why| small(&t, sentence(why)).text_color(t.err)))
    }

    fn install_chrome(&mut self, cx: &mut Context<Self>) {
        if self.chrome.runs {
            return;
        }
        // The steps come into sight.
        self.chrome = Installing { runs: true, begun: now(), led: self.chrome.led + 1, wanted: true, ..Installing::default() };
        let then = |a: &mut Self, got: Result<Installed, String>, cx: &mut Context<Self>| {
            a.chrome.runs = false;
            if let Ok(i) = &got {
                cx.write_to_clipboard(ClipboardItem::new_string(PLACE.into()));
                if !i.chrome.is_empty() {
                    let mut c = Command::new(&i.chrome);
                    a.beside(move || opening::start(&mut c, "Chrome"), |a, got, _| a.chrome.failed = got.err().map(|why| format!("{why} Open Chrome yourself.")), cx);
                }
            }
            a.chrome.got = Some(got);
        };
        // The Swarm of this PC, whatever computer is shown: the helper runs here, and leads to the servers by itself.
        let dir = self.all.here().read(cx).place.dir.clone();
        self.beside(move || install(&dir), then, cx);
        cx.notify();
    }

    /// Does this away from the window, and then uses what came of it.
    fn beside<T: Send + 'static>(&mut self, work: impl FnOnce() -> T + Send + 'static, then: impl FnOnce(&mut Self, T, &mut Context<Self>) + 'static, cx: &mut Context<Self>) {
        let (done, got) = oneshot::channel();
        std::thread::spawn(move || done.send(work()));
        cx.spawn(async move |this, cx| {
            let Ok(got) = got.await else { return };
            let _ = this.update(cx, |a, cx| {
                then(a, got, cx);
                cx.notify();
            });
        })
        .detach();
    }
}
