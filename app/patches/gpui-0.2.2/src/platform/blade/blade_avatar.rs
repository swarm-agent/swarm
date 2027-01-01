//! Not in GPUI: draws the avatars of src/avatar.rs with avatar.wgsl. Each gets a texture of its own, which is
//! drawn again only when its picture has changed. Whatever else moves in the window costs it nothing.

use super::blade_shift::{self, Shift};
use crate::{AvatarFrom, AvatarLook, AvatarMaker, AvatarPicture, AvatarRefusal, AvatarShape, Look, PaintAvatar};
use blade_graphics as gpu;
use gpu::ShaderData as _;
use std::{
    panic::{AssertUnwindSafe, catch_unwind},
    sync::{Arc, Mutex},
    time::{Duration, Instant},
};

pub(super) const FORMAT: gpu::TextureFormat = gpu::TextureFormat::Rgba8Unorm;
/// Larger ones are drawn like this and pulled up: they cost too much otherwise.
const MOST: f32 = 640.;
/// The picture that is drawn to get ready.
const TRIED: u32 = 112;

// Only numbers of 32 bits, and no room between them.
unsafe impl bytemuck::Zeroable for AvatarPicture {}
unsafe impl bytemuck::Pod for AvatarPicture {}

#[derive(blade_macros::ShaderData)]
struct ShaderAvatarData {
    avatar: AvatarPicture,
}

const ENGINE: &str = include_str!("avatar.wgsl");

/// Makes characters, one after the other. All windows share them.
pub(super) struct BladeAvatarMaker {
    gpu: Arc<gpu::Context>,
    /// The first one that belongs to the program: those of strangers are measured by it, always at the same moment.
    first: Mutex<Option<AvatarShape>>,
}

/// A stranger's one may take so many times as long as the first, or this long for 100 by 100 dots.
const SLOWER: u32 = 8;
const QUICK: Duration = Duration::from_millis(4);
/// To find that out both are drawn in turns, with a pause after each, and for so long before one is refused.
const SPREAD: Duration = Duration::from_secs(1);
const PAUSE: Duration = Duration::from_millis(100);
/// It is tried with so many dots at first. If a small picture takes this long they are compared at once, before a larger one is drawn.
const PATIENCE: Duration = Duration::from_millis(1500);
const TINY: u32 = 12;
/// The graphics get so many ms to end with one. The first can have to be compiled, and a busy computer is no fault of it.
/// What belongs to the program is only slow if the computer is, so it gets all the time that it needs.
const WAITS: u32 = 10_000;
const COMPILES: u32 = 40_000;
const OWN_WAITS: u32 = 300_000;
/// Farther out it would be cut: the rays look no farther.
const FAR: f32 = 2.14;
/// Of 40 by 40 dots.
const LEAST_SEEN: usize = 40;

struct Pipelines {
    draw: gpu::RenderPipeline,
    look: Option<gpu::RenderPipeline>,
}

struct Made {
    gpu: Arc<gpu::Context>,
    pipeline: Option<gpu::RenderPipeline>,
}

/// Pipelines that nobody wears any more. A frame that is being drawn can still use them.
static OLD: Mutex<Vec<gpu::RenderPipeline>> = Mutex::new(Vec::new());

impl Drop for Made {
    fn drop(&mut self) {
        OLD.lock().unwrap_or_else(|e| e.into_inner()).extend(self.pipeline.take());
    }
}

impl BladeAvatarMaker {
    pub fn new(gpu: Arc<gpu::Context>) -> Self {
        Self { gpu, first: Mutex::new(None) }
    }

    /// On a device of its own: what goes wrong there does not reach the window, and nothing in the window waits for it. Mesa's
    /// drivers keep what they compiled, so the same is quick on the device of the window afterwards. Gives how far it
    /// reaches, and these pictures.
    fn try_out(&self, shape: &AvatarShape, from: AvatarFrom, by: Option<&AvatarShape>, pictures: &[AvatarPicture]) -> Result<Tried, AvatarRefusal> {
        let source = source(shape)?;
        let own = own_device().map_err(AvatarRefusal::later)?;
        let run = AssertUnwindSafe(|| {
            let mut pipelines = build(&own, &source, true).ok_or("The graphics cannot compile it.")?;
            let good = if from == AvatarFrom::Stranger { self.try_drawing(&own, &pipelines, shape, by, pictures) } else { draw_own(&own, &pipelines, pictures) };
            if !matches!(good, Err(Stopped::Stuck)) {
                own.destroy_render_pipeline(&mut pipelines.draw);
                pipelines.look.iter_mut().for_each(|p| own.destroy_render_pipeline(p));
            }
            good
        });
        match catch_unwind(run) {
            Ok(Ok(good)) => Ok(good),
            Ok(Err(Stopped::Bad(why))) => Err(why.into()),
            Ok(Err(Stopped::Slow(why))) => Err(AvatarRefusal::later(why)),
            // Its device is still busy, or broken, so it is left alone.
            Ok(Err(Stopped::Stuck)) => {
                std::mem::forget(own);
                Err(AvatarRefusal::later("It is far too slow: the graphics did not end with a small picture of it."))
            }
            Err(_) => {
                std::mem::forget(own);
                Err(AvatarRefusal::later("The graphics cannot draw it."))
            }
        }
    }

