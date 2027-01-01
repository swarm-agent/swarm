//! What the microphone hears in a talk. Swarm's own voice goes out of it (src/echo.rs), and what is left says
//! when the person speaks, when they pause and when they talk over Swarm. It knows no device, no window
//! and no words: who has the sound gives it, and does what comes back.

use std::collections::VecDeque;
use std::time::{Duration, Instant};

use crate::echo::{Echo, LATEST};
use crate::finished::voiced::{VOICE, Voiced};
use crate::louder::Louder;
use crate::reel::How;

pub use crate::echo::RATE;

const SECOND: usize = RATE as usize;
/// A pause begins this long after the last voice.
const PAUSE: usize = SECOND / 5;
/// With headphones the person talks over Swarm if so many of the last pieces of 16 milliseconds are a voice.
const OVER: (u32, u32) = (7, 12);
/// Right after Swarm less is enough: a short answer is one word.
const AFTER: (u32, u32) = (6, 8);
/// Swarm's voice can come out of the microphone this long after it was played.
const LATE: Duration = Duration::from_millis(LATEST as u64);
/// A pause in what Swarm says is no end.
const REST: Duration = Duration::from_millis(1000);
/// What was heard so long before a voice was noticed goes along with it: the beginning of the first word.
const BEFORE: usize = SECOND * 6 / 10;
/// The most of a turn that is kept, for who judges whether it is over.
const TURN: usize = SECOND * 10;

/// The echo is trusted after so many seconds in which this many decibels of it went, and as long as it is not
/// noticed in what is left.
const TRUST: f32 = 1.;
const GONE: f32 = 12.;
/// Nothing of Swarm is heard at all, as with headphones, after so many seconds in which it is no louder than this.
const NOTHING: f32 = -52.;
/// Softer than this no echo is looked for.
const QUIETEST: f32 = -64.;
const APART: f32 = 2.5;
const PLAYED: f32 = -45.;
/// Then only what is louder than this is a voice: Swarm can still be there, but softer.
const NEAR: f32 = -50.;

/// So many decibels softer than the person speaks, a voice beside Swarm's is a rest of that. And what is no voice at all.
const SOFTER: f32 = 12.;
const FAINT: f32 = -58.;
/// Until the person was heard they are taken to be this loud. As if they were no louder than silence, all that is left of Swarm's
/// voice, and the noise of the room in its pauses, would be a voice.
const USUAL: f32 = -40.;
/// Swarm's voice that is no softer than this below the person's is an echo that is not known.
const LEAKS: f32 = 10.;

/// From this evidence on, see `Ears::evidence`, somebody may speak, and Swarm becomes softer. With this much more they
/// surely do, and it is quiet.
const MAY: f32 = 4.5;
const SURE: f32 = 6.;
/// Or with this much for eight pieces, after so many of 25 milliseconds in which the microphone can hear that it is softer.
const DOES: f32 = 3.5;
const HEARS: usize = 12;
/// The last step of AEC3 can take all of a voice. So it is one too if for so many pieces there are this many decibels more
/// than the echo that was found, hardly softer than the person speaks, and not like what was played.
const CLEAR: (usize, f32) = (6, 14.);
const NEARLY: f32 = 8.;
const UNLIKE: f32 = 0.25;
/// With less than this it was nobody, after so many pieces.
const NOBODY: (f32, usize) = (1., 8);
/// Until the echo was known once, and at most for the first so many samples in which Swarm sounds, it is still learning the room.
const LEARNS: usize = SECOND * 6;
/// The evidence is that of so many pieces.
const PIECES: usize = 4;
/// For so long after it was quiet for nothing more is needed.
const WARY: Duration = Duration::from_secs(4);
const MORE: f32 = 1.5;

/// Somebody speaks if there is a voice this many decibels louder than Swarm's can be. Swarm is quiet for them after so many samples of
/// that, and if it goes on for so many, from its beginning, it is a turn, whatever the words are. A pause of so many between two words is no end.
const ABOVE: f32 = 6.;
/// If the person speaks so much louder than the echo ever was, so many above the echo of that moment are enough, and it need not be so sure
/// that it is a voice: beside Swarm's that is hard to tell.
const STRONGER: f32 = 2.;
const NEARER: f32 = 2.;
const MAYBE: f32 = 0.45;
const NOTICED: usize = SECOND / 10;
const LASTS: usize = SECOND * 65 / 100;
const BETWEEN: usize = SECOND * 4 / 10;
/// It lasts only if it is there for so many pieces in a row: after a cough one piece alone can be Swarm's.
const AGAIN: usize = 2;
/// The words of such a voice can be known this much later.
const KNOWN: Duration = Duration::from_secs(6);
/// If they are louder than the echo ever was, only what is louder than the echo of that moment goes to who makes words of it, with so much before
/// it, and with pauses as long as `BETWEEN`. Of what was held back it is this much at most.
const MARGIN: usize = SECOND / 5;
const LONGEST: usize = SECOND * 2;
/// So often the echo is looked for, in samples.
const LOOK: usize = SECOND / 10;
/// The echo goes out of so many samples at once.
const BLOCK: usize = 64;

