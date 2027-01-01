//! Measures talking over Swarm: `src/ears.rs`, `src/over.rs` and `src/reel.rs` with a loudspeaker, a room and a microphone
//! that are made up, as the app uses them. Swarm speaks for five minutes, first while nobody says anything,
//! and then somebody does all the time.
//!
//!     cargo run --release --example over -- ../bench/finished
//!
//! The voices are those of `bench/finished`, made by a computer. Who hears words is made up too: it gets a word if that
//! is louder than all else in what the app sends, of the person and of Swarm, a third of a second later. When Swarm's
//! voice is overdriven, it also gets those of it that are less clear, but as another word. What the app would send as the person's is counted.
//!
//! After that `first.rs` has somebody talk over the first answer; FIRST=1 does only that. And `whole.rs` has them say a whole sentence, WHOLE=1, and `leaves.rs` has them stop
//! Swarm with Escape, leave voice mode or open it, and speak right then, LEAVES=1. In `opens.rs` Swarm speaks before anybody has, OPENS=1.
//!
//! The microphone has an offset and a rumble that nobody hears, as a real one had. STILL=1 leaves them out.

#![allow(dead_code)] // not everything is measured
#[path = "../../src/deep.rs"]
mod deep;
#[path = "../../src/ears.rs"]
mod ears;
#[path = "../../src/echo.rs"]
mod echo;
#[path = "../../src/finished/mod.rs"]
mod finished;
mod first;
mod leaves;
#[path = "../../src/heard.rs"]
mod heard;
#[path = "../../src/louder.rs"]
mod louder;
mod opens;
#[path = "../../src/over.rs"]
mod over;
#[path = "../../src/own.rs"]
mod own;
#[path = "../../src/reel.rs"]
mod reel;
mod whole;

use std::collections::VecDeque;
use std::f64::consts::PI;
use std::path::Path;
use std::time::{Duration, Instant};

use deep::Deep;
use ears::{Ears, News};
use heard::Course;
use over::Over;
use reel::{How, Reel};

const R: usize = 16_000;
const VOICE: usize = 24_000;
/// What the loudspeaker holds, a piece for it and one of the microphone, in seconds.
const HOLDS: f64 = 0.08;
const ONE: usize = VOICE / 100;
const PIECE: usize = R / 40;
/// The person at the microphone, and its noise, in decibels of full scale.
const PERSON: f64 = -30.;
const NOISE: f64 = -65.;
/// What the microphone gives without any sound, of full scale, as measured with a real one: an offset, by how much at most it wanders from
/// second to second, and a rumble below so many hertz, with a swell every so many seconds that is so many times as strong.
const OFFSET: f64 = 0.043;
const WANDERS: f64 = 0.005;
const RUMBLE: f64 = 0.003;
const BELOW: f64 = 20.;
const SWELL: (f64, f64) = (12., 4.);
/// Who hears words hears nothing below so many hertz.
const DEEP: f64 = 60.;
/// In a talk they compare from here on: the filters of the app move the waves of a deep voice, which no ear minds, and a word like "okay" is little more.
const WAVES: f64 = 200.;
/// From the end of a word until it is known.
const KNOWN: f64 = 0.35;
/// A word of which more than this is in the sound is heard, and one of Swarm's from the second on as one of these: a real
/// recognizer made them of Swarm's voice when that was overdriven.
const CLEARLY: f64 = 0.5;
const BADLY: f64 = 0.2;
/// Two of them say stop.
const WRONG: [&str; 12] = ["next", "you", "an", "is", "no", "processed", "I", "think", "wait", "the", "want", "to"];
/// Swarm said "any more" and "files", and this was heard.
const OTHERS: [&str; 2] = ["anymore", "life"];
/// The app sends nothing that is older than this, in samples. It is more than `LONGEST` in `ears.rs`.
const HELD: usize = R * 21 / 10;
fn long() -> f64 {
    std::env::var("LONG").ok().and_then(|l| l.parse().ok()).unwrap_or(300.)
}

struct Way {
    name: &'static str,
    late: f64,
    /// Pieces come up to so much later, in bursts.
    uneven: f64,
    /// How much faster the clock of the microphone is, and every so many seconds the sound of so many is lost or there twice.
    clock: f64,
    jumps: Option<(f64, f64)>,
    louder: f64,
    /// The microphone makes all of it so many decibels louder, and cuts off what is more than 16 bits hold.
    over: f64,
}

const WAYS: [Way; 9] = [
    // Nothing of Swarm gets into the microphone.
    Way { name: "headphones", late: 0.15, uneven: 0., clock: 0., jumps: None, louder: f64::NEG_INFINITY, over: 0. },
    Way { name: "good: 150 ms late, as loud", late: 0.15, uneven: 0., clock: 0., jumps: None, louder: 0., over: 0. },
    Way { name: "good, 10 dB louder", late: 0.15, uneven: 0., clock: 0., jumps: None, louder: 10., over: 0. },
    Way { name: "over the network, as loud", late: 0.25, uneven: 0.2, clock: -2e-4, jumps: Some((60., 0.06)), louder: 0., over: 0. },
    Way { name: "over the network, 6 dB louder", late: 0.25, uneven: 0.2, clock: -2e-4, jumps: Some((60., 0.06)), louder: 6., over: 0. },
    Way { name: "over the network, 12 dB louder", late: 0.25, uneven: 0.2, clock: -2e-4, jumps: Some((60., 0.06)), louder: 12., over: 0. },
    // A loud loudspeaker, or a microphone that is too near.
    Way { name: "overdriven: 250 ms late, 6 dB louder", late: 0.25, uneven: 0., clock: 0., jumps: None, louder: 6., over: 26. },
    // A real one, over the network: 985 ms from the app and back, of which the loudspeaker holds some. Nobody hears that echo: -73 dB.
    Way { name: "inaudible: 985 ms late, -73 dB", late: 0.985 - HOLDS, uneven: 0., clock: 0., jumps: None, louder: -73. - PERSON, over: 0. },
    // The same way when more waits in it, with a loudspeaker that is heard.
    Way { name: "1300 ms late, as loud", late: 1.3 - HOLDS, uneven: 0., clock: 0., jumps: None, louder: 0., over: 0. },
];

