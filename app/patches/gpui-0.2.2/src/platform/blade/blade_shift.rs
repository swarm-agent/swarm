//! Not in GPUI: one avatar turns into another, with shift.wgsl. What was seen last stays as a picture, also if that was
//! on the way already. The new one is drawn as always, on a texture of its own, and both become the picture for the window.

use super::blade_avatar::{FORMAT, Kept, own_device};
use crate::{AvatarLook, AvatarPicture};
use blade_graphics as gpu;
use gpu::ShaderData as _;
use std::{
    panic::{AssertUnwindSafe, catch_unwind},
    sync::{Arc, OnceLock},
    time::{Duration, Instant},
};

/// Of the small fields: they need numbers below 0.
const FIELD: gpu::TextureFormat = gpu::TextureFormat::Rgba16Float;
/// As N in shift.wgsl.
const SIDE: [u32; 2] = [64; 2];
/// The pictures that are drawn to get ready are so wide, and how long the graphics get for one.
const TRIED: [u32; 2] = [32, 256];
const WAITS: u32 = 60_000;

#[derive(Clone, Copy, bytemuck::Zeroable, bytemuck::Pod)]
#[repr(C)]
struct Part {
    aspect: [f32; 2],
    pad: [f32; 2],
}

#[derive(Clone, Copy, bytemuck::Zeroable, bytemuck::Pod)]
#[repr(C)]
struct Way {
    aspect: [f32; 2],
    way: f32,
    glow: f32,
    light: [f32; 4],
}

#[derive(blade_macros::ShaderData)]
struct ShaderPartData {
    part: Part,
    t_first: gpu::TextureView,
    t_second: gpu::TextureView,
    s_smooth: gpu::Sampler,
}

#[derive(blade_macros::ShaderData)]
struct ShaderShiftData {
    shift: Way,
    t_old: gpu::TextureView,
    t_next: gpu::TextureView,
    t_old_field: gpu::TextureView,
    t_next_field: gpu::TextureView,
    s_smooth: gpu::Sampler,
}

pub(super) struct Shifter {
    gpu: Arc<gpu::Context>,
    lines: gpu::RenderPipeline,
    columns: gpu::RenderPipeline,
    field: gpu::RenderPipeline,
    shift: gpu::RenderPipeline,
    smooth: gpu::Sampler,
    /// So long a picture takes, whatever its size, and so much longer for each dot, in seconds.
    took: [f32; 2],
}

static SHIFTER: OnceLock<Option<Shifter>> = OnceLock::new();

/// Makes it once, in the thread that calls. If the graphics cannot do it, there is none.
pub(super) fn get_ready(gpu: &Arc<gpu::Context>) {
    SHIFTER.get_or_init(|| {
        // Mesa's software graphics took 2 seconds for the first picture of each turn, and the window waited for that.
        if gpu.device_information().is_software_emulated {
            return None;
        }
        // First on a device of its own, as a character: what goes wrong there does not reach the window.
        let own = Arc::new(own_device().ok()?);
        let good = catch_unwind(AssertUnwindSafe(|| Shifter::new(&own)?.destroy()));
        if !matches!(good, Ok(Some(()))) {
            std::mem::forget(own); // still busy, or broken
            return None;
        }
        catch_unwind(AssertUnwindSafe(|| Shifter::new(gpu))).ok().flatten()
    });
}

/// The one of these graphics, if it is there by now.
pub(super) fn ready(gpu: &Arc<gpu::Context>) -> Option<&'static Shifter> {
    SHIFTER.get()?.as_ref().filter(|s| Arc::ptr_eq(&s.gpu, gpu))
}

