//! The companion in the window: its icon above the threads, its conversation, and Pip, who shows how it is. What it
//! is doing and how loud who speaks is are decided here alone, in `state` and `loud`.

use std::collections::HashMap;
use std::time::{Duration, Instant};

use gpui::prelude::*;
use gpui::{AnyElement, ClickEvent, Context, Div, Entity, Focusable, FontWeight, MouseButton, Pixels, Stateful, Subscription, Window, div, px};

use crate::app::{App, Send};
use crate::avatar::{Avatar, State};
use crate::computers::key;
use crate::design;
use crate::home::sides::Side;
use crate::home::{Page, sign};
use crate::kit::*;
use crate::remote::Line;
use crate::select::{BUBBLE, Kind};
use crate::spoken::{LINES, WORDS};
use crate::state::Swarm;
use crate::swarm::{CUT, Counts, Drawing, SILENT, Session};
use crate::talk::To;
use crate::text_input::TextInput;
use crate::world;

/// It is glad for so long after everything has ended.
const GLAD: Duration = Duration::from_secs(4);
/// If Swarm did not answer, the name is sent again after this.
const AGAIN: Duration = Duration::from_secs(3);
/// If nothing happens for so long it falls asleep. Then it does not move, and costs nothing.
const NAP: Duration = Duration::from_secs(5 * 60);
/// Swarm takes no more letters in its name.
pub const NAMED: usize = 20;
/// In the talk it is between the line at the top and the words, whose lines are at most so high.
const ABOVE: f32 = 56.;
const LINE: f32 = 58.;

/// Its name while the person changes it.
pub struct Naming {
    on: Entity<Swarm>,
    pub field: Entity<TextInput>,
    _left: Subscription,
}

pub struct Companion {
    pub naming: Option<Naming>,
    /// How it is now.
    state: State,
    /// One picture for each place: above the threads, in voice mode, and where nothing was said yet.
    small: Entity<Avatar>,
    large: Entity<Avatar>,
    greets: Entity<Avatar>,
    /// Something worked when this last looked, and when all of it had ended.
    worked: bool,
    done: Option<Instant>,
    /// How many goals wait for the person, and since when it is that many.
    goals: (usize, Instant),
    /// When something last happened.
    awake: Instant,
    /// What was half written when the key opened the companion, by its thread.
    pub drafts: HashMap<String, String>,
    /// The name from the first start is on its way.
    calling: bool,
    /// For bench/app, which cannot see it: the state is written down.
    pub says: bool,
}

impl Companion {
    pub fn new(t: Theme, cx: &mut Context<App>) -> Companion {
        let [small, large, greets] = [(t.panel, false), (t.bg, true), (t.bg, true)].map(|(ground, fades)| cx.new(|_| Avatar::new(ground, fades).is_given()));
        Companion { naming: None, state: State::Asleep, small, large, greets, worked: false, done: None, goals: (0, Instant::now()), awake: Instant::now(), drafts: HashMap::new(), calling: false, says: std::env::var_os("SWARM_APP_SAYS_KEY").is_some() }
    }

    pub fn avatars(&self) -> [&Entity<Avatar>; 3] {
        [&self.small, &self.large, &self.greets]
    }

    /// The theme is another one.
    pub fn on(&self, t: Theme, cx: &mut Context<App>) {
        for (a, ground) in [(&self.small, t.panel), (&self.large, t.bg), (&self.greets, t.bg)] {
            a.update(cx, |a, cx| a.on(ground, cx));
        }
    }
}

/// Its sign where there is no room for a picture. It is drawn here as the mark is. Its eyes are those of the character:
/// tall, big, pixel, visor, one eye.
fn face(t: &Theme, eyes: u8) -> Div {
    let (n, w, h) = [(2, 2., 4.), (2, 4., 4.), (2, 3., 3.), (1, 9., 3.), (1, 5., 5.)][eyes.min(4) as usize];
    let round = if eyes == 2 { px(0.) } else { t.round(if w == 2. { 1. } else { 2.5 }) };
    let eye = || div().flex_none().w(px(w)).h(px(h)).rounded(round).bg(t.accent);
    row().flex_none().w(px(15.)).h(px(13.)).justify_center().gap(px(if w == 4. { 2. } else { 3. })).rounded(t.round(4.)).border_1().border_color(t.accent).children((0..n).map(|_| eye()))
}