/// What the sound says about words that are heard while Swarm speaks, or right after it.
#[derive(Clone, Copy, PartialEq, Debug)]
pub enum Whose {
    /// Swarm's echo is surely gone, or there was a voice while nothing of Swarm could be heard any more.
    Persons,
    /// The echo is known, but so loud that the words can still be Swarm's.
    Maybe,
    /// They can be Swarm's, and wrongly heard. A voice says nothing about them then.
    Nobody,
}

/// An echo that seems this much louder than the person is not surely gone. One as loud seems up to 6 decibels louder, because the
/// person speaks beside it.
const LOUDER: f32 = 7.;
/// Samples from here on are cut off, and an echo that is cut off is not known. After so many in one piece it is not for so long.
const MOST: i16 = 32_000;
const CUT: usize = 3;
const DOUBT: Duration = Duration::from_secs(30);
/// So long after the loudspeaker became silent all that is heard is the person's, if at least so many pieces of 16 milliseconds are a voice.
/// With an echo that is later it is so long after the last of that instead.
const GOES: Duration = Duration::from_millis(600);
const GONE_BY: Duration = Duration::from_millis(200);
const VOICED: u32 = 6;
/// For words that come when Swarm does not speak any more this is enough: they are known after their sound.
const ANY: u32 = 2;

pub enum News {
    /// The person makes a pause, or has finished: this is the turn until now.
    Pause(Vec<i16>),
    /// They talk over Swarm, which has to be quiet now. It can still be a noise, or nothing that they want to say.
    Over,
    /// It lasts, so it is their turn.
    Turn,
}

pub struct Ears {
    echo: Echo,
    voiced: Voiced,
    leak: Leak,
    louder: Louder,
    /// Samples since the echo was looked for, and what was found first.
    looked: usize,
    first: Option<(f32, usize)>,
    /// How much of the person's voice there was over Swarm's, how much came since then, and when that was last.
    theirs: usize,
    lasts: usize,
    /// So many pieces in a row were theirs.
    in_a_row: usize,
    apart_for: usize,
    clear_at: Option<Instant>,
    /// They stopped what Swarm said last.
    stopped: bool,
    /// What the microphone heard and no block of the echo has yet, and how loud the last piece was.
    raw: Vec<i16>,
    before: f32,
    /// How much spoke for a voice in the last pieces, and for how many in a row it was too little.
    signs: VecDeque<f32>,
    nobody: usize,
    /// So many pieces in a row were clearly a voice.
    clear: usize,
    /// Pieces since it is softer.
    soft: usize,
    /// More is needed until then.
    wary: Option<Instant>,
    /// Whether the last pieces were a voice, one bit each.
    voices: u32,
    /// When there was a voice last, and how much came since then.
    voice: Option<Instant>,
    since: usize,
    /// That pause was told.
    told: bool,
    turn: VecDeque<i16>,
    /// What did not go on, to be sent after all.
    kept: VecDeque<i16>,
    /// The last piece went on. And since when, in samples, it is louder than the echo, and how much came since that was so last.
    went: bool,
    run: usize,
    softer: usize,
    /// The microphone was off until now.
    opens: bool,
    /// Voice mode is on again, and Swarm has said nothing since: who hears now never heard its voice.
    anew: bool,
    /// When Swarm said something last.
    ended: Option<Instant>,
    /// The person stopped it, and what is heard now is surely theirs, until they pause. If not, how much was heard since a voice began.
    sure: bool,
    waits: usize,
    still: usize,
    /// When a voice of theirs was there last that had lasted as long as a turn.
    lasted: Option<Instant>,
    /// Until when Swarm's voice comes out of the loudspeaker.
    sounds: Option<Instant>,
    /// How loud Swarm is to be: somebody may talk over it, or does.
    how: How,
    /// The person speaks although Swarm's voice can still be heard.
    open: bool,
    /// Seconds with and without its echo, while it speaks, and whether the echo is known.
    good: f32,
    silent: f32,
    trusted: bool,
    /// Nothing of Swarm is in the microphone, and in how many pieces in a row it was after all.
    apart: bool,
    beside: usize,
    /// Pieces in a row in which it was noticed after all.
    leaks: usize,
    /// Nobody can talk over it.
    deaf: bool,
    /// How loud the last piece was, in decibels, and how loud the person speaks.
    loud: f32,
    person: f32,
    /// They were only heard over Swarm so far, and never in silence.
    guessed: bool,
    /// The echo was known once, and for so many samples Swarm sounded until then.
    knew: bool,
    sounded: usize,
    /// Somebody else spoke while Swarm says what it says now, and there was any voice in it.
    beside_it: bool,
    any: bool,
    /// All of that was said, or it was stopped.
    said: bool,
    /// How loud Swarm is in the microphone, and until when that is no use, because it was cut off or the echo was lost.
    swarm: f32,
    /// Swarm was noticed in it at all. Until then all words are the person's: headphones are known only after some seconds.
    noticed: bool,
    doubt: Option<Instant>,
    /// Since when the loudspeaker is silent, and how much of a voice there was after the last echo.
    silence: Option<Instant>,
    after: u32,
}