impl Shifter {
    fn new(gpu: &Arc<gpu::Context>) -> Option<Self> {
        let shader = gpu.try_create_shader(gpu::ShaderDesc { source: include_str!("shift.wgsl") }).ok()?; // the log has why
        let one = |fragment, layout: gpu::ShaderDataLayout, targets: &[gpu::ColorTargetState]| {
            gpu.create_render_pipeline(gpu::RenderPipelineDesc {
                name: "shift",
                data_layouts: &[&layout],
                vertex: shader.at("vs_shift"),
                vertex_fetches: &[],
                primitive: gpu::PrimitiveState::default(),
                depth_stencil: None,
                fragment: Some(shader.at(fragment)),
                color_targets: targets,
                multisample_state: gpu::MultisampleState::default(),
            })
        };
        let two = [FIELD.into(), FIELD.into()];
        let mut new = Self {
            gpu: gpu.clone(),
            lines: one("fs_lines", ShaderPartData::layout(), &two),
            columns: one("fs_columns", ShaderPartData::layout(), &two),
            field: one("fs_field", ShaderPartData::layout(), &two[..1]),
            shift: one("fs_shift", ShaderShiftData::layout(), &[FORMAT.into()]),
            smooth: gpu.create_sampler(gpu::SamplerDesc { name: "shift", mag_filter: gpu::FilterMode::Linear, min_filter: gpu::FilterMode::Linear, ..Default::default() }),
            took: [0.; 2],
        };
        let [small, large] = [new.tried(TRIED[0])?, new.tried(TRIED[1])?];
        // Much of it is the same for each size, so a large one is not so many times as slow as it has dots.
        new.took = [small, (large - small).max(0.) / (TRIED[1] * TRIED[1] - TRIED[0] * TRIED[0]) as f32];
        Some(new)
    }

    /// How long a picture takes that has so many dots, with all that is made anew each time.
    pub fn took(&self, dots: f32) -> Duration {
        Duration::from_secs_f32(self.took[0] + self.took[1] * dots)
    }

    /// Draws a picture that nobody sees, and says how many seconds one takes.
    fn tried(&self, side: u32) -> Option<f32> {
        let gpu = &*self.gpu;
        let mut encoder = gpu.create_command_encoder(gpu::CommandEncoderDesc { name: "shift", buffer_count: 1 });
        let made = [Kept::with(gpu, [side; 2], FORMAT), Kept::with(gpu, [side; 2], FORMAT)];
        let fields = Fields::new(gpu);
        let mut best = Duration::MAX;
        for n in 0..5 {
            encoder.start();
            if n == 0 {
                made.iter().chain(fields.all()).for_each(|k| encoder.init_texture(k.texture));
                // Something has to be there. What does not matter.
                let target = gpu::RenderTarget { view: made[0].view, init_op: gpu::InitOp::Clear(gpu::TextureColor::White), finish_op: gpu::FinishOp::Store };
                encoder.render("shift", gpu::RenderTargetSet { colors: &[target], depth_stencil: None });
                self.read(&mut encoder, &made[0], &fields, &fields.old);
            }
            self.read(&mut encoder, &made[0], &fields, &fields.next);
            let way = Way { aspect: [1.; 2], way: 0.5, glow: 0.6, light: [1.; 4] };
            self.draw(&mut encoder, &made[1], [&made[0], &made[0]], &fields, way);
            let began = Instant::now();
            let done = gpu.submit(&mut encoder);
            if !gpu.wait_for(&done, WAITS) {
                return None; // what it uses is left to it
            }
            if n > 0 {
                best = best.min(began.elapsed());
            }
        }
        made.into_iter().for_each(|k| k.destroy(gpu));
        fields.destroy(gpu);
        gpu.destroy_command_encoder(&mut encoder);
        Some(best.as_secs_f32())
    }

    /// Makes the field of a picture.
    fn read(&self, encoder: &mut gpu::CommandEncoder, picture: &Kept, fields: &Fields, to: &Kept) {
        let part = Part { aspect: aspect(picture.size), pad: [0.; 2] };
        let [a, b] = [&fields.lines, &fields.columns];
        let steps: [(&gpu::RenderPipeline, [gpu::TextureView; 2], &[&Kept]); 3] =
            [(&self.lines, [picture.view; 2], &[&a[0], &a[1]]), (&self.columns, [a[0].view, a[1].view], &[&b[0], &b[1]]), (&self.field, [b[0].view, b[1].view], &[to])];
        for (pipeline, [t_first, t_second], to) in steps {
            pass(encoder, pipeline, to, &ShaderPartData { part, t_first, t_second, s_smooth: self.smooth });
        }
    }

    fn draw(&self, encoder: &mut gpu::CommandEncoder, to: &Kept, [old, next]: [&Kept; 2], fields: &Fields, shift: Way) {
        let data = ShaderShiftData { shift, t_old: old.view, t_next: next.view, t_old_field: fields.old.view, t_next_field: fields.next.view, s_smooth: self.smooth };
        pass(encoder, &self.shift, &[to], &data);
    }

    fn destroy(mut self) -> Option<()> {
        for pipeline in [&mut self.lines, &mut self.columns, &mut self.field, &mut self.shift] {
            self.gpu.destroy_render_pipeline(pipeline);
        }
        self.gpu.destroy_sampler(self.smooth);
        Some(())
    }
}