    /// Only has the drivers compile it. Nothing is judged: if this goes wrong, the window's own device finds out.
    fn warm(&self, shape: &AvatarShape) {
        let (Ok(source), Ok(own)) = (source(shape), own_device()) else { return };
        let run = AssertUnwindSafe(|| {
            let mut draw = build(&own, &source, false)?.draw;
            draw_alone(&own, &draw, AvatarPicture { size: [TINY as f32; 2], ..Default::default() }, 1, OWN_WAITS)?;
            own.destroy_render_pipeline(&mut draw);
            Some(())
        });
        if !matches!(catch_unwind(run), Ok(Some(()))) {
            std::mem::forget(own); // still busy, or broken
        }
    }

    fn try_drawing(&self, own: &gpu::Context, pipelines: &Pipelines, shape: &AvatarShape, by: Option<&AvatarShape>, pictures: &[AvatarPicture]) -> Result<Tried, Stopped> {
        let look = pipelines.look.as_ref().ok_or("Nothing looks at it.")?;
        for side in [TINY, 40, TRIED] {
            let picture = AvatarPicture { size: [side as f32; 2], hands: 0., ..Default::default() };
            // The first use can compile it, which is not what it takes.
            if side == TINY {
                draw_alone(own, &pipelines.draw, picture, 1, COMPILES).ok_or(Stopped::Stuck)?;
            }
            let (one, dots) = draw_alone(own, &pipelines.draw, picture, 1, WAITS).ok_or(Stopped::Stuck)?;
            let most = if side == TRIED { QUICK.mul_f32((side * side) as f32 / 10_000.) } else { PATIENCE };
            if one > most
                && let Some(by) = by
            {
                let times = compare(own, &pipelines.draw, by, picture)?;
                if times > SLOWER as f32 {
                    return Err(Stopped::Slow(format!("It is too slow: a picture takes {times:.0} times as long as one of Pip, and {SLOWER} times is the most.")));
                }
            }
            if side == 40 && dots.chunks(4).filter(|d| d[3] > 200).count() < LEAST_SEEN {
                let found = survey(own, look, COMPILES)?;
                return Err(Stopped::Bad(if found.solid { "Almost nothing of it can be seen: it is too small, or the distance that it gives is wrong." } else { "It is empty: the distance is below 0 nowhere." }.into()));
            }
            if side == TINY && survey(own, look, COMPILES)?.wrong {
                return Err(Stopped::Bad("In some places its distance or its color is not a number. Look for a division by 0, or a root or a logarithm of what is below 0.".into()));
            }
        }
        let found = survey(own, look, COMPILES)?;
        if shape.body == OWN && found.reach > FAR {
            return Err(Stopped::Bad(format!("It is too large: it reaches {:.1} from its middle, and {FAR} is the most. A body of about 1 is right.", found.reach)));
        }
        Ok((found.reach, draw_all(own, pipelines, pictures, WAITS)?))
    }
}

/// How far it reaches, and for each picture how long it took and its dots.
type Tried = (f32, Vec<(Duration, Vec<u8>)>);

/// Nothing is judged. A small one comes first, because the first use can compile it.
fn draw_own(own: &gpu::Context, pipelines: &Pipelines, pictures: &[AvatarPicture]) -> Result<Tried, Stopped> {
    let look = pipelines.look.as_ref().ok_or("Nothing looks at it.")?;
    draw_alone(own, &pipelines.draw, AvatarPicture { size: [TINY as f32; 2], ..Default::default() }, 1, OWN_WAITS).ok_or(Stopped::Stuck)?;
    Ok((survey(own, look, OWN_WAITS)?.reach, draw_all(own, pipelines, pictures, OWN_WAITS)?))
}

