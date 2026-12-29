//! A picture from a file, for the window. The file can be from anybody, so what it may cost is limited, and it reaches nothing else.

use std::io::Cursor;
use std::sync::Arc;

use gpui::RenderImage;
use image::codecs::{gif::GifDecoder, webp::WebPDecoder};
use image::{AnimationDecoder, DynamicImage, Frame, ImageDecoder, ImageFormat, ImageReader, Limits, RgbaImage};

/// It is kept with at most so many dots to each side.
const MOST: u32 = 2400;
/// A drawing is not made larger than this, to each side.
const DRAWN: f32 = 4000.;

pub struct Picture {
    pub image: Arc<RenderImage>,
    /// How large it is, also if fewer dots are kept.
    pub size: (f32, f32),
    /// It moves in other programs. Here is only its first picture.
    pub moves: bool,
}

impl Picture {
    /// The same with at most so many dots to each side.
    pub fn smaller(self, most: u32) -> Picture {
        let size = self.image.size(0);
        let (w, h) = (size.width.0 as u32, size.height.0 as u32);
        if w.max(h) <= most {
            return self;
        }
        let Some(dots) = RgbaImage::from_raw(w, h, self.image.as_bytes(0).unwrap_or_default().to_vec()) else { return self };
        let dots = DynamicImage::from(dots).thumbnail(most, most).into_rgba8();
        Picture { image: Arc::new(RenderImage::new(vec![Frame::new(dots)])), ..self }
    }
}

pub fn read(bytes: &[u8]) -> Result<Picture, String> {
    let wrong = |e: image::ImageError| e.to_string();
    let mut reader = ImageReader::new(Cursor::new(bytes)).with_guessed_format().map_err(|e| e.to_string())?;
    let mut limits = Limits::default();
    limits.max_alloc = Some(400 << 20);
    (limits.max_image_width, limits.max_image_height) = (Some(30_000), Some(30_000));
    reader.limits(limits);
    let moves = match reader.format() {
        Some(ImageFormat::Gif) => GifDecoder::new(Cursor::new(bytes)).is_ok_and(|d| d.into_frames().take(2).filter(Result::is_ok).count() > 1),
        Some(ImageFormat::WebP) => WebPDecoder::new(Cursor::new(bytes)).is_ok_and(|d| d.has_animation()),
        _ => false,
    };
    let mut decoder = reader.into_decoder().map_err(wrong)?;
    let turned = decoder.orientation().map_err(wrong)?;
    let mut picture = DynamicImage::from_decoder(decoder).map_err(wrong)?;
    picture.apply_orientation(turned);
    let size = (picture.width() as f32, picture.height() as f32);
    if picture.width().max(picture.height()) > MOST {
        picture = picture.thumbnail(MOST, MOST);
    }
    let mut dots = picture.into_rgba8();
    dots.pixels_mut().for_each(|p| p.0.swap(0, 2)); // as GPUI has them
    Ok(Picture { image: Arc::new(RenderImage::new(vec![Frame::new(dots)])), size, moves })
}

/// An SVG. `draw` is what GPUI has for them.
pub fn drawn(bytes: Vec<u8>, draw: impl FnOnce(Vec<u8>) -> Result<Arc<RenderImage>, String>) -> Result<Picture, String> {
    let text = std::str::from_utf8(&bytes).map_err(|_| "it is no proper SVG")?;
    check(text)?;
    let moves = text.contains("<animate");
    let made = draw(bytes)?;
    // GPUI 0.2.2 leaves the colors swapped here, and multiplied by how much one sees through them.
    let size = made.size(0);
    let mut dots = RgbaImage::from_raw(size.width.0 as u32, size.height.0 as u32, made.as_bytes(0).unwrap_or_default().to_vec()).ok_or("it is no proper SVG")?;
    for p in dots.pixels_mut() {
        let [r, g, b, a] = p.0;
        let whole = |c: u8| (c as u32 * 255 / a.max(1) as u32).min(255) as u8;
        p.0 = [whole(b), whole(g), whole(r), a];
    }
    Ok(Picture { size: (dots.width() as f32, dots.height() as f32), image: Arc::new(RenderImage::new(vec![Frame::new(dots)])), moves })
}

/// It is drawn only if it says how large it is, and has everything in itself.
fn check(text: &str) -> Result<(), String> {
    let mut from = text;
    let root = loop {
        let at = from.find('<').ok_or("it is no proper SVG")?;
        from = &from[at..];
        if let Some(rest) = from.strip_prefix("<!--") {
            from = rest.split_once("-->").ok_or("it is no proper SVG")?.1;
        } else if from.starts_with("<svg") {
            break &from[..from.find('>').ok_or("it is no proper SVG")?];
        } else {
            from = &from[1..];
        }
    };
    let value = |name: &str| {
        let after = [" ", "\n", "\t"].iter().find_map(|s| root.split_once(&format!("{s}{name}=")))?.1;
        let quote = after.chars().next().filter(|c| "\"'".contains(*c))?;
        after[1..].split(quote).next()
    };
    let length = |name: &str| {
        let v = value(name)?.trim();
        let (n, unit) = v.split_at(v.find(|c: char| c.is_ascii_alphabetic() || c == '%').unwrap_or(v.len()));
        let by = match unit {
            "" | "px" => 1.,
            "pt" => 96. / 72.,
            "pc" | "em" => 16.,
            "mm" => 96. / 25.4,
            "cm" => 96. / 2.54,
            "in" => 96.,
            _ => return None,
        };
        Some(n.parse::<f32>().ok()? * by)
    };
    let seen: Vec<f32> = value("viewBox").unwrap_or_default().split([' ', ',']).filter_map(|n| n.parse().ok()).collect();
    let size = (length("width").or(seen.get(2).copied()), length("height").or(seen.get(3).copied()));
    let (Some(w), Some(h)) = size else { return Err("it does not say how large it is".into()) };
    if !(w <= DRAWN && h <= DRAWN) {
        return Err("it is too large".into());
    }
    let is_own = |after: &str| ["#", "data:"].iter().any(|own| after.trim_start().trim_start_matches(['"', '\'']).starts_with(own));
    if text.contains("<!ENTITY") || ["<image", "<feImage"].iter().any(|tag| text.split(tag).skip(1).any(|x| x.split('>').next().unwrap_or(x).split("href=").skip(1).any(|a| !is_own(a)))) {
        return Err("it needs other files".into());
    }
    Ok(())
}