/// companion is what it is called inside a sentence.
fn whose(x: &Session, companion: &str) -> String {
    match (x.taken().is_some(), x.is_held()) {
        (true, false) => "This thread is yours now.".into(),
        (true, true) => "After your stop, this thread is still yours.".into(),
        _ => format!("After your stop, {companion} does nothing here until you say so."),
    }
}

/// Whether the companion there can get another name now.
fn can_name(s: &Swarm) -> bool {
    s.is_up() && s.world().names && s.example.is_none()
}

/// So wide is one of the nine pictures that the companion gets of a design.
const TRIED: u32 = 256;

/// The person goes on from here.
pub const NEW: &str = "Help me start something new: ";

/// Three things to begin with that fit these projects. One that ends with a space is for the person to go on with.
fn first_words(projects: &[&str]) -> [String; 3] {
    match projects {
        [] => ["What can you do for me?".into(), "Find the repositories that I use, and add them as projects.".into(), NEW.into()],
        [one] => [format!("What is {one}, and what should I do next in it?"), format!("Look for a small mistake in {one}, and put it right."), format!("In {one}, ")],
        [one, two, ..] => [format!("What is {one}, and what should I do next in it?"), "Look at all of my projects. What is not finished?".into(), format!("In {two}, ")],
    }
}

impl App {
    /// Draws a design that the companion tries, on what it stands on here. Nothing of it is seen in the window, which can
    /// be behind others and does not wait for it.
    pub fn draw(&self, on: &Entity<Swarm>, d: Drawing, cx: &mut Context<Self>) {
        let Some(api) = on.read(cx).api() else { return };
        let ground = self.theme.bg.into();
        cx.background_executor()
            .spawn(async move {
                let got = design::pictures(&d.text, TRIED, ground).await;
                // If Swarm does not get it, it tells the companion that itself.
                let _ = api.drawn(&d.id, got);
            })
            .detach();
    }

    pub fn face(&self) -> Div {
        face(&self.theme, self.character.eyes())
    }

    /// Where the companion is for who never wrote to one.
    fn first_companion(&self, cx: &gpui::App) -> &Entity<Swarm> {
        let here = self.all.here();
        let s = here.read(cx);
        // Where no Swarm ever ran on this PC, each server has a companion of its own.
        let none = s.line == Line::Off && !s.is_missed();
        self.all.servers().first().filter(|_| none).unwrap_or(here)
    }

    /// The computer whose companion it is: always the same one, whether it answers or not, so that it is one
    /// conversation. If that one rests, it is the one that works in its place.
    pub fn companion_on(&self, cx: &gpui::App) -> &Entity<Swarm> {
        let on = self.known.companion.as_deref().and_then(|name| self.all.find(name, cx)).unwrap_or_else(|| self.first_companion(cx));
        let Some(by) = on.read(cx).world().companion().and_then(|x| x.rests_for()) else { return on };
        let works = |o: &&Entity<Swarm>| o.read(cx).world().companion().is_some_and(|x| x.rests_for().is_none());
        let is = |o: &&Entity<Swarm>| works(o) && o.read(cx).world().companion().is_some_and(|x| x.id == by);
        self.all.iter().find(is).or_else(|| Some(self.first_companion(cx)).filter(works)).unwrap_or(on)
    }

    /// The one that was theirs rests now: the app remembers the one in its place, also for when the first does not answer.
    fn moves_on(&mut self, cx: &gpui::App) {
        let name = self.companion_on(cx).read(cx).place.server.clone().unwrap_or_default();
        if !self.once && self.known.companion.as_ref().is_some_and(|k| *k != name) && self.known.companion.as_deref().is_some_and(|k| self.all.find(k, cx).is_some()) {
            self.known.change(|k| k.companion = Some(name.clone()));
        }
    }

