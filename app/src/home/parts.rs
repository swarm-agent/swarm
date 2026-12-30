//! The small parts of the main screen.

use std::cell::{Cell, RefCell};
use std::rc::Rc;

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, Entity, FontWeight, Pixels, ScrollHandle, SharedString, Size, Stateful, canvas, div, px, relative};

use super::Page;
use super::does::Open;
use super::sides::Side;
use crate::app::App;
use crate::chat::COMPOSER_MAX;
use crate::computers::key;
use crate::kit::*;
use crate::soft::soft_ends;
use crate::state::{Swarm, now};
use crate::swarm::{Session, Usage};
use crate::world::{State, UNNAMED, World, clock, dollars};

/// So high is what says above the middle what is open.
pub const HEAD: f32 = 52.;
/// So much of the conversation is in sight, whatever waits above the box to write in.
pub const TALK: f32 = 64.;

/// A dot says that an agent works; the others have a sign, so nothing is told by color
/// alone.
pub fn sign(t: &Theme, s: State) -> Div {
    let d = row().flex_none().size(px(14.)).justify_center().text_size(px(12.)).font_weight(FontWeight::BOLD);
    match s {
        State::Asks => d.rounded_full().bg(t.accent).text_color(t.on_accent).text_size(px(10.)).child("?"),
        State::Working => d.child(div().size(px(8.)).rounded_full().bg(t.accent)),
        State::Done => d.text_color(t.ok).child("✓"),
        State::Failed => d.text_color(t.err).child("!"),
        State::Waiting => d.text_color(t.accent).child("?"),
        State::Stopped => d.text_color(t.faint).child("–"),
    }
}

pub fn stat(t: &Theme, label: impl Into<SharedString>, value: impl Into<SharedString>, about: impl Into<SharedString>) -> Div {
    col().gap(px(2.)).child(small(t, label)).child(div().text_size(px(24.)).line_height(px(30.)).font_weight(FontWeight::BOLD).child(value.into())).child(small(t, about))
}

pub fn heading(t: &Theme, text: impl Into<SharedString>) -> Div {
    small(t, text).font_weight(FontWeight::BOLD)
}

/// What is above the box to write in.
#[derive(Default)]
pub struct Above {
    scroll: ScrollHandle,
    /// The height that this and the box left for all else in the last frame, if all of this is shown.
    pub left: Rc<Cell<Option<Pixels>>>,
    /// The height that there was for this, with the box as high as it was.
    room: Rc<Cell<Option<Pixels>>>,
    /// The commands that were first here.
    first: RefCell<String>,
}

/// A few words under the mouse.
pub struct Tip(pub Theme, pub Vec<SharedString>);

impl Render for Tip {
    fn render(&mut self, _: &mut gpui::Window, cx: &mut Context<Self>) -> impl IntoElement {
        if cx.try_global::<Open>().is_some_and(|o| o.0) {
            return div();
        }
        let t = self.0;
        let lines = self.1.iter().enumerate().map(|(i, l)| div().text_color(if i == 0 { t.text } else { t.muted }).child(l.clone()));
        // In numbers if one wraps: else GPUI gives it the height of one line.
        let wraps = self.1.iter().any(|l| l.chars().count() > 40);
        col().map(|d| if wraps { d.w(px(320.)) } else { d.max_w(px(320.)) }).px(px(12.)).py(px(8.)).rounded(t.round(8.)).bg(t.card).border_1().border_color(t.strong).font_family(t.font()).text_size(px(13.)).line_height(px(19.)).children(lines)
    }
}

/// A hover text so far to the right of the mouse, and so far below it.
struct Beside(Pixels, Pixels, Entity<Tip>);

impl Render for Beside {
    fn render(&mut self, _: &mut gpui::Window, _: &mut Context<Self>) -> impl IntoElement {
        // Inside, as GPUI does not move the outermost one.
        div().pl(self.0 + px(4.)).child(div().relative().top(self.1).child(self.2.clone()))
    }
}

impl Usage {
    /// What it cost, and who pays for it.
    pub fn cost(&self) -> (String, &'static str) {
        let about = match () {
            _ if self.unpriced > 0 => "some prices are not known",
            _ if self.cost_nanos == 0 => "nothing used yet",
            _ if self.plan_nanos == self.cost_nanos => "covered by your plan",
            _ if self.plan_nanos == 0 => "on your bill",
            _ => "partly covered by your plan",
        };
        (dollars(self.cost_nanos), about)
    }
}

impl World {
    pub fn finished_today(&self) -> usize {
        self.finished_since(clock(now()).1)
    }
}

impl App {
    /// For `tooltip`: these words.
    pub fn tip(&self, words: &str) -> impl Fn(&mut gpui::Window, &mut gpui::App) -> gpui::AnyView + use<> {
        let (t, words) = (self.theme, SharedString::from(words.to_string()));
        move |_, cx| cx.new(|_| Tip(t, vec![words.clone()])).into()
    }

