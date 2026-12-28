//! Where the person is in the conversation. At the end it follows what is new; further up
//! the text that is being read stays where it is, whatever comes or changes around it.

use std::cell::RefCell;
use std::rc::Rc;
use std::time::{Duration, Instant};

use gpui::prelude::*;
use gpui::{AnyElement, App, Bounds, Display, Edges, Element, ElementId, FocusHandle, GlobalElementId, Hitbox, HitboxBehavior, InspectorElementId, LayoutId, Pixels, ScrollHandle, Style, Window, point, px};
use serde::{Deserialize, Serialize};

use crate::select::Select;

/// Names a part of the conversation, so that it is found again in the next frame.
#[derive(Clone, Copy, PartialEq, Deserialize, Serialize)]
pub enum Part {
    /// What was written in this step: the same while it is written and as a finished message.
    Text(i64),
    /// The message with this number, or what was done in it.
    Message(i64),
    /// Why the turn failed that ended with it.
    Failed(i64),
    /// The conversation was compacted before the answer of this step.
    Shortened(i64),
    /// The agents that were started in it.
    Agents(i64),
    Cards,
    /// The line that says whose the thread is.
    Whose,
    /// What is only there for now, such as what the agent does. Nobody reads on from it.
    Passing,
}

/// Where somebody reads who is not at the end: the first part in view, and how far below the
/// top of the view it begins.
#[derive(Clone, Copy, Deserialize, Serialize)]
pub struct Place {
    part: Part,
    top: f32,
}

#[derive(Default)]
struct Seen {
    follow: bool,
    /// Where to go as soon as that part is there.
    wanted: Option<Place>,
    /// Since when the conversation is shown without that part.
    missed: Option<Instant>,
    /// The wheel was turned since the last frame.
    turned: bool,
    /// Of the last frame: the scroll offset, how much of the conversation is only there to
    /// hold the place, its height with that, and where each part was in all that scrolls.
    offset: Pixels,
    blank: Pixels,
    height: Pixels,
    window: Pixels,
    parts: Vec<(Part, Pixels, Pixels)>,
}

#[derive(Clone, Default)]
pub struct Reading {
    pub scroll: ScrollHandle,
    pub select: Select,
    seen: Rc<RefCell<Seen>>,
    /// It is a file: it begins at the top, never follows the end, and its parts have the room between them themselves.
    file: bool,
}

impl Reading {
    pub fn of_file() -> Reading {
        Reading { file: true, ..Reading::default() }
    }

    /// Goes to the end and stays there.
    pub fn follow(&self) {
        let mut s = self.seen.borrow_mut();
        (s.follow, s.wanted, s.turned, s.offset) = (true, None, false, self.scroll.offset().y);
    }

    /// Whoever turns the wheel at the end wants to follow, also when nothing moves.
    pub fn turned(&self) {
        let mut s = self.seen.borrow_mut();
        (s.turned, s.wanted) = (true, None);
    }

    /// None at the end.
    pub fn place(&self) -> Option<Place> {
        let s = self.seen.borrow();
        let (part, top, _) = s.parts.iter().find(|p| p.0 != Part::Passing && p.2 > -s.offset).filter(|_| !s.follow)?;
        // Moving with the text leaves tiny differences, and nobody went anywhere then.
        Some(Place { part: *part, top: (f32::from(*top + s.offset) * 64.).round() / 64. })
    }

    /// Goes to a place of an earlier window. Until it is there, and if it never is, this
    /// follows the end.
    pub fn go(&self, to: Place) {
        self.follow();
        let mut s = self.seen.borrow_mut();
        (s.wanted, s.missed) = (Some(to), None);
    }

    pub fn is_going(&self) -> bool {
        self.seen.borrow().wanted.is_some()
    }

    /// The parts of the conversation, one below the other, inside of what `scroll` moves.
    /// `focus` gets the keys after a click there. `older` reads what was said before the first of them.
    pub fn show(&self, parts: Vec<(Part, AnyElement)>, focus: FocusHandle, older: Option<Older>) -> Conversation {
        let mut s = self.seen.borrow_mut();
        let (now, most) = (self.scroll.offset().y, self.scroll.max_offset().height);
        let end = (most - s.blank).max(px(0.));
        if now > s.offset {
            s.follow = end <= px(0.);
        } else if std::mem::take(&mut s.turned) && -now >= end - px(1.) {
            s.follow = true;
        }
        s.turned = false;
        s.follow &= !self.file;
        if s.follow {
            self.scroll.scroll_to_bottom();
        }
        // Text can also go away, such as when a step is made again. Then there is room left
        // at the end, or what is read would move down. New text fills it, and it is gone when
        // the person turns the wheel. The view can reach below all there is, see `prepaint`.
        let least = if s.follow { px(0.) } else { s.height - (most + now) };
        Conversation { reading: self.clone(), now, least: least.max(px(0.)), parts, focus, older, copy: None }
    }
}

/// Reads older messages. It is called in each frame in which they are wanted.
pub type Older = Box<dyn FnOnce(&mut App)>;

pub struct Conversation {
    reading: Reading,
    /// The scroll offset that the person left.
    now: Pixels,
    least: Pixels,
    parts: Vec<(Part, AnyElement)>,
    focus: FocusHandle,
    older: Option<Older>,
    /// The small button to copy what is under the mouse.
    copy: Option<AnyElement>,
}

impl IntoElement for Conversation {
    type Element = Self;

    fn into_element(self) -> Self {
        self
    }
}

