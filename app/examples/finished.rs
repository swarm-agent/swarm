//! What `src/finished` says to the clips of `bench/finished`, as lines of JSON, which that benchmark reads.
//! It is not part of the app. `turns`, `voice` or `time` says what of it.

#[allow(dead_code)]
#[path = "../src/finished/mod.rs"]
mod finished;

use std::fs;
use std::path::Path;
use std::sync::mpsc::channel;
use std::time::Instant;

use finished::voiced::{PIECE, VOICE, Voiced};
use finished::{Answer, Finished, Listens, RATE, together, turn, words};
use serde_json::json;

/// The beginning of the pause that the model gets.
const PAUSE: usize = RATE / 5;

fn read(file: &Path) -> Vec<i16> {
    let mut f = claxon::FlacReader::open(file).unwrap_or_else(|e| panic!("{}: {e}", file.display()));
    assert_eq!((f.streaminfo().sample_rate as usize, f.streaminfo().channels), (RATE, 1), "{}", file.display());
    f.samples().map(|s| s.unwrap() as i16).collect()
}

/// A folder, sorted, with the names.
fn all(dir: &Path) -> Vec<(String, Vec<i16>)> {
    let mut files: Vec<_> = fs::read_dir(dir).unwrap().map(|f| f.unwrap().path()).filter(|f| f.extension().is_some_and(|e| e == "flac")).collect();
    files.sort();
    files.iter().map(|f| (f.file_stem().unwrap().to_string_lossy().into_owned(), read(f))).collect()
}

fn power(sound: &[i16]) -> f64 {
    sound.iter().map(|s| f64::from(*s).powi(2)).sum::<f64>() / sound.len().max(1) as f64
}

/// The power of what is not a pause.
fn voice_power(sound: &[i16]) -> f64 {
    let most = sound.chunks(PIECE).map(power).fold(0., f64::max);
    let loud: Vec<f64> = sound.chunks(PIECE).map(power).filter(|p| *p > most / 1000.).collect();
    loud.iter().sum::<f64>() / loud.len().max(1) as f64
}

/// The sound with a noise under all of it, so many decibels softer than the voice.
fn with(sound: &[i16], noise: &[i16], softer: f64, voice: f64) -> Vec<i16> {
    let by = (voice / power(noise) / 10f64.powf(softer / 10.)).sqrt();
    sound.iter().zip(noise.iter().cycle()).map(|(s, n)| (f64::from(*s) + f64::from(*n) * by).clamp(-32768., 32767.) as i16).collect()
}

/// A microphone is never quite silent: about 65 decibels below the loudest.
fn hiss(n: usize) -> Vec<i16> {
    let mut x = 1u32;
    (0..n)
        .map(|_| {
            x ^= x << 13;
            x ^= x >> 17;
            x ^= x << 5;
            (x % 61) as i16 - 30
        })
        .collect()
}

fn main() {
    let dir = std::env::args().nth(1).expect("the folder of the clips");
    let dir = Path::new(&dir);
    let noises = || all(&dir.join("noises"));
    match std::env::args().nth(2).as_deref() {
        Some("turns") => clips(dir, &noises()),
        Some("voice") => voices(dir, &noises()),
        Some("time") => times(dir),
        _ => panic!("say what to do: turns, voice or time"),
    }
}

fn clips(dir: &Path, noises: &[(String, Vec<i16>)]) {
    let mut model = turn::SmartTurn::new().unwrap();
    let list = fs::read_to_string(dir.join("clips.tsv")).unwrap();
    for line in list.lines().filter(|l| !l.starts_with('#')) {
        let f: Vec<&str> = line.split('\t').collect();
        let [set, file, ms, is, kind, lang, _, pause, said] = f[..] else { panic!("a line of the list: {line}") };
        let sound = read(&dir.join("clips").join(file));
        let mut sound = sound[..(ms.parse::<usize>().unwrap() * RATE / 1000).min(sound.len())].to_vec();
        let voice = voice_power(&sound);
        sound.extend([0; PAUSE]);
        for (noise, softer) in [("", 0.), ("fan-1", 10.), ("keyboard-3", 10.)].into_iter().take(if set == "k" { 3 } else { 1 }) {
            let mut turn: Vec<i16> = sound.iter().zip(hiss(sound.len())).map(|(a, b)| a.saturating_add(b)).collect();
            if !noise.is_empty() {
                turn = with(&turn, &noises.iter().find(|n| n.0 == noise).unwrap().1, softer, voice);
            }
            let heard = model.finished(&turn).unwrap();
            let said_ends = words::ends(said);
            println!(
                "{}",
                json!({"set": set, "file": file, "finished": is == "finished", "kind": kind, "lang": lang, "pause": pause.parse::<f64>().unwrap(), "words": said, "noise": noise,
                    "sound": heard, "alone": together(None, said_ends), "both": together(Some(heard), said_ends)})
            );
        }
    }
}

