//! What the microphone hears in a talk. Swarm's own voice goes out of it (src/echo.rs), and what is left says
//! when the person speaks, when they pause and when they talk over Swarm. It knows no device, no window
//! and no words: who has the sound gives it, and does what comes back.

use std::collections::VecDeque;
use std::time::{Duration, Instant};

use crate::echo::Echo;
use crate::finished::voiced::{VOICE, Voiced};

pub use crate::echo::RATE;

const SECOND: usize = RATE as usize;
/// A pause begins this long after the last voice.
const PAUSE: usize = SECOND / 5;
/// The person talks over Swarm: so many of the last pieces of 16 milliseconds are a voice, that is 0.3 seconds.
const OVER: (u32, u32) = (16, 28);
/// Right after Swarm less is enough: a short answer is one word.
const AFTER: (u32, u32) = (6, 8);
/// Swarm's voice can come out of the microphone this long after it was played.
const LATE: Duration = Duration::from_millis(1200);
/// A pause in what Swarm says is no end.
const REST: Duration = Duration::from_millis(1000);
/// What was heard so long before a voice was noticed goes along with it: the beginning of the first word.
const BEFORE: usize = SECOND * 6 / 10;
/// The most of a turn that is kept, for who judges whether it is over.
const TURN: usize = SECOND * 10;

/// The echo is trusted after so many seconds in which this many decibels of it went, and as long as it is not
/// noticed in what is left.
const TRUST: f32 = 1.;
const GONE: f32 = 12.;
/// Nothing of Swarm is heard at all, as with headphones, after so many seconds in which it is no louder than this.
const NOTHING: f32 = -52.;
const APART: f32 = 2.5;

/// So many decibels softer than the person speaks, a voice beside Swarm's is a rest of that. And what is no voice at all.
const SOFTER: f32 = if PLAIN { 12. } else { 24. };
const FAINT: f32 = -58.;
/// Swarm's voice that is no softer than this below the person's is an echo that is not known.
const LEAKS: f32 = 10.;

/// Looks for a voice before the last step of AEC3, which takes the rest of the echo and most of the person with it.
const PLAIN: bool = true;

pub enum News {
    /// The person makes a pause, or has finished: this is the turn until now.
    Pause(Vec<i16>),
    /// They talk over Swarm, which has to be quiet now.
    Over,
}

pub struct Ears {
    echo: Echo,
    voiced: Voiced,
    leak: Leak,
    /// Whether the last pieces were a voice, one bit each.
    voices: u32,
    /// When there was a voice last, and how much came since then.
    voice: Option<Instant>,
    since: usize,
    /// That pause was told.
    told: bool,
    turn: VecDeque<i16>,
    /// What did not go on, to be sent after all.
    kept: VecDeque<i16>,
    /// Until when Swarm's voice comes out of the loudspeaker.
    sounds: Option<Instant>,
    /// Swarm has to be quiet, because somebody talks over it.
    quiet: bool,
    /// The person speaks although Swarm's voice can still be heard.
    open: bool,
    /// Seconds with and without its echo, while it speaks, and whether the echo is known.
    good: f32,
    silent: f32,
    trusted: bool,
    /// Pieces in a row in which it was noticed after all.
    leaks: usize,
    /// Nobody can talk over it.
    deaf: bool,
    /// How loud the last piece was, in decibels, and how loud the person speaks.
    loud: f32,
    person: f32,
}

/// In decibels: 0 is the most.
fn db(sound: impl Iterator<Item = f32>) -> f32 {
    let (sum, n) = sound.fold((0f64, 0), |(sum, n), s| (sum + (s as f64 / 32768.).powi(2), n + 1));
    (10. * (sum / n.max(1) as f64).max(1e-9).log10()) as f32
}

impl Ears {
    pub fn new() -> Ears {
        Ears {
            echo: Echo::new(),
            voiced: Voiced::new(),
            leak: Leak::new(),
            voices: 0,
            voice: None,
            since: 0,
            told: true,
            turn: VecDeque::new(),
            kept: VecDeque::new(),
            sounds: None,
            quiet: false,
            open: false,
            good: 0.,
            silent: 0.,
            trusted: false,
            leaks: 0,
            deaf: false,
            loud: -90.,
            person: FAINT,
        }
    }

