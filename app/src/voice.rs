//! Hearing and speaking with a Swarm: sound goes to it and words come back, or the other way
//! round. Nothing here knows about windows, so everything that talks with a person can use it.
//! What is said is never kept or logged.

use std::io::{BufRead, Write};
use std::net::Shutdown;
use std::os::unix::net::UnixStream;
use std::sync::atomic::{AtomicBool, AtomicU32, Ordering::Relaxed};
use std::sync::mpsc::{Receiver, channel};
use std::sync::{Arc, Mutex, PoisonError};
use std::thread;

use futures::channel::mpsc::UnboundedSender;
use serde::Deserialize;

use crate::sound::{Microphone, Speaker};
use crate::swarm::{Api, CUT, SILENT};

/// So many pieces of sound are in a second.
const PIECES: usize = 20;

/// Who has the loudspeaker holds this, and the microphone only goes on without it: it would hear
/// what is read aloud.
static SOUNDS: Mutex<()> = Mutex::new(());

/// Why it did not work, for the person.
#[derive(Clone, Default)]
pub struct Trouble {
    pub text: String,
    /// What helps: "connect" a provider or "choose" one, or else it is the kind of the fault.
    pub kind: String,
    /// When a limit ends, or 0.
    pub until: i64,
}

impl From<String> for Trouble {
    fn from(text: String) -> Trouble {
        Trouble { text, ..Default::default() }
    }
}

impl From<&str> for Trouble {
    fn from(text: &str) -> Trouble {
        text.to_string().into()
    }
}

pub enum Heard {
    /// The microphone is on.
    Begun,
    /// These words take the place of the guess before them. If they are final they stay, and the
    /// next ones follow.
    Words { text: String, last: bool },
    /// Nobody said a word for a while.
    Silence,
    Ended(Result<(), Trouble>),
}

pub enum Spoke {
    /// The first sound is there.
    Begun,
    /// All of it was played, or it went wrong.
    Ended(Result<(), Trouble>),
}

/// One line of the answer; see "Hearing and speaking" in docs/api.md.
#[derive(Default, Deserialize)]
#[serde(default)]
struct Line {
    rate: u32,
    text: Option<String>,
    #[serde(rename = "final")]
    last: bool,
    sound: Option<String>,
    end: Option<String>,
    error: Option<String>,
    kind: String,
    until: i64,
}

impl Line {
    fn trouble(self) -> Trouble {
        Trouble { text: self.error.unwrap_or_default(), kind: self.kind, until: self.until }
    }
}

/// What the window and the threads share.
#[derive(Default)]
struct Call {
    /// Nobody wants to know any more.
    over: AtomicBool,
    /// The person has finished: what was said until now still counts.
    finished: AtomicBool,
    /// The bits of an f32 from 0 to 1.
    level: AtomicU32,
    /// Of the sound that the service wants, once that is known.
    rate: AtomicU32,
    to: Mutex<Option<UnixStream>>,
}

impl Call {
    fn is_over(&self) -> bool {
        self.over.load(Relaxed)
    }

    fn hang_up(&self) {
        self.over.store(true, Relaxed);
        if let Some(to) = self.to.lock().unwrap_or_else(PoisonError::into_inner).take() {
            let _ = to.shutdown(Shutdown::Both);
        }
    }
}

struct Stream {
    rate: u32,
    out: UnixStream,
    lines: Box<dyn Iterator<Item = Line> + Send>,
}

/// Begins with the first of these that can. The next one is only asked if nobody is connected or
/// chosen for it there, or it does not answer. If none can, the first one says why.
fn begin(on: &[Api], path: &str, call: &Call) -> Result<Stream, Trouble> {
    let mut why = None;
    for api in on {
        match one(api, path, call) {
            Ok(s) => return Ok(s),
            Err(e) if matches!(e.kind.as_str(), "connect" | "choose" | NO_ANSWER) && !call.is_over() => why = why.or(Some(e)),
            Err(e) => return Err(e),
        }
    }
    Err(why.unwrap_or(SILENT.into()))
}

const NO_ANSWER: &str = "no answer";

