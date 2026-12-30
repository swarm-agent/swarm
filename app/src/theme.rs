//! How the app looks. A theme is colors, corners, lines and a font. All of them are flat:
//! no shadows, and either lines or different areas, never both.

use std::borrow::Cow;

use gpui::{Hsla, Pixels, Rgba, SharedString, px, rgb};

#[derive(Clone, Copy)]
pub struct Theme {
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

/// On the dark themes.
const VOICES: [[u32; 3]; 2] = [[0x7eb6f0, 0x56d6de, 0xa9cdec], [0xfab47a, 0xf26e76, 0xf7cdb2]];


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
        make("paper", "Paper", SANS, 0.5, true, Inks { areas: [0xffffff, 0xffffff, 0xffffff], texts: [0x141414, 0x505050, 0x707070], accent: [0x141414, 0xffffff], ok: 0x1c7d49, err: 0xb8321f, voices: [[0x2a74c4, 0x0b8a96, 0x1c5a96], [0xd0641a, 0xc93a4a, 0x9a4413]] }),
        make("sand", "Sand", SANS, 1.25, false, Inks { areas: [0xfbf8f2, 0xf3ede2, 0xf5f0e6], texts: [0x2a251f, 0x61574b, 0x74695c], accent: [0xa8481f, 0xffffff], ok: 0x3f7a45, err: 0xb23a2a, voices: [[0x2a70b8, 0x0c838d, 0x1c568c], [0xc65f1a, 0xc03a45, 0x94400f]] }),
    ]
}

impl Theme {
    pub fn is_dark(&self) -> bool {
        self.bg.l < 0.5
    }

    /// The one with this name, or the usual one.
    pub fn of(id: &str) -> Theme {
        let all = themes();
        *all.iter().find(|t| t.id == id).unwrap_or(&all[0])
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
