//! Connecting a provider on one computer: a key, a page to sign in on, or a program there. All
//! names, texts and links come from Swarm, so a provider that is new there needs nothing here.
//! A key only passes through, and no text of the app has it.

use std::collections::BTreeMap;
use std::process::{Command, Stdio};
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::Duration;

use futures::channel::oneshot;
use gpui::{Context, Task};

use crate::signin;
use crate::state::{Role, Swarm, now};
use crate::swarm::{Provider, Voices};

/// How long the app looks often whether something is different, after it sent the person away.
const AWAY: i64 = 10 * 60_000;

/// What makes a provider ready.
pub enum Way {
    Key,
    Page,
    Command(Vec<String>),
    Link(String),
    None,
}

impl Provider {
    pub fn way(&self) -> Way {
        let fix = self.fix.clone().unwrap_or_default();
        match (fix.what.as_str(), self.connect.as_str()) {
            ("key", _) => Way::Key,
            ("page", _) => Way::Page,
            _ if !fix.command.is_empty() => Way::Command(fix.command),
            _ if !fix.link.is_empty() => Way::Link(fix.link),
            (_, "key") => Way::Key,
            (_, "page") => Way::Page,
            _ => Way::None,
        }
    }
}

/// The person is in the browser. It ends when this is dropped.
pub struct Signing {
    pub provider: String,
    /// The page, once it is known.
    pub link: String,
    stop: Arc<AtomicBool>,
}

impl Drop for Signing {
    fn drop(&mut self) {
        self.stop.store(true, Ordering::Relaxed);
    }
}

/// What goes on with the providers of one computer.
#[derive(Default)]
pub struct Connecting {
    pub signing: Option<Signing>,
    /// Swarm asks this one now.
    pub asking: Option<String>,
    /// Which one did not work, and why.
    pub said: Option<(String, String)>,
    /// Somebody has just signed in there, and did not say yet that they know what that means.
    pub new: Option<String>,
    /// It has just become ready, while another one is in use.
    pub fresh: Option<String>,
    /// Until when to look often.
    away: i64,
    /// How often the list was asked for, and up to which time an answer is too old to be shown.
    asked: (u64, u64),
}

/// Only pages: what Swarm on another computer says must not start a program here.
pub fn open_page(link: &str, cx: &gpui::App) {
    if crate::written::is_page(link) {
        cx.open_url(link);
    }
}

impl Swarm {
    /// Whether a new thread can begin. Another provider that is ready does not help: only the
    /// person goes over to it.
    pub fn is_ready(&self) -> bool {
        let lead = self.agent(Role::Orchestrator).0.model;
        !self.signed_out && if lead.is_empty() { self.providers.values().any(|p| p.ready && !p.voice_only) } else { self.provider_of(&lead).is_some_and(|p| p.ready) }
    }

    /// None is connected, also none that cannot be used now.
    pub fn has_no_ai(&self) -> bool {
        self.signed_out || !self.providers.values().any(|p| (p.ready || p.connected) && !p.voice_only)
    }

    /// What to say above the list while nothing can begin.
    pub fn needs(&self) -> String {
        let on = self.place.computer();
        match self.provider_of(&self.agent(Role::Orchestrator).0.model) {
            Some(p) if !self.signed_out => format!("New work on {on} goes to {}, which cannot be used now. Put that right, or use another one.", p.name),
            _ => format!("Swarm on {on} needs an AI to think with. One is enough."),
        }
    }

    /// The providers as they are to be shown.
    pub fn shown_providers(&self) -> BTreeMap<String, Provider> {
        let mut all = self.providers.clone();
        for p in all.values_mut().filter(|_| self.signed_out) {
            (p.ready, p.connected, p.account) = (false, false, String::new());
            p.problem.clear();
        }
        all
    }

    /// Asks again, as often as something can be different by itself: there is no event for it.
    pub fn watch_providers(&mut self, cx: &mut Context<Self>) {
        let stop = self.stop.clone();
        cx.spawn(async move |this, cx| {
            while !stop.load(Ordering::Relaxed) {
                match this.update(cx, |s, cx| s.look_at_providers(cx)) {
                    Ok(asked) => asked.await,
                    Err(_) => return,
                }
                loop {
                    cx.background_executor().timer(Duration::from_secs(2)).await;
                    let often = this.read_with(cx, |s, _| !s.is_ready() || now() < s.connecting.away);
                    if often.unwrap_or(true) || stop.load(Ordering::Relaxed) {
                        break;
                    }
                }
            }
        })
        .detach();
    }