/// In decibels: 0 is the most.
fn db(sound: impl Iterator<Item = f32>) -> f32 {
    let (sum, n) = sound.fold((0f64, 0), |(sum, n), s| (sum + (s as f64 / 32768.).powi(2), n + 1));
    (10. * (sum / n.max(1) as f64).max(1e-9).log10()) as f32
}

impl Ears {
    pub fn new() -> Ears {
        Ears {
            echo: Echo::new(),
            voiced: Voiced::new(),
            leak: Leak::new(),
            louder: Louder::new(),
            looked: 0,
            first: None,
            theirs: 0,
            lasts: 0,
            in_a_row: 0,
            apart_for: 0,
            clear_at: None,
            stopped: false,
            raw: vec![],
            before: -90.,
            signs: VecDeque::new(),
            nobody: 0,
            clear: 0,
            soft: 0,
            wary: None,
            how: How::Loud,
            apart: false,
            beside: 0,
            voices: 0,
            voice: None,
            since: 0,
            told: true,
            turn: VecDeque::new(),
            kept: VecDeque::new(),
            went: false,
            run: 0,
            softer: 0,
            lasted: None,
            ended: None,
            sure: false,
            waits: 0,
            still: 0,
            opens: false,
            anew: false,
            sounds: None,
            open: false,
            good: 0.,
            silent: 0.,
            trusted: false,
            leaks: 0,
            deaf: false,
            loud: -90.,
            person: FAINT,
            guessed: false,
            knew: false,
            sounded: 0,
            beside_it: false,
            any: false,
            said: false,
            swarm: -90.,
            noticed: false,
            doubt: None,
            silence: None,
            after: 0,
        }
    }

    /// This went to the loudspeaker just now, and so many samples wait in it.
    pub fn played(&mut self, sound: &[i16], rate: u32, waits: u64, now: Instant) {
        self.echo.played(sound, rate, waits, now);
        if sound.iter().any(|s| *s != 0) {
            // A long pause in what it says is no end of it.
            if std::mem::take(&mut self.said) {
                (self.beside_it, self.any) = (false, false);
            }
            if !self.plays(now) {
                // Whoever speaks at that moment goes on.
                self.open = self.voice.is_some_and(|v| now.saturating_duration_since(v) < Duration::from_millis(100));
                self.turn.clear();
                self.how = How::Loud;
                (self.theirs, self.stopped, self.lasted, self.anew) = (0, false, None, false);
                (self.sure, self.waits) = (true, 0);
            }
            self.sounds = Some(now + Duration::from_secs_f64(waits as f64 / rate as f64));
            if !self.is_quiet() {
                self.silence = None;
            }
        }
    }

    /// Voice mode was left and is there again: the room, the echo and how loud the person speaks are the same.
    pub fn again(&mut self) {
        (self.deaf, self.stopped, self.told, self.anew) = (false, false, true, true);
        self.turn.clear();
        self.kept.clear();
    }

    /// The microphone was off, and is on now.
    pub fn opens(&mut self) {
        self.opens = true;
    }

    /// Swarm says nothing more now.
    pub fn ends(&mut self, now: Instant) {
        self.falls_silent(now);
        (self.ended, self.said) = (Some(now), true);
        self.sounds = self.sounds.map(|s| s.min(now).checked_sub(REST).unwrap_or(s));
        self.how = How::Loud;
    }

    /// The person stopped Swarm with their words: all that comes now is theirs.
    pub fn stopped(&mut self, now: Instant) {
        self.ends(now);
        (self.open, self.stopped, self.sure, self.waits) = (true, true, true, 0);
    }

    /// Swarm's echo is louder than the person, or nobody knows yet how loud they are.
    fn is_louder(&self) -> bool {
        self.person <= FAINT || self.swarm >= self.person + LOUDER
    }

    /// How loud the person speaks, or how loud somebody usually does.
    fn expected(&self) -> f32 {
        if self.person > FAINT { self.person } else { USUAL }
    }

    /// They speak louder than Swarm's echo ever was.
    fn is_strong(&self) -> bool {
        self.person > self.louder.ever()
    }

    fn falls_silent(&mut self, now: Instant) {
        if self.silence.is_none() {
            (self.silence, self.after) = (Some(now), 0);
        }
    }

    /// Whose the words are that are heard now, as far as the sound says that.
    pub fn whose(&self, now: Instant) -> Whose {
        let doubt = self.doubt.is_some_and(|d| now < d);
        let gone = self.trusted && !doubt && !self.is_louder();
        match () {
            _ if self.is_apart() || !self.noticed || gone || self.is_clearly(now) => Whose::Persons,
            // What was heard before the voice comes along with it, so while Swarm speaks this is not enough if the echo is not known.
            // A pause in what it says is not enough either: that voice was in an earlier silence.
            _ if self.after >= VOICED && (!doubt || !self.plays(now) && self.silence.is_some()) => Whose::Persons,
            _ if self.trusted && !doubt => Whose::Maybe,
            _ => Whose::Nobody,
        }
    }

