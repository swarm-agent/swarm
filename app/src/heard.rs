//! How far a text that is read aloud has come: the letter that is heard now, and how loud it is. The
//! service says with which sound a piece of the text begins. Within a piece the letters share its
//! sound without the pauses in it, so spaces do not count. Nothing here knows about a loudspeaker or a window.

use std::time::{Duration, Instant};

/// How loud it is is known for so many parts of a second.
const PARTS: u64 = 50;
/// Letters a second, while nobody knows how long the sound of a piece will be. Rather slow: words
/// that light up before they are heard are worse than late ones.
const PACE: f32 = 11.;
/// What was written so short a time ago is heard now, if the loudspeaker says that nothing waits in it.
const JUST: Duration = Duration::from_millis(110);

fn letters(text: &str) -> usize {
    text.chars().filter(|c| !c.is_whitespace()).count()
}

/// Where the word ends whose letter at this place is heard. Before the first letter there is none.
pub fn word(text: &str, heard: usize) -> usize {
    if heard == 0 { 0 } else { text.get(heard..).and_then(|t| t.find(char::is_whitespace)).map_or(text.len(), |n| heard + n) }
}

struct Piece {
    /// Where it is in the text, and how many letters it has.
    from: usize,
    letters: usize,
    /// Its first sample.
    start: u64,
}

#[derive(Default)]
pub struct Course {
    rate: u64,
    text: String,
    pieces: Vec<Piece>,
    /// The service says which piece a sound is of. If not, all of the text is one.
    knows: bool,
    /// From 0 to 1, for each part of a second that is whole, and the samples of the next one.
    loud: Vec<f32>,
    open: Vec<i16>,
    /// Samples that came, and that went to the loudspeaker.
    came: u64,
    wrote: u64,
    /// So many were played at that time.
    played: Option<(Instant, u64)>,
    /// All of the sound is there.
    over: bool,
}

impl Course {
    pub fn begin(&mut self, rate: u32) {
        *self = Course { rate: rate.into(), text: std::mem::take(&mut self.text), ..Course::default() };
    }

    pub fn says(&mut self, more: &str) {
        self.text += more;
        if let (false, Some(p)) = (self.knows, self.pieces.first_mut()) {
            p.letters = letters(&self.text);
        }
    }

    /// The next sound, with the piece that begins with it. `level` says how loud a part is.
    pub fn came(&mut self, sound: &[i16], said: Option<&str>, level: impl Fn(&[i16]) -> f32) {
        if let Some(said) = said {
            let end = self.pieces.last().map_or(0, |p| self.after(p.from, p.letters));
            let from = self.text[end..].find(said).map_or(end, |at| end + at);
            self.pieces.push(Piece { from, letters: letters(said), start: self.came });
            self.knows = true;
        } else if self.pieces.is_empty() {
            self.pieces.push(Piece { from: 0, letters: letters(&self.text), start: 0 });
        }
        self.came += sound.len() as u64;
        self.open.extend_from_slice(sound);
        let one = (self.rate / PARTS).max(1) as usize;
        let whole = self.open.len() / one * one;
        self.loud.extend(self.open.drain(..whole).as_slice().chunks(one).map(level));
    }

    pub fn is_over(&mut self) {
        self.over = true;
    }

    /// Whether the service says with which sound a piece begins.
    pub fn knows(&self) -> bool {
        self.knows
    }

    /// Seconds of sound that came and did not go to the loudspeaker yet.
    pub fn waits(&self) -> f32 {
        (self.came - self.wrote) as f32 / self.rate.max(1) as f32
    }

    /// So many samples went to the loudspeaker until now, and the last of them wait in it.
    pub fn wrote(&mut self, wrote: u64, waits: u64) {
        (self.wrote, self.played) = (wrote, Some((Instant::now(), wrote.saturating_sub(waits))));
    }

    /// Seconds that were heard, and seconds of all that came.
    pub fn passed(&self) -> (f32, f32) {
        let rate = self.rate.max(1) as f32;
        (self.at().unwrap_or(0) as f32 / rate, self.came as f32 / rate)
    }

    /// The sample that is heard now.
    fn at(&self) -> Option<u64> {
        let (when, played) = self.played?;
        Some(self.wrote.min(played + (when.elapsed().as_secs_f64() * self.rate as f64) as u64))
    }

    /// How loud it is now.
    pub fn level(&self) -> f32 {
        let (Some(at), Some((when, _))) = (self.at(), self.played) else { return 0. };
        if at >= self.wrote && when.elapsed() > JUST {
            return 0.;
        }
        let at = at.min(self.wrote.saturating_sub(1));
        let part = (at * PARTS / self.rate) as usize;
        // As long as a bar: a shorter pause in a word is none.
        self.loud.iter().take(part + 1).skip(part.saturating_sub(2)).fold(0., |a, b| a.max(*b))
    }

    /// The place in the text of the letter that is heard now. None before the first.
    pub fn heard(&self) -> Option<usize> {
        let at = self.at().filter(|at| *at > 0)?;
        let i = self.pieces.iter().rposition(|p| p.start <= at)?;
        let p = &self.pieces[i];
        let next = self.pieces.get(i + 1).map(|n| n.start);
        let passed = self.sounding(p.start, at);
        let mut all = self.sounding(p.start, next.unwrap_or(self.came));
        if next.is_none() && !self.over {
            all = all.max(p.letters as f32 / self.pace(i));
        }
        let share = if all > 0. { (passed / all).min(1.) } else { 1. };
        Some(self.after(p.from, (p.letters as f32 * share) as usize))
    }

    /// Letters a second in the pieces before this one.
    fn pace(&self, i: usize) -> f32 {
        let (Some(first), Some(this)) = (self.pieces.first(), self.pieces.get(i).filter(|_| i > 0)) else { return PACE };
        let took = self.sounding(first.start, this.start);
        let letters: usize = self.pieces[..i].iter().map(|p| p.letters).sum();
        if took > 1. { letters as f32 / took } else { PACE }
    }

    /// Seconds between two samples in which there is a sound.
    fn sounding(&self, from: u64, to: u64) -> f32 {
        let one = (self.rate / PARTS).max(1);
        let (first, last) = (from / one, to / one);
        let count = self.loud.iter().take(last as usize).skip(first as usize).filter(|l| **l > 0.).count();
        let rest = if self.loud.get(last as usize).is_none_or(|l| *l > 0.) { (to % one) as f32 / one as f32 } else { 0. };
        (count as f32 + rest) / PARTS as f32
    }

    /// The place so many letters after another.
    fn after(&self, from: usize, letters: usize) -> usize {
        self.text[from..].char_indices().filter(|(_, c)| !c.is_whitespace()).nth(letters).map_or(self.text.len(), |(i, _)| from + i)
    }
}
