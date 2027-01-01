// One avatar turns into another. It knows only the pictures of both, so it works between any two and is compiled once.
// First each picture becomes a small field: how far each place is from the edge of the figure, and its colors without
// any detail. Then the edge goes from one to the other: every dot of a picture moves along with it, so there is one figure
// all the time and never two. In the middle it is a smooth, shining mass, and the face comes out of that again.

struct Part {
    aspect: vec2<f32>, // of the picture, the shorter side being 1
    pad: vec2<f32>,
}
struct Shift {
    aspect: vec2<f32>,
    way: f32, // from 0 to 1
    glow: f32,
    light: vec4<f32>, // as the screen wants it
}
var<uniform> part: Part;
var<uniform> shift: Shift;
var t_first: texture_2d<f32>;
var t_second: texture_2d<f32>;
var t_old: texture_2d<f32>;
var t_next: texture_2d<f32>;
var t_old_field: texture_2d<f32>;
var t_next_field: texture_2d<f32>;
var s_smooth: sampler;

const N: f32 = 64.0; // a field is so many dots wide
const FAR: f32 = 4.0;
const BLUR: i32 = 9;

fn ss(a: f32, b: f32, x: f32) -> f32 {
    let t = clamp((x - a) / (b - a), 0.0, 1.0);
    return t * t * (3.0 - 2.0 * t);
}

@vertex
fn vs_shift(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
    return vec4<f32>(f32(i & 1u) * 4.0 - 1.0, f32(i >> 1u) * 4.0 - 1.0, 0.0, 1.0);
}

struct Two {
    @location(0) far: vec4<f32>,
    @location(1) color: vec4<f32>,
}

// Its light is thinner than the figure itself.
fn is_figure(alpha: f32) -> f32 {
    return ss(0.92, 0.97, alpha);
}
fn weight(i: i32) -> f32 {
    let x = f32(i) / f32(BLUR) * 2.2;
    return exp(-x * x);
}

// Along each line: how far the nearest dot of the figure is, and the nearest one beside it.
@fragment
fn fs_lines(@builtin(position) position: vec4<f32>) -> Two {
    let at = position.xy / N;
    var near = vec2<f32>(FAR);
    for (var i = 0; i < i32(N); i++) {
        let x = (f32(i) + 0.5) / N;
        let far = abs(x - at.x) * part.aspect.x;
        if (is_figure(textureSampleLevel(t_first, s_smooth, vec2<f32>(x, at.y), 0.0).a) > 0.5) {
            near.x = min(near.x, far);
        } else {
            near.y = min(near.y, far);
        }
    }
    var color = vec4<f32>(0.0);
    for (var i = -BLUR; i <= BLUR; i++) {
        let c = textureSampleLevel(t_first, s_smooth, at + vec2<f32>(f32(i) / N, 0.0), 0.0);
        color += vec4<f32>(c.rgb, 1.0) * is_figure(c.a) * weight(i);
    }
    return Two(vec4<f32>(near, 0.0, 0.0), color);
}

// The same down each column, from the lines.
@fragment
fn fs_columns(@builtin(position) position: vec4<f32>) -> Two {
    let at = vec2<i32>(position.xy);
    var near = vec2<f32>(FAR * FAR);
    for (var i = 0; i < i32(N); i++) {
        let far = f32(i - at.y) / N * part.aspect.y;
        let line = textureLoad(t_first, vec2<i32>(at.x, i), 0).xy;
        near = min(near, line * line + far * far);
    }
    var color = vec4<f32>(0.0);
    for (var i = -BLUR; i <= BLUR; i++) {
        color += textureLoad(t_second, vec2<i32>(at.x, clamp(at.y + i, 0, i32(N) - 1)), 0) * weight(i);
    }
    let far = clamp(sqrt(near.x) - sqrt(near.y), -0.6, 0.6);
    return Two(vec4<f32>(far, 0.0, 0.0, 0.0), color);
}

