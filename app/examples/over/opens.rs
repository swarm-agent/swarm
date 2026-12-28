//! Voice mode was just opened, nobody has said anything, and Swarm speaks first: it reads a question. It knows neither the room nor the
//! person then. It must not take its own first words for a voice, and what is said while it reads has to arrive.

use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Mutex, PoisonError};

use super::first::way;
use super::whole::{LATE, there};
use super::{ANSWERS, Clip, Did, Found, Kind, R, Talk, bare, run};

/// The echo and the person, and so long after the first echo they speak.
const LOUD: [(f64, f64); 4] = [(-34., -23.), (-34., -30.), (-51., -37.), (-60., -37.)];
const AT: [f64; 7] = [0.4, 0.9, 1.5, 2.2, 3., 4.2, 5.5];
const SAYS: &str = "b32.flac";
const ANSWER: &str = "second";
/// So many sentences are read, two less where Swarm does not listen, so that it comes to the end of them, and words are known so long after their sound.
const LINES: usize = 5;
const LATER: [f64; 2] = [0.5, 1.2];

struct Job {
    /// Of `LOUD`, and what happens there: nobody speaks, somebody does, and the same two while Swarm does not listen.
    line: usize,
    way: (f64, f64),
    at: Option<f64>,
    later: f64,
    n: usize,
}

#[derive(Default)]
struct Line {
    all: usize,
    whole: usize,
    /// The word that answers the question is there.
    answers: usize,
    own: usize,
    quiets: usize,
    deaf: usize,
    missed: usize,
}

pub fn all(swarm: &[Clip], get: &dyn Fn(&str, f64) -> Clip) {
    let nothing = Clip { text: String::new(), sound: vec![0.; R], words: vec![] };
    let says: Vec<Clip> = LOUD.iter().map(|l| get(SAYS, l.1)).collect();
    let mut jobs: Vec<Job> = vec![];
    for (l, (echo, _)) in LOUD.iter().enumerate() {
        for late in LATE {
            for n in 0..2 * AT.len() {
                for kind in 0..4 {
                    jobs.push(Job { line: 4 * l + kind, way: (*echo, late), at: (kind % 2 == 1).then_some(AT[n / 2]), later: LATER[n % 2], n });
                }
            }
        }
    }
    if let Ok(only) = std::env::var("LINE") {
        jobs.retain(|j| format!("echo {}", LOUD[j.line / 4].0).contains(&only));
    }
    let next = AtomicUsize::new(0);
    let found: Mutex<Vec<(usize, Found)>> = Mutex::new(vec![]);
    std::thread::scope(|s| {
        for _ in 0..std::thread::available_parallelism().map_or(4, |n| n.get()) {
            s.spawn(|| {
                while let Some((n, job)) = { let n = next.fetch_add(1, Ordering::Relaxed); jobs.get(n).map(|j| (n, j)) } {
                    let over = job.at.iter().map(|t| (*t, Kind::Says, &says[job.line / 4])).collect();
                    let talk = Talk { hello: &nothing, over, later: job.way.1 + job.later, long: ANSWERS + if job.line % 4 > 1 { 32. } else { 14. }, lines: if job.line % 4 > 1 { LINES - 2 } else { LINES }, stops: None, once: true, wrongly: false, deaf: job.line % 4 > 1 };
                    let f = run(&way(job.way.0, job.way.1), &swarm[job.n % 8..], &[], &[], 700 + job.n as u64, Some(&talk));
                    found.lock().unwrap_or_else(PoisonError::into_inner).push((n, f));
                }
            });
        }
    });
    let mut found = found.into_inner().unwrap_or_else(PoisonError::into_inner);
    found.sort_by_key(|f| f.0);
    let mut lines: Vec<Line> = (0..4 * LOUD.len()).map(|_| Line::default()).collect();
    for (n, f) in &found {
        let (job, line) = (&jobs[*n], &mut lines[jobs[*n].line]);
        // Before the person's sound has arrived it can only be its own voice.
        let from = job.at.map_or(f64::MAX, |t| ANSWERS + t + job.way.1);
        let words: Vec<String> = says[job.line / 4].words.iter().map(|w| bare(&w.0)).collect();
        let is = there(&words, &f.messages).iter().filter(|t| **t).count();
        line.all += 1;
        line.whole += usize::from(is == words.len());
        line.answers += usize::from(f.messages.iter().any(|w| w == ANSWER));
        line.own += usize::from(!f.own.is_empty());
        line.quiets += f.did.iter().filter(|d| d.0 < from && matches!(d.1, Did::Quiet | Did::Stopped)).count();
        line.deaf += usize::from(f.deaf.is_some());
        line.missed += usize::from(f.told);
        if std::env::var("SHOW").is_ok() {
            println!("{:?}, at {:?}, words {} later: {:?}, not listening {:?}, told {}\n    heard {:?}\n    sent  {:?}", job.way, job.at, job.later, f.did, f.deaf, f.told, f.heard.join(" "), f.messages.join(" "));
        }
    }
    println!("\nSwarm speaks first, and nobody has said anything since voice mode is on.\n");
    println!("| | \"second\" arrived | all of it arrived | with words of Swarm's | silent for its own voice | not listening any more | told that they were not heard |\n| --- | --- | --- | --- | --- | --- | --- |");
    for (i, l) in lines.iter().enumerate() {
        let (echo, person) = LOUD[i / 4];
        let (name, arrived) = if i % 2 == 0 { ("nobody speaks".to_string(), "- | -".to_string()) } else { (format!("person {person}"), format!("{} of {} | {}", l.answers, l.all, l.whole)) };
        let name = if i % 4 > 1 { format!("{name}, and Swarm does not listen") } else { name };
        println!("| echo {echo}, {name} | {arrived} | {} | {} times in {} | {} | {} of {} |", l.own, l.quiets, l.all, l.deaf, l.missed, l.all);
    }
}