struct Chance(u64);

impl Chance {
    fn next(&mut self) -> f64 {
        self.0 ^= self.0 << 13;
        self.0 ^= self.0 >> 7;
        self.0 ^= self.0 << 17;
        (self.0 >> 11) as f64 / (1u64 << 53) as f64
    }

    fn noise(&mut self) -> f64 {
        (-2. * self.next().max(1e-12).ln()).sqrt() * (2. * PI * self.next()).cos()
    }
}

/// What the microphone adds to each sound.
struct Low {
    chance: Chance,
    /// The offset at the last whole second and at the next one.
    offset: (f64, f64),
    /// The rumble: hertz, and where each wave begins.
    waves: [(f64, f64); 12],
}

impl Low {
    fn new(seed: u64) -> Low {
        let mut chance = Chance(seed);
        let waves = [(); 12].map(|_| (2. + (BELOW - 2.) * chance.next(), 2. * PI * chance.next()));
        Low { chance, offset: (OFFSET, OFFSET), waves }
    }

    /// For each sample, one after the other.
    fn at(&mut self, sample: usize) -> f64 {
        if sample % R == 0 {
            self.offset = (self.offset.1, OFFSET + WANDERS * (2. * self.chance.next() - 1.));
        }
        let t = sample as f64 / R as f64;
        let ease = 0.5 - 0.5 * (PI * t.fract()).cos();
        // A swell takes a second.
        let swell = 1. + (SWELL.1 - 1.) * (PI * (t % SWELL.0).min(1.)).sin().powi(2);
        let rumble = self.waves.iter().map(|(hertz, from)| (2. * PI * hertz * t + from).sin()).sum::<f64>() / (self.waves.len() as f64 / 2.).sqrt();
        self.offset.0 + (self.offset.1 - self.offset.0) * ease + RUMBLE * swell * rumble
    }
}

/// Without what is too deep to be heard.
fn audible(sound: &[f32]) -> Vec<f32> {
    above(sound, DEEP)
}

fn above(sound: &[f32], hertz: f64) -> Vec<f32> {
    let w = 2. * PI * hertz / R as f64;
    let (cos, a) = (w.cos(), w.sin() / 2f64.sqrt());
    let first = sound.first().copied().unwrap_or(0.) as f64;
    let (mut x1, mut x2, mut y1, mut y2) = (0., 0., 0., 0.);
    sound
        .iter()
        .map(|s| {
            let x = *s as f64 - first;
            let y = ((1. + cos) / 2. * (x - 2. * x1 + x2) + 2. * cos * y1 - (1. - a) * y2) / (1. + a);
            (x2, x1, y2, y1) = (x1, x, y1, y);
            y as f32
        })
        .collect()
}

fn db(sound: &[f32]) -> f64 {
    10. * (sound.iter().map(|s| (*s as f64).powi(2)).sum::<f64>() / sound.len().max(1) as f64).max(1e-12).log10()
}

/// As loud as this where it is not silent.
fn set(sound: &mut [f32], loud: f64) {
    let most = sound.chunks(R / 50).map(db).fold(f64::MIN, f64::max);
    let on: Vec<f32> = sound.chunks(R / 50).filter(|p| db(p) > most - 35.).flatten().copied().collect();
    let by = 10f64.powf((loud - db(&on)) / 20.) as f32;
    sound.iter_mut().for_each(|s| *s *= by);
}

/// One thing that is said, and when each of its words ends, in samples.
#[derive(Clone)]
struct Clip {
    text: String,
    sound: Vec<f32>,
    words: Vec<(String, usize, usize)>,
}

fn clip(file: &Path, text: &str, loud: f64) -> Clip {
    let mut f = claxon::FlacReader::open(file).unwrap_or_else(|e| panic!("{}: {e}", file.display()));
    let mut sound: Vec<f32> = f.samples().map(|s| s.unwrap() as f32 / 32768.).collect();
    set(&mut sound, loud);
    let on: Vec<usize> = sound.chunks(R / 50).enumerate().filter(|(_, p)| db(p) > loud - 25.).map(|(i, _)| i * R / 50).collect();
    sound.drain(..on[0]);
    let last = on[on.len() - 1] - on[0] + R / 50;
    sound.truncate(last);
    let on: Vec<usize> = on.iter().map(|i| i - on[0]).collect();
    let all: Vec<&str> = text.split_whitespace().collect();
    let letters: usize = all.iter().map(|w| w.len()).sum();
    let mut from = 0;
    let words = all
        .iter()
        .map(|w| {
            let at = |n: usize| on[(n * (on.len() - 1) / letters.max(1)).min(on.len() - 1)];
            let word = (w.to_string(), at(from), at(from + w.len()) + R / 50);
            from += w.len();
            word
        })
        .collect();
    Clip { text: text.into(), sound, words }
}

