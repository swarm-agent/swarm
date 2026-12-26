//! Measures src/echo.rs with mixes: recorded speech of two people, one of them as Swarm out of a
//! loudspeaker in a room, into a microphone that is late, uneven, or has another clock.
//!
//!     cargo run --release --example echo -- SPEECH [FOLDER]
//!
//! SPEECH is a folder of LibriSpeech, such as dev-clean-2 of https://www.openslr.org/31. With FOLDER the sound of
//! every mix is kept there, before and after, to listen to or to give to something that hears words.

#[allow(dead_code)] // not everything is measured
#[path = "../src/echo.rs"]
mod echo;

use std::f64::consts::PI;
use std::path::{Path, PathBuf};
use std::time::{Duration, Instant};

use echo::{Echo, RATE};

const R: usize = RATE as usize;
/// The rate of the voice that Swarm speaks with.
const VOICE: usize = 24_000;
/// So many pairs of people for each mix.
const PAIRS: usize = 6;
/// What the loudspeaker holds, and a piece of the microphone, in seconds.
const HOLDS: f64 = 0.2;
const PIECE: f64 = 0.05;
/// How loud the person is, and the noise of the microphone, in decibels of full scale.
const PERSON: f64 = -35.;
const NOISE: f64 = -65.;

/// When it is what, in seconds of the mix.
const SWARM: [(f64, f64); 2] = [(0., 12.), (15., 35.)];
const BOTH: [(f64, f64); 2] = [(6., 11.), (24., 34.)];
const FIRST: [(f64, f64); 1] = [(0.2, 1.2)];
const ALONE: [(f64, f64); 3] = [(2., 6.), (15., 17.), (20., 24.)];
/// Where the delay jumps, or sound is lost.
const JUMP: f64 = 17.;
const LENGTH: f64 = 35.;

#[derive(Clone, Copy)]
struct Mix {
    name: &'static str,
    /// How late the microphone is, and from the jump on.
    late: f64,
    then: f64,
    /// Sound comes up to so much later than that, in bursts.
    uneven: f64,
    /// So much is lost at the jump.
    lost: f64,
    /// How much faster the clock of the microphone is.
    clock: f64,
    /// Seconds in which Swarm speaks without a pause before all this.
    before: f64,
    room: bool,
    /// How much louder than the person Swarm is. None: it is silent.
    louder: Option<f64>,
    /// The loudspeaker is driven too hard.
    bends: bool,
}

const PLAIN: Mix = Mix { name: "", late: 0.15, then: 0.15, uneven: 0., lost: 0., clock: 0., before: 0., room: true, louder: Some(10.), bends: false };

fn mixes() -> Vec<Mix> {
    vec![
        Mix { name: "Swarm is silent", louder: None, ..PLAIN },
        Mix { name: "20 ms late, no room", late: 0.02, then: 0.02, room: false, ..PLAIN },
        Mix { name: "20 ms late", late: 0.02, then: 0.02, ..PLAIN },
        Mix { name: "150 ms late", ..PLAIN },
        Mix { name: "400 ms late", late: 0.4, then: 0.4, ..PLAIN },
        Mix { name: "800 ms late", late: 0.8, then: 0.8, ..PLAIN },
        Mix { name: "jumps 150 to 400 ms", then: 0.4, ..PLAIN },
        Mix { name: "jumps 400 to 150 ms", late: 0.4, ..PLAIN },
        Mix { name: "150 ms, uneven by 200", uneven: 0.2, ..PLAIN },
        Mix { name: "150 ms, 0.5 s are lost", lost: 0.5, ..PLAIN },
        Mix { name: "clock 0.02 % fast", clock: 2e-4, ..PLAIN },
        Mix { name: "clock 0.02 % slow", clock: -2e-4, ..PLAIN },
        Mix { name: "fast, after 5 minutes", clock: 2e-4, before: 300., ..PLAIN },
        Mix { name: "slow, after 5 minutes", clock: -2e-4, before: 300., ..PLAIN },
        Mix { name: "Swarm as loud", louder: Some(0.), ..PLAIN },
        Mix { name: "Swarm 5 dB louder", louder: Some(5.), ..PLAIN },
        Mix { name: "Swarm 15 dB louder", louder: Some(15.), ..PLAIN },
        Mix { name: "Swarm 20 dB louder", louder: Some(20.), ..PLAIN },
        Mix { name: "20 dB, bent sound", louder: Some(20.), bends: true, ..PLAIN },
        Mix { name: "all: 400, uneven, slow, 15 dB", late: 0.4, then: 0.4, uneven: 0.2, clock: -2e-4, louder: Some(15.), bends: true, ..PLAIN },
    ]
}

