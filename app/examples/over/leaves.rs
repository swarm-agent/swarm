//! Somebody stops Swarm with Escape, or leaves voice mode and opens it again at once, and speaks while its last words are still on
//! their way to the microphone. Or they open it while an answer comes, and speak as that begins, or go on just then. No message may have a word of
//! Swarm's, and none of theirs may be missing.

use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Mutex, PoisonError};

use super::first::{ROOM, way};
use super::whole::{LATE, SAYS, there};
use super::{ANSWERS, Clip, Found, HOLDS, Kind, R, Talk, bare, run};

const LOUD: f64 = -37.;
/// Escape so long after the first echo, anywhere in a sentence, and the person so long after it. Voice mode is there again after so long.
const AT: [f64; 6] = [1.1, 1.9, 2.6, 3.4, 4.3, 5.7];
const THEN: [f64; 3] = [0.5, 1., 1.5];
const AGAIN: [f64; 2] = [0.2, 0.4];
/// They speak so long after the first sound, with a breath in the middle, after which the words before it stay.
const BEGIN: [f64; 9] = [-0.7, -0.5, -0.3, -0.1, 0.1, 0.3, 0.5, 0.8, 1.2];
const BREATH: f64 = 0.8;
const LATER: [f64; 2] = [0.5, 1.];
/// A real recognizer: words come so long after their sound. And a real person who is near, with a loud loudspeaker: the echo, and they.
const FIRST: [f64; 5] = [1.5, 1.8, 2.1, 2.4, 2.7];
const AFTER: [f64; 3] = [0.5, 1., 1.5];
const NEAR: (f64, f64) = (-34., -23.);
/// Their first word is known so long after the first sound, before the app knows of that.
const WITH: [f64; 2] = [0.01, 0.03];
/// The answer ends before its first sound.
const SILENT: Option<(f64, Option<f64>)> = Some((-HOLDS, None));

struct Job {
    line: usize,
    says: Vec<(f64, Clip)>,
    stops: Option<(f64, Option<f64>)>,
    late: f64,
    later: f64,
    /// How loud the echo is, and the person who speaks over it.
    echo: f64,
    wrongly: bool,
    n: usize,
}

#[derive(Default)]
struct Line {
    all: usize,
    whole: usize,
    missing: usize,
    beside: usize,
    only: usize,
}

