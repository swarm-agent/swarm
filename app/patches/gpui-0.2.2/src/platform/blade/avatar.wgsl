// The avatar of a companion: rays through a field of distances. The look is decided, see src/avatar.rs.
// A design adds its numbers at NUMBERS and its shape at SHAPE; docs/avatar.md says what a shape may use of this file.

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
    rays: f32, // each dot is made of so many times so many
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
// What a ray can hit, beside the body, which is 0.
const EAR: f32 = 3.0;
const LIT: f32 = 4.0;
const DARK: f32 = 5.0;
const GOLD: f32 = 6.0;
const HAND: f32 = 7.0;

const DROP: i32 = 0;
const BOT: i32 = 1;
const FLAME: i32 = 2;
const SWARM: i32 = 3;
const OWN: i32 = 4;
//NUMBERS

var<private> cube: vec3<f32>; // the one that `body` was near to
var<private> solid: bool;     // or only the room between them

// What a shape knows, and what it says besides how far it is: its color there, and whether the face may be there.
var<private> time: f32;
var<private> voice: f32;
var<private> think: f32;
var<private> work: f32;
var<private> happy: f32;
var<private> color: vec3<f32>;
var<private> light: vec3<f32>;
var<private> paint: vec3<f32>;
var<private> front: bool;