    /// The same for something at the left: beside that side, so that it covers no line and no button there.
    pub fn tip_beside(&self, lines: Vec<SharedString>) -> impl Fn(&mut gpui::Window, &mut gpui::App) -> gpui::AnyView + use<> {
        self.tip_beside_at(None, lines)
    }

    /// The same for the companion's picture: below the head of the page too, so that its title can be read.
    pub fn tip_below_head(&self, lines: Vec<SharedString>) -> impl Fn(&mut gpui::Window, &mut gpui::App) -> gpui::AnyView + use<> {
        self.tip_beside_at(Some(px(46.)), lines)
    }

    fn tip_beside_at(&self, top: Option<Pixels>, lines: Vec<SharedString>) -> impl Fn(&mut gpui::Window, &mut gpui::App) -> gpui::AnyView + use<> {
        let (t, edge) = (self.theme, self.is_left(Side::Threads).then(|| px(self.width(Side::Threads))));
        move |window, cx| {
            let mouse = window.mouse_position();
            let away = edge.map_or(px(0.), |x| (x - mouse.x).max(px(0.)));
            let down = top.filter(|_| edge.is_some()).map_or(px(0.), |y| y - mouse.y);
            let tip = cx.new(|_| Tip(t, lines.clone()));
            cx.new(|_| Beside(away, down, tip)).into()
        }
    }

    pub fn name(&self) -> Div {
        row().h(px(30.)).px(px(6.)).gap(px(9.)).child(mark(&self.theme, 20.)).child(div().text_size(px(16.)).font_weight(FontWeight::BOLD).child("Swarm"))
    }

    /// Says quietly that something is not on this PC.
    pub fn tag(&self, on: &Entity<Swarm>, cx: &Context<Self>) -> Option<Div> {
        self.all.label(on, cx).map(|name| small(&self.theme, name).text_size(px(12.)).flex_none().max_w(px(110.)).truncate())
    }

    /// With a thread that the companion began: its name, until the person takes the thread over. It is as wide as that
    /// needs, and gets narrower where there is less room.
    pub fn led(&self, i: usize, on: &Entity<Swarm>, x: &Session, cx: &Context<Self>) -> Option<Stateful<Div>> {
        let t = self.theme;
        let w = on.read(cx).world();
        x.is_companions().then(|| {
            let name = w.leader_name();
            let wide = wide(&t, 12., &name, cx) + px(15. + 5. + 2. * 6.);
            let tip = if name == UNNAMED { "Your companion began this".to_string() } else { format!("{name} began this") };
            row().id(("led", i)).h(px(19.)).w(wide).min_w(px(44.)).flex_shrink().px(px(6.)).gap(px(5.)).rounded(t.round(6.)).bg(t.accent.opacity(0.13)).text_color(t.accent).child(self.face()).child(cut(12., name)).tooltip(self.tip(&tip))
        })
    }

