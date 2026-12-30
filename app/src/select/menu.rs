//! The small menu at the mouse: a click on marked text opens it, and a right click anywhere in a thread.
//! It offers what fits what is there, and marks or copies that.

use gpui::prelude::*;
use gpui::{AnyElement, AnyWindowHandle, App, AvailableSpace, Bounds, ClipboardItem, MouseDownEvent, Pixels, Point, SharedString, Stateful, Div, Subscription, Window, div, point, px};

use super::{Kind, Select, State, under};
use crate::kit::{Theme, panel, row};
use crate::leads::To;
use crate::reading::Part;

/// So far from the mouse that the second of two clicks is still on the text.
const BESIDE: Pixels = px(5.);
/// Room to the edge of the window.
const EDGE: Pixels = px(4.);

pub struct Menu {
    at: Point<Pixels>,
    offers: Vec<(&'static str, Offer)>,
    /// Where it was drawn.
    place: Option<Bounds<Pixels>>,
    _keys: Subscription,
}

#[derive(Clone)]
enum Offer {
    Copy(String),
    /// All of it as it was written, which is known only in the next frame.
    Message(Part),
    All,
}

impl Menu {
    pub fn contains(&self, p: Point<Pixels>) -> bool {
        self.place.is_some_and(|b| b.contains(&p))
    }

    /// Whether it needs what was written in this message.
    pub fn wants(&self, part: Part) -> bool {
        self.offers.iter().any(|(_, o)| matches!(o, Offer::Message(p) if *p == part))
    }
}

impl State {
    /// Whether what is marked is at this point. The small gap between two paragraphs counts too.
    pub fn is_marked(&self, p: Point<Pixels>) -> bool {
        let Some((from, to)) = self.shown else { return false };
        (from.0..=to.0).any(|i| {
            let x = &self.pieces[i];
            let part = if i == from.0 { from.1 } else { 0 }..if i == to.0 { to.1 } else { x.text.len() };
            let marks = x.laid.as_ref().map(|l| l.marks(&part)).unwrap_or_default();
            marks.into_iter().any(|m| Bounds::new(x.bounds.origin + m.origin, m.size).dilate(px(4.)).contains(&p))
        })
    }

    /// What is in the block of code at a point.
    fn code_at(&self, p: Point<Pixels>) -> Option<String> {
        let block = self.blocks.iter().find(|b| b.contains(&p))?;
        self.pieces.iter().find(|x| x.kind == Kind::Code && block.contains(&x.bounds.origin)).map(|x| x.text.to_string())
    }

    /// The answer, or the message in a bubble, at a point.
    pub fn message_at(&self, p: Point<Pixels>) -> Option<Part> {
        let i = self.parts.partition_point(|x| x.1.bottom() <= p.y);
        let (part, _) = self.parts.get(i).filter(|x| x.1.top() <= p.y)?;
        let bubble = || self.pieces.iter().skip(self.pieces.partition_point(|x| x.bounds.bottom() <= p.y)).find(|x| x.at.0 == *part).is_some_and(|x| x.kind == Kind::Bubble);
        (matches!(part, Part::Text(_)) || bubble()).then_some(*part)
    }

    /// Where the link at a point leads.
    fn link_at(&self, p: Point<Pixels>) -> Option<&To> {
        if let Some((_, to)) = self.areas.iter().find(|(b, _)| b.contains(&p)) {
            return Some(to);
        }
        let x = self.pieces.iter().find(|x| !x.links.is_empty() && x.bounds.contains(&p))?;
        let (n, _) = under(&x.links, x.laid.as_ref()?, p - x.bounds.origin)?;
        Some(&x.links[n].1)
    }

    fn offers(&self, p: Point<Pixels>) -> Vec<(&'static str, Offer)> {
        let mut all = vec![];
        let marked = self.shown.filter(|_| self.is_marked(p));
        if let Some((from, to)) = marked {
            all.push(("Copy", Offer::Copy(self.text(from, to))));
        }
        match self.link_at(p) {
            Some(To::Kept(k)) => all.push(("Copy path", Offer::Copy(k.full.to_string()))),
            Some(To::File(path) | To::Unseen(path, _)) => all.push(("Copy path", Offer::Copy(path.to_string()))),
            Some(To::Page(address) | To::Nowhere(address)) => all.push(("Copy link address", Offer::Copy(address.to_string()))),
            None => {}
        }
        if marked.is_none() {
            if let Some(code) = self.code_at(p) {
                all.push(("Copy code", Offer::Copy(code)));
            }
            if let Some(part) = self.message_at(p) {
                all.push(("Copy message", Offer::Message(part)));
            }
        }
        if self.all().is_some_and(|a| Some(a) != self.shown) {
            all.push(("Select all", Offer::All));
        }
        all
    }
}

impl Select {
    /// Opens it for what is at this point.
    pub fn ask(&self, at: Point<Pixels>, window: &Window, cx: &mut App) {
        let mut s = self.0.borrow_mut();
        let offers = s.offers(at);
        s.menu = (!offers.is_empty()).then(|| Menu { at, offers, place: None, _keys: self.keys(window.window_handle(), cx) });
    }

