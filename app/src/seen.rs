//! A button that comes under the mouse in the place of something else, such as Stop where Send was. The second click of a double
//! click was meant for what was there before, so it does nothing.

use std::time::{Duration, Instant};

use gpui::prelude::*;
use gpui::{App, Bounds, ClickEvent, Div, ElementId, Pixels, Stateful, Window, canvas};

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
