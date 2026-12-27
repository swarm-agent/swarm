//! Takes out what is too deep for a voice: a microphone can have an offset and a rumble that nobody hears, and
//! that are louder than who speaks. All that a microphone gives goes through this first.

use std::f64::consts::{PI, SQRT_2};

/// What is below so many hertz becomes softer, by 12 decibels for each half.
const DEEP: f64 = 100.;
/// From here on a sample is cut off. It stays as it is, because who takes the echo out has to know it.
const CUT: u16 = 32_700;

/// For one microphone, from when it is turned on: it goes on from piece to piece.
pub struct Deep {
    /// The two samples before, as they came and as they went.
    came: [f64; 2],
    went: [f64; 2],
    now: f64,
    before: [f64; 2],
    begun: bool,
}

impl Deep {
    pub fn new(rate: u32) -> Deep {
        let turn = 2. * PI * DEEP / rate as f64;
        let (cos, part) = (turn.cos(), turn.sin() / SQRT_2);
        let all = 1. + part;
        Deep { came: [0.; 2], went: [0.; 2], now: (1. + cos) / 2. / all, before: [2. * cos / all, (part - 1.) / all], begun: false }
    }

    pub fn out(&mut self, sound: &mut [i16]) {
        // As if the offset had always been there, or it would be a bang. It is the mean of the first piece: one sample alone can be of a
        // voice that is there already, and that would be a bang too. Before its first sound a microphone can give zeros.
        let from = if self.begun { 0 } else { sound.iter().position(|s| *s != 0).unwrap_or(sound.len()) };
        let sound = &mut sound[from..];
        if !self.begun && !sound.is_empty() {
            let mean = sound.iter().map(|s| *s as f64).sum::<f64>() / sound.len() as f64;
            (self.came, self.begun) = ([mean; 2], true);
        }
        for s in sound {
            let new = *s as f64;
            let out = self.now * (new - 2. * self.came[0] + self.came[1]) + self.before[0] * self.went[0] + self.before[1] * self.went[1];
            (self.came, self.went) = ([new, self.came[0]], [out, self.went[0]]);
            if s.unsigned_abs() < CUT {
                *s = out.round() as i16;
            }
        }
    }
}