    /// Any key closes it, and Escape does nothing else then. This hears of keys before all others, whatever has them.
    fn keys(&self, of: AnyWindowHandle, cx: &mut App) -> Subscription {
        let me = self.clone();
        cx.intercept_keystrokes(move |e, window, cx| {
            if window.window_handle() == of && me.0.borrow_mut().menu.take().is_some() {
                window.refresh();
                if e.keystroke.key == "escape" {
                    cx.stop_propagation();
                }
            }
        })
    }

    fn take(&self, offer: &Offer, cx: &mut App) {
        let text = match offer {
            Offer::Copy(text) => text.clone(),
            Offer::Message(part) => {
                let s = self.0.borrow();
                let written = s.written.as_ref().filter(|w| w.0 == *part).map(|w| w.1.clone());
                let shown = || s.of(*part).map(|(a, b)| s.text((a, 0), (b, s.pieces[b].text.len())));
                let Some(text) = written.or_else(shown) else { return };
                text
            }
            Offer::All => return self.all(cx),
        };
        cx.write_to_clipboard(ClipboardItem::new_string(text));
    }

    /// Draws it over all the rest, inside the window.
    pub fn show_menu(&self, t: Theme, window: &mut Window, cx: &mut App) {
        let Some((at, offers)) = self.0.borrow().menu.as_ref().map(|m| (m.at, m.offers.clone())) else { return };
        let rows: Vec<_> = offers.into_iter().enumerate().map(|(i, (label, offer))| {
            let me = self.clone();
            offer_line(&t, i, label).on_click(move |_, window, cx| {
                me.take(&offer, cx);
                me.0.borrow_mut().menu = None;
                window.refresh();
            }).into_any_element()
        }).collect();
        let me = self.clone();
        // Buttons in the text keep a click for themselves, and this comes before them.
        let close = move |_: &MouseDownEvent, window: &mut Window, _: &mut App| {
            let mut s = me.0.borrow_mut();
            (s.menu, s.closed) = (None, true);
            window.refresh();
        };
        let place = float(&t, "text-menu", at, rows, close, window, cx);
        if let Some(m) = &mut self.0.borrow_mut().menu {
            m.place = Some(place);
        }
    }
}

/// One line of such a menu.
pub fn offer_line(t: &Theme, i: usize, label: impl Into<SharedString>) -> Stateful<Div> {
    let t = *t;
    row().id(("offer", i)).px(px(10.)).py(px(6.)).rounded(t.round(8.)).cursor_pointer().hover(move |s| s.bg(t.hover)).child(label.into())
}

/// Draws a menu beside the mouse, over all the rest and inside the window. `close` hears of a click elsewhere. It says where it is.
pub fn float(t: &Theme, id: &'static str, at: Point<Pixels>, rows: Vec<AnyElement>, close: impl Fn(&MouseDownEvent, &mut Window, &mut App) + 'static, window: &mut Window, cx: &mut App) -> Bounds<Pixels> {
    // What it is in gives it no color or font.
    let list = panel(t).min_w(px(150.)).p(px(5.)).border_color(t.strong).font_family(t.font()).text_size(px(14.)).line_height(px(20.)).text_color(t.text).whitespace_nowrap().occlude().on_mouse_down_out(close).children(rows);
    let mut list = div().id(id).child(list).into_any_element();
    let size = list.layout_as_root(AvailableSpace::min_size(), window, cx);
    let room = window.viewport_size();
    // At the right and below, or on the other side where there is no room.
    let side = |at: Pixels, size: Pixels, room: Pixels| if at + BESIDE + size + EDGE <= room { at + BESIDE } else { (at - BESIDE - size).max(EDGE) };
    let origin = point(side(at.x, size.width, room.width), side(at.y, size.height, room.height));
    window.defer_draw(list, origin, 1);
    Bounds::new(origin, size)
}
