// The avatar of a companion: rays through a field of distances. The look is decided, see src/avatar.rs.
// So far there is one shape, `body`: a sphere of small cubes with a face made of them.

struct AvatarPicture {
    size: vec2<f32>, // of the picture in dots
    time: f32,
    zoom: f32,
    glow: f32,
    agents: f32,
    hands: f32,
    tinted: f32,
    squash: f32,
    ring: f32,
    spin: f32,
    turn: f32,
    cubes: f32,
    pad_a: f32,
    pad_b: vec2<f32>,
    color: vec4<f32>,
    light: vec4<f32>,
    ground: vec4<f32>,
    tint: vec4<f32>,
    left: vec4<f32>,
    right: vec4<f32>,
    face: vec4<f32>, // open, happy, mouth, frown
    mood: vec4<f32>, // voice, think, work, scatter
    pose: vec4<f32>, // bob, roll, yaw, pitch
    look: vec4<f32>,
}
var<uniform> avatar: AvatarPicture;

const S: f32 = 0.2; // from one cube to the next
const HAND: f32 = 7.0;
const LIT: f32 = 4.0;

var<private> cube: vec3<f32>; // the one that `body` was near to
var<private> solid: bool;     // or only the room between them

fn rot(a: f32) -> mat2x2<f32> {
    let c = cos(a);
    let s = sin(a);
    return mat2x2<f32>(c, -s, s, c);
}
// smoothstep, which may also go down
fn ss(a: f32, b: f32, x: f32) -> f32 {
    let t = clamp((x - a) / (b - a), 0.0, 1.0);
    return t * t * (3.0 - 2.0 * t);
}
fn chance(at: vec3<f32>) -> f32 {
    let p = fract(at * 0.3183 + 0.1) * 17.0;
    return fract(p.x * p.y * p.z * (p.x + p.y + p.z));
}
fn block(p: vec3<f32>, b: vec3<f32>, r: f32) -> f32 {
    let q = abs(p) - b + r;
    return length(max(q, vec3<f32>(0.0))) + min(max(q.x, max(q.y, q.z)), 0.0) - r;
}
fn head(at: vec3<f32>) -> vec3<f32> {
    var p = at;
    p.y -= avatar.pose.x;
    let xy = rot(avatar.pose.y) * p.xy;
    p = vec3<f32>(xy, p.z);
    let yz = rot(avatar.pose.w) * p.yz;
    p = vec3<f32>(p.x, yz);
    let xz = rot(avatar.pose.z) * p.xz;
    let k = sqrt(avatar.squash);
    return vec3<f32>(xz.x * k, p.y / avatar.squash, xz.y * k);
}

fn body(at: vec3<f32>) -> f32 {
    solid = true;
    var q = at;
    let r = length(q);
    let s = S * (1.0 + 0.55 * avatar.mood.w + 0.16 * avatar.mood.x);
    let k = s / S;
    if (r > 1.3 * k) {
        solid = false;
        return r - 1.17 * k;
    }
    let l = floor(q.y / s + 0.5);
    let odd = l - 2.0 * floor(l / 2.0);
    let xz = rot(avatar.turn * (odd * 2.0 - 1.0) * (1.0 + 0.25 * abs(l))) * q.xz;
    q = vec3<f32>(xz.x, q.y, xz.y);
    let id = floor(q / s + 0.5);
    let c = q - id * s;
    cube = id;
    let h = 0.091 * (1.0 - 0.22 * avatar.mood.w * chance(id + 3.0));
    let gap = s * 0.5 - h;
    let m = max(abs(c.x), max(abs(c.y), abs(c.z)));
    let next = max(s * 0.5 - m, 0.0) + gap + 0.004;
    if (length(id * S) < 0.98) {
        let d = block(c, vec3<f32>(h), 0.022);
        if (d <= next) {
            return d;
        }
        solid = false;
        return next;
    }
    solid = false;
    return max(next, r - 1.15 * k);
}