fn draw_all(own: &gpu::Context, pipelines: &Pipelines, pictures: &[AvatarPicture], wait: u32) -> Result<Vec<(Duration, Vec<u8>)>, Stopped> {
    pictures.iter().map(|p| draw_alone(own, &pipelines.draw, *p, 1, wait)).collect::<Option<_>>().ok_or(Stopped::Stuck)
}

/// So many times as long as `by` it takes. Something else can keep the graphics busy, so both are drawn in turns, and the best of each
/// counts. `by` is drawn as often in one go as the other may take times as long: so whatever comes in between meets both alike.
fn compare(own: &gpu::Context, pipeline: &gpu::RenderPipeline, by: &AvatarShape, picture: AvatarPicture) -> Result<f32, Stopped> {
    let source = source(by).map_err(Stopped::Bad)?;
    let mut usual = build(own, &source, false).ok_or("The graphics cannot compile what it is measured by.")?.draw;
    draw_alone(own, &usual, picture, 1, OWN_WAITS).ok_or(Stopped::Stuck)?;
    let (mut most, mut took) = (Duration::MAX, Duration::MAX);
    let began = Instant::now();
    for n in 1.. {
        most = most.min(draw_often(own, &usual, picture, SLOWER, 1, OWN_WAITS).ok_or(Stopped::Stuck)?.0);
        took = took.min(draw_alone(own, pipeline, picture, 1, WAITS).ok_or(Stopped::Stuck)?.0);
        // One that is far too slow is not drawn more often than it must be: the window may have to wait for each.
        if if took > most { n >= 2 && began.elapsed() > SPREAD } else { n >= 3 } {
            break;
        }
        std::thread::sleep(PAUSE);
    }
    own.destroy_render_pipeline(&mut usual);
    Ok(took.as_secs_f32() / most.as_secs_f32() * SLOWER as f32)
}

enum Stopped {
    Bad(String),
    Slow(String),
    Stuck,
}

impl From<&str> for Stopped {
    fn from(why: &str) -> Self {
        Stopped::Bad(why.into())
    }
}

impl AvatarMaker for BladeAvatarMaker {
    fn make(&self, shape: &AvatarShape, from: AvatarFrom) -> Result<AvatarLook, AvatarRefusal> {
        let mut first = self.first.lock().unwrap_or_else(|e| e.into_inner());
        let reach = match from {
            AvatarFrom::First(reach) => {
                // Mesa's software graphics compile it at the first use, in the one queue where the window would wait
                // behind it. After this it is in their cache.
                if self.gpu.device_information().is_software_emulated {
                    self.warm(shape);
                }
                reach
            }
            _ => {
                // Pip alone needs none: whoever turns into another one, one of the two comes by here.
                blade_shift::get_ready(&self.gpu);
                self.try_out(shape, from, first.as_ref(), &[])?.0
            }
        };
        let source = source(shape)?;
        clear(&self.gpu);
        let run = AssertUnwindSafe(|| {
            let pipeline = build(&self.gpu, &source, false)?.draw;
            let (took, _) = draw_alone(&self.gpu, &pipeline, AvatarPicture { size: [TRIED as f32; 2], ..Default::default() }, 4, if from == AvatarFrom::Stranger { COMPILES } else { OWN_WAITS })?;
            Some((pipeline, took.mul_f32(10_000. / (TRIED * TRIED) as f32)))
        });
        let (pipeline, took) = catch_unwind(run).ok().flatten().ok_or_else(|| AvatarRefusal::later("The graphics cannot draw it."))?;
        if matches!(from, AvatarFrom::First(_)) {
            *first = Some(shape.clone());
        }
        let made = Box::new(Made { gpu: self.gpu.clone(), pipeline: Some(pipeline) });
        Ok(AvatarLook(Arc::new(Look { took, reach, made })))
    }

    fn pictures(&self, shape: &AvatarShape, from: AvatarFrom, pictures: &[AvatarPicture]) -> Result<Vec<(Duration, Vec<u8>)>, AvatarRefusal> {
        let first = self.first.lock().unwrap_or_else(|e| e.into_inner()).clone();
        Ok(self.try_out(shape, from, first.as_ref(), pictures)?.1)
    }

    fn shift_took(&self, side: f32) -> Option<Duration> {
        let side = side.min(MOST);
        blade_shift::ready(&self.gpu).map(|s| s.took(side * side))
    }
}