    /// There was a voice lately that was louder than Swarm's can have been. Then their words are not lost, also if the echo is not known.
    pub fn is_clearly(&self, now: Instant) -> bool {
        self.clear_at.is_some_and(|c| now < c + KNOWN)
    }

    /// A voice louder than the echo ever was lasted as long as a turn: the words are the person's then, also if Swarm said the same just then.
    pub fn is_theirs(&self, now: Instant) -> bool {
        self.is_apart() || self.is_strong() && self.lasted.is_some_and(|l| now < l + KNOWN)
    }

    /// Whether the person said anything since Swarm began to speak. If not, all words are its own, however late they come.
    pub fn spoke(&self, now: Instant) -> bool {
        self.is_apart() || !self.noticed || self.stopped || self.anew || self.is_clearly(now) || self.after >= ANY
    }

    /// Whether there was a voice when nothing of Swarm could be heard any more. One moment alone can be a noise.
    pub fn is_after(&self, now: Instant) -> bool {
        self.after >= VOICED && self.silence.is_some() && !self.plays(now)
    }

    /// How long after it was played Swarm's voice can still be heard.
    pub fn late(&self) -> Duration {
        Duration::from_millis(self.louder.late().unwrap_or(self.echo.delay().max(0) as usize) as u64) + GONE_BY
    }

    /// The same, if it was ever heard. Not for `examples/over`.
    #[allow(dead_code)]
    pub fn known_late(&self) -> Option<Duration> {
        self.louder.late().map(|_| self.late())
    }

    /// Whether Swarm speaks, also in a short pause.
    fn plays(&self, now: Instant) -> bool {
        self.is_quiet() || self.sounds.is_some_and(|s| now < s + REST)
    }

    /// How loud it has to be now.
    pub fn how(&self) -> How {
        self.how
    }

    pub fn is_quiet(&self) -> bool {
        self.how == How::Quiet
    }

    /// Nothing of Swarm gets into the microphone, as with headphones.
    pub fn is_apart(&self) -> bool {
        self.apart && self.beside == 0
    }

    /// Whether the echo is known. Only `examples/over` wants to know this.
    #[allow(dead_code)]
    pub fn is_trusted(&self) -> bool {
        self.trusted
    }

    /// Swarm speaks again: nobody wanted to say anything.
    pub fn go_on(&mut self, now: Instant) {
        (self.how, self.open, self.voices, self.wary, self.theirs) = (How::Loud, false, 0, Some(now + WARY), 0);
        self.signs.clear();
        (self.silence, self.lasted) = (None, None);
        self.sounds = Some(now);
    }

    /// It has just begun to learn how it sounds in this room, so what it takes for a voice says nothing about whether it can listen
    /// while it speaks. Not if its voice is cut off: that is not learned.
    pub fn learns(&self) -> bool {
        !self.knew && self.sounded < LEARNS && self.doubt.is_none()
    }

    /// Whether there was surely a voice beside what Swarm says now, or said last, also while nothing is heard. If Swarm was never noticed in
    /// the microphone, any voice is that.
    pub fn is_beside(&self) -> bool {
        self.beside_it || self.any && !self.noticed
    }

    /// Nothing is heard while Swarm speaks, from now on.
    pub fn is_deaf(&mut self, deaf: bool) {
        self.deaf = deaf;
    }

    /// When the person's voice was heard last.
    pub fn voice(&self) -> Option<Instant> {
        self.voice
    }

    /// How loud the microphone was last, without Swarm.
    pub fn loud(&self) -> f32 {
        self.loud
    }

