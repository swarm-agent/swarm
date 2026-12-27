//! Not on this system yet.

use futures::channel::mpsc::UnboundedSender;

use super::Told;

pub struct Keys;

impl Keys {
    pub fn new(_: UnboundedSender<Told>) -> Option<Keys> {
        None
    }

    pub fn again(&self) {}
}
