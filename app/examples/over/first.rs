//! Somebody talks over the first answer, once, and what comes of it: whether Swarm stays quiet, begins again, loses an
//! answer for nothing, or sends its own words. The loudness is what a real microphone gave, and the words come late.

use std::path::Path;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Mutex, PoisonError};

use super::{Chance, Clip, Did, Found, HOLDS, Kind, PERSON, R, Talk, Way, audible, bare, clip, db, run, set};

/// Seconds from the first echo to the voice, and from the end of a word until it is known.
const TIMES: [f64; 6] = [0.3, 1., 1.5, 3., 5., 8.];
const LATER: [f64; 4] = [0.5, 1., 2., 3.];
const ECHOES: [f64; 3] = [-60., -51., -42.];
const PERSONS: [f64; 3] = [-35., -45., -52.];
/// How much louder than its mean an echo is for a moment. Who is louder than that is clearly louder than the echo ever was.
const PEAK: f64 = 9.;
/// So long after what was said it is looked at.
const REST: f64 = 9.;
/// The room of the person who said that Swarm speaks on: the echo, how late it is, how loud each interruption is, and when six of them came in one talk.
pub const ROOM: (f64, f64) = (-51., 0.779);
const WORDS: [(&str, f64); 7] = [("a58.flac", -35.), ("a14.flac", -38.), ("b40.flac", -36.5), ("a60.flac", -36.), ("a13.flac", -38.), ("a57.flac", -38.), ("a14.flac", -45.)];
const SIX: [f64; 6] = [12.9, 16.1, 18.1, 20.7, 23., 25.6];
/// Two short words over it at so many moments: seconds of each and between them, how much louder than the echo of that moment, and what the person's
/// voice never leaves. It is to be noticed so many seconds after it is there.
const MOMENTS: u64 = 72;
const BURST: (f64, f64) = (0.2, 0.4);
const GAP: (f64, f64) = (0.1, 0.2);
const ABOVE: (f64, f64) = (6., 10.);
const VOICE: (f64, f64) = (-46., -34.);
const SOON: f64 = 0.5;
/// A single "okay" that is so soft and so long, at as many moments.
const SOFT: (f64, f64) = (-45., -42.);
const LONG: f64 = 0.4;
/// Another first answer and another room each time.
const SEEDS: u64 = 2;

pub fn way(echo: f64, late: f64) -> Way {
    Way { name: "", late: late - HOLDS, uneven: 0., clock: 0., jumps: None, louder: echo - PERSON, over: 0. }
}

struct Job<'a> {
    /// The line that it counts for.
    line: usize,
    way: Way,
    swarm: &'a [Clip],
    talk: Talk<'a>,
    clear: bool,
    seed: u64,
}

#[derive(Default)]
struct Line {
    name: String,
    runs: usize,
    /// Of those who want to say something: how often it became quiet for them, by the sound alone, stayed so, and began again.
    turns: usize,
    quiet: usize,
    sound: usize,
    stayed: usize,
    again: usize,
    /// The same by when they spoke, and by how late the words were: stayed, began again, all.
    times: [[usize; 3]; TIMES.len()],
    later: [[usize; 3]; LATER.len()],
    /// Of what is no turn: it became quiet for nothing, and the rest of the answer was lost.
    others: usize,
    briefly: usize,
    lost: usize,
    /// How long after the voice was there it was noticed by the sound alone.
    after: Vec<f64>,
    /// Of who is clearly louder than the echo: all words, those that were in no message, and those of them that were heard.
    words: usize,
    gone: usize,
    thrown: usize,
    own: Vec<String>,
}

