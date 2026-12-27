//! Not in GPUI: Swarm's avatar of a companion, as one thing to paint. This file is what the app sees of
//! it, and knows no way to draw. platform/blade/blade_avatar.rs is one; the others leave the place empty.

use crate::{Bounds, ContentMask, Corners, DrawOrder, Pixels, Primitive, ScaledPixels, Window};
use std::{
    cell::Cell,
    rc::Rc,
    sync::atomic::{AtomicU32, Ordering},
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
    /// 1: it has no edge, but goes over into what is around it.
    pub fade: f32,
    pub pad: [f32; 2],
    pub color: [f32; 4],
    pub light: [f32; 4],
    /// What is behind it.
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
            fade: 0.,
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

/// The picture that is on the screen. Who holds it can change it and then ask only for
/// [`Window::present_again`]: no view is built for that.
#[derive(Clone, Default)]
pub struct AvatarHandle(Rc<Cell<AvatarPicture>>);

impl AvatarHandle {
    /// From the next picture of the window on.
    pub fn set(&self, picture: AvatarPicture) {
        self.0.set(picture);
    }

    /// As it was set last.
    pub fn get(&self) -> AvatarPicture {
        self.0.get()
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

const MAKING: u32 = 0;
const FAILED: u32 = u32::MAX;
/// Or how many nanoseconds 100 dots of a picture take.
static STATE: AtomicU32 = AtomicU32::new(MAKING);

/// Whether the graphics can draw it. The first place for it lets them get ready, beside the thread that
/// draws; until then the place stays empty.
#[derive(Clone, Copy, Debug, PartialEq)]
pub enum AvatarState {
    /// Not yet.
    Making,
    /// Yes, and a picture of 100 by 100 dots takes the graphics so long.
    Ready(Duration),
    /// They cannot. The log says why.
    Failed,
}

/// See [`AvatarState`].
pub fn avatar_state() -> AvatarState {
    match STATE.load(Ordering::Acquire) {
        MAKING => AvatarState::Making,
        FAILED => AvatarState::Failed,
        n => AvatarState::Ready(Duration::from_nanos(n as u64 * 100)),
    }
}

/// With how long 100 by 100 dots took, or nothing if it cannot be drawn.
#[allow(dead_code)] // not every platform draws it
pub(crate) fn set_avatar_state(took: Option<Duration>) {
    let n = took.map_or(FAILED, |t| (t.as_nanos() / 100).clamp(1, FAILED as u128 - 1) as u32);
    STATE.store(n, Ordering::Release);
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