    /// In place of the box to write in, while the companion that is open rests.
    pub fn rests_line(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let on = self.swarm.read(cx);
        let by = on.world().companion().and_then(|x| x.rests_for()).unwrap_or_default();
        let is = |o: &&Entity<Swarm>| o.read(cx).world().companion().is_some_and(|x| x.id == by);
        let who = self.all.iter().find(is).map_or_else(|| format!("{} on another computer", on.world().leader_called()), |o| format!("{} on {}", o.read(cx).world().companion_called(), self.all.there(o, cx)));
        // What is half written comes along.
        let works = self.companion(cx).filter(|(o, _)| *o != self.swarm).map(|(o, id)| {
            let name = o.read(cx).world().companion_called();
            link(&t, "to-working", format!("Go to {name} on {}", self.all.there(&o, cx))).text_color(t.accent).on_click(cx.listener(move |a, _, window, cx| a.open(&o, &id, window, cx)))
        });
        let again = link(&t, "work-again", "Let this one work again").text_color(t.accent).tooltip(self.tip("For when that computer is gone for good. Until you remove this one there and add it again, that companion does nothing here"));
        col()
            .w_full()
            .gap(px(4.))
            .p(px(12.))
            .rounded(t.round(14.))
            .bg(t.card)
            .border_1()
            .border_color(t.frame)
            .child(small(&t, format!("This companion rests: {who} works here now. Everything can still be read.")).w_full())
            .children(Some(self.input.read(cx).text()).filter(|x| !x.trim().is_empty()).map(|x| small(&t, format!("Not sent, and still there: “{}”", x.trim())).text_color(t.err).w_full()))
            .child(row().ml(px(-8.)).children(works).when(on.is_up(), |d| d.child(again.on_click(cx.listener(|a, _, _, cx| a.swarm.update(cx, |s, cx| s.work_again(cx)))))))
    }

    /// None as long as nothing is known of it.
    pub fn companion(&self, cx: &gpui::App) -> Option<(Entity<Swarm>, String)> {
        let on = self.companion_on(cx);
        on.read(cx).world().companion().map(|x| (on.clone(), x.id.clone()))
    }

    /// The person wrote to this thread. If it is the companion, that is theirs from now on.
    pub fn wrote_to(&mut self, on: &Entity<Swarm>, id: &str, cx: &gpui::App) {
        let s = on.read(cx);
        if !s.world().companion().is_some_and(|x| x.id == id) {
            return;
        }
        let name = Some(s.place.server.clone().unwrap_or_default());
        if self.once {
            self.known.companion = name; // the computers are only for this time
        } else {
            self.known.change(|k| k.companion = name.clone());
        }
    }

    /// Opens the companion that the person wants to see as soon as it is known.
    pub fn meet_companion(&mut self, cx: &mut Context<Self>) {
        let on = self.companion_on(cx).clone();
        if self.awaits_companion(cx) && self.page == Page::Thread && (self.swarm != on || self.companion(cx).is_some()) {
            let was = self.swarm.clone();
            self.go_to_companion(cx);
            if was != on {
                let (now, before) = (self.all.there(&on, cx), self.all.there(&was, cx));
                self.moved_itself(format!("The companion on {now} works in place of the one on {before}, and is here now."), cx);
            }
        }
    }

    /// Its conversation is in sight.
    pub fn in_companion(&self, cx: &gpui::App) -> bool {
        let s = self.swarm.read(cx);
        self.page == Page::Thread && s.world().session(&s.open).is_some_and(|x| x.is_companion())
    }

    fn state(&self, now: Counts, cx: &gpui::App) -> State {
        let c = &self.companion;
        let Some((on, id)) = self.companion(cx) else { return State::Asleep };
        if let Some(state) = self.mode.as_ref().filter(|m| m.is_in(&on, &id)).and_then(|m| m.state()) {
            return state;
        }
        if let Some(state) = self.requests.state() {
            return state;
        }
        let s = on.read(cx);
        let here = self.in_companion(cx);
        match s.world().companion() {
            _ if here && self.talk.hears(&To::Box) => State::Listening,
            _ if here && self.talk.sounds() => State::Speaking,
            _ if !s.is_up() => if s.trouble().is_some() { State::Trouble } else { State::Asleep },
            _ if now.waits > 0 => State::Needs,
            // A goal can wait for days, and the person can talk about it meanwhile. So it only waves at first.
            Some(x) if c.goals.0 > 0 && !x.runs() && c.goals.1.elapsed() < NAP => State::Needs,
            Some(x) if x.state() == world::State::Failed => State::Trouble,
            // What it does by itself is work, until it is known whether that is for the person.
            Some(x) if x.runs() => if s.is_woken() { State::Working } else { State::Thinking },
            _ if now.working > 0 => State::Working,
            _ if c.goals.0 > 0 => State::Idle,
            _ if c.done.is_some_and(|d| d.elapsed() < GLAD) => State::Done,
            Some(x) if x.status == "stopped" => State::Asleep,
            _ if c.awake.elapsed() > NAP => State::Asleep,
            _ => State::Idle,
        }
    }