fn one(api: &Api, path: &str, call: &Call) -> Result<Stream, Trouble> {
    let silent = |text: &str| Trouble { text: text.into(), kind: NO_ANSWER.into(), until: 0 };
    let out = api.pour(path).map_err(|e| silent(&e))?;
    *call.to.lock().unwrap_or_else(PoisonError::into_inner) = out.try_clone().ok();
    if call.is_over() {
        return Err(CUT.into());
    }
    let (code, r) = Api::answer_of(out.try_clone().map_err(|e| e.to_string())?).map_err(|e| silent(&e))?;
    let mut lines = r.lines().map_while(Result::ok).filter_map(|l| serde_json::from_str::<Line>(&l).ok());
    let first = lines.next().unwrap_or_default();
    match code {
        404 => Err(silent("This Swarm is older than the app, and cannot hear or speak yet.")),
        200 if first.rate > 0 => Ok(Stream { rate: first.rate, out, lines: Box::new(lines) }),
        _ if first.error.is_some() => Err(first.trouble()),
        _ => Err(CUT.into()),
    }
}

/// Sends one piece of a body whose length nobody knows yet. An empty one ends it.
fn pour(out: &mut UnixStream, piece: &[u8]) -> bool {
    let mut b = format!("{:x}\r\n", piece.len()).into_bytes();
    b.extend_from_slice(piece);
    b.extend_from_slice(b"\r\n");
    out.write_all(&b).is_ok()
}

/// How loud it is, from 0 to 1, as an ear would say: twice as loud is always the same step.
fn loud(sound: &[i16]) -> f32 {
    let sum: f64 = sound.iter().map(|s| (*s as f64 / 32768.).powi(2)).sum();
    let db = 10. * (sum / sound.len().max(1) as f64).max(1e-9).log10();
    ((db + 55.) / 45.).clamp(0., 1.) as f32
}

/// Somebody is listening. Dropping it turns the microphone off at once.
pub struct Hearing(Arc<Call>);

impl Hearing {
    /// Turns the microphone off. The last words still come, and then the end.
    pub fn finish(&self) {
        self.0.finished.store(true, Relaxed);
        self.0.level.store(0, Relaxed);
    }

    /// How loud it is now, from 0 to 1.
    pub fn level(&self) -> f32 {
        f32::from_bits(self.0.level.load(Relaxed))
    }

    /// For the next time, see `hear`.
    pub fn rate(&self) -> Option<u32> {
        Some(self.0.rate.load(Relaxed)).filter(|r| *r > 0)
    }
}

impl Drop for Hearing {
    fn drop(&mut self) {
        self.0.hang_up();
    }
}

/// Listens to the microphone, with the first of these Swarms that can. With the rate of the last time
/// the microphone is on at once, and what is said until the service is there is not lost.
pub fn hear(on: Vec<Api>, rate: Option<u32>, tell: UnboundedSender<Heard>) -> Hearing {
    let call = Arc::new(Call::default());
    let own = call.clone();
    thread::spawn(move || {
        let end = listen(&on, &own, rate, &tell);
        let _ = tell.unbounded_send(Heard::Ended(end));
        own.hang_up(); // and with it the microphone
    });
    Hearing(call)
}

/// Turns the microphone on. The end of what it gives is the end of the sound.
fn record(rate: u32, call: &Arc<Call>, broken: &Arc<Mutex<Option<String>>>, tell: &UnboundedSender<Heard>) -> Result<Receiver<Vec<i16>>, Trouble> {
    drop(SOUNDS.lock().unwrap_or_else(PoisonError::into_inner));
    let mut microphone = Microphone::open(rate)?;
    let _ = tell.unbounded_send(Heard::Begun);
    let (own, why) = (call.clone(), broken.clone());
    let (to, sound) = channel();
    thread::spawn(move || {
        let mut piece = vec![0i16; rate as usize / PIECES];
        while !own.is_over() && !own.finished.load(Relaxed) {
            match microphone.read(&mut piece) {
                Ok(0) => {}
                Ok(n) => {
                    own.level.store(loud(&piece[..n]).to_bits(), Relaxed);
                    if to.send(piece[..n].to_vec()).is_err() {
                        return;
                    }
                }
                Err(e) => {
                    *why.lock().unwrap_or_else(PoisonError::into_inner) = Some(e);
                    return;
                }
            }
        }
    });
    Ok(sound)
}

/// The same sound at another rate: only for the first words after somebody else was chosen to hear.
fn at_rate(sound: Vec<i16>, from: u32, to: u32) -> Vec<i16> {
    if from == to {
        return sound;
    }
    let step = from as f64 / to as f64;
    (0..(sound.len() as f64 / step) as usize)
        .map(|i| {
            let (at, part) = ((i as f64 * step) as usize, (i as f64 * step).fract());
            let (a, b) = (sound[at] as f64, sound[(at + 1).min(sound.len() - 1)] as f64);
            (a + (b - a) * part) as i16
        })
        .collect()
}

