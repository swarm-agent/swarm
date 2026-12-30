//! What the person is asked, above the box to write in: the question, two choices, and own words in the box. "What next"
//! is the same block, but waits for nobody. Which question the box answers, or that it holds a message, is decided here
//! alone, in `box_goes`, and the box says it. Who writes a message has the questions there in one line each from then on. One
//! that is over without the person is said in a short line, with the reason. A risky command is no question: those are in permit.rs and look different.

use std::cell::Cell;
use std::collections::HashSet;
use std::time::Instant;

use gpui::prelude::*;
use gpui::{ClickEvent, Context, Div, Entity, Focusable, FontWeight, Pixels, ScrollHandle, Stateful, div, px};

use crate::app::App;
use crate::attached::Attached;
use crate::chat::COMPOSER_MAX;
use crate::computers::key;
use crate::home::Page;
use crate::kit::*;
use crate::leads::asked_about;
use crate::named::PLACE;
use crate::soft::soft_ends;
use crate::state::{Swarm, now};
use crate::swarm::{Message, Question};
use crate::unsent::UNSEEN;

/// So high is the list of those that are in one line each, before it scrolls: half a line says that there are more.
const LINES: f32 = 116.;

/// The two choices are beside each other from this width on.
const SIDE: f32 = 440.;

/// With less room than this for the computer beside the other ways to answer, these go below the choices.
const LEAST: f32 = 140.;

/// How much of the height of the window a picture at a question can take, and how high it is at least and at most.
const PART: f32 = 0.22;
const PICTURE: [f32; 2] = [90., 240.];
/// So much more is in sight of the files: the name below a picture, and the head of the next one, so that nobody misses it.
const BELOW: f32 = 68.;

/// For so long it is said that a question went away without the person, if they do not put that away, and of so many at once.
const GONE: i64 = 24 * 3_600_000;
const SAID: usize = 3;

/// Before the name of the computer at the choices.
const ASKED: &str = "Asked on";

/// Where the person had what is in the box go.
#[derive(Clone, PartialEq)]
enum Aim {
    Message,
    /// The question, by its key.
    Answer(String),
    /// The same, but the person clicked one of its choices while their words were in the box. So these are no answer any more.
    Chosen(String),
}

#[derive(Default)]
pub struct Questions {
    /// The one that the person opened, by its key.
    pub open: Option<String>,
    /// Set by the first letter, so that a question that comes or goes meanwhile changes nothing, or by a click.
    aim: Option<Aim>,
    /// It was a click: then it also stays while the box is empty.
    clicked: bool,
    /// There was something in the box before.
    written: bool,
    /// Since when the box shows that the question of its words is over.
    over: Cell<Option<Instant>>,
    /// In one line each, as the person wrote a message: the conversation where they did, and the question, by their keys.
    aside: HashSet<(String, String)>,
    /// Where the files of the question and of the offer are scrolled to.
    files: [ScrollHandle; 2],
}

/// Where what is in the box goes.
pub enum Goes {
    Message,
    Answer(Entity<Swarm>, String),
    /// The question that was being answered is over, for this reason. So it is a message, and the box says that.
    Over(String),
}

type Asked<'a> = (&'a Entity<Swarm>, &'a Question);

impl Question {
    /// The session that asked.
    fn asker(&self) -> &str {
        self.way.first().map_or(&self.thread, |h| &h.session)
    }

    /// Why nobody can answer it any more.
    fn over(&self) -> String {
        match &self.answer {
            Some(a) if a.by == "person" => format!("You answered it: “{}”.", a.text),
            Some(a) => format!("The {} answered it: “{}”.", if a.by == "orchestrator" { "Orchestrator" } else { "companion" }, a.text),
            None if !self.why.is_empty() => format!("It was taken back: {}.", self.why.trim_end_matches('.')),
            None => "It was taken back by who asked, who gave no reason.".into(),
        }
    }

    /// The person had it, and it is over without their answer.
    fn is_gone(&self) -> bool {
        let without = if self.status == "withdrawn" { true } else { self.answer.as_ref().is_some_and(|a| a.by != "person") };
        without && !self.offer && self.run.is_none() && self.way.last().is_some_and(|h| h.who == "person")
    }
}

