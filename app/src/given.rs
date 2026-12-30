//! Commands that an AI gives the person because it cannot run them itself, such as with sudo: a block above the box to write in
//! that shows all of the command, and one click that runs it in a terminal of their own. Only that click does: nothing here is
//! called by the voice, a key or a text. Opening the terminal is in terminal.rs, and docs/api.md says what Swarm does.

use std::cell::RefCell;
use std::collections::{HashMap, HashSet};
use std::ops::Range;
use std::time::Duration;

use futures::channel::oneshot;
use gpui::prelude::*;
use gpui::{ClickEvent, Context, Div, ElementId, Entity, FontWeight, HighlightStyle, Pixels, ScrollHandle, Stateful, div, px};

use crate::app::App;
use crate::bidi::from_right;
use crate::block::{Copy, frame};
use crate::computers::key;
use crate::kit::*;
use crate::named::PLACE;
use crate::seen::Seen;
use crate::select::{Kind, words};
use crate::soft::soft_ends;
use crate::state::{Swarm, now};
use crate::swarm::{Question, Run};
use crate::terminal::{self, Wrong};
use crate::world::since;

/// So high is a command before it scrolls: half a line says that there is more.
const COMMAND: f32 = 210.;
/// Around it are at most two lines of what it is for, how it stands and the buttons, which are to be in sight too. A line and a half of the command always are.
const AROUND: f32 = 250.;
const LEAST: f32 = 30.;
/// How it ended is shown for so long, if the person does not put it away.
const ENDED: i64 = 10 * 60_000;
/// So long after its terminal opened a command should have begun, here and on a server.
const BEGINS: [Duration; 2] = [Duration::from_secs(6), Duration::from_secs(20)];

/// What came of a click.
enum Try {
    Opens,
    /// With this program, and whether the command should have begun by now.
    Opened(String, bool),
    Wrong(Wrong),
}

#[derive(Default)]
pub struct Given {
    /// By the key of the question, as is the next one.
    tries: HashMap<String, Try>,
    /// Ended, and put away by the person.
    away: HashSet<String>,
    shown: RefCell<Option<Shown>>,
}

/// The command that is in sight, and how far down it is.
struct Shown {
    of: String,
    scroll: ScrollHandle,
}

impl Run {
    /// It began, and is over.
    fn is_over(&self) -> bool {
        matches!(self.state.as_str(), "ended" | "closed" | "killed" | "lost")
    }

    /// How it ended, and whether it worked.
    fn end(&self) -> (String, bool) {
        let unknown = "Nobody knows how far it got.";
        match self.state.as_str() {
            "ended" if self.code == 0 => ("It worked. The AI knows, and goes on.".into(), true),
            "ended" => (format!("It ended with exit code {}, so something went wrong. The AI knows, and goes on.", self.code), false),
            "closed" => (format!("The terminal was closed before it ended. {unknown} The AI was told."), false),
            "killed" => (format!("It was ended from outside. {unknown} The AI was told."), false),
            _ => (format!("Swarm lost the terminal. {unknown} The AI was told."), false),
        }
    }
}

/// These have a place in letters or drawings, but nobody sees them. The command line has the same ones: see cmd/swarm/shown.go.
const BLANKS: [char; 12] = ['\u{115f}', '\u{1160}', '\u{2800}', '\u{3164}', '\u{ffa0}', '\u{fffc}', '\u{13441}', '\u{13442}', '\u{16910}', '\u{1d159}', '\u{1da7f}', '\u{1da80}'];

/// The command as it is shown, and where in it something stands for what nobody could see.
pub fn visible(command: &str) -> (String, Vec<Range<usize>>) {
    let (mut out, mut marks) = (String::new(), vec![]);
    let mut right = false;
    for (i, c) in command.char_indices() {
        // A space at the end of a line can be all that differs, as after "\".
        let last = c == ' ' && command[i..].trim_start_matches(' ').chars().next().is_none_or(|c| c == '\n');
        let blank = BLANKS.contains(&c) || c.is_whitespace() && !c.is_ascii();
        let hidden = blank || c.is_control() || !matches!(c, '\'' | '"' | '\\') && c.escape_debug().len() > 1;
        // Each word that is read from the right is a piece of its own: this sign after it keeps all in the order in which it runs.
        if std::mem::replace(&mut right, from_right(c) && !hidden) && !right && c != '\n' {
            out.push('\u{200e}');
        }
        let from = out.len();
        match c {
            '\n' => out.push(c),
            '\t' => out += "<tab>",
            _ if last => out.push('·'),
            _ if hidden => out += &format!("<U+{:04X}>", c as u32),
            _ => out.push(c),
        }
        if c != '\n' && (last || hidden) {
            marks.push(from..out.len());
        }
    }
    (out, marks)
}

