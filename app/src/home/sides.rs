//! The panels beside the middle: the threads and the agents. Each has its own button that
//! folds it away to a narrow strip. Pulling its edge makes it wider, and pulling its head
//! puts it on the other side of the window.

use gpui::prelude::*;
use gpui::{AnyElement, Bounds, Context, CursorStyle, Div, Empty, Pixels, Stateful, div, px, relative};
use serde::{Deserialize, Serialize};

use super::Page;
use super::parts::Tip;
use crate::app::App;
use crate::kit::*;

#[derive(Clone, Copy, PartialEq, Debug)]
pub enum Side {
    Threads,
    Agents,
}

/// How the person wants one panel.
#[derive(Clone, Copy, Default, PartialEq, Deserialize, Serialize)]
#[serde(default)]
pub struct Panel {
    /// On the side where it is not at first: the threads at the right, the agents at the left.
    pub over: bool,
    /// 0 is the usual width.
    pub wide: f32,
}

const STRIP: f32 = 46.;
/// The summary, which is there in place of the threads with only the companion.
const SLIM: f32 = 220.;
const LEAST: f32 = 200.;
const MOST: f32 = 520.;
/// A file is shown at least so wide, if the window has room, usually so, and the threads give way if it had less than the last.
const FILE: [f32; 3] = [320., 560., 420.];
/// The middle keeps at least this.
const MIDDLE: f32 = 420.;

/// What is pulled with the mouse.
struct Edge(Side);
struct Head(Side);

/// What it would be if the person let go now.
#[derive(Default)]
pub struct Pull {
    wide: Option<(Side, f32)>,
    /// To the left or not.
    place: Option<(Side, bool)>,
}

/// The name of the panel, under the mouse while it is moved.
struct Name(Theme, &'static str);

impl Render for Name {
    fn render(&mut self, _: &mut gpui::Window, _: &mut Context<Self>) -> impl IntoElement {
        let t = self.0;
        div().px(px(12.)).py(px(6.)).rounded(t.round(8.)).bg(t.card).border_1().border_color(t.accent).font_family(t.font()).text_size(px(13.)).text_color(t.text).child(self.1)
    }
}

impl Side {
    fn name(self) -> &'static str {
        match self {
            Side::Threads => "Threads",
            Side::Agents => "Agents",
        }
    }

    fn usual(self) -> f32 {
        match self {
            Side::Threads => 250.,
            Side::Agents => 290.,
        }
    }
}

impl App {
    fn panel_of(&self, side: Side) -> (Panel, bool) {
        let look = self.look();
        match side {
            Side::Threads if look.only => (Panel { wide: if look.slim > 0. { look.slim } else { SLIM }, ..look.threads }, !look.no_left && !self.reader.tight),
            Side::Threads => (look.threads, !look.no_left && !self.reader.tight),
            Side::Agents => (look.agents, self.reader.shown || !look.no_right && !self.reader.folded),
        }
    }