fn pass(encoder: &mut gpu::CommandEncoder, pipeline: &gpu::RenderPipeline, to: &[&Kept], data: &impl gpu::ShaderData) {
    let targets: Vec<_> = to.iter().map(|k| gpu::RenderTarget { view: k.view, init_op: gpu::InitOp::DontCare, finish_op: gpu::FinishOp::Store }).collect();
    let mut pass = encoder.render("shift", gpu::RenderTargetSet { colors: &targets, depth_stencil: None });
    let mut pass = pass.with(pipeline);
    pass.bind(0, data);
    pass.draw(0, 3, 0, 1);
}

/// The shorter side is 1.
fn aspect(size: [u32; 2]) -> [f32; 2] {
    size.map(|n| n as f32 / size[0].min(size[1]) as f32)
}

struct Fields {
    lines: [Kept; 2],
    columns: [Kept; 2],
    old: Kept,
    next: Kept,
}

impl Fields {
    fn new(gpu: &gpu::Context) -> Self {
        let one = || Kept::with(gpu, SIDE, FIELD);
        Self { lines: [one(), one()], columns: [one(), one()], old: one(), next: one() }
    }

    fn all(&self) -> impl Iterator<Item = &Kept> {
        self.lines.iter().chain(&self.columns).chain([&self.old, &self.next])
    }

    fn destroy(self, gpu: &gpu::Context) {
        let ([a, b], [c, d]) = (self.lines, self.columns);
        [a, b, c, d, self.old, self.next].into_iter().for_each(|k| k.destroy(gpu));
    }
}

/// One place on its way.
pub(super) struct Shift {
    /// What was seen when it began, and the new one.
    old: Kept,
    next: Kept,
    fields: Fields,
    /// The old picture has no field yet.
    begins: bool,
    /// Glow and light of the old one, and as they are now.
    gave: [f32; 4],
    gives: [f32; 4],
}

impl Shift {
    /// What `seen` shows becomes the old one, whatever it is.
    pub fn begin(before: Option<Box<Shift>>, seen: &mut Kept, gpu: &gpu::Context, encoder: &mut gpu::CommandEncoder) -> Box<Self> {
        let mut shift = before.unwrap_or_else(|| {
            let gives = seen.shows.as_ref().map_or([0.; 4], |(p, _)| light_of(p));
            let [old, next] = [seen.another(gpu, encoder), seen.another(gpu, encoder)];
            let fields = Fields::new(gpu);
            fields.all().for_each(|k| encoder.init_texture(k.texture));
            Box::new(Self { old, next, fields, begins: true, gave: gives, gives })
        });
        seen.swap(&mut shift.old);
        seen.shows = shift.old.shows.take(); // there is something to see in the window all the time
        shift.next.shows = None;
        (shift.begins, shift.gave) = (true, shift.gives);
        shift
    }

    #[allow(clippy::too_many_arguments)]
    pub fn draw(&mut self, to: &Kept, by: &Shifter, gpu: &Arc<gpu::Context>, encoder: &mut gpu::CommandEncoder, picture: AvatarPicture, look: &AvatarLook, way: f32) {
        if std::mem::take(&mut self.begins) {
            by.read(encoder, &self.old, &self.fields, &self.fields.old);
        }
        if self.next.show(encoder, gpu, picture, look) {
            by.read(encoder, &self.next, &self.fields, &self.fields.next);
        }
        let new = light_of(&picture);
        self.gives = std::array::from_fn(|i| self.gave[i] + (new[i] - self.gave[i]) * way);
        let [glow, r, g, b] = self.gives;
        by.draw(encoder, to, [&self.old, &self.next], &self.fields, Way { aspect: aspect(to.size), way, glow, light: [r, g, b, 1.] });
    }

    /// The new one is there, and nothing is left of the way.
    pub fn end(mut self: Box<Self>, seen: &mut Kept, gpu: &gpu::Context) {
        if self.next.shows.is_some() {
            seen.swap(&mut self.next);
        }
        self.destroy(gpu);
    }

    pub fn destroy(self: Box<Self>, gpu: &gpu::Context) {
        self.old.destroy(gpu);
        self.next.destroy(gpu);
        self.fields.destroy(gpu);
    }
}

/// Its glow, and its light as the screen wants it.
fn light_of(p: &AvatarPicture) -> [f32; 4] {
    let [r, g, b, _] = p.light.map(|x| x.powf(0.4545));
    [p.glow, r, g, b]
}