    /// What the microphone heard: gives what goes to who makes words of it, and what happened. With a voice over
    /// Swarm's more comes back than went in, because its beginning was held back.
    pub fn heard(&mut self, sound: &[i16], now: Instant) -> (Vec<i16>, Option<News>) {
        if std::mem::take(&mut self.opens) {
            // What was played while it was off has to go by, or its echo would seem later than it is.
            let off = self.echo.since(now).as_secs_f64().min(LONGEST as f64 / SECOND as f64);
            let off = ((off * SECOND as f64) as usize).saturating_sub(sound.len());
            // In whole blocks, with what is left from before.
            let off = (self.raw.len() + off).next_multiple_of(BLOCK) - self.raw.len();
            if off > 0 {
                self.heard(&vec![0; off], now);
            }
        }
        self.raw.extend_from_slice(sound);
        let mut clean = self.echo.heard(sound, now);
        let raw: Vec<i16> = self.raw.drain(..clean.len()).collect();
        let before = db(raw.iter().map(|s| *s as f32));
        let cut = raw.iter().filter(|s| s.unsigned_abs() >= MOST as u16).count() >= CUT;
        // Before the last step the voice is whole, but more of Swarm is in it.
        let mut plain = std::mem::take(&mut self.echo.plain);
        // It takes something away and adds nothing. While Swarm is hardly to be heard it can guess an echo that is not there,
        // which would be a sound that nobody made. A part of what comes out is of the piece before.
        let most = before.max(std::mem::replace(&mut self.before, before)).max(FAINT) + 3.;
        for made in [&mut clean, &mut plain] {
            if db(made.iter().map(|s| *s as f32)) > most {
                made.copy_from_slice(&raw);
            }
        }
        let rest = db(clean.iter().map(|s| *s as f32));
        self.leak.hear(&self.echo.beside, &plain, &clean, &raw);
        self.louder.played(&self.echo.beside);
        let plays = self.plays(now);
        self.looked += clean.len();
        if plays && self.looked >= LOOK && before > QUIETEST {
            self.looked = 0;
            if let Some((louder, late)) = self.leak.found(false) {
                // The first time it can be by chance, and counts from when it is sure.
                let first = self.first.filter(|f| f.1.abs_diff(late) <= AROUND.0 as usize).unwrap_or((louder, late));
                self.first = Some(first);
                if self.noticed || self.leak.found(true).is_some() {
                    if self.louder.late().is_none() {
                        self.louder.found(first.0, first.1);
                    }
                    self.louder.found(louder, late);
                    (self.noticed, self.silent) = (true, 0.);
                }
            }
        }
        let echoes = plays || self.sounds.is_some_and(|s| now < s + REST + LATE);
        // Not every loudspeaker says how much waits in it, so the time alone does not say that it sounds.
        if plays {
            self.learn(before, rest, clean.len());
            self.knew |= self.trusted;
            self.sounded += clean.len();
            if self.how == How::Loud && db(self.echo.beside.iter().copied()) > PLAYED {
                self.swarm += (before - self.swarm) * if before > self.swarm { 0.3 } else { 0.02 };
            }
            if !self.noticed && !self.apart && before > NOTHING {
                self.noticed = cut || self.leak.found(true).is_some();
            }
            if cut {
                self.doubt = Some(now + DOUBT);
            }
        }
        if self.apart {
            // Nothing is to be taken out, and so nothing can be taken away.
            (clean, plain) = (raw.clone(), raw);
        }
        self.loud = db(plain.iter().map(|s| *s as f32));
        let least = match () {
            _ if !echoes => FAINT,
            _ if self.apart => (self.person - 2. * SOFTER).max(NEAR),
            _ => (self.person - SOFTER).max(FAINT),
        };
        let (mut voiced, mut maybe) = (0, 0);
        for v in self.voiced.hear(&plain) {
            let is = v >= VOICE && self.loud > least;
            voiced += u32::from(is);
            maybe += u32::from(v >= MAYBE);
            self.voices = self.voices << 1 | u32::from(is);
        }
        let run = |(least, of): (u32, u32)| (self.voices & ((1 << of) - 1)).count_ones() >= least;
        let speaks = run(if plays { OVER } else { AFTER });
        // The echo is known no more, if it is also in what has none.
        let leaks = plays && !self.apart && rest > self.expected() - LEAKS && self.leak.is_in(Of::Clean);
        self.leaks = if leaks { self.leaks + 1 } else { 0 };
        if self.leaks >= 6 {
            (self.trusted, self.good) = (false, 0.);
            if self.is_louder() {
                self.doubt = self.doubt.max(Some(now + DOUBT / 3));
            }
            self.signs.clear();
        }
        if plays && !self.is_quiet() {
            let like = self.leak.likeness(self.echo.delay());
            let clear = voiced > 0 && self.leak.more > CLEAR.1 && self.loud > self.expected() - NEARLY && like < UNLIKE;
            self.clear = if clear { self.clear + 1 } else { 0 };
            let sign = self.evidence(before, rest, like);
            self.signs.push_back(sign);
            if self.signs.len() > 2 * PIECES {
                self.signs.pop_front();
            }
        }
        // Swarm's last words can come late.
        let own = echoes && !plays && !self.apart && !self.open && speaks && self.leak.likeness(self.echo.delay()) >= SAME;
        let goes = GOES.max(Duration::from_millis(self.echo.delay().max(0) as u64) + GONE_BY);
        if self.silence.is_some_and(|s| now >= s + goes) {
            self.after += voiced;
        }
        // Who speaks for the first time while Swarm does is heard there too, once that is surely not its echo. Else none of their words
        // would count: Swarm could be louder than they are.
        let first = plays && !self.apart && (self.guessed || self.person <= FAINT) && self.trusted && self.doubt.is_none_or(|d| now >= d);
        let first = first && self.sign(PIECES) > SURE && self.loud > USUAL - SOFTER;
        if voiced > 0 && (!echoes || first) {
            self.guessed = first;
            // Loud words count more: a voice goes up and down.
            self.person += (self.loud - self.person) * if self.loud > self.person { 0.3 } else { 0.02 };
        }
        // Whether that is the person is known without the echo: it is louder than that can be.
        let nobody = if self.apart { FAINT } else { f32::MAX };
        let (most, near) = self.louder.most(clean.len()).unwrap_or((nobody, nobody));
        let stronger = self.person > self.louder.ever() + STRONGER;
        let (least, voice) = if stronger { (near + NEARER, maybe) } else { (most + ABOVE, voiced) };
        let doubt = self.doubt.is_some_and(|d| now < d);
        let louder = echoes && !doubt && before > least;
        let above = louder && voice > 0 && self.loud > (self.person - SOFTER).max(FAINT);
        if above {
            self.clear_at = Some(now);
        }
        let is = above || self.is_quiet() && !doubt && voiced > 0 && speaks && self.sign(PIECES) > SURE;
        self.in_a_row = if is { self.in_a_row + 1 } else { 0 };
        if is {
            self.lasts = if self.theirs == 0 { 0 } else { self.lasts + self.apart_for } + clean.len();
            (self.theirs, self.apart_for) = (self.theirs + clean.len(), 0);
        } else {
            self.apart_for += clean.len();
            if self.apart_for > BETWEEN {
                self.theirs = 0;
            }
        }
        let noticed = !self.deaf && self.theirs >= NOTICED;
        let over = plays && (noticed || self.is_over(speaks, now));
        let pauses = echoes && !plays && speaks && !own;
        self.any |= plays && speaks;
        self.beside_it |= pauses || plays && (self.theirs >= NOTICED || self.trusted && !doubt && self.sign(PIECES) > SURE);
        // One moment alone can be a key or a breath.
        let sure = match () {
            _ if !echoes || self.open => self.voices & (self.voices >> 1) & 3 != 0,
            _ if plays => over,
            _ => speaks && !own,
        };
        if voiced > 0 && sure {
            (self.voice, self.since, self.told) = (Some(now), 0, false);
        } else {
            self.since += clean.len();
        }

        let mut news = None;
        let was = self.open;
        if plays && !self.is_quiet() {
            // Softer first: that hardly anybody minds, and the person is much better heard then.
            self.open = over || self.open && self.how == How::Soft;
            self.soft += 1;
            if over && self.is_apart() || noticed || self.stays() {
                self.how = How::Quiet;
                self.falls_silent(now);
                news = Some(News::Over);
            } else if over && self.how == How::Loud {
                (self.how, self.nobody, self.soft) = (How::Soft, 0, 0);
            } else if self.how == How::Soft && self.is_nobody() {
                (self.how, self.open) = (How::Loud, false);
            }
        } else if pauses {
            self.open = true;
        }
        let lasts = self.theirs >= NOTICED && self.lasts >= LASTS && self.in_a_row >= AGAIN && self.is_strong();
        if lasts {
            self.lasted = Some(now);
        }
        // Without words only a voice that is louder than the echo ever was says it surely enough.
        if self.is_quiet() && lasts {
            self.theirs = 0;
            news = Some(News::Turn);
        }
        // What is louder than the echo of this moment.
        self.softer = if before > near.max(FAINT) + NEARER { 0 } else { self.softer + clean.len() };
        self.run = if self.softer > BETWEEN { 0 } else { self.run + clean.len() };
        let strong = echoes && !self.apart && !doubt && near > FAINT && near < f32::MAX && self.is_strong();
        let theirs = strong && self.run > 0;
        // Swarm speaks no more, and its last sound is still on its way: only what is louder than that is the person's. If they are known to be
        // no louder, all goes on.
        let comes = !plays && !self.apart && !self.stopped && self.ended.is_some_and(|e| now < e + self.late());
        let rests = comes && near < f32::MAX && if self.is_strong() { self.run == 0 } else { self.person <= FAINT && before < most + ABOVE };
        // They stopped it, so its last sound can come in a pause of theirs. What begins after one waits until it is known whether it is that.
        let ends = !plays && !self.apart && self.stopped && self.ended.is_some_and(|e| now < e + self.louder.late().map_or(LATE + GONE_BY, |_| self.late()));
        let waited = self.waits;
        // The same before its first sound was noticed. Then it is known, and what waited was that.
        let begins = plays && !self.apart && !self.noticed;
        if !ends && !begins {
            (self.sure, self.waits) = (!plays, 0);
        }
        let rests = rests || (ends || begins) && !self.is_sure(maybe > 0, clean.len(), now);
        // Until the echo is known all of it goes on, and who has the words looks whose they are.
        let goes = !rests && (!echoes || self.apart || if self.open { theirs || !strong } else { !self.trusted && !(plays && self.deaf) });
        if !echoes {
            self.open = false;
        }
        // The last step would take parts of the person's words as well. After Swarm spoke its last words can be in it, and who
        // has the words knows them.
        let clean = if self.trusted || self.open || louder || !plays || !self.noticed { plain } else { clean };
        let out = if !goes {
            self.kept.extend(&clean);
            let more = self.kept.len().saturating_sub(LONGEST);
            self.kept.drain(..more);
            vec![0; clean.len()]
        } else if self.open && !was || theirs && !self.went || waited > 0 && self.sure {
            let long = if theirs { BEFORE.max(self.run + MARGIN) } else { BEFORE.max(waited + MARGIN) };
            let more = self.kept.len().saturating_sub(long);
            self.kept.drain(..).skip(more).chain(clean).collect()
        } else {
            self.kept.clear();
            clean
        };
        self.went = goes;
        if !plays || self.open {
            self.turn.extend(&out);
            let more = self.turn.len().saturating_sub(TURN);
            self.turn.drain(..more);
        }
        if !self.told && self.since >= PAUSE && (!plays || self.open) {
            self.told = true;
            news = news.or(Some(News::Pause(self.turn.iter().copied().collect())));
        }
        (out, news)
    }

