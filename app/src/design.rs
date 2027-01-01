//! A character of the companion is one text: some numbers, and if it has a shape of its own a function for that.
//! docs/avatar.md says how to write one. This reads it, lets the graphics make it, and draws pictures of it.
//! It can come from anybody: what is wrong with it comes back in plain words, and nothing of it is drawn.

use std::collections::HashMap;
use std::sync::{Arc, LazyLock, Mutex, OnceLock, Weak};
use std::time::Duration;

use futures::channel::oneshot;
use gpui::{AVATAR_STACK, AvatarFrom, AvatarLook, AvatarPicture, AvatarRefusal, AvatarShape, RenderImage, Rgba, avatar_pictures, make_avatar, rgb};

use crate::avatar::{Life, State};

/// Those that belong to Swarm. The first is there until another one is chosen. Each has two small pictures, on a dark and on a light
/// ground, made by `cargo run --release --example designs -- stills src/looks`.
macro_rules! looks {
    ($($name:literal)*) => {
        const ALL: usize = [$($name),*].len();
        pub const READY: [&str; ALL] = [$(include_str!(concat!("looks/", $name, ".txt")).trim_ascii_end()),*];
        const SMALL: [[&[u8]; 2]; ALL] = [$([include_bytes!(concat!("looks/", $name, "-dark.png")), include_bytes!(concat!("looks/", $name, "-light.png"))]),*];
    };
}
looks!("pip" "ember" "bolt" "momo" "prism" "onyx" "octo" "shroom" "drako" "null" "orbi" "apollo" "zuzu" "oona" "nimbo" "chime" "thorn" "rune");
/// So many dots wide is a small picture, and what is behind it.
pub const STILL: u32 = 96;
pub const GROUNDS: [u32; 2] = [0x1c1d20, 0xfbf8f2];
/// Whether there is something here that draws them, see `patches/gpui-0.2.2/src/avatar.rs`.
pub const DRAWS: bool = cfg!(target_os = "linux");
/// How far Pip goes from his middle.
const REACH: f32 = 1.1;
/// So many letters may a text have.
const LONG: usize = 16_000;

/// The states, in the order of their pictures.
pub const STATES: [State; 9] = [State::Idle, State::Listening, State::Thinking, State::Speaking, State::Working, State::Needs, State::Done, State::Trouble, State::Asleep];

pub const BODIES: [&str; 5] = ["drop", "bot", "flame", "swarm", "shape"];
/// Where headwear sits on each.
const TOPS: [f32; 5] = [0.86, 0.78, 0.98, 0.95, 0.95];
pub const FINISHES: [&str; 5] = ["glossy", "metal", "jelly", "clay", "hologram"];
pub const EYES: [&str; 5] = ["tall", "big", "pixel", "visor", "one eye"];
pub const HEADWEAR: [&str; 7] = ["nothing", "cat ears", "horns", "antenna", "halo", "headphones", "crown"];
pub const HANDS: [&str; 3] = ["none", "round", "blocks"];
const FACES: [&str; 3] = ["painted", "glowing", "visor"];

#[derive(Clone, Debug)]
pub struct Design {
    pub name: String,
    pub color: u32,
    pub light: u32,
    pub energy: f32,
    pub glow: f32,
    pub hands: bool,
    pub shape: AvatarShape,
}

