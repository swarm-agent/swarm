//! What one can do with a line besides opening it: stop, archive, pin, and with a computer take it off the list. It is the same
//! everywhere, a right click on the line, and what is under the mouse there says so. No button for it is ever in a line, because
//! one that comes up or moves gets a click that was meant for the title.

use std::rc::Rc;

use gpui::prelude::*;
use gpui::{ClickEvent, Context, Div, Entity, Global, MouseButton, MouseDownEvent, Pixels, Point, SharedString, Size, Stateful, Subscription, Window, canvas, div, px};

use crate::app::App;
use crate::kit::*;
use crate::select::{float, offer_line};
use crate::state::Swarm;
use crate::swarm::Session;
use crate::world::World;

/// Most of a title that the menu shows.
const NAME: f32 = 240.;

/// What the menu has for one line.
#[derive(Clone)]
pub struct Does {
    /// What it is about: the lines can move while it is open.
    pub name: SharedString,
    /// What else is to know before a click.
    pub note: Option<&'static str>,
    pub offers: Vec<Offer>,
}

#[derive(Clone)]
pub struct Offer {
    label: SharedString,
    does: Rc<dyn Fn(&mut App, &mut Window, &mut Context<App>)>,
}

impl Offer {
    pub fn new(label: impl Into<SharedString>, does: impl Fn(&mut App, &mut Window, &mut Context<App>) + 'static) -> Offer {
        Offer { label: label.into(), does: Rc::new(does) }
    }
}

/// Whether the menu is open. A hover text that was on its way shows nothing then, or it would cover the menu.
#[derive(Default)]
pub struct Open(pub bool);

impl Global for Open {}

/// The menu while it is open.
pub struct Doing {
    at: Point<Pixels>,
    /// How large the window was. In another size the menu would be somewhere else.
    room: Size<Pixels>,
    does: Does,
    _keys: Subscription,
}

impl World {
    /// How many work in a thread, or whether an agent does.
    pub fn runs_in(&self, x: &Session) -> usize {
        if x.is_agent() { x.runs() as usize } else { self.thread(x).runs().max(x.runs() as usize) }
    }
}

impl App {
    /// With a thread or an agent, `runs` says how many work in it.
    fn does(&self, on: &Entity<Swarm>, x: &Session, runs: usize, cx: &Context<Self>) -> Does {
        let s = on.read(cx);
        let mut offers = vec![];
        if s.is_up() {
            let one = |label: String, does: fn(&mut Swarm, &str, &mut Context<Swarm>)| {
                let (on, id) = (on.clone(), x.id.clone());
                Offer::new(label, move |_, _, cx| on.update(cx, |s, cx| does(s, &id, cx)))
            };
            if runs > 0 {
                offers.push(one(if runs > 1 { format!("Stop all {runs}") } else { "Stop".into() }, |s, id, cx| s.halt(id, true, cx)));
            }
            // An automation has its thread in a line of its own, wherever that would be.
            if x.kind == "chat" && !s.world().automated().contains(x.id.as_str()) {
                // One that works is in sight although it is in the archive.
                offers.push(if s.is_archived(&x.id) { one("Take out of the archive".into(), |s, id, cx| s.archive(id, false, cx)) } else { one("Archive".into(), |s, id, cx| s.archive(id, true, cx)) });
                offers.push(if s.is_pinned(&x.id) { one("Unpin".into(), |s, id, cx| s.pin(id, false, cx)) } else { one("Pin".into(), |s, id, cx| s.pin(id, true, cx)) });
            }
        }
        Does { name: x.name().into(), note: None, offers }
    }

    /// Everything that works, on all computers.
    fn does_all(&self, cx: &Context<Self>) -> Does {
        let n = self.all.running(cx);
        let stop = Offer::new(format!("Stop all {n}"), |a, _, cx| {
            for on in a.all.iter().filter(|on| on.read(cx).is_up()).cloned().collect::<Vec<_>>() {
                on.update(cx, |s, cx| s.halt("", true, cx));
            }
        });
        Does { name: "Everything that works".into(), note: None, offers: Some(stop).filter(|_| n > 0).into_iter().collect() }
    }

    /// Says under the mouse what a right click on this line has. None if that is nothing.
    pub fn does_hint(&self, on: &Entity<Swarm>, x: &Session, runs: usize, cx: &Context<Self>) -> Option<SharedString> {
        let words: Vec<_> = self.does(on, x, runs, cx).offers.iter().map(|o| o.label.to_lowercase()).collect();
        let (last, rest) = words.split_last()?;
        Some(if rest.is_empty() { format!("Right click: {last}") } else { format!("Right click: {} or {last}", rest.join(", ")) }.into())
    }

