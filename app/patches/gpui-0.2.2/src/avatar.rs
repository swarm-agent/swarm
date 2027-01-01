//! Not in GPUI: Swarm's avatar of a companion, as one thing to paint. This file is what the app sees of
//! it, and knows no way to draw. platform/blade/blade_avatar.rs is one; the others leave the place empty.

use crate::{Bounds, ContentMask, Corners, DrawOrder, Pixels, Primitive, ScaledPixels, Window};
use std::{
    any::Any,
    cell::{Cell, RefCell},
    rc::Rc,
    sync::{Arc, OnceLock},
    time::Duration,
};

/// How the avatar stands at one moment: all that its picture depends on. The colors are linear.
/// avatar.wgsl has the same fields in the same order.
#[derive(Clone, Copy, Debug, PartialEq)]
#[repr(C)]
#[allow(missing_docs)]
pub struct AvatarPicture {
    /// In dots. Whoever draws sets it.
    pub size: [f32; 2],
    pub time: f32,
    pub zoom: f32,
    pub glow: f32,
    /// So many small cubes are around it, as large as `cubes`, from 0 to 1.
    pub agents: f32,
    pub hands: f32,
    /// How much of `tint` there is.
    pub tinted: f32,
    pub squash: f32,
    pub ring: f32,
    pub spin: f32,
    pub turn: f32,
    pub cubes: f32,
    /// Each dot is made of so many times so many, so that in a small one nothing jumps from dot to dot.
    pub rays: f32,
    pub pad: [f32; 2],
    pub color: [f32; 4],
    pub light: [f32; 4],
    /// What is behind it. Its light falls on that, and ends before the edge of the place.
    pub ground: [f32; 4],
    pub tint: [f32; 4],
    pub left: [f32; 4],
    pub right: [f32; 4],
    /// Open, happy, mouth, frown.
    pub face: [f32; 4],
    /// Voice, think, work, scatter.
    pub mood: [f32; 4],
    /// Bob, roll, yaw, pitch.
    pub pose: [f32; 4],
    pub look: [f32; 4],
}

impl Default for AvatarPicture {
    /// It stands there and looks at you.
    fn default() -> Self {
        Self {
            size: [0.; 2],
            time: 0.,
            zoom: 1.2,
            glow: 0.6,
            agents: 0.,
            hands: 1.,
            tinted: 0.,
            squash: 1.,
            ring: 0.,
            spin: 0.,
            turn: 0.,
            cubes: 0.,
            rays: 1.,
            pad: [0.; 2],
            color: [0.024, 0.212, 1., 1.],
            light: [0.398, 0.871, 1., 1.],
            ground: [0.02, 0.02, 0.02, 1.],
            tint: [1., 0.4, 0.1, 1.],
            left: [-1.22, -0.55, 0.35, 0.],
            right: [1.22, -0.55, 0.35, 0.],
            face: [1., 0., 0., 0.],
            mood: [0.; 4],
            pose: [0.; 4],
            look: [0.; 4],
        }
    }
}

/// What makes one character different from another, beside the numbers of its picture.
#[derive(Clone, Debug, PartialEq)]
pub struct AvatarShape {
    /// One of those that avatar.wgsl has: drop, bot, flame, swarm. 4 is `code`.
    pub body: u8,
    /// WGSL, with `fn shape(q: vec3<f32>) -> f32`. Whatever stands here is checked before it is drawn.
    pub code: String,
    /// Glossy, metal, jelly, clay, hologram.
    pub finish: u8,
    /// Tall, big, pixel, visor, one eye.
    pub eyes: u8,
    /// Nothing, ears of a cat, horns, antenna, halo, headphones, crown.
    pub headwear: u8,
    /// Its hands are blocks, not balls.
    pub blocks: bool,
    /// Where the headwear sits.
    pub top: f32,
    /// Where the face is, x and y, and how large.
    pub face: [f32; 3],
    /// Painted, glowing, behind a visor.
    pub face_kind: u8,
}