    /// How loud the person and the companion are now, from 0 to 1.
    fn loud(&self, cx: &gpui::App) -> (f32, f32) {
        match &self.mode {
            Some(m) if self.companion(cx).is_some_and(|(on, id)| m.is_in(&on, &id)) => m.loud(),
            None if self.in_companion(cx) => self.talk.loud(),
            _ => (0., 0.),
        }
    }

    /// Tells the pictures how it is. This comes with every change of the app, and often while there is sound.
    pub fn show_companion(&mut self, cx: &mut Context<Self>) {
        self.moves_on(cx);
        let now = self.all.counts(cx);
        let works = now.working + now.waits > 0;
        if std::mem::replace(&mut self.companion.worked, works) && !works && self.ended_well(cx) {
            self.companion.done = Some(Instant::now());
            cx.spawn(async move |this, cx| {
                cx.background_executor().timer(GLAD).await;
                let _ = this.update(cx, |_, cx| cx.notify());
            })
            .detach();
        }
        self.see_news(cx);
        let goals = self.all.goals_waiting(cx);
        if self.companion.goals.0 != goals {
            (self.companion.goals, self.companion.awake) = ((goals, Instant::now()), Instant::now());
        }
        let state = self.state(now, cx);
        if !matches!(state, State::Idle | State::Asleep) {
            self.companion.awake = Instant::now();
        }
        let (theirs, own) = self.loud(cx);
        let agents = self.all.working(cx).max(now.working);
        let c = &mut self.companion;
        if c.state != state {
            c.state = state;
            if c.says {
                eprintln!("companion {state:?}");
            }
            cx.notify(); // what its icon says is of the app
        }
        for a in [&c.small, &c.large, &c.greets] {
            a.update(cx, |a, cx| {
                a.is(state, agents, cx);
                a.hears(theirs);
                a.says(own);
            });
        }
        self.character.show(state, agents, [theirs, own], cx);
    }

    /// What stands in the conversation while that is in sight was seen.
    fn see_news(&mut self, cx: &mut Context<Self>) {
        if !self.in_companion(cx) {
            return;
        }
        let s = self.swarm.read(cx);
        let (news, on) = (s.world().companion().map_or(0, |x| x.news), s.place.server.clone().unwrap_or_default());
        if self.known.saw.get(&on).is_none_or(|n| *n < news) && news > 0 {
            self.known.change(|k| {
                k.saw.insert(on.clone(), news);
            });
        }
    }

    /// It said something that the person did not see.
    fn has_news(&self, cx: &gpui::App) -> bool {
        self.companion(cx).is_some_and(|(on, _)| {
            let s = on.read(cx);
            let saw = self.known.saw.get(s.place.server.as_deref().unwrap_or("")).copied().unwrap_or(0);
            s.world().companion().is_some_and(|x| x.news > saw)
        })
    }

    /// Whether what ended last is done, and did not fail and was not stopped.
    fn ended_well(&self, cx: &gpui::App) -> bool {
        let all = self.all.iter().filter(|on| on.read(cx).is_up()).flat_map(|on| &on.read(cx).world().sessions);
        all.filter(|x| !x.is_companion()).max_by_key(|x| x.since).is_some_and(|x| x.state() == world::State::Done)
    }