    fn called(&self, side: Side) -> &'static str {
        if side == Side::Threads && self.look().only { "Summary" } else { side.name() }
    }

    pub fn is_open(&self, side: Side) -> bool {
        self.panel_of(side).1
    }

    /// The threads and a file have no room beside the middle.
    pub(super) fn lacks_room(&self) -> bool {
        let look = self.look();
        let wide = self.panel_of(Side::Threads).0.wide;
        let wide = if wide > 0. { wide.clamp(LEAST, MOST) } else { Side::Threads.usual() };
        !look.no_left && self.reader.window - wide - MIDDLE < FILE[2]
    }

    /// How wide a file can be, and how wide it is at least.
    fn file_room(&self) -> (f32, f32) {
        let most = (self.reader.window - self.width(Side::Threads) - MIDDLE).max(LEAST);
        (FILE[0].min(most), most)
    }

    pub fn is_left(&self, side: Side) -> bool {
        self.panel_of(side).0.over == (side == Side::Agents)
    }

    pub(super) fn width(&self, side: Side) -> f32 {
        let (panel, open) = self.panel_of(side);
        match self.pull.wide {
            _ if !open => STRIP,
            Some((s, w)) if s == side => w,
            _ if side == Side::Agents && self.reader.shown => {
                let (least, most) = self.file_room();
                let wide = self.look().file;
                if wide > 0. { wide } else { FILE[1] }.clamp(least, most)
            }
            _ if panel.wide > 0. => panel.wide.clamp(LEAST, MOST),
            _ => side.usual(),
        }
    }

    pub fn set_left(&mut self, side: Side, left: bool, cx: &mut Context<Self>) {
        let over = left == (side == Side::Agents);
        self.set_look(|l| l.panel(side).over = over, cx);
    }

    /// The middle with the panels where the person wants them. The threads are the outer
    /// ones if both are on one side.
    pub fn with_sides(&self, middle: Div, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let agents = self.page == Page::Thread;
        let panels = |left: bool| {
            let mut list: Vec<Side> = [Side::Threads, Side::Agents].into_iter().filter(|s| self.is_left(*s) == left && (agents || *s == Side::Threads)).collect();
            if !left {
                list.reverse();
            }
            list.into_iter().map(|s| self.side(s, cx)).collect::<Vec<_>>()
        };
        let goal = self.pull.place.filter(|_| cx.has_active_drag()).map(|(side, left)| {
            let d = div().absolute().top_0().h_full().w(px(self.width(side))).bg(t.accent.opacity(0.14));
            if left { d.left_0() } else { d.right_0() }
        });
        row()
            .size_full()
            .relative()
            .items_start()
            .children(panels(true))
            .child(middle)
            .children(panels(false))
            .children(goal)
            .on_drag_move(cx.listener(|a, e: &gpui::DragMoveEvent<Edge>, _, cx| {
                let side = e.drag(cx).0;
                a.pull.wide = Some((side, a.pulled(side, e.event.position.x, e.bounds)));
                cx.notify();
            }))
            .on_drag_move(cx.listener(|a, e: &gpui::DragMoveEvent<Head>, _, cx| {
                let left = e.event.position.x < e.bounds.center().x;
                a.pull.place = Some((e.drag(cx).0, left));
                cx.notify();
            }))
            .on_drop(cx.listener(|a, e: &Edge, _, cx| {
                if let Some((side, wide)) = a.pull.wide.take().filter(|(s, _)| *s == e.0) {
                    let file = side == Side::Agents && a.reader.shown;
                    a.set_look(|l| match side {
                        _ if file => l.file = wide,
                        Side::Threads if l.only => l.slim = wide,
                        _ => l.panel(side).wide = wide,
                    }, cx);
                }
            }))
            .on_drop(cx.listener(|a, e: &Head, _, cx| {
                if let Some((side, left)) = a.pull.place.take().filter(|(s, _)| *s == e.0) {
                    a.set_left(side, left, cx);
                }
            }))
    }

    /// How wide a panel is if its edge is where the mouse is.
    fn pulled(&self, side: Side, x: Pixels, window: Bounds<Pixels>) -> f32 {
        let left = self.is_left(side);
        let (least, most) = if side == Side::Agents && self.reader.shown { self.file_room() } else { (LEAST, MOST) };
        let other = if side == Side::Threads { Side::Agents } else { Side::Threads };
        let there = if other == Side::Agents && self.page != Page::Thread { 0. } else { self.width(other) };
        let outside = if side == Side::Agents && self.is_left(other) == left { there } else { 0. };
        let wide = f32::from(if left { x - window.left() } else { window.right() - x }) - outside;
        wide.min(f32::from(window.size.width) - there - MIDDLE).clamp(least, most).round()
    }

    fn side(&self, side: Side, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let (left, open) = (self.is_left(side), self.panel_of(side).1);
        let inside = match (side, open) {
            (_, false) => self.strip(side, cx),
            (Side::Threads, _) if self.look().only => self.summary(cx),
            (Side::Threads, _) => self.threads(cx),
            (Side::Agents, _) => match self.swarm.read(cx).beside().filter(|_| self.reader.shown) {
                Some(b) => self.file_beside(b, cx),
                None => self.agents(cx),
            },
        };
        let edge = div().id(("edge", side as usize)).absolute().top_0().h_full().w(px(7.)).cursor(CursorStyle::ResizeLeftRight).hover(move |s| s.bg(t.accent.opacity(0.25)));
        let edge = if left { edge.right(px(-3.)) } else { edge.left(px(-3.)) };
        let d = div().flex_none().relative().w(px(self.width(side))).h_full().bg(t.panel).border_color(t.edge);
        if left { d.border_r_1() } else { d.border_l_1() }
            .child(inside)
            .when(open, |d| d.child(edge.on_drag(Edge(side), |_, _, _, cx| cx.new(|_| Empty))))
            .into_any_element()
    }

    /// What is left of a folded panel.
    fn strip(&self, side: Side, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let on = self.all.working(cx);
        let d = col().size_full().items_center().py(px(11.)).gap(px(8.)).child(self.fold(side, cx));
        match side {
            Side::Threads if self.look().only => d.child(self.companion_icon(cx)),
            Side::Threads => d.child(self.companion_icon(cx)).child(
                row()
                    .id("strip-new")
                    .size(px(30.))
                    .justify_center()
                    .rounded(t.round(7.))
                    .cursor_pointer()
                    .text_size(px(19.))
                    .text_color(t.muted)
                    .hover(move |s| s.bg(t.hover).text_color(t.text))
                    .child("+")
                    .tooltip(move |_, cx| cx.new(|_| Tip(t, vec!["New thread".into()])).into())
                    .on_click(cx.listener(|a, _, window, cx| a.new_thread(window, cx))),
            ),
            Side::Agents => d.when(on > 0, |d| d.child(small(&t, on.to_string()).text_color(t.accent))).children(self.files_small(cx)),
        }
    }

    /// The head of a panel: what it is, and the button that folds it. Pulling it moves the
    /// panel to the other side.
    pub fn side_head(&self, side: Side, what: impl IntoElement, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let (left, called) = (self.is_left(side), self.called(side));
        let what = div().flex_1().min_w_0().child(what);
        row()
            .id(("head", side as usize))
            .flex_none()
            // In numbers: with long text further down, GPUI takes "full" for less.
            .w(px(self.width(side) - 1.))
            .h(px(52.))
            .px(px(12.))
            .gap(px(6.))
            .cursor(CursorStyle::OpenHand)
            .map(|d| if left { d.child(what).child(self.fold(side, cx)) } else { d.child(self.fold(side, cx)).child(what) })
            .on_drag(Head(side), move |_, _, _, cx| {
                cx.new(|_| Name(t, called))
            })
    }

    /// The button that folds a panel away, or brings it back: a small picture of the window.
    fn fold(&self, side: Side, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let (left, open) = (self.is_left(side), self.panel_of(side).1);
        let part = div().w(relative(0.36)).h_full().when(open, |d| d.bg(t.muted)).border_color(t.muted);
        let part = if left { part.border_r_1() } else { part.border_l_1() };
        let keys = match (cfg!(target_os = "macos"), side) {
            (true, Side::Threads) => "⌘B",
            (true, Side::Agents) => "⌥⌘B",
            (false, Side::Threads) => "Ctrl B",
            (false, Side::Agents) => "Ctrl Alt B",
        };
        let tip = format!("{} the {}", if open { "Hide" } else { "Show" }, self.called(side).to_lowercase());
        row()
            .id(("fold", side as usize))
            .flex_none()
            .size(px(30.))
            .justify_center()
            .rounded(t.round(7.))
            .cursor_pointer()
            .hover(move |s| s.bg(t.hover))
            .child(div().flex().w(px(16.)).h(px(12.)).rounded(t.round(2.5)).overflow_hidden().border_1().border_color(t.muted).when(!left, |d| d.justify_end()).child(part))
            .tooltip(move |_, cx| cx.new(|_| Tip(t, vec![tip.clone().into(), keys.into()])).into())
            .on_click(cx.listener(move |a, _, _, cx| a.fold_side(side, cx)))
    }
}