/// Always the same numbers.
struct Chance(u64);

impl Chance {
    /// From 0 to 1.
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

fn db(power: f64) -> f64 {
    10. * power.max(1e-12).log10()
}

fn power(sound: &[f64]) -> f64 {
    sound.iter().map(|s| s * s).sum::<f64>() / sound.len().max(1) as f64
}

fn part(sound: &[f64], (from, to): (f64, f64)) -> &[f64] {
    &sound[((from * R as f64) as usize).min(sound.len())..((to * R as f64) as usize).min(sound.len())]
}

/// As loud as this where it is not silent.
fn set(sound: &mut [f64], loud: f64) {
    let pieces: Vec<f64> = sound.chunks(R / 50).map(power).collect();
    let most = pieces.iter().copied().fold(0., f64::max);
    let on: Vec<f64> = pieces.into_iter().filter(|p| *p > most * 1e-4).collect();
    let by = 10f64.powf((loud - db(on.iter().sum::<f64>() / on.len().max(1) as f64)) / 20.);
    sound.iter_mut().for_each(|s| *s *= by);
}

/// The sound between the samples.
fn at(sound: &[f64], place: f64) -> f64 {
    let near = place.floor() as i64;
    let first = (PI * (place - (near - 15) as f64)).sin() / PI;
    (near - 15..=near + 16)
        .filter_map(|i| {
            let x = place - i as f64;
            let s = *sound.get(usize::try_from(i).ok()?)?;
            let sin = if (i - near) & 1 == 0 { -first } else { first };
            Some(if x.abs() < 1e-9 { s } else { s * sin / x * (1. - (x / 16.5).powi(2)).powi(2) })
        })
        .sum()
}

fn at_rate(sound: &[f64], step: f64) -> Vec<f64> {
    (0..(sound.len() as f64 / step) as usize).map(|i| at(sound, i as f64 * step)).collect()
}

/// What a room does to a sound: the straight way, some walls, and a tail that is 60 dB softer after 0.4 seconds.
fn room(sound: &[f64], chance: &mut Chance) -> Vec<f64> {
    let mut way = vec![0.; R * 4 / 10];
    way[0] = 1.;
    for _ in 0..12 {
        way[(R as f64 * (0.002 + 0.03 * chance.next())) as usize] += 0.5 * (chance.next() - 0.5);
    }
    for (i, w) in way.iter_mut().enumerate().skip(R / 100) {
        *w += 0.03 * chance.noise() * 10f64.powf(-3. * i as f64 / (0.4 * R as f64));
    }
    // In parts of 1024 samples, over their frequencies.
    let mut out = vec![0.; sound.len() + way.len() + 2048];
    let parts: Vec<Vec<(f64, f64)>> = way.chunks(1024).map(|w| spectrum(w, 2048)).collect();
    for (n, piece) in sound.chunks(1024).enumerate() {
        let s = spectrum(piece, 2048);
        for (k, p) in parts.iter().enumerate() {
            let mut x: Vec<(f64, f64)> = s.iter().zip(p).map(|(a, b)| (a.0 * b.0 - a.1 * b.1, -(a.0 * b.1 + a.1 * b.0))).collect();
            fourier(&mut x);
            for (i, v) in x.iter().enumerate() {
                if let Some(o) = out.get_mut((n + k) * 1024 + i) {
                    *o += v.0 / 2048.;
                }
            }
        }
    }
    out.truncate(sound.len());
    out
}

fn fourier(x: &mut [(f64, f64)]) {
    let n = x.len();
    if n == 1 {
        return;
    }
    let mut even: Vec<_> = x.iter().step_by(2).copied().collect();
    let mut odd: Vec<_> = x.iter().skip(1).step_by(2).copied().collect();
    fourier(&mut even);
    fourier(&mut odd);
    for i in 0..n / 2 {
        let (sin, cos) = (-2. * PI * i as f64 / n as f64).sin_cos();
        let o = (odd[i].0 * cos - odd[i].1 * sin, odd[i].0 * sin + odd[i].1 * cos);
        x[i] = (even[i].0 + o.0, even[i].1 + o.1);
        x[i + n / 2] = (even[i].0 - o.0, even[i].1 - o.1);
    }
}

fn spectrum(sound: &[f64], size: usize) -> Vec<(f64, f64)> {
    let mut x: Vec<_> = sound.iter().map(|s| (*s, 0.)).collect();
    x.resize(size, (0., 0.));
    fourier(&mut x);
    x
}

fn clips(folder: &Path, all: &mut Vec<PathBuf>) {
    for e in std::fs::read_dir(folder).into_iter().flatten().flatten() {
        let path = e.path();
        if path.is_dir() {
            clips(&path, all);
        } else if path.extension().is_some_and(|x| x == "flac") {
            all.push(path);
        }
    }
}

/// The people, each with the clips of one.
fn people(folder: &Path) -> Vec<Vec<PathBuf>> {
    let mut all = vec![];
    clips(folder, &mut all);
    all.sort();
    let who = |p: &Path| p.file_name().and_then(|n| n.to_str()).and_then(|n| n.split('-').next()).map(str::to_string);
    let mut people: Vec<Vec<PathBuf>> = all.chunk_by(|a, b| who(a) == who(b)).map(<[_]>::to_vec).collect();
    people.retain(|p| p.len() >= 8);
    people
}

/// One clip after the other until it is so long.
fn speech(clips: &[PathBuf], seconds: f64) -> Vec<f64> {
    let want = (seconds * R as f64) as usize;
    let mut out = vec![];
    for c in clips.iter().cycle() {
        let mut file = claxon::FlacReader::open(c).expect("a clip that can be read");
        assert_eq!(file.streaminfo().sample_rate, RATE);
        out.extend(file.samples().map(|s| s.expect("a whole clip") as f64 / 32768.));
        if out.len() >= want {
            break;
        }
    }
    out.truncate(want);
    out
}

fn whole(sound: &[f64]) -> Vec<i16> {
    sound.iter().map(|s| (s * 32768.).round().clamp(-32768., 32767.) as i16).collect()
}

/// What came out, with what the person and Swarm were in it before, all with the same clock.
struct Tried {
    person: Vec<f64>,
    echo: Vec<f64>,
    mixed: Vec<f64>,
    out: Vec<f64>,
    took: Duration,
    lasts: f64,
}

fn run(mix: &Mix, swarm: &[PathBuf], person: &[PathBuf], seed: u64) -> Tried {
    let mut chance = Chance(seed);
    let lasts = mix.before + LENGTH;
    let samples = (lasts * R as f64) as usize;
    let mut said = vec![0.; samples];
    let mut own = vec![0.; samples];
    let start = (mix.before * R as f64) as usize;
    if mix.louder.is_some() {
        let talk = speech(swarm, lasts);
        said[..start].copy_from_slice(&talk[..start]);
        for (from, to) in SWARM {
            let (a, b) = (start + (from * R as f64) as usize, start + (to * R as f64) as usize);
            said[a..b].copy_from_slice(&talk[a..b]);
        }
        set(&mut said, -23.);
    }
    let mut from = 0.;
    let talk = speech(person, 15.);
    for (a, b) in BOTH {
        let one = part(&talk, (from, from + b - a));
        let place = start + (a * R as f64) as usize;
        own[place..place + one.len()].copy_from_slice(one);
        from += b - a;
    }
    set(&mut own, PERSON);

    let voice = whole(&at_rate(&said, R as f64 / VOICE as f64));
    let mut echo: Vec<f64> = if mix.bends { said.iter().map(|s| (s * 4.).tanh() / 4.).collect() } else { said };
    if mix.room {
        echo = room(&echo, &mut chance);
    }
    if let Some(louder) = mix.louder {
        set(&mut echo, PERSON + louder);
    }
    if mix.clock != 0. {
        echo = at_rate(&echo, 1. / (1. + mix.clock));
        own = at_rate(&own, 1. / (1. + mix.clock));
    }
    let mixed: Vec<f64> = echo.iter().zip(&own).map(|(a, b)| a + b + chance.noise() * 10f64.powf(NOISE / 20.)).collect();
    // The microphone is on for a second before it all.
    let mut microphone = whole(&(0..R).map(|_| chance.noise() * 10f64.powf(NOISE / 20.)).collect::<Vec<_>>());
    microphone.extend(whole(&mixed));

    // Everything in the order in which it happens in the app.
    let jump = mix.before + JUMP;
    let mut aec = Echo::new();
    let clock = Instant::now();
    let when = |at: f64| clock + Duration::from_secs_f64(at + 1.);
    let (mut wrote, mut out, mut last, mut took) = (0, vec![], f64::MIN, Duration::ZERO);
    let piece = (PIECE * R as f64) as usize;
    let quiet = |i: usize| {
        let at = i as f64 / VOICE as f64 - mix.before;
        at >= 0. && !SWARM.iter().any(|(a, b)| at >= *a && at < *b)
    };
    for (n, sound) in microphone.chunks(piece).enumerate() {
        let heard = ((n * piece + sound.len()) as f64) / (R as f64 * (1. + mix.clock)) - 1.;
        let mut comes = heard + if heard < jump { mix.late } else { mix.then };
        if mix.uneven > 0. && chance.next() < 0.15 {
            comes += mix.uneven * chance.next();
        }
        comes = f64::max(comes, last); // never before the one in front of it
        last = comes;
        let begun = Instant::now();
        while wrote < voice.len() {
            // It takes no more than it holds, and nobody writes silence between two answers.
            let now = wrote as f64 / VOICE as f64;
            let before = SWARM.iter().map(|(a, _)| a + mix.before).filter(|a| *a <= now).fold(0., f64::max);
            if f64::max(now - HOLDS, before) > comes {
                break;
            }
            let end = (wrote + VOICE / 100).min(voice.len());
            if !quiet(wrote) && mix.louder.is_some() {
                let waits = (end as f64 - comes * VOICE as f64).max(0.);
                aec.played(&voice[wrote..end], VOICE as u32, waits as u64, when(f64::max(now - HOLDS, before)));
            }
            wrote = end;
        }
        if heard > jump && heard <= jump + mix.lost {
            out.extend(sound.iter().map(|_| 0));
        } else {
            out.extend(aec.heard(sound, when(comes)));
        }
        took += begun.elapsed();
    }
    // It comes out 0.004 seconds later.
    let mut out: Vec<f64> = out.iter().skip(R + 64).map(|s| *s as f64 / 32768.).collect();
    out.resize(mixed.len(), 0.);
    let cut = |v: Vec<f64>| v[(start as f64 * (1. + mix.clock)) as usize..].to_vec();
    Tried { person: cut(own), echo: cut(echo), mixed: cut(mixed), out: cut(out), took, lasts }
}

/// How much of the person and of Swarm is in the sound while both speak, in decibels against before: each
/// band of each quarter of a second is taken apart into the two. What is neither counts as Swarm.
fn apart(t: &Tried, when: (f64, f64)) -> [f64; 4] {
    const SIZE: usize = 512;
    let frames = |s: &[f64]| -> Vec<Vec<(f64, f64)>> {
        part(s, when)
            .windows(SIZE)
            .step_by(SIZE / 4)
            .map(|w| spectrum(&w.iter().enumerate().map(|(i, s)| s * (0.5 - 0.5 * (2. * PI * i as f64 / SIZE as f64).cos())).collect::<Vec<_>>(), SIZE))
            .collect()
    };
    let (person, echo, out) = (frames(&t.person), frames(&t.echo), frames(&t.out));
    let mut sums = [0.; 4]; // the person before and after, Swarm before and after
    type C = (f64, f64);
    let dot = |a: &[Vec<C>], b: &[Vec<C>], k: usize| a.iter().zip(b).fold((0., 0.), |s, (x, y)| (s.0 + x[k].0 * y[k].0 + x[k].1 * y[k].1, s.1 + x[k].0 * y[k].1 - x[k].1 * y[k].0));
    let times = |a: C, b: C| (a.0 * b.0 - a.1 * b.1, a.0 * b.1 + a.1 * b.0);
    for i in (0..person.len()).step_by(30) {
        let range = i..(i + 30).min(person.len());
        let (p, e, o) = (&person[range.clone()], &echo[range.clone()], &out[range]);
        for k in 4..SIZE / 2 {
            let (pp, ee, pe) = (dot(p, p, k).0, dot(e, e, k).0, dot(p, e, k));
            let (po, eo) = (dot(p, o, k), dot(e, o, k));
            let whole = pp * ee - pe.0 * pe.0 - pe.1 * pe.1;
            if whole <= 1e-9 * pp * ee || pp == 0. {
                continue;
            }
            let x = times(pe, eo);
            let share = ((ee * po.0 - x.0) / whole, (ee * po.1 - x.1) / whole);
            let kept: Vec<Vec<C>> = p.iter().map(|f| vec![times(f[k], share)]).collect();
            let rest: f64 = o.iter().zip(&kept).map(|(o, m)| (o[k].0 - m[0].0).powi(2) + (o[k].1 - m[0].1).powi(2)).sum();
            sums[0] += pp;
            sums[1] += (share.0.powi(2) + share.1.powi(2)) * pp;
            sums[2] += ee;
            sums[3] += rest;
        }
    }
    sums
}

fn keep(folder: &Path, name: &str, sound: &[f64]) {
    let data: Vec<u8> = whole(sound).iter().flat_map(|s| s.to_le_bytes()).collect();
    let mut file = b"RIFF".to_vec();
    file.extend((36 + data.len() as u32).to_le_bytes());
    file.extend(b"WAVEfmt \x10\0\0\0\x01\0\x01\0");
    file.extend(RATE.to_le_bytes());
    file.extend((RATE * 2).to_le_bytes());
    file.extend(b"\x02\0\x10\0data");
    file.extend((data.len() as u32).to_le_bytes());
    file.extend(data);
    std::fs::write(folder.join(name), file).expect("a folder to write to");
}

fn main() {
    let mut args = std::env::args().skip(1).map(PathBuf::from);
    let people = args.next().map(|f| people(&f)).unwrap_or_default();
    if people.len() < PAIRS + 1 {
        eprintln!("usage: cargo run --release --example echo -- SPEECH [FOLDER]\nSPEECH is a folder of LibriSpeech with at least {} people.", PAIRS + 1);
        std::process::exit(2);
    }
    let folder = args.next();
    if let Some(f) = &folder {
        std::fs::create_dir_all(f).expect("a folder to write to");
    }
    println!("Decibels, over {PAIRS} pairs of people. Swarm: how much softer it is than before: in its first second, later, in the\n3 seconds after the jump, and while both speak. Beside: how far the loudest 0.05 s of a second of Swarm alone\nis below the person. The person: how much softer while both speak. The last is the part of one core.\n");
    println!("{:<30} {:>6} {:>6} {:>6} {:>6} {:>7} {:>7} {:>6}", "", "first", "later", "jump", "both", "below", "person", "core");
    for (m, mix) in mixes().iter().enumerate() {
        let (mut before, mut after, mut sums) = ([0.; 3], [0.; 3], [0.; 4]);
        let (mut took, mut lasts, mut loud) = (0., 0., vec![]);
        let tried = std::thread::scope(|s| {
            let all: Vec<_> = (0..PAIRS)
                .map(|pair| {
                    let (swarm, person) = (&people[pair * people.len() / PAIRS], &people[(pair * people.len() / PAIRS + 1) % people.len()]);
                    s.spawn(move || {
                        let t = run(mix, swarm, person, 0x5eed + pair as u64);
                        let sums = BOTH.map(|s| apart(&t, s));
                        (t, sums)
                    })
                })
                .collect();
            all.into_iter().map(|t| t.join().expect("a mix")).collect::<Vec<_>>()
        });
        for (pair, (t, both)) in tried.iter().enumerate() {
            for (i, spans) in [&FIRST[..], &ALONE[..], &[(JUMP, JUMP + 3.)]].iter().enumerate() {
                for s in *spans {
                    before[i] += power(part(&t.mixed, *s)) * (s.1 - s.0);
                    after[i] += power(part(&t.out, *s)) * (s.1 - s.0);
                }
            }
            for s in ALONE {
                for second in part(&t.out, s).chunks(R) {
                    loud.push(second.chunks(R / 20).map(|p| db(power(p))).fold(f64::MIN, f64::max));
                }
            }
            for s in both {
                s.iter().zip(&mut sums).for_each(|(a, b)| *b += a);
            }
            took += t.took.as_secs_f64();
            lasts += t.lasts;
            if let Some(f) = &folder {
                for (what, sound) in [("before", &t.mixed), ("after", &t.out), ("person", &t.person), ("swarm", &t.echo)] {
                    keep(f, &format!("{m:02}-{pair}-{what}.wav"), sound);
                }
            }
        }
        let by = |i: usize| if mix.louder.is_some() { format!("{:.1}", db(after[i]) - db(before[i])) } else { "-".into() };
        let jumps = mix.late != mix.then || mix.lost > 0.;
        println!(
            "{:<30} {:>6} {:>6} {:>6} {:>6} {:>7.1} {:>7.1} {:>5.2}%",
            mix.name,
            by(0),
            by(1),
            if jumps { by(2) } else { "-".into() },
            if mix.louder.is_some() { format!("{:.1}", db(sums[3]) - db(sums[2])) } else { "-".into() },
            PERSON - loud.iter().sum::<f64>() / loud.len() as f64,
            db(sums[1]) - db(sums[0]),
            100. * took / lasts,
        );
    }
}
