//! What the versions of the main screen share.

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, FontWeight, SharedString, Stateful, div, px, relative};

use crate::app::App;
use crate::kit::*;
use crate::state::now;
use crate::swarm::{Machine, Session};
use crate::world::{State, World, clock, dollars, short};

/// A dot says that an agent works; the others have a sign, so nothing is told by color
/// alone.
pub fn sign(t: &Theme, s: State) -> Div {
    let d = row().flex_none().size(px(14.)).justify_center().text_size(px(12.)).font_weight(FontWeight::BOLD);
    match s {
        State::Working => d.child(div().size(px(8.)).rounded_full().bg(t.accent)),
        State::Done => d.text_color(t.ok).child("✓"),
        State::Failed => d.text_color(t.err).child("!"),
        State::Stopped => d.text_color(t.faint).child("–"),
    }
}

/// A thin bar that is filled as far as something is used.
pub fn meter(t: &Theme, part: f32) -> Div {
    let color = if part > 0.9 { t.err } else { t.accent };
    div().flex().h(px(4.)).rounded_full().bg(color.opacity(0.18)).child(div().h_full().rounded_full().bg(color).w(relative(part.clamp(0.02, 1.))))
}

pub fn stat(t: &Theme, label: impl Into<SharedString>, value: impl Into<SharedString>, about: impl Into<SharedString>) -> Div {
    col().gap(px(2.)).child(small(t, label)).child(div().text_size(px(24.)).line_height(px(30.)).font_weight(FontWeight::BOLD).child(value.into())).child(small(t, about))
}

pub fn heading(t: &Theme, text: impl Into<SharedString>) -> Div {
    small(t, text).font_weight(FontWeight::BOLD)
}

/// A few words under the mouse.
pub struct Tip(pub Theme, pub Vec<SharedString>);

impl Render for Tip {
    fn render(&mut self, _: &mut gpui::Window, _: &mut Context<Self>) -> impl IntoElement {
        let t = self.0;
        let lines = self.1.iter().enumerate().map(|(i, l)| div().text_color(if i == 0 { t.text } else { t.muted }).child(l.clone()));
        col().max_w(px(320.)).px(px(12.)).py(px(8.)).rounded(px(8.)).bg(t.card).border_1().border_color(t.strong).font_family(FONT).text_size(px(13.)).line_height(px(19.)).children(lines)
    }
}

impl World {
    /// What it cost today, and who pays for it.
    pub fn cost(&self) -> (String, &'static str) {
        let u = &self.today;
        let about = match () {
            _ if u.unpriced > 0 => "some prices are not known",
            _ if u.cost_nanos == 0 => "nothing used yet",
            _ if u.plan_nanos == u.cost_nanos => "covered by your plan",
            _ if u.plan_nanos == 0 => "on your bill",
            _ => "partly covered by your plan",
        };
        (dollars(u.cost_nanos), about)
    }

    pub fn tokens(&self) -> String {
        short(self.today.input + self.today.output)
    }

    pub fn finished_today(&self) -> usize {
        self.finished_since(clock(now()).1)
    }
}

impl App {
    /// The sidebar: its top and foot stay, what is between them scrolls.
    pub fn side(&self, wide: f32, top: Div, list: Div, foot: Div) -> AnyElement {
        let t = self.theme;
        col()
            .flex_none()
            .w(px(wide))
            .h_full()
            .bg(t.panel)
            .border_r_1()
            .border_color(t.line)
            .child(top.flex_none().p(px(12.)))
            .child(div().id("side").flex_1().min_h_0().overflow_y_scroll().px(px(8.)).pb(px(12.)).child(list))
            .child(foot.flex_none().px(px(18.)).py(px(14.)).border_t_1().border_color(t.line))
            .into_any_element()
    }

    pub fn side_top(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        col()
            .gap(px(10.))
            .child(row().px(px(6.)).pt(px(4.)).gap(px(9.)).child(mark(20.)).child(div().text_size(px(16.)).font_weight(FontWeight::BOLD).child("Swarm")))
            .child(self.new_thread(cx).map(|d| if self.swarm.read(cx).open.is_empty() { d.bg(t.accent.opacity(0.14)) } else { d }))
    }

    pub fn new_thread(&self, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        row()
            .id("new")
            .px(px(10.))
            .py(px(8.))
            .gap(px(10.))
            .rounded(px(8.))
            .cursor_pointer()
            .text_size(px(14.5))
            .hover(move |s| s.bg(t.hover))
            .child(div().w(px(14.)).text_center().text_color(t.accent).font_weight(FontWeight::BOLD).child("+"))
            .child(div().flex_1().child("New thread"))
            .child(small(&t, if cfg!(target_os = "macos") { "⌘N" } else { "Ctrl N" }))
            .on_click(cx.listener(|a, _, window, cx| a.open("", window, cx)))
    }