    /// This went to the loudspeaker just now, and so many samples wait in it.
    pub fn played(&mut self, sound: &[i16], rate: u32, waits: u64, now: Instant) {
        self.echo.played(sound, rate, waits, now);
        if sound.iter().any(|s| *s != 0) {
            if !self.plays(now) {
                // Whoever speaks at that moment goes on.
                self.open = self.voice.is_some_and(|v| now.saturating_duration_since(v) < Duration::from_millis(100));
                self.turn.clear();
            }
            self.sounds = Some(now + Duration::from_secs_f64(waits as f64 / rate as f64));
        }
    }

    /// Swarm says nothing more now.
    pub fn ends(&mut self, now: Instant) {
        self.sounds = self.sounds.map(|s| s.min(now).checked_sub(REST).unwrap_or(s));
        self.quiet = false;
    }

    /// Whether Swarm speaks, also in a short pause.
    fn plays(&self, now: Instant) -> bool {
        self.quiet || self.sounds.is_some_and(|s| now < s + REST)
    }

    pub fn is_quiet(&self) -> bool {
        self.quiet
    }

    /// Without this the words can have Swarm's among them.
    pub fn is_trusted(&self) -> bool {
        self.trusted
    }

    /// Swarm speaks again: nobody wanted to say anything.
    pub fn go_on(&mut self, now: Instant) {
        (self.quiet, self.open, self.voices) = (false, false, 0);
        self.sounds = Some(now);
    }

    /// Nothing is heard while Swarm speaks, from now on.
    pub fn is_deaf(&mut self, deaf: bool) {
        self.deaf = deaf;
    }

    /// When the person's voice was heard last.
    pub fn voice(&self) -> Option<Instant> {
        self.voice
    }

    /// How loud the microphone was last, without Swarm.
    pub fn loud(&self) -> f32 {
        self.loud
    }

    /// What the microphone heard: gives what goes to who makes words of it, and what happened. With a voice over
    /// Swarm's more comes back than went in, because its beginning was held back.
    pub fn heard(&mut self, sound: &[i16], now: Instant) -> (Vec<i16>, Option<News>) {
        let clean = self.echo.heard(sound, now);
        let rest = db(clean.iter().map(|s| *s as f32));
        // Before the last step the voice is whole, but so much of Swarm is in it that it stops itself all the time.
        let plain = if PLAIN { std::mem::take(&mut self.echo.plain) } else { clean.clone() };
        self.leak.hear(&self.echo.beside, &plain);
        self.loud = db(plain.iter().map(|s| *s as f32));
        let plays = self.plays(now);
        let echoes = plays || self.sounds.is_some_and(|s| now < s + REST + LATE);
        if self.sounds.is_some_and(|s| now < s) {
            self.learn(db(sound.iter().map(|s| *s as f32)), rest, clean.len());
        }

        let mut voiced = 0;
        for v in self.voiced.hear(&plain) {
            let is = v >= VOICE && self.loud > if echoes { (self.person - SOFTER).max(FAINT) } else { FAINT };
            voiced += u32::from(is);
            self.voices = self.voices << 1 | u32::from(is);
        }
        let run = |(least, of): (u32, u32)| (self.voices & ((1 << of) - 1)).count_ones() >= least;
        let speaks = run(if plays { OVER } else { AFTER });
        // Much of Swarm is still in it, so what sounds like a voice can be Swarm itself.
        let own = echoes && !self.open && speaks && self.leak.is_own();
        // The echo is known no more, if it is also in what has no echo.
        self.leaks = if own && rest > self.person - LEAKS { self.leaks + 1 } else { 0 };
        if self.leaks >= 4 {
            (self.trusted, self.good, self.silent) = (false, 0., 0.);
        }
        if voiced > 0 && !echoes {
            // Loud words count more: a voice goes up and down.
            self.person += (self.loud - self.person) * if self.loud > self.person { 0.3 } else { 0.02 };
        }
        // One moment alone can be a key or a breath.
        if voiced > 0 && if echoes && !self.open { speaks && !own } else { self.voices & (self.voices >> 1) & 3 != 0 } {
            (self.voice, self.since, self.told) = (Some(now), 0, false);
        } else {
            self.since += clean.len();
        }

        let mut news = None;
        let was = self.open;
        if echoes && speaks && !own && !self.open && (self.trusted || !plays) && !(plays && self.deaf) {
            self.open = true;
            if plays {
                self.quiet = true;
                news = Some(News::Over);
            }
        }
        // Until the echo is known all of it goes on, and who has the words looks whose they are.
        let goes = !echoes || self.open || !self.trusted && !(plays && self.deaf);
        if !echoes {
            self.open = false;
        }
        let clean = if self.trusted { plain } else { clean };
        let out = if !goes {
            self.kept.extend(&clean);
            let more = self.kept.len().saturating_sub(BEFORE);
            self.kept.drain(..more);
            vec![0; clean.len()]
        } else if self.open && !was {
            self.kept.drain(..).chain(clean).collect()
        } else {
            self.kept.clear();
            clean
        };
        if !plays || self.open {
            self.turn.extend(&out);
            let more = self.turn.len().saturating_sub(TURN);
            self.turn.drain(..more);
        }
        if !self.told && self.since >= PAUSE && (!plays || self.open) {
            self.told = true;
            news = news.or(Some(News::Pause(self.turn.iter().copied().collect())));
        }
        (out, news)
    }