    pub fn look_at_voices(&mut self, cx: &mut Context<Self>) {
        let n = self.ask_voices();
        self.asked(cx, |api| api.voices(), move |s, got, _| s.got_voices(n, got)).detach();
    }

    /// The number of a question that begins now.
    pub fn ask_voices(&mut self) -> u64 {
        self.voices_asked.0 += 1;
        self.voices_asked.0
    }

    /// Answers can overtake each other: one from before the answer that is shown does not count.
    pub fn got_voices(&mut self, n: u64, got: Result<Voices, String>) {
        if n > self.voices_asked.1 {
            (self.voices_asked.1, self.voices) = (n, Some(got));
        }
    }

    pub fn look_at_providers(&mut self, cx: &mut Context<Self>) -> Task<()> {
        self.connecting.asked.0 += 1;
        let n = self.connecting.asked.0;
        self.look_at_voices(cx);
        self.asked(cx, |api| api.providers(), move |s, got, _| {
            // Answers can overtake each other, and a key that was given meanwhile counts more.
            if let Ok(all) = got && n > s.connecting.asked.1 {
                (s.connecting.asked.1, s.providers) = (n, all);
                let done = |x: &Signing| s.providers.get(&x.provider).is_some_and(|p| p.ready && p.connect != "page");
                if !s.signed_out && s.connecting.signing.as_ref().is_some_and(done) {
                    s.connecting.fresh = s.connecting.signing.take().map(|x| x.provider.clone());
                    s.connecting.away = 0;
                }
            }
        })
    }

    /// The person has put it right somewhere else, or thinks so.
    pub fn check_providers(&mut self, cx: &mut Context<Self>) {
        (self.connecting.away, self.connecting.said) = (now() + AWAY, None);
        self.look_at_providers(cx).detach();
    }

    /// Gives why it did not work, and nothing if it did.
    fn took(&mut self, name: &str, got: Result<Provider, String>, cx: &mut Context<Self>) -> Option<String> {
        self.look_at_voices(cx);
        self.connecting.asking = None;
        self.connecting.asked.1 = self.connecting.asked.0;
        match got {
            Ok(p) => {
                self.signed_out = false;
                let new = p.ready && self.providers.get(name).is_none_or(|old| !old.ready);
                self.connecting.fresh = new.then(|| name.to_string());
                self.providers.insert(name.to_string(), p);
                None
            }
            Err(why) => Some(why),
        }
    }

    /// Once Swarm has asked the service it gives why the key was not taken. Only the form for it says that.
    pub fn set_key(&mut self, name: &str, key: String, cx: &mut Context<Self>) -> oneshot::Receiver<Option<String>> {
        let (tell, told) = oneshot::channel();
        if !self.is_up() || self.connecting.asking.is_some() {
            return told;
        }
        (self.connecting.asking, self.connecting.said) = (Some(name.to_string()), None);
        cx.notify();
        let (to, name) = (name.to_string(), name.to_string());
        self.asked(cx, move |api| api.set_key(&to, &key), move |s, got, cx| {
            let _ = tell.send(s.took(&name, got, cx));
        })
        .detach();
        told
    }

    /// Forgets the key, or signs out.
    pub fn disconnect(&mut self, name: &str, cx: &mut Context<Self>) {
        let Some(key) = self.providers.get(name).map(|p| p.connect == "key") else { return };
        if !self.is_up() || self.connecting.asking.is_some() {
            return;
        }
        (self.connecting.asking, self.connecting.said, self.connecting.new) = (Some(name.to_string()), None, None);
        cx.notify();
        let (to, name) = (name.to_string(), name.to_string());
        self.asked(cx, move |api| api.disconnect(&to, key), move |s, got, cx| {
            s.connecting.said = s.took(&name, got, cx).map(|why| (name, why));
        })
        .detach();
    }

