//! The avatar of the companion: how it moves, and what it does in each state. It is told its state, how loud
//! who speaks is and how many agents work, and knows no thread and no sound. The picture itself is
//! drawn in patches/gpui-0.2.2: src/avatar.rs there says how.
//!
//! It moves without any view being built again, and only while it is on the screen. So make one view
//! for each place, give it a box of a fixed size, and tell it what is new.

use std::f32::consts::PI;
use std::sync::{Arc, OnceLock};
use std::time::{Duration, Instant};

use gpui::prelude::*;
use gpui::{App, AvatarHandle, AvatarPicture, Bounds, Context, Corners, Hsla, Pixels, Rgba, Task, WeakEntity, Window, avatar_shift_took, canvas};

use crate::design::{self, Design, Worn};

/// A large one has about 60 pictures in a second, whatever it does, if the graphics are quick enough: one with each picture of
/// the window, or with every second or third on a screen that has many more. It is not to be so soon after the one before.
const SMOOTH: Duration = Duration::from_micros(16_667);
const SOON: Duration = Duration::from_micros(9_500);
/// Between two pictures of any other: about 30 in a second while it does something, and 12 while a large one only stands there
/// without a graphics card.
const FRAME: Duration = Duration::from_millis(33);
const SLOW: Duration = Duration::from_millis(80);
/// One that is not larger only blinks while it stands there: each picture puts the whole window on the screen again,
/// and it is always there.
const SMALL: f32 = 64.;
/// Without a graphics card a small one gets only so many while something lasts, for the same reason, and this many
/// seconds after that began.
const SPARING: Duration = Duration::from_millis(250);
const BEGUN: f32 = 0.7;
/// The small cubes of Pip are thinner than a dot of a small picture, so that single dots light up and go out, and a hand gets
/// a pale rim as thick as itself. So each dot is made of up to so many times so many, as if he had at least this many dots.
const FINE: f32 = 96.;
const FINEST: f32 = 3.;
/// It begins so many seconds before the lids move.
const BLINKS: f32 = 0.04;
/// The graphics draw it at most this part of the time, so slow ones get fewer pictures.
const SHARE: u32 = 4;
/// So many seconds it takes to turn into another character. A picture that comes late takes it on by at most this many, so
/// that nothing is skipped, and after so long it has arrived in any case.
const TURNS: f32 = 0.75;
const LATE: f32 = 0.1;
const ENDS: Duration = Duration::from_secs(2);
/// After so many seconds in a state it has arrived there, or a silence is one.
const ARRIVED: f32 = 2.5;
/// Less is no voice.
const SILENT: f32 = 0.06;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum State {
    Idle,
    Listening,
    Thinking,
    Speaking,
    Working,
    /// Something waits for the person.
    Needs,
    Done,
    Trouble,
    Asleep,
}

/// Everything that glides from one state to the next.
macro_rules! manner {
    ($($name:ident)*) => {
        #[derive(Clone, Copy)]
        struct Manner { $($name: f32),* }
        const PLAIN: Manner = Manner { open: 1., ..Manner { $($name: 0.),* } };
        impl Manner {
            fn glide(&mut self, to: &Manner, k: f32) { $(self.$name = mix(self.$name, to.$name, k);)* }
        }
    };
}
manner!(open happy frown think work scatter bob roll yaw pitch ring cubes tinted talk wave jump shake slow dim);

/// What a state looks like.
struct Pose {
    manner: Manner,
    look: Option<[f32; 2]>,
    tint: Option<u32>,
    /// How fast the cubes go round.
    spin: f32,
    hands: [[f32; 3]; 2],
}

