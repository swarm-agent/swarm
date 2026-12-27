//! Not in GPUI: draws the avatars of src/avatar.rs with avatar.wgsl. Each gets a texture of its own, which is
//! drawn again only when its picture has changed. Whatever else moves in the window costs it nothing.

use crate::{AvatarPicture, PaintAvatar, set_avatar_state};
use blade_graphics as gpu;
use gpu::ShaderData as _;
use std::{
    sync::{Arc, OnceLock},
    time::{Duration, Instant},
};

const FORMAT: gpu::TextureFormat = gpu::TextureFormat::Rgba8Unorm;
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

/// The pipeline, one for all windows. It takes up to seconds, so a thread of its own makes it.
#[derive(Default)]
pub(super) struct AvatarPipeline {
    begun: OnceLock<()>,
    made: OnceLock<gpu::RenderPipeline>,
}

impl AvatarPipeline {
    fn get(self: &Arc<Self>, gpu: &Arc<gpu::Context>) -> Option<&gpu::RenderPipeline> {
        self.begun.get_or_init(|| {
            let (this, gpu) = (self.clone(), gpu.clone());
            let thread = std::thread::Builder::new().name("avatar".into()).spawn(move || this.make(&gpu));
            if let Err(err) = thread {
                log::error!("no thread for the avatar: {err}");
                set_avatar_state(None);
            }
        });
        self.made.get()
    }

    fn make(&self, gpu: &gpu::Context) {
        if gpu.device_information().is_software_emulated {
            // Mesa compiles it at the first use, in the one queue where the window would wait behind it. So
            // this is done on a device of its own, and then found in Mesa's cache.
            let desc = gpu::ContextDesc { presentation: false, ..Default::default() };
            if let Ok(own) = unsafe { gpu::Context::init(desc) }
                && let Some(mut pipeline) = build(&own)
            {
                try_out(&own, &pipeline);
                own.destroy_render_pipeline(&mut pipeline);
            }
        }
        let took = build(gpu).and_then(|pipeline| {
            let took = try_out(gpu, &pipeline)?;
            let _ = self.made.set(pipeline);
            Some(took)
        });
        if took.is_none() {
            log::error!("the avatar cannot be drawn");
        }
        set_avatar_state(took);
    }
}

fn build(gpu: &gpu::Context) -> Option<gpu::RenderPipeline> {
    let shader = gpu.try_create_shader(gpu::ShaderDesc { source: include_str!("avatar.wgsl") }).ok()?; // it has said why
    shader.check_struct_size::<AvatarPicture>();
    Some(gpu.create_render_pipeline(gpu::RenderPipelineDesc {
        name: "avatar",
        data_layouts: &[&ShaderAvatarData::layout()],
        vertex: shader.at("vs_avatar"),
        vertex_fetches: &[],
        primitive: gpu::PrimitiveState::default(),
        depth_stencil: None,
        fragment: Some(shader.at("fs_avatar")),
        color_targets: &[FORMAT.into()],
        multisample_state: gpu::MultisampleState::default(),
    }))
}

/// Some drivers only finish a pipeline when it is used, so it is used here first. Says how long 100 by 100
/// dots take, or nothing if the graphics did not end.
fn try_out(gpu: &gpu::Context, pipeline: &gpu::RenderPipeline) -> Option<Duration> {
    let mut encoder = gpu.create_command_encoder(gpu::CommandEncoderDesc { name: "avatar", buffer_count: 1 });
    let kept = Kept::new(gpu, [TRIED; 2]);
    let mut best = None;
    for n in 0..4 {
        encoder.start();
        if n == 0 {
            encoder.init_texture(kept.texture);
        }
        kept.draw(&mut encoder, pipeline, AvatarPicture { size: [TRIED as f32; 2], ..Default::default() });
        let began = Instant::now();
        let done = gpu.submit(&mut encoder);
        if !gpu.wait_for(&done, 20_000) {
            return None; // what is still in use cannot be given back
        }
        let took = began.elapsed().mul_f32(10_000. / (TRIED * TRIED) as f32);
        best = Some(best.map_or(took, |b: Duration| b.min(took)));
    }
    kept.destroy(gpu);
    gpu.destroy_command_encoder(&mut encoder);
    best
}

/// A picture that was drawn.
struct Kept {
    texture: gpu::Texture,
    view: gpu::TextureView,
    size: [u32; 2],
    shows: Option<AvatarPicture>,
}

impl Kept {
    fn new(gpu: &gpu::Context, size: [u32; 2]) -> Self {
        let texture = gpu.create_texture(gpu::TextureDesc {
            name: "avatar",
            format: FORMAT,
            size: gpu::Extent { width: size[0], height: size[1], depth: 1 },
            array_layer_count: 1,
            mip_level_count: 1,
            sample_count: 1,
            dimension: gpu::TextureDimension::D2,
            usage: gpu::TextureUsage::RESOURCE | gpu::TextureUsage::TARGET,
            external: None,
        });
        let view = gpu.create_texture_view(
            texture,
            gpu::TextureViewDesc { name: "avatar", format: FORMAT, dimension: gpu::ViewDimension::D2, subresources: &Default::default() },
        );
        Self { texture, view, size, shows: None }
    }

    fn draw(&self, encoder: &mut gpu::CommandEncoder, pipeline: &gpu::RenderPipeline, avatar: AvatarPicture) {
        let target = gpu::RenderTarget { view: self.view, init_op: gpu::InitOp::DontCare, finish_op: gpu::FinishOp::Store };
        let mut pass = encoder.render("avatar", gpu::RenderTargetSet { colors: &[target], depth_stencil: None });
        let mut pass = pass.with(pipeline);
        pass.bind(0, &ShaderAvatarData { avatar });
        pass.draw(0, 3, 0, 1);
    }

    fn destroy(self, gpu: &gpu::Context) {
        gpu.destroy_texture_view(self.view);
        gpu.destroy_texture(self.texture);
    }
}

/// The avatars of one window.
pub(super) struct BladeAvatars {
    pipeline: Arc<AvatarPipeline>,
    kept: Vec<Kept>, // in the order of the scene
}

impl BladeAvatars {
    pub fn new(pipeline: Arc<AvatarPipeline>) -> Self {
        Self { pipeline, kept: Vec::new() }
    }

    /// Whether `prepare` will give back a texture, which the last frame must not use any more.
    pub fn lets_go(&self, avatars: &[PaintAvatar]) -> bool {
        self.kept.len() > avatars.len() || self.kept.iter().zip(avatars).any(|(k, a)| k.size != dots(a))
    }

    /// Draws those that have changed, before the pass for the window begins.
    pub fn prepare(&mut self, avatars: &[PaintAvatar], gpu: &Arc<gpu::Context>, encoder: &mut gpu::CommandEncoder) {
        for old in self.kept.drain(avatars.len().min(self.kept.len())..) {
            old.destroy(gpu);
        }
        if avatars.is_empty() {
            return;
        }
        let Some(pipeline) = self.pipeline.get(gpu) else { return };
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
            if kept.shows != Some(picture) {
                kept.draw(encoder, pipeline, picture);
                kept.shows = Some(picture);
            }
        }
    }

    /// The picture of this one of the scene, and its size. Nothing until the pipeline is ready.
    pub fn picture(&self, i: usize) -> Option<(gpu::TextureView, [u32; 2])> {
        self.kept.get(i).map(|k| (k.view, k.size))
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