    /// Where things are, in one line under the mouse, and whether that is something that waits for the person.
    fn companion_line(&self, cx: &gpui::App) -> (String, bool) {
        let Some((on, _)) = self.companion(cx) else {
            let on = self.companion_on(cx);
            let s = on.read(cx);
            let line = match () {
                _ if s.loaded => "Needs a newer Swarm".into(),
                _ if s.trouble().is_some() => self.all.silence(on, cx),
                _ => "Connecting".into(),
            };
            return (line, false);
        };
        if !on.read(cx).is_up() {
            return (self.all.silence(&on, cx), false);
        }
        let now = self.all.counts(cx);
        let w = on.read(cx).world();
        let stopped = w.companion().is_some_and(|x| x.status == "stopped");
        let rests = w.companion().is_some_and(|x| x.rests_for().is_some());
        // Commands and goals.
        let waits = now.waits + self.all.goals_waiting(cx);
        // Only its own threads. What it does itself is said apart from them.
        let threads = self.all.led(cx);
        let work = format!("{} working", count(threads, "thread"));
        let thinks = w.companion().is_some_and(|x| x.runs());
        let line = match (threads, self.companion.state) {
            (0, _) if waits == 1 => "1 waits for you".into(),
            (0, _) if waits > 0 => format!("{waits} wait for you"),
            (_, _) if waits > 0 => format!("{work}, {waits} {}", if waits == 1 { "waits" } else { "wait" }), // all of it has room
            (0, _) if self.has_news(cx) => "Has something for you".into(),
            (0, _) if rests => "Rests: another one works here".into(),
            (0, _) if stopped => "Stopped until you write".into(),
            (_, _) if !w.held.is_empty() => "Held back for now".into(),
            (0, State::Trouble) => "Something went wrong".into(),
            (0, _) if thinks => "Thinking".into(),
            (0, State::Done) => "All done".into(),
            (0, _) => "Nothing needs you".into(),
            (_, _) if thinks => format!("Thinking, {work}"),
            (_, _) => work,
        };
        (line, waits > 0)
    }

    pub fn open_companion(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.companion.awake = Instant::now();
        self.go_to_companion(cx);
        self.show(Page::Thread, window, cx);
    }

    /// This is where the app is whenever nothing else is open.
    pub fn go_to_companion(&mut self, cx: &mut Context<Self>) {
        let (on, id) = self.companion(cx).unwrap_or_else(|| (self.companion_on(cx).clone(), String::new()));
        self.go_to(&on, &id, cx);
    }

    /// Nothing is known of the companion yet, such as while its computer has not answered. Its place is there all the same.
    pub fn awaits_companion(&self, cx: &gpui::App) -> bool {
        self.inside && self.swarm.read(cx).open.is_empty()
    }

    /// A click on its icon. While its conversation is there already, that shows or hides the threads.
    fn icon_clicked(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if !self.companion_shown(cx) {
            return self.open_companion(window, cx);
        }
        let folded = !self.is_open(Side::Threads);
        if folded {
            self.fold_side(Side::Threads, cx);
        }
        self.set_look(|l| l.list = folded || !l.list, cx);
    }

    /// Its conversation is in the middle, also while nothing is known of it yet.
    pub fn companion_shown(&self, cx: &gpui::App) -> bool {
        self.in_companion(cx) || self.awaits_companion(cx) && self.page == Page::Thread
    }

    /// From any program: its conversation, in voice mode if somebody hears and speaks. What is half written stays with
    /// its thread.
    pub fn call_companion(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.stop_listening(cx);
        let s = self.swarm.read(cx);
        if !self.awaits_companion(cx) && !s.world().session(&s.open).is_some_and(|x| x.is_companion()) && !self.box_is_free(cx) {
            let of = key(&self.swarm, &s.open);
            self.leave_files(of.clone());
            let text = self.input.update(cx, |i, cx| i.take_text(cx));
            self.companion.drafts.insert(of, text);
        }
        self.open_companion(window, cx);
        if self.awaits_companion(cx) {
            return;
        }
        if self.swarm.read(cx).voices.is_some() {
            return self.talk_to_companion(window, cx);
        }
        // Just after the start nobody has asked yet who can.
        let asks = self.swarm.update(cx, |s, cx| {
            let n = s.ask_voices();
            s.asked(cx, |api| api.voices(), move |s, got, _| s.got_voices(n, got))
        });
        cx.spawn_in(window, async move |this, cx| {
            asks.await;
            let _ = this.update_in(cx, |a, window, cx| a.talk_to_companion(window, cx));
        })
        .detach();
    }

