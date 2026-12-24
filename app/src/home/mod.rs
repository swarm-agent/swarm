//! The app after the first start: a sidebar, and beside it a thread or, before anything
//! is said, a place to begin. There are several versions of it, one file each, all made
//! of the parts in `parts.rs`. When one is chosen, the other files can go.

mod control;
mod lights;
mod parts;
mod projects;
mod quiet;
mod three;
mod tree;

use gpui::prelude::*;
use gpui::{AnyElement, Context, div, px};

use crate::app::App;
use crate::kit::*;

#[derive(Clone, Copy, PartialEq)]
pub enum View {
    Quiet,
    Tree,
    Projects,
    Control,
    Three,
    Lights,
}

impl View {
    pub const ALL: [View; 6] = [View::Quiet, View::Tree, View::Projects, View::Control, View::Three, View::Lights];

    pub fn name(self) -> &'static str {
        match self {
            View::Quiet => "Quiet",
            View::Tree => "Agents in threads",
            View::Projects => "By project",
            View::Control => "Control room",
            View::Three => "Three columns",
            View::Lights => "Lights",
        }
    }
}

impl App {
    pub fn home(&mut self, cx: &mut Context<Self>) -> impl IntoElement + use<> {
        let s = self.swarm.read(cx);
        let hint = match s.world().session(&s.open) {
            _ if s.example.is_some() => "This is an example. Turn it off to talk to your Orchestrator",
            Some(x) if x.is_agent() => "Say something to this agent",
            Some(_) => "Reply, or ask for more",
            None => "Say what you want done, in any project",
        };
        self.input.update(cx, |i, _| i.set_placeholder(hint));
        let cx = &*cx;
        let side = match self.view {
            View::Quiet => self.quiet_side(cx),
            View::Tree => self.tree_side(cx),
            View::Projects => self.projects_side(cx),
            View::Control => self.control_side(cx),
            View::Three => self.three_side(cx),
            View::Lights => self.lights_side(cx),
        };
        let main = if !self.swarm.read(cx).open.is_empty() {
            self.thread(cx)
        } else {
            match self.view {
                View::Quiet => self.quiet_start(cx),
                View::Tree => self.tree_start(cx),
                View::Projects => self.projects_start(cx),
                View::Control => self.control_start(cx),
                View::Three => self.three_start(cx),
                View::Lights => self.lights_start(cx),
            }
        };
        let right: Option<AnyElement> = (self.view == View::Three).then(|| self.three_right(cx));
        row().size_full().items_start().child(side).child(div().flex_1().min_w_0().h_full().child(main)).children(right)
    }

    /// The open thread or agent.
    fn thread(&self, cx: &Context<Self>) -> AnyElement {
        col()
            .size_full()
            .child(self.thread_head(cx))
            .child(div().id("chat").flex_1().min_h_0().overflow_y_scroll().track_scroll(&self.scroll).child(
                row().justify_center().px(px(28.)).py(px(24.)).child(div().w_full().min_w_0().max_w(px(720.)).child(self.transcript(cx))),
            ))
            .child(self.foot(720., cx))
            .into_any_element()
    }
}
