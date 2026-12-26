//! What Whisper sees of a sound: how strong each of 80 pitches is, 100 times a second, for the last 8 seconds.
//! It has to be the same as in Python's `WhisperFeatureExtractor`, because the model learned with that.

use std::f32::consts::PI;

use super::RATE;

pub const MELS: usize = 80;
pub const FRAMES: usize = 800;
const STEP: usize = RATE / 100;
const LONG: usize = FRAMES * STEP;
/// Samples that are looked at together, and the frequencies that come out.
const WINDOW: usize = 400;
const BINS: usize = WINDOW / 2 + 1;

type Complex = (f32, f32);

pub struct Picture {
    window: Vec<f32>,
    /// One round of the circle, in as many steps as the window has.
    circle: Vec<Complex>,
    /// For each pitch the first frequency that counts, and how much it and the next ones do.
    pitches: Vec<(usize, Vec<f32>)>,
}

impl Picture {
    pub fn new() -> Picture {
        let turn = |i: usize| 2. * PI * i as f32 / WINDOW as f32;
        Picture {
            window: (0..WINDOW).map(|i| 0.5 - 0.5 * turn(i).cos()).collect(),
            circle: (0..WINDOW).map(|i| (turn(i).cos(), -turn(i).sin())).collect(),
            pitches: pitches(),
        }
    }

    /// The end of the sound, with zeros in front if it is short: pitch after pitch, each with all its moments.
    pub fn of(&self, sound: &[i16]) -> Vec<f32> {
        let end = &sound[sound.len().saturating_sub(LONG)..];
        let mean = end.iter().map(|s| f64::from(*s)).sum::<f64>() / LONG as f64;
        let spread = end.iter().map(|s| f64::from(*s).powi(2)).sum::<f64>() / LONG as f64 - mean * mean;
        // As with samples from -1 to 1, where Python adds 1e-7.
        let one = (spread + 1e-7 * 32768. * 32768.).sqrt();
        // Half a window more at each side, as in a mirror.
        let half = WINDOW / 2;
        let mut all = vec![(-mean / one) as f32; LONG + WINDOW];
        for (to, s) in all[half + LONG - end.len()..].iter_mut().zip(end) {
            *to = ((f64::from(*s) - mean) / one) as f32;
        }
        for i in 1..=half {
            all[half - i] = all[half + i];
            all[half + LONG - 1 + i] = all[half + LONG - 1 - i];
        }

        let mut out = vec![0f32; MELS * FRAMES];
        let mut most = f32::MIN;
        let (mut from, mut to) = (vec![(0., 0.); WINDOW], vec![(0., 0.); WINDOW]);
        let mut power = [[0f32; BINS]; 2];
        // Two moments at once, one as the real and one as the imaginary part.
        for at in (0..FRAMES).step_by(2) {
            let (a, b) = (&all[at * STEP..], &all[(at + 1) * STEP..]);
            for i in 0..WINDOW {
                from[i] = (a[i] * self.window[i], b[i] * self.window[i]);
            }
            self.waves(&from, 1, &mut to);
            for i in 0..BINS {
                let ((r, m), (s, n)) = (to[i], to[(WINDOW - i) % WINDOW]);
                power[0][i] = ((r + s).powi(2) + (m - n).powi(2)) / 4.;
                power[1][i] = ((m + n).powi(2) + (s - r).powi(2)) / 4.;
            }
            for (side, power) in power.iter().enumerate() {
                for (pitch, (first, share)) in self.pitches.iter().enumerate() {
                    let sum: f32 = share.iter().zip(&power[*first..]).map(|(a, b)| a * b).sum();
                    let v = sum.max(1e-10).log10();
                    most = most.max(v);
                    out[pitch * FRAMES + at + side] = v;
                }
            }
        }
        for v in &mut out {
            *v = (v.max(most - 8.) + 4.) / 4.;
        }
        out
    }

    /// The Fourier transform of every `skip`th number of `from`, as many as `to` has.
    fn waves(&self, from: &[Complex], skip: usize, to: &mut [Complex]) {
        let n = to.len();
        let parts = if n % 2 == 0 { 2 } else { 5 };
        let m = n / parts;
        for (p, to) in to.chunks_mut(m).enumerate() {
            if m == 1 {
                to[0] = from[p * skip];
            } else {
                self.waves(&from[p * skip..], skip * parts, to);
            }
        }
        if parts == 2 {
            for k in 0..m {
                let ((a, b), (r, i), (c, s)) = (to[k], to[m + k], self.circle[k * skip]);
                let (r, i) = (r * c - i * s, r * s + i * c);
                (to[k], to[m + k]) = ((a + r, b + i), (a - r, b - i));
            }
            return;
        }
        for k in 0..m {
            let mut old = [(0., 0.); 5];
            for (p, old) in old[..parts].iter_mut().enumerate() {
                *old = to[p * m + k];
            }
            for q in 0..parts {
                let mut sum = old[0];
                for (p, (r, i)) in old[..parts].iter().enumerate().skip(1) {
                    let (c, s) = self.circle[p * (k + q * m) * skip % WINDOW];
                    sum = (sum.0 + r * c - i * s, sum.1 + r * s + i * c);
                }
                to[q * m + k] = sum;
            }
        }
    }
}

/// The pitches of Slaney, as in librosa: even steps up to 1000 Hz, then each higher by the same share.
fn pitches() -> Vec<(usize, Vec<f32>)> {
    const EVEN: f64 = 200. / 3.;
    let above = 6.4f64.ln() / 27.;
    let pitch = |hz: f64| if hz < 1000. { hz / EVEN } else { 15. + (hz / 1000.).ln() / above };
    let hz = |pitch: f64| if pitch < 15. { pitch * EVEN } else { 1000. * ((pitch - 15.) * above).exp() };
    let top = pitch(RATE as f64 / 2.);
    let edge: Vec<f64> = (0..MELS + 2).map(|i| hz(top * i as f64 / (MELS + 1) as f64)).collect();
    let mut all = vec![];
    for e in edge.windows(3) {
        let share = |bin: usize| {
            let f = (bin * RATE) as f64 / WINDOW as f64;
            ((f - e[0]) / (e[1] - e[0])).min((e[2] - f) / (e[2] - e[1])).max(0.) * 2. / (e[2] - e[0])
        };
        let first = (0..BINS).find(|b| share(*b) > 0.).unwrap_or(0);
        all.push((first, (first..BINS).map(share).take_while(|s| *s > 0.).map(|s| s as f32).collect()));
    }
    all
}
