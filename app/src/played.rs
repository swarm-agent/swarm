//! A sound from the folder for files that is heard right where it is shown: its card with a button to play and stop it, and how far
//! it is. Only WAV with 16 bits and one channel, which the loudspeaker takes as it is. See voice.rs for how it is played, and
//! mode.rs for how voice mode waits for it.

use gpui::prelude::*;
use gpui::{Context, Div, ElementId, Entity, FontWeight, Global, MouseButton, SharedString, canvas, div, px, relative};

use crate::app::App;
use crate::attached::{Attached, Filed};
use crate::computers::key;
use crate::files::File;
use crate::home::much;
use crate::icons::icon;
use crate::kit::*;
use crate::leads::{self, To, files_of};
use crate::opening::known;
use crate::select::{Words, is_block, leads as leads_to};
use crate::state::Swarm;
use crate::voice::{self, Trouble};
use crate::written::{Block, blocks};

/// More is not read: all of it is in memory while it plays. It is about 15 minutes.
const MOST: u64 = 100_000_000;
const RATES: std::ops::RangeInclusive<u32> = 4_000..=48_000;
/// In voice mode the sounds of an answer are there until the person has said so many other things.
const LATER: usize = 3;
/// A card is not wider than any other.
const WIDE: f32 = 420.;

/// What the cards show of the one that was played last. It is the same wherever that file is shown.
#[derive(Default)]
pub struct Now {
    what: String,
    hash: String,
    how: How,
}

#[derive(Clone, Default)]
pub enum How {
    #[default]
    Silent,
    Reading,
    /// So many seconds of so many were heard.
    Plays(f32, f32),
    /// Why it cannot be heard.
    Not(String),
}

impl Global for Now {}

pub fn is_sound(path: &str) -> bool {
    known(path).contains(&"audio/wav")
}

/// How it is with this file.
pub fn how(on: &Entity<Swarm>, f: &File, cx: &gpui::App) -> How {
    let now = cx.try_global::<Now>().filter(|n| n.what == key(on, &f.id));
    now.filter(|n| n.hash == f.now.hash || !matches!(n.how, How::Not(_))).map_or(How::Silent, |n| n.how.clone())
}

/// The rate and the sound of a WAV.
pub fn wav(all: &[u8]) -> Result<(u32, Vec<i16>), String> {
    const BROKEN: &str = "This is no WAV, or it is broken, so it cannot be played.";
    let two = |b: &[u8], at: usize| b.get(at..at + 2).map(|b| u16::from_le_bytes([b[0], b[1]]));
    let four = |b: &[u8], at: usize| b.get(at..at + 4).map(|b| u32::from_le_bytes([b[0], b[1], b[2], b[3]]));
    if all.get(..4) != Some(b"RIFF") || all.get(8..12) != Some(b"WAVE") {
        return Err(BROKEN.into());
    }
    let (mut rest, mut rate) = (&all[12..], None);
    while let (Some(name), Some(size)) = (rest.get(..4), four(rest, 4)) {
        // Who wrote it while it was made did not know its size, so it can say more than there is.
        let size = size as usize;
        let part = &rest[8..rest.len().min(size.saturating_add(8))];
        match name {
            b"fmt " => {
                let (kind, channels, hertz, bits) = (two(part, 0), two(part, 2), four(part, 4).ok_or(BROKEN)?, two(part, 14));
                // 0xFFFE says the kind further down.
                let kind = if kind == Some(0xFFFE) { two(part, 24) } else { kind };
                if (kind, channels, bits) != (Some(1), Some(1), Some(16)) || !RATES.contains(&hertz) {
                    return Err("This kind of WAV cannot be played here: only one with 16 bits, one channel and at most 48 kHz can.".into());
                }
                rate = Some(hertz);
            }
            b"data" => {
                let sound: Vec<i16> = part.chunks_exact(2).map(|b| i16::from_le_bytes([b[0], b[1]])).collect();
                return if sound.is_empty() { Err("There is no sound in this file.".into()) } else { Ok((rate.ok_or(BROKEN)?, sound)) };
            }
            _ => {}
        }
        // Each part begins at an even place.
        rest = rest.get(size.saturating_add(8).saturating_add(size % 2)..).unwrap_or_default();
    }
    Err(BROKEN.into())
}

fn clock(seconds: f32) -> String {
    format!("{}:{:02}", seconds as u32 / 60, seconds as u32 % 60)
}