/// As the app asks: through the thread, and with nothing in between.
fn times(dir: &Path) {
    let (tell, told) = channel::<Answer>();
    let began = Instant::now();
    let asks = Finished::new(move |a| tell.send(a).unwrap());
    for (n, (_, turn)) in all(&dir.join("clips")).into_iter().step_by(2).enumerate() {
        let asked = if n == 0 { began } else { Instant::now() };
        asks.ask(n as u64, turn, "and then".into());
        let a = told.recv().unwrap();
        assert!(a.n == n as u64 && a.wrong.is_none(), "{a:?}");
        println!("{}", json!({"first": n == 0, "ms": asked.elapsed().as_secs_f64() * 1000.}));
    }
}

/// The rule of `Silence` in `src/voice.rs`: a voice is what is less than 20 decibels softer than the
/// loudest that lasted. It looks at 20 pieces in a second.
struct Loud {
    last: [f64; 3],
    voice: f64,
}

impl Loud {
    fn hears(&mut self, piece: &[i16]) -> bool {
        let db = 10. * (power(piece) / 32768f64.powi(2)).max(1e-9).log10();
        self.last = [self.last[1], self.last[2], db];
        self.voice = (self.voice - 0.05).max(self.last.into_iter().fold(0., f64::min));
        db >= (self.voice - 20.).max(-60.)
    }
}

/// Somebody speaks, and then only the noise is there for 5 seconds. For both ways: how much of the voice was
/// taken for none, and how much of the noise after it for a voice.
fn voices(dir: &Path, noises: &[(String, Vec<i16>)]) {
    let clips = all(&dir.join("clips"));
    let nothing = ("nothing".to_string(), hiss(RATE * 10));
    for (name, noise) in noises.iter().chain([&nothing]) {
        for softer in [30., 20., 10., 0.] {
            let (mut voice, mut after) = (0., 0.);
            let (mut missed, mut wrong) = ([0.; 2], [0.; 2]);
            let mut took = 0.;
            for (_, clip) in clips.iter().step_by(3) {
                let strong = voice_power(clip);
                let mut sound = clip.clone();
                sound.extend(vec![0; RATE * 5]);
                let sound = if name == "nothing" { sound.iter().zip(noise.iter().cycle()).map(|(a, b)| a.saturating_add(*b)).collect() } else { with(&sound, noise, softer, strong) };
                let began = Instant::now();
                let mut near = Voiced::new();
                let model: Vec<bool> = sound.chunks(333).flat_map(|s| near.hear(s)).map(|s| s >= VOICE).collect();
                took += began.elapsed().as_secs_f64();
                let mut loud = Loud { last: [0.; 3], voice: -200. };
                let loud: Vec<bool> = sound.chunks(RATE / 20).map(|p| loud.hears(p)).collect();
                for (i, m) in model.iter().enumerate() {
                    let at = i * PIECE;
                    let l = loud[at / (RATE / 20)];
                    if at + PIECE <= clip.len() {
                        // Surely a voice: in the clip without noise it is nearly as loud as all of it.
                        if power(&clip[at..at + PIECE]) > strong / 10. {
                            voice += 1.;
                            missed[0] += f64::from(!m);
                            missed[1] += f64::from(!l);
                        }
                    } else if at > clip.len() + PAUSE {
                        after += 1.;
                        wrong[0] += f64::from(*m);
                        wrong[1] += f64::from(l);
                    }
                }
            }
            println!(
                "{}",
                json!({"noise": name, "softer": softer, "missed": missed[0] / voice, "wrong": wrong[0] / after, "loud missed": missed[1] / voice, "loud wrong": wrong[1] / after,
                    "ms for a second": took * 1000. / ((voice + after) * PIECE as f64 / RATE as f64)})
            );
            if name == "nothing" {
                break;
            }
        }
    }
}