impl Element for Conversation {
    type RequestLayoutState = Vec<LayoutId>;
    type PrepaintState = Hitbox;

    fn id(&self) -> Option<ElementId> {
        None
    }

    fn source_location(&self) -> Option<&'static std::panic::Location<'static>> {
        None
    }

    fn request_layout(&mut self, _: Option<&GlobalElementId>, _: Option<&InspectorElementId>, window: &mut Window, cx: &mut App) -> (LayoutId, Vec<LayoutId>) {
        // A column would measure all text again and again, and there can be a lot of it.
        let mut style = Style { display: Display::Block, ..Default::default() };
        style.min_size.height = self.least.into();
        let parts = &mut self.parts;
        let ids: Vec<LayoutId> = self.reading.select.lay_out(|| parts.iter_mut().map(|(_, p)| p.request_layout(window, cx)).collect());
        let file = self.reading.file;
        let apart = |i| Style { margin: Edges { top: px(if i == 0 || file { 0. } else { 16. }).into(), ..Default::default() }, ..Default::default() };
        let rows: Vec<LayoutId> = ids.iter().enumerate().map(|(i, id)| window.request_layout(apart(i), [*id], cx)).collect();
        (window.request_layout(style, rows, cx), ids)
    }

    fn prepaint(&mut self, _: Option<&GlobalElementId>, _: Option<&InspectorElementId>, bounds: Bounds<Pixels>, ids: &mut Vec<LayoutId>, window: &mut Window, cx: &mut App) -> Hitbox {
        let scroll = &self.reading.scroll;
        let mut s = self.reading.seen.borrow_mut();
        let (view, mut offset) = (scroll.bounds(), scroll.offset());
        let top = view.top() + offset.y;
        let mut end = bounds.top();
        let mut parts = Vec::with_capacity(ids.len());
        for (id, (part, _)) in ids.iter().zip(&self.parts) {
            let b = window.layout_bounds(*id);
            parts.push((*part, b.top() - top, b.bottom() - top));
            end = b.bottom();
        }
        // The first part in view that is still there keeps its place. This is known only
        // now, so what is drawn moves in this frame and the offset is right for the next.
        let laid = offset.y;
        let height = window.viewport_size().height;
        // Text that is being written comes a little after the messages. Later nobody wants to
        // be taken away from the end any more.
        if s.missed.is_some_and(|m| m.elapsed() > Duration::from_secs(2)) {
            s.wanted = None;
        }
        let there = s.wanted.and_then(|w| Some(px(w.top) - parts.iter().find(|p| p.0 == w.part)?.1 - offset.y));
        // Where somebody read before can be further up than what is there.
        let older = self.older.take();
        if s.wanted.is_some() && there.is_none() && !parts.is_empty() && older.is_none() {
            s.missed.get_or_insert_with(Instant::now);
        }
        if let Some(to) = there {
            // Below it can be less than there was. `show` leaves room for that.
            offset.y += to.min(-offset.y);
            scroll.set_offset(offset);
            (s.follow, s.wanted) = (false, None);
            window.on_next_frame(|window, _| window.refresh());
        } else if !s.follow {
            // What is below the conversation can go away too, such as a command that waited for
            // an answer. The view is higher then, and must not pull the text down. Only a higher
            // window does that.
            if height <= s.window {
                offset.y = offset.y.min(self.now);
            }
            let (from, to) = (-offset.y, view.size.height - offset.y);
            let in_view = s.parts.iter().filter(|p| p.0 != Part::Passing && p.2 > from && p.1 < to);
            let by = in_view.filter_map(|old| Some(old.1 - parts.iter().find(|p| p.0 == old.0)?.1)).next().unwrap_or(px(0.)).min(-offset.y);
            offset.y += by;
            if offset.y != laid {
                scroll.set_offset(offset);
                // What scrolls along above the conversation.
                window.on_next_frame(|window, _| window.refresh());
            }
        }
        // A higher window can bring the end into view without the wheel.
        if there.is_none() && height > s.window && s.window > px(0.) {
            s.turned = true;
            window.on_next_frame(|window, _| window.refresh());
        }
        (s.offset, s.blank, s.height, s.window, s.parts) = (offset.y, bounds.bottom() - end, bounds.size.height, height, parts);
        let seeks = s.wanted.is_some();
        drop(s);
        // They come before the person is there, so nobody waits for them.
        if let Some(older) = older.filter(|_| seeks || -offset.y < view.size.height * 2.) {
            cx.defer(older);
        }
        let area = window.insert_hitbox(view, HitboxBehavior::Normal);
        let select = &self.reading.select;
        let moved = point(px(0.), offset.y - laid);
        select.begin();
        window.with_element_offset(moved, |window| {
            for (id, (part, p)) in ids.iter().zip(&mut self.parts) {
                select.part(*part, window.layout_bounds(*id));
                p.prepaint(window, cx);
            }
        });
        self.copy = select.end(view, window, cx);
        area
    }

    fn paint(&mut self, _: Option<&GlobalElementId>, _: Option<&InspectorElementId>, _: Bounds<Pixels>, _: &mut Vec<LayoutId>, area: &mut Hitbox, window: &mut Window, cx: &mut App) {
        if self.reading.select.listen(area.clone(), self.focus.clone(), &self.reading.scroll, window) {
            self.reading.turned();
        }
        for (_, p) in &mut self.parts {
            p.paint(window, cx);
        }
        if let Some(copy) = &mut self.copy {
            copy.paint(window, cx);
        }
    }
}