impl App {
    /// Those that the person can answer now, those of the open conversation first. An offer is only there. A command to run is no
    /// question, and nothing in the box answers it: see given.rs.
    pub(crate) fn asked<'a>(&'a self, cx: &'a gpui::App) -> Vec<Asked<'a>> {
        let sending = self.swarm.read(cx).sending.is_some();
        let mut list = self.all.questions(cx);
        // What the person just wrote there takes an offer back.
        list.retain(|(on, q)| q.run.is_none() && (!q.offer || self.is_from_here(on, q, cx) && !sending));
        list.sort_by_key(|(on, q)| (!self.is_from_here(on, q, cx), q.offer));
        list
    }

    /// Who asks is who the person talks with in the open conversation.
    pub fn is_from_here(&self, on: &Entity<Swarm>, q: &Question, cx: &gpui::App) -> bool {
        let open = &self.swarm.read(cx).open;
        *on == self.swarm && !open.is_empty() && (q.thread == *open || q.asker() == open)
    }

    /// The one that is shown with its choices: the one that was clicked, one from here, or where all threads come together
    /// the first one.
    fn shown_question<'a>(&self, asked: &[Asked<'a>], cx: &gpui::App) -> Option<Asked<'a>> {
        let list = || asked.iter().copied().filter(|(_, q)| !q.offer);
        let here = self.conversation(cx);
        let clicked = list().find(|(on, q)| self.questions.open.as_ref() == Some(&key(on, &q.id)));
        clicked.or_else(|| list().find(|(on, q)| self.belongs(on, q, cx) && !self.questions.aside.contains(&(here.clone(), key(on, &q.id)))))
    }

    /// The open one, by its key.
    fn conversation(&self, cx: &gpui::App) -> String {
        key(&self.swarm, &self.swarm.read(cx).open)
    }

    /// Whether a question is shown with its choices in the open conversation: one from here, and where all threads come together each.
    fn belongs(&self, on: &Entity<Swarm>, q: &Question, cx: &gpui::App) -> bool {
        self.in_companion(cx) || self.swarm.read(cx).open.is_empty() || self.is_from_here(on, q, cx)
    }

    /// The person wrote a message here and answered nothing. So the questions are out of the way, and the box is for messages until
    /// they open one or a new one comes. In voice mode they are asked aloud, and stay.
    pub fn wrote_message(&mut self, cx: &mut Context<Self>) {
        let here = self.conversation(cx);
        (self.questions.aim, self.questions.clicked) = (None, false);
        if self.is_voiced(cx) || self.swarm.read(cx).open.is_empty() {
            return;
        }
        self.questions.open = None;
        let aside: Vec<_> = self.asked(cx).iter().filter(|(on, q)| !q.offer && self.belongs(on, q, cx)).map(|(on, q)| (here.clone(), key(on, &q.id))).collect();
        self.questions.aside.extend(aside);
        self.know_gone(cx);
    }

    /// What is written answers a question where that was asked. Everywhere else it is a message, until the person says
    /// otherwise: they may just want to begin something.
    pub fn box_goes(&self, cx: &gpui::App) -> Goes {
        if self.page != Page::Thread || !self.inside || self.mode.as_ref().is_some_and(|m| m.is_in(&self.swarm, &self.swarm.read(cx).open)) {
            return Goes::Message;
        }
        let asked = self.asked(cx);
        match &self.questions.aim {
            Some(Aim::Message) => return Goes::Message,
            Some(aim @ (Aim::Answer(of) | Aim::Chosen(of))) => {
                if let Some((on, q)) = asked.iter().find(|(on, q)| key(on, &q.id) == *of) {
                    // A click that did not arrive makes the words no answer again.
                    return if matches!(aim, Aim::Chosen(_)) { Goes::Message } else { Goes::Answer((*on).clone(), q.id.clone()) };
                }
                if !self.input.read(cx).is_empty() {
                    let is = |on: &&Entity<Swarm>| on.read(cx).world().questions.iter().flatten().find(|q| key(on, &q.id) == *of).cloned();
                    return Goes::Over(match self.all.iter().find_map(|on| is(&on)) {
                        Some(q) if q.is_theirs() => match self.all.iter().find_map(|on| on.read(cx).answers.get(&q.id)) {
                            Some(r) => format!("You answered it: “{}”.", r.said),
                            None => "Its computer does not answer now.".into(),
                        },
                        Some(q) => q.over(),
                        None => "It is not there any more.".into(),
                    });
                }
            }
            None => {}
        }
        match self.shown_question(&asked, cx) {
            Some((on, q)) if self.is_from_here(on, q, cx) => Goes::Answer(on.clone(), q.id.clone()),
            _ => Goes::Message,
        }
    }

    /// The box is different.
    pub fn box_typed(&mut self, cx: &mut Context<Self>) {
        let written = !self.input.read(cx).is_empty();
        let first = !std::mem::replace(&mut self.questions.written, written) && written;
        if self.box_is_free(cx) {
            if !self.questions.clicked {
                self.questions.aim = None;
            }
            return;
        }
        // One that was over before the first letter was never meant.
        if first && matches!(self.box_goes(cx), Goes::Over(_)) {
            (self.questions.aim, self.questions.clicked) = (None, false);
        }
        if self.questions.aim.is_none() {
            self.questions.aim = Some(match self.box_goes(cx) {
                Goes::Answer(on, id) => Aim::Answer(key(&on, &id)),
                _ => Aim::Message,
            });
        }
    }

    /// What comes into the box now was a message, and stays one.
    pub fn box_has_message(&mut self, cx: &mut Context<Self>) {
        if self.input.read(cx).is_empty() {
            (self.questions.aim, self.questions.clicked) = (Some(Aim::Message), false);
        }
    }

    /// Another conversation is open. What is half written answers nothing there.
    pub fn box_moved(&mut self, cx: &mut Context<Self>) {
        let written = !self.input.read(cx).is_empty();
        let aim = (!self.box_is_free(cx)).then_some(Aim::Message);
        self.questions = Questions { aim, written, aside: std::mem::take(&mut self.questions.aside), ..Questions::default() };
    }

    /// The question of these words was over only just now, so whoever sends them can still mean it. The box says what they are now.
    pub fn was_just_over(&self, cx: &gpui::App) -> bool {
        matches!(self.questions.aim, Some(Aim::Answer(_))) && matches!(self.box_goes(cx), Goes::Over(_)) && self.questions.over.get().is_none_or(|at| at.elapsed() < UNSEEN)
    }

    fn aim_box(&mut self, aim: Aim, window: &mut gpui::Window, cx: &mut Context<Self>) {
        if let Aim::Answer(of) = &aim {
            self.questions.open = Some(of.clone());
        }
        (self.questions.aim, self.questions.clicked) = (Some(aim), true);
        window.focus(&self.input.focus_handle(cx));
        cx.notify();
    }

    /// Where it was asked, with its choices.
    pub fn open_question(&mut self, on: &Entity<Swarm>, q: &Question, window: &mut gpui::Window, cx: &mut Context<Self>) {
        self.open(on, if q.thread.is_empty() { q.asker() } else { &q.thread }, window, cx);
        self.questions.open = Some(key(on, &q.id));
        cx.notify();
    }

    /// Own words.
    pub fn send_answer(&mut self, on: &Entity<Swarm>, id: &str, cx: &mut Context<Self>) {
        if !on.read(cx).is_up() || self.input.read(cx).text().trim().is_empty() {
            return;
        }
        self.stop_listening(cx);
        let words = self.input.update(cx, |i, cx| i.take_text(cx));
        self.answer_question(on, id, 0, &words, cx);
    }

    pub fn answer_question(&mut self, on: &Entity<Swarm>, id: &str, choice: usize, words: &str, cx: &mut Context<Self>) {
        let of = key(on, id);
        if self.questions.open.as_ref() == Some(&of) {
            self.questions.open = None;
        }
        // What is half written stays when a choice is clicked. It is no answer any more, and the box says so.
        if self.input.read(cx).is_empty() {
            (self.questions.aim, self.questions.clicked) = (None, false);
        } else if self.questions.aim == Some(Aim::Answer(of.clone())) {
            self.questions.aim = Some(Aim::Chosen(of));
        }
        // Who answers one gets the next, also after a message.
        let here = self.conversation(cx);
        self.questions.aside.retain(|(there, _)| *there != here);
        on.update(cx, |s, cx| s.answer_question(id, choice, words, cx));
        cx.notify();
    }

    /// In the empty box.
    pub fn answer_hint(&self, cx: &gpui::App) -> Option<String> {
        match self.box_goes(cx) {
            Goes::Answer(..) => Some("Your answer, in your own words".into()),
            _ if !self.inside || self.swarm.read(cx).example.is_some() => None,
            _ => self.asked(cx).iter().any(|(_, q)| q.offer).then(|| "Or say what you want next".into()),
        }
    }

    /// At the top of the box, while there is a question that it could answer.
    pub fn goes_line(&self, goes: &Goes, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let line = |text: String| row().w_full().min_w_0().px(px(7.)).gap(px(8.)).child(cut(13., text));
        let message = |label: &'static str| link(&t, "as-message", label).text_color(t.accent).on_click(cx.listener(|a, _, window, cx| a.aim_box(Aim::Message, window, cx)));
        self.questions.over.set(matches!(goes, Goes::Over(_)).then(|| self.questions.over.get().unwrap_or_else(Instant::now)));
        match goes {
            Goes::Answer(on, id) => {
                let q = on.read(cx).world().question(id)?;
                Some(line(format!("Answers: {}", q.text)).text_color(t.accent).child(message("Write a message instead")))
            }
            Goes::Over(why) => Some(small(&t, format!("{why} What you wrote is a message now, not an answer.")).text_color(t.accent).w_full().min_w_0().px(px(7.))),
            Goes::Message => {
                let shown = !self.is_voiced(cx) && self.shown_question(&self.asked(cx), cx).is_some();
                shown.then(|| line("A message, not an answer".into()).text_color(t.faint))
            }
        }
    }

    /// Who asks: the thread, with the agent if it is one.
    pub fn who_asks(&self, on: &Entity<Swarm>, q: &Question, cx: &Context<Self>) -> String {
        let w = on.read(cx).world();
        let thread = w.session(&q.thread).map(|x| if x.is_companion() { w.companion_name() } else { x.name() }).unwrap_or_else(|| q.title.clone());
        let agent = q.way.first().filter(|h| h.who == "agent" && h.session != q.thread).map(|h| format!(", the agent “{}”,", h.title)).unwrap_or_default();
        format!("{thread}{agent}")
    }

    /// All that is asked, above the box: one with its choices, and each other one in a line that opens it.
    pub fn questions(&self, width: Pixels, cx: &Context<Self>) -> Option<Div> {
        if !self.inside {
            return None;
        }
        let t = self.theme;
        let width = width.min(px(COMPOSER_MAX));
        let asked = self.asked(cx);
        let shown = self.shown_question(&asked, cx);
        let others: Vec<_> = asked.iter().copied().filter(|(on, q)| !q.offer && shown.is_none_or(|(o, s)| (o, &s.id) != (*on, &q.id))).collect();
        let offer = asked.iter().copied().find(|(_, q)| q.offer);
        let late = self.late_answers(cx);
        let gone = self.gone_lines(cx);
        let away = self.unreachable_lines(cx);
        let old: Vec<_> = if self.in_companion(cx) { self.all.without_questions(cx) } else { vec![] };
        if asked.is_empty() && late.is_empty() && gone.is_none() && away.is_empty() && old.is_empty() {
            return None;
        }
        let mixed = self.all.is_mixed(cx);
        let list = others.iter().enumerate().map(|(i, (on, q))| {
            let who = self.who_asks(on, q, cx);
            let of = key(on, &q.id);
            row()
                .id(("asked", i))
                .flex_none()
                .h(px(32.))
                .px(px(12.))
                .gap(px(8.))
                .cursor_pointer()
                .hover(move |s| s.bg(t.hover))
                .when(i > 0, |d| d.border_t_1().border_color(t.line))
                .child(div().flex_none().text_size(px(13.)).font_weight(FontWeight::BOLD).text_color(t.accent).child("?"))
                .child(cut(13.5, format!("{who} asks: {}", q.text)))
                .map(|d| match mixed {
                    true if width >= px(SIDE) => d.child(self.named(("asked-place", i), on, "on", width * 0.3, cx)),
                    true => d.tooltip(self.tip(&format!("Asked on {}", on.read(cx).place.server.as_deref().unwrap_or("this PC")))),
                    false => d,
                })
                .when(q.waits, |d| d.child(small(&t, if width >= px(SIDE) { "Waits for you" } else { "Waits" }).flex_none()))
                .child(small(&t, "Answer").flex_none().text_color(t.accent))
                .on_click(cx.listener(move |a, _, _, cx| {
                    a.questions.open = Some(of.clone());
                    cx.notify();
                }))
        });
        let names = old.iter().map(|on| self.all.there(on, cx)).collect::<Vec<_>>().join(", ");
        Some(
            col()
                .w_full()
                .min_w_0()
                .gap(px(8.))
                .children((!old.is_empty()).then(|| small(&t, format!("Questions of {names} cannot be shown: Swarm there has to be newer."))))
                .children(away)
                .children(gone)
                .children(late)
                .when(!others.is_empty(), |d| {
                    let here = others.iter().filter(|(on, q)| self.belongs(on, q, cx)).count();
                    let n = match (shown, others.len() - here) {
                        (Some(_), _) => format!("{} open", count(others.len(), "more question")),
                        (None, 0) => format!("{} open", count(here, "question")),
                        (None, n) if here == 0 => format!("{} in other threads", count(n, "question")),
                        (None, n) => format!("{} open, and {n} in other threads", count(here, "question")),
                    };
                    d.child(small(&t, n)).child(panel(&t).overflow_hidden().child(div().id("asked-all").flex().flex_col().max_h(px(LINES)).overflow_y_scroll().children(list)))
                })
                .children(shown.map(|(on, q)| self.question(on, q, width, cx)))
                .children(offer.map(|(on, q)| self.question(on, q, width, cx))),
        )
    }

    fn question(&self, on: &Entity<Swarm>, q: &Question, width: Pixels, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let who = self.who_asks(on, q, cx);
        let of = key(on, &q.id);
        let name = |what: &str| gpui::ElementId::Name(format!("{what}-{of}").into());
        let here = self.is_from_here(on, q, cx);
        let head = match q.offer {
            true => row().child(small(&t, "What next?").font_weight(FontWeight::BOLD)),
            false => {
                let (to, thread) = (on.clone(), q.thread.clone());
                let from = div().id(name("from")).min_w_0().max_w(width * 0.45).truncate().text_size(px(13.)).font_weight(FontWeight::BOLD).child(who);
                let from = from.when(!here, |d| d.cursor_pointer().hover(move |s| s.text_color(t.accent)).on_click(cx.listener(move |a, _, window, cx| a.open(&to, &thread, window, cx))));
                row().gap(px(6.)).child(div().flex_none().text_size(px(13.)).font_weight(FontWeight::BOLD).text_color(t.accent).child("?")).child(from).child(small(&t, "asks").flex_1().min_w_0().truncate()).child(small(&t, if q.waits { "Waits for your answer" } else { "Goes on meanwhile" }).flex_none())
            }
        };
        let choice = |i: usize, text: &String| {
            let (on, id) = (on.clone(), q.id.clone());
            col()
                .id(name(if i == 0 { "first" } else { "second" }))
                .flex_1()
                .min_w_0()
                .px(px(12.))
                .py(px(8.))
                .rounded(t.round(8.))
                .bg(t.fill)
                .border_1()
                .border_color(t.frame)
                .cursor_pointer()
                .hover(move |s| s.bg(t.hover).border_color(t.strong))
                .text_size(px(14.))
                .line_height(px(20.))
                .child(div().w_full().min_w_0().child(text.clone()))
                .when(i == 0 && !q.offer, |d| d.child(small(&t, "Recommended").text_size(px(12.)).line_height(px(16.))))
                // The second click of a double one would answer the next question, which is there by then.
                .on_click(cx.listener(move |a, e: &ClickEvent, _, cx| {
                    if e.click_count() < 2 {
                        a.answer_question(&on, &id, i + 1, "", cx);
                    }
                }))
        };
        let answers = matches!(self.box_goes(cx), Goes::Answer(o, id) if o == *on && id == q.id);
        let id = q.id.clone();
        // With more than one computer, the one that asks stands right above the choices, and the other ways to answer beside it if there is room.
        let named = !q.offer && self.all.is_mixed(cx);
        let (inner, gap) = (width - px(30.), px(12.));
        let whole = self.named_width(on, ASKED, cx);
        let left = |said: &str| inner - gap - wide(&t, 13., said, cx);
        let fits = |long: &'static str, short: &'static str| if !named || left(long) >= whole.min(px(PLACE)) { long } else { short };
        // In voice mode it is said, see asked.rs.
        let said = if self.is_voiced(cx) {
            fits("Or say your answer.", "Or say it.")
        } else if answers {
            fits("Or write your own answer below.", "Or write below.")
        } else {
            fits("Answer in your own words", "Own words")
        };
        let beside = named && left(said) >= whole.min(px(LEAST));
        let foot = match q.offer {
            true => {
                let on = on.clone();
                let away = link(&t, name("away"), "Not now").on_click(cx.listener(move |_, _, _, cx| on.update(cx, |s, cx| s.put_away(&id, cx))));
                row().gap(px(8.)).child(small(&t, "Or write what you want.").flex_1()).child(away)
            }
            false if answers || self.is_voiced(cx) => row().child(small(&t, said)),
            false => {
                let to = of.clone();
                row().when(!beside, |d| d.ml(px(-8.))).child(link(&t, name("own"), said).when(beside, |d| d.px(px(0.)).py(px(0.))).text_color(t.accent).on_click(cx.listener(move |a, _, window, cx| a.aim_box(Aim::Answer(to.clone()), window, cx))))
            }
        };
        let place = named.then(|| self.named(name("place"), on, ASKED, if beside { left(said) } else { inner }, cx));
        let (above, below) = if beside { (Some(row().justify_between().children(place).child(foot.flex_none())), None) } else { (place.map(|p| row().child(p)), Some(foot)) };
        panel(&t)
            // Not all there is: then its text is measured first as if it had no room, and the block gets as high as that.
            .w(width)
            .px(px(14.))
            .py(px(12.))
            .gap(px(9.))
            .child(head)
            .child(div().w_full().min_w_0().text_size(px(15.)).line_height(px(22.)).font_weight(FontWeight::BOLD).child(plain(&t, q.text.clone())))
            .children(self.files_of(on, q, inner, cx))
            .children(above)
            .child(div().flex().gap(px(8.)).when(width < px(SIDE), |d| d.flex_col()).children(q.choices.iter().take(2).enumerate().map(|(i, c)| choice(i, c))))
            .children(self.not_arrived(on, q, cx))
            .children(below)
    }

    /// What there is to look at before one answers. However much it is, it takes no more than a part of the window, and scrolls.
    fn files_of(&self, on: &Entity<Swarm>, q: &Question, inner: Pixels, cx: &gpui::App) -> Option<Div> {
        if q.files.is_empty() {
            return None;
        }
        let t = self.theme;
        let (inner, gap) = (f32::from(inner), 10.);
        let high = (self.reader.high * PART).clamp(PICTURE[0], PICTURE[1]);
        let wide = if q.files.len() > 1 && inner >= SIDE { ((inner - gap) / 2.).floor() } else { inner };
        let of = key(on, &q.id);
        let scroll = &self.questions.files[q.offer as usize];
        // Only the companion of this PC can name one on another computer, and not who asked through it.
        let own = on == self.all.here() && q.way.first().is_some_and(|h| h.who == "companion");
        let others = if own { self.all.called(cx) } else { vec![] };
        let files = q.files.iter().enumerate().map(|(i, path)| {
            let (on, path) = &asked_about(path, on, &others);
            let name = path.rsplit('/').next().unwrap_or(path);
            div().flex_none().w(px(wide)).child(Attached::new(&t, ("file", i), on.clone(), name, path).within(wide, high))
        });
        let list = div().id(gpui::ElementId::Name(format!("files-{of}").into())).w(px(inner)).max_h(px(high + BELOW)).overflow_y_scroll().track_scroll(scroll);
        Some(div().relative().child(list.child(div().flex().flex_wrap().items_start().gap(px(gap)).children(files))).child(soft_ends(t.card, scroll)))
    }

    /// The person's answer to it that Swarm did not confirm.
    pub fn not_arrived(&self, on: &Entity<Swarm>, q: &Question, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        on.read(cx).answers.get(&q.id).filter(|r| !r.wrong.is_empty()).map(|r| {
            let (on, id) = (on.clone(), q.id.clone());
            let name = gpui::ElementId::Name(format!("again-{}", key(&on, &id)).into());
            let again = link(&t, name, "Send it again").text_color(t.accent).on_click(cx.listener(move |_, _, _, cx| on.update(cx, |s, cx| s.answer_again(&id, cx))));
            row().items_start().gap(px(8.)).child(small(&t, format!("Your answer “{}” may not have arrived. {}", r.said, r.wrong)).text_color(t.err).flex_1().min_w_0()).child(again)
        })
    }

    /// What the person answered to a question that was over by then. Nothing of it is lost in silence.
    fn late_answers(&self, cx: &Context<Self>) -> Vec<Stateful<Div>> {
        let t = self.theme;
        let mut list = vec![];
        for on in self.all.iter() {
            let s = on.read(cx);
            for (id, r) in s.answers.iter().filter(|(_, r)| !r.wrong.is_empty()) {
                let Some(q) = s.world().question(id).filter(|q| !q.is_theirs()) else { continue };
                // It had arrived, and only Swarm's word of that was lost.
                if q.answer.as_ref().is_some_and(|a| a.by == "person" && a.text == r.said) {
                    continue;
                }
                let (to, of) = (on.clone(), id.clone());
                let known = link(&t, ("late", list.len()), "OK").on_click(cx.listener(move |_, _, _, cx| {
                    to.update(cx, |s, cx| {
                        s.answers.remove(&of);
                        cx.notify();
                    })
                }));
                let text = format!("Your answer “{}” to “{}” came too late. {}", r.said, q.text, q.over());
                list.push(row().id(gpui::ElementId::Name(format!("late-{}", key(on, id)).into())).items_start().gap(px(8.)).child(small(&t, text).flex_1().min_w_0()).child(known));
            }
        }
        list
    }

    /// Those that went away without the person, the last one first, where they were asked and where all threads come together.
    fn gone<'a>(&'a self, cx: &'a gpui::App) -> Vec<Asked<'a>> {
        let mut list = vec![];
        // The box says it of the one that its words were for.
        let said = match (&self.questions.aim, self.box_goes(cx)) {
            (Some(Aim::Answer(of)), Goes::Over(_)) => of.as_str(),
            _ => "",
        };
        for on in self.all.iter() {
            let s = on.read(cx);
            let new = |q: &&Question| q.is_gone() && key(on, &q.id) != said && now() - q.ended < GONE && !s.answers.contains_key(&q.id) && !self.known.gone.contains(&q.id);
            list.extend(s.world().questions.iter().flatten().filter(new).filter(|q| self.belongs(on, q, cx)).map(|q| (on, q)));
        }
        list.sort_by_key(|(_, q)| -q.ended);
        // A Swarm can be in the list twice.
        let mut seen = HashSet::new();
        list.retain(|(_, q)| seen.insert(&q.id));
        list
    }

    /// The person has seen those.
    fn know_gone(&mut self, cx: &mut Context<Self>) {
        let ids: Vec<_> = self.gone(cx).iter().map(|(_, q)| q.id.clone()).collect();
        if !ids.is_empty() {
            self.known.change(|k| {
                k.gone.extend(ids.iter().filter(|id| !k.gone.contains(id)).cloned().collect::<Vec<_>>());
                k.gone.drain(..k.gone.len().saturating_sub(200));
            });
            cx.notify();
        }
    }

    fn gone_lines(&self, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let list = self.gone(cx);
        let more = list.len().saturating_sub(SAID);
        let lines = list.iter().take(SAID).map(|(on, q)| small(&t, format!("{} no longer asks “{}” {}", self.who_asks(on, q, cx), q.text, q.over())));
        let lines = col().flex_1().min_w_0().gap(px(4.)).children(lines).children((more > 0).then(|| small(&t, format!("And {}.", count(more, "more question")))));
        let known = link(&t, "gone", "OK").on_click(cx.listener(|a, _, _, cx| a.know_gone(cx)));
        (!list.is_empty()).then(|| row().items_start().gap(px(8.)).child(lines).child(known))
    }

    /// Those of a computer that does not answer now are not lost.
    fn unreachable_lines(&self, cx: &Context<Self>) -> Vec<Div> {
        let line = |(on, list): (&Entity<Swarm>, Vec<&Question>)| {
            let n = list.iter().filter(|q| self.belongs(on, q, cx)).count();
            (n > 0).then(|| small(&self.theme, format!("{} on {} still open. You can answer once it is connected again.", count(n, "question"), if n == 1 { format!("{} is", self.all.there(on, cx)) } else { format!("{} are", self.all.there(on, cx)) })))
        };
        self.all.questions_away(cx).into_iter().filter_map(line).collect()
    }

    /// Above a message that is the answer to a question: which one, and whose answer, if it is not the person's.
    pub fn answers_line(&self, m: &Message, cx: &Context<Self>) -> Option<Div> {
        let q = self.swarm.read(cx).world().question(&m.answers)?;
        let by = if q.answer.as_ref().is_some_and(|a| a.by == "orchestrator") { "The Orchestrator's answer to" } else { "Answer to" };
        Some(small_words(&self.theme, format!("{by}: {}", q.text)).max_w(px(460.)))
    }
}