    /// A right click there opens the menu of a thread or an agent.
    pub fn with_does<E: InteractiveElement>(&self, line: E, on: &Entity<Swarm>, id: &str, cx: &Context<Self>) -> E {
        let (on, id) = (on.clone(), id.to_string());
        self.right_click(line, cx, move |a, cx| {
            let w = on.read(cx).world();
            let x = w.session(&id)?;
            Some(a.does(&on, x, w.runs_in(x), cx))
        })
    }

    /// The same for everything that works.
    pub fn with_does_all<E: InteractiveElement>(&self, line: E, cx: &Context<Self>) -> E {
        self.right_click(line, cx, |a, cx| Some(a.does_all(cx)))
    }

    pub fn right_click<E: InteractiveElement>(&self, line: E, cx: &Context<Self>, does: impl Fn(&App, &Context<App>) -> Option<Does> + 'static) -> E {
        line.on_mouse_down(MouseButton::Right, cx.listener(move |a, e: &MouseDownEvent, window, cx| {
            if let Some(does) = does(a, cx) {
                a.open_does(does, e.position, window, cx);
            }
        }))
    }

    /// Where there is room for it all the time, a button opens the same menu, so one click there stops nothing either. Without
    /// a thread it is for everything.
    pub fn stop(&self, of: Option<(&Entity<Swarm>, &str)>, cx: &Context<Self>) -> Stateful<Div> {
        let of = of.map(|(on, id)| (on.clone(), id.to_string()));
        chip(&self.theme, "stop-menu", if of.is_some() { "Stop…" } else { "Stop all…" }).px(px(7.)).py(px(0.)).line_height(px(18.)).on_click(cx.listener(move |a, e: &ClickEvent, window, cx| {
            let does = match &of {
                Some((on, id)) => {
                    let w = on.read(cx).world();
                    let Some(x) = w.session(id) else { return };
                    let runs = w.thread(x).runs();
                    let mut does = a.does(on, x, runs, cx);
                    does.offers.truncate((runs > 0) as usize); // what the button says
                    does
                }
                None => a.does_all(cx),
            };
            a.open_does(does, e.position(), window, cx);
        }))
    }

    fn open_does(&mut self, does: Does, at: Point<Pixels>, window: &mut Window, cx: &mut Context<Self>) {
        cx.stop_propagation();
        if does.offers.is_empty() {
            return;
        }
        // Any key closes it, and Escape does nothing else then.
        let (me, of) = (cx.weak_entity(), window.window_handle());
        let keys = cx.intercept_keystrokes(move |e, window, cx| {
            let open = window.window_handle() == of && me.update(cx, |a, cx| a.doing.take().inspect(|_| cx.notify()).is_some()).unwrap_or(false);
            if open && e.keystroke.key == "escape" {
                cx.stop_propagation();
            }
        });
        self.doing = Some(Doing { at, room: window.viewport_size(), does, _keys: keys });
        cx.notify();
    }

    /// Draws the menu over all the rest.
    pub fn does_menu(&mut self, window: &Window, cx: &mut Context<Self>) -> Option<impl IntoElement + use<>> {
        self.doing.take_if(|d| d.room != window.viewport_size());
        cx.set_global(Open(self.doing.is_some()));
        let t = self.theme;
        let d = self.doing.as_ref()?;
        let at = d.at;
        let name = small(&t, d.does.name.clone()).px(px(10.)).pt(px(4.)).pb(px(2.)).max_w(px(NAME)).truncate().into_any_element();
        let offers = d.does.offers.iter().enumerate().map(|(i, o)| {
            let does = o.does.clone();
            offer_line(&t, i, o.label.clone()).on_click(cx.listener(move |a, _, window, cx| {
                a.doing = None;
                does(a, window, cx);
                cx.notify();
            })).into_any_element()
        });
        let note = d.does.note.map(|n| small(&t, n).px(px(10.)).pb(px(4.)).w(px(NAME)).whitespace_normal().into_any_element());
        let rows: Vec<_> = std::iter::once(name).chain(note).chain(offers).collect();
        let close = cx.listener(|a, _: &MouseDownEvent, _, cx| {
            a.doing = None;
            cx.notify();
        });
        let menu = canvas(move |_, window, cx| { float(&t, "line-menu", at, rows, close, window, cx); }, |_, _, _, _| {});
        // While it is open nothing below it hears of the mouse: a click elsewhere only closes it.
        Some(div().absolute().top_0().left_0().size_full().occlude().child(menu))
    }
}
