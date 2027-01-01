//! Not on this system yet.

use futures::channel::mpsc::UnboundedSender;

use super::{Chord, Told};

pub struct Keys;

impl Keys {
    pub fn new(_: [Option<Chord>; 2], _: UnboundedSender<Told>) -> Option<Keys> {
        None
    }

    pub fn want(&self, _: [Option<Chord>; 2]) {}
}

pub fn knows(_: &Chord) -> bool {
    false
}

pub fn corner(_: f32) -> Option<(f32, f32, f32)> {
    None
}
