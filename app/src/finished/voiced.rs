//! Whether a sound is a voice: not a breath, a keyboard or a fan, however loud they are.

use earshot::Detector;

/// From this on it is a voice. At 0.5 a breath passes twice as often, at 0.7 twice as much of a voice is missed.
pub const VOICE: f32 = 0.6;
/// It looks at so many samples at a time: 16 milliseconds.
pub const PIECE: usize = 256;

pub struct Voiced {
    detector: Box<Detector>,
    /// What is left of the last sound, too short for a look.
    rest: Vec<i16>,
}

impl Voiced {
    pub fn new() -> Voiced {
        Voiced { detector: Box::new(Detector::default()), rest: vec![] }
    }

    /// Takes the next sound, of any length, one channel at [`RATE`](super::RATE). For each piece that is
    /// whole now it says how sure it is that somebody speaks in it, from 0 to 1.
    pub fn hear(&mut self, sound: &[i16]) -> Vec<f32> {
        self.rest.extend(sound);
        let whole = self.rest.len() / PIECE * PIECE;
        let sure = self.rest[..whole].chunks(PIECE).map(|p| self.detector.predict_i16(p)).collect();
        self.rest.drain(..whole);
        sure
    }
}