    pub fn line(&self, id: (&'static str, usize), on: &Entity<Swarm>, session: &Session, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let open = self.page == Page::Thread && self.swarm == *on && on.read(cx).open == session.id;
        let (on, to) = (on.clone(), session.id.clone());
        self.with_does(row(), &on, &to, cx)
            .id(id)
            .w_full()
            .px(px(10.))
            .py(px(7.))
            .gap(px(10.))
            .rounded(t.round(8.))
            .cursor_pointer()
            .hover(move |s| s.bg(t.hover))
            .when(open, |d| d.bg(t.pick))
            .on_click(cx.listener(move |a, _, window, cx| a.open(&on, &to, window, cx)))
    }

    /// One thread: how many agents work for it, what the Orchestrator does, what it has
    /// cost. One in which nothing works says it in short, and so does one on a
    /// computer that does not answer, because nobody knows what goes on there.
    pub fn thread_row(&self, i: usize, on: &Entity<Swarm>, x: &Session, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let up = on.read(cx).is_up();
        let about = on.read(cx).world().thread(x);
        let (runs, cost) = (if up { about.runs() } else { 0 }, if about.cost > 0 { dollars(about.cost) } else { String::new() });
        let end = match () {
            _ if up && (about.asks > 0 || x.waits_in_chrome()) => sign(&t, State::Asks),
            // Not the sign of a command that waits.
            _ if up && on.read(cx).world().has_question(&x.id) => sign(&t, State::Waiting),
            _ if runs > 0 => sign(&t, State::Working),
            _ => small(&t, brief(x.updated)).flex_none(),
        };
        let line = |tag: Option<Stateful<Div>>, left: String, right: AnyElement| {
            // What is said beside it keeps some room.
            let tag = tag.map(|d| d.when(!left.is_empty(), |d| d.max_w(relative(0.6))));
            row().h(px(21.)).gap(px(8.)).children(tag).child(cut(13., left).text_color(t.faint)).child(right)
        };
        let tag = self.led(i, on, x, cx);
        let cost = small(&t, cost).flex_none().into_any_element();
        let label = self.all.label(on, cx);
        let agents = match &label {
            Some(c) if about.agents == 0 => c.clone(),
            Some(c) if runs > 0 && about.working > 0 => format!("{c} · {} of {}", about.working, about.agents),
            Some(c) => format!("{c} · {}", count(about.agents, "agent")),
            None if runs > 0 => about.agents(),
            None if about.agents == 0 => String::new(),
            None => count(about.agents, "agent"),
        };
        let hint = self.does_hint(on, x, runs, cx);
        self.line(("thread", i), on, x, cx).when_some(hint, |d, hint| d.tooltip(self.tip(&hint))).when(!up, |d| d.opacity(0.55)).child(
            col().flex_1().min_w_0().child(row().gap(px(10.)).children(self.voice_mark(on, &x.id)).child(cut(14.5, x.name())).children(self.chrome_mark(x).filter(|_| up)).child(end)).map(|d| match (runs, about.agents) {
                (0, 0) if label.is_none() && tag.is_none() => d,
                (0, _) => d.child(line(tag, agents, cost)),
                _ => d.child(line(tag, agents, cost)).child(line(None, about.lead().into(), div().into_any_element())),
            }),
        )
    }

    /// One agent: what it is for, what it does or how it ended, how long, and the cost.
    pub fn agent_row(&self, place: &'static str, on: &Entity<Swarm>, x: &Session, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let tip = self.does_hint(on, x, x.runs() as usize, cx).map(|hint| vec![SharedString::from(x.name()), hint]);
        let line = self.line((place, number(on, x)), on, x, cx).when_some(tip, |d, tip| d.tooltip(move |_, cx| cx.new(|_| Tip(t, tip.clone())).into()));
        line.child(self.agent_sign(on, x, cx)).child(cut(14., x.name())).child(small(&t, self.what(on, x, cx)).flex_none().max_w(px(240.)).truncate()).child(self.agent_end(on, x, cx))
    }

    pub fn agent_sign(&self, on: &Entity<Swarm>, x: &Session, cx: &Context<Self>) -> Div {
        let up = on.read(cx).is_up();
        sign(&self.theme, if up && x.waits_in_chrome() { State::Asks } else if x.runs() && !up { State::Stopped } else { x.state() })
    }

    /// The same where there is little room. `where_too` says which computer it is on.
    pub fn agent_card(&self, on: &Entity<Swarm>, x: &Session, where_too: bool, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let up = on.read(cx).is_up();
        let tag = self.tag(on, cx).filter(|_| where_too);
        let row_ = self.line(("right", number(on, x)), on, x, cx).py(px(5.)).when(!up, |d| d.opacity(0.55));
        if !x.runs() || !up {
            return row_.child(self.agent_sign(on, x, cx)).child(cut(13.5, x.name()).text_color(t.muted)).children(tag).child(self.agent_end(on, x, cx));
        }
        row_.items_start().child(self.agent_sign(on, x, cx).mt(px(3.))).child(
            col()
                .flex_1()
                .min_w_0()
                .child(row().gap(px(8.)).child(cut(13.5, x.name())).children(tag))
                .child(row().gap(px(8.)).child(cut(12.5, self.what(on, x, cx)).text_color(t.faint)).child(self.agent_end(on, x, cx))),
        )
    }

    /// What an agent does now, or when and how it ended.
    pub fn what(&self, on: &Entity<Swarm>, x: &Session, cx: &Context<Self>) -> String {
        if x.runs() && !on.read(cx).is_up() {
            return "Not known now".into();
        }
        if let Some(rest) = x.rest() {
            return rest;
        }
        match x.state() {
            _ if x.waits_in_chrome() => "Waits for you in Chrome".into(),
            State::Asks => "Waits for your OK".into(),
            State::Working if x.merging => format!("Going into {}", x.into),
            State::Waiting if x.unfinished => format!("Not finished, {}", ago(x.updated)),
            State::Waiting => format!("Done, not in {} yet", x.into),
            State::Done if !x.merged.is_empty() => format!("In {}, {}", x.into, ago(x.updated)),
            State::Working => on.read(cx).world().doing.get(&x.id).cloned().unwrap_or("Working".into()),
            s => format!("{}, {}", s.word(), ago(x.updated)),
        }
    }

    /// A click on it starts a message about a project.
    pub fn about(&self, d: Stateful<Div>, i: usize, cx: &Context<Self>) -> Stateful<Div> {
        let name = self.swarm.read(cx).world().projects[i].name.clone();
        d.on_click(cx.listener(move |a, _, window, cx| a.start_with(&format!("In {name}, "), window, cx)))
    }

    /// The projects as small buttons that begin a message.
    pub fn project_chips(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let list = &self.swarm.read(cx).world().projects;
        let chips = list.iter().enumerate().take(8).map(|(i, p)| self.about(chip(&t, ("chip", i), format!("In {}…", p.name)).px(px(12.)).py(px(6.)), i, cx));
        div().flex().flex_wrap().gap(px(8.)).children(chips)
    }

    /// The box to write in, at the foot of the page.
    pub fn foot(&self, mut space: Size<Pixels>, cx: &Context<Self>) -> Div {
        let (pad, top, gap) = (px(28.), px(4.), px(10.));
        space.width = (space.width - pad * 2.).max(px(0.));
        let width = space.width.min(px(COMPOSER_MAX));
        let (scroll, left, room) = (self.above.scroll.clone(), self.above.left.clone(), self.above.room.clone());
        // Until the first frame is there, the box is taken for a usual one.
        let high = room.get().unwrap_or(space.height - px(230.)) - self.goals_least(cx);
        // A new command is in sight from its top to its buttons, however far down one was.
        let first = self.all.asking(cx).first().map(|(on, x)| key(on, &x.id)).unwrap_or_default();
        if self.above.first.replace(first.clone()) != first && !first.is_empty() {
            scroll.set_offset(Default::default());
        }
        // Whatever waits, the box stays in sight: only what is above it gets lower, and scrolls.
        let above = div()
            .flex()
            .flex_col()
            .relative()
            .min_h_0()
            .child(div().id("above-box").w(width).min_h_0().overflow_y_scroll().track_scroll(&scroll).child(self.known_first(width, high, cx).children(self.questions(width, cx))))
            .child(soft_ends(self.theme.bg, &scroll));
        // What there is besides all of that is for the goals and the conversation.
        let measure = canvas(
            move |at, window, _| {
                let all = at.top() - gap - top - px(HEAD);
                let now = all - (scroll.bounds().size.height + scroll.max_offset().height);
                let moved = |of: &Cell<Option<Pixels>>, now: Pixels| of.replace(Some(now)).is_none_or(|old| (old - now).abs() > px(0.5));
                if moved(&left, now) | moved(&room, all - px(TALK)) {
                    window.on_next_frame(|window, _| window.refresh());
                }
            },
            |_, _, _, _| {},
        );
        let composer = div().relative().flex_none().w(width).child(measure.absolute().size_full()).child(self.composer(space, cx));
        col().min_h_0().items_center().gap(gap).px(pad).pb(px(20.)).pt(top).child(above).child(composer).children(self.using(cx).map(|d| d.flex_none().w(width)))
    }

    /// What waits for the person, or is wrong: above the box to write in, or above the words of voice mode.
    /// They have their width in numbers: without it their text is first measured as if it had no room, and they get as high as that.
    /// In `high` there is room for the commands with their buttons, and for the line about Chrome. The rest can scroll.
    pub fn known_first(&self, width: Pixels, high: Pixels, cx: &Context<Self>) -> Div {
        let s = self.swarm.read(cx);
        let chrome = self.chrome_line(cx);
        let high = if chrome.is_some() { high - px(36.) } else { high };
        let (asks, taken) = self.asks(width, high, cx);
        col().w(width).gap(px(10.)).child(asks).children(chrome).children(self.companion_rests(cx)).children(self.no_way(&self.swarm, cx))
            .when(!s.model_problem.is_empty(), |d| d.child(small_words(&self.theme, s.model_problem.clone()).text_color(self.theme.err)))
            .children(self.talk_trouble(cx))
            .children(self.lost_lines(cx))
            .children(self.given(width, high - taken - px(10.), cx))
    }

    /// "3 agents are working."
    pub fn now_line(&self, cx: &Context<Self>) -> String {
        match (self.all.working(cx), self.swarm.read(cx).world().projects.len()) {
            (0, 0) => "Tell me what you want to build, or where your code is.".into(),
            (0, 1) => "Your project is ready.".into(),
            (0, n) => format!("Your {n} projects are ready."),
            (1, _) => "One agent is working.".into(),
            (n, _) => format!("{n} agents are working."),
        }
    }
}

/// A number for each agent, which is what GPUI tells the parts of a list apart by.
fn number(on: &Entity<Swarm>, x: &Session) -> usize {
    key(on, &x.id).bytes().fold(0usize, |n, b| n.wrapping_mul(31).wrapping_add(b as usize))
}

/// How long ago, as short as it can be.
pub fn brief(at: i64) -> String {
    let min = (now() - at).max(0) / 60_000;
    match min {
        0 => "now".into(),
        1..60 => format!("{min}m"),
        60..1440 => format!("{}h", min / 60),
        _ => format!("{}d", min / 1440),
    }
}