fn pose(state: State) -> Pose {
    let is = |manner, hands| Pose { manner, look: None, tint: None, spin: 1.1, hands };
    match state {
        State::Idle => is(PLAIN, [[-1.22, -0.55, 0.35], [1.22, -0.55, 0.35]]),
        State::Listening => is(Manner { open: 1.18, roll: -0.13, yaw: 0.12, ring: 1., ..PLAIN }, [[-1.2, -0.6, 0.4], [1.24, 0.2, 0.35]]),
        State::Thinking => Pose {
            look: Some([0.75, 0.8]),
            ..is(Manner { open: 0.8, think: 1., roll: 0.1, yaw: 0.22, pitch: -0.12, ..PLAIN }, [[-1.1, -0.75, 0.4], [0.38, -0.88, 1.02]])
        },
        State::Speaking => is(Manner { talk: 1., ..PLAIN }, [[-1.25, -0.35, 0.6], [1.25, -0.35, 0.6]]),
        State::Working => Pose { look: Some([0., -0.75]), ..is(Manner { open: 0.62, work: 1., pitch: 0.13, cubes: 1., ..PLAIN }, [[-0.55, -0.98, 1.], [0.55, -0.98, 1.]]) },
        State::Needs => Pose { tint: Some(0xff9f1c), ..is(Manner { open: 1.2, wave: 1., roll: 0.12, tinted: 0.35, ..PLAIN }, [[-1.22, -0.5, 0.4], [1.36, 0.72, 0.3]]) },
        State::Done => Pose { spin: 3., ..is(Manner { happy: 1., jump: 1., cubes: 0.8, scatter: 0.35, ..PLAIN }, [[-1.22, 0.92, 0.3], [1.22, 0.92, 0.3]]) },
        State::Trouble => Pose { tint: Some(0xff2f3f), ..is(Manner { open: 0.85, frown: 1., shake: 1., tinted: 0.55, ..PLAIN }, [[-0.96, -0.12, 0.72], [0.96, -0.12, 0.72]]) },
        State::Asleep => is(Manner { open: 0., bob: -0.16, roll: 0.16, pitch: 0.16, slow: 1., dim: 1., ..PLAIN }, [[-1.02, -0.92, 0.4], [1.02, -0.92, 0.4]]),
    }
}

/// One body in motion.
pub struct Life {
    time: f32,
    since: f32,
    manner: Manner,
    spin: f32,
    turn: f32,
    squash: f32,
    look: [f32; 2],
    glance: [f32; 2],
    hands: [[f32; 3]; 2],
    tint: [f32; 4],
    blink: f32,
    voice: f32,
    chance: u32,
}

impl Life {
    fn new() -> Self {
        let hands = pose(State::Idle).hands;
        // Two of them do not blink together.
        let chance = Instant::now().elapsed().subsec_nanos() ^ &hands as *const _ as usize as u32 | 1;
        Self { time: 0., since: 0., manner: PLAIN, spin: 0., turn: 0., squash: 1., look: [0.; 2], glance: [0.; 2], hands, tint: linear(0xff9f1c), blink: 2., voice: 0., chance }
    }

    /// From 0 to 1.
    fn chance(&mut self) -> f32 {
        self.chance ^= self.chance << 13;
        self.chance ^= self.chance >> 17;
        self.chance ^= self.chance << 5;
        (self.chance >> 8) as f32 / (1 << 24) as f32
    }