impl Design {
    /// Only what it says. Whether its shape can be drawn, [`make`] finds out.
    pub fn read(text: &str) -> Result<Design, String> {
        if text.trim().is_empty() {
            return Err("There is nothing in it.".into());
        }
        if text.len() > LONG {
            return Err(format!("It is too long: {} letters, and {LONG} is the most.", text.len()));
        }
        let mut d = Design {
            name: String::new(),
            color: 0x2f7bff,
            light: 0xa8f0ff,
            energy: 1.,
            glow: 0.6,
            hands: true,
            shape: AvatarShape { body: 4, code: String::new(), finish: 0, eyes: 0, headwear: 0, blocks: false, top: f32::NAN, face: [0., 0., 1.], face_kind: 0 },
        };
        let mut lines = text.lines();
        let mut has_body = false;
        while let Some(line) = lines.next() {
            let line = line.trim();
            if line.is_empty() {
                continue;
            }
            let (key, value) = line.split_once(':').ok_or_else(|| format!("I cannot read the line \"{}\". It has to be like \"eyes: big\".", short(line)))?;
            let (key, value) = (key.trim(), value.trim());
            match key {
                "name" if value.is_empty() || value.chars().count() > 24 || value.chars().any(char::is_control) => return Err("Its name has to have 1 to 24 letters.".into()),
                "name" => d.name = value.into(),
                "about" => {}
                "color" => d.color = color(key, value)?,
                "light" => d.light = color(key, value)?,
                "body" => (d.shape.body, has_body) = (one_of(key, value, &BODIES)?, true),
                "finish" => d.shape.finish = one_of(key, value, &FINISHES)?,
                "eyes" => d.shape.eyes = one_of(key, value, &EYES)?,
                "headwear" => d.shape.headwear = one_of(key, value, &HEADWEAR)?,
                "hands" => {
                    let kind = one_of(key, value, &HANDS)?;
                    (d.hands, d.shape.blocks) = (kind > 0, kind == 2);
                }
                "top" => d.shape.top = number(key, value, 0., 1.4)?,
                "energy" => d.energy = number(key, value, 0.3, 1.8)?,
                "glow" => d.glow = number(key, value, 0., 1.5)?,
                "face" => {
                    let all: Vec<_> = value.split_whitespace().collect();
                    let [x, y, size, kind] = all[..] else { return Err("The face has to be like \"face: 0 0.1 1 painted\": where it is, how large, and its kind.".into()) };
                    d.shape.face = [number(key, x, -1., 1.)?, number(key, y, -1., 1.)?, number(key, size, 0.2, 1.6)?];
                    d.shape.face_kind = one_of(key, kind, &FACES)?;
                }
                "shape" => {
                    // Its lines are counted from the one after this.
                    if !value.is_empty() {
                        return Err("The shape begins in the line after \"shape:\".".into());
                    }
                    d.shape.code = lines.by_ref().collect::<Vec<_>>().join("\n");
                }
                _ => return Err(format!("There is no \"{}\" in a design.", short(key))),
            }
        }
        if d.name.is_empty() {
            return Err("It has no name.".into());
        }
        if !has_body && d.shape.code.trim().is_empty() {
            return Err("It has no body and no shape.".into());
        }
        if d.shape.body != 4 && !d.shape.code.trim().is_empty() {
            return Err("It has a shape of its own and another body too. For the shape it has to say \"body: shape\".".into());
        }
        if d.shape.top.is_nan() {
            d.shape.top = TOPS[d.shape.body as usize];
        }
        if d.shape.body == 1 {
            (d.shape.face, d.shape.face_kind) = ([0., 0., 1.], 2); // it is behind the visor that this body has
        } else if d.shape.body < 4 {
            (d.shape.face, d.shape.face_kind) = ([0., 0., 1.], 0);
        }
        Ok(d)
    }

    /// Whether this is somebody else, and not only one with other colors, eyes or numbers, or with another name.
    pub fn is_another(&self, d: &Design) -> bool {
        let body = self.shape.body != d.shape.body || self.shape.code != d.shape.code;
        body || self.name != d.name && (self.shape != d.shape || (self.color, self.light) != (d.color, d.light))
    }

    /// Where its hands are farther from it.
    pub fn is_wide(&self) -> bool {
        matches!(self.shape.body, 1 | 4)
    }

    /// It is made of many small cubes, as Pip is.
    pub fn is_swarm(&self) -> bool {
        self.shape.body == 3
    }
}

fn short(text: &str) -> String {
    text.chars().filter(|c| !c.is_control()).take(40).collect()
}

fn one_of(key: &str, value: &str, list: &[&str]) -> Result<u8, String> {
    let at = list.iter().position(|x| *x == value).ok_or_else(|| format!("\"{}\" is no {key}. There is: {}.", short(value), list.join(", ")))?;
    Ok(at as u8)
}

fn number(key: &str, value: &str, least: f32, most: f32) -> Result<f32, String> {
    value.parse().ok().filter(|n| (least..=most).contains(n)).ok_or_else(|| format!("\"{}\" does not fit for {key}: it has to be a number from {least} to {most}.", short(value)))
}

