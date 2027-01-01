//! Somebody says a whole sentence over the first answer. All of it has to arrive, also its first words, and also if Swarm says the
//! same just then. What is missing was not heard, because the app did not send its sound, or it was taken for Swarm's.

use std::collections::VecDeque;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Mutex, PoisonError};

use super::first::{ROOM, way};
use super::{ANSWERS, Chance, Clip, Did, Found, Kind, R, Talk, bare, run};

/// Of the sentences in `bench/finished` some of which the made-up recognizer gets each word in silence.
pub const SAYS: [&str; 7] = ["a47.flac", "a54.flac", "a56.flac", "b29.flac", "b34.flac", "b36.flac", "b38.flac"];
/// How loud they speak, how late the echo is, and how late the words are.
const LOUD: [f64; 2] = [-37., -45.];
pub const LATE: [f64; 2] = [ROOM.1, 0.985];
const LATER: [f64; 3] = [0.5, 1., 2.];
/// So many moments in the first seconds of the answer.
const MOMENTS: usize = 42;
const UNTIL: f64 = 8.;
/// In silence they speak so long before the answer.
const BEFORE: f64 = -5.;
/// Of a sentence that Swarm says as well it leaves out so many words at the beginning.
const OTHERS: usize = 2;
const FASTER: f64 = 1.15;

struct Job {
    line: usize,
    swarm: Vec<Clip>,
    at: f64,
    says: Clip,
    late: f64,
    later: f64,
    seed: u64,
}

#[derive(Default)]
struct Line {
    name: String,
    all: usize,
    unnoticed: usize,
    whole: usize,
    /// Sentences without their first words, and those that lack only others.
    first: usize,
    others: usize,
    /// Of those first words: heard and taken for Swarm's, and not heard.
    taken: usize,
    unheard: usize,
    own: usize,
}

/// Which of these words are there, in this order.
pub fn there(words: &[String], all: &[String]) -> Vec<bool> {
    // The longest way through both.
    let mut best = vec![vec![0; all.len() + 1]; words.len() + 1];
    for i in (0..words.len()).rev() {
        for j in (0..all.len()).rev() {
            best[i][j] = if words[i] == all[j] { best[i + 1][j + 1] + 1 } else { best[i + 1][j].max(best[i][j + 1]) };
        }
    }
    let (mut j, mut is) = (0, vec![false; words.len()]);
    for i in 0..words.len() {
        if let Some(k) = (j..all.len()).find(|k| words[i] == all[*k]).filter(|k| best[i][j] == best[i + 1][k + 1] + 1) {
            (is[i], j) = (true, k + 1);
        }
    }
    is
}

impl Line {
    fn add(&mut self, job: &Job, f: &Found) {
        self.all += 1;
        self.own += usize::from(!f.own.is_empty());
        if job.at > 0. && !f.did.iter().any(|d| matches!(d.1, Did::Quiet | Did::Stopped)) {
            self.unnoticed += 1;
            return;
        }
        let words: Vec<String> = job.says.words.iter().map(|w| bare(&w.0)).collect();
        let (sent, heard) = (there(&words, &f.messages), there(&words, &f.heard));
        let first = sent.iter().take_while(|s| !**s).count();
        self.whole += usize::from(sent.iter().all(|s| *s));
        self.first += usize::from(first > 0);
        self.others += usize::from(first == 0 && sent.contains(&false));
        self.taken += heard[..first].iter().filter(|h| **h).count();
        self.unheard += heard[..first].iter().filter(|h| !**h).count();
    }
}

/// The sentence in the voice of Swarm: it is faster and higher, so it has not the same waves.
fn other(c: &Clip) -> Clip {
    let sound: VecDeque<f32> = c.sound.iter().copied().collect();
    let place = |n: usize| (n as f64 / FASTER) as usize;
    let words = c.words.iter().map(|(w, a, b)| (w.clone(), place(*a), place(*b))).collect();
    Clip { text: c.text.clone(), sound: (0..place(c.sound.len())).map(|i| super::at(&sound, i as f64 * FASTER)).collect(), words }
}