/// Stands below a command with such signs.
pub const HIDDEN: &str = "In red is what you could not see otherwise. An ordinary command has none of that.";

/// Whether something in it is more than a tab or a space at the end of a line.
pub fn is_hidden(text: &str, marks: &[Range<usize>]) -> bool {
    marks.iter().any(|m| text[m.clone()].starts_with("<U+"))
}

impl App {
    /// Those that are shown: what waits and what runs, and for a while how the last one from here ended, or the one that was begun here.
    fn commands<'a>(&'a self, cx: &'a gpui::App) -> Vec<(&'a Entity<Swarm>, &'a Question, &'a Run)> {
        let mut list: Vec<_> = self.all.given(cx).into_iter().filter_map(|(on, q)| Some((on, q, q.run.as_ref()?))).collect();
        let ends = |on: &Entity<Swarm>, q: &Question, r: &Run| r.is_over() && now() - q.ended < ENDED && !self.given.away.contains(&key(on, &q.id));
        let last = list.iter().filter(|(on, q, r)| ends(on, q, r) && self.is_from_here(on, q, cx)).max_by_key(|(_, q, _)| q.ended).map(|(on, q, _)| key(on, &q.id));
        list.retain(|(on, q, r)| {
            let ended = || Some(key(on, &q.id)).is_some_and(|of| Some(&of) == last.as_ref() || Some(&of) == self.questions.open.as_ref());
            q.waits_to_run() || r.state == "running" || ends(on, q, r) && ended()
        });
        list.sort_by_key(|(on, q, r)| (!self.is_from_here(on, q, cx), r.is_over(), q.created));
        list
    }

    /// All of them, above the box or the words of voice mode: one with all that belongs to it, and each other one in a line that opens it.
    pub fn given(&self, width: Pixels, high: Pixels, cx: &Context<Self>) -> Option<Div> {
        let list = if self.inside { self.commands(cx) } else { vec![] };
        let t = self.theme;
        let all = self.in_companion(cx) || self.swarm.read(cx).open.is_empty() || self.is_voiced(cx);
        let clicked = list.iter().position(|(on, q, _)| self.questions.open.as_ref() == Some(&key(on, &q.id)));
        let shown = clicked.or_else(|| list.first().filter(|(on, q, _)| all || self.is_from_here(on, q, cx)).map(|_| 0));
        let lines = list.iter().enumerate().filter(|(i, _)| Some(*i) != shown).map(|(i, (on, q, r))| {
            let of = key(on, &q.id);
            let how = match r.state.as_str() {
                "waits" => "gives you a command",
                "running" => "has a command that runs in a terminal",
                _ => "had a command, which is over",
            };
            panel(&t)
                .id(("given", i))
                .flex_row()
                .items_center()
                .h(px(34.))
                .px(px(12.))
                .gap(px(8.))
                .cursor_pointer()
                .hover(move |s| s.bg(t.hover))
                .child(cut(13.5, format!("{} {how}: {}", self.who_asks(on, q, cx), q.text)))
                .child(small(&t, "Show").flex_none().text_color(t.accent))
                .on_click(cx.listener(move |a, _, _, cx| {
                    a.questions.open = Some(of.clone());
                    cx.notify();
                }))
        });
        if shown.is_none() {
            self.given.shown.take();
        }
        (!list.is_empty()).then(|| col().w(width).gap(px(8.)).children(lines).children(shown.map(|i| self.given_block(list[i], width, high, cx))))
    }

    fn given_block(&self, (on, q, r): (&Entity<Swarm>, &Question, &Run), width: Pixels, high: Pixels, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let of = key(on, &q.id);
        let name = |what: &str| ElementId::Name(format!("given-{what}-{of}").into());
        let (s, there) = (on.read(cx), self.all.there(on, cx));
        let mut shown = self.given.shown.borrow_mut();
        if shown.as_ref().is_none_or(|s| s.of != of) {
            *shown = Some(Shown { of: of.clone(), scroll: ScrollHandle::new() });
        }
        let scroll = shown.as_ref().map(|s| s.scroll.clone()).unwrap_or_default();

        let mut buttons = vec![];
        if !self.is_from_here(on, q, cx) {
            let (to, thread) = (on.clone(), q.thread.clone());
            buttons.push(chip(&t, name("open"), "Open thread").py(px(1.)).text_size(px(12.)).on_click(cx.listener(move |a, _, window, cx| a.open(&to, &thread, window, cx))).into_any_element());
        }
        buttons.push(Copy::new(&t, name("copy"), r.command.clone().into()).into_any_element());

        let (text, marks) = visible(&r.command);
        let hidden = is_hidden(&text, &marks);
        let marks = marks.into_iter().map(|m| (m, HighlightStyle { color: Some(t.err), ..Default::default() })).collect();
        let command = div().id(name("command")).max_h((high - px(AROUND)).clamp(px(LEAST), px(COMMAND))).overflow_y_scroll().track_scroll(&scroll).font_family(MONO).text_size(px(13.)).line_height(px(20.)).text_color(t.text).child(words(text).marks(marks).kind(Kind::Code));
        let say = |text: String| small(&t, text).w_full();

        let tried = self.given.tries.get(&of);
        let opens = matches!(tried, Some(Try::Opens | Try::Opened(_, false)));
        let system = s.world().machine.as_ref().map_or("", |m| m.system.as_str());
        let elsewhere = !system.is_empty() && system != "linux";
        let may = s.is_up() && !elsewhere && cfg!(target_os = "linux");
        // What a person types themselves so that the AI hears of it.
        let by_hand = |why: String| {
            let line = terminal::line(&s.place, &q.id);
            col().gap(px(6.)).child(say(why)).child(
                row().gap(px(8.)).px(px(10.)).py(px(5.)).rounded(t.round(6.)).bg(t.bg).child(div().flex_1().min_w_0().font_family(MONO).text_size(px(12.5)).line_height(px(19.)).child(words(line.clone()).kind(Kind::Code))).child(Copy::new(&t, name("line"), line.into())),
            )
        };
        const HEARS: &str = "type this line in a terminal. Then the AI hears how it went, which it does not if you run a copy of the command:";
        let state = match r.state.as_str() {
            "running" => {
                let (before, after) = match s.is_up() {
                    true => ("Runs on ", format!(" in a terminal since {}. If it asks for something, answer it there. To end it, close that terminal.", since(r.started))),
                    false => ("Began on ", ", which does not answer now, so nobody here knows how it goes.".into()),
                };
                let bold = HighlightStyle { color: Some(t.text), font_weight: Some(FontWeight::BOLD), ..Default::default() };
                let text = words(format!("{before}{there}{after}")).marks(vec![(before.len()..before.len() + there.len(), bold)]);
                row().gap(px(8.)).when(s.is_up(), |d| d.child(busy(&t, name("busy")))).child(div().flex_1().min_w_0().text_size(px(13.)).line_height(px(19.)).text_color(t.faint).child(text))
            }
            "waits" => match tried {
                _ if !s.is_up() => say("That computer does not answer now. This can run once it does.".into()).text_color(t.err),
                _ if elsewhere => say("Swarm can run this for you only on Linux, and that computer has another system. You can run a copy, but the AI does not hear of that: tell it how it went.".into()),
                _ if !may => by_hand(format!("The app opens a terminal only on Linux. To run it, {HEARS}")),
                Some(Try::Opens) => say("Opening a terminal …".into()),
                Some(Try::Opened(with, false)) => say(format!("A terminal was opened with {with}. The command begins there.")),
                Some(Try::Opened(with, true)) => {
                    let asks = if s.place.server.is_some() { " If ssh asks for something there, answer it." } else { "" };
                    by_hand(format!("A terminal was opened with {with}, but the command has not begun.{asks} You can try again, for it runs only once. Or {HEARS}"))
                }
                Some(Try::Wrong(Wrong::Nowhere)) => by_hand(format!("The app found no terminal program on this PC. To run it, {HEARS}")),
                Some(Try::Wrong(Wrong::Failed(why))) => by_hand(format!("No terminal opened. {why} You can try again. Or {HEARS}")),
                None => say("The AI gets what the terminal shows, but not a password that you type at a hidden prompt. If you run a copy yourself, it does not hear of that.".into()),
            },
            _ => {
                let (how, good) = r.end();
                say(how).text_color(if good { t.ok } else { t.err })
            }
        };
        let mut foot: Vec<(&str, Stateful<Div>)> = vec![];
        // What a click on the first of them does, if that runs the command.
        let mut runs = None;
        match r.state.as_str() {
            "waits" => {
                if !elsewhere {
                    let (to, id) = (on.clone(), q.id.clone());
                    let label = if matches!(tried, Some(Try::Wrong(_) | Try::Opened(_, true))) { "Try again" } else { "Run in a terminal" };
                    foot.push((label, button(&t, name("run"), label, true, may && !opens)));
                    runs = (may && !opens).then(|| cx.listener(move |a, _, _, cx| a.run_given(&to, &id, cx)));
                }
                let (to, id, label) = (on.clone(), q.id.clone(), "Don't run it");
                foot.push((label, button(&t, name("no"), label, false, s.is_up()).when(s.is_up(), |d| d.on_click(cx.listener(move |a, e: &ClickEvent, _, cx| {
                    // The second click of a double one would be for the next command.
                    if e.click_count() < 2 {
                        a.answer_question(&to, &id, 2, "", cx);
                    }
                })))));
            }
            // There the line above says where.
            "running" => {}
            _ => {
                let away = of.clone();
                foot.push(("OK", button(&t, name("away"), "OK", false, true).on_click(cx.listener(move |a, _, _, cx| {
                    a.given.away.insert(away.clone());
                    a.questions.open = None;
                    cx.notify();
                }))));
            }
        }
        let foot = (!foot.is_empty()).then(|| {
            // Beside what is clicked, for all above it can be scrolled out of sight.
            let what = if r.is_over() { "Ran on" } else if elsewhere { "For" } else { "Runs on" };
            let (all, gap) = (width - px(26.), px(8.));
            let taken = foot.iter().fold(px(0.), |sum, (label, _)| sum + wide_bold(&t, 14.5, label, cx) + px(38.) + gap);
            let beside = all - taken >= px(PLACE).min(self.named_width(on, what, cx));
            let place = self.named(name("place"), on, what, if beside { all - taken } else { all }, cx);
            let buttons = row().flex_wrap().gap(gap).children(foot.into_iter().map(|(_, b)| {
                let b = b.h(px(34.)).when(!beside, |d| d.px(px(12.)));
                match runs.take() {
                    Some(run) => Seen::new(name("run"), b, run).into_any_element(),
                    None => b.into_any_element(),
                }
            }));
            if beside { buttons.child(place) } else { col().items_start().gap(px(6.)).child(place).child(buttons) }
        });
        let lines = match r.command.trim_end().lines().count() {
            0..=10 => String::new(),
            n => format!(", {n} lines"),
        };
        let inside = col()
            .w(width - px(26.))
            .gap(px(10.))
            .child(div().w_full().text_size(px(15.)).line_height(px(22.)).font_weight(FontWeight::BOLD).text_color(t.text).child(words(q.text.clone())))
            .child(div().relative().w_full().child(command).child(soft_ends(t.card, &scroll)))
            .when(hidden, |d| d.child(say(HIDDEN.into()).text_color(t.err)))
            .child(state)
            .children(self.not_arrived(on, q, cx))
            .children(foot);
        frame(&t, format!("Command from {}{lines}", self.who_asks(on, q, cx).trim_end_matches(',')), buttons, inside).w(width)
    }

    /// The person clicked: their terminal opens, and this begins there.
    fn run_given(&mut self, on: &Entity<Swarm>, id: &str, cx: &mut Context<Self>) {
        let s = on.read(cx);
        let of = key(on, id);
        let opens = matches!(self.given.tries.get(&of), Some(Try::Opens | Try::Opened(_, false)));
        if opens || !s.is_up() || !s.world().question(id).is_some_and(Question::waits_to_run) {
            return;
        }
        let (place, id, begins) = (s.place.clone(), id.to_string(), BEGINS[s.place.server.is_some() as usize]);
        self.given.tries.insert(of.clone(), Try::Opens);
        // It stays in sight until its end was seen, so that no other one comes under the mouse.
        self.questions.open = Some(of.clone());
        cx.notify();
        let (done, opened) = oneshot::channel();
        std::thread::spawn(move || done.send(terminal::open(&place, &id)));
        cx.spawn(async move |this, cx| {
            let Ok(opened) = opened.await else { return };
            let mut set = |to: Try| {
                this.update(cx, |a, cx| {
                    a.given.tries.insert(of.clone(), to);
                    cx.notify();
                })
            };
            let with = match opened {
                Ok(with) => with,
                Err(why) => return drop(set(Try::Wrong(why))),
            };
            if set(Try::Opened(with.clone(), false)).is_ok() {
                cx.background_executor().timer(begins).await;
                let _ = this.update(cx, |a, cx| {
                    a.given.tries.insert(of, Try::Opened(with, true));
                    cx.notify();
                });
            }
        })
        .detach();
    }
}