impl Line {
    fn add(&mut self, job: &Job, f: &Found) {
        self.runs += 1;
        self.own.extend(f.own.iter().cloned());
        let over = &job.talk.over;
        let from = |i: usize| over.get(i).map_or(f64::MAX, |o| super::ANSWERS + HOLDS + o.0);
        let is_turn = |k: Kind| matches!(k, Kind::Stop | Kind::Says);
        if over.iter().all(|o| !is_turn(o.1)) {
            self.others += 1;
            self.briefly += usize::from(f.did.iter().any(|d| d.1 == Did::Quiet));
            self.lost += usize::from(f.did.last().is_some_and(|d| matches!(d.1, Did::Quiet | Did::Stopped)));
            return;
        }
        for (i, o) in over.iter().enumerate() {
            let did: Vec<Did> = f.did.iter().filter(|d| d.0 >= from(i) && d.0 < from(i + 1)).map(|d| d.1).collect();
            let quiet = did.iter().position(|d| matches!(d, Did::Quiet | Did::Stopped));
            if let Some(d) = f.did.iter().find(|d| d.0 >= from(i) && d.0 < from(i + 1)).filter(|d| d.1 == Did::Quiet) {
                self.after.push(d.0 - from(i) - job.way.late);
            }
            let again = quiet.is_some_and(|q| did[q..].contains(&Did::GoesOn));
            let stayed = quiet.is_some() && !again;
            self.turns += 1;
            self.quiet += usize::from(quiet.is_some());
            self.sound += usize::from(quiet.is_some_and(|q| did[q] == Did::Quiet));
            self.stayed += usize::from(stayed);
            self.again += usize::from(again);
            let by = [stayed, again, true].map(usize::from);
            if let Some(n) = TIMES.iter().position(|t| *t == o.0) {
                (0..3).for_each(|k| self.times[n][k] += by[k]);
            }
            if let Some(n) = LATER.iter().position(|t| *t == job.talk.later) {
                (0..3).for_each(|k| self.later[n][k] += by[k]);
            }
        }
        if job.clear {
            let (mut sent, mut heard) = (f.messages.clone(), f.heard.clone());
            for w in over.iter().flat_map(|o| &o.2.words).map(|w| bare(&w.0)) {
                self.words += 1;
                let takes = |all: &mut Vec<String>| all.iter().position(|x| *x == w).map(|i| all.swap_remove(i)).is_some();
                let known = takes(&mut heard);
                if !takes(&mut sent) {
                    self.gone += 1;
                    self.thrown += usize::from(known);
                }
            }
        }
    }

    fn show(&self) {
        print!("| {} |", self.name);
        if self.turns > 0 {
            print!(" {} of {} | {} | {} | {} | ", self.stayed, self.turns, self.again, self.turns - self.quiet, self.sound);
        } else {
            print!(" - | - | - | - | ");
        }
        if self.others > 0 { print!("{} of {} ({}) | ", self.lost, self.others, self.briefly) } else { print!("- | ") }
        if self.words > 0 { print!("{} of {} ({}) | ", self.gone, self.words, self.thrown) } else { print!("- | ") }
        println!("{} of {} |", self.own.len(), self.runs);
    }
}

fn steady(file: &Path, white: bool) -> Clip {
    let mut c = clip(file, "", -52.);
    c.words.clear();
    c.sound.truncate(R * 3 / 2);
    if white {
        let mut chance = Chance(5);
        c.sound = (0..R * 3 / 2).map(|_| chance.noise() as f32).collect();
    }
    c.sound = audible(&c.sound);
    set(&mut c.sound, -52.);
    c
}