/// Its card. Without a file nobody has said yet whether it is there. `id` is one that no other card has, or a click would be for both.
pub fn card(t: &Theme, id: ElementId, on: &Entity<Swarm>, f: Option<&File>, name: Words, to: To, wide: f32, cx: &gpui::App) -> Div {
    let how = f.map_or(How::Silent, |f| how(on, f, cx));
    let plays = matches!(how, How::Reading | How::Plays(..));
    let sign = if plays { div().size(px(11.)).rounded(px(2.)).bg(t.on_accent).into_any_element() } else { icon("play", 18., t.on_accent).into_any_element() };
    let accent = t.accent;
    let button = row().id(id).flex_none().size(px(36.)).justify_center().rounded_full().bg(accent).child(sign).map(|d| match f {
        None => d.opacity(0.4),
        Some(f) => {
            let (on, f) = (on.clone(), std::sync::Arc::new(f.clone()));
            d.cursor_pointer()
                .hover(move |s| s.bg(accent.opacity(0.85)))
                // The conversation would begin to select.
                .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                .on_click(move |_, _, cx| on.update(cx, |_, cx| cx.emit(Filed::Play(f.clone()))))
        }
    });
    let line = |text: String| div().flex_none().child(SharedString::from(text));
    let (below, why) = match how {
        How::Plays(at, all) => {
            let track = div().flex_1().min_w_0().h(px(4.)).rounded_full().bg(t.fill).child(div().h_full().rounded_full().bg(accent).w(relative((at / all.max(0.01)).min(1.))));
            (row().gap(px(10.)).child(track).child(line(format!("{} of {}", clock(at), clock(all.round())))), None)
        }
        How::Reading => (row().child(line("Getting it".into())), None),
        How::Not(why) => (row().child(line("Sound".into())), Some(why)),
        How::Silent => (row().child(line(f.map_or("Sound".into(), |f| format!("Sound · {}", much(f.now.size))))), None),
    };
    let opens = to.opens().then(|| div().relative().flex_none().px(px(6.)).py(px(4.)).text_size(px(12.5)).text_color(t.faint).child("Open").child(leads_to(*t, to)));
    let text = col()
        .flex_1()
        .min_w_0()
        .child(div().text_size(px(15.)).line_height(px(22.)).font_weight(FontWeight::BOLD).text_color(t.text).child(name))
        .child(below.h(px(20.)).text_size(px(13.)).line_height(px(20.)).text_color(t.muted))
        .children(why.map(|w| div().text_size(px(13.)).line_height(px(20.)).text_color(t.err).child(w)));
    let place = canvas(|bounds, _, _| is_block(bounds), |_, _, _, _| {}).absolute().top_0().left_0().size_full();
    div().relative().max_w(px(wide.min(WIDE))).rounded(t.round(8.)).bg(t.card).border_1().border_color(t.frame).child(place).child(row().px(px(12.)).py(px(9.)).gap(px(12.)).child(button).child(text).children(opens))
}

impl App {
    /// Plays a file, or stops if it is the one that plays now. Voice mode waits, and hears nothing of it.
    pub fn play(&mut self, on: &Entity<Swarm>, f: &File, cx: &mut Context<Self>) {
        let what = key(on, &f.id);
        let same = self.talk.speaks(&what);
        self.stop_speaking(cx);
        let Some(api) = on.read(cx).api().filter(|_| !same) else { return };
        self.request_yields(cx);
        self.stop_listening(cx);
        self.wait_for_sound(cx);
        self.talk.trouble_is_known();
        cx.set_global(Now { what: what.clone(), hash: f.now.hash.clone(), how: How::Reading });
        if f.now.size > MOST {
            return self.not_played("It is too large to be played here.".to_string().into(), cx);
        }
        let (id, v) = (f.id.clone(), f.now.clone());
        let read = move || {
            let mut got = vec![];
            api.content(&id, &v, &mut got).map_err(|why| format!("It could not be read: {why}"))?;
            wav(&got)
        };
        self.sounds_now(what, true, |tell| voice::play_all(read, tell), cx);
    }

    /// The card says how far it is.
    pub fn show_played(&mut self, cx: &mut Context<Self>) {
        if let Some((at, all)) = self.talk.played() {
            cx.global_mut::<Now>().how = How::Plays(at, all);
            cx.notify();
        }
    }

    pub fn not_played(&mut self, why: Trouble, cx: &mut Context<Self>) {
        cx.global_mut::<Now>().how = How::Not(crate::talk::told(&why));
        self.played(cx);
    }

    /// Nothing is played any more.
    pub fn played(&mut self, cx: &mut Context<Self>) {
        let now = cx.global_mut::<Now>();
        if !matches!(now.how, How::Not(_)) {
            now.how = How::Silent;
        }
        self.sound_is_over(cx);
        cx.notify();
    }

    /// The names and addresses of the sounds that were shown last in the open conversation, if that was not long ago.
    fn sounds_shown(&self, cx: &gpui::App) -> Vec<(String, String)> {
        let (mut all, mut said) = (vec![], 0);
        for m in self.swarm.read(cx).messages.iter().rev() {
            if m.role == "user" {
                said += 1;
                if said == LATER || !all.is_empty() {
                    break;
                }
            } else if m.role == "assistant" && m.text.contains("![") {
                let these = blocks(m.text.trim(), false).filter_map(|b| if let Block::File(f) = b { Some(f) } else { None });
                let these: Vec<_> = these.filter(|f| is_sound(f.address)).map(|f| (f.name.to_string(), f.address.to_string())).collect();
                all.splice(..0, these);
            }
        }
        all
    }

    pub fn has_sounds(&self, cx: &gpui::App) -> bool {
        !self.sounds_shown(cx).is_empty()
    }

    /// Their cards, for voice mode, where the conversation is not in sight.
    pub fn sounds_above(&self, width: f32, cx: &Context<Self>) -> Div {
        let (t, s) = (self.theme, self.swarm.read(cx));
        let wide = width.min(WIDE);
        let shown = self.sounds_shown(cx);
        leads::begin(s.place.server.is_none(), &self.swarm, &s.files.folder);
        let cards: Vec<_> = leads::naming(&self.others(cx), || {
            shown.iter().enumerate().filter_map(|(i, (name, address))| {
                let (on, address, outside) = files_of(address)?;
                Some(div().w(px(wide)).child(Attached::new(&t, ("sound", i), on, name, &address).outside(outside).within(wide, WIDE)))
            }).collect()
        });
        leads::end();
        col().w_full().items_center().gap(px(8.)).children(cards)
    }
}
