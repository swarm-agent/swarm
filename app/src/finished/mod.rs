//! Whether the person has finished speaking, and whether a sound is a voice. All of it runs in the app, on
//! the processor, and nothing leaves this computer. It knows no window, no thread and no turns: who asks
//! gives the sound of the turn so far with its words, and gets how sure it is.
//!
//! Two things are taken together, because each is wrong where the other is not: how it sounds
//! ([`Listens`], here [`turn::SmartTurn`]) and what was said ([`words::ends`]).

pub mod sound;
pub mod turn;
pub mod voiced;
pub mod words;

use std::sync::mpsc::{Receiver, Sender, channel};
use std::thread;

/// Samples in a second of all sound here.
pub const RATE: usize = 16000;

/// What of others is in here, with the texts that have to go with the app.
pub const LICENSES: &str = include_str!("LICENSES.txt");

/// Tells from the sound alone. Another model takes the place of this one with another of these.
pub trait Listens: Send {
    /// How sure it is that the person has finished, from 0 to 1. `turn` is the whole turn until now, one
    /// channel at [`RATE`], with the beginning of the pause.
    fn finished(&mut self, turn: &[i16]) -> Result<f32, String>;
}

/// The answer to one question.
#[derive(Debug, Clone, PartialEq)]
pub struct Answer {
    /// The number that the question had.
    pub n: u64,
    /// How sure it is that the person has finished, from 0 to 1. From 0.5 on it is more likely than not.
    pub sure: f32,
    /// If the model does not work: then `sure` is from the words alone, and 0.5 if they say nothing.
    pub wrong: Option<String>,
}

struct Question {
    n: u64,
    turn: Vec<i16>,
    words: String,
}

/// Answers on a thread of its own, which ends when this is dropped.
pub struct Finished {
    ask: Sender<Question>,
}

impl Finished {
    /// Comes back at once: the model is loaded on the thread.
    pub fn new(tell: impl FnMut(Answer) + Send + 'static) -> Finished {
        Finished::with(|| turn::SmartTurn::new().map(|t| Box::new(t) as Box<dyn Listens>), tell)
    }

    /// With another model.
    pub fn with(model: impl FnOnce() -> Result<Box<dyn Listens>, String> + Send + 'static, tell: impl FnMut(Answer) + Send + 'static) -> Finished {
        let (ask, asked) = channel();
        thread::spawn(move || answer(model(), &asked, tell));
        Finished { ask }
    }

    /// To be asked once, when a pause begins. If the next question comes before this one was looked at,
    /// only the next one gets an answer.
    pub fn ask(&self, n: u64, turn: Vec<i16>, words: String) {
        let _ = self.ask.send(Question { n, turn, words });
    }
}

fn answer(mut model: Result<Box<dyn Listens>, String>, asked: &Receiver<Question>, mut tell: impl FnMut(Answer)) {
    while let Ok(mut q) = asked.recv() {
        while let Ok(newer) = asked.try_recv() {
            q = newer;
        }
        let heard = model.as_mut().map_err(|e| e.clone()).and_then(|m| m.finished(&q.turn));
        tell(Answer { n: q.n, sure: together(heard.as_ref().ok().copied(), words::ends(&q.words)), wrong: heard.err() });
    }
}

/// Both together: what the words say moves what the sound says, and nothing if the words say nothing.
pub fn together(sound: Option<f32>, words: Option<f32>) -> f32 {
    // The model is often wrong and quite sure of it, so what it says is held within this.
    const MOST: f32 = 4.;
    let sound = sound.map_or(0., |p| (p / (1. - p)).ln().clamp(-MOST, MOST));
    1. / (1. + (-(sound + words.unwrap_or(0.))).exp())
}