const OWN: u8 = 4;

/// The whole shader. A shape is only in it after it was checked.
fn source(shape: &AvatarShape) -> Result<String, String> {
    let [x, y, size] = shape.face;
    if ![x, y, size, shape.top].iter().all(|n| n.is_finite() && n.abs() < 100.) || size < 0.05 {
        return Err("The numbers of its face are wrong.".into());
    }
    let numbers = format!(
        "const BODY: i32 = {};\nconst FINISH: i32 = {};\nconst EYES: i32 = {};\nconst HEADWEAR: i32 = {};\nconst BLOCKS: bool = {};\nconst TOP: f32 = {:?};\nconst FACE: vec3<f32> = vec3<f32>({x:?}, {y:?}, {size:?});\nconst FACE_KIND: i32 = {};\n",
        shape.body, shape.finish, shape.eyes, shape.headwear, shape.blocks, shape.top, shape.face_kind
    );
    let engine = ENGINE.replace("//NUMBERS", &numbers);
    let code = match shape.body {
        OWN => super::avatar_check::check(&shape.code, &engine, "//SHAPE")?,
        _ => "fn shape(q: vec3<f32>) -> f32 { return length(q); }".into(),
    };
    Ok(engine.replace("//SHAPE", &code))
}

pub(super) fn own_device() -> Result<gpu::Context, String> {
    let desc = gpu::ContextDesc { presentation: false, ..Default::default() };
    unsafe { gpu::Context::init(desc) }.map_err(|e| format!("The graphics cannot try it: {e:?}"))
}

fn build(gpu: &gpu::Context, source: &str, looks: bool) -> Option<Pipelines> {
    let shader = gpu.try_create_shader(gpu::ShaderDesc { source }).ok()?; // the log has why
    shader.check_struct_size::<AvatarPicture>();
    let one = |fragment| {
        gpu.create_render_pipeline(gpu::RenderPipelineDesc {
            name: "avatar",
            data_layouts: &[&ShaderAvatarData::layout()],
            vertex: shader.at("vs_avatar"),
            vertex_fetches: &[],
            primitive: gpu::PrimitiveState::default(),
            depth_stencil: None,
            fragment: Some(shader.at(fragment)),
            color_targets: &[FORMAT.into()],
            multisample_state: gpu::MultisampleState::default(),
        })
    };
    Some(Pipelines { draw: one("fs_avatar"), look: looks.then(|| one("fs_try")) })
}

struct Found {
    wrong: bool,
    solid: bool,
    reach: f32,
}

fn survey(gpu: &gpu::Context, look: &gpu::RenderPipeline, wait: u32) -> Result<Found, Stopped> {
    let plain = AvatarPicture { size: [128., 112.], hands: 0., look: [0.; 4], ..Default::default() };
    let (_, dots) = draw_alone(gpu, look, plain, 1, wait).ok_or(Stopped::Stuck)?;
    let most = |n: usize| dots.chunks(4).map(|d| d[n]).max().unwrap_or(0);
    Ok(Found { wrong: most(0) > 0, solid: most(1) > 0, reach: most(2) as f32 / 255. * 4. })
}

/// The best time of so many, and what it looks like. Nothing if the graphics do not end; then what they use is left to them.
fn draw_alone(gpu: &gpu::Context, pipeline: &gpu::RenderPipeline, avatar: AvatarPicture, times: usize, wait: u32) -> Option<(Duration, Vec<u8>)> {
    draw_often(gpu, pipeline, avatar, 1, times, wait)
}

/// The same, with it drawn so `often` in one go each time.
fn draw_often(gpu: &gpu::Context, pipeline: &gpu::RenderPipeline, avatar: AvatarPicture, often: u32, times: usize, wait: u32) -> Option<(Duration, Vec<u8>)> {
    let size = avatar.size.map(|n| n as u32);
    let mut encoder = gpu.create_command_encoder(gpu::CommandEncoderDesc { name: "avatar", buffer_count: 1 });
    let kept = Kept::new(gpu, size);
    // Some graphics want the lines of a copy to begin at certain places.
    let line = (size[0] * 4).next_multiple_of(256);
    let bytes = (line * size[1]) as usize;
    let buffer = gpu.create_buffer(gpu::BufferDesc { name: "avatar", size: bytes as u64, memory: gpu::Memory::Shared });
    let mut best = Duration::MAX;
    for n in 0..=times {
        encoder.start();
        if n == 0 {
            encoder.init_texture(kept.texture);
        }
        if n < times {
            (0..often).for_each(|_| kept.draw(&mut encoder, pipeline, avatar));
        } else {
            encoder.transfer("avatar").copy_texture_to_buffer(kept.texture.into(), buffer.into(), line, gpu::Extent { width: size[0], height: size[1], depth: 1 });
        }
        let began = Instant::now();
        let done = gpu.submit(&mut encoder);
        if !gpu.wait_for(&done, wait) {
            return None;
        }
        if n < times {
            best = best.min(began.elapsed());
        }
    }
    let all = unsafe { std::slice::from_raw_parts(buffer.data(), bytes) };
    let dots = all.chunks(line as usize).flat_map(|l| &l[..size[0] as usize * 4]).copied().collect();
    gpu.destroy_buffer(buffer);
    kept.destroy(gpu);
    gpu.destroy_command_encoder(&mut encoder);
    Some((best, dots))
}

