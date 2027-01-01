//! Swarm's logo, a ball of dots, in the colors of a theme. The pictures in src/logo say where its dots are, which of them are at the
//! back, and how the light falls on them. What color that is follows from the areas and the accent of the theme, whatever they are.

use std::sync::{Arc, Mutex};

use gpui::prelude::*;
use gpui::{App, Corners, Hsla, RenderImage, Rgba, Window, canvas, px};
use image::{Frame, RgbaImage};

use crate::theme::Theme;

macro_rules! logo {
    ($($size:literal)*) => {
        const LOGO: [(f32, [&[u8]; 2]); [$($size),*].len()] = [$(($size as f32, [
            include_bytes!(concat!("logo/mark-", $size, ".png")), include_bytes!(concat!("logo/mark-", $size, "-2x.png")),
        ])),*];
    };
}
logo!(20 38 42);

/// So many are kept in their colors. A theme that is changed by hand goes through many.
const KEPT: usize = 12;

/// What a picture of it depends on: the window, the sides and the accent.
type Colors = [Hsla; 3];

struct Made {
    n: usize,
    dense: bool,
    colors: Colors,
    picture: Arc<RenderImage>,
}

/// The logo in one of the sizes of `LOGO`. It is a picture, because of a drawing GPUI takes only the shape, and this has many colors.
pub fn mark(t: &Theme, size: f32) -> impl IntoElement + use<> {
    let colors = [t.bg, t.panel, t.accent];
    let paint = move |place, _: (), window: &mut Window, cx: &mut App| {
        if let Some(picture) = logo(size, colors, window, cx) {
            window.paint_image(place, Corners::default(), picture, 0, false).ok();
        }
    };
    canvas(|_, _, _| (), paint).flex_none().size(px(size))
}

fn logo(size: f32, colors: Colors, window: &mut Window, cx: &mut App) -> Option<Arc<RenderImage>> {
    static MADE: Mutex<Vec<Made>> = Mutex::new(Vec::new());
    let (n, dense) = (LOGO.iter().position(|(s, _)| *s == size)?, window.scale_factor() > 1.);
    let mut made = MADE.lock().ok()?;
    // The one used last is at the end.
    let one = match made.iter().position(|m| m.n == n && m.dense == dense && m.colors == colors) {
        Some(at) => made.remove(at),
        None => Made { n, dense, colors, picture: colored(LOGO[n].1[dense as usize], colors)? },
    };
    let picture = one.picture.clone();
    made.push(one);
    if made.len() > KEPT {
        cx.drop_image(made.remove(0).picture, Some(window));
    }
    Some(picture)
}

fn colored(bytes: &[u8], colors: Colors) -> Option<Arc<RenderImage>> {
    let read = crate::picture::read(bytes).ok()?.image;
    let size = read.size(0);
    let mut dots = RgbaImage::from_raw(size.width.0 as u32, size.height.0 as u32, read.as_bytes(0)?.to_vec())?;
    let inks = Inks::of(colors);
    for p in dots.pixels_mut() {
        let [_, g, r, a] = p.0; // as GPUI has them
        // The dots in front have no red, and the more green the more light. Those at the back are pale.
        let back = ((r as f32 - 13.) / 152.).clamp(0., 1.);
        let light = ((g as f32 - 24. - 143. * back) / (168. - 128. * back)).clamp(0., 1.);
        let c = inks.at(light, back);
        p.0 = [byte(c.b), byte(c.g), byte(c.r), a];
    }
    Some(Arc::new(RenderImage::new(vec![Frame::new(dots)])))
}

fn byte(c: f32) -> u8 {
    (c * 255.).round() as u8
}

/// From the shade to the light, and what is at the back.
struct Inks {
    front: [Rgba; 3],
    back: Rgba,
}

impl Inks {
    fn of([bg, panel, accent]: Colors) -> Inks {
        let areas = [bg, panel].map(|c| luminance(c.into()));
        let (low, high) = (areas[0].min(areas[1]), areas[0].max(areas[1]));
        // On a dark ground all dots are lighter than it, on a light one darker: whichever leaves more room. It has to stand
        // out from the window and from the sides, so the one that is nearer to the dots counts.
        let (up, down) = (1.05 / (high + 0.05), (low + 0.05) / 0.05);
        let (chroma, hue) = color(accent.into());
        // How far a dot stands out: 0 is as little as may be, a contrast of 3 to 1, and 1 is white or black.
        let ink = |far: f32, least: f32, chroma: f32| {
            let most = up.max(down);
            let contrast = least * (most / least).max(1.).powf(far);
            let y = if up > down { (high + 0.05) * contrast - 0.05 } else { (low + 0.05) / contrast - 0.05 };
            shade(y.clamp(0., 1.), chroma, hue)
        };
        // Light on a dark ground is almost white, and on a light one it is the color itself.
        let front = if up > down { [(0.35, 1.), (0.68, 0.75), (0.93, 0.4)] } else { [(0.66, 0.8), (0.4, 0.95), (0.1, 1.)] };
        Inks { front: front.map(|(far, much)| ink(far, 3., chroma * much)), back: ink(0., if up > down { 2.4 } else { 1.8 }, chroma * 0.6) }
    }