    /// How well the echo goes, from one piece in which Swarm speaks.
    fn learn(&mut self, before: f32, after: f32, samples: usize) {
        let took = samples as f32 / RATE as f32;
        if before < NOTHING {
            self.silent += took;
        } else {
            self.silent = 0.;
            let gone = before - after;
            // While the person speaks too less of it goes, and that says nothing.
            if gone >= GONE || after < NOTHING {
                self.good += took;
            }
        }
        self.trusted |= self.good >= TRUST || self.silent >= APART;
    }
}

/// What is left is compared with what was played, at a quarter of the rate: the low half of a voice is enough. So
/// long a piece of it, with what was played up to so much earlier.
const FOURTH: usize = 4;
const LOOKS: usize = SECOND / FOURTH * 35 / 100;
const BACK: usize = SECOND / FOURTH * 115 / 100;
/// From here on it is the same voice: 1 is all the same, and 0 has nothing to do with it.
const SAME: f32 = if PLAIN { 0.22 } else { 0.3 };

/// Whether what is left is Swarm's own voice: then it has the same waves, a while later.
struct Leak {
    played: Waves,
    left: Waves,
}

#[derive(Default)]
struct Waves {
    /// The last samples, for the next one at the lower rate, and that before it.
    last: [f32; 2 * FOURTH],
    n: usize,
    before: f32,
    all: VecDeque<f32>,
}

impl Waves {
    fn hear(&mut self, sound: impl Iterator<Item = f32>) {
        for s in sound {
            self.last[self.n % (2 * FOURTH)] = s;
            self.n += 1;
            if self.n % FOURTH == 0 {
                let mean = self.last.iter().sum::<f32>() / self.last.len() as f32;
                // The high ones count as much as the low ones, which are louder in each voice.
                self.all.push_back(mean - self.before);
                self.before = mean;
                if self.all.len() > LOOKS + BACK {
                    self.all.pop_front();
                }
            }
        }
    }
}

impl Leak {
    fn new() -> Leak {
        Leak { played: Waves::default(), left: Waves::default() }
    }

    fn hear(&mut self, played: &[f32], left: &[i16]) {
        self.played.hear(played.iter().copied());
        self.left.hear(left.iter().map(|s| *s as f32));
    }

    fn is_own(&mut self) -> bool {
        self.same() >= SAME
    }

    /// How much the last sound is like what was played, at the time at which it is most like it.
    fn same(&mut self) -> f32 {
        let (left, played) = (self.left.all.make_contiguous(), self.played.all.make_contiguous());
        let n = left.len().min(played.len());
        if n < LOOKS {
            return 0.;
        }
        let left = &left[left.len() - LOOKS..];
        let played = &played[played.len() - n..];
        // In parts, so that the processor does many at once.
        let dot = |a: &[f32], b: &[f32]| {
            let mut sums = [0f32; 16];
            for (a, b) in a.chunks_exact(16).zip(b.chunks_exact(16)) {
                for i in 0..16 {
                    sums[i] += a[i] * b[i];
                }
            }
            sums.iter().sum::<f32>()
        };
        let own = dot(left, left);
        played.windows(LOOKS).map(|p| dot(left, p).abs() / (own * dot(p, p)).sqrt().max(1.)).fold(0., f32::max)
    }
}
