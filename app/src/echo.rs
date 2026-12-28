//! Takes what the loudspeaker plays out of what the microphone hears, so that Swarm does not hear
//! itself while the person can talk over it. The work is done by AEC3 of WebRTC, in Rust. It finds out by
//! itself how late the microphone is, up to `LATEST`. Nothing here knows about a device or a window.

use std::collections::VecDeque;
use std::time::{Duration, Instant};

use sonora_aec3::block::Block;
use sonora_aec3::block_processor::BlockProcessor;
use sonora_aec3::common::BLOCK_SIZE;
use sonora_aec3::config::EchoCanceller3Config;
use sonora_common_audio::push_sinc_resampler::PushSincResampler;

/// Samples a second of the microphone. What is played can have another rate.
pub const RATE: u32 = 16_000;
/// So many milliseconds after it was played Swarm's voice can come out of the microphone.
pub const LATEST: usize = 1500;
/// Each of them looks at 96 milliseconds more. WebRTC has 5.
const FILTERS: usize = LATEST.div_ceil(96);
/// What is played is brought to the other rate in parts of a second.
const PARTS: u32 = 100;
/// So much more than the loudspeaker holds may wait here: the microphone gives its sound in pieces.
const SPARE: usize = RATE as usize / 10;

pub struct Echo {
    aec: BlockProcessor,
    block: Block,
    /// From the rate of the loudspeaker to that of the microphone, and what is no whole part yet.
    other: Option<(u32, PushSincResampler)>,
    part: Vec<f32>,
    /// What was played and has no sound of the microphone beside it yet.
    played: VecDeque<f32>,
    /// What was heard and is no whole block yet.
    heard: Vec<f32>,
    /// What was played beside what `heard` gave last.
    pub beside: Vec<f32>,
    /// The same without the last step, which takes the rest of the echo and with it much of whoever speaks at
    /// the same time: to notice a voice in it this is better.
    pub plain: Vec<i16>,
    line: Block,
    /// The least that waited in `played` too long, and the samples heard since that is looked at.
    late: usize,
    since: usize,
    /// When the microphone gave its last sound.
    came: Option<Instant>,
}

impl Echo {
    pub fn new() -> Echo {
        let mut config = EchoCanceller3Config::default();
        config.delay.num_filters = FILTERS;
        config.filter.export_linear_aec_output = true;
        // It takes a room for a short delay of its own, and then finds the true one later.
        config.delay.detect_pre_echo = false;
        // As long as it knows little of the room, it takes its own voice for the person's.
        config.suppressor.dominant_nearend_detection.use_during_initial_phase = false;
        Echo {
            aec: BlockProcessor::new(&config, RATE as usize, 1, 1),
            block: Block::new(1, 1),
            other: None,
            part: vec![],
            played: VecDeque::new(),
            heard: vec![],
            beside: vec![],
            plain: vec![],
            line: Block::new(1, 1),
            late: usize::MAX,
            since: 0,
            came: None,
        }
    }

    /// This went to the loudspeaker just now, and so many samples wait in it. It has to be told before
    /// the microphone can hear it.
    pub fn played(&mut self, sound: &[i16], rate: u32, waits: u64, now: Instant) {
        // The next sound of the microphone began when the last one came. Without this each answer would
        // have another place in it, and so its echo another delay.
        if let (true, Some(came)) = (self.played.is_empty(), self.came) {
            let after = (now.saturating_duration_since(came).as_secs_f32() * RATE as f32) as usize;
            self.played.extend(std::iter::repeat_n(0., after.min(SPARE)));
        }
        let sound = sound.iter().map(|s| *s as f32);
        if rate == RATE {
            self.played.extend(sound);
        } else {
            let one = (rate / PARTS) as usize;
            if self.other.as_ref().is_none_or(|(r, _)| *r != rate) {
                self.other = Some((rate, PushSincResampler::new(one, (RATE / PARTS) as usize)));
                self.part.clear();
            }
            let Some((_, to)) = &mut self.other else { return };
            self.part.extend(sound);
            let whole = self.part.len() / one * one;
            let mut out = [0.; (RATE / PARTS) as usize];
            for piece in self.part[..whole].chunks_exact(one) {
                to.resample(piece, &mut out);
                self.played.extend(out);
            }
            self.part.drain(..whole);
        }
        // When the microphone loses sound, what was played meanwhile would wait here for good, and
        // come after its own echo.
        let held = (waits * RATE as u64 / rate as u64) as usize;
        self.late = self.late.min(self.played.len().saturating_sub(held));
        if self.since >= RATE as usize {
            if self.late > SPARE {
                self.played.drain(..self.late);
            }
            (self.late, self.since) = (usize::MAX, 0);
        }
    }

    /// How long the microphone has given nothing.
    pub fn since(&self, now: Instant) -> Duration {
        self.came.map_or(Duration::ZERO, |c| now.saturating_duration_since(c))
    }

    /// What the microphone heard, without what was played. A few samples can stay for the next time,
    /// and all of it is 0.004 seconds later.
    pub fn heard(&mut self, sound: &[i16], now: Instant) -> Vec<i16> {
        self.came = Some(now);
        self.since += sound.len();
        self.heard.extend(sound.iter().map(|s| *s as f32));
        self.beside.clear();
        self.plain.clear();
        let whole = self.heard.len() / BLOCK_SIZE * BLOCK_SIZE;
        let mut out = Vec::with_capacity(whole);
        for piece in self.heard[..whole].chunks_exact(BLOCK_SIZE) {
            self.block.view_mut(0, 0).fill_with(|| self.played.pop_front().unwrap_or(0.));
            self.beside.extend(self.block.view(0, 0).iter());
            self.aec.buffer_render(&self.block);
            self.block.view_mut(0, 0).copy_from_slice(piece);
            let clipped = piece.iter().any(|s| s.abs() >= 32_700.);
            self.aec.process_capture(false, clipped, Some(&mut self.line), &mut self.block);
            self.plain.extend(self.line.view(0, 0).iter().map(|s| s.round() as i16));
            out.extend(self.block.view(0, 0).iter().map(|s| s.round() as i16));
        }
        self.heard.drain(..whole);
        if self.played.is_empty() {
            (self.late, self.since) = (usize::MAX, 0);
        }
        out
    }

    /// How late the microphone is, in milliseconds, as far as it is known.
    pub fn delay(&self) -> i32 {
        self.aec.get_metrics().delay_ms
    }
}