/// Gives back the old pipelines, once all that was asked of the graphics before is done.
fn clear(gpu: &gpu::Context) {
    let old = std::mem::take(&mut *OLD.lock().unwrap_or_else(|e| e.into_inner()));
    if old.is_empty() {
        return;
    }
    let mut encoder = gpu.create_command_encoder(gpu::CommandEncoderDesc { name: "avatar", buffer_count: 1 });
    encoder.start();
    let done = gpu.submit(&mut encoder);
    if gpu.wait_for(&done, WAITS) {
        for mut pipeline in old {
            gpu.destroy_render_pipeline(&mut pipeline);
        }
        gpu.destroy_command_encoder(&mut encoder);
    }
}

/// A picture that was drawn.
pub(super) struct Kept {
    pub texture: gpu::Texture,
    pub view: gpu::TextureView,
    pub size: [u32; 2],
    pub shows: Option<(AvatarPicture, AvatarLook)>,
    /// Whose place it is, and the last turn into another one that it knows of.
    id: usize,
    turn: u32,
    /// It is on the way from one to another.
    shift: Option<Box<Shift>>,
}

impl Kept {
    fn new(gpu: &gpu::Context, size: [u32; 2]) -> Self {
        Self::with(gpu, size, FORMAT)
    }

    pub fn with(gpu: &gpu::Context, size: [u32; 2], format: gpu::TextureFormat) -> Self {
        let texture = gpu.create_texture(gpu::TextureDesc {
            name: "avatar",
            format,
            size: gpu::Extent { width: size[0], height: size[1], depth: 1 },
            array_layer_count: 1,
            mip_level_count: 1,
            sample_count: 1,
            dimension: gpu::TextureDimension::D2,
            usage: gpu::TextureUsage::COPY | gpu::TextureUsage::RESOURCE | gpu::TextureUsage::TARGET,
            external: None,
        });
        let view = gpu.create_texture_view(texture, gpu::TextureViewDesc { name: "avatar", format, dimension: gpu::ViewDimension::D2, subresources: &Default::default() });
        Self { texture, view, size, shows: None, id: 0, turn: 0, shift: None }
    }

    /// One like it, for this frame on.
    pub fn another(&self, gpu: &gpu::Context, encoder: &mut gpu::CommandEncoder) -> Self {
        let new = Self::new(gpu, self.size);
        encoder.init_texture(new.texture);
        new
    }

    /// Both show what the other one did.
    pub fn swap(&mut self, other: &mut Self) {
        std::mem::swap(&mut self.texture, &mut other.texture);
        std::mem::swap(&mut self.view, &mut other.view);
        std::mem::swap(&mut self.shows, &mut other.shows);
    }

    fn draw(&self, encoder: &mut gpu::CommandEncoder, pipeline: &gpu::RenderPipeline, avatar: AvatarPicture) {
        let target = gpu::RenderTarget { view: self.view, init_op: gpu::InitOp::DontCare, finish_op: gpu::FinishOp::Store };
        let mut pass = encoder.render("avatar", gpu::RenderTargetSet { colors: &[target], depth_stencil: None });
        let mut pass = pass.with(pipeline);
        pass.bind(0, &ShaderAvatarData { avatar });
        pass.draw(0, 3, 0, 1);
    }

