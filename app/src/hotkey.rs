//! Ctrl Alt Space brings the window to the front from any program, also while it is hidden or on
//! another workspace. How a system gives such a key is in a file of its own with the same thing in it, `Keys`,
//! which is not there where it cannot be. What the key does is decided in `App::key` alone.

use std::sync::mpsc::Sender;

use futures::StreamExt;
use futures::channel::mpsc::unbounded;
use gpui::{Context, Window};

use crate::app::App;

#[cfg(target_os = "linux")]
#[path = "hotkey_x11.rs"]
mod system;
#[cfg(not(target_os = "linux"))]
#[path = "hotkey_other.rs"]
mod system;

/// What somebody did with the key. While it is held down there is only the first one.
pub enum Told {
    /// It was pressed. The window comes to the front when it hears that the app has done what the key does.
    Down(Sender<()>),
    /// It was let go, or nobody can know any more that it is held.
    Up,
}

impl App {
    /// From the start of the app until it ends.
    pub fn watch_key(&self, window: &mut Window, cx: &mut Context<Self>) {
        let (tell, mut news) = unbounded();
        let Some(keys) = system::Keys::new(tell) else { return };
        // If another program had the key, that may have ended when the person comes back here.
        cx.observe_window_activation(window, move |_, window, _| {
            if window.is_window_active() {
                keys.again();
            }
        })
        .detach();
        // For bench/app, which cannot see that it was let go.
        let says = std::env::var_os("SWARM_APP_SAYS_KEY").is_some();
        cx.spawn_in(window, async move |this, cx| {
            while let Some(told) = news.next().await {
                if says {
                    eprintln!("key {}", if matches!(told, Told::Down(_)) { "Down" } else { "Up" });
                }
                if this.update_in(cx, |a, window, cx| a.key(told, window, cx)).is_err() {
                    return;
                }
            }
        })
        .detach();
    }

    /// The one place that decides what the key does: it opens the companion, to talk with it if somebody can hear
    /// and speak here, and it leaves voice mode, wherever that is on.
    fn key(&mut self, told: Told, window: &mut Window, cx: &mut Context<Self>) {
        let Told::Down(opened) = told else { return };
        if self.inside {
            if self.mode.is_some() { self.leave_voice(cx) } else { self.call_companion(window, cx) }
        }
        let _ = opened.send(());
    }
}