// Both in one: the color, and how far it is. A soft field has no creases along which a picture would tear.
@fragment
fn fs_field(@builtin(position) position: vec4<f32>) -> @location(0) vec4<f32> {
    let at = vec2<i32>(position.xy);
    var far = vec2<f32>(0.0);
    for (var y = -3; y <= 3; y++) {
        for (var x = -3; x <= 3; x++) {
            let w = exp(-0.22 * f32(x * x + y * y));
            far += vec2<f32>(textureLoad(t_first, clamp(at + vec2<i32>(x, y), vec2<i32>(0), vec2<i32>(i32(N) - 1)), 0).x, 1.0) * w;
        }
    }
    let color = textureLoad(t_second, at, 0);
    return vec4<f32>(color.rgb / max(color.a, 0.0001), far.x / far.y);
}

struct Side {
    far: f32,
    slope: vec2<f32>,
}
fn old_at(at: vec2<f32>) -> vec4<f32> {
    return textureSampleLevel(t_old_field, s_smooth, at, 0.0);
}
fn next_at(at: vec2<f32>) -> vec4<f32> {
    return textureSampleLevel(t_next_field, s_smooth, at, 0.0);
}
// How far it is, and where that grows, from what is there and one dot of the field away.
fn side(far: f32, right: f32, left: f32, below: f32, above: f32) -> Side {
    return Side(far, vec2<f32>(right - left, below - above) * N * 0.5 / shift.aspect);
}
fn thick(c: vec4<f32>) -> vec4<f32> {
    return vec4<f32>(c.rgb * c.a, c.a);
}

@fragment
fn fs_shift(@builtin(position) position: vec4<f32>) -> @location(0) vec4<f32> {
    let size = vec2<f32>(textureDimensions(t_old));
    let at = position.xy / size;
    let k = shift.way;
    let x = vec2<f32>(1.0 / N, 0.0);
    let old = side(old_at(at).a, old_at(at + x).a, old_at(at - x).a, old_at(at + x.yx).a, old_at(at - x.yx).a);
    let next = side(next_at(at).a, next_at(at + x).a, next_at(at - x).a, next_at(at + x.yx).a, next_at(at - x.yx).a);
    let far = mix(old.far, next.far, k);

    // Where this dot was in the one, and where it will be in the other: as far from the edge as here.
    let was = at + old.slope * (far - old.far) / shift.aspect;
    let will = at + next.slope * (far - next.far) / shift.aspect;
    let turned = ss(0.36, 0.64, k);
    let picture = mix(thick(textureSampleLevel(t_old, s_smooth, was, 0.0)), thick(textureSampleLevel(t_next, s_smooth, will, 0.0)), turned);
    let melted = ss(0.0, 0.36, k) * ss(1.0, 0.64, k);

    // The mass: round toward its edge, and lit as the figures are.
    var color = mix(old_at(was).rgb, next_at(will).rgb, ss(0.1, 0.9, k));
    let deep = clamp(-far / 0.2, 0.0, 1.0);
    let slope = mix(old.slope, next.slope, k);
    let n = normalize(vec3<f32>(slope.x * (1.0 - deep), -slope.y * (1.0 - deep), sqrt(deep * (2.0 - deep)) + 0.05));
    let lit = clamp(dot(n, normalize(vec3<f32>(-0.5, 0.85, 0.75))) * 0.6 + 0.4, 0.0, 1.0);
    let shine = pow(clamp(dot(n, normalize(vec3<f32>(-0.32, 0.55, 0.8))), 0.0, 1.0), 40.0);
    color = color * (0.72 + 0.4 * lit) + shift.light.rgb * 0.3 * pow(1.0 - n.z, 3.0) + 0.55 * shine;
    let cover = ss(0.75, -0.75, far * min(size.x, size.y));
    let r = length((at - 0.5) * 2.0 * shift.aspect);
    let light = 0.42 * shift.glow * exp(-11.0 * max(far, 0.0)) * ss(0.95, 0.5, r);
    let mass = mix(thick(vec4<f32>(shift.light.rgb, light)), vec4<f32>(clamp(color, vec3<f32>(0.0), vec3<f32>(1.0)), 1.0), cover);

    let c = mix(picture, mass, melted);
    return vec4<f32>(c.rgb / max(c.a, 0.0001), c.a);
}