pub fn all(swarm: &[Clip], get: &dyn Fn(&str, f64) -> Clip) {
    let (nothing, question) = (Clip { text: String::new(), sound: vec![0.; R], words: vec![] }, get("a00.flac", LOUD));
    let names = ["Escape", "Escape, and nobody speaks", "left and opened again", "left and opened again, and nobody speaks", "opened as an answer begins", "one word and the rest as an answer begins", "Escape in a new voice mode", "both in silence", "Escape in the first answer, late words", "the same, and some are heard wrongly", "their first word is known with the first sound"];
    let mut jobs: Vec<Job> = vec![];
    for late in LATE {
        for (a, at) in AT.iter().enumerate() {
            for (leaves, line) in [(false, 0), (true, 2)] {
                let stops = Some((*at, leaves.then(|| AGAIN[a % 2])));
                for (b, then) in THEN.iter().enumerate() {
                    let n = 3 * a + b;
                    let mut job = |line| jobs.push(Job { line, says: vec![(at + then, get(SAYS[n % SAYS.len()], LOUD))], stops, late, later: LATER[n % 2], echo: ROOM.0, wrongly: false, n });
                    job(line);
                    if !leaves {
                        job(6);
                    }
                }
                jobs.push(Job { line: line + 1, says: vec![], stops, late, later: LATER[0], echo: ROOM.0, wrongly: false, n: a });
            }
        }
        for (n, at) in BEGIN.iter().enumerate() {
            for (k, later) in LATER.iter().enumerate() {
                let (one, two) = (get(SAYS[(n + k) % SAYS.len()], LOUD), get(SAYS[(n + k + 3) % SAYS.len()], LOUD));
                let second = at + one.sound.len() as f64 / R as f64 + BREATH;
                jobs.push(Job { line: 4, says: vec![(*at, one.clone()), (second, two.clone())], stops: None, late, later: *later, echo: ROOM.0, wrongly: false, n: n + k });
                jobs.push(Job { line: 7, says: vec![(*at, one), (second, two.clone())], stops: SILENT, late, later: *later, echo: ROOM.0, wrongly: false, n: n + k });
                // One word alone, and then the rest: Swarm knows the room here.
                let word = get("b40.flac", LOUD);
                let second = at + word.sound.len() as f64 / R as f64 + BREATH;
                jobs.push(Job { line: 5, says: vec![(*at, word.clone()), (second, two.clone())], stops: None, late, later: *later, echo: ROOM.0, wrongly: false, n: n + k });
                jobs.push(Job { line: 7, says: vec![(*at, word), (second, two)], stops: SILENT, late, later: *later, echo: ROOM.0, wrongly: false, n: n + k });
            }
        }
    }
    for late in LATE {
        for (a, at) in FIRST.iter().enumerate() {
            for (b, then) in THEN.iter().enumerate() {
                for (c, after) in AFTER.iter().enumerate() {
                    for (line, wrongly) in [(8, false), (9, true)] {
                        let n = 9 * a + 3 * b + c;
                        jobs.push(Job { line, says: vec![(at + then, get(SAYS[n % SAYS.len()], NEAR.1))], stops: Some((*at, None)), late, later: late + after, echo: NEAR.0, wrongly, n });
                    }
                }
            }
        }
    }
    for late in LATE {
        for n in 0..SAYS.len() {
            for with in WITH {
                let (one, later) = (get(SAYS[n], LOUD), late + LATER[n % 2]);
                let at = with - later - one.words[0].2 as f64 / R as f64;
                jobs.push(Job { line: 10, says: vec![(at, one)], stops: None, late, later, echo: ROOM.0, wrongly: false, n });
            }
        }
    }
    if let Ok(only) = std::env::var("LINE") {
        jobs.retain(|j| names[j.line].contains(&only));
    }
    let next = AtomicUsize::new(0);
    let found: Mutex<Vec<(usize, Found)>> = Mutex::new(vec![]);
    std::thread::scope(|s| {
        for _ in 0..std::thread::available_parallelism().map_or(4, |n| n.get()) {
            s.spawn(|| {
                while let Some((n, job)) = { let n = next.fetch_add(1, Ordering::Relaxed); jobs.get(n).map(|j| (n, j)) } {
                    let last = job.says.last().map_or(job.stops.map_or(0., |s| s.0), |s| s.0 + s.1.sound.len() as f64 / R as f64);
                    let over = job.says.iter().map(|(t, c)| (*t, Kind::Says, c)).collect();
                    let talk = Talk { hello: if [4, 6, 8, 9, 10].contains(&job.line) { &nothing } else { &question }, over, later: job.later, long: ANSWERS + last + 6., lines: 20, stops: job.stops, once: true, wrongly: job.wrongly, deaf: false };
                    let f = run(&way(job.echo, job.late), &swarm[job.n % 8..], &[], &[], 900 + job.n as u64, Some(&talk));
                    found.lock().unwrap_or_else(PoisonError::into_inner).push((n, f));
                }
            });
        }
    });
    let mut found = found.into_inner().unwrap_or_else(PoisonError::into_inner);
    found.sort_by_key(|f| f.0);
    let mut lines: Vec<Line> = names.iter().map(|_| Line::default()).collect();
    for (n, f) in &found {
        let (job, line) = (&jobs[*n], &mut lines[jobs[*n].line]);
        let words: Vec<String> = job.says.iter().flat_map(|s| &s.1.words).map(|w| bare(&w.0)).collect();
        let whole = there(&words, &f.messages).iter().all(|t| *t);
        line.all += 1;
        line.only += usize::from(f.only > 0);
        line.beside += usize::from(f.own.len() > f.only);
        line.missing += usize::from(!whole);
        line.whole += usize::from(whole && f.own.is_empty());
        if std::env::var("SHOW").is_ok() {
            println!("{}, at {:?}, stops {:?}, {} late, words {} later: {:?}\n    {:?}\n    heard {:?}\n    sent  {:?}", names[job.line], job.says.iter().map(|s| s.0).collect::<Vec<_>>(), job.stops, job.late, job.later, words.join(" "), f.did, f.heard.join(" "), f.messages.join(" "));
        }
    }
    println!("\nSomebody stops Swarm with a key, leaves or opens voice mode, and speaks.\n");
    println!("| | as it was said | words of theirs missing | words of Swarm's beside theirs | only Swarm's words |\n| --- | --- | --- | --- | --- |");
    for (l, name) in lines.iter().zip(names).filter(|l| l.0.all > 0) {
        println!("| {name} | {} of {} | {} | {} | {} |", l.whole, l.all, l.missing, l.beside, l.only);
    }
}