    /// Goes on by this many seconds. `loud` is the voice that counts in this state.
    fn step(&mut self, dt: f32, state: State, loud: f32, agents: usize, design: &Design, side: [f32; 2]) -> AvatarPicture {
        let mut to = pose(state);
        let small = design.is_swarm() && side[0] <= SMALL;
        // The "?" of a small one is where the right hand would wave, and only its edge would look out from behind that.
        let left = small && state == State::Needs;
        if left {
            to.hands = [to.hands[1], to.hands[0]].map(|[x, y, z]| [-x, y, z]);
            to.manner.roll = -to.manner.roll;
        }
        let energy = design.energy;
        let soon = |rate: f32| 1. - (-dt * rate).exp();
        self.since += dt;
        self.time += dt * (1. - 0.6 * self.manner.slow) * (0.6 + 0.4 * energy);
        let t = self.time;
        self.manner.glide(&to.manner, soon(7.));
        let v = self.manner;
        self.voice = mix(self.voice, loud, soon(22.));

        self.blink -= dt;
        if self.blink < -0.16 {
            self.blink = 1.6 + self.chance() * 3.4;
        }
        let lids = if self.blink < 0. && v.slow < 0.3 { (self.blink + 0.08).abs() / 0.08 } else { 1. };
        if self.chance() < dt * 0.45 {
            self.glance = if self.chance() < 0.45 { [0.; 2] } else { [(self.chance() - 0.5) * 1.5, (self.chance() - 0.5) * 0.8] };
        }
        let aim = to.look.unwrap_or(self.glance);
        for (x, aim) in self.look.iter_mut().zip(aim) {
            *x = mix(*x, aim * (1. - v.slow), soon(9.));
        }
        if let Some(tint) = to.tint {
            self.tint = linear(tint);
        }

        self.spin += dt * to.spin * energy;
        self.turn = if v.think > 0.02 {
            let beat = (t * 0.75).fract();
            let e = if beat < 0.55 { beat / 0.55 } else { 1. };
            let much = if v.think > 0.95 { (v.think * 1.05).min(1.) } else { v.think * (v.think * 1.05).min(1.) };
            ((t * 0.75).floor() + e * e * (3. - 2. * e)) * PI / 2. * much
        } else {
            0.
        };
        let hop = v.jump * (t * 5.2).sin().abs();
        let breath = (t * (1.8 - 0.7 * v.slow)).sin();
        self.squash = mix(self.squash, 1. + breath * 0.012 + (hop - 0.35 * v.jump) * 0.12 + self.voice * 0.05 * v.talk, soon(12.));

        let quick = soon(if matches!(state, State::Working | State::Needs) { 18. } else { 8. });
        for (i, (hand, mut to)) in self.hands.iter_mut().zip(to.hands).enumerate() {
            let (n, side) = (i as f32, if i == 0 { -1. } else { 1. });
            if design.is_wide() && to[0].abs() > 0.9 {
                to[0] *= WIDER;
            }
            to[1] += (t * 1.9 + n).sin() * 0.05 * energy;
            match state {
                State::Listening if i == 1 => to[0] += (t * 5.).sin() * 0.02,
                State::Speaking => {
                    to[1] += (t * 4.4 + n * 2.1).sin() * 0.2;
                    to[0] += side * (t * 3.1 + n).sin() * 0.08;
                }
                State::Working => to[1] += (t * 13. + n * PI).sin().max(0.) * 0.17,
                State::Needs if (i == 0) == left => {
                    to[0] += (t * 8.).sin() * 0.2;
                    to[1] += (t * 8.).cos() * 0.03;
                }
                State::Done => to[1] += hop * 0.35,
                _ => {}
            }
            for (x, to) in hand.iter_mut().zip(to) {
                *x = mix(*x, to, quick);
            }
        }

        let [left, right] = self.hands.map(|[x, y, z]| [x, y, z, 0.]);
        AvatarPicture {
            time: t,
            glow: design.glow * (1. - 0.7 * v.dim),
            agents: agents as f32,
            hands: f32::from(design.hands),
            tinted: v.tinted * (0.75 + 0.25 * (t * 5.).sin()),
            squash: self.squash,
            ring: v.ring,
            spin: self.spin,
            turn: self.turn,
            // In a small one each is a dot with a light around it: a white ball that comes and goes, and no cube.
            cubes: if agents > 0 && !small { v.cubes } else { 0. },
            rays: rays(design, side[1]),
            color: linear(design.color),
            light: linear(design.light),
            tint: self.tint,
            left,
            right,
            face: [v.open * lids, v.happy, v.talk * (self.voice * 1.15).min(1.), v.frown],
            mood: [self.voice, v.think, v.work, v.scatter * (1. + 0.4 * (t * 5.).sin()) + 0.12 * v.work],
            pose: [
                v.bob + breath * 0.05 * energy + hop * 0.3 - 0.02,
                v.roll + (t * 0.9).sin() * 0.03 * energy + v.wave * (t * 6.).sin() * 0.04 + v.talk * (t * 2.6).sin() * 0.05,
                v.yaw + self.look[0] * 0.34 + (t * 0.6).sin() * 0.05 * energy + v.shake * (t * 17.).sin() * 0.07,
                v.pitch - self.look[1] * 0.2 + v.talk * (t * 3.7).sin() * 0.04,
            ],
            look: [self.look[0], self.look[1], 0., 0.],
            ..Default::default()
        }
    }

    /// How near it is, so that nothing of it is cut in a place whose shorter side has so many pixels, and dots.
    fn zoom(&self, design: &Design, reach: f32, side: [f32; 2], cubes: f32) -> f32 {
        let near = if side[0] <= 200. { 1.2 } else { 1.02 };
        // The cubes go round farther out than a small place shows, and a hand that waves reaches there too.
        let busy = cubes.max(self.manner.wave).max(self.manner.jump);
        let hands = mix(near, near.min(1.), busy) / if design.is_wide() && design.hands { WIDER } else { 1. };
        // The farthest that it can be seen from its middle: it breathes, and it jumps.
        let far = ((reach + 0.08 + 0.3 * self.manner.jump) / 6.2).min(0.9);
        let edge = 0.95 - 3.2 / side[1].max(8.);
        hands.min(edge * 0.38 * (1. - far * far).sqrt() / far)
    }