fn begin() {
    time = avatar.time;
    voice = avatar.mood.x;
    think = avatar.mood.y;
    work = avatar.mood.z;
    happy = avatar.face.y;
    color = avatar.color.rgb;
    light = avatar.light.rgb;
    front = true;
}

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
// Both as one, with a soft seam that is `k` wide.
fn melt(a: f32, b: f32, k: f32) -> f32 {
    let h = max(k - abs(a - b), 0.0) / k;
    return min(a, b) - h * h * k * 0.25;
}
// From a to b, r1 thick there and r2 here.
fn limb(p: vec3<f32>, a: vec3<f32>, b: vec3<f32>, r1: f32, r2: f32) -> f32 {
    let pa = p - a;
    let ba = b - a;
    let h = clamp(dot(pa, ba) / dot(ba, ba), 0.0, 1.0);
    return length(pa - ba * h) - mix(r1, r2, h);
}
// It lies across x.
fn disc(p: vec3<f32>, r: f32, h: f32, k: f32) -> f32 {
    let d = abs(vec2<f32>(length(p.yz), p.x)) - vec2<f32>(r, h) + k;
    return min(max(d.x, d.y), 0.0) + length(max(d, vec2<f32>(0.0))) - k;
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

//SHAPE

fn drop(q: vec3<f32>) -> f32 {
    let a = 0.045 + 0.2 * voice + 0.09 * think;
    let n = sin(q.x * 3.1 + time * 1.5) * sin(q.y * 3.3 - time * 1.2) * sin(q.z * 2.7 + time);
    let f = 0.25 + 0.75 * think;
    let c = vec3<f32>(cos(time * 1.9) * 1.05, 0.55 + 0.3 * sin(time * 1.3), sin(time * 1.9) * 1.05) * f;
    return melt(length(q * vec3<f32>(0.97, 1.05, 1.0)) - 0.94 - n * a, length(q - c) - 0.24 * f, 0.45) * 0.82;
}
fn bot(q: vec3<f32>) -> f32 {
    return melt(block(q, vec3<f32>(1.04, 0.82, 0.8), 0.46), disc(vec3<f32>(abs(q.x) - 1.05, q.y + 0.02, q.z), 0.27, 0.09, 0.05), 0.05);
}
fn flame(at: vec3<f32>) -> f32 {
    var q = at;
    let k = ss(-0.1, 1.7, q.y);
    let w = time * (3.2 + voice * 3.0);
    q.x += sin(q.y * 3.4 - w) * 0.17 * k;
    q.z += cos(q.y * 2.9 - w * 0.8) * 0.12 * k;
    let th = 1.0 - 0.74 * k;
    let e = vec3<f32>(q.x / th, (q.y - 0.12) * select(0.98, 0.66, q.y > 0.1), q.z / th);
    let wave = sin(time * 4.0 + sign(q.x) * 1.4) * 0.07;
    var d = (length(e) - 0.86 - 0.06 * voice) * 0.5;
    d = melt(d, limb(vec3<f32>(abs(q.x), q.yz), vec3<f32>(0.56, 0.05, 0.0), vec3<f32>(0.84 + wave, 0.86 + wave, -0.05), 0.27, 0.02) * 0.75, 0.3);
    return melt(d, limb(q, vec3<f32>(0.18, 0.5, 0.1), vec3<f32>(0.42 + wave, 1.22 - wave, 0.1), 0.24, 0.01) * 0.75, 0.2);
}

fn body(at: vec3<f32>) -> f32 {
    solid = true;
    if (BODY == OWN) { return shape(at); }
    if (BODY == DROP) { return drop(at); }
    if (BODY == BOT) { return bot(at); }
    if (BODY == FLAME) { return flame(at); }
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

fn nearer(r: vec2<f32>, d: f32, what: f32) -> vec2<f32> {
    return select(r, vec2<f32>(d, what), d <= r.x);
}

fn hat(q: vec3<f32>, r: vec2<f32>) -> vec2<f32> {
    let a = vec3<f32>(abs(q.x), q.y - TOP, q.z);
    let c = vec3<f32>(q.x, a.yz); // from the top of the head
    if (HEADWEAR == 1) { // ears of a cat
        let d = limb(a * vec3<f32>(1.0, 1.0, 1.5), vec3<f32>(0.52, -0.28, 0.0), vec3<f32>(0.74, 0.42, 0.0), 0.31, 0.05) * 0.68;
        if (BODY == SWARM) {
            return nearer(r, d, EAR);
        }
        return vec2<f32>(melt(r.x, d, 0.12), select(0.0, EAR, d < r.x - 0.02));
    }
    if (HEADWEAR == 2) { // horns
        return nearer(r, melt(limb(a, vec3<f32>(0.5, -0.3, 0.05), vec3<f32>(0.98, 0.08, 0.05), 0.2, 0.17), limb(a, vec3<f32>(0.98, 0.08, 0.05), vec3<f32>(0.9, 0.74, 0.14), 0.17, 0.015), 0.1), DARK);
    }
    if (HEADWEAR == 3) { // an antenna
        let t = vec3<f32>(sin(time * 3.0) * 0.06, 0.62, 0.0);
        return nearer(nearer(r, limb(c, vec3<f32>(0.0, -0.25, 0.0), t, 0.045, 0.03), DARK), length(c - t) - 0.13 - 0.05 * voice, LIT);
    }
    if (HEADWEAR == 4) { // a halo
        let t = c - vec3<f32>(0.0, 0.42 + 0.03 * sin(time * 2.0), 0.0);
        let yz = rot(0.28) * t.yz;
        return nearer(r, length(vec2<f32>(length(vec2<f32>(t.x, yz.y)) - 0.52, yz.x)) - 0.05, LIT);
    }
    if (HEADWEAR == 5) { // headphones
        let wide = select(1.04, 1.14, BODY == BOT);
        let band = max(length(vec2<f32>(length(q.xy * vec2<f32>(1.0, select(0.98, 1.17, BODY == BOT))) - wide, q.z)) - 0.06, -q.y);
        return nearer(r, min(band, disc(vec3<f32>(a.x - wide, q.y + 0.02, q.z), 0.34, 0.13, 0.07)), DARK);
    }
    // a crown
    let t = c - vec3<f32>(0.0, 0.1, 0.0);
    let high = 0.17 + 0.13 * abs(fract(atan2(t.z, t.x) * 7.0 / 6.2832) * 2.0 - 1.0);
    return nearer(r, max(abs(length(t.xz) - 0.46 - 0.12 * t.y) - 0.03, abs(t.y) - high) * 0.6, GOLD);
}

// How far it is, and what is there: 0 the body, below 0 nothing that can be hit.
fn field(p: vec3<f32>) -> vec2<f32> {
    let q = head(p);
    let b = body(q);
    var r = vec2<f32>(b, select(-1.0, 0.0, solid));
    if (HEADWEAR > 0) {
        r = hat(q, r);
    }
    if (avatar.hands > 0.02) {
        var d: f32;
        if (BLOCKS) {
            let size = vec3<f32>(0.17, 0.17, 0.13) * avatar.hands;
            d = min(block(p - avatar.left.xyz, size, 0.06), block(p - avatar.right.xyz, size, 0.06));
        } else {
            let flat_ = vec3<f32>(1.0, 1.0, 1.2);
            d = (min(length((p - avatar.left.xyz) * flat_), length((p - avatar.right.xyz) * flat_)) - 0.19 * avatar.hands) * 0.85;
        }
        if (BODY == DROP && FINISH != 3) {
            r = vec2<f32>(melt(r.x, d, 0.1), select(r.y, HAND, d < r.x));
        } else {
            r = nearer(r, d, HAND);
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
    let e = select(0.003, 0.0015, BODY == SWARM);
    let k = vec2<f32>(1.0, -1.0);
    return normalize(k.xyy * field(p + k.xyy * e).x + k.yyx * field(p + k.yyx * e).x + k.yxy * field(p + k.yxy * e).x + k.xxx * field(p + k.xxx * e).x);
}
fn plate(p: vec2<f32>, b: vec2<f32>, r: f32) -> f32 {
    let q = abs(p) - b + r;
    return length(max(q, vec2<f32>(0.0))) + min(max(q.x, q.y), 0.0) - r;
}

// Below 0 is an eye, for a face that is painted.
fn eyes(at: vec2<f32>) -> f32 {
    let f = at - avatar.look.xy * 0.13;
    let open = avatar.face.x;
    var c = vec2<f32>(abs(f.x) - 0.3, f.y - 0.06);
    var b = vec2<f32>(0.095, 0.19);
    var r = 0.095;
    var bend = 4.0;
    if (EYES == 1) { b = vec2<f32>(0.19, 0.2); r = 0.19; c.x = abs(f.x) - 0.33; }
    if (EYES == 2) { b = vec2<f32>(0.12, 0.15); r = 0.015; }
    if (EYES == 3) { b = vec2<f32>(0.5, 0.085); r = 0.085; c.x = f.x; bend = 0.35; }
    if (EYES == 4) { b = vec2<f32>(0.27, 0.27); r = 0.27; c = vec2<f32>(f.x, f.y - 0.05); bend = 1.4; }
    let e = vec2<f32>(c.x, c.y + ss(0.25, 0.0, open) * (0.07 - c.x * c.x * bend));
    let half = vec2<f32>(b.x, max(b.y * open, 0.03));
    var d = plate(e, half, min(r, min(half.x, half.y)));
    var g = c + vec2<f32>(0.0, 0.09);
    var arc = max(abs(length(g * vec2<f32>(1.0, 0.95)) - max(b.x, 0.12)) - 0.036, -g.y);
    if (EYES == 3) {
        g = c + vec2<f32>(0.0, 0.5);
        arc = max(abs(length(g) - 0.6) - 0.045, abs(c.x) - 0.42);
    }
    d = mix(d, arc, ss(0.3, 0.9, avatar.face.y));
    let frown = abs(avatar.face.w);
    let slant = select(-c.x, abs(c.x) * 0.4, EYES > 2);
    return max(d, (c.y - (slant + 0.02) * 1.3 - b.y * 0.42) * step(0.01, frown) - (1.0 - frown) * 0.4);
}
fn mouth(at: vec2<f32>) -> f32 {
    let f = at - avatar.look.xy * 0.1 + vec2<f32>(0.0, 0.3);
    let m = avatar.face.z;
    if (m > 0.04) {
        let b = vec2<f32>(0.1 + 0.05 * m, 0.02 + 0.13 * m);
        return plate(f, b, min(0.12, min(b.x, b.y)));
    }
    let g = select(f - vec2<f32>(0.0, 0.09), vec2<f32>(f.x, -f.y - 0.1), avatar.face.w > 0.5);
    return max(abs(length(g) - 0.13) - 0.02, g.y + 0.045);
}

// Whether this cube of the front is lit: the same for a face that is made of cubes.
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
    } else if (EYES == 3) {
        on = x < 3.0 && y == 1.0;
    } else if (EYES == 4) {
        on = x < 2.0 && y >= 0.0 && y <= 2.0 && !(x == 0.0 && y == 1.0);
    } else if (EYES == 1) {
        on = x >= 1.0 && x <= 2.0 && y >= 0.0 && y <= 2.0 && !(l.x == 1.0 && y == 2.0) && !(l.x == -2.0 && y == 2.0);
    } else {
        on = x == 2.0 && y >= 0.0 && y <= select(select(2.0, 3.0, open > 1.1), 1.0, open < 0.75 || EYES == 2);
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
fn rainbow(x: f32) -> vec3<f32> {
    return 0.55 + 0.45 * cos(6.2832 * (x + vec3<f32>(0.0, 0.33, 0.67)));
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

fn shade(p: vec3<f32>, rd: vec3<f32>, what: f32, dot_size: f32) -> vec3<f32> {
    if (what == LIT) {
        return mix(light, vec3<f32>(1.0), 0.45) * 1.5;
    }
    let is_body = what < 0.5;
    let q = head(p);
    _ = body(q);
    let id = cube;
    let mine = paint;
    let faces = front || BODY != OWN;
    let n = normal(p);
    let nv = clamp(dot(n, -rd), 0.0, 1.0);
    let l = normalize(vec3<f32>(-0.5, 0.85, 0.75));
    let lit = clamp(dot(n, l) * 0.6 + 0.4, 0.0, 1.0) * mix(0.45, 1.0, shadow(p + n * 0.02, l));
    let high = ss(-1.0, 1.1, q.y);
    var ao: f32;
    if (BODY == SWARM && is_body) {
        ao = 0.55 + 0.45 * ss(-1.1, 0.5, q.y);
    } else {
        ao = clamp(0.35 + 0.65 * field(p + n * 0.16).x / 0.16, 0.0, 1.0) * clamp(0.5 + 0.5 * field(p + n * 0.4).x / 0.4, 0.0, 1.0);
    }
    var base = mix(color * 0.72, mix(color, light, 0.28), high);
    if (BODY == FLAME) {
        base = mix(mix(light, vec3<f32>(1.0), 0.3), color, ss(-0.75, 0.85, q.y + 0.25 * length(q.xz)));
    }
    if (BODY == SWARM && is_body) {
        base = mix(color * 0.75, mix(color, light, 0.55), high * 0.6 + 0.5 * chance(id)) * 1.05;
    }
    if (BODY == OWN && is_body) { base = mine; }
    if (what == EAR) { base = mix(color, light, 0.35); }
    if (what == DARK) { base = mix(vec3<f32>(0.06), light, 0.12); }
    if (what == GOLD) { base = vec3<f32>(1.0, 0.68, 0.18); }
    if (what == HAND) {
        base = mix(color, light, select(0.18, 0.8, BODY == BOT));
        if (BODY == OWN) {
            base = mix(color, light, 0.15);
            if (FACE_KIND == 1) { base = color * 1.5; }
            if (FACE_KIND == 2) { base = light; }
        }
    }
    base = mix(base, avatar.tint.rgb, avatar.tinted * 0.6);
    var finish = FINISH;
    if (what == DARK) { finish = 0; }
    if (what == GOLD) { finish = 1; }
    let mirror = reflect(rd, n);
    let edge = pow(1.0 - nv, 4.0);
    let around = room(mirror);
    var c: vec3<f32>;
    if (finish == 0) { // glossy
        c = base * (lit * 1.25 + 0.25 * ao) + around * (0.045 + 0.75 * edge) * ao;
    } else if (finish == 1) { // metal
        c = around * mix(base, vec3<f32>(1.0), edge) * 1.05 * ao + base * 0.12 * lit;
    } else if (finish == 2) { // jelly
        c = base * (0.35 + 0.5 * lit) + base * base * 1.5 * pow(1.0 - nv, 1.4) + room(refract(rd, n, 0.75)) * base * 0.7 + around * (0.05 + 0.8 * edge);
        c = mix(c, c + light * 0.35, pow(nv, 3.0) * 0.5);
    } else if (finish == 3) { // clay
        c = base * (lit * 1.35 + 0.2) * mix(0.6, 1.0, ao) + base * 0.35 * pow(1.0 - nv, 2.5);
    } else { // hologram
        let i = rainbow(nv * 0.9 + n.y * 0.25 + time * 0.04 + q.y * 0.12);
        c = around * mix(i, vec3<f32>(1.0), edge * 0.6) * 0.95 * ao + mix(base, i, 0.55) * (0.35 * lit + 0.12);
    }
    if (BODY == FLAME && is_body) {
        c = mix(c, base * 1.55 + mix(light, vec3<f32>(1.0), 0.5) * pow(nv, 2.5) * ss(0.9, -0.7, q.y) * 0.55, 0.72);
    }
    c += light * edge * 0.45 * (0.4 + avatar.glow);
    if (!is_body) {
        return c;
    }
    if (BODY == SWARM) {
        if (id.z > 0.0 && length((id + vec3<f32>(0.0, 0.0, 1.0)) * S) >= 0.98) {
            if (plate(id.xy * S, vec2<f32>(0.64, 0.52), 0.2) <= 0.0) {
                c = mix(c, vec3<f32>(0.012) + c * 0.14, 0.8);
            }
            if (face(id.xy)) {
                c = mix(mix(light, vec3<f32>(1.0), 0.6), avatar.tint.rgb, avatar.tinted * 0.6) * (0.75 + 0.75 * nv * nv);
            }
        }
        return c;
    }
    if (!faces || q.z <= 0.0) {
        return c;
    }
    let f = (q.xy - FACE.xy) / FACE.z;
    let soft = max(dot_size * 1.3, 0.004);
    let eye = eyes(f);
    let lips = mouth(f);
    let e = ss(soft, -soft, eye);
    let m = ss(soft, -soft, lips);
    if (FACE_KIND > 0) { // it glows, in the dark or behind a visor
        let v = select(plate(f, vec2<f32>(0.74, 0.5), 0.46), plate(f, vec2<f32>(0.78, 0.52), 0.34), BODY == BOT);
        var k = 1.0;
        if (FACE_KIND == 2) {
            k = ss(soft, -soft, v);
            var glass = vec3<f32>(0.012, 0.014, 0.018) + around * (0.05 + 0.5 * edge);
            if (BODY == OWN) {
                glass = vec3<f32>(0.03, 0.014, 0.004) + around * vec3<f32>(1.0, 0.62, 0.22) * (0.16 + 0.6 * edge);
            }
            c = mix(c, glass, k) * (1.0 - 0.5 * ss(0.035, 0.0, abs(v - 0.02)) * (1.0 - k));
        }
        let on = mix(mix(light, vec3<f32>(1.0), 0.35), avatar.tint.rgb, avatar.tinted);
        c += k * on * (exp(-9.0 * max(eye, 0.0)) * 0.32 + exp(-14.0 * max(lips, 0.0)) * 0.18);
        return mix(c, on * 1.5 * (0.88 + 0.12 * sin(f.y * 150.0)), max(e, m) * k);
    }
    let bright = dot(base, vec3<f32>(0.3, 0.6, 0.1));
    let ink = select(vec3<f32>(0.022, 0.018, 0.03), vec3<f32>(1.0), bright < 0.07);
    c = mix(c, ink + around * 0.06, max(e, m));
    if (bright >= 0.07 && avatar.face.y < 0.5 && avatar.face.x > 0.4 && EYES != 2) { // the light in the eyes
        let w = f - avatar.look.xy * 0.13;
        let big = EYES == 1 || EYES == 4;
        var k = vec2<f32>(abs(w.x) - select(0.3, 0.33, EYES == 1) + 0.03 * sign(w.x), w.y - 0.14);
        if (EYES > 2) {
            k = vec2<f32>(w.x + 0.1, w.y - 0.14);
        }
        c = mix(c, vec3<f32>(1.0), ss(soft, -soft, length(k) - select(0.034, 0.055, big)) * e);
        if (big) {
            c = mix(c, vec3<f32>(0.75), ss(soft, -soft, length(k - vec2<f32>(0.09, -0.17)) - 0.026) * e);
        }
    }
    let cheek = vec2<f32>(abs(f.x - avatar.look.x * 0.08) - 0.56, (f.y + 0.17) * 1.5);
    c = mix(c, mix(light, vec3<f32>(1.0, 0.32, 0.36), 0.6), 0.42 * ss(0.15, 0.02, length(cheek)));
    if (avatar.face.z > 0.25) { // a tongue
        let at = f - avatar.look.xy * 0.1 + vec2<f32>(0.0, 0.38 + 0.05 * avatar.face.z);
        c = mix(c, vec3<f32>(0.9, 0.25, 0.3), m * ss(0.02, -0.03, plate(at, vec2<f32>(0.07, 0.05), 0.05)));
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
    begin();
    let n = i32(avatar.rays);
    if (n < 2) {
        return look(position.xy, 1.0);
    }
    var all = vec4<f32>(0.0);
    for (var i = 0; i < n * n; i++) {
        let c = look(position.xy + (vec2<f32>(f32(i % n), f32(i / n)) + 0.5) / avatar.rays - 0.5, 1.0 / avatar.rays);
        all += vec4<f32>(c.rgb * c.a, c.a);
    }
    return vec4<f32>(all.rgb / max(all.a, 0.0001), all.a / f32(n * n));
}

// What is seen at this place of the picture, by a ray that is this part of a dot wide.
fn look(at: vec2<f32>, part: f32) -> vec4<f32> {
    let least = min(avatar.size.x, avatar.size.y);
    var s = (at - 0.5 * avatar.size) / least * 2.0 / avatar.zoom;
    s.y = -s.y;
    let ro = vec3<f32>(0.0, 0.12, 6.2);
    var rd = normalize(vec3<f32>(s * 0.38, -1.0));
    rd.y -= 0.012;
    rd = normalize(rd);
    let dot_size = 2.0 / least / avatar.zoom * 0.38 * part;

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
            near = min(near, select(h.x, length(head(p)) - 1.0, BODY == SWARM));
            if (BODY == SWARM && avatar.hands > 0.5) {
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
            figure = shade(p, rd, hit, dot_size * t);
        }
    }

    // Of the light only what it changes, as thin as it can be: so what is behind stays as it is, also where it
    // is not quite `ground`, as under the mouse.
    let plain = shown(ground);
    let more = (shown(ground + tone(c) - tone(ground)) - plain) * seen;
    let room_for = select(plain, 1.0 - plain, more > vec3<f32>(0.0));
    let need = abs(more) / max(room_for, vec3<f32>(0.001));
    // Never as thick as the figure itself, which shift.wgsl knows by that.
    let thin = clamp(max(need.x, max(need.y, need.z)), 0.0, 0.9);
    let halo = plain + more / max(thin, 0.0001);
    let alpha = cover + (1.0 - cover) * thin;
    return vec4<f32>(clamp(mix(halo, shown(tone(figure)), cover / max(alpha, 0.0001)), vec3<f32>(0.0), vec3<f32>(1.0)), alpha);
}

fn is_number(x: f32) -> bool {
    return (bitcast<u32>(x) & 0x7f800000u) != 0x7f800000u;
}

// Not for the screen: looks at a new design in many places and moments. Red: something is not a number. Green: there
// is something solid. Blue: how far from the middle that is, 4 being the most.
const PLACES: u32 = 24u;
@fragment
fn fs_try(@builtin(position) position: vec4<f32>) -> @location(0) vec4<f32> {
    begin();
    let i = u32(position.y) * 128u + u32(position.x);
    if (i >= PLACES * PLACES * PLACES) {
        return vec4<f32>(0.0);
    }
    let p = (vec3<f32>(vec3<u32>(i % PLACES, i / PLACES % PLACES, i / PLACES / PLACES)) + 0.5) / f32(PLACES) * 4.6 - 2.3;
    var out = vec3<f32>(0.0);
    for (var n = 0; n < 6; n++) {
        time = f32(n * n * n * n) * 1.13;
        voice = f32(n % 2);
        think = f32(n / 2 % 2);
        work = f32(n / 3);
        happy = f32(n % 3 / 2);
        let d = field(p).x;
        _ = body(p);
        if (!is_number(d) || (BODY == OWN && !(is_number(paint.x) && is_number(paint.y) && is_number(paint.z)))) {
            out.x = 1.0;
        }
        if (d < 0.09) {
            out = max(out, vec3<f32>(0.0, select(0.0, 1.0, d < 0.0), length(p) / 4.0));
        }
    }
    return vec4<f32>(out, 1.0);
}
