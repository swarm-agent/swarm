# A character for the companion

The companion has a body, and what makes it that body is one text. Swarm brings the rest: the nine states, the face, the light and how it moves work with every shape.
The ready characters of Swarm are the texts in `app/src/looks`: the companion lists each one there by itself, and the gallery of the app those that `looks!` in `app/src/design.rs` names. An AI can write one from this page alone.
In the settings of the app, under "Companion", such a text is copied out and pasted in.
The one that is worn and the last ten before it are kept with the companion: see [api.md](api.md#its-character).
The companion puts on a ready one without drawing. It reads this page too, before it draws or changes a character for the person.

    name: Octo
    color: #7a4dff
    light: #ffb13d
    body: shape
    finish: glossy
    eyes: big
    headwear: nothing
    hands: none
    top: 0.95
    face: 0 0.16 1 painted
    energy: 1
    glow: 0.6
    shape:
    fn shape(q: vec3<f32>) -> f32 { ... }

One line for each, in any order; only `shape:` is the last, and all lines after it are the function. Only the name and the body have to be there.

| | |
|---|---|
| `name` | 1 to 24 letters. A new look gets a name of its own, also if it is made from another one; a small change, such as bigger eyes, may keep it. It is not the name of the companion |
| `about` | what it is, in a few words. By this the companion finds a ready one, such as "the owl"; without it, it gets the body, finish and headwear. It changes nothing in the picture |
| `color`, `light` | its main color, and that of its light and its glowing parts, like `#2f7bff` |
| `body` | `swarm` (cubes), `drop`, `bot`, `flame`, or `shape`: the function below |
| `finish` | `glossy`, `metal`, `jelly`, `clay`, `hologram` |
| `eyes` | `tall`, `big`, `pixel`, `visor`, `one eye` |
| `headwear` | `nothing`, `cat ears`, `horns`, `antenna`, `halo`, `headphones`, `crown` |
| `hands` | `none`, `round`, `blocks` |
| `top` | how high the headwear sits, 0 to 1.4 |
| `face` | only with `shape`: where its middle is, x and y from -1 to 1, how large, 0.2 to 1.6, and `painted`, `glowing` (in the dark) or `visor` (behind glass) |
| `energy` | how lively it moves, 0.3 to 1.8 |
| `glow` | how much light it gives, 0 to 1.5 |

## The shape

`fn shape(q: vec3<f32>) -> f32` in WGSL says how far the point `q` is from the surface, and is below 0 inside. x goes to the right, y up, z to whoever looks at it. The body is about 1 from its middle at 0; nothing may be farther than 2.14.
If the distance is too large somewhere, there are holes: when it is only roughly right, multiply it by 0.8 or so.

    fn shape(q: vec3<f32>) -> f32 {
        let ball = length(q) - 0.86 - 0.03 * voice;
        let ring = max(abs(q.y) - 0.02, abs(length(q.xz) - 1.4) - 0.25);
        front = ball < ring;
        paint = mix(light, color, 0.5 + 0.5 * sin(q.y * 6.0));
        return min(ball, ring) * 0.85;
    }

It can read:

- `time` in seconds; `voice`, `think`, `work` and `happy`, from 0 to 1, for what it does now
- `color` and `light`, as numbers for red, green and blue

It says with these what is at the point nearest to `q`; set `paint` each time:

- `paint`, the color there
- `front`, whether the face may be there; it is true at first, so set it to false for wings, hats and the like

Beside the functions of WGSL there are:

| | |
|---|---|
| `melt(a, b, k)` | two distances as one, with a soft seam that is `k` wide |
| `limb(p, a, b, r1, r2)` | from the point `a` to `b`, `r1` thick there and `r2` here |
| `block(p, b, r)` | a box, `b` from its middle to each side, with corners as round as `r` |
| `disc(p, r, h, k)` | a disc across x, `r` large, `h` thick to each side, with an edge as round as `k` |
| `ss(a, b, x)` | from 0 at `a` to 1 at `b`, softly; `b` can be the smaller one |
| `rot(a)` | a matrix that turns two numbers: `rot(0.3) * q.xy` |

## What is not allowed

A design can come from anybody, so it is checked before it is drawn. If something is wrong, the character before stays, and the reason comes back in plain words, with the line of the shape.

- Only `fn` and `const`: no bindings, no textures, nothing that stays, no pointers. At most 12,000 letters. A name that the engine already uses is refused.
- The only loop is `for (var i = 0; i < 8; i++)`, with fixed numbers and at most 32 rounds. An array has at most 64 parts, and `a[i]` needs a fixed number or the counter of such a loop.
- One look at it takes at most 4,000 steps. The shapes of Swarm take 100 to 700.
- Then it is tried on graphics of its own, first with a tiny picture. It must have something solid, no distance or color that is not a number, and take at most 8 times as long as Pip.
- Both are measured in turns at the same moment, and the best of several tries counts, so a busy computer is no reason. What was too slow all the same is tried again later. Swarm's own characters are never refused for that.

`cargo run --release --example designs -- wear FILE` in `app` shows one in a window, or says what is wrong with it.