/// A character that the graphics can draw. A copy is the same one.
#[derive(Clone)]
pub struct AvatarLook(pub(crate) Arc<Look>);

pub(crate) struct Look {
    pub took: Duration,
    pub reach: f32,
    /// Only who made it knows what this is.
    #[allow(dead_code)] // not every platform draws it
    pub made: Box<dyn Any + Send + Sync>,
}

impl AvatarLook {
    /// So long the graphics take for 100 by 100 dots.
    pub fn took(&self) -> Duration {
        self.0.took
    }

    /// How far from its middle it goes, without hands. The body of Pip is 1.
    pub fn reach(&self) -> f32 {
        self.0.reach
    }
}

/// Whose a shape is. Whoever calls has to know that from the shape itself, not from what somebody says of it.
#[derive(Clone, Copy, Debug, PartialEq)]
pub enum AvatarFrom {
    /// The program, and it reaches so far. The first one is what the others are measured by.
    First(f32),
    /// The program. If it is slow the computer is, so it gets all the time that it needs.
    Program,
    /// Anybody.
    Stranger,
}

/// Why there is no such character.
#[derive(Clone, Debug)]
pub struct AvatarRefusal {
    /// In plain words, for whoever made it.
    pub why: String,
    /// The graphics were too slow for it or broke off, so another time it can be right.
    pub later: bool,
}

impl AvatarRefusal {
    #[allow(dead_code)] // not every platform draws it
    pub(crate) fn later(why: impl Into<String>) -> Self {
        Self { why: why.into(), later: true }
    }
}

impl From<String> for AvatarRefusal {
    fn from(why: String) -> Self {
        Self { why, later: false }
    }
}

impl From<&str> for AvatarRefusal {
    fn from(why: &str) -> Self {
        why.to_string().into()
    }
}

impl From<AvatarRefusal> for String {
    fn from(refusal: AvatarRefusal) -> Self {
        refusal.why
    }
}

/// Whoever can draw avatars here.
pub(crate) trait AvatarMaker: Send + Sync {
    fn make(&self, shape: &AvatarShape, from: AvatarFrom) -> Result<AvatarLook, AvatarRefusal>;
    fn pictures(&self, shape: &AvatarShape, from: AvatarFrom, pictures: &[AvatarPicture]) -> Result<Vec<(Duration, Vec<u8>)>, AvatarRefusal>;
    fn shift_took(&self, side: f32) -> Option<Duration>;
}

static MAKER: OnceLock<Box<dyn AvatarMaker>> = OnceLock::new();

#[allow(dead_code)] // not every platform draws it
pub(crate) fn set_avatar_maker(maker: impl AvatarMaker + 'static) {
    let _ = MAKER.set(Box::new(maker));
}

/// So much room on the stack a thread needs that calls one of the two below: a shape can be long.
pub const AVATAR_STACK: usize = 64 << 20;

/// Lets the graphics get ready for this one. That can take seconds, so call it from a thread of its own. First the
/// shape is checked, and tried on a device of its own, where it can do no harm; if anything is wrong with it, the error
/// says what, for whoever made it. One that belongs to the program is not judged.
pub fn make_avatar(shape: &AvatarShape, from: AvatarFrom) -> Result<AvatarLook, AvatarRefusal> {
    MAKER.get().ok_or(NOBODY)?.make(shape, from)
}

/// Draws these on no screen: for each how long it took and the dots, 4 bytes from red to alpha, line by line. It checks and tries the shape
/// first, as [`make_avatar`] does, and takes as long.
pub fn avatar_pictures(shape: &AvatarShape, from: AvatarFrom, pictures: &[AvatarPicture]) -> Result<Vec<(Duration, Vec<u8>)>, AvatarRefusal> {
    MAKER.get().ok_or(NOBODY)?.pictures(shape, from, pictures)
}

/// So long one picture on the way from one character to another takes if it is so many dots wide, beside that of the new one.
/// Nothing if they cannot turn into each other here: then [`AvatarHandle::shift_to`] is the same as [`AvatarHandle::wear`].
pub fn avatar_shift_took(side: f32) -> Option<Duration> {
    MAKER.get()?.shift_took(side)
}