    /// What it looks like some seconds after it went over to this state, with a voice where one belongs.
    pub fn shows(design: &Design, reach: f32, state: State, side: u32, ground: Rgba) -> AvatarPicture {
        let mut life = Life { chance: 1, ..Life::new() };
        let mut picture = AvatarPicture::default();
        let sides = [side as f32; 2];
        for n in 0..75 {
            life.blink = 1.; // the eyes are open
            life.glance = [0.; 2];
            let loud = if matches!(state, State::Listening | State::Speaking) { 0.45 + 0.35 * (n as f32 * 0.7).sin() } else { 0. };
            picture = life.step(1. / 30., state, loud, 4, design, sides);
        }
        picture.zoom = life.zoom(design, reach, sides, picture.cubes);
        AvatarPicture { size: sides, ground: linear_of(ground), ..picture }
    }
}

/// Each dot of a picture with so many on its shorter side is made of so many times so many.
fn rays(design: &Design, dots: f32) -> f32 {
    if design.is_swarm() { (FINE / dots.max(1.)).ceil().clamp(1., FINEST) } else { 1. }
}

/// Hands beside a wide body are so much farther out.
const WIDER: f32 = 1.13;

/// It turns from one character into another.
struct Turning {
    /// How much of the time is over, from 0 to 1.
    over: f32,
    began: Instant,
    /// The graphics are too slow to draw the new one each time, so it only begins to move when it is there.
    still: bool,
}

/// The view. It fills the box that it is in.
pub struct Avatar {
    life: Life,
    /// Who it is. Nobody until the graphics are ready for the first one.
    worn: Option<Arc<Worn>>,
    turning: Option<Turning>,
    /// Tells the one that was asked for last from those before.
    asked: usize,
    /// Not even the first one could be made, so nobody asks again.
    failed: bool,
    state: State,
    agents: usize,
    heard: f32,
    said: f32,
    /// When there was a voice last.
    voice: Instant,
    ground: [f32; 4],
    handle: AvatarHandle,
    /// The shorter side, in pixels of the window and in dots of the screen.
    side: [f32; 2],
    stepped: Instant,
    /// When its last picture was due, while it has one with each of the window.
    due: Instant,
    runs: bool,
    /// It stands still until it blinks.
    rests: bool,
    /// There is no graphics card.
    soft: bool,
    /// Tells a picture that is not awaited any more from the next one.
    turns: usize,
}

impl Avatar {
    /// `ground` is the color behind it. Its light falls on that and ends round, before the edge of its place,
    /// so there is no card to be seen, however large it is: the second value changes nothing any more.
    pub fn new(ground: impl Into<Hsla>, _large: bool) -> Self {
        let now = Instant::now();
        Self { life: Life::new(), worn: None, turning: None, asked: 0, failed: false, state: State::Idle, agents: 0, heard: 0., said: 0., voice: now, ground: linear_of(ground.into().into()), handle: AvatarHandle::default(), side: [0.; 2], stepped: now, due: now, runs: false, rests: false, soft: false, turns: 0 }
    }

    #[allow(dead_code)] // the app uses `put_on`: see character.rs
    /// It becomes this character: the text of a design, as docs/avatar.md has it. That takes up to some seconds, and
    /// until then, or if something is wrong with the text, it stays who it is. The answer says what is wrong.
    pub fn wear(&mut self, text: &str, cx: &mut Context<Self>) -> Task<Result<(), String>> {
        self.asked += 1;
        let (asked, made) = (self.asked, design::make(text));
        cx.spawn(async move |this, cx| {
            let worn = match made.await {
                Ok(worn) => worn,
                Err(why) => {
                    // Nobody was there before it: then Pip is.
                    let _ = this.update(cx, |a, cx| {
                        if a.asked == asked && a.worn.is_none() && !a.failed {
                            a.failed = true;
                            a.wear(design::READY[0], cx).detach_and_log_err(cx);
                        }
                    });
                    return Err(why.into());
                }
            };
            let _ = this.update(cx, |a, cx| {
                if a.asked == asked {
                    a.put_on(worn, false, cx);
                }
            });
            Ok(())
        })
    }

