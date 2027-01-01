//! Hearing and speaking with a Swarm: sound goes to it and words come back, or the other way
//! round. Nothing here knows about windows, so everything that talks with a person can use it.
//! What is said is never kept or logged.

use std::collections::VecDeque;
use std::io::{BufRead, Write};
use std::net::Shutdown;
use std::os::unix::net::UnixStream;
use std::sync::atomic::{AtomicBool, AtomicU32, Ordering::Relaxed};
use std::sync::mpsc::{Receiver, RecvTimeoutError, Sender, TryRecvError, channel};
use std::sync::{Arc, Condvar, Mutex, MutexGuard, PoisonError, TryLockError};
use std::thread;
use std::time::{Duration, Instant};

use futures::channel::mpsc::UnboundedSender;
use serde::Deserialize;

use crate::deep::Deep;
use crate::ears::{self, Ears};
use crate::finished::RATE;
use crate::finished::voiced::{VOICE, Voiced};
use crate::heard::Course;
use crate::reel::{How, Reel};
use crate::sound::{Microphone, Speaker};
use crate::swarm::{Api, CUT, SILENT};
use crate::tail::Tail;

/// So many pieces of sound are in a second.
const PIECES: usize = 20;

/// So much sound is there before the loudspeaker begins, in parts of a second: enough for the next to come.
const FIRST: usize = 12;
/// A way to speak without any text is closed after this long. The first text opens another one.
const IDLE: Duration = Duration::from_secs(60);
/// So many seconds of sound come before they are played. A piece of the text that has begun comes to its
/// end: how long it is says when each of its words is heard, and the service has made it by then.
const AHEAD: f32 = 4.;
/// If it breaks so soon after the first text, it was broken before that came.
const BROKEN: Duration = Duration::from_secs(2);
/// So long after a voice its words are known. Nothing is said to somebody who has just spoken, but other
/// voices in the room hold nobody up for longer than the second.
const WORDS: Duration = Duration::from_millis(600);
const NOISE: Duration = Duration::from_millis(1200);

/// After so many samples without a voice a pause is told, which is 0.2 seconds. And so many of the turn go along with it:
/// who judges it looks at no more.
const PAUSE: usize = RATE / 5;
const TURN: usize = RATE * 10;

/// Decibels below the loudest sound that lasted: what is softer than that is no voice. And what nobody hears at all.
const SOFTER: f32 = 20.;
const NOTHING: f32 = -55.;

/// Who has the loudspeaker holds this, and the microphone only goes on without it: it would hear
/// what is read aloud.
static SOUNDS: Mutex<()> = Mutex::new(());

/// What the microphone and the loudspeaker of one talk know of each other: with it both are on at once.
pub type Room = Arc<Mutex<Ears>>;

fn ears(room: &Room) -> MutexGuard<'_, Ears> {
    room.lock().unwrap_or_else(PoisonError::into_inner)
}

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
    /// There was a voice, and then none for 0.2 seconds: the sound until now, at the rate of src/finished.
    Pause(Vec<i16>),
    /// Somebody talks over what is read aloud, which is quiet now, and then: that lasts, so it is their turn.
    Over,
    Turn,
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
    /// Swarm wants to know when a turn is over.
    turns: bool,
    text: Option<String>,
    #[serde(rename = "final")]
    last: bool,
    sound: Option<String>,
    said: Option<String>,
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
    /// Or they let go of the key, and the last words can still be on their way.
    tail: Mutex<Option<Tail>>,
    /// The bits of an f32 from 0 to 1.
    level: AtomicU32,
    /// When the microphone heard the last sound, and whether that goes on.
    sound: Mutex<Option<(Instant, bool)>>,
    /// When it heard the last voice: noise is none, however loud.
    voice: Mutex<Option<Instant>>,
    /// Where the sound goes, to say in it that the turn is over.
    sends: Mutex<Option<Sender<Vec<i16>>>>,
    /// Of the sound that the service wants, once that is known.
    rate: AtomicU32,
    to: Mutex<Option<UnixStream>>,
    /// Who has the loudspeaker: the microphone gives silence until that is over, so what was said before
    /// it still becomes words.
    beside: Mutex<Option<Arc<Call>>>,
}