fn color(key: &str, value: &str) -> Result<u32, String> {
    let digits = value.strip_prefix('#').filter(|d| d.len() == 6 && d.bytes().all(|b| b.is_ascii_hexdigit()));
    digits.and_then(|d| u32::from_str_radix(d, 16).ok()).ok_or_else(|| format!("\"{}\" does not fit for {key}: a color is like #2f7bff.", short(value)))
}

/// A design that the graphics can draw.
pub struct Worn {
    pub text: String,
    pub design: Design,
    pub look: AvatarLook,
}

/// The same with other numbers, if the graphics need nothing new for this text: a color, or how it moves.
pub fn like(worn: &Worn, text: &str) -> Option<Arc<Worn>> {
    let design = Design::read(text).ok().filter(|d| d.shape == worn.design.shape)?;
    Some(Arc::new(Worn { text: text.into(), design, look: worn.look.clone() }))
}

/// This text with another value for one of its lines. All else stays as it was written.
pub fn with(text: &str, key: &str, value: &str) -> String {
    let (mut head, code) = parts(text);
    let line = format!("{key}: {value}");
    match head.iter_mut().find(|l| key_of(l) == key) {
        Some(l) => *l = &line,
        None => head.push(&line),
    }
    tidy(&(head.join("\n") + "\n" + code))
}

/// As Swarm keeps it, so that the same one has the same text.
pub fn tidy(text: &str) -> String {
    text.replace("\r\n", "\n").trim().to_string()
}

/// This text with one of the bodies that Swarm has. A shape of its own goes, with what belongs to it alone.
pub fn with_body(text: &str, body: &str) -> String {
    let (mut head, code) = parts(text);
    head.retain(|l| !["top", "face"].contains(&key_of(l)) && (code.is_empty() || key_of(l) != "about"));
    with(&(head.join("\n") + "\n"), "body", body)
}

/// The lines with its numbers, and the rest from `shape:` on.
fn parts(text: &str) -> (Vec<&str>, &str) {
    let mut head = vec![];
    for l in text.split_inclusive('\n') {
        if key_of(l) == "shape" {
            // A slice of the same text.
            return (head, &text[l.as_ptr() as usize - text.as_ptr() as usize..]);
        }
        head.push(l.trim_end());
    }
    (head, "")
}

fn key_of(line: &str) -> &str {
    line.split_once(':').map_or("", |(k, _)| k.trim())
}

/// Does this beside the thread that draws. It takes up to some seconds.
fn beside<T: Send + 'static>(work: impl FnOnce() -> Result<T, AvatarRefusal> + Send + 'static) -> impl Future<Output = Result<T, AvatarRefusal>> + 'static {
    let (done, answer) = oneshot::channel();
    let begun = std::thread::Builder::new().name("avatar".into()).stack_size(AVATAR_STACK).spawn(move || {
        let _ = done.send(work());
    });
    async move {
        begun.map_err(|e| format!("There is no thread for it: {e}"))?;
        answer.await.unwrap_or_else(|_| Err("Making it went wrong.".into()))
    }
}

/// Checks this text and lets the graphics get ready for it. All places that show the same one share it.
pub fn make(text: &str) -> impl Future<Output = Result<Arc<Worn>, AvatarRefusal>> + 'static {
    let text = text.to_string();
    beside(move || made(&text))
}

/// Whether the program has exactly this shape itself. Its name says nothing, anybody can write one.
fn from(shape: &AvatarShape) -> AvatarFrom {
    static OURS: LazyLock<Vec<AvatarShape>> = LazyLock::new(|| READY.iter().filter_map(|t| Some(Design::read(t).ok()?.shape)).collect());
    if OURS.contains(shape) { AvatarFrom::Program } else { AvatarFrom::Stranger }
}

