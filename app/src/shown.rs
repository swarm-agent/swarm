//! What a person opens has to be in sight, with its buttons and its error. When a part opens or
//! grows, what it is in scrolls just so far. After that the person can scroll away.

use std::cell::RefCell;
use std::collections::HashMap;
use std::rc::Rc;

use gpui::prelude::*;
use gpui::{Pixels, ScrollHandle, Styled, canvas, px};

/// So much stays free above and below.
const FREE: Pixels = px(12.);

/// How high each open part was in the last frame.
#[derive(Clone, Default)]
pub struct Shown(Rc<RefCell<HashMap<String, Pixels>>>);

impl Shown {
    /// Goes into the part, which has to be `relative`. It is as large as that and cannot be seen.
    pub fn keep(&self, part: String, open: bool, scroll: &ScrollHandle) -> impl IntoElement + use<> {
        if !open {
            self.0.borrow_mut().remove(&part);
        }
        let (heights, scroll) = (self.0.clone(), scroll.clone());
        canvas(
            move |at, window, _| {
                if !open {
                    return;
                }
                let old = heights.borrow_mut().insert(part, at.size.height);
                if old.is_some_and(|old| at.size.height <= old) {
                    return;
                }
                let top = at.top() - scroll.bounds().top() - scroll.offset().y;
                // The conversation below can still move all of it in this frame.
                window.on_next_frame(move |window, _| {
                    let (mut to, view) = (scroll.offset(), scroll.bounds().size.height);
                    // The beginning counts more, if not all of it fits.
                    to.y = to.y.min(view - FREE - top - at.size.height).max(FREE - top).min(px(0.));
                    if to.y != scroll.offset().y {
                        scroll.set_offset(to);
                        window.refresh();
                    }
                });
            },
            |_, _, _, _| {},
        )
        .absolute()
        .top_0()
        .left_0()
        .size_full()
    }
}