// How far it is, and what is there: 0 the body, below 0 nothing that can be hit.
fn field(p: vec3<f32>) -> vec2<f32> {
    let b = body(head(p));
    var r = vec2<f32>(b, select(-1.0, 0.0, solid));
    if (avatar.hands > 0.02) {
        let size = vec3<f32>(0.17, 0.17, 0.13) * avatar.hands;
        let d = min(block(p - avatar.left.xyz, size, 0.06), block(p - avatar.right.xyz, size, 0.06));
        if (d <= r.x) {
            r = vec2<f32>(d, HAND);
        }
    }
    if (avatar.cubes > 0.01) {
        let up = p - vec3<f32>(0.0, avatar.pose.x * 0.5, 0.0);
        let xy = rot(0.32) * up.xy;
        let yz = rot(0.3) * vec2<f32>(xy.y, up.z);
        let t = vec3<f32>(xy.x, yz);
        let c = 6.2832 / max(avatar.agents, 1.0);
        var g = atan2(t.z, t.x) + avatar.spin;
        let i = floor(g / c + 0.5);
        g -= i * c;
        let l = length(t.xz);
        let k = vec3<f32>(l * cos(g) - 1.72, t.y - 0.14 * sin(avatar.time * 3.0 + i * 2.0), l * sin(g));
        let kxy = rot(avatar.time * 2.0 + i) * k.xy;
        let kyz = rot(avatar.time * 1.6) * vec2<f32>(kxy.y, k.z);
        let d = block(vec3<f32>(kxy.x, kyz), vec3<f32>(0.085) * avatar.cubes, 0.02 * avatar.cubes) * 0.8;
        if (d <= r.x) {
            r = vec2<f32>(d, LIT);
        }
    }
    return r;
}
fn normal(p: vec3<f32>) -> vec3<f32> {
    let e = 0.0015;
    let k = vec2<f32>(1.0, -1.0);
    return normalize(k.xyy * field(p + k.xyy * e).x + k.yyx * field(p + k.yyx * e).x + k.yxy * field(p + k.yxy * e).x + k.xxx * field(p + k.xxx * e).x);
}
fn plate(p: vec2<f32>, b: vec2<f32>, r: f32) -> f32 {
    let q = abs(p) - b + r;
    return length(max(q, vec2<f32>(0.0))) + min(max(q.x, q.y), 0.0) - r;
}

// Whether this cube of the front is lit: the eyes and the mouth.
fn face(at: vec2<f32>) -> bool {
    let l = at - floor(avatar.look.xy * 0.95 + 0.5);
    let x = abs(l.x);
    let y = l.y;
    let open = avatar.face.x;
    let mouth = avatar.face.z;
    let happy = avatar.face.y > 0.5;
    var on: bool;
    if (happy) {
        on = (x == 2.0 && y == 1.0) || ((x == 1.0 || x == 3.0) && y == 0.0);
    } else if (open < 0.3) {
        on = (x == 1.0 || x == 2.0) && y == 0.0;
    } else if (abs(avatar.face.w) > 0.5) {
        on = (x == 1.0 && y >= 0.0 && y < 2.0) || (x == 2.0 && y == 0.0);
    } else {
        on = x == 2.0 && y >= 0.0 && y <= select(select(2.0, 3.0, open > 1.1), 1.0, open < 0.75);
    }
    if (mouth > 0.06) {
        on = on || (y == -2.0 && x < select(1.0, 2.0, mouth > 0.45)) || (mouth > 0.7 && y == -3.0 && x < 1.0);
    } else if (happy) {
        on = on || (y == -2.0 && x < 2.0);
    }
    return on;
}