const NOBODY: &str = "Nothing here can draw it.";

#[derive(Default)]
struct Shown {
    picture: Cell<AvatarPicture>,
    look: RefCell<Option<AvatarLook>>,
    /// So often it began to turn into another one, and how far it is, from 0 to 1. Nothing if it is not on the way.
    turn: Cell<u32>,
    way: Cell<Option<f32>>,
}

/// The picture that is on the screen. Who holds it can change it and then ask only for
/// [`Window::present_again`]: no view is built for that.
#[derive(Clone, Default)]
pub struct AvatarHandle(Rc<Shown>);

impl AvatarHandle {
    /// From the next picture of the window on.
    pub fn set(&self, picture: AvatarPicture) {
        self.0.picture.set(picture);
    }

    /// As it was set last.
    pub fn get(&self) -> AvatarPicture {
        self.0.picture.get()
    }

    /// From the next picture on it is this character. Before the first one its place is empty.
    pub fn wear(&self, look: AvatarLook) {
        self.0.look.replace(Some(look));
        self.0.way.set(None);
    }

    /// From the next picture on what is seen now turns into this character, as far as `shifts` says.
    pub fn shift_to(&self, look: AvatarLook) {
        self.0.look.replace(Some(look));
        self.0.turn.set(self.0.turn.get().wrapping_add(1));
        self.0.way.set(Some(0.));
    }

    /// How far it is on that way, from 0 to 1. With nothing it has arrived.
    pub fn shifts(&self, way: Option<f32>) {
        self.0.way.set(way);
    }

    #[allow(dead_code)] // not every platform draws it
    pub(crate) fn turn(&self) -> u32 {
        self.0.turn.get()
    }

    #[allow(dead_code)]
    pub(crate) fn way(&self) -> Option<f32> {
        self.0.way.get()
    }

    /// Tells it from the others.
    #[allow(dead_code)]
    pub(crate) fn id(&self) -> usize {
        Rc::as_ptr(&self.0) as usize
    }

    #[allow(dead_code)] // not every platform draws it
    pub(crate) fn look(&self) -> Option<AvatarLook> {
        self.0.look.borrow().clone()
    }

    /// Whether the window has a place for it now.
    pub fn is_painted(&self) -> bool {
        Rc::strong_count(&self.0) > 1
    }
}

#[derive(Clone)]
pub(crate) struct PaintAvatar {
    pub order: DrawOrder,
    pub bounds: Bounds<ScaledPixels>,
    pub content_mask: ContentMask<ScaledPixels>,
    pub corner_radii: Corners<ScaledPixels>,
    pub opacity: f32,
    pub handle: AvatarHandle,
}

impl std::fmt::Debug for PaintAvatar {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("PaintAvatar").field("bounds", &self.bounds).finish()
    }
}

impl From<PaintAvatar> for Primitive {
    fn from(avatar: PaintAvatar) -> Self {
        Primitive::Avatar(avatar)
    }
}

impl Window {
    /// Paint an avatar into the scene for the next frame at the current z-index.
    ///
    /// This method should only be called as part of the paint phase of element drawing.
    pub fn paint_avatar(&mut self, bounds: Bounds<Pixels>, corner_radii: Corners<Pixels>, handle: &AvatarHandle) {
        self.invalidator.debug_assert_paint();

        let scale_factor = self.scale_factor();
        let avatar = PaintAvatar {
            order: 0,
            bounds: bounds.scale(scale_factor),
            content_mask: self.content_mask().scale(scale_factor),
            corner_radii: corner_radii.scale(scale_factor),
            opacity: self.element_opacity(),
            handle: handle.clone(),
        };
        self.next_frame.scene.insert_primitive(avatar);
    }

    /// Show the last frame once more, for what changes without its views. In a hidden window that
    /// waits until it can be seen.
    pub fn present_again(&self) {
        self.needs_present.set(true);
    }
}
