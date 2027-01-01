//! How the app looks. A theme is colors, corners, lines and a font. All of them are flat:
//! no shadows, and either lines or different areas, never both.

use std::borrow::Cow;

use gpui::{Hsla, Pixels, Rgba, SharedString, px, rgb};

use crate::state::{Look, Own};

#[derive(Clone, Copy, PartialEq)]
pub struct Theme {
    /// Empty for one that the person made.
    pub id: &'static str,
    pub name: &'static str,
    pub font: &'static str,
    /// 1 is a corner as it is written, 0 is none.
    corner: f32,
    pub bg: Hsla,
    /// The sides.
    pub panel: Hsla,
    pub card: Hsla,
    /// Between the areas of the window. Not to be seen where their colors differ.
    pub edge: Hsla,
    /// Around a card or a button.
    pub frame: Hsla,
    /// Between the lines of a list.
    pub line: Hsla,
    pub strong: Hsla,
    /// Behind what the mouse is on, what can be clicked, and what is open.
    pub hover: Hsla,
    pub fill: Hsla,
    pub pick: Hsla,
    pub text: Hsla,
    pub muted: Hsla,
    pub faint: Hsla,
    pub accent: Hsla,
    pub on_accent: Hsla,
    pub ok: Hsla,
    pub err: Hsla,
    /// Who speaks in voice mode, see spoken.rs.
    pub person: Voice,
    pub swarm: Voice,
}

/// The sound of a voice goes from one color to the other, and its words have one of their own.
#[derive(Clone, Copy, PartialEq)]
pub struct Voice {
    pub top: Rgba,
    pub low: Rgba,
    pub words: Rgba,
}
pub const SANS: &str = "Lato";
pub const MONO: &str = "JetBrains Mono";

/// Both are in the app, in the only two weights that it uses. Letters that they lack come from the fonts of the computer.
pub fn fonts() -> Vec<Cow<'static, [u8]>> {
    let all: [&[u8]; 4] = [
        include_bytes!("fonts/Lato-Regular.ttf"),
        include_bytes!("fonts/Lato-Bold.ttf"),
        include_bytes!("fonts/JetBrainsMono-Regular.ttf"),
        include_bytes!("fonts/JetBrainsMono-Bold.ttf"),
    ];
    all.map(Cow::Borrowed).into()
}

/// The areas from back to front, the text from strong to weak, and the colors that mean
/// something. Everything else follows from the text.
struct Inks {
    areas: [u32; 3],
    texts: [u32; 3],
    accent: [u32; 2],
    ok: u32,
    err: u32,
    /// The person and Swarm.
    voices: [[u32; 3]; 2],
}

/// On the dark themes, and on white.
const VOICES: [[u32; 3]; 2] = [[0x7eb6f0, 0x56d6de, 0xa9cdec], [0xfab47a, 0xf26e76, 0xf7cdb2]];
const ON_WHITE: [[u32; 3]; 2] = [[0x2a74c4, 0x0b8a96, 0x1c5a96], [0xd0641a, 0xc93a4a, 0x9a4413]];

fn make(id: &'static str, name: &'static str, font: &'static str, corner: f32, lines: bool, i: Inks) -> Theme {
    let c = |hex: u32| -> Hsla { rgb(hex).into() };
    let text = c(i.texts[0]);
    let none = text.opacity(0.);
    let voice = |[top, low, words]: [u32; 3]| Voice { top: rgb(top), low: rgb(low), words: rgb(words) };
    let line = text.opacity(if lines { 0.16 } else { 0.08 });
    Theme {
        id,
        name,
        font,
        corner,
        bg: c(i.areas[0]),
        panel: c(i.areas[1]),
        card: c(i.areas[2]),
        edge: if lines { line } else { none },
        frame: if lines { line } else { none },
        line,
        strong: text.opacity(0.3),
        hover: text.opacity(0.06),
        fill: if lines { none } else { text.opacity(0.08) },
        pick: text.opacity(0.1),
        text,
        muted: c(i.texts[1]),
        faint: c(i.texts[2]),
        accent: c(i.accent[0]),
        on_accent: c(i.accent[1]),
        ok: c(i.ok),
        err: c(i.err),
        person: voice(i.voices[0]),
        swarm: voice(i.voices[1]),
    }
}

/// All there are, the usual one first.
pub fn themes() -> [Theme; 5] {
    [
        make("graphite", "Graphite", SANS, 1., false, Inks { areas: [0x18191b, 0x1f2023, 0x232427], texts: [0xececee, 0xabadb2, 0x8b8d94], accent: [0x8fbbe0, 0x10202c], ok: 0x7fc8a0, err: 0xec9184, voices: VOICES }),
        make("ink", "Ink", MONO, 0., true, Inks { areas: [0x000000, 0x000000, 0x000000], texts: [0xe8e8e8, 0xa6a6a6, 0x858585], accent: [0xffffff, 0x000000], ok: 0x86d38c, err: 0xff8a7a, voices: VOICES }),
        make("dusk", "Dusk", SANS, 1.25, false, Inks { areas: [0x171927, 0x1d2030, 0x232639], texts: [0xe7e9f3, 0xaab0c8, 0x8a90ac], accent: [0xb9a7f7, 0x1a1430], ok: 0x84cfae, err: 0xf0939b, voices: VOICES }),
        make("paper", "Paper", SANS, 0.5, true, Inks { areas: [0xffffff, 0xffffff, 0xffffff], texts: [0x141414, 0x505050, 0x707070], accent: [0x141414, 0xffffff], ok: 0x1c7d49, err: 0xb8321f, voices: ON_WHITE }),
        make("sand", "Sand", SANS, 1.25, false, Inks { areas: [0xfbf8f2, 0xf3ede2, 0xf5f0e6], texts: [0x2a251f, 0x61574b, 0x74695c], accent: [0xa8481f, 0xffffff], ok: 0x3f7a45, err: 0xb23a2a, voices: [[0x2a70b8, 0x0c838d, 0x1c568c], [0xc65f1a, 0xc03a45, 0x94400f]] }),
    ]
}

