//! The panels beside the middle: the threads and the agents. Each has its own button that
//! folds it away to a narrow strip. Pulling its edge makes it wider, and pulling its head
//! puts it on the other side of the window. Where the window has no room for one beside the
//! middle it is folded meanwhile, and its button opens it over the middle.

use gpui::prelude::*;
use gpui::{Bounds, Context, CursorStyle, Div, Empty, Pixels, Stateful, div, px, relative};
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
const LEAST: f32 = 200.;
const MOST: f32 = 520.;
/// The threads take at most a third of the window, and never more than this.
const MOST_THREADS: f32 = 360.;
/// A file is shown at least so wide, if the window has room, usually so, and the threads give way if it had less than the last.
const FILE: [f32; 3] = [320., 560., 420.];
/// The middle keeps at least this.
const MIDDLE: f32 = 420.;
/// A panel that is there gives way by so much more before it folds, so that nothing jumps back and forth at one width.
const GIVES: f32 = 16.;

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
            Side::Threads => (look.threads, self.is_over(side) || !look.no_left && !self.reader.tight && !self.reader.lacks[side as usize]),
            Side::Agents => (look.agents, self.is_over(side) || self.reader.shown || !look.no_right && !self.reader.folded && !self.reader.lacks[side as usize]),
        }
    }

    /// It lies over the middle, because there is no room for it beside that.
    fn is_over(&self, side: Side) -> bool {
        self.reader.over == Some(side)
    }

    pub fn is_open(&self, side: Side) -> bool {
        self.panel_of(side).1
    }

    /// The threads and a file have no room beside the middle.
    pub(super) fn lacks_room(&self) -> bool {
        self.reader.window - self.unfolded(Side::Threads) - MIDDLE < FILE[2]
    }

    /// The window has no room for this panel beside the middle, whether the person wants it there or not. The agents
    /// give way to the threads, and with a file the threads to that.
    pub(super) fn lacks(&self, side: Side, file: bool) -> bool {
        let threads = self.unfolded(Side::Threads);
        let (needs, other) = match side {
            Side::Threads => (threads, STRIP),
            Side::Agents if file => (FILE[0], STRIP),
            Side::Agents if self.look().no_left => (self.unfolded(side).min(side.usual()), STRIP),
            Side::Agents if self.reader.lacks[Side::Threads as usize] => return true,
            Side::Agents => (self.unfolded(side).min(side.usual()), threads),
        };
        let gives = if self.reader.lacks[side as usize] { 0. } else { GIVES };
        self.reader.window - other - MIDDLE < needs - gives
    }

    /// A panel for which there is no room beside the middle comes over it, or goes again. That is no choice for a wider window.
    pub fn turn_over(&mut self, side: Side) -> bool {
        if self.is_over(side) {
            self.reader.over = None;
        } else if self.reader.lacks[side as usize] && (side == Side::Threads || self.page == Page::Thread) {
            self.reader.over = Some(side);
        } else {
            return false;
        }
        true
    }

    fn most(&self, side: Side) -> f32 {
        match side {
            Side::Threads => (self.reader.window / 3.).floor().clamp(LEAST, MOST_THREADS),
            Side::Agents => MOST,
        }
    }

    /// How wide the person wants it, as far as the window has room for that now. What they chose is kept for a larger one.
    fn unfolded(&self, side: Side) -> f32 {
        let wide = self.panel_of(side).0.wide;
        if wide > 0. { wide } else { side.usual() }.clamp(LEAST, self.most(side))
    }

    /// How wide a file can be, and how wide it is at least.
    fn file_room(&self) -> (f32, f32) {
        let most = self.beside_middle(Side::Agents);
        (FILE[0].min(most), most)
    }

    /// How wide a panel can be beside the middle.
    fn beside_middle(&self, side: Side) -> f32 {
        let other = if side == Side::Threads { STRIP } else { self.holds(Side::Threads) };
        (self.reader.window - other - MIDDLE).max(0.)
    }

    /// What a panel takes from the middle.
    pub(super) fn holds(&self, side: Side) -> f32 {
        if self.is_over(side) { STRIP } else { self.width(side) }
    }

    pub fn is_left(&self, side: Side) -> bool {
        self.panel_of(side).0.over == (side == Side::Agents)
    }

    pub(super) fn width(&self, side: Side) -> f32 {
        let open = self.is_open(side);
        match self.pull.wide {
            _ if !open => STRIP,
            _ if self.is_over(side) => {
                let wide = if side == Side::Agents && self.reader.shown { [self.look().file, FILE[1]] } else { [self.panel_of(side).0.wide, side.usual()] };
                // Something of the middle stays in sight, to click on.
                if wide[0] > 0. { wide[0] } else { wide[1] }.max(LEAST).min(self.reader.window - 2. * STRIP).max(STRIP)
            }
            Some((s, w)) if s == side => w.min(self.beside_middle(side)),
            _ if side == Side::Agents && self.reader.shown => {
                let (least, most) = self.file_room();
                let wide = self.look().file;
                if wide > 0. { wide } else { FILE[1] }.clamp(least, most)
            }
            _ => self.unfolded(side).min(self.beside_middle(side)),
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
            list.into_iter().map(|s| if self.is_over(s) { self.place_of(s).into_any_element() } else { self.side(s, cx).into_any_element() }).collect::<Vec<_>>()
        };
        let over = self.reader.over.map(|side| {
            // The threads are the outer ones.
            let from = px(if side == Side::Agents && self.is_left(Side::Threads) == self.is_left(side) { self.holds(Side::Threads) } else { 0. });
            let d = self.side(side, cx).absolute().top_0().occlude().shadow_lg().border_color(t.strong).on_mouse_down_out(cx.listener(|a, _, _, cx| {
                // The menu of a line lies above it.
                if a.doing.is_none() {
                    a.reader.over = None;
                    cx.notify();
                }
            }));
            if self.is_left(side) { d.left(from) } else { d.right(from) }
        });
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
            .children(over)
            .children(goal)
            .on_drag_move(cx.listener(|a, e: &gpui::DragMoveEvent<Edge>, _, cx| {
                let side = e.drag(cx).0;
                if !a.is_open(side) || a.is_over(side) {
                    return; // the window got too narrow for it meanwhile
                }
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
        let (least, most) = if side == Side::Agents && self.reader.shown { self.file_room() } else { (LEAST, self.most(side)) };
        let other = if side == Side::Threads { Side::Agents } else { Side::Threads };
        let there = match other {
            Side::Agents if self.page != Page::Thread => STRIP,
            // They give way, but not so far that they fold.
            Side::Agents if self.is_open(other) && !self.reader.shown => self.width(other).min(other.usual()),
            _ => self.holds(other),
        };
        let outside = if side == Side::Agents && self.is_left(other) == left { there } else { 0. };
        let wide = f32::from(if left { x - window.left() } else { window.right() - x }) - outside;
        let room = f32::from(window.size.width) - there - MIDDLE;
        wide.clamp(least, most).min(room).round()
    }

    /// What a panel over the middle leaves at its side, so that nothing there moves.
    fn place_of(&self, side: Side) -> Div {
        div().flex_none().w(px(self.holds(side))).h_full().bg(self.theme.panel)
    }

    fn side(&self, side: Side, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let (left, open) = (self.is_left(side), self.panel_of(side).1);
        let inside = match (side, open) {
            (_, false) => self.strip(side, cx),
            (Side::Threads, _) => self.threads(cx),
            (Side::Agents, _) => match self.file_open(cx).filter(|_| self.reader.shown) {
                Some((on, b)) => self.file_beside(on, b, cx),
                None => self.agents(cx),
            },
        };
        let edge = div().id(("edge", side as usize)).absolute().top_0().h_full().w(px(7.)).cursor(CursorStyle::ResizeLeftRight).hover(move |s| s.bg(t.accent.opacity(0.25)));
        let edge = if left { edge.right(px(-3.)) } else { edge.left(px(-3.)) };
        let d = div().flex_none().relative().w(px(self.width(side))).h_full().bg(t.panel).border_color(t.edge);
        if left { d.border_r_1() } else { d.border_l_1() }
            .child(inside)
            .when(open && !self.is_over(side), |d| d.child(edge.on_drag(Edge(side), |_, _, _, cx| cx.new(|_| Empty))))
    }

    /// What is left of a folded panel.
    fn strip(&self, side: Side, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let on = self.all.working(cx);
        let d = col().size_full().items_center().py(px(11.)).gap(px(8.)).child(self.fold(side, cx));
        match side {
            Side::Threads => self.threads_folded(d, cx),
            Side::Agents => d.when(on > 0, |d| d.child(small(&t, on.to_string()).text_color(t.accent))).children(self.files_small(cx)),
        }
    }

    /// The head of a panel: what it is, and the button that folds it. Pulling it moves the
    /// panel to the other side.
    pub fn side_head(&self, side: Side, what: impl IntoElement, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let left = self.is_left(side);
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
            .on_drag(Head(side), move |_, _, _, cx| cx.new(|_| Name(t, side.name())))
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
        let tip = if open { "Fold away" } else { "Unfold" };
        row()
            .id(("fold", side as usize))
            .flex_none()
            .size(px(30.))
            .justify_center()
            .rounded(t.round(7.))
            .cursor_pointer()
            .hover(move |s| s.bg(t.hover))
            .child(div().flex().w(px(16.)).h(px(12.)).rounded(t.round(2.5)).overflow_hidden().border_1().border_color(t.muted).when(!left, |d| d.justify_end()).child(part))
            .tooltip(move |_, cx| cx.new(|_| Tip(t, vec![tip.into(), keys.into()])).into())
            .on_click(cx.listener(move |a, _, _, cx| a.fold_side(side, cx)))
    }
}