    fn talk_to_companion(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let up: Vec<_> = self.all.iter().map(|on| on.read(cx)).filter(|s| s.is_up()).filter_map(|s| s.voices.as_ref()?.as_ref().ok()).collect();
        let can = up.iter().any(|v| v.hear.ready) && up.iter().any(|v| v.speak.ready);
        if can && self.mode.is_none() && self.in_companion(cx) && self.swarm.read(cx).example.is_none() && self.input.read(cx).is_empty() {
            self.toggle_voice(window, cx);
        }
    }

    /// Who comes back to a thread finds what was half written there.
    pub fn take_draft(&mut self, cx: &mut Context<Self>) {
        if !self.box_is_free(cx) {
            return;
        }
        let of = key(&self.swarm, &self.swarm.read(cx).open);
        self.find_files(&of);
        if let Some(text) = self.companion.drafts.remove(&of) {
            self.input.update(cx, |i, cx| i.set_text(text, cx));
        }
    }

    /// Above the threads, and while they are folded away: only its picture. Its name and how things are come under the
    /// mouse. What has to be seen without that is at its edge: "?" while something waits for the person, a dot for news.
    pub fn companion_icon(&self, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let (line, needs) = self.companion_line(cx);
        let shown = self.companion_shown(cx);
        let mut tip = vec![self.companion_on(cx).read(cx).world().companion_name().into(), line.into()];
        tip.extend(shown.then(|| if self.look().list && self.is_open(Side::Threads) { "Click to hide the threads" } else { "Click to show the threads" }.into()));
        let at_edge = |d: Div| div().absolute().right(px(-3.)).p(px(2.)).rounded_full().bg(t.panel).child(d);
        row()
            .id("companion")
            .relative()
            .flex_none()
            .size(px(36.))
            .justify_center()
            .rounded(t.round(9.))
            .cursor_pointer()
            .hover(move |s| s.bg(t.hover))
            .when(shown, |d| d.bg(t.pick))
            .child(div().size(px(32.)).child(self.companion.small.clone()))
            .when(needs, |d| d.child(at_edge(sign(&t, world::State::Asks)).top(px(-3.))))
            .when(self.has_news(cx), |d| d.child(at_edge(div().size(px(8.)).rounded_full().bg(t.accent)).bottom(px(-2.))))
            .tooltip(self.tip_below_head(tip))
            // A hand that is not quite still would pull the panel by its head instead.
            .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
            .on_click(cx.listener(|a, _, window, cx| a.icon_clicked(window, cx)))
    }

    /// Its name above its conversation. A double click makes it a field, and under the mouse it says so.
    pub fn companion_title(&self, on: &Entity<Swarm>, size: f32, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let all = row().flex_1().min_w_0();
        if let Some(n) = self.companion.naming.as_ref().filter(|n| n.on == *on) {
            let field = div()
                .id("companion-field")
                .flex_1()
                .min_w_0()
                .max_w(px(240.))
                .mx(px(-5.))
                .px(px(4.))
                .rounded(t.round(5.))
                .bg(t.bg)
                .border_1()
                .border_color(t.accent)
                .text_size(px(size))
                .key_context("Composer")
                .on_action(cx.listener(|a, _: &Send, window, cx| a.keep_name(window, cx)))
                .on_mouse_down_out(cx.listener(|a, _, window, cx| a.end_naming(window, cx)))
                .child(n.field.clone());
            return all.child(field);
        }
        let s = on.read(cx);
        let (name, can) = (s.world().companion_name(), can_name(s));
        let on = on.clone();
        let wide = wide_bold(&t, size, &name, cx) + px(11.); // with what is beside it
        let name = cut(size, name)
            .id("companion-name")
            .max_w(wide)
            .mx(px(-5.))
            .px(px(5.))
            .rounded(t.round(5.))
            .font_weight(FontWeight::BOLD)
            .when(can, |d| d.hover(move |s| s.bg(t.hover)).tooltip(self.tip("Double click to rename")))
            .on_click(cx.listener(move |a, e: &ClickEvent, window, cx| {
                if e.click_count() == 2 {
                    a.ask_name(&on, window, cx);
                }
            }));
        all.child(name)
    }