/// The sentence without its first words.
fn end(c: &Clip) -> Clip {
    let from = c.words[OTHERS].1;
    let words: Vec<_> = c.words[OTHERS..].iter().map(|(w, a, b)| (w.clone(), a - from, b - from)).collect();
    Clip { text: words.iter().map(|w| w.0.as_str()).collect::<Vec<_>>().join(" "), sound: c.sound[from..].to_vec(), words }
}

pub fn all(swarm: &[Clip], get: &dyn Fn(&str, f64) -> Clip) {
    let (nothing, question) = (Clip { text: String::new(), sound: vec![0.; R], words: vec![] }, get("a00.flac", -37.));
    let mut lines: Vec<Line> = ["in silence", "over Swarm", "over Swarm, which says the end of it too", "over Swarm, which says all of it too"].iter().flat_map(|n| LOUD.map(|l| Line { name: format!("{n}, {l}"), ..Line::default() })).collect();
    let mut jobs: Vec<Job> = vec![];
    for kind in 0..4 {
        for (l, loud) in LOUD.iter().enumerate() {
            for n in 0..MOMENTS {
                let mut chance = Chance(5000 + 31 * n as u64);
                (0..9).for_each(|_| _ = chance.next());
                let file = SAYS[n % SAYS.len()];
                let at = if kind == 0 { BEFORE } else { 0.3 + (UNTIL - 0.3) * (n as f64 + chance.next()) / MOMENTS as f64 };
                let (says, same) = (get(file, *loud), other(&get(file, -23.)));
                // Every second sentence of Swarm is that one, so it is in what it says about now.
                let others = swarm.iter().skip(n % 8).filter(|c| c.text != same.text).take(20).cloned();
                let swarm = others.flat_map(|c| match kind { 0 | 1 => vec![c], 2 => vec![end(&same), c], _ => vec![same.clone(), c] }).collect();
                jobs.push(Job { line: 2 * kind + l, swarm, at, says, late: LATE[n / SAYS.len() % 2], later: if kind == 0 { LATER[0] } else { LATER[n % LATER.len()] }, seed: n as u64 });
            }
        }
    }
    if let Ok(only) = std::env::var("LINE") {
        jobs.retain(|j| lines[j.line].name.contains(&only));
    }
    let next = AtomicUsize::new(0);
    let found: Mutex<Vec<(usize, Found)>> = Mutex::new(vec![]);
    let one = std::env::var("SHOW").is_ok();
    std::thread::scope(|s| {
        for _ in 0..std::thread::available_parallelism().map_or(4, |n| n.get()) {
            s.spawn(|| {
                while let Some((n, job)) = { let n = next.fetch_add(1, Ordering::Relaxed); jobs.get(n).map(|j| (n, j)) } {
                    let hello = if job.at < 0. { &nothing } else { &question };
                    let talk = Talk { hello, over: vec![(job.at, Kind::Says, &job.says)], later: job.later, long: ANSWERS + job.at.max(0.) + 9., lines: 20, stops: None, once: false, wrongly: false, deaf: false };
                    let f = run(&way(ROOM.0, job.late), &job.swarm, &[], &[], 700 + job.seed, Some(&talk));
                    found.lock().unwrap_or_else(PoisonError::into_inner).push((n, f));
                }
            });
        }
    });
    let mut found: VecDeque<(usize, Found)> = found.into_inner().unwrap_or_else(PoisonError::into_inner).into();
    found.make_contiguous().sort_by_key(|f| f.0);
    for (n, f) in &found {
        let job = &jobs[*n];
        lines[job.line].add(job, f);
        if one {
            println!("{}, at {:.2}, {} late, words {} later: {:?}\n    {:?}\n    heard {:?}\n    sent  {:?}", lines[job.line].name, job.at, job.late, job.later, job.says.text, f.did, f.heard.join(" "), f.messages.join(" "));
        }
    }
    println!("\nSomebody says a whole sentence over the first answer.\n");
    println!("| | arrived whole | first words missing | only others missing | first words taken for Swarm's | first words not heard | not noticed | own words sent |\n| --- | --- | --- | --- | --- | --- | --- | --- |");
    for l in lines.iter().filter(|l| l.all > 0) {
        println!("| {} | {} of {} | {} | {} | {} | {} | {} | {} |", l.name, l.whole, l.all, l.first, l.others, l.taken, l.unheard, l.unnoticed, l.own);
    }
}