/// Between two colors: 0 is the first.
pub fn mix(a: Rgba, b: Rgba, k: f32) -> Rgba {
    let m = |a: f32, b: f32| a + (b - a) * k;
    Rgba { r: m(a.r, b.r), g: m(a.g, b.g), b: m(a.b, b.b), a: 1. }
}

/// How bright a color is for the eye, from 0 to 1.
fn bright(c: Rgba) -> f32 {
    let one = |v: f32| if v <= 0.04045 { v / 12.92 } else { ((v + 0.055) / 1.055).powf(2.4) };
    0.2126 * one(c.r) + 0.7152 * one(c.g) + 0.0722 * one(c.b)
}

/// How well one can be read on the other, from 1 to 21, as WCAG counts it: 4.5 is enough for small text.
fn apart(a: Rgba, b: Rgba) -> f32 {
    let (a, b) = (bright(a) + 0.05, bright(b) + 0.05);
    a.max(b) / a.min(b)
}

/// The color, moved to another one only as far as it has to.
fn moved(c: Rgba, to: Rgba, good: impl Fn(Rgba) -> bool) -> Rgba {
    (0..50).map(|k| mix(c, to, k as f32 / 50.)).find(|c| good(*c)).unwrap_or(to)
}

/// A theme from three colors. Those that could not be read are moved to white or to black, and a background
/// on which neither is clear goes the other way.
pub fn own(o: &Own) -> Theme {
    let [bg, text, accent] = [&o.bg, &o.text, &o.accent].map(|c| rgb(hex(c).unwrap_or(0)));
    let (white, black) = (rgb(0xffffff), rgb(0x000000));
    let dark = if apart(bg, text) >= 3. { bright(text) > bright(bg) } else { apart(bg, white) > apart(bg, black) };
    let (ink, ground) = if dark { (white, black) } else { (black, white) };
    // The area that is hardest to read on: a card with the mouse on it.
    let worst = |bg| mix(mix(bg, ink, 0.055), ink, 0.1);
    let bg = moved(bg, ground, |c| apart(ink, worst(c)) >= 7.5);
    let on = worst(bg);
    let clear = |c: Rgba, least: f32| moved(c, ink, |c| apart(c, on) >= least);
    let text = clear(text, 7.);
    let accent = clear(accent, 4.8);
    let u = |c: Rgba| u32::from(c) >> 8;
    let voices = if dark { VOICES } else { ON_WHITE };
    let [ok, err] = if dark { [0x7fc8a0, 0xec9184] } else { [0x1c7d49, 0xb8321f] };
    let inks = Inks {
        areas: [bg, mix(bg, text, 0.033), mix(bg, text, 0.052)].map(u),
        texts: [text, clear(mix(text, bg, 0.3), 5.5), clear(mix(text, bg, 0.45), 4.5)].map(u),
        accent: [accent, if apart(accent, white) > apart(accent, black) { white } else { black }].map(u),
        ok: u(clear(rgb(ok), 4.5)),
        err: u(clear(rgb(err), 4.5)),
        voices: voices.map(|[top, low, words]| [(top, 3.), (low, 3.), (words, 7.)].map(|(c, least)| u(clear(rgb(c), least)))),
    };
    make("", "", SANS, 1., false, inks)
}

/// "#rrggbb" as a number.
pub fn hex(text: &str) -> Option<u32> {
    let digits = text.strip_prefix('#').filter(|d| d.len() == 6 && d.bytes().all(|b| b.is_ascii_hexdigit()))?;
    u32::from_str_radix(digits, 16).ok()
}

pub fn to_hex(c: Hsla) -> String {
    format!("#{:06x}", u32::from(Rgba::from(c)) >> 8)
}

impl Theme {
    pub fn is_dark(&self) -> bool {
        bright(self.bg.into()) < bright(self.text.into())
    }

    /// The one that was chosen, or the usual one, with the font that was chosen.
    pub fn of(look: &Look) -> Theme {
        let all = themes();
        let theme = all.iter().find(|t| t.id == look.theme).copied();
        let theme = theme.or_else(|| look.own.iter().find(|o| o.id == look.theme).map(own)).unwrap_or(all[0]);
        let font = match look.font.as_str() {
            "lato" => SANS,
            "jetbrains" => MONO,
            _ => theme.font,
        };
        Theme { font, ..theme }
    }

    /// A round corner, as round as this theme likes it.
    pub fn round(&self, size: f32) -> Pixels {
        px(size * self.corner)
    }

    pub fn font(&self) -> SharedString {
        self.font.into()
    }

    pub fn input(&self) -> crate::text_input::InputColors {
        crate::text_input::InputColors { placeholder: self.faint, cursor: self.accent, selection: self.accent.opacity(0.3) }
    }
}