fn at(sound: &VecDeque<f32>, place: f64) -> f32 {
    let near = place.floor() as i64;
    let first = (PI * (place - (near - 7) as f64)).sin() / PI;
    (near - 7..=near + 8)
        .map(|i| {
            let x = place - i as f64;
            let s = usize::try_from(i).ok().and_then(|i| sound.get(i)).copied().unwrap_or(0.) as f64;
            let sin = if (i - near) & 1 == 0 { -first } else { first };
            if x.abs() < 1e-9 { s } else { s * sin / x * (1. - (x / 8.5).powi(2)).powi(2) }
        })
        .sum::<f64>() as f32
}

fn room(chance: &mut Chance) -> Vec<f32> {
    let mut way = vec![0f64; R * 25 / 100];
    way[0] = 1.;
    for _ in 0..12 {
        way[(R as f64 * (0.002 + 0.03 * chance.next())) as usize] += 0.5 * (chance.next() - 0.5);
    }
    for (i, w) in way.iter_mut().enumerate().skip(R / 100) {
        *w += 0.03 * chance.noise() * 10f64.powf(-3. * i as f64 / (0.4 * R as f64));
    }
    way.iter().map(|w| *w as f32).collect()
}

#[derive(Clone, Copy, PartialEq, Debug)]
enum Kind {
    /// "Wait. Stop.", something else that stops it, also a single "yes" or "okay", something that does not, and a cough.
    Stop,
    Says,
    Listens,
    Cough,
    /// A steady noise that is no voice.
    Noise,
}

/// Something that Swarm did with its voice, and when.
#[derive(Clone, Copy, PartialEq, Debug)]
enum Did {
    /// It became quiet, or was stopped by words.
    Quiet,
    Stopped,
    /// It goes on where it was.
    GoesOn,
    /// The next answer.
    Begins,
}

/// A talk with one question and what is said over the answer to it, in place of five minutes.
struct Talk<'a> {
    hello: &'a Clip,
    /// What is said, so many seconds after the first echo.
    over: Vec<(f64, Kind, &'a Clip)>,
    /// Words are known so long after they were said, but not before their sound has arrived.
    later: f64,
    long: f64,
    /// Sentences in an answer.
    lines: usize,
    /// Escape so many seconds after the first echo. If they leave voice mode with that, it is there again so much later.
    stops: Option<(f64, Option<f64>)>,
    /// Only one answer comes, however much is said.
    once: bool,
    /// Swarm's words of the last second before Escape are heard as others.
    wrongly: bool,
    /// Swarm does not listen any more while it speaks.
    deaf: bool,
}

/// When Swarm answers in a talk, after all of the question has arrived, and so long after it was stopped the next answer comes, if more is said.
const ANSWERS: f64 = 6.;
const NEXT: f64 = 1.5;
/// Who hears needs at least this long, and this is too soft for them in a talk. The echo there is softer than in the five minutes.
const LEAST: f64 = 0.1;
/// The app knows so long after the first sound that there is one. Words until then are the person's.
const TOLD: f64 = 0.05;
fn faint() -> f64 {
    std::env::var("FAINT").ok().and_then(|l| l.parse().ok()).unwrap_or(-62.)
}

#[derive(Default)]
struct Found {
    quiets: usize,
    /// How often it became softer, and how long it was, in seconds.
    softs: usize,
    soft: f64,
    stops: usize,
    /// Until it became quiet, and until it was stopped, for `Stop` and `Says`; until it was loud again for the others.
    quiet: Vec<f64>,
    stop: Vec<f64>,
    says: Vec<f64>,
    back: Vec<f64>,
    missed: usize,
    tried: usize,
    /// Of what only shows that somebody listens: how often it was stopped for that.
    wrongly: usize,
    listens: usize,
    lost: usize,
    words: usize,
    trusted: f64,
    /// It said all, and the person is told that they were not heard meanwhile.
    told: bool,
    /// When it would have stopped to listen while it speaks.
    deaf: Option<f64>,
    /// The messages that would have been sent, and those with words that nobody but Swarm said.
    sent: usize,
    own: Vec<String>,
    /// Of these, those without any word of the person.
    only: usize,
    took: f64,
    did: Vec<(f64, Did)>,
    /// Stopped by a voice that lasts, without words.
    lasted: usize,
    /// Words of the person that were heard, and the words of all messages.
    heard: Vec<String>,
    messages: Vec<String>,
}

fn bare(w: &str) -> String {
    w.trim_matches(|c: char| !c.is_alphanumeric()).to_lowercase()
}

/// What the app has of a message: the words that stay, and the guess.
#[derive(Default)]
struct Message {
    sure: String,
    guess: String,
    /// A word of the person is in it.
    theirs: bool,
}

impl Message {
    fn hears(&mut self, text: String, last: bool) {
        self.guess = text;
        if last {
            self.sure = over::join(&self.sure, &std::mem::take(&mut self.guess));
        }
    }

    /// It is sent. `theirs` is all that the person said lately.
    fn goes(&mut self, theirs: &str, f: &mut Found) {
        let text = over::join(&self.sure, &self.guess).split_whitespace().collect::<Vec<_>>().join(" ");
        let spoke = std::mem::take(self).theirs;
        if text.is_empty() {
            return;
        }
        f.sent += 1;
        f.messages.extend(text.split(' ').map(bare));
        if text.split(' ').map(bare).any(|w| !w.is_empty() && !theirs.split_whitespace().any(|t| bare(t) == w)) {
            f.own.push(text);
            f.only += usize::from(!spoke);
        }
    }
}