    /// Whether this is the person's, after they stopped Swarm: not a voice that begins now and is like what was played.
    fn is_sure(&mut self, voice: bool, samples: usize, now: Instant) -> bool {
        self.still = if voice { 0 } else { self.still + samples };
        if self.still >= PAUSE {
            (self.sure, self.waits) = (false, if self.waits >= LOOKS * FOURTH { 0 } else { self.waits });
        }
        if !self.sure && (voice || self.waits > 0) {
            self.waits += samples;
            if self.waits >= LOOKS * FOURTH {
                let like = self.leak.raw_likeness(self.louder.late());
                self.sure = like < SURELY;
                if like < SAME {
                    // Nothing like Swarm's voice is in it, so their words count when they come.
                    self.clear_at = Some(now);
                }
            }
        }
        if self.sure {
            self.waits = 0;
        }
        self.sure
    }

    /// How much speaks for a voice that is not Swarm's, from one piece of sound: how loud it is after all steps, how much
    /// more there was than the echo that was found, and that it is not like what was played. The numbers are those
    /// that told the voices of examples/over apart best, in other rooms than it measures with.
    fn evidence(&self, before: f32, rest: f32, like: f32) -> f32 {
        let loud = (rest - self.expected()).clamp(-38., 5.);
        let gone = (rest - before).clamp(-50., 0.);
        let more = self.leak.more.clamp(-20., 20.);
        0.28 * loud - 0.15 * gone + 0.1 * more - 6.7 * like + 5.6
    }