    fn at(&self, light: f32, back: f32) -> Rgba {
        let front = if light < 0.5 { mix(self.front[0], self.front[1], light * 2.) } else { mix(self.front[1], self.front[2], light * 2. - 1.) };
        mix(front, self.back, back)
    }
}

fn mix(a: Rgba, b: Rgba, by: f32) -> Rgba {
    let one = |a: f32, b: f32| a + (b - a) * by;
    Rgba { r: one(a.r, b.r), g: one(a.g, b.g), b: one(a.b, b.b), a: 1. }
}

/// As bright as `y`, and as colorful as that can be. Light turns a color a little to yellow and shade to blue, as it does outside:
/// so the ball stays as lively as its first one, which went from cyan to violet.
fn shade(y: f32, chroma: f32, hue: f32) -> Rgba {
    let turned = hue - (y.cbrt() - 0.65) * 0.4 * (hue - 105f32.to_radians()).sin();
    let made = |chroma: f32| {
        // The lightness that has this brightness with that color.
        let (mut low, mut high) = (0., 1.);
        for _ in 0..16 {
            let half = (low + high) / 2.;
            let [r, g, b] = linear(half, chroma, turned);
            if 0.2126 * r + 0.7152 * g + 0.0722 * b < y { low = half } else { high = half }
        }
        linear(high, chroma, turned)
    };
    let (mut low, mut high) = (0., chroma);
    if !fits(made(high)) {
        for _ in 0..12 {
            let half = (low + high) / 2.;
            if fits(made(half)) { low = half } else { high = half }
        }
        high = low;
    }
    let [r, g, b] = made(high).map(|c| {
        let c = c.clamp(0., 1.);
        if c <= 0.0031308 { c * 12.92 } else { 1.055 * c.powf(1. / 2.4) - 0.055 }
    });
    Rgba { r, g, b, a: 1. }
}

fn fits(c: [f32; 3]) -> bool {
    c.iter().all(|c| (-0.001..=1.001).contains(c))
}

fn straight(c: Rgba) -> [f32; 3] {
    [c.r, c.g, c.b].map(|c| if c <= 0.04045 { c / 12.92 } else { ((c + 0.055) / 1.055).powf(2.4) })
}

fn luminance(c: Rgba) -> f32 {
    let [r, g, b] = straight(c);
    0.2126 * r + 0.7152 * g + 0.0722 * b
}

/// How colorful it is, and its hue, both in OKLCH, which goes by the eye.
fn color(c: Rgba) -> (f32, f32) {
    let [r, g, b] = straight(c);
    let l = (0.412_221_46 * r + 0.536_332_55 * g + 0.051_445_995 * b).cbrt();
    let m = (0.211_903_5 * r + 0.680_699_5 * g + 0.107_396_96 * b).cbrt();
    let s = (0.088_302_46 * r + 0.281_718_85 * g + 0.629_978_7 * b).cbrt();
    let x = 1.977_998_5 * l - 2.428_592_2 * m + 0.450_593_7 * s;
    let y = 0.025_904_037 * l + 0.782_771_77 * m - 0.808_675_77 * s;
    (x.hypot(y), y.atan2(x))
}

/// And back, as light that adds up.
fn linear(l: f32, chroma: f32, hue: f32) -> [f32; 3] {
    let (x, y) = (chroma * hue.cos(), chroma * hue.sin());
    let a = (l + 0.396_337_78 * x + 0.215_803_76 * y).powi(3);
    let b = (l - 0.105_561_346 * x - 0.063_854_17 * y).powi(3);
    let c = (l - 0.089_484_18 * x - 1.291_485_5 * y).powi(3);
    [4.076_741_7 * a - 3.307_711_6 * b + 0.230_969_94 * c, -1.268_438 * a + 2.609_757_4 * b - 0.341_319_4 * c, -0.004_196_086_3 * a - 0.703_418_6 * b + 1.707_614_7 * c]
}
