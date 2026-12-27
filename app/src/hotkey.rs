//! Ctrl Alt Space brings the window to the front from any program, also while it is hidden or on
//! another workspace. How a system gives such a key is in a file of its own with the same thing in it, `Keys`,
//! which is not there where it cannot be. What the key does is decided in `App::key` alone.

use futures::StreamExt;
use futures::channel::mpsc::unbounded;
use gpui::{Context, Window};

use crate::app::App;
use crate::home::Page;

#[cfg(target_os = "linux")]
#[path = "hotkey_x11.rs"]
mod system;
#[cfg(not(target_os = "linux"))]
#[path = "hotkey_other.rs"]
mod system;

/// What somebody did with the key. While it is held down there is only the first one.
#[derive(Clone, Copy, Debug)]
pub enum Told {
    /// It was pressed, and the window is on its way to the front with the keyboard in it.
    Down,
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
                    eprintln!("key {told:?}");
                }
                if this.update_in(cx, |a, window, cx| a.key(told, window, cx)).is_err() {
                    return;
                }
            }
        })
        .detach();
    }

    /// The one place that decides what the key does.
    ///
    /// Now it opens the box of the thread in which something happened last. What is half written, or said in voice
    /// mode, stays in the thread that it is for.
    fn key(&mut self, told: Told, window: &mut Window, cx: &mut Context<Self>) {
        match told {
            Told::Down if self.inside => {}
            Told::Down | Told::Up => return,
        }
        let s = self.swarm.read(cx);
        let stays = self.mode.is_some() || s.sending.is_some() || !self.input.read(cx).is_empty();
        // Nothing can be written to one that is out of reach.
        let newest = self.all.threads(cx).into_iter().find(|(on, _)| on.read(cx).is_up()).map(|(on, x)| (on.clone(), x.id.clone()));
        match newest {
            _ if stays => self.show(Page::Thread, window, cx),
            Some((on, id)) if on == self.swarm && id == s.open => self.show(Page::Thread, window, cx),
            Some((on, id)) => self.open(&on, &id, window, cx),
            None => self.new_thread(window, cx),
        }
    }
}