    /// Draws it if it does not show that yet. Says whether it did.
    pub fn show(&mut self, encoder: &mut gpu::CommandEncoder, gpu: &Arc<gpu::Context>, picture: AvatarPicture, look: &AvatarLook) -> bool {
        if self.shows.as_ref().is_some_and(|(p, l)| *p == picture && Arc::ptr_eq(&l.0, &look.0)) {
            return false;
        }
        // Only the graphics that made a pipeline can use it.
        let made = look.0.made.downcast_ref::<Made>().filter(|m| Arc::ptr_eq(&m.gpu, gpu));
        let Some(pipeline) = made.and_then(|m| m.pipeline.as_ref()) else { return false };
        self.draw(encoder, pipeline, picture);
        self.shows = Some((picture, look.clone()));
        true
    }

    /// Whether it is on a way that ends now.
    fn arrives(&self, avatar: &PaintAvatar) -> bool {
        self.shift.is_some() && (avatar.handle.way().is_none() || self.id != avatar.handle.id())
    }

    pub fn destroy(self, gpu: &gpu::Context) {
        if let Some(shift) = self.shift {
            shift.destroy(gpu);
        }
        gpu.destroy_texture_view(self.view);
        gpu.destroy_texture(self.texture);
    }
}

/// The avatars of one window.
pub(super) struct BladeAvatars {
    kept: Vec<Kept>, // in the order of the scene
}

impl BladeAvatars {
    pub fn new() -> Self {
        Self { kept: Vec::new() }
    }

    /// Whether `prepare` will give back a texture, which the last frame must not use any more.
    pub fn lets_go(&mut self, avatars: &[PaintAvatar]) -> bool {
        if self.kept.iter().any(|k| k.shift.is_some()) {
            // Another place came or went, and who is on the way goes on.
            for (i, a) in avatars.iter().enumerate().take(self.kept.len()) {
                if let Some(at) = (i..self.kept.len()).find(|n| self.kept[*n].id == a.handle.id()) {
                    self.kept.swap(i, at);
                }
            }
        }
        self.kept.len() > avatars.len() || self.kept.iter().zip(avatars).any(|(k, a)| k.size != dots(a) || k.arrives(a))
    }

    /// Draws those that have changed, before the pass for the window begins.
    pub fn prepare(&mut self, avatars: &[PaintAvatar], gpu: &Arc<gpu::Context>, encoder: &mut gpu::CommandEncoder) {
        for old in self.kept.drain(avatars.len().min(self.kept.len())..) {
            old.destroy(gpu);
        }
        for (i, a) in avatars.iter().enumerate() {
            let size = dots(a);
            if self.kept.get(i).is_none_or(|k| k.size != size) {
                let new = Kept::new(gpu, size);
                encoder.init_texture(new.texture);
                if i < self.kept.len() {
                    std::mem::replace(&mut self.kept[i], new).destroy(gpu);
                } else {
                    self.kept.push(new);
                }
            }
            let kept = &mut self.kept[i];
            let picture = AvatarPicture { size: size.map(|n| n as f32), ..a.handle.get() };
            let Some(look) = a.handle.look() else { continue };
            if kept.arrives(a)
                && let Some(shift) = kept.shift.take()
            {
                shift.end(kept, gpu);
            }
            let begins = kept.id == a.handle.id() && kept.turn != a.handle.turn();
            (kept.id, kept.turn) = (a.handle.id(), a.handle.turn());
            if let Some(way) = a.handle.way()
                && let Some(shifter) = blade_shift::ready(gpu)
            {
                if begins && kept.shows.is_some() {
                    let shift = kept.shift.take();
                    kept.shift = Some(Shift::begin(shift, kept, gpu, encoder));
                }
                if let Some(mut shift) = kept.shift.take() {
                    shift.draw(kept, shifter, gpu, encoder, picture, &look, way);
                    kept.shift = Some(shift);
                    continue;
                }
            }
            kept.show(encoder, gpu, picture, &look);
        }
    }

    /// The picture of this one of the scene, and its size. Nothing before it is somebody.
    pub fn picture(&self, i: usize) -> Option<(gpu::TextureView, [u32; 2])> {
        self.kept.get(i).filter(|k| k.shows.is_some()).map(|k| (k.view, k.size))
    }

    pub fn destroy(&mut self, gpu: &gpu::Context) {
        for old in self.kept.drain(..) {
            old.destroy(gpu);
        }
    }
}

fn dots(avatar: &PaintAvatar) -> [u32; 2] {
    let (w, h) = (avatar.bounds.size.width.0, avatar.bounds.size.height.0);
    let k = (MOST / w.max(h)).min(1.);
    [w, h].map(|n| (n * k).round().max(1.) as u32)
}