struct Heard {
    word: String,
    from: usize,
    to: usize,
    own: bool,
}

fn run(way: &Way, swarm: &[Clip], events: &[(Kind, Clip)], hello: &[(Kind, Clip)], seed: u64, talk: Option<&Talk>) -> Found {
    let long = talk.map_or_else(long, |t| t.long);
    let faint = talk.map_or(-52., |_| faint());
    // Whether something is said after this in a talk, so that there is another answer.
    let more = |t: f64| talk.is_none_or(|k| !k.once && k.over.last().is_some_and(|o| ANSWERS + o.0 > t));
    let mut chance = Chance(seed);
    let room: Vec<f32> = room(&mut chance).into_iter().rev().collect();
    // With chances of its own, so that all else is the same without it.
    let mut low = std::env::var("STILL").is_err().then(|| Low::new(seed + 1000));
    let mut f = Found::default();
    let clock = Instant::now();
    let when = |t: f64| clock + Duration::from_secs_f64(t + 1.);
    let (mut ears, mut over, mut deep) = (Ears::new(), Over::default(), Deep::new(R as u32));
    ears.is_deaf(talk.is_some_and(|k| k.deaf));
    // The air: what the loudspeaker gives at each moment, and that in the room, from `gone` on.
    let mut air: Vec<f32> = vec![0.; room.len()];
    let by = 10f64.powf((PERSON + way.louder + 23.) / 20.) as f32;
    let gain = 10f64.powf(way.over / 20.) as f32;
    let samples = (long * R as f64) as usize;
    let mut echo: VecDeque<f32> = VecDeque::new();
    let mut voice: Vec<f32> = vec![0.; samples + R];
    let mut plan: Vec<(f64, Kind, Clip)> = vec![];
    let first = talk.map_or_else(|| &events.first().unwrap_or(&hello[0]).1.sound, |t| &t.hello.sound);
    // They ask something before the first answer.
    voice[R..R + first.len()].copy_from_slice(first);
    let mut t = 10.;
    for (kind, c) in events.iter().cycle() {
        if t > long - 8. || events.is_empty() {
            break;
        }
        let a = (t * R as f64) as usize;
        voice[a..a + c.sound.len()].copy_from_slice(&c.sound);
        plan.push((t, *kind, c.clone()));
        t += 9. + 3. * chance.next();
    }

    for (after, kind, c) in talk.iter().flat_map(|t| &t.over) {
        let t = ANSWERS + HOLDS + after;
        let a = (t * R as f64) as usize;
        voice[a..a + c.sound.len()].copy_from_slice(&c.sound);
        plan.push((t, *kind, (*c).clone()));
    }

    // The answers, one after the other.
    let (mut n, mut reel, mut course, mut said) = (0, Reel::default(), Course::default(), String::new());
    let begin = |n: usize| -> (Reel, Course, String, Vec<Heard>) {
        let (mut reel, mut course, mut text, mut words, mut from) = (Reel::default(), Course::default(), String::new(), vec![], 0);
        course.begin(VOICE as u32);
        for c in swarm.iter().cycle().skip(n * 4 % swarm.len()).take(talk.map_or(4, |t| t.lines)) {
            let line: VecDeque<f32> = c.sound.iter().copied().collect();
            let mut s: Vec<i16> = (0..c.sound.len() * 3 / 2).map(|i| (at(&line, i as f64 / 1.5) * 32767.) as i16).collect();
            s.resize((s.len() + VOICE * 3 / 10) / ONE * ONE, 0);
            let piece = c.text.clone() + " ";
            course.says(&piece);
            course.came(&s, Some(&piece), |p| ((db(&p.iter().map(|s| *s as f32 / 32768.).collect::<Vec<_>>()) as f32 + 55.) / 45.).clamp(0., 1.));
            reel.came(&s);
            words.extend(c.words.iter().map(|(w, a, b)| Heard { word: w.clone(), from: from + a * 3 / 2, to: from + b * 3 / 2, own: true }));
            from += s.len();
            text += &piece;
        }
        course.is_over();
        (reel, course, text, words)
    };
    let mut words = vec![];
    // Which sample of the answer the loudspeaker gives, for each piece, and the words that were in the air.
    let mut spoken: VecDeque<Heard> = VecDeque::new();
    let mut pause = if talk.is_some() { ANSWERS } else { 4. };
    let mut speaks = false;
    let mut sounds: Option<f64> = None;
    // The microphone: what it heard, not yet there.
    let mut coming: VecDeque<(f64, Vec<i16>, usize)> = VecDeque::new();
    let (mut took, mut last, mut shift) = (0usize, 0f64, 0f64);
    // What the app sent, sample by sample of the microphone.
    let mut sent: Vec<f32> = vec![0.; samples + R];
    let mut mine: Vec<f32> = vec![0.; samples + R];
    let mut theirs: Vec<f32> = vec![0.; samples + R];
    let mut to_know: Vec<(f64, String, bool)> = vec![];
    let mut known = String::new();
    // A word of the person is in it. Without one it is no answer to them that Swarm stops.
    let mut spoke = false;
    let mut for_them = false;
    let mut ends: Option<f64> = None;
    let mut now_quiet: Option<f64> = None;
    let mut event = 0;
    let mut state: (Option<f64>, Option<f64>, Option<f64>) = (None, None, None);
    let mut pending: Vec<Heard> = vec![];
    for (t, _, c) in &plan {
        for (w, a, b) in &c.words {
            let from = (t * R as f64) as usize;
            pending.push(Heard { word: w.clone(), from: from + a, to: from + b, own: false });
        }
    }
    let mut trusted = 0usize;
    // Voice mode is off until then.
    let mut away = 0.;
    // The first sample that these ears heard.
    let mut opened = 0;
    let mut stops = talk.and_then(|k| k.stops).map(|(at, again)| (ANSWERS + HOLDS + at, again));
    let mut message = Message::default();
    let said_by = |plan: &[(f64, Kind, Clip)], t: f64| plan.iter().filter(|p| p.0 < t && t < p.0 + 20.).flat_map(|p| p.2.words.iter().map(|w| w.0.as_str())).collect::<Vec<_>>().join(" ");
    for tick in 0..(long * 100.) as usize {
        let t = tick as f64 / 100.;
        // The loudspeaker takes a piece, which is in the air when what it holds is played.
        if !speaks && t >= pause {
            // The app waits for the person's turn, and sends what it has.
            message.goes(&said_by(&plan, t), &mut f);
            (reel, course, said, words) = begin(n);
            (n, speaks, sounds) = (n + 1, true, None);
            f.did.push((t, Did::Begins));
            over.begins(ears.voice(), false, when(t));
            // As the words of the question did.
            over.took(Duration::from_secs_f64(talk.map_or(KNOWN, |k| (k.later - way.late).max(LEAST))));
        }
        if let Some((_, again)) = stops.take_if(|s| s.0 <= t) {
            // As `mode.rs` does it.
            if speaks {
                over.ends(tail(&said, course.heard().unwrap_or(0)), over::next(&said, heard::word(&said, course.heard().unwrap_or(0))), ears.is_theirs(when(t)), ears.late(), when(t));
                ears.ends(when(t));
            }
            (speaks, pause) = (false, f64::MAX);
            if let Some(again) = again {
                ears.again();
                ears.opens();
                over = over.again();
                deep = Deep::new(R as u32);
                // Who hears is another one, and what was said until then is gone.
                (known, ends, spoke, away) = (String::new(), None, false, t + again);
                to_know.clear();
            }
        }
        let mut out = vec![0f32; R / 100];
        if speaks {
            let was = reel.wrote();
            let piece = reel.next(ONE, ears.how());
            let from = reel.wrote().saturating_sub(piece.len() as u64);
            let begun = Instant::now();
            ears.played(&piece, VOICE as u32, (HOLDS * VOICE as f64) as u64, when(t));
            f.took += begun.elapsed().as_secs_f64();
            // Time goes faster here than the clock, so this place is always now.
            course.wrote(reel.wrote(), reel.waits((HOLDS * VOICE as f64) as u64));
            sounds = sounds.or(course.heard().map(|_| t));
            if reel.wrote() != was {
                let place = tick * R / 100 + (HOLDS * R as f64) as usize;
                for w in words.iter().filter(|w| w.from as u64 >= from && (w.from as u64) < from + ONE as u64) {
                    spoken.push_back(Heard { word: w.word.clone(), from: place, to: place + (w.to - w.from) * 2 / 3, own: true });
                }
            }
            for (i, o) in out.iter_mut().enumerate() {
                let p = i as f64 * 1.5;
                let (a, b) = (piece.get(p as usize).copied().unwrap_or(0) as f64, piece.get(p as usize + 1).copied().unwrap_or(0) as f64);
                *o = ((a + (b - a) * p.fract()) / 32768.) as f32 * by;
            }
            if reel.left() == 0 && !ears.is_quiet() {
                (speaks, pause) = (false, if more(t) { t + 1.5 } else { f64::MAX });
                f.told = (talk.is_some_and(|k| k.deaf) || over.is_unheard()) && ears.is_beside();
                over.ends(tail(&said, said.len()), over::next(&said, heard::word(&said, said.len())), ears.is_apart(), ears.late(), when(t));
                ears.ends(when(t));
            }
        }
        air.extend(&out);
        // In the room.
        for i in air.len() - out.len()..air.len() {
            let mut sums = [0f32; 16];
            for (a, b) in air[i + 1 - room.len()..=i].chunks_exact(16).zip(room.chunks_exact(16)) {
                for i in 0..16 {
                    sums[i] += a[i] * b[i];
                }
            }
            echo.push_back(sums.iter().sum());
        }
        // The air is this much ahead of the clock.
        while (took + PIECE) as f64 / R as f64 <= t - 0.01 {
            if let Some((every, by)) = way.jumps
                && ((took / PIECE * PIECE) as f64 / R as f64 / every).fract() < PIECE as f64 / R as f64 / every
                && took > R
            {
                let by = by * R as f64;
                // Nobody hears what is not played yet.
                shift += if chance.next() < 0.5 && shift + by <= 0. { by } else { -by };
            }
            let mut piece = vec![];
            for i in took..took + PIECE {
                let place = i as f64 * (1. + way.clock) + shift;
                let e = at(&echo, place - HOLDS * R as f64);
                let own = voice.get(place.max(0.) as usize).copied().unwrap_or(0.);
                let (e, own) = (e * gain, own * gain);
                let deep = low.as_mut().map_or(0., |l| l.at(i)) as f32;
                let sum = e + own + (chance.noise() * 10f64.powf(NOISE / 20.)) as f32 + deep;
                // What is cut off is missing in the louder one.
                let less = sum - sum.clamp(-1., 1.);
                (mine[i], theirs[i]) = if e.abs() > own.abs() { (e - less, own) } else { (e, own - less) };
                piece.push((sum * 32768.).clamp(-32768., 32767.) as i16);
            }
            let mut comes = (took + PIECE) as f64 / R as f64 + way.late;
            if chance.next() < 0.15 {
                comes += way.uneven * chance.next();
            }
            last = comes.max(last);
            took += PIECE;
            coming.push_back((last, piece, took));
        }
        while coming.front().is_some_and(|c| c.0 <= t) {
            let Some((_, mut piece, end)) = coming.pop_front() else { break };
            if t < away {
                opened = end;
                continue;
            }
            let begun = Instant::now();
            let was = ears.how();
            // As `voice.rs` does it.
            deep.out(&mut piece);
            let (out, news) = ears.heard(&piece, when(t));
            f.took += begun.elapsed().as_secs_f64();
            trusted += usize::from(ears.is_trusted());
            f.softs += usize::from(was == How::Loud && ears.how() == How::Soft);
            f.soft += if ears.how() == How::Soft { PIECE as f64 / R as f64 } else { 0. };
            // Only whole blocks of 64 samples come back.
            let from = (opened + (end - opened) / 64 * 64).saturating_sub(out.len());
            for (i, s) in out.iter().enumerate() {
                sent[from + i] = *s as f32 / 32768.;
            }
            if let Some((_, k, c)) = plan.iter().find(|p| p.0 < t && t < p.0 + 0.026) {
                if std::env::var("SHOW").is_ok() {
                    println!("  {t:.2} {k:?} {} speaks {speaks}", c.text);
                }
            }
            if let Some(News::Over) = news && talk.is_some() && !speaks {
                // As `mode.rs` does it.
                ears.ends(when(t));
            } else if let Some(News::Turn) = news && speaks {
                // It lasts, so it is a turn whatever the words are.
                over.ends(tail(&said, course.heard().unwrap_or(0)), over::next(&said, heard::word(&said, course.heard().unwrap_or(0))), ears.is_theirs(when(t)), ears.late(), when(t));
                ears.stopped(when(t));
                (speaks, pause) = (false, if more(t) { t + if talk.is_some() { NEXT } else { 5. } } else { f64::MAX });
                f.did.push((t, Did::Stopped));
                f.stops += 1;
                f.lasted += 1;
                if state.1.is_none() {
                    for_them = plan.iter().any(|p| p.0 < t && t < p.0 + way.late + p.2.sound.len() as f64 / R as f64 + 0.5);
                }
                state.1 = state.1.or(Some(t + HOLDS));
                now_quiet = now_quiet.or(state.0.is_none().then_some(t + HOLDS));
            } else if let Some(News::Over) = news {
                f.did.push((t, Did::Quiet));
                over.learns(ears.learns());
                over.quiet(ears.is_apart(), when(t));
                now_quiet = Some(t + HOLDS + 0.02);
            }
            // Whoever hears knows a word a moment after its end.
            let mut hears = |w: &Heard, extra: f64| {
                let (a, b) = (w.from, w.to.min(end));
                let part = |s: &[f32]| above(&s[a..b], if talk.is_some() { WAVES } else { DEEP });
                let (s, m, p) = (part(&sent), part(&mine), part(&theirs));
                let share = |x: &[f32], late: usize| {
                    let (sx, xx) = s.iter().skip(late).zip(x).fold((0f64, 1e-9f64), |(a, b), (s, x)| (a + (*s * *x) as f64, b + (*x * *x) as f64));
                    (sx / xx, xx)
                };
                // What comes before the last step of AEC3 is not late.
                let of = [0, 64].map(|late| share(if w.own { &m } else { &p }, late)).into_iter().max_by(|a, b| a.0.abs().total_cmp(&b.0.abs())).unwrap_or_default();
                let whole: f64 = s.iter().map(|s| (*s as f64).powi(2)).sum();
                let part = of.0.powi(2) * of.1;
                let loud = 10. * (part / (b - a).max(1) as f64).max(1e-12).log10();
                let badly = w.own && part <= CLEARLY * whole;
                if part > if w.own && way.over > 0. { BADLY } else { CLEARLY } * whole && loud > faint {
                    let at = talk.map_or(t + extra, |k| (w.to as f64 / R as f64 + k.later).max(t + LEAST));
                    let other = w.own && talk.is_some_and(|k| k.wrongly && k.stops.is_some_and(|s| w.from as f64 / R as f64 > ANSWERS + s.0 - 1.));
                    to_know.push((at, if other { OTHERS[w.from / PIECE % OTHERS.len()].into() } else if badly { WRONG[w.from / PIECE % WRONG.len()].into() } else { w.word.clone() }, w.own));
                    return true;
                }
                false
            };
            let late = 200;
            // The app can hold a word back and send it when it is sure of a voice, so it is looked at until that is over.
            let mut waits = |w: &Heard| w.to + late > end || !hears(w, KNOWN) && w.to + late + HELD > end;
            pending.retain(&mut waits);
            spoken.retain(&mut waits);
        }
        // The words come.
        let mut news = false;
        to_know.retain(|(at, w, own)| {
            if *at <= t {
                spoke |= !own;
                if !own {
                    f.heard.push(bare(w));
                }
                known = over::join(&known, w);
                news = true;
                ends = Some(t + 1.);
            }
            *at > t
        });
        let last_words = ends.is_some_and(|e| e <= t);
        if last_words {
            ends = None;
        }
        if news || last_words {
            if speaks && talk.is_some() && sounds.is_none_or(|s| t < s + TOLD) {
                // As `mode.rs` does it.
                let own = over.rest(&known, last_words, ears.spoke(when(t)), ears.is_theirs(when(t)), when(t));
                if !own.trim().is_empty() {
                    if let Some(heard) = course.heard() {
                        over.ends(tail(&said, heard), over::next(&said, heard::word(&said, heard)), ears.is_theirs(when(t)), ears.late(), when(t));
                        ears.stopped(when(t));
                    }
                    (speaks, pause) = (false, if more(t) { t + NEXT } else { f64::MAX });
                    f.did.push((t, Did::Stopped));
                }
                message.theirs |= spoke;
                message.hears(own, last_words);
            } else if speaks {
                over.learns(ears.learns());
                let heard = course.heard().unwrap_or(0);
                let (theirs, whose, clearly) = if talk.is_some_and(|k| k.deaf) { (false, ears::Whose::Nobody, false) } else { (ears.is_theirs(when(t)), ears.whose(when(t)), ears.is_clearly(when(t))) };
                if let Some(own) = over.words(&known, last_words, &if theirs { String::new() } else { over::about(&said, heard, over.is_quiet()) }, whose, clearly, when(t)) {
                    if std::env::var("SHOW").is_ok() {
                        println!("  {t:6.2} stopped: {own:?} of {known:?}, trusted {}, quiet {}", ears.is_trusted(), ears.is_quiet());
                    }
                    message.theirs |= spoke;
                    message.hears(own, last_words);
                    over.ends(tail(&said, heard), over::next(&said, heard::word(&said, heard)), ears.is_theirs(when(t)), ears.late(), when(t));
                    ears.stopped(when(t));
                    (speaks, pause) = (false, if more(t) { t + if talk.is_some() { NEXT } else { 5. } } else { f64::MAX });
                    f.did.push((t, Did::Stopped));
                    f.stops += 1;
                    if state.1.is_none() {
                        for_them = spoke;
                    }
                    state.1 = state.1.or(Some(t + HOLDS));
                    if now_quiet.is_none() {
                        now_quiet = Some(t + HOLDS);
                    }
                }
            } else {
                let own = over.rest(&known, last_words, ears.spoke(when(t)), ears.is_theirs(when(t)), when(t));
                message.theirs |= spoke;
                message.hears(own, last_words);
            }
            if last_words {
                known.clear();
                spoke = false;
            }
        }
        if over.is_quiet() && over.goes_on(ears.voice(), ears.is_clearly(when(t)), when(t)) {
            if std::env::var("SHOW").is_ok() {
                println!("  {t:6.2} goes on, heard {known:?}");
            }
            ears.go_on(when(t));
            f.did.push((t, Did::GoesOn));
            state.2 = Some(t + HOLDS);
        }
        if let Some(q) = now_quiet.take() {
            f.quiets += 1;
            state.0 = state.0.or(Some(q));
        }
        if over.is_too_much() && f.deaf.is_none() {
            f.deaf = Some(t);
            if talk.is_some() {
                ears.is_deaf(true);
            }
        }
        // What came of the last event, before the next one.
        if let Some((at, kind, c)) = plan.get(event)
            && (t > at + 7.5 || t < *at)
        {
            if t < *at {
                // For nothing: nobody spoke.
                if t > at - 0.5 {
                    state = (None, None, None);
                }
            } else {
                match kind {
                    Kind::Stop | Kind::Says => {
                        f.tried += 1;
                        match state.1.filter(|_| for_them) {
                            Some(s) => {
                                f.quiet.push(state.0.unwrap_or(s) - at);
                                if *kind == Kind::Stop { f.stop.push(s - at) } else { f.says.push(s - at) }
                            }
                            None => f.missed += 1,
                        }
                        f.words += c.words.len();
                    }
                    Kind::Listens | Kind::Cough | Kind::Noise => {
                        f.listens += 1;
                        f.wrongly += usize::from(state.1.is_some());
                        if let (Some(_), Some(b)) = (state.0, state.2) {
                            f.back.push(b - at);
                        }
                    }
                }
                state = (None, None, None);
                event += 1;
            }
        }
    }
    message.goes(&said_by(&plan, long), &mut f);
    f.trusted = trusted as f64 / (long * R as f64 / PIECE as f64);
    f
}