fn listen(on: &[Api], call: &Arc<Call>, known: Option<u32>, tell: &UnboundedSender<Heard>) -> Result<(), Trouble> {
    let broken = Arc::new(Mutex::new(None));
    let early = known.map(|rate| record(rate, call, &broken, tell)).transpose()?;
    let Stream { rate, mut out, lines } = begin(on, "/hear", call)?;
    call.rate.store(rate, Relaxed);
    let (sound, own) = match early {
        Some(sound) => (sound, known.unwrap_or(rate)),
        None => (record(rate, call, &broken, tell)?, rate),
    };
    thread::spawn(move || {
        for piece in sound {
            let bytes: Vec<u8> = at_rate(piece, own, rate).iter().flat_map(|s| s.to_le_bytes()).collect();
            if !pour(&mut out, &bytes) {
                return;
            }
        }
        pour(&mut out, b"");
    });
    for l in lines {
        if let Some(text) = l.text {
            let _ = tell.unbounded_send(Heard::Words { text, last: l.last });
        } else if let Some(end) = l.end {
            if end == "silence" {
                let _ = tell.unbounded_send(Heard::Silence);
            }
            let why = broken.lock().unwrap_or_else(PoisonError::into_inner).take();
            return why.map_or(Ok(()), |e| Err(e.into()));
        } else if l.error.is_some() {
            return Err(l.trouble());
        }
    }
    Err(CUT.into())
}

/// Something is read aloud. Dropping it stops that at once.
pub struct Speaking(Arc<Call>);

impl Drop for Speaking {
    fn drop(&mut self) {
        self.0.hang_up();
    }
}

/// Reads aloud, with the first of these Swarms that can. The text can still be written meanwhile:
/// it ends when nobody can send more of it.
pub fn speak(on: Vec<Api>, text: Receiver<String>, tell: UnboundedSender<Spoke>) -> Speaking {
    let call = Arc::new(Call::default());
    let own = call.clone();
    thread::spawn(move || {
        let end = play(&on, &own, text, &tell);
        let _ = tell.unbounded_send(Spoke::Ended(end));
        own.hang_up();
    });
    Speaking(call)
}

fn play(on: &[Api], call: &Call, text: Receiver<String>, tell: &UnboundedSender<Spoke>) -> Result<(), Trouble> {
    let Stream { rate, mut out, lines } = begin(on, "/speak", call)?;
    let _alone = SOUNDS.lock().unwrap_or_else(PoisonError::into_inner);
    if call.is_over() {
        return Ok(());
    }
    // Before any text goes out, which costs something.
    let mut speaker = Speaker::open(rate)?;
    thread::spawn(move || {
        for piece in text.iter().filter(|p| !p.is_empty()) {
            if !pour(&mut out, piece.as_bytes()) {
                return;
            }
        }
        pour(&mut out, b"");
    });
    let mut begun = false;
    // The loudspeaker takes it as fast as it plays, and what it does not take waits on the way
    // here, so a text that is stopped early was not made to its end.
    for l in lines {
        if let Some(sound) = l.sound {
            if !std::mem::replace(&mut begun, true) {
                let _ = tell.unbounded_send(Spoke::Begun);
            }
            let sound: Vec<i16> = bytes(&sound).chunks_exact(2).map(|b| i16::from_le_bytes([b[0], b[1]])).collect();
            // Short ones: whoever cuts it off waits for the one that is being played.
            for piece in sound.chunks(rate as usize / PIECES / 5) {
                if call.is_over() {
                    return Ok(());
                }
                speaker.write(piece)?;
            }
        } else if l.end.is_some() || l.error.is_some() {
            if begun && !call.is_over() {
                speaker.finish();
            }
            return if l.error.is_some() { Err(l.trouble()) } else { Ok(()) };
        }
    }
    Err(CUT.into())
}

/// Reads base64.
fn bytes(text: &str) -> Vec<u8> {
    let mut all = Vec::with_capacity(text.len() / 4 * 3);
    let (mut held, mut bits) = (0u32, 0);
    for c in text.bytes() {
        let v = match c {
            b'A'..=b'Z' => c - b'A',
            b'a'..=b'z' => c - b'a' + 26,
            b'0'..=b'9' => c - b'0' + 52,
            b'+' => 62,
            b'/' => 63,
            _ => break,
        };
        held = held << 6 | v as u32;
        bits += 6;
        if bits >= 8 {
            bits -= 8;
            all.push((held >> bits) as u8);
        }
    }
    all
}