    /// It becomes this one, whatever was asked for before: at once, or what is seen now `turns` into it if the graphics
    /// are quick enough for that.
    #[allow(dead_code)] // the examples only use `wear`
    pub fn put_on(&mut self, worn: Arc<Worn>, turns: bool, cx: &mut Context<Self>) {
        self.asked += 1;
        let turns = turns && self.worn.is_some() && self.handle.is_painted() && self.shift_took().is_some_and(|t| t * SHARE <= FRAME * 2);
        self.turning = None;
        if turns {
            self.handle.shift_to(worn.look.clone());
        } else {
            self.handle.wear(worn.look.clone());
        }
        self.worn = Some(worn);
        self.life.since = 0.;
        self.rouse();
        if turns {
            self.life.blink = self.life.blink.max(TURNS + 0.5); // it comes with open eyes
        }
        self.step();
        if turns {
            self.turning = Some(Turning { over: 0., began: Instant::now(), still: self.took() * SHARE > FRAME });
        }
        cx.notify();
    }

    /// How long the graphics take for a picture of it here.
    fn took(&self) -> Duration {
        self.worn.as_ref().map_or(Duration::ZERO, |w| w.look.took().mul_f32((self.side[1] * rays(&w.design, self.side[1])).powi(2) / 10_000.))
    }

    /// And how much longer while it turns into another one, if it can.
    fn shift_took(&self) -> Option<Duration> {
        avatar_shift_took(self.side[1])
    }

    /// Goes on with turning into another one. Says whether that is all that moves.
    fn turn(&mut self, dt: f32) -> bool {
        let Some(t) = &mut self.turning else { return false };
        t.over += dt.min(LATE) / TURNS;
        if t.over >= 1. || t.began.elapsed() > ENDS {
            self.turning = None;
            self.handle.shifts(None);
            return false;
        }
        self.handle.shifts(Some(t.over * t.over * (3. - 2. * t.over)));
        t.still
    }

    /// Somebody else says who it is. If not, it begins as Pip by itself.
    #[allow(dead_code)]
    pub fn is_given(mut self) -> Self {
        self.asked = 1;
        self
    }

    /// Who it is now.
    #[allow(dead_code)] // for the examples
    pub fn worn(&self) -> Option<&Design> {
        self.worn.as_ref().map(|w| &w.design)
    }

    /// It can rest just now, and then the next picture is far away.
    fn rouse(&mut self) {
        if std::mem::take(&mut self.rests) {
            (self.runs, self.turns) = (false, self.turns + 1);
        }
    }

    /// The theme is another one.
    pub fn on(&mut self, ground: impl Into<Hsla>, cx: &mut Context<Self>) {
        self.ground = linear_of(ground.into().into());
        self.life.since = 0.;
        cx.notify();
    }

    /// It goes over to this state, with so many agents at work. The same again changes nothing.
    pub fn is(&mut self, state: State, agents: usize, cx: &mut Context<Self>) {
        if self.state != state {
            self.state = state;
            self.life.since = 0.;
            self.life.squash = 0.9;
            self.rouse();
            cx.notify();
        }
        self.agents = agents;
    }

    /// How loud the person is, from 0 to 1. It counts while it listens.
    pub fn hears(&mut self, loud: f32) {
        self.heard = loud.clamp(0., 1.);
    }

    /// How loud its own voice is, from 0 to 1. It counts while it speaks.
    pub fn says(&mut self, loud: f32) {
        self.said = loud.clamp(0., 1.);
    }

    fn step(&mut self) {
        let Some(worn) = self.worn.clone() else { return };
        let dt = self.stepped.elapsed().as_secs_f32().min(0.25);
        self.stepped = Instant::now();
        if self.turn(dt) {
            return;
        }
        if std::mem::take(&mut self.rests) {
            self.life.blink = self.life.blink.min(BLINKS);
        }
        let loud = match self.state {
            State::Listening => self.heard,
            State::Speaking => self.said,
            _ => 0.,
        };
        if loud > SILENT {
            self.voice = self.stepped;
        }
        // Who listens moves less than who speaks.
        let loud = if self.state == State::Listening { loud * 0.5 } else { loud };
        let mut picture = self.life.step(dt, self.state, loud, self.agents, &worn.design, self.side);
        picture.zoom = self.life.zoom(&worn.design, worn.look.reach(), self.side, picture.cubes);
        picture.ground = self.ground;
        self.handle.set(picture);
    }