/// The last words that Swarm said when it was heard up to there, as `mode.rs` takes them.
fn tail(said: &str, heard: usize) -> &str {
    let end = heard::word(said, heard);
    let from = (0..=end.saturating_sub(60)).rev().find(|i| said.is_char_boundary(*i)).unwrap_or(0);
    &said[from..end]
}

fn middle(list: &[f64]) -> String {
    let mut l = list.to_vec();
    l.sort_by(f64::total_cmp);
    if l.is_empty() { "-".into() } else { format!("{:.2} ({:.2})", l[l.len() / 2], l[l.len() - 1]) }
}

fn main() {
    let dir = std::env::args().nth(1).expect("the folder bench/finished");
    let dir = Path::new(&dir);
    let list = std::fs::read_to_string(dir.join("clips.tsv")).unwrap();
    // The last line of each file has all of its words.
    let mut all: Vec<(String, String, String)> = vec![];
    for l in list.lines().filter(|l| !l.starts_with('#')) {
        let c: Vec<&str> = l.split('\t').collect();
        let one = (c[1].to_string(), c[6].to_string(), c[8].to_string());
        if all.last().is_some_and(|a| a.0 == one.0) { all.pop(); }
        if c[5] == "en" { all.push(one); }
    }
    let get = |file: &str, loud: f64| all.iter().find(|a| a.0 == file).map(|a| clip(&dir.join("clips").join(file), &a.2, loud)).expect("a clip");
    let swarm: Vec<Clip> = all.iter().filter(|a| a.2.split_whitespace().count() > 6).map(|a| get(&a.0, -23.)).collect();
    let mut wait = get("b40.flac", PERSON);
    let stop = get("a14.flac", PERSON);
    let gap = wait.sound.len() + R / 4;
    wait.sound.resize(gap, 0.);
    wait.sound.extend(&stop.sound);
    wait.words.extend(stop.words.iter().map(|(w, a, b)| (w.clone(), a + gap, b + gap)));
    let cough = |n: &str| {
        let mut c = clip(&dir.join("noises").join(n), "", PERSON);
        c.sound.truncate(R * 6 / 10);
        c.words.clear();
        c
    };
    if std::env::var("LEAVES").is_ok() {
        return leaves::all(&swarm, &get);
    }
    if std::env::var("OPENS").is_ok() {
        return opens::all(&swarm, &get);
    }
    if std::env::var("WHOLE").is_ok() {
        return whole::all(&swarm, &get);
    }
    if std::env::var("FIRST").is_ok() {
        return first::all(&swarm, &get, &cough, &dir.join("noises").join("fan-1.flac"));
    }
    let events = vec![
        (Kind::Stop, wait.clone()),
        (Kind::Says, get("a57.flac", PERSON)),
        (Kind::Says, get("a51.flac", PERSON)),
        (Kind::Cough, cough("cough-1.flac")),
        (Kind::Stop, wait),
        (Kind::Says, get("a13.flac", PERSON)),
        (Kind::Says, get("a42.flac", PERSON)),
        (Kind::Cough, cough("cough-2.flac")),
    ];
    println!("Swarm speaks for 5 minutes. For nothing: how often it became quiet, and stopped, while nobody said anything.\nIn seconds, the middle one and the longest.\n");
    let only = std::env::var("ONLY").ok().and_then(|o| o.parse::<usize>().ok());
    let seeds = if only.is_some() { 1 } else { 4 };
    for (_, way) in WAYS.iter().enumerate().filter(|(i, _)| only.is_none_or(|o| o == *i)) {
        let runs: Vec<(Found, Found)> = std::thread::scope(|s| {
            let all: Vec<_> = (0..seeds).map(|n| { let (swarm, events) = (&swarm, &events); s.spawn(move || (run(way, &swarm[n * 7..], &[], events, 77 + n as u64, None), run(way, &swarm[n * 7..], events, events, 99 + n as u64, None))) }).collect();
            all.into_iter().map(|t| t.join().unwrap()).collect()
        });
        let sum = |f: &dyn Fn(&(Found, Found)) -> f64| runs.iter().map(f).sum::<f64>();
        let of = |f: &dyn Fn(&Found) -> &Vec<f64>| runs.iter().flat_map(|r| f(&r.1).clone()).collect::<Vec<_>>();
        let k = runs.len() as f64;
        println!("{}", way.name);
        println!("  in 5 minutes for nothing: softer {:.1} (each {:.1} s), quiet {:.1}, stopped {:.1}; echo known {:.0} % of the time", sum(&|r| r.0.softs as f64) / k, sum(&|r| r.0.soft) / sum(&|r| r.0.softs as f64).max(1.), sum(&|r| r.0.quiets as f64) / k, sum(&|r| r.0.stops as f64) / k, 100. * sum(&|r| r.0.trusted) / k);
        println!("  would not listen any more after: {:?}", runs.iter().map(|r| r.0.deaf.map(|d| d as u64)).collect::<Vec<_>>());
        println!("  and while somebody spoke: {:?}", runs.iter().map(|r| r.1.deaf.map(|d| d as u64)).collect::<Vec<_>>());
        println!("  \"wait, stop\" and others: quiet {}, stopped {}, others stopped {}, missed {} of {}", middle(&of(&|f| &f.quiet)), middle(&of(&|f| &f.stop)), middle(&of(&|f| &f.says)), sum(&|r| r.1.missed as f64), sum(&|r| r.1.tried as f64));
        println!("  coughs: back after {}, stopped for {} of {}", middle(&of(&|f| &f.back)), sum(&|r| r.1.wrongly as f64), sum(&|r| r.1.listens as f64));
        let own = |f: &dyn Fn(&(Found, Found)) -> Vec<String>| runs.iter().flat_map(f).collect::<Vec<_>>();
        let (alone, beside) = (own(&|r| r.0.own.clone()), own(&|r| r.1.own.clone()));
        let only = |f: &dyn Fn(&(Found, Found)) -> usize| runs.iter().map(f).sum::<usize>();
        let (none, some) = (only(&|r| r.0.only), only(&|r| r.1.only));
        println!("  sent with only Swarm's own words: {none} of {} messages while nobody spoke, {some} of {} while somebody did; with some of them: {}, {}{}", sum(&|r| r.0.sent as f64), sum(&|r| r.1.sent as f64), alone.len() - none, beside.len() - some, alone.iter().chain(&beside).take(6).map(|t| format!("\n    {t:?}")).collect::<String>());
        println!("  one core: {:.1} %", 100. * sum(&|r| r.0.took + r.1.took) / k / long() / 2.);
    }
    if only.is_none() {
        first::all(&swarm, &get, &cough, &dir.join("noises").join("fan-1.flac"));
        whole::all(&swarm, &get);
        leaves::all(&swarm, &get);
        opens::all(&swarm, &get);
    }
}