impl Call {
    /// Whether the microphone would hear the loudspeaker now.
    fn is_beside(&self) -> bool {
        let mut by = self.beside.lock().unwrap_or_else(PoisonError::into_inner);
        let is = by.as_ref().is_some_and(|c| !c.is_over() || matches!(SOUNDS.try_lock(), Err(TryLockError::WouldBlock)));
        if !is {
            *by = None;
        }
        is
    }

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
    turns: bool,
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
        200 if first.rate > 0 => Ok(Stream { rate: first.rate, turns: first.turns, out, lines: Box::new(lines) }),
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

/// How loud it is, in decibels: 0 is the most.
fn loud(sound: &[i16]) -> f32 {
    let sum: f64 = sound.iter().map(|s| (*s as f64 / 32768.).powi(2)).sum();
    (10. * (sum / sound.len().max(1) as f64).max(1e-9).log10()) as f32
}

/// From 0 to 1, as an ear would say: twice as loud is always the same step.
fn level(db: f32) -> f32 {
    ((db - NOTHING) / 45.).clamp(0., 1.)
}

/// Tells a sound from silence, however far away the microphone is. With steady noise nearly as loud as
/// the voice it is never silent.
struct Silence {
    /// The last pieces, and the loudest that lasted for all of them: a bang is none.
    last: [f32; 3],
    voice: f32,
}

impl Silence {
    fn is(&mut self, db: f32) -> bool {
        self.last = [self.last[1], self.last[2], db];
        // Somebody can go away from the microphone: slowly, a decibel a second.
        self.voice = (self.voice - 1. / PIECES as f32).max(self.last.into_iter().fold(0., f32::min));
        db < (self.voice - SOFTER).max(NOTHING)
    }
}

/// Somebody is listening. Dropping it turns the microphone off at once.
pub struct Hearing(Arc<Call>);

impl Hearing {
    /// Turns the microphone off. The last words still come, and then the end.
    pub fn finish(&self) {
        self.0.finished.store(true, Relaxed);
        self.0.level.store(0, Relaxed);
    }

    /// The same once the last words are there, however late the microphone is. Not with a room.
    pub fn lets_go(&self, tail: Tail) {
        *self.0.tail.lock().unwrap_or_else(PoisonError::into_inner) = Some(tail);
    }

    /// How loud it is now, from 0 to 1.
    pub fn level(&self) -> f32 {
        f32::from_bits(self.0.level.load(Relaxed))
    }

    /// Since when it is quiet after a sound. None while there is one, and before the first.
    pub fn quiet(&self) -> Option<Instant> {
        self.0.sound.lock().unwrap_or_else(PoisonError::into_inner).filter(|(_, on)| !on).map(|(at, _)| at)
    }

