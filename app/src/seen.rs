//! A button that comes under the mouse in the place of something else, such as Stop where Send was. The second click of a double
//! click was meant for what was there before, so it does nothing. For a command that waits for an OK more counts than its button: see InSight.

use std::cell::RefCell;
use std::collections::HashMap;
use std::rc::Rc;
use std::time::{Duration, Instant};

use gpui::prelude::*;
use gpui::{App, Bounds, ClickEvent, Div, ElementId, Pixels, Size, Stateful, Window, canvas, px};

/// A button that is in sight in its place for less time takes no click.
const SEEN: Duration = Duration::from_millis(800);

type Click = Box<dyn Fn(&ClickEvent, &mut Window, &mut App)>;

/// Counts from when it is drawn in its place, and anew if it was gone, has moved, or is for something else.
#[derive(IntoElement)]
pub struct Seen {
    of: ElementId,
    button: Stateful<Div>,
    click: Click,
}

impl Seen {
    /// `of` is what a click is for, and not only which button it is: the thread, the command.
    pub fn new(of: impl Into<ElementId>, button: Stateful<Div>, click: impl Fn(&ClickEvent, &mut Window, &mut App) + 'static) -> Seen {
        Seen { of: of.into(), button, click: Box::new(click) }
    }
}

impl RenderOnce for Seen {
    fn render(self, window: &mut Window, cx: &mut App) -> impl IntoElement {
        // GPUI forgets it with the first frame in which the button is not there.
        let since = window.use_keyed_state(self.of, cx, |_, _| None::<(Bounds<Pixels>, Instant)>);
        let (drawn, click) = (since.clone(), self.click);
        let place = canvas(
            move |at, _, cx| {
                drawn.update(cx, |since, _| {
                    let far = at.size.height / 2.;
                    if since.is_none_or(|(was, _)| (was.left() - at.left()).abs() > far || (was.top() - at.top()).abs() > far) {
                        *since = Some((at, Instant::now()));
                    }
                })
            },
            |_, _, _, _| {},
        );
        self.button.relative().child(place.absolute().top_0().left_0().size_full()).on_click(move |e, window, cx| {
            if since.read(cx).is_some_and(|(_, since)| since.elapsed() >= SEEN) {
                click(e, window, cx);
            } else {
                cx.stop_propagation(); // what the button is in takes it no more than the button
            }
        })
    }
}

/// So much of a command can be out of sight at an edge: the room around its text.
const EDGE: Pixels = px(8.);
/// One line of it, as in permit.rs.
const LINE: Pixels = px(19.);
/// The buttons below it, with the room above them.
pub const BUTTONS: Pixels = px(46.);

/// The commands that wait for an OK and are in sight, and since when each is at its place. A click counts only for one that the person had time to read, so all of the command counts here, and any move.
#[derive(Clone, Default)]
pub struct InSight(Rc<RefCell<Sight>>);

#[derive(Default)]
struct Sight {
    /// The number of the picture that is drawn.
    picture: usize,
    /// By its thread, its call and its words.
    at: HashMap<String, Placed>,
    /// Where the button went down, if that counted.
    pressed: Option<String>,
}

struct Placed {
    place: Place,
    since: Instant,
    /// The last picture that it was in.
    picture: usize,
}

/// Where a command is, and in which window: one that comes to the front could have been behind another.
#[derive(Clone, Copy, PartialEq)]
struct Place {
    all: Bounds<Pixels>,
    window: Size<Pixels>,
    front: bool,
}

impl InSight {
    /// A new picture is drawn. What was not in the last one was out of sight.
    pub fn next(&self) {
        let mut s = self.0.borrow_mut();
        let last = s.picture;
        s.at.retain(|_, p| p.picture == last);
        s.picture += 1;
    }

    /// Goes into the part with the command and its buttons, which has to be `relative`. So much is `below` the command there.
    /// Something `covered` is not in sight.
    pub fn keep(&self, of: String, below: Pixels, covered: bool) -> impl IntoElement + use<> {
        let sight = self.0.clone();
        canvas(
            move |all, window, _| {
                let view = window.content_mask().bounds;
                let seen = view.intersect(&all).size.height;
                // The buttons are at its lower end. If there is no room for all of it, a line of the command has to do.
                let enough = if all.size.height <= view.size.height { all.size.height - EDGE } else { below + LINE };
                let mut s = sight.borrow_mut();
                if covered || seen < enough {
                    s.at.remove(&of);
                    return;
                }
                let (picture, place) = (s.picture, Place { all, window: window.viewport_size(), front: window.is_window_active() });
                let since = s.at.get(&of).filter(|p| p.place == place).map_or_else(Instant::now, |p| p.since);
                s.at.insert(of, Placed { place, since, picture });
            },
            |_, _, _, _| {},
        )
        .absolute()
        .top_0()
        .left_0()
        .size_full()
    }

    fn is_read(&self, of: &str, window: &Window) -> bool {
        self.0.borrow().at.get(of).is_some_and(|p| p.since.elapsed() >= SEEN && p.place.window == window.viewport_size() && p.place.front == window.is_window_active())
    }

    /// The button of the mouse went down on an answer to it.
    pub fn press(&self, of: &str, window: &Window) {
        let read = self.is_read(of, window);
        self.0.borrow_mut().pressed = read.then(|| of.to_string());
    }

    /// Whether a click that ends now counts. It has to have begun in time too.
    pub fn takes(&self, of: &str, window: &Window) -> bool {
        self.0.borrow_mut().pressed.take().is_some_and(|p| p == of) && self.is_read(of, window)
    }
}
