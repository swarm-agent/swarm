//! The computer that a click is about, right where the click goes: at the buttons of a command, and at the choices of a question.
//! All above them can be scrolled out of sight.

use gpui::prelude::*;
use gpui::{Div, ElementId, Entity, FontWeight, Pixels, Stateful, px};

use crate::app::App;
use crate::kit::*;
use crate::state::Swarm;

/// With less room than this for the computer beside the buttons, it stands above them.
pub const PLACE: f32 = 190.;

/// The name of a computer in so much room. If it is too long, its middle goes: names of servers often differ only at an end.
fn shortened(name: &str, room: Pixels, wide: impl Fn(&str) -> Pixels) -> String {
    let all: Vec<char> = name.chars().collect();
    let part = |n: usize| all[..n.div_ceil(2)].iter().chain(&['…']).chain(&all[all.len() - n / 2..]).collect::<String>();
    if wide(name) <= room { name.into() } else { (2..all.len()).rev().map(part).find(|s| wide(s) <= room).unwrap_or_else(|| part(all.len().min(2))) }
}

impl App {
    /// How wide "Runs on NAME" is with all of the name.
    pub fn named_width(&self, on: &Entity<Swarm>, what: &str, cx: &gpui::App) -> Pixels {
        wide(&self.theme, 13., what, cx) + px(4.) + wide_bold(&self.theme, 13., &self.all.there(on, cx), cx)
    }

    /// "Runs on NAME" in so much room. All of the address is under the mouse.
    pub fn named(&self, id: impl Into<ElementId>, on: &Entity<Swarm>, what: &'static str, room: Pixels, cx: &gpui::App) -> Stateful<Div> {
        let t = self.theme;
        let before = wide(&t, 13., what, cx) + px(4.);
        let there = self.all.there(on, cx);
        let short = shortened(&there, room - before, |text| wide_bold(&t, 13., text, cx));
        let full = Some(on.read(cx).place.server.clone().unwrap_or(there)).filter(|full| *full != short);
        row()
            .id(id)
            .flex_none()
            .gap(px(4.))
            .whitespace_nowrap()
            .child(small(&t, what))
            .child(small(&t, short).text_color(t.text).font_weight(FontWeight::BOLD))
            .when_some(full, |d, full| d.tooltip(self.tip(&full)))
    }
}