pub fn all(swarm: &[Clip], get: &dyn Fn(&str, f64) -> Clip, cough: &dyn Fn(&str) -> Clip, fan: &Path) {
    let at = |file: &str, loud: f64| get(file, loud);
    let two = |loud: f64| {
        let (mut c, stop) = (at("b40.flac", loud), at("a14.flac", loud));
        let gap = c.sound.len() + R / 4;
        c.sound.resize(gap, 0.);
        c.sound.extend(&stop.sound);
        c.words.extend(stop.words.iter().map(|(w, a, b)| (w.clone(), a + gap, b + gap)));
        c
    };
    let coughs = |loud: f64| {
        let mut c = cough("cough-1.flac");
        set(&mut c.sound, loud);
        c
    };
    // "Hmm" is the beginning of a sentence, up to its first pause.
    let hmm = |loud: f64| {
        let mut c = at("b20.flac", loud);
        let ends = c.sound.chunks(R / 50).position(|p| db(p) < loud - 20.).map_or(R * 4 / 10, |n| n * R / 50);
        c.sound.truncate(ends.clamp(R / 5, R * 6 / 10));
        c.words = vec![("Hmm,".into(), 0, c.sound.len())];
        set(&mut c.sound, loud);
        c
    };
    // For each loudness of the person: the question, "Wait. Stop.", "Hmm" and a cough.
    let theirs: Vec<[Clip; 4]> = PERSONS.iter().map(|p| [at("a00.flac", *p), two(*p), hmm(*p), coughs(*p)]).collect();
    let short: Vec<Clip> = WORDS.iter().map(|(f, l)| at(f, *l)).collect();
    let noises = [steady(fan, false), steady(fan, true)];
    let room = [at("a00.flac", -37.), hmm(-37.), coughs(-37.)];

    // An answer that begins with "One.": the last word of a sentence, and then others.
    let one = {
        let mut c = at("a45.flac", -23.);
        c.sound.drain(..c.sound.len() - R * 35 / 100);
        (c.text, c.words) = ("One.".into(), vec![("One.".into(), 0, c.sound.len())]);
        c.sound.resize(R * 6 / 10, 0.);
        c
    };
    let ones: Vec<Vec<Clip>> = (0..SEEDS as usize).map(|n| [one.clone()].into_iter().chain(swarm[n * 5..].iter().take(20).cloned()).collect()).collect();

    // Pieces of what somebody says, as short as real interruptions were.
    let words: Vec<Clip> = ["a51.flac", "a52.flac", "b34.flac", "b31.flac", "a21.flac", "b36.flac"].iter().map(|f| at(f, -23.)).collect();
    let bursts: Vec<(f64, Clip)> = (0..MOMENTS)
        .map(|n| {
            let mut chance = Chance(9000 + 77 * n);
            (0..9).for_each(|_| _ = chance.next());
            let mut one = |(a, b): (f64, f64)| a + (b - a) * chance.next();
            // The first ones are where the echo has just begun.
            let t = if n % 6 == 0 { one((0.1, 1.)) } else { one((1., 14.)) };
            let (a, gap, b, above, place) = (one(BURST), one(GAP), one(BURST), one(ABOVE), one((0., 0.4)));
            let whole = &words[n as usize % words.len()].sound;
            let from = (place * whole.len() as f64) as usize;
            let loudest = |sound: &[f32], from: usize, long: usize| (from..sound.len().saturating_sub(long)).step_by(R / 50).max_by(|x, y| db(&sound[*x..*x + long]).total_cmp(&db(&sound[*y..*y + long]))).unwrap_or(0);
            let (a, b) = ((a * R as f64) as usize, (b * R as f64) as usize);
            let (x, y) = (loudest(&whole[..from + whole.len() / 2], from, a), loudest(whole, from + whole.len() / 4, b));
            let mut sound = whole[x..x + a].to_vec();
            let second = a + (gap * R as f64) as usize;
            sound.resize(second, 0.);
            sound.extend(&whole[y..y + b]);
            for (at, long) in [(0, a), (second, b)] {
                (0..R / 100).for_each(|i| { sound[at + i] *= i as f32 / 160.; sound[at + long - 1 - i] *= i as f32 / 160.; });
            }
            // The echo of that moment, as loud as what is played then.
            let answer: Vec<f32> = swarm[(n % 8) as usize..].iter().take(20).flat_map(|c| c.sound.iter().copied().chain(std::iter::repeat_n(0., R * 3 / 10))).collect();
            let at = (t * R as f64) as usize;
            let echo = db(&answer[at..at + sound.len()]) + 23. + ROOM.0;
            set(&mut sound, (echo + above).clamp(VOICE.0, VOICE.1));
            let words = vec![("Wait.".to_string(), 0, a), ("Stop.".to_string(), second, second + b)];
            (t, Clip { text: "Wait. Stop.".into(), sound, words })
        })
        .collect();

    let mut lines: Vec<Line> = vec![];
    let mut jobs: Vec<Job> = vec![];
    let of = |seed: u64| &swarm[seed as usize * 5 % swarm.len()..];
    let mut line = |name: String| {
        lines.push(Line { name, ..Line::default() });
        lines.len() - 1
    };
    for echo in ECHOES {
        for (p, [hello, stop, hmm, cough]) in PERSONS.iter().zip(&theirs) {
            let line = line(format!("echo {echo}, person {p}"));
            for seed in 0..SEEDS {
                for t in TIMES {
                    let mut job = |kind, c, later| jobs.push(Job { line, way: way(echo, 0.985), swarm: of(seed), talk: Talk { hello, over: vec![(t, kind, c)], later, long: super::ANSWERS + t + REST, lines: 20, stops: None, once: false, wrongly: false, deaf: false }, clear: *p > echo + PEAK, seed });
                    for later in LATER {
                        job(Kind::Stop, stop, later);
                        job(Kind::Listens, hmm, later);
                    }
                    job(Kind::Cough, cough, LATER[1]);
                }
            }
        }
        let line = line(format!("echo {echo}, nobody speaks"));
        for seed in 0..4 * SEEDS {
            jobs.push(Job { line, way: way(echo, 0.985), swarm: of(seed), talk: Talk { hello: &theirs[0][0], over: vec![], later: LATER[1], long: 34., lines: 20, stops: None, once: false, wrongly: false, deaf: false }, clear: false, seed });
        }
    }
    let (echo, late) = ROOM;
    let [hello, hmm, cough] = &room;
    let names = ["\"no\", \"stop\", \"wait\", \"why\", -35 to -38", "\"yes\", \"okay\", -38", "\"stop\", -45", "\"hmm\" and a cough", "steady noise", "six in one talk", "an answer that begins with \"One.\""];
    let rooms = names.map(|n| line(format!("their room: {n}")));
    for seed in 0..SEEDS {
        for t in TIMES {
            let mut job = |line: usize, kind, c, later, clear| jobs.push(Job { line: rooms[line], way: way(echo, late), swarm: of(seed), talk: Talk { hello, over: vec![(t, kind, c)], later, long: super::ANSWERS + t + REST, lines: 20, stops: None, once: false, wrongly: false, deaf: false }, clear, seed });
            for later in LATER {
                for (n, (c, (_, loud))) in short.iter().zip(WORDS).enumerate() {
                    job([0, 0, 0, 0, 1, 1, 2][n], Kind::Says, c, later, loud > echo + PEAK);
                }
                job(3, Kind::Listens, hmm, later, false);
            }
            job(3, Kind::Cough, cough, LATER[1], false);
            for c in &noises {
                job(4, Kind::Noise, c, LATER[1], false);
            }
        }
        for later in LATER {
            let over = SIX.iter().enumerate().map(|(i, t)| (*t, Kind::Stop, &short[i % 3])).collect();
            jobs.push(Job { line: rooms[5], way: way(echo, late), swarm: of(seed), talk: Talk { hello, over, later, long: 40., lines: 20, stops: None, once: false, wrongly: false, deaf: false }, clear: true, seed });
            // The whole answer, and one that is over soon.
            for lines in [20, 2] {
                jobs.push(Job { line: rooms[6], way: way(echo, late), swarm: &ones[seed as usize], talk: Talk { hello, over: vec![], later, long: 20., lines, stops: None, once: false, wrongly: false, deaf: false }, clear: false, seed });
            }
        }
    }

    let two = ["in the first second", "later"].map(|n| line(format!("their room: two short words, {n}")));
    for (n, (t, c)) in bursts.iter().enumerate() {
        for late in [ROOM.1, 0.985] {
            let line = two[usize::from(*t >= 1.)];
            jobs.push(Job { line, way: way(echo, late), swarm: &swarm[n % 8..], talk: Talk { hello, over: vec![(*t, Kind::Stop, c)], later: 1.5, long: super::ANSWERS + t + 5., lines: 20, stops: None, once: false, wrongly: false, deaf: false }, clear: false, seed: n as u64 });
        }
    }
    // A soft "okay", at other moments of the answer.
    let okay = at("a57.flac", -23.);
    let slower = okay.sound.len() as f64 / (LONG * R as f64);
    let sound: std::collections::VecDeque<f32> = okay.sound.iter().copied().collect();
    let okays: Vec<(f64, Clip)> = (0..MOMENTS)
        .map(|n| {
            let mut chance = Chance(4000 + 53 * n);
            (0..9).for_each(|_| _ = chance.next());
            let mut c = Clip { sound: (0..(LONG * R as f64) as usize).map(|i| super::at(&sound, i as f64 * slower)).collect(), ..okay.clone() };
            set(&mut c.sound, SOFT.0 + (SOFT.1 - SOFT.0) * chance.next());
            c.words = vec![("Okay.".into(), 0, c.sound.len())];
            (0.3 + 13.7 * chance.next(), c)
        })
        .collect();
    let soft = line(format!("their room: a soft \"okay\", {} to {}", SOFT.1, SOFT.0));
    for (n, (t, c)) in okays.iter().enumerate() {
        for late in [ROOM.1, 0.985] {
            jobs.push(Job { line: soft, way: way(echo, late), swarm: &swarm[n % 8..], talk: Talk { hello, over: vec![(*t, Kind::Says, c)], later: 1., long: super::ANSWERS + t + 7., lines: 20, stops: None, once: false, wrongly: false, deaf: false }, clear: false, seed: n as u64 });
        }
    }
    if let Ok(only) = std::env::var("LINE") {
        jobs.retain(|j| lines[j.line].name.contains(&only));
    }
    let next = AtomicUsize::new(0);
    let found: Mutex<Vec<(usize, Found)>> = Mutex::new(vec![]);
    let one = std::env::var("SHOW").is_ok();
    std::thread::scope(|s| {
        for _ in 0..if one { 1 } else { std::thread::available_parallelism().map_or(4, |n| n.get()) } {
            s.spawn(|| {
                while let Some((n, job)) = { let n = next.fetch_add(1, Ordering::Relaxed); jobs.get(n).map(|j| (n, j)) } {
                    let f = run(&job.way, job.swarm, &[], &[], 300 + job.seed, Some(&job.talk));
                    found.lock().unwrap_or_else(PoisonError::into_inner).push((n, f));
                }
            });
        }
    });
    let mut found = found.into_inner().unwrap_or_else(PoisonError::into_inner);
    found.sort_by_key(|f| f.0);
    for (n, f) in &found {
        let job = &jobs[*n];
        lines[job.line].add(job, f);
        if one {
            println!("{}: {:?}, words {} s later: {:?}, not listening {:?}, heard {:?}, sent {:?}", lines[job.line].name, job.talk.over.iter().map(|o| (o.0, o.1)).collect::<Vec<_>>(), job.talk.later, f.did, f.deaf, f.heard, f.messages);
        }
    }
    println!("\nSomebody talks over the first answer. The words of {:?} take {:?} seconds.\n", short.iter().map(|c| c.text.as_str()).collect::<Vec<_>>(), short.iter().map(|c| (c.sound.len() as f64 / R as f64 * 100.).round() / 100.).collect::<Vec<_>>());
    println!("| | stayed quiet | spoke again | not noticed | noticed without words | answers lost for nothing (quiet for a moment or for good) | words not sent (heard, and thrown away) | own words sent |\n| --- | --- | --- | --- | --- | --- | --- | --- |");
    lines.iter().for_each(Line::show);
    println!("\n| noticed by the sound alone | all | of | in {SOON} s | the middle one and the longest, s |\n| --- | --- | --- | --- | --- |");
    for l in lines.iter().filter(|l| l.turns > 0) {
        println!("| {} | {} | {} | {} | {} |", l.name, l.after.len(), l.turns, l.after.iter().filter(|a| **a <= SOON).count(), super::middle(&l.after));
    }
    let table = |what: &str, names: &[f64], of: &dyn Fn(&Line) -> Vec<[usize; 3]>| {
        println!("\n| stayed quiet / spoke again / all, {what} | {} |\n| --- |{}", names.iter().map(f64::to_string).collect::<Vec<_>>().join(" | "), " --- |".repeat(names.len()));
        for l in lines.iter().filter(|l| of(l).iter().any(|c| c[2] > 0)) {
            println!("| {} | {} |", l.name, of(l).iter().map(|c| format!("{} / {} / {}", c[0], c[1], c[2])).collect::<Vec<_>>().join(" | "));
        }
    };
    table("seconds from the first echo", &TIMES, &|l| l.times.to_vec());
    table("seconds until words are known", &LATER, &|l| l.later.to_vec());
    for l in lines.iter().filter(|l| !l.own.is_empty()) {
        println!("\n{} sent {:?}", l.name, &l.own[..l.own.len().min(6)]);
    }
}