    fn ask_name(&mut self, on: &Entity<Swarm>, window: &mut Window, cx: &mut Context<Self>) {
        let s = on.read(cx);
        if !can_name(s) {
            return;
        }
        let (name, colors) = (s.world().companion_name(), self.theme.input());
        let field = cx.new(|cx| {
            let mut field = TextInput::new("", colors, cx).one_line().at_most(NAMED);
            field.set_text(name, cx);
            field.choose_all(cx);
            field
        });
        let focus = field.focus_handle(cx);
        window.focus(&focus);
        let left = cx.on_blur(&focus, window, |a, _, cx| {
            a.companion.naming = None;
            cx.notify();
        });
        self.companion.naming = Some(Naming { on: on.clone(), field, _left: left });
        cx.notify();
    }

    fn keep_name(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let Some(n) = &self.companion.naming else { return };
        let (on, name) = (n.on.clone(), n.field.read(cx).text());
        if self.call_companion_so(&on, &name, cx) {
            self.end_naming(window, cx);
        }
    }

    /// Nothing is no name, and is not taken.
    pub fn call_companion_so(&self, on: &Entity<Swarm>, name: &str, cx: &mut Context<Self>) -> bool {
        let name = name.split_whitespace().collect::<Vec<_>>().join(" ");
        if !name.is_empty() && name != on.read(cx).world().companion_name() {
            on.update(cx, |s, cx| s.name_companion(name.clone(), cx)).detach();
        }
        !name.is_empty()
    }

    /// The name from the first start goes to Swarm as soon as that answers, also if the app was closed since.
    pub fn send_name(&mut self, cx: &mut Context<Self>) {
        let (on, name) = (self.all.here().clone(), self.known.named.clone());
        if name.is_empty() || self.companion.calling || !can_name(on.read(cx)) {
            return;
        }
        self.companion.calling = true;
        let asks = on.update(cx, |s, cx| s.name_companion(name.clone(), cx));
        cx.spawn(async move |this, cx| {
            asks.await;
            let lost = on.read_with(cx, |s, _| s.world().companion_name() != name && ["", SILENT, CUT].contains(&s.problem.as_str())).unwrap_or(false);
            if lost {
                cx.background_executor().timer(AGAIN).await;
            }
            let _ = this.update(cx, |a, cx| {
                a.companion.calling = false;
                if !lost {
                    a.known.change(|k| if k.named == name { k.named.clear() });
                }
                a.send_name(cx);
            });
        })
        .detach();
    }

    /// The name stays as it is.
    pub fn end_naming(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.companion.naming = None;
        window.focus(&if self.page == Page::Thread { self.input.focus_handle(cx) } else { self.focus.clone() });
        cx.notify();
    }

    /// In voice mode, above the words. Where something waits for the person there, that has the room.
    pub fn companion_large(&self, cx: &Context<Self>) -> Option<Div> {
        let place = self.spoken.read(cx).place.get().size;
        let free = f32::from(place.height) - ABOVE - WORDS - LINE * (LINES - 1) as f32;
        let side = free.min(f32::from(place.width) * 0.7).min(300.);
        (side >= 90. && self.in_companion(cx) && !self.is_crowded(cx))
            .then(|| row().absolute().top(px(ABOVE)).left_0().w_full().h(px(free)).justify_center().child(div().flex_none().size(px(side)).child(self.companion.large.clone())))
    }

    /// Above its box: why it does nothing by itself now, and what helps.
    pub fn companion_rests(&self, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let s = self.swarm.read(cx);
        if self.awaits_companion(cx) && s.loaded && s.is_up() {
            return Some(row().child(small_words(&t, "Swarm there knows no companion yet. It needs a newer one.")));
        }
        let x = s.world().session(&s.open).filter(|x| x.is_companion())?;
        let (paused, held) = (s.all_paused(), &s.world().held);
        let why = match () {
            _ if x.rests_for().is_some() => return None, // the line below says it
            _ if x.status == "stopped" => "It is stopped, and does nothing by itself until you write to it.".to_string(),
            _ if held.is_empty() => return None,
            _ if paused => "Something happened in its threads. It does not look at that now, because automations are paused.".into(),
            _ => format!("Something happened in its threads. It does not look at that now by itself: {held}."),
        };
        let on = self.swarm.clone();
        let go = (paused && x.status != "stopped").then(|| link(&t, "companion-goes-on", "Let them go on").text_color(t.accent).on_click(cx.listener(move |_, _, _, cx| on.update(cx, |s, cx| s.pause_all(false, cx)))));
        Some(row().gap(px(10.)).child(small_words(&t, why).flex_1().min_w_0()).children(go))
    }

