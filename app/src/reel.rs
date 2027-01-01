//! The sound of an answer on its way to the loudspeaker. It can become softer, and quiet, at once and without a
//! hard cut, and later begin again where the sentence began. It knows no loudspeaker, and not why.

/// How loud Swarm is to be: softer while somebody may speak, and quiet when they do.
#[derive(Clone, Copy, Default, PartialEq, Debug)]
pub enum How {
    #[default]
    Loud,
    Soft,
    Quiet,
}

/// So many decibels softer, and in how many decibels for each piece it is loud again: 0.1 seconds.
const SOFT: f32 = 10.;
const RISES: f32 = 1.;

/// Pieces of a hundredth of a second in which it fades: after them it is silent. The first one is over 25
/// decibels softer at its end already.
const FADE: usize = 2;

#[derive(Default)]
pub struct Reel {
    /// All of the sound that came, and how much of it went out.
    all: Vec<i16>,
    at: usize,
    /// Pieces that went out since it is to be quiet, and where it begins again after that.
    quiet: usize,
    again: usize,
    /// It became quiet here before, so it never goes back behind this.
    past: usize,
    /// How many decibels softer it is now.
    softer: f32,
    /// Samples of silence that went out since then.
    silent: u64,
}

impl Reel {
    pub fn came(&mut self, sound: &[i16]) {
        self.all.extend_from_slice(sound);
    }

    /// Samples that came and did not go out.
    pub fn left(&self) -> usize {
        self.all.len() - self.at
    }

    /// So many went out.
    pub fn wrote(&self) -> u64 {
        self.at as u64
    }

    /// The next piece, of at most so many samples. While it is to be quiet there is always one.
    pub fn next(&mut self, one: usize, how: How) -> Vec<i16> {
        let quiet = how == How::Quiet;
        if quiet && self.quiet == 0 {
            // Twice at the same place would be for ever, if something there sounds like a voice.
            self.again = Some(self.pause(one)).filter(|p| *p > self.past).unwrap_or(self.at);
            self.past = self.at;
        } else if !quiet && self.quiet > 0 {
            self.at = self.again;
            self.softer = 30.;
        }
        let begins = !quiet && self.quiet > 0;
        self.quiet = if quiet { self.quiet + 1 } else { 0 };
        if self.quiet > FADE {
            self.silent += one as u64;
            return vec![0; one];
        }
        let end = (self.at + one).min(self.all.len());
        let mut piece = self.all[self.at..end].to_vec();
        self.at = end;
        self.silent = 0;
        let was = self.softer;
        self.softer = match how {
            How::Quiet => was + 30.,
            How::Soft => SOFT,
            How::Loud if begins => 0.,
            How::Loud => (was - RISES).max(0.),
        };
        if was > 0. || self.softer > 0. {
            let n = piece.len() as f32;
            for (i, s) in piece.iter_mut().enumerate() {
                // The same number of decibels each moment.
                let by = 10f32.powf(-(was + (self.softer - was) * i as f32 / n) / 20.);
                *s = (*s as f32 * by) as i16;
            }
        }
        if quiet {
            piece.resize(one, 0);
        }
        piece
    }

    /// Where the last pause of 0.1 seconds before now ends: a voice makes one at a comma or a full stop.
    fn pause(&self, one: usize) -> usize {
        let mut soft = 0;
        for (n, piece) in self.all[..self.at].chunks(one).enumerate().rev() {
            soft = if piece.iter().all(|s| s.unsigned_abs() < 120) { soft + 1 } else { 0 };
            if soft == 10 {
                return (n + soft - 1) * one;
            }
        }
        0
    }

    /// Of the samples that wait in the loudspeaker, how many are of the answer.
    pub fn waits(&self, waits: u64) -> u64 {
        waits.saturating_sub(self.silent)
    }
}