    /// The mean of the last pieces.
    fn sign(&self, of: usize) -> f32 {
        if self.signs.len() < of { f32::MIN } else { self.signs.iter().rev().take(of).sum::<f32>() / of as f32 }
    }

    /// Whether somebody talks over Swarm, or may.
    fn is_over(&self, speaks: bool, now: Instant) -> bool {
        if self.apart {
            return speaks;
        }
        let wary = self.wary.is_some_and(|w| now < w);
        self.trusted && !self.deaf && (self.sign(PIECES) > MAY + if wary { MORE } else { 0. } || self.is_clear() && !wary)
    }

    fn is_clear(&self) -> bool {
        self.clear >= CLEAR.0
    }

    /// Whether it went on since Swarm is softer.
    fn stays(&self) -> bool {
        self.how == How::Soft && (self.is_clear() || self.sign(PIECES) > SURE || self.soft >= HEARS && self.sign(2 * PIECES) > DOES)
    }

    /// Whether nothing speaks for it any more.
    fn is_nobody(&mut self) -> bool {
        self.nobody = if self.sign(PIECES) < NOBODY.0 { self.nobody + 1 } else { 0 };
        self.nobody >= NOBODY.1
    }

    /// How well the echo goes, from one piece in which Swarm speaks.
    fn learn(&mut self, before: f32, after: f32, samples: usize) {
        let took = samples as f32 / RATE as f32;
        if before < NOTHING {
            // What is hardly played is not heard with a loudspeaker either.
            self.silent += if db(self.echo.beside.iter().copied()) > PLAYED { took } else { 0. };
            self.beside = 0;
        } else {
            self.silent = 0.;
            // The headphones are off, and it comes out of a loudspeaker.
            self.beside = if self.apart && self.leak.is_in(Of::Raw) { self.beside + 1 } else { 0 };
            if self.beside >= 8 {
                (self.apart, self.trusted, self.good) = (false, false, 0.);
            }
            let gone = before - after;
            // While the person speaks too less of it goes, and that says nothing.
            if gone >= GONE || after < NOTHING {
                self.good += took;
            }
        }
        self.apart |= self.silent >= APART;
        self.trusted |= self.good >= TRUST || self.apart;
    }
}

/// What is left is compared with what was played, at a quarter of the rate: the low half of a voice is enough. So
/// long a piece of it, with what was played up to so much earlier.
const FOURTH: usize = 4;
const LOOKS: usize = SECOND / FOURTH * 35 / 100;
const BACK: usize = SECOND / FOURTH * LATEST / 1000;
/// The delay is known, and what a room adds to it, in milliseconds. Two voices are always a little alike, if one looks
/// at many delays.
const AROUND: (i32, i32) = (16, 60);
/// From here on it is the same voice: 1 is all the same, and 0 has nothing to do with it.
const SAME: f32 = 0.3;
/// The same if one looks at all delays.
const SURELY: f32 = 0.45;

/// Whether Swarm's own voice is in what is heard: then it has the same waves, a while later.
struct Leak {
    played: Waves,
    /// Before the last step, after it, and before all of them.
    left: Waves,
    clean: Waves,
    raw: Waves,
    /// How many decibels louder what is left is than the echo that was found.
    more: f32,
}

#[derive(Clone, Copy)]
enum Of {
    Clean,
    Raw,
}

#[derive(Default)]
struct Waves {
    /// The last samples, for the next one at the lower rate, and that before it.
    last: [f32; 2 * FOURTH],
    n: usize,
    before: f32,
    all: VecDeque<f32>,
}