    /// Before anything was said to it.
    pub fn companion_greets(&self, wide: Pixels, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let wide = (wide - px(56.)).max(px(0.));
        let name = Some(s.world().companion_name()).filter(|n| n != world::UNNAMED);
        col()
            .w_full()
            .items_center()
            .gap(px(12.))
            .px(px(28.))
            .py(px(20.))
            .child(div().flex_none().size(px(150.)).child(self.companion.greets.clone()))
            .child(title(&t, name.unwrap_or("Your companion".into())).text_size(px(24.)))
            .map(|d| match self.connects(cx) {
                Some(way) => d.child(way.w(wide.min(px(640.)))),
                None => d
                    .child(body(&t, "Ask me for anything, in any of your projects. I start the work, keep an eye on it, and tell you when something needs you.").w(wide.min(px(460.))).text_center())
                    .children((s.is_unused() && s.example.is_none() && !s.is_resting()).then(|| self.begins_with(cx).w(wide.min(px(460.))))),
            })
            .children(self.safety_later(f32::from(wide.min(px(640.))), cx))
    }

    /// What the person could say first. A click only puts it into the box, so nothing is said that they did not see.
    fn begins_with(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let lines = first_words(&self.swarm.read(cx).world().projects.iter().map(|p| p.name.as_str()).collect::<Vec<_>>());
        col().gap(px(8.)).pt(px(8.)).children(lines.clone().into_iter().enumerate().map(|(i, words)| {
            let shown = if words.ends_with(' ') { format!("{}…", words.trim_end_matches([' ', ',', ':'])) } else { words.clone() };
            let lines = lines.clone();
            chip(&t, ("begin", i), shown).px(px(14.)).py(px(9.)).text_size(px(14.)).line_height(px(20.)).on_click(cx.listener(move |a, _, window, cx| {
                // What they wrote themselves stays.
                let own = a.input.read(cx).text();
                let own = own.trim_end();
                let free = own.is_empty() || lines.iter().any(|l| l.trim_end() == own);
                let text = if free { words.clone() } else { format!("{own}\n{words}") };
                a.start_with(&text, window, cx);
            }))
        }))
    }

    /// Whose a thread is, below the message with which the person took it over, or at the end after they stopped it.
    pub fn whose_line(&self, x: &Session, cx: &Context<Self>) -> Div {
        let t = self.theme;
        row().gap(px(4.)).justify_end().child(small_words(&t, whose(x, &self.swarm.read(cx).world().leader_called())).min_w_0()).children(self.gives_back("give-back", x, cx))
    }

    /// The same at the side, where it is in sight however far the conversation is scrolled.
    pub fn whose_side(&self, x: &Session, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let back = self.gives_back("side-give-back", x, cx).map(|d| d.mx(px(-8.)));
        (x.taken().is_some() || x.is_held()).then(|| col().items_start().pt(px(6.)).child(small(&t, whose(x, &self.swarm.read(cx).world().leader_called())).w_full()).children(back))
    }

    fn gives_back(&self, id: &'static str, x: &Session, cx: &Context<Self>) -> Option<Stateful<Div>> {
        let t = self.theme;
        let thread = x.id.clone();
        let back = link(&t, id, "Give it back").text_color(t.accent).tooltip(self.tip(&format!("Then {} goes on here", self.swarm.read(cx).world().leader_called())));
        self.swarm.read(cx).is_up().then(|| back.on_click(cx.listener(move |a, _, _, cx| a.swarm.update(cx, |s, cx| s.give_back(&thread, cx)))))
    }

    /// In a thread: what the companion wrote there, and not the person.
    pub fn from_companion(&self, text: &str, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let name = self.swarm.read(cx).world().leader_name();
        let text = div().min_w_0().max_w(px(460.)).px(px(BUBBLE)).py(px(10.)).rounded(t.round(14.)).border_1().border_color(t.accent.opacity(0.5)).text_size(px(15.)).line_height(px(23.)).text_color(t.text).child(plain(&t, text.trim().to_string()).kind(Kind::Bubble));
        col().items_end().gap(px(5.)).child(row().gap(px(7.)).child(self.face()).child(small(&t, name).text_color(t.accent))).child(text).into_any_element()
    }
}