// What is around it, as it is mirrored in the body.
fn room(d: vec3<f32>) -> vec3<f32> {
    let g = avatar.ground.rgb;
    var c = mix(g * 0.35, g * 1.7 + 0.06, d.y * 0.5 + 0.5);
    c += vec3<f32>(1.0, 0.98, 0.95) * 2.6 * ss(0.72, 0.8, d.y) * ss(0.75, 0.5, abs(d.x + 0.1));
    c += vec3<f32>(1.9) * ss(0.86, 0.9, dot(d, normalize(vec3<f32>(-0.8, 0.35, 0.6))));
    c += avatar.light.rgb * 1.8 * ss(0.3, 0.75, dot(d, normalize(vec3<f32>(0.95, 0.05, -0.45))));
    return c + avatar.color.rgb * 0.5 * ss(-0.4, -1.0, d.y);
}
fn shadow(p: vec3<f32>, l: vec3<f32>) -> f32 {
    var k = 1.0;
    var t = 0.06;
    for (var i = 0; i < 12; i++) {
        let h = field(p + l * t);
        if (h.y >= 0.0) {
            k = min(k, 9.0 * h.x / t);
        }
        t += clamp(h.x, 0.05, 0.25);
        if (k < 0.02 || t > 2.4) {
            break;
        }
    }
    return clamp(k, 0.0, 1.0);
}

fn shade(p: vec3<f32>, rd: vec3<f32>, what: f32) -> vec3<f32> {
    let color = avatar.color.rgb;
    let light = avatar.light.rgb;
    if (what == LIT) {
        return mix(light, vec3<f32>(1.0), 0.45) * 1.5;
    }
    let is_body = what < 0.5;
    let q = head(p);
    _ = body(q);
    let id = cube;
    let n = normal(p);
    let nv = clamp(dot(n, -rd), 0.0, 1.0);
    let l = normalize(vec3<f32>(-0.5, 0.85, 0.75));
    let lit = clamp(dot(n, l) * 0.6 + 0.4, 0.0, 1.0) * mix(0.45, 1.0, shadow(p + n * 0.02, l));
    var ao: f32;
    var base: vec3<f32>;
    if (is_body) {
        ao = 0.55 + 0.45 * ss(-1.1, 0.5, q.y);
        base = mix(color * 0.75, mix(color, light, 0.55), ss(-1.0, 1.1, q.y) * 0.6 + 0.5 * chance(id)) * 1.05;
    } else {
        ao = clamp(0.35 + 0.65 * field(p + n * 0.16).x / 0.16, 0.0, 1.0) * clamp(0.5 + 0.5 * field(p + n * 0.4).x / 0.4, 0.0, 1.0);
        base = mix(color, light, 0.18);
    }
    base = mix(base, avatar.tint.rgb, avatar.tinted * 0.6);
    let edge = pow(1.0 - nv, 4.0);
    var c = base * (lit * 1.25 + 0.25 * ao) + room(reflect(rd, n)) * (0.045 + 0.75 * edge) * ao;
    c += light * edge * 0.45 * (0.4 + avatar.glow);
    if (is_body && id.z > 0.0 && length((id + vec3<f32>(0.0, 0.0, 1.0)) * S) >= 0.98) {
        if (plate(id.xy * S, vec2<f32>(0.64, 0.52), 0.2) <= 0.0) {
            c = mix(c, vec3<f32>(0.012) + c * 0.14, 0.8);
        }
        if (face(id.xy)) {
            c = mix(mix(light, vec3<f32>(1.0), 0.6), avatar.tint.rgb, avatar.tinted * 0.6) * (0.75 + 0.75 * nv * nv);
        }
    }
    return c;
}

fn tone(c: vec3<f32>) -> vec3<f32> {
    return c * (1.0 + c * 0.12) / (1.0 + c * 0.38);
}

// As the screen wants it.
fn shown(c: vec3<f32>) -> vec3<f32> {
    return pow(clamp(c, vec3<f32>(0.0), vec3<f32>(1.0)), vec3<f32>(0.4545));
}

@vertex
fn vs_avatar(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
    return vec4<f32>(f32(i & 1u) * 4.0 - 1.0, f32(i >> 1u) * 4.0 - 1.0, 0.0, 1.0);
}