impl Waves {
    fn hear(&mut self, sound: impl Iterator<Item = f32>) {
        for s in sound {
            self.last[self.n % (2 * FOURTH)] = s;
            self.n += 1;
            if self.n % FOURTH == 0 {
                let mean = self.last.iter().sum::<f32>() / self.last.len() as f32;
                // The high ones count as much as the low ones, which are louder in each voice.
                self.all.push_back(mean - self.before);
                self.before = mean;
                if self.all.len() > LOOKS + BACK {
                    self.all.pop_front();
                }
            }
        }
    }
}

/// In parts, so that the processor does many at once.
fn dot(a: &[f32], b: &[f32]) -> f32 {
    let mut sums = [0f32; 16];
    for (a, b) in a.chunks_exact(16).zip(b.chunks_exact(16)) {
        for i in 0..16 {
            sums[i] += a[i] * b[i];
        }
    }
    sums.iter().sum()
}

/// How much the last sound is like what was played, at the one of these delays at which it is most like it.
fn like(sound: &mut Waves, played: &mut Waves, delays: std::ops::Range<usize>) -> f32 {
    most_like(sound, played, delays).0
}

/// The same, with that delay and how many decibels louder the sound is.
fn most_like(sound: &mut Waves, played: &mut Waves, delays: std::ops::Range<usize>) -> (f32, usize, f32) {
    let (sound, played) = (sound.all.make_contiguous(), played.all.make_contiguous());
    let last = (played.len() + 1).saturating_sub(LOOKS);
    if sound.len() < LOOKS || last <= delays.start {
        return (0., 0, 0.);
    }
    let sound = &sound[sound.len() - LOOKS..];
    let own = dot(sound, sound);
    let longest = delays.end.min(last);
    let played = &played[last - longest..played.len() - delays.start];
    let mut best = (0., 0, 0.);
    for (n, p) in played.windows(LOOKS).enumerate() {
        let all = dot(p, p);
        let is = dot(sound, p).abs() / (own * all).sqrt().max(1.);
        if is > best.0 {
            best = (is, longest.saturating_sub(n + 1), 10. * (own / all.max(1.)).log10());
        }
    }
    best
}

impl Leak {
    fn new() -> Leak {
        Leak { played: Waves::default(), left: Waves::default(), clean: Waves::default(), raw: Waves::default(), more: 0. }
    }

    fn hear(&mut self, played: &[f32], left: &[i16], clean: &[i16], raw: &[i16]) {
        self.played.hear(played.iter().copied());
        self.left.hear(left.iter().map(|s| *s as f32));
        self.clean.hear(clean.iter().map(|s| *s as f32));
        self.raw.hear(raw.iter().map(|s| *s as f32));
        let found = db(raw.iter().zip(left).map(|(r, l)| *r as f32 - *l as f32));
        self.more = db(left.iter().map(|s| *s as f32)) - found;
    }

    /// How much what is left is like what was played so many milliseconds earlier.
    fn likeness(&mut self, delay: i32) -> f32 {
        let at = |ms: i32| ms.max(0) as usize * SECOND / FOURTH / 1000;
        like(&mut self.left, &mut self.played, at(delay - AROUND.0)..at(delay + AROUND.1))
    }

    /// Where Swarm's voice is in what the microphone hears: how many decibels louder than it was played, and how many milliseconds later.
    /// The `first` time both halves of the sound have to be like it: the beginning of a word alone is like that of any other.
    fn found(&mut self, first: bool) -> Option<(f32, usize)> {
        let (is, late, louder) = most_like(&mut self.raw, &mut self.played, 0..BACK);
        (is >= SURELY && (!first || self.halves(late) >= SAME)).then_some((louder, late * 1000 * FOURTH / SECOND))
    }

    /// How much the half of the sound that is less like what was played so much earlier is like it.
    fn halves(&mut self, late: usize) -> f32 {
        let (sound, played) = (self.raw.all.make_contiguous(), self.played.all.make_contiguous());
        let (sound, played) = (&sound[sound.len() - LOOKS..], &played[played.len() - late - LOOKS..played.len() - late]);
        let like = |of: std::ops::Range<usize>| {
            let (s, p) = (&sound[of.clone()], &played[of]);
            dot(s, p).abs() / (dot(s, s) * dot(p, p)).sqrt().max(1.)
        };
        like(0..LOOKS / 2).min(like(LOOKS / 2..LOOKS))
    }

    /// How much what was heard last is like what was played: so many milliseconds before, if that is known.
    fn raw_likeness(&mut self, late: Option<usize>) -> f32 {
        let at = |ms: usize| ms * SECOND / FOURTH / 1000;
        let delays = late.map_or(0..BACK, |l| at(l.saturating_sub(AROUND.1 as usize))..at(l + AROUND.1 as usize));
        like(&mut self.raw, &mut self.played, delays)
    }

    /// Whether it is Swarm's, however late the microphone is.
    fn is_in(&mut self, of: Of) -> bool {
        like(match of { Of::Clean => &mut self.clean, Of::Raw => &mut self.raw }, &mut self.played, 0..BACK) >= SURELY
    }
}