fn made(text: &str) -> Result<Arc<Worn>, AvatarRefusal> {
    static PIP: Mutex<Option<Arc<Worn>>> = Mutex::new(None);
    static MADE: Mutex<Option<HashMap<String, Weak<Worn>>>> = Mutex::new(None);
    let design = Design::read(text)?;
    // Pip comes before all others: they are measured by him. He stays, so he is there at once if they are not.
    let mut pip = PIP.lock().unwrap_or_else(|e| e.into_inner());
    if pip.is_none() {
        let first = Design::read(READY[0])?;
        let look = make_avatar(&first.shape, AvatarFrom::First(REACH))?;
        *pip = Some(Arc::new(Worn { text: READY[0].into(), design: first, look }));
    }
    if let Some(pip) = pip.as_ref().filter(|_| text == READY[0]) {
        return Ok(pip.clone());
    }
    drop(pip);
    // One after the other, so that the second place finds what the first one made.
    let mut made = MADE.lock().unwrap_or_else(|e| e.into_inner());
    let made = made.get_or_insert_default();
    made.retain(|_, w| w.strong_count() > 0);
    if let Some(worn) = made.get(text).and_then(Weak::upgrade) {
        return Ok(worn);
    }
    let look = make_avatar(&design.shape, from(&design.shape))?;
    let worn = Arc::new(Worn { text: text.into(), design, look });
    made.insert(text.to_string(), Arc::downgrade(&worn));
    Ok(worn)
}

/// Draws some pictures of this text on no screen, and says how long each took. It is checked first, as with [`make`], and
/// nobody wears it afterwards. An app with a window has to run, because its graphics are asked.
pub fn draw(text: &str, pictures: impl FnOnce(&Worn) -> Vec<AvatarPicture> + Send + 'static) -> impl Future<Output = Result<Vec<(Duration, Vec<u8>)>, AvatarRefusal>> + 'static {
    let text = text.to_string();
    beside(move || {
        let worn = made(&text)?;
        avatar_pictures(&worn.design.shape, from(&worn.design.shape), &pictures(&worn))
    })
}

/// One small picture of this text that does not move, for a dark or a light ground.
pub fn still(text: &str, light: bool) -> impl Future<Output = Result<Vec<u8>, String>> + 'static {
    let all = draw(text, move |w| vec![Life::shows(&w.design, w.look.reach(), State::Idle, STILL, rgb(GROUNDS[light as usize]))]);
    async { all.await?.pop().map(|p| p.1).ok_or("There is no picture of it.".into()) }
}

/// Dots, from red to alpha, for the window.
pub fn image_of(dots: Vec<u8>) -> Option<Arc<RenderImage>> {
    let mut picture = image::RgbaImage::from_raw(STILL, STILL, dots)?;
    picture.pixels_mut().for_each(|p| p.0.swap(0, 2)); // as GPUI has them
    Some(Arc::new(RenderImage::new(vec![image::Frame::new(picture)])))
}

/// The small picture of one of [`READY`].
pub fn small(ready: usize, light: bool) -> Option<Arc<RenderImage>> {
    static READ: [[OnceLock<Option<Arc<RenderImage>>>; 2]; ALL] = [const { [const { OnceLock::new() }; 2] }; ALL];
    let read = || image_of(image::load_from_memory(SMALL[ready][light as usize]).ok()?.into_rgba8().into_raw());
    READ[ready][light as usize].get_or_init(read).clone()
}

/// The nine states of this text on this ground, three in a row in the order of [`STATES`], each so many dots wide, as a PNG.
pub async fn pictures(text: &str, side: u32, ground: Rgba) -> Result<Vec<u8>, String> {
    let side = side.clamp(40, 400);
    let all = draw(text, move |w| STATES.map(|s| Life::shows(&w.design, w.look.reach(), s, side, ground)).to_vec()).await?;
    let sheet = image::RgbaImage::from_fn(side * 3, side * 3, |x, y| {
        let dots = &all[(y / side * 3 + x / side) as usize].1;
        let at = ((y % side * side + x % side) * 4) as usize;
        let a = f32::from(dots[at + 3]) / 255.;
        let over = |i: usize, g: f32| (f32::from(dots[at + i]) * a + g * 255. * (1. - a)).round() as u8;
        image::Rgba([over(0, ground.r), over(1, ground.g), over(2, ground.b), 255])
    });
    let mut file = std::io::Cursor::new(Vec::new());
    sheet.write_to(&mut file, image::ImageFormat::Png).map_err(|e| e.to_string())?;
    Ok(file.into_inner())
}
