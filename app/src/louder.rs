//! How loud Swarm's own voice would be in the microphone at each moment, from what was played, how late that comes and how
//! much of it is heard. What is louder than that is somebody else, whether or not src/echo.rs knows the echo by then.

use std::collections::VecDeque;

use crate::echo::{LATEST, RATE};

/// Pieces of a hundredth of a second, and so many of them are kept.
const PIECE: usize = RATE as usize / 100;
const KEPT: usize = LATEST / 10 + 40;
/// An echo is looked for around the time at which it was found: a room makes it longer, and a network moves it.
const AROUND: (usize, usize) = (8, 25);
/// Where it surely comes at that time it is not earlier than this, and in a room each piece after it is so many decibels softer.
const EARLY: usize = 1;
const FADES: f32 = 1.5;

pub struct Louder {
    /// How loud each piece was that was played, in decibels, and what is no whole piece yet: samples and their squares.
    played: VecDeque<f32>,
    part: (usize, f64),
    /// How much louder the echo is than what was played, and how many pieces later it comes.
    echo: Option<(f32, usize)>,
    /// The loudest that the echo was lately.
    ever: f32,
}

impl Louder {
    pub fn new() -> Louder {
        Louder { played: VecDeque::new(), part: (0, 0.), echo: None, ever: -90. }
    }

    /// What was played beside what the microphone hears now.
    pub fn played(&mut self, sound: &[f32]) {
        for s in sound {
            self.part = (self.part.0 + 1, self.part.1 + (*s as f64 / 32768.).powi(2));
            if self.part.0 == PIECE {
                self.played.push_back((10. * (self.part.1 / PIECE as f64).max(1e-9).log10()) as f32);
                self.part = (0, 0.);
                if self.played.len() > KEPT {
                    self.played.pop_front();
                }
            }
        }
    }

    /// Swarm's voice was found in what is heard: so much louder than it was played, and so many milliseconds later. The person
    /// can have spoken too, so it is believed slowly that it is softer, and soon that it is louder.
    pub fn found(&mut self, louder: f32, late: usize) {
        let was = self.echo.map_or(louder, |e| e.0);
        self.echo = Some((was + (louder - was) * if louder > was { 0.3 } else { 0.1 }, late / 10));
    }

    /// How loud the echo can be in the last so many samples, and how loud it is if it comes when it was found. None if it was not found yet.
    pub fn most(&mut self, samples: usize) -> Option<(f32, f32)> {
        let (louder, late) = self.echo?;
        let to = self.played.len().saturating_sub(late.saturating_sub(AROUND.0));
        let from = self.played.len().saturating_sub(late + AROUND.1 + samples / PIECE);
        let most = self.played.range(from..to).copied().fold(-90., f32::max) + louder;
        // A decibel less in 10 seconds: somebody can have made it softer.
        self.ever = most.max(self.ever - samples as f32 / RATE as f32 / 10.);
        let last = (self.played.len() + EARLY).saturating_sub(late).min(self.played.len());
        // The pieces that are heard now are as loud as they were played, and those before them fade.
        let now = samples / PIECE + 2 * EARLY;
        let near = (from.min(last)..last).map(|i| self.played[i] - FADES * (last - 1 - i).saturating_sub(now) as f32).fold(-90., f32::max) + louder;
        Some((most, near))
    }

    /// How loud it ever was.
    pub fn ever(&self) -> f32 {
        self.ever
    }

    /// How many milliseconds later than it is played Swarm is heard.
    pub fn late(&self) -> Option<usize> {
        self.echo.map(|e| e.1 * 10)
    }
}