@fragment
fn fs_avatar(@builtin(position) position: vec4<f32>) -> @location(0) vec4<f32> {
    let color = avatar.color.rgb;
    let light = avatar.light.rgb;
    let least = min(avatar.size.x, avatar.size.y);
    var s = (position.xy - 0.5 * avatar.size) / least * 2.0 / avatar.zoom;
    s.y = -s.y;
    let ro = vec3<f32>(0.0, 0.12, 6.2);
    var rd = normalize(vec3<f32>(s * 0.38, -1.0));
    rd.y -= 0.012;
    rd = normalize(rd);
    let dot_size = 2.0 / least / avatar.zoom * 0.38;

    // Its light, on what is behind it. The light ends round, before the nearest edge, and there nothing is drawn.
    let rr = length(s);
    let ground = avatar.ground.rgb;
    let seen = ss(0.95, 0.5, rr * avatar.zoom);
    var c = mix(ground, mix(light, color, 0.3) * 0.55 + ground * 0.6, (0.13 + 0.2 * avatar.glow * (0.6 + avatar.mood.x)) * exp(-rr * rr * 1.1));
    let wide = max(0.11, 8.0 / least);
    for (var i = 0; i < 3; i++) {
        let a = fract(avatar.time * 0.55 + f32(i) / 3.0);
        let w = ss(wide, 0.0, abs(rr * avatar.zoom - mix(0.9, 0.55, a)));
        c += avatar.ring * light * 0.45 * w * w * a * (1.0 - a * a);
    }
    let floor_ = (s - vec2<f32>(0.0, -1.5)) * vec2<f32>(0.72, 3.6);
    c *= 1.0 - 0.5 * exp(-dot(floor_, floor_) * (1.6 + avatar.pose.x * 2.0));

    var figure = vec3<f32>(0.0);
    var cover = 0.0;
    let b = dot(ro, rd);
    let q = b * b - dot(ro, ro) + 4.6;
    if (q > 0.0) {
        let sq = sqrt(q);
        let end = -b + sq;
        var t = -b - sq;
        var near = 9.0; // to the body
        var near_lit = 9.0;
        var best = 1e9;
        var best_t = t;
        var hit = -1.0;
        for (var i = 0; i < 110; i++) {
            let p = ro + rd * t;
            let h = field(p);
            if (h.y == LIT) {
                near_lit = min(near_lit, h.x);
            }
            near = min(near, length(head(p)) - 1.0);
            if (avatar.hands > 0.5) {
                near = min(near, min(length(p - avatar.left.xyz), length(p - avatar.right.xyz)) - 0.17);
            }
            if (h.y >= 0.0 && h.x < best && h.x < dot_size * t * 1.6) {
                best = h.x;
                best_t = t;
            }
            if (h.y >= 0.0 && h.x < 0.0006 * t) {
                hit = h.y;
                break;
            }
            t += max(h.x * 0.92, 0.0008);
            if (t > end) {
                break;
            }
        }
        c += light * avatar.glow * (0.5 + avatar.mood.x) * (0.3 * exp(-4.5 * max(near, -0.1)) + 0.55 * exp(-9.0 * near_lit)) * ss(0.0, 1.9, sq);
        cover = 1.0;
        if (hit < 0.0) {
            t = best_t;
            cover = select(0.0, clamp(1.0 - best / (dot_size * best_t * 1.6), 0.0, 1.0) * 0.85, best < 1e8);
        }
        if (cover > 0.0) {
            let p = ro + rd * t;
            if (hit < 0.0) {
                hit = max(field(p).y, 0.0);
            }
            figure = shade(p, rd, hit);
        }
    }

    // Of the light only what it changes, as thin as it can be: so what is behind stays as it is, also where it
    // is not quite `ground`, as under the mouse.
    let plain = shown(ground);
    let more = (shown(ground + tone(c) - tone(ground)) - plain) * seen;
    let room_for = select(plain, 1.0 - plain, more > vec3<f32>(0.0));
    let need = abs(more) / max(room_for, vec3<f32>(0.001));
    let thin = clamp(max(need.x, max(need.y, need.z)), 0.0, 1.0);
    let halo = plain + more / max(thin, 0.0001);
    let alpha = cover + (1.0 - cover) * thin;
    return vec4<f32>(clamp(mix(halo, shown(tone(figure)), cover / max(alpha, 0.0001)), vec3<f32>(0.0), vec3<f32>(1.0)), alpha);
}