    /// Begins to sign in with the browser, on a page or with the provider's own program.
    pub fn sign_in(&mut self, name: &str, cx: &mut Context<Self>) {
        let Some(way) = self.providers.get(name).map(Provider::way) else { return };
        self.connecting.said = None;
        let stop = Arc::new(AtomicBool::new(false));
        let begin = |s: &mut Self| s.connecting.signing = Some(Signing { provider: name.to_string(), link: String::new(), stop: stop.clone() });
        cx.notify();
        if self.signed_out {
            // Only to see it: nobody is signed in or out.
            begin(self);
            cx.spawn(async move |this, cx| {
                cx.background_executor().timer(Duration::from_millis(1500)).await;
                let _ = this.update(cx, |s, cx| {
                    (s.signed_out, s.connecting.signing) = (false, None);
                    cx.notify();
                });
            })
            .detach();
            return;
        }
        match way {
            Way::Page if self.is_up() => {
                begin(self);
                self.on_page(name.to_string(), stop, cx);
            }
            // Here it would sign in this PC.
            Way::Command(line) if self.place.server.is_none() => {
                begin(self);
                self.with_program(name.to_string(), line, stop, cx);
            }
            Way::Link(link) => {
                self.connecting.away = now() + AWAY;
                open_page(&link, cx);
            }
            _ => {}
        }
    }

    pub fn cancel_sign_in(&mut self, cx: &mut Context<Self>) {
        self.connecting.signing = None;
        cx.notify();
    }

    /// Whether this is the sign-in that goes on, and not one before it.
    fn signs_in(&self, stop: &Arc<AtomicBool>) -> bool {
        self.connecting.signing.as_ref().is_some_and(|x| Arc::ptr_eq(&x.stop, stop))
    }

    fn on_page(&mut self, name: String, stop: Arc<AtomicBool>, cx: &mut Context<Self>) {
        let (opens, opened) = oneshot::channel::<String>();
        let (to, until, this_one) = (format!("/providers/{name}"), stop.clone(), stop.clone());
        cx.spawn(async move |this, cx| {
            let Ok(link) = opened.await else { return };
            let _ = this.update(cx, |s, cx| {
                if s.signs_in(&this_one) {
                    open_page(&link, cx);
                    s.connecting.signing.as_mut().unwrap().link = link;
                    cx.notify();
                }
            });
        })
        .detach();
        self.asked(
            cx,
            move |api| {
                signin::run::<Provider>(&api, &to, &until, |link| {
                    let _ = opens.send(link);
                })
            },
            move |s, got, cx| {
                let current = s.signs_in(&stop);
                if current {
                    s.connecting.signing = None;
                }
                match got {
                    Ok(None) => {}
                    Ok(Some(p)) => {
                        // Who only signs in again knows it already.
                        let new = s.providers.get(&name).is_none_or(|p| !p.ready);
                        s.took(&name, Ok(p), cx);
                        s.connecting.new = new.then_some(name);
                    }
                    Err(why) if current => {
                        s.connecting.said = Some((name, why));
                    }
                    Err(_) => {}
                }
            },
        )
        .detach();
    }

    /// The provider's own program signs the person in; Swarm never sees a password or key.
    fn with_program(&mut self, name: String, line: Vec<String>, stop: Arc<AtomicBool>, cx: &mut Context<Self>) {
        let run = Command::new(&line[0]).args(&line[1..]).stdin(Stdio::null()).stdout(Stdio::null()).stderr(Stdio::null()).spawn();
        let mut child = match run {
            Ok(child) => child,
            Err(e) => {
                self.connecting.signing = None;
                self.connecting.said = Some((name, format!("{} could not be started: {e}", line[0])));
                return;
            }
        };
        self.connecting.away = now() + AWAY;
        let until = stop.clone();
        let ended = cx.background_executor().spawn(async move {
            // Not on a thread that others wait for.
            let (tell, ended) = oneshot::channel();
            std::thread::spawn(move || {
                while !until.load(Ordering::Relaxed) {
                    if let Ok(Some(how)) = child.try_wait() {
                        let _ = tell.send(how.success());
                        return;
                    }
                    std::thread::sleep(Duration::from_millis(100));
                }
                let _ = child.kill();
                let _ = child.wait();
            });
            ended.await
        });
        cx.spawn(async move |this, cx| {
            let Ok(ok) = ended.await else { return };
            let _ = this.update(cx, |s, cx| {
                if ok {
                    s.look_at_providers(cx).detach();
                } else if s.signs_in(&stop) {
                    s.connecting.signing = None;
                    s.connecting.said = Some((name, "The sign-in was not finished. You can try it again.".into()));
                }
                cx.notify();
            });
        })
        .detach();
    }
}
