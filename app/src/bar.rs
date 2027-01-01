//! What a desktop usually gives a window: a bar to move it with, the buttons at its end, edges to pull, and its icon. Most draw the bar
//! themselves. GNOME does not with Wayland, and only there this one is drawn.

use std::cell::Cell;
use std::rc::Rc;

use gpui::prelude::*;
use gpui::{AnyElement, CursorStyle, Decorations, Div, MouseButton, MouseMoveEvent, Pixels, ResizeEdge, Size, Stateful, Window, canvas, div, px};

use crate::icons::icon;
use crate::kit::*;

const HIGH: f32 = 32.;
/// From an edge and from a corner, this is where the mouse pulls it.
const EDGE: f32 = 5.;
const CORNER: f32 = 12.;

/// The size of the window without the bar.
pub fn room(window: &Window) -> Size<Pixels> {
    let mut all = window.viewport_size();
    if let Decorations::Client { .. } = window.window_decorations() {
        all.height -= px(HIGH);
    }
    all
}

/// Puts the bar above all that the window shows, if the desktop draws none. `held` says that the mouse went down on it.
pub fn under(t: &Theme, screen: Div, held: &Rc<Cell<bool>>, window: &Window) -> Div {
    let Decorations::Client { tiling } = window.window_decorations() else { return screen.size_full() };
    let free = [!tiling.top, !tiling.bottom, !tiling.left, !tiling.right];
    col()
        .size_full()
        .relative()
        .child(bar(t, held, window))
        .child(screen.w_full().flex_1().min_h_0())
        // Without a shadow nothing else parts it from a window of the same color.
        .when(free == [true; 4], |d| d.child(div().absolute().inset_0().border_1().border_color(t.strong)))
        .children(edges(free))
}

fn bar(t: &Theme, held: &Rc<Cell<bool>>, window: &Window) -> impl IntoElement + use<> {
    let can = window.window_controls();
    let (down, held) = (held.clone(), held.clone());
    row()
        .id("window-bar")
        .flex_none()
        .w_full()
        .h(px(HIGH))
        .justify_end()
        .bg(t.panel)
        .border_b_1()
        .border_color(t.edge)
        .on_mouse_down(MouseButton::Left, move |e, window, _| {
            down.set(e.click_count == 1);
            if e.click_count == 2 {
                window.zoom_window();
            }
        })
        // Not at once: the desktop then has the mouse, and there would be no second click. A quick mouse is off the bar with its first
        // move, so all of the window listens.
        .child(canvas(|_, _, _| (), move |_, _, window, _| {
            window.on_mouse_event(move |e: &MouseMoveEvent, _, window, _| {
                if held.take() && e.dragging() {
                    window.start_window_move();
                }
            });
        }))
        .when(can.minimize, |d| d.child(button(t, "minimize", window).on_click(|_, window, _| window.minimize_window())))
        .when(can.maximize, |d| d.child(button(t, if window.is_maximized() { "restore" } else { "maximize" }, window).on_click(|_, window, _| window.zoom_window())))
        .child(button(t, "close", window).on_click(|_, window, _| window.remove_window()))
}

fn button(t: &Theme, name: &'static str, window: &Window) -> Stateful<Div> {
    let t = *t;
    let color = if window.is_window_active() { t.text } else { t.faint };
    row().id(name).h_full().w(px(44.)).justify_center().hover(move |s| s.bg(t.pick)).on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation()).child(icon(name, 14., color))
}

/// Where the mouse makes the window larger or smaller. An edge that lies at one of the screen stays there.
fn edges([top, bottom, left, right]: [bool; 4]) -> Vec<AnyElement> {
    use CursorStyle::*;
    let (e, c) = (px(EDGE), px(CORNER));
    let at = || div().absolute();
    let all = [
        (top, ResizeEdge::Top, ResizeUpDown, at().top_0().left_0().w_full().h(e)),
        (bottom, ResizeEdge::Bottom, ResizeUpDown, at().bottom_0().left_0().w_full().h(e)),
        (left, ResizeEdge::Left, ResizeLeftRight, at().left_0().top_0().h_full().w(e)),
        (right, ResizeEdge::Right, ResizeLeftRight, at().right_0().top_0().h_full().w(e)),
        (top && left, ResizeEdge::TopLeft, ResizeUpLeftDownRight, at().top_0().left_0().size(c)),
        (top && right, ResizeEdge::TopRight, ResizeUpRightDownLeft, at().top_0().right_0().size(c)),
        (bottom && left, ResizeEdge::BottomLeft, ResizeUpRightDownLeft, at().bottom_0().left_0().size(c)),
        (bottom && right, ResizeEdge::BottomRight, ResizeUpLeftDownRight, at().bottom_0().right_0().size(c)),
    ];
    let pulled = |(free, edge, cursor, place): (bool, ResizeEdge, CursorStyle, Div)| {
        free.then(|| place.occlude().cursor(cursor).on_mouse_down(MouseButton::Left, move |_, window, _| window.start_window_resize(edge)).into_any_element())
    };
    all.into_iter().filter_map(pulled).collect()
}

/// Gives the window its icon, where the window itself has one: with X11. With Wayland the desktop takes that of the program.
#[cfg(target_os = "linux")]
pub fn give_icon(window: &Window) -> Option<()> {
    use raw_window_handle::{HasWindowHandle, RawWindowHandle};
    use x11rb::protocol::xproto::{AtomEnum, ConnectionExt as _, PropMode};
    use x11rb::wrapper::ConnectionExt as _;

    let RawWindowHandle::Xcb(handle) = HasWindowHandle::window_handle(window).ok()?.as_raw() else { return None };
    let picture = crate::picture::read(include_bytes!("logo/mark-42-2x.png")).ok()?.image;
    let size = picture.size(0);
    let dots = picture.as_bytes(0)?.chunks_exact(4).map(|p| u32::from_le_bytes([p[0], p[1], p[2], p[3]]));
    let all: Vec<u32> = [size.width.0 as u32, size.height.0 as u32].into_iter().chain(dots).collect();
    let (x, _) = x11rb::connect(None).ok()?;
    let name = x.intern_atom(false, b"_NET_WM_ICON").ok()?.reply().ok()?.atom;
    x.change_property32(PropMode::REPLACE, handle.window.get(), name, AtomEnum::CARDINAL, &all).ok()?;
    // If the connection ends before the server has read all of it, the icon is lost.
    x.sync().ok()
}

#[cfg(not(target_os = "linux"))]
pub fn give_icon(_: &Window) -> Option<()> {
    None
}