    fn line(&self, id: (&'static str, usize), session: &Session, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let on = self.swarm.read(cx).open == session.id;
        let to = session.id.clone();
        row()
            .id(id)
            .w_full()
            .px(px(10.))
            .py(px(7.))
            .gap(px(10.))
            .rounded(px(8.))
            .cursor_pointer()
            .hover(move |s| s.bg(t.hover))
            .when(on, |d| d.bg(t.accent.opacity(0.14)))
            .on_click(cx.listener(move |a, _, window, cx| a.open(&to, window, cx)))
    }

    /// One thread, with how many agents work for it, or how long ago it changed.
    pub fn thread_row(&self, i: usize, x: &Session, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let working = self.swarm.read(cx).world().working(|a| a.chat == x.id);
        let busy = working > 0 || x.state() == State::Working;
        self.line(("thread", i), x, cx)
            .child(cut(14.5, x.name()))
            .child(match (busy, working) {
                (true, 0) => sign(&t, State::Working),
                (true, n) => row().flex_none().gap(px(5.)).child(small(&t, n.to_string()).text_color(t.muted)).child(sign(&t, State::Working)),
                _ => small(&t, brief(x.updated)).flex_none(),
            })
    }

    /// One agent: what it is for, and what it does or how it ended.
    pub fn agent_row(&self, place: &'static str, x: &Session, short: bool, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let n = x.id.bytes().fold(0usize, |n, b| n.wrapping_mul(31).wrapping_add(b as usize));
        let row = self.line((place, n), x, cx).child(sign(&t, x.state()));
        if short {
            return row.py(px(5.)).child(cut(13.5, x.name()).text_color(t.muted));
        }
        row.child(cut(14., x.name())).child(small(&t, self.what(x, cx)).flex_none().max_w(px(240.)).truncate())
    }

    /// What an agent does now, or when and how it ended.
    pub fn what(&self, x: &Session, cx: &Context<Self>) -> String {
        match x.state() {
            State::Working => self.swarm.read(cx).world().doing.get(&x.id).cloned().unwrap_or("Working".into()),
            s => format!("{}, {}", s.word(), ago(x.updated)),
        }
    }

    pub fn machine(&self, m: &Machine, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let bar = |name: &'static str, part: f32, text: String| {
            row().gap(px(10.)).child(small(&t, name).flex_none().w(px(52.))).child(meter(&t, part).flex_1()).child(small(&t, text).flex_none().w(px(62.)).text_right())
        };
        col()
            .gap(px(5.))
            .child(self.machine_name(m, cx))
            .when_some(m.cpu, |d, c| d.child(bar("CPU", c, format!("{:.0}%", c * 100.))))
            .when_some(m.memory.zip(m.memory_used), |d, (all, used)| {
                let gb = |b: f64| b / 1024f64.powi(3);
                d.child(bar("Memory", (used / all) as f32, format!("{:.0}/{:.0} GB", gb(used), gb(all))))
            })
    }

    /// Swarm answers from there, so it is online.
    pub fn machine_name(&self, m: &Machine, _: &Context<Self>) -> Div {
        let t = self.theme;
        row().gap(px(9.)).child(div().flex_none().size(px(8.)).rounded_full().bg(t.ok)).child(cut(14., m.name.clone())).child(small(&t, "online"))
    }

    pub fn machines(&self, cx: &Context<Self>) -> Div {
        col().gap(px(14.)).children(self.swarm.read(cx).world().machines.iter().map(|m| self.machine(m, cx)))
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
        let chips = list.iter().enumerate().take(8).map(|(i, p)| self.about(link(&t, ("chip", i), format!("In {}…", p.name)).px(px(12.)).py(px(6.)).border_1().border_color(t.line), i, cx));
        div().flex().flex_wrap().gap(px(8.)).children(chips)
    }

    /// The box to write in, at the foot of the page.
    pub fn foot(&self, wide: f32, cx: &Context<Self>) -> Div {
        row().flex_none().justify_center().px(px(28.)).pb(px(20.)).pt(px(4.)).child(div().w_full().min_w_0().max_w(px(wide)).child(self.write(cx)))
    }

    pub fn write(&self, cx: &Context<Self>) -> Div {
        let s = self.swarm.read(cx);
        self.composer(s.is_ready() || s.example.is_some(), cx)
    }

    /// "3 agents are working."
    pub fn now_line(&self, cx: &Context<Self>) -> String {
        let w = self.swarm.read(cx).world();
        match (w.working(|_| true), w.projects.len()) {
            (0, 0) => "Tell me what you want to build, or where your code is.".into(),
            (0, 1) => "Your project is ready.".into(),
            (0, n) => format!("Your {n} projects are ready."),
            (1, _) => "One agent is working.".into(),
            (n, _) => format!("{n} agents are working."),
        }
    }

    /// The title of what is open, and the way back from an agent to its thread.
    pub fn thread_head(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let w = s.world();
        let head = row().flex_none().h(px(52.)).px(px(24.)).gap(px(10.)).border_b_1().border_color(t.line);
        let Some(x) = w.session(&s.open) else { return head };
        let name = cut(15., x.name()).font_weight(FontWeight::BOLD);
        if !x.is_agent() {
            let (all, on) = (w.agents(|a| a.chat == x.id).len(), w.working(|a| a.chat == x.id));
            let about = match (all, on) {
                (0, _) => String::new(),
                (n, 0) => format!("{}, all finished", count(n, "agent")),
                (n, on) => format!("{on} of {} working", count(n, "agent")),
            };
            return head.child(name).child(small(&t, about).flex_none());
        }
        let back = w.session(&x.chat).map(|c| (c.id.clone(), c.name()));
        head.when_some(back, |d, (id, title)| {
            d.child(link(&t, "back", format!("‹  {title}")).max_w(px(240.)).truncate().on_click(cx.listener(move |a, _, window, cx| a.open(&id, window, cx))))
        })
        .child(sign(&t, x.state()))
        .child(name)
        .children(w.project(&x.project).map(|p| small(&t, p.name.clone()).flex_none()))
    }
}

/// How long ago, as short as it can be.
fn brief(at: i64) -> String {
    let min = (now() - at).max(0) / 60_000;
    match min {
        0 => "now".into(),
        1..60 => format!("{min}m"),
        60..1440 => format!("{}h", min / 60),
        _ => format!("{}d", min / 1440),
    }
}