    /// When there was a voice last.
    pub fn voice(&self) -> Option<Instant> {
        *self.0.voice.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// The person has finished for now: the words until here become final at once, and more can follow.
    pub fn turn_over(&self) {
        if let Some(to) = &*self.0.sends.lock().unwrap_or_else(PoisonError::into_inner) {
            let _ = to.send(vec![]);
        }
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
/// the microphone is on at once, and what is said until the service is there is not lost. With a room it is so too, the pauses
/// are told, somebody says with `turn_over` when the person has finished, and it goes on while Swarm speaks.
pub fn hear(on: Vec<Api>, rate: Option<u32>, room: Option<Room>, tell: UnboundedSender<Heard>) -> Hearing {
    let call = Arc::new(Call::default());
    let own = call.clone();
    thread::spawn(move || {
        let end = listen(&on, &own, rate, room, &tell);
        let _ = tell.unbounded_send(Heard::Ended(end));
        own.hang_up(); // and with it the microphone
    });
    Hearing(call)
}

/// Turns the microphone on. The end of what it gives is the end of the sound.
fn record(rate: u32, room: Option<Room>, call: &Arc<Call>, broken: &Arc<Mutex<Option<String>>>, tell: &UnboundedSender<Heard>) -> Result<Receiver<Vec<i16>>, Trouble> {
    if room.is_none() {
        drop(SOUNDS.lock().unwrap_or_else(PoisonError::into_inner));
    }
    let mut microphone = Microphone::open(rate)?;
    if let Some(room) = &room {
        ears(room).opens();
    }
    let _ = tell.unbounded_send(Heard::Begun);
    let (own, why) = (call.clone(), broken.clone());
    let (to, sound) = channel();
    *call.sends.lock().unwrap_or_else(PoisonError::into_inner) = Some(to.clone());
    let tell = tell.clone();
    thread::spawn(move || {
        let _end = Ends(own.clone());
        let mut turn: VecDeque<i16> = VecDeque::new();
        let (mut since, mut told, mut first) = (0, true, None);
        let mut piece = vec![0i16; rate as usize / if room.is_some() { 2 * PIECES } else { PIECES }];
        let mut silence = Silence { last: [f32::MIN; 3], voice: f32::MIN };
        let mut voiced = Voiced::new();
        let mut deep = Deep::new(rate);
        while !own.is_over() && !own.finished.load(Relaxed) {
            match microphone.read(&mut piece) {
                Ok(0) => {}
                Ok(n) => {
                    deep.out(&mut piece[..n]);
                    if let Some(room) = &room {
                        let mut e = ears(room);
                        let (out, news) = e.heard(&piece[..n], Instant::now());
                        let (db, voice) = (e.loud(), e.voice());
                        drop(e);
                        own.level.store(level(db).to_bits(), Relaxed);
                        let quiet = silence.is(db);
                        let mut sound = own.sound.lock().unwrap_or_else(PoisonError::into_inner);
                        *sound = if quiet { sound.map(|(at, _)| (at, false)) } else { Some((Instant::now(), true)) };
                        drop(sound);
                        *own.voice.lock().unwrap_or_else(PoisonError::into_inner) = voice;
                        match news {
                            Some(ears::News::Pause(turn)) => drop(tell.unbounded_send(Heard::Pause(turn))),
                            Some(ears::News::Over) => drop(tell.unbounded_send(Heard::Over)),
                            Some(ears::News::Turn) => drop(tell.unbounded_send(Heard::Turn)),
                            None => {}
                        }
                        if !out.is_empty() && to.send(out).is_err() {
                            return;
                        }
                        continue;
                    }
                    if own.is_beside() {
                        piece[..n].fill(0);
                        turn.clear();
                        told = true;
                    }
                    let db = loud(&piece[..n]);
                    own.level.store(level(db).to_bits(), Relaxed);
                    let quiet = silence.is(db);
                    let mut sound = own.sound.lock().unwrap_or_else(PoisonError::into_inner);
                    *sound = if quiet { sound.map(|(at, _)| (at, false)) } else { Some((Instant::now(), true)) };
                    drop(sound);
                    // One moment alone can be a key or a breath.
                    let near = at_rate(piece[..n].to_vec(), rate, RATE as u32);
                    let voices = voiced.hear(&near).into_iter().filter(|v| *v >= VOICE).count();
                    since += near.len();
                    turn.extend(near);
                    let more = turn.len().saturating_sub(TURN);
                    turn.drain(..more);
                    if voices > 1 && !quiet {
                        *own.voice.lock().unwrap_or_else(PoisonError::into_inner) = Some(Instant::now());
                        (since, told) = (0, false);
                        first.get_or_insert_with(Instant::now);
                    } else if since >= PAUSE && !std::mem::replace(&mut told, true) {
                        let _ = tell.unbounded_send(Heard::Pause(turn.iter().copied().collect()));
                    }
                    if to.send(piece[..n].to_vec()).is_err() {
                        return;
                    }
                    let tail = *own.tail.lock().unwrap_or_else(PoisonError::into_inner);
                    if tail.is_some_and(|t| t.is_over(first, Duration::from_secs_f64(since as f64 / RATE as f64), Instant::now())) {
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

/// The same sound at another rate: for who hears at another one than the echo goes out at, and for the first words after
/// somebody else was chosen.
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

/// With the microphone nobody can say any more that a turn is over, and the sound has its end.
struct Ends(Arc<Call>);

impl Drop for Ends {
    fn drop(&mut self) {
        *self.0.sends.lock().unwrap_or_else(PoisonError::into_inner) = None;
    }
}

fn listen(on: &[Api], call: &Arc<Call>, known: Option<u32>, room: Option<Room>, tell: &UnboundedSender<Heard>) -> Result<(), Trouble> {
    let broken = Arc::new(Mutex::new(None));
    let turns = room.is_some();
    // The echo goes out of it at one rate only.
    let known = if turns { Some(ears::RATE) } else { known };
    let early = known.map(|rate| record(rate, room, call, &broken, tell)).transpose()?;
    let Stream { rate, turns, mut out, lines } = begin(on, if turns { "/hear?turns=true" } else { "/hear" }, call)?;
    call.rate.store(rate, Relaxed);
    let (sound, own) = match early {
        Some(sound) => (sound, known.unwrap_or(rate)),
        None => (record(rate, None, call, &broken, tell)?, rate),
    };
    thread::spawn(move || {
        for piece in sound {
            let mut bytes: Vec<u8> = at_rate(piece, own, rate).iter().flat_map(|s| s.to_le_bytes()).collect();
            if turns {
                bytes.splice(..0, (bytes.len() as u32).to_le_bytes());
            } else if bytes.is_empty() {
                continue; // an older Swarm finds the pauses itself, and this would end the sound
            }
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

/// How far something that is read aloud has come. Who plays it and who gets the sound share it.
#[derive(Default)]
struct Shared {
    way: Mutex<Course>,
    wrote: Condvar,
    ear: Mutex<Option<Arc<Call>>>,
}

impl Shared {
    fn way(&self) -> MutexGuard<'_, Course> {
        self.way.lock().unwrap_or_else(PoisonError::into_inner)
    }

    fn ear(&self) -> Option<Arc<Call>> {
        self.ear.lock().unwrap_or_else(PoisonError::into_inner).clone()
    }

    /// Before the first sound: lets the person speak who has begun to. Without a room the microphone hears nothing then.
    fn begins(&self, room: Option<&Room>, call: &Arc<Call>) {
        let from = Instant::now();
        while !call.is_over() && from.elapsed() < NOISE && self.ear().is_some_and(|e| e.voice.lock().unwrap_or_else(PoisonError::into_inner).is_some_and(|at| at.elapsed() < WORDS)) {
            thread::sleep(Duration::from_millis(10));
        }
        if let Some(e) = self.ear() {
            if room.is_none() {
                *e.beside.lock().unwrap_or_else(PoisonError::into_inner) = Some(call.clone());
            }
        }
    }
}

/// Something is read aloud. Dropping it stops that at once.
pub struct Speaking(Arc<Call>, Arc<Shared>);

impl Speaking {
    /// This microphone is on: who speaks into it is not interrupted. Without a room it is not to hear what is said.
    pub fn minds(&self, ear: &Hearing) {
        *self.1.ear.lock().unwrap_or_else(PoisonError::into_inner) = Some(ear.0.clone());
    }

    /// Where in the text the letter is that comes out of the loudspeaker now.
    pub fn heard(&self) -> Option<usize> {
        self.1.way().heard()
    }

    /// How loud that is, from 0 to 1.
    pub fn level(&self) -> f32 {
        self.1.way().level()
    }

    /// So many seconds were heard, of so many that are there.
    pub fn passed(&self) -> (f32, f32) {
        self.1.way().passed()
    }
}

impl Drop for Speaking {
    fn drop(&mut self) {
        self.0.hang_up();
    }
}

/// Reads aloud, with the first of these Swarms that can. The text can still be written meanwhile:
/// it ends when nobody can send more of it. Begun before there is any, the way to the service is
/// open by then. That costs nothing, and nobody hears of it if it breaks while it waits.
/// With a room it becomes softer and quiet while somebody talks over it.
pub fn speak(on: Vec<Api>, text: Receiver<String>, room: Option<Room>, tell: UnboundedSender<Spoke>) -> Speaking {
    let call = Arc::new(Call::default());
    let own = call.clone();
    let shared = Arc::new(Shared::default());
    let far = shared.clone();
    thread::spawn(move || {
        let end = play(&on, &own, text, room.as_ref(), &far, &tell);
        if let Some(room) = &room {
            ears(room).ends(Instant::now());
        }
        let _ = tell.unbounded_send(Spoke::Ended(end));
        own.hang_up();
    });
    Speaking(call, shared)
}

/// Plays a sound that is there as a whole, with its rate, once it was read. No Swarm is asked for it.
pub fn play_all(read: impl FnOnce() -> Result<(u32, Vec<i16>), String> + Send + 'static, tell: UnboundedSender<Spoke>) -> Speaking {
    let call = Arc::new(Call::default());
    let own = call.clone();
    let shared = Arc::new(Shared::default());
    let far = shared.clone();
    thread::spawn(move || {
        let end = read().and_then(|(rate, sound)| play_sound(rate, &sound, &own, &far, &tell));
        let _ = tell.unbounded_send(Spoke::Ended(end.map_err(Trouble::from)));
        own.hang_up();
    });
    Speaking(call, shared)
}

fn play_sound(rate: u32, sound: &[i16], call: &Call, far: &Shared, tell: &UnboundedSender<Spoke>) -> Result<(), String> {
    let _alone = SOUNDS.lock().unwrap_or_else(PoisonError::into_inner);
    if call.is_over() {
        return Ok(());
    }
    let mut speaker = Speaker::open(rate)?;
    let mut way = far.way();
    way.begin(rate);
    way.came(sound, None, |part| level(loud(part)));
    way.is_over();
    drop(way);
    let _ = tell.unbounded_send(Spoke::Begun);
    let mut wrote = 0;
    // Short pieces, so that it is quiet at once when somebody stops it.
    for piece in sound.chunks((rate / 100) as usize) {
        if call.is_over() {
            return Ok(());
        }
        speaker.write(piece)?;
        wrote += piece.len() as u64;
        far.way().wrote(wrote, speaker.waits());
    }
    speaker.finish();
    Ok(())
}

/// The text as far as it is there, and where it goes.
#[derive(Default)]
struct Text {
    said: Mutex<Said>,
    more: Condvar,
}

#[derive(Default)]
struct Said {
    all: String,
    whole: bool,
    out: Option<UnixStream>,
}

impl Text {
    fn said(&self) -> MutexGuard<'_, Said> {
        self.said.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// Takes the text as it is written, to its end.
    fn take(&self, text: Receiver<String>, far: &Shared) {
        for piece in text.iter().filter(|p| !p.is_empty()) {
            far.way().says(&piece);
            let mut s = self.said();
            s.all += &piece;
            // If that fails, whoever reads the answer hears why.
            s.out.as_mut().map(|out| pour(out, piece.as_bytes()));
            self.more.notify_all();
        }
        let mut s = self.said();
        s.whole = true;
        s.out.as_mut().map(|out| pour(out, b""));
        self.more.notify_all();
    }

    /// Whether there is some, or none will come, before this time is over.
    fn wait(&self, most: Duration) -> bool {
        let (s, _) = self.more.wait_timeout_while(self.said(), most, |s| s.all.is_empty() && !s.whole).unwrap_or_else(PoisonError::into_inner);
        !s.all.is_empty() || s.whole
    }

    /// All of it goes here.
    fn go_to(&self, mut out: UnixStream) {
        let mut s = self.said();
        if !s.all.is_empty() {
            pour(&mut out, s.all.as_bytes());
        }
        if s.whole {
            pour(&mut out, b"");
        }
        s.out = Some(out);
    }
}

/// How far it came.
#[derive(Default)]
struct Came {
    /// When the first text went out.
    sent: Option<Instant>,
    begun: bool,
}

fn play(on: &[Api], call: &Arc<Call>, text: Receiver<String>, room: Option<&Room>, far: &Arc<Shared>, tell: &UnboundedSender<Spoke>) -> Result<(), Trouble> {
    let said = Arc::new(Text::default());
    let (own, way) = (said.clone(), far.clone());
    thread::spawn(move || own.take(text, &way));
    let early = !said.wait(Duration::ZERO);
    let mut came = Came::default();
    let end = play_once(on, call, &said, &mut came, room, far, tell);
    if end.is_ok() || !early || call.is_over() || came.begun || came.sent.is_some_and(|at| at.elapsed() > BROKEN) {
        return end;
    }
    while !said.wait(IDLE) {}
    if call.is_over() {
        return Ok(());
    }
    play_once(on, call, &said, &mut came, room, far, tell)
}

/// A line of the answer, with its sound.
enum Next {
    Sound(Vec<i16>),
    End(Line),
}

/// Reads the answer, not much faster than it is played, see `AHEAD`.
fn fetch(lines: impl Iterator<Item = Line>, call: &Call, far: &Shared, to: &Sender<Next>) {
    for l in lines {
        let Some(sound) = &l.sound else {
            if l.end.is_some() || l.error.is_some() {
                far.way().is_over();
                let _ = to.send(Next::End(l));
                return;
            }
            continue;
        };
        let sound: Vec<i16> = bytes(sound).chunks_exact(2).map(|b| i16::from_le_bytes([b[0], b[1]])).collect();
        let mut way = far.way();
        way.came(&sound, l.said.as_deref(), |part| level(loud(part)));
        let ends = l.said.is_some() || !way.knows();
        if to.send(Next::Sound(sound)).is_err() {
            return;
        }
        while ends && way.waits() > AHEAD && !call.is_over() {
            // Whoever hangs up does not say so here.
            (way, _) = far.wrote.wait_timeout(way, Duration::from_millis(200)).unwrap_or_else(PoisonError::into_inner);
        }
    }
}

fn play_once(on: &[Api], call: &Arc<Call>, text: &Text, came: &mut Came, room: Option<&Room>, far: &Arc<Shared>, tell: &UnboundedSender<Spoke>) -> Result<(), Trouble> {
    let Stream { rate, out, lines, .. } = begin(on, "/speak", call)?;
    let _way = Way(out.try_clone().map_err(|e| e.to_string())?);
    if !text.wait(IDLE) {
        return Err(CUT.into());
    }
    let _alone = SOUNDS.lock().unwrap_or_else(PoisonError::into_inner);
    if call.is_over() {
        return Ok(());
    }
    // Before any text goes out, which costs something.
    let mut speaker = Speaker::open(rate)?;
    came.sent = Some(Instant::now());
    far.way().begin(rate);
    text.go_to(out);
    let (to, next) = channel();
    let (own, way) = (call.clone(), far.clone());
    thread::spawn(move || fetch(lines, &own, &way, &to));
    let one = (rate / 100) as usize;
    let (mut reel, mut wrote, mut last) = (Reel::default(), 0, None);
    // The loudspeaker takes it as fast as it plays, and most of what it does not take waits on the
    // way here, so a text that is stopped early was not made to its end. Short pieces: whoever cuts it off, or talks
    // over it, waits for the one that is being played.
    loop {
        if call.is_over() {
            return Ok(());
        }
        let how = room.map(|r| ears(r).how()).unwrap_or_default();
        while last.is_none() {
            let x = if reel.left() < one && how != How::Quiet { next.recv_timeout(Duration::from_millis(20)).map_err(|e| e == RecvTimeoutError::Disconnected) } else { next.try_recv().map_err(|e| e == TryRecvError::Disconnected) };
            match x {
                Ok(Next::Sound(sound)) => reel.came(&sound),
                Ok(Next::End(l)) => last = Some(l),
                Err(true) => return Err(CUT.into()),
                Err(false) => break,
            }
        }
        // Whoever talks over the last words can still want to hear them.
        if reel.left() == 0 && how != How::Quiet {
            match last {
                Some(l) => {
                    if came.begun {
                        speaker.finish();
                    }
                    return if l.error.is_some() { Err(l.trouble()) } else { Ok(()) };
                }
                None => continue,
            }
        }
        if reel.left() < one && last.is_none() && how != How::Quiet {
            continue;
        }
        if !std::mem::replace(&mut came.begun, true) {
            far.begins(room, call);
            if call.is_over() {
                return Ok(());
            }
            let _ = tell.unbounded_send(Spoke::Begun);
        }
        let piece = reel.next(one, how);
        if let Some(room) = room {
            let mut e = ears(room);
            // Nothing comes after the end that somebody told the room meanwhile.
            if call.is_over() {
                return Ok(());
            }
            e.played(&piece, rate, speaker.waits(), Instant::now());
        }
        speaker.write(&piece)?;
        let first = rate as usize / FIRST;
        if wrote < first && wrote + piece.len() >= first {
            speaker.begin();
        }
        wrote += piece.len();
        far.way().wrote(reel.wrote(), reel.waits(speaker.waits()));
        far.wrote.notify_all();
    }
}

/// Hangs up when it is dropped, so that nobody goes on sending.
struct Way(UnixStream);

impl Drop for Way {
    fn drop(&mut self) {
        let _ = self.0.shutdown(Shutdown::Both);
    }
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