    /// How long until the next picture, or nothing while it stands still.
    fn pace(&mut self) -> Option<Duration> {
        self.worn.as_ref()?;
        let took = self.took();
        let smooth = !self.soft && self.side[0] > SMALL;
        if let Some(t) = &self.turning {
            let took = self.shift_took().unwrap_or_default() + if t.still { Duration::ZERO } else { took };
            return Some(if smooth { smoothly(took) } else { FRAME.max(took * SHARE) });
        }
        let arrived = self.life.since > ARRIVED;
        let wait = match self.state {
            State::Asleep if arrived => return None,
            _ if smooth => return Some(smoothly(took)),
            State::Idle if arrived && self.side[0] <= SMALL && self.life.blink > BLINKS + 0.2 => {
                self.rests = true;
                return Some(Duration::from_secs_f32(self.life.blink - BLINKS));
            }
            State::Idle if arrived => SLOW,
            State::Listening if arrived && self.voice.elapsed().as_secs_f32() > ARRIVED => SLOW,
            _ if self.soft && self.side[0] <= SMALL && self.life.since > BEGUN => SPARING,
            _ => FRAME,
        };
        Some(wait.max(took * SHARE))
    }

    fn paint(&mut self, place: Bounds<Pixels>, window: &mut Window, cx: &mut Context<Self>) {
        let side = place.size.width.min(place.size.height);
        self.side = [f32::from(side), f32::from(side) * window.scale_factor()];
        window.paint_avatar(place, Corners::default(), &self.handle);
        if self.asked == 0 {
            self.wear(design::READY[0], cx).detach_and_log_err(cx);
        }
        if !self.runs && self.worn.is_some() {
            self.runs = true;
            self.soft = window.gpu_specs().is_some_and(|g| g.is_software_emulated);
            next(cx.weak_entity(), self.turns, window);
        }
    }
}

/// How long until the next picture of a large one that takes the graphics so long: as smooth as can be, or as any other.
fn smoothly(took: Duration) -> Duration {
    let least = took * SHARE;
    if least < (SMOOTH + FRAME) / 2 { SMOOTH } else { FRAME.max(least) }
}

/// With the next picture of the window it moves on. A hidden window has none, so then nothing happens.
fn next(avatar: WeakEntity<Avatar>, turn: usize, window: &mut Window) {
    window.on_next_frame(move |window, cx: &mut App| {
        let wait = avatar.update(cx, |a, _| {
            if a.turns != turn {
                return None;
            }
            if a.due.elapsed() < SOON {
                return Some(SMOOTH); // this one of the window is too soon
            }
            a.runs = a.handle.is_painted();
            if a.runs {
                a.step();
                window.present_again();
            }
            // What comes next depends on how it stands now.
            let wait = a.pace().filter(|_| a.runs);
            a.runs = wait.is_some();
            if wait == Some(SMOOTH) {
                // One that came late does not hold up the next.
                let now = Instant::now();
                a.due = (a.due + SMOOTH).max(now - SMOOTH / 2).min(now);
            }
            wait
        });
        let Ok(Some(wait)) = wait else { return };
        if wait == SMOOTH {
            return next(avatar, turn, window);
        }
        window
            .spawn(cx, async move |cx| {
                // The window has a picture every 16 ms or so, and this is to come before one.
                cx.background_executor().timer(together(wait).saturating_sub(Duration::from_millis(8))).await;
                let _ = cx.update(|window, _| next(avatar, turn, window));
            })
            .detach();
    });
}

/// About so long, but all that are in the window come at the same moments: two of them are one picture of it then.
fn together(wait: Duration) -> Duration {
    static BEGAN: OnceLock<Instant> = OnceLock::new();
    let now = BEGAN.get_or_init(Instant::now).elapsed().as_secs_f64();
    let one = FRAME.as_secs_f64();
    let at = ((now + wait.as_secs_f64()) / one).round() * one;
    Duration::from_secs_f64((at - now).max(one / 2.))
}

impl Render for Avatar {
    fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let this = cx.entity();
        canvas(|_, _, _| {}, move |place, _, window, cx| this.update(cx, |a, cx| a.paint(place, window, cx))).size_full()
    }
}

fn mix(a: f32, b: f32, k: f32) -> f32 {
    a + (b - a) * k
}

fn linear(color: u32) -> [f32; 4] {
    linear_of(gpui::rgb(color))
}

fn linear_of(c: Rgba) -> [f32; 4] {
    [c.r.powf(2.2), c.g.powf(2.2), c.b.powf(2.2), 1.]
}
