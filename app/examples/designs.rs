//! Tries the characters of the companion, src/design.rs, in a window with Pip:
//!
//!     cargo run --release --example designs                    bad designs: each has to be refused with a reason while he goes on
//!     cargo run --release --example designs -- times           how long a picture of each character takes, at 40 and 260 dots
//!     cargo run --release --example designs -- FOLDER          pictures of all characters and their states
//!     cargo run --release --example designs -- wear FILE       a design of your own, or why not
//!     cargo run --release --example designs -- stills src/looks   the two small pictures that each has in Settings
//!     cargo run --release --example designs -- asked        as the first, but the next one only after each line that it reads
//!
//! `go run ./bench/app designs` does the last, and looks at the screen meanwhile.

#[allow(dead_code)] // not everything is shown
#[path = "../src/avatar.rs"]
mod avatar;
#[allow(dead_code)]
#[path = "../src/design.rs"]
mod design;

use std::cell::Cell;
use std::rc::Rc;
use std::time::{Duration, Instant};

use avatar::{Avatar, Life, State};
use design::{Design, READY, STATES};
use gpui::prelude::*;
use gpui::{App, Application, AsyncApp, Bounds, Entity, Window, WindowBounds, WindowOptions, div, px, rgb, size};

const GROUND: u32 = 0x1f2022;
const SIDE: f32 = 260.;

struct Show(Entity<Avatar>);

impl Render for Show {
    fn render(&mut self, _: &mut Window, _: &mut Context<Self>) -> impl IntoElement {
        div().size_full().bg(rgb(GROUND)).child(div().size(px(SIDE)).child(self.0.clone()))
    }
}

/// All bad ones are red, so one that is worn is seen at once.
const RED: &str = "name: Bad\ncolor: #ff2020\nlight: #ffd000\n";

/// What a stranger could send: its name, a word that the reason has to have, and the text.
fn bad() -> Vec<(&'static str, &'static str, String)> {
    let own = |code: &str| format!("{RED}body: shape\nshape:\n{code}\n");
    let shape = |inside: &str| own(&format!("fn shape(q: vec3<f32>) -> f32 {{\n{inside}\n}}"));
    let deep = format!("return {}length(q){};", "(".repeat(3000), ")".repeat(3000));
    let nested = "var d = length(q) - 0.9;\nfor (var i = 0; i < 32; i++) { for (var j = 0; j < 32; j++) { for (var k = 0; k < 32; k++) { d += sin(d) * 0.0001; } } }\nreturn d;";
    let slow = "var d = length(q) - 0.9;\nfor (var i = 0; i < 32; i++) { d += 0.0001 * sin(q.x * f32(i)) * cos(q.y * f32(i)) * sin(pow(abs(q.z), 1.3)) * atan2(q.y, q.x + f32(i)); }\nfor (var j = 0; j < 32; j++) { d += 0.0001 * sin(q.y * f32(j)) * cos(q.z * f32(j)) * sin(pow(abs(q.x), 1.3)) * atan2(q.y, q.z + f32(j)); }\nfor (var k = 0; k < 32; k++) { d += 0.0001 * sin(q.z * f32(k)) * cos(q.x * f32(k)) * sin(pow(abs(q.y), 1.3)) * atan2(q.x, q.z + f32(k)); }\nreturn d * 0.2;";
    vec![
        ("nothing", "nothing", String::new()),
        ("not a design", "cannot read", "Make me a purple octopus".into()),
        ("unknown eyes", "tall", format!("{RED}body: drop\neyes: laser\n")),
        ("does not compile", "Line 3", shape("let d = length(q);\nreturn d - radius;")),
        ("another type", "return", shape("return q;")),
        ("endless loop", "for ever", shape("loop { }\nreturn 1.0;")),
        ("a loop that never ends", "a loop has to be", shape("var d = 1.0;\nfor (var i = 0; i < 8; i++) { i = 0; }\nreturn d;")),
        ("calls itself", "recursive", shape("return shape(q * 0.5);")),
        ("loops in loops", "too slow", shape(nested)),
        ("too many steps", "steps", shape(slow)),
        ("far too slow", "picture", shape(&slow.replace("i < 32", "i < 28").replace("j < 32", "j < 28").replace("k < 32", "k < 28"))),
        ("not a number", "not a number", shape("return (length(q) - 0.9) * sqrt(q.x);")),
        ("a color that is no number", "not a number", shape("paint = vec3<f32>(log(q.y));\nreturn length(q) - 0.9;")),
        ("empty", "empty", shape("return 1.0;")),
        ("far too large", "too large", shape("return length(q) - 9.0;")),
        ("a binding", "binding", own("@group(0) @binding(0) var<storage, read_write> all: array<u32>;\nfn shape(q: vec3<f32>) -> f32 { return f32(all[0]); }")),
        ("a texture", "texture", shape("return textureLoad(t, vec2<i32>(0), 0).x;")),
        ("what stays", "cannot stand", own("var<workgroup> a: f32;\nfn shape(q: vec3<f32>) -> f32 { return a; }")),
        ("outside of an array", "a[i]", shape("var a = array<f32, 3>(1.0, 2.0, 3.0);\na[i32(q.x * 100000.0)] = 5.0;\nreturn a[0];")),
        ("out of the shape", "cannot stand", own("fn shape(q: vec3<f32>) -> f32 { return length(q) - 0.9; } }\nfn extra() { {")),
        ("too deep", "deep", shape(&deep)),
        ("too long", "too long", own(&"// more\n".repeat(4000))),
    ]
}

/// How long the window did not answer, at most.
fn watch(cx: &AsyncApp) -> Rc<Cell<Duration>> {
    let longest = Rc::new(Cell::new(Duration::ZERO));
    let seen = longest.clone();
    cx.spawn(async move |cx| {
        loop {
            let began = Instant::now();
            cx.background_executor().timer(Duration::from_millis(5)).await;
            seen.set(seen.get().max(began.elapsed()));
        }
    })
    .detach();
    longest
}

async fn wear(avatar: &Entity<Avatar>, text: &str, cx: &mut AsyncApp) -> Result<(), String> {
    avatar.update(cx, |a, cx| a.wear(text, cx)).map_err(|e| e.to_string())?.await
}

async fn refuses(avatar: &Entity<Avatar>, cx: &mut AsyncApp) -> bool {
    let is = |cx: &mut AsyncApp| avatar.read_with(cx, |a, _| a.worn().map(|d| d.name.clone())).ok().flatten();
    let pause = |cx: &AsyncApp| cx.background_executor().timer(Duration::from_secs(2));
    let mut good = is(cx).as_deref() == Some("Pip");
    println!("PIP IS THERE");
    pause(cx).await;
    let longest = watch(cx);
    pause(cx).await;
    println!("alone the window waited at most {:?}", longest.take());
    for (name, word, text) in bad() {
        let began = Instant::now();
        let answer = wear(avatar, &text, cx).await;
        let (took, waited, who) = (began.elapsed(), longest.take(), is(cx));
        let right = answer.as_ref().is_err_and(|why| why.contains(word)) && who.as_deref() == Some("Pip");
        good &= right;
        println!("{} {name}, {} ms, the window waited at most {} ms: {}", if right { "refused" } else { "WRONG" }, took.as_millis(), waited.as_millis(), answer.err().unwrap_or("it was taken".into()));
    }
    println!("PIP IS STILL THERE");
    pause(cx).await;
    longest.take();
    for text in READY[1..].iter().chain([&READY[0]]) {
        let began = Instant::now();
        let answer = wear(avatar, text, cx).await;
        good &= answer.is_ok();
        println!("{} after {} ms, the window waited at most {} ms {}", is(cx).unwrap_or_default(), began.elapsed().as_millis(), longest.take().as_millis(), answer.err().unwrap_or_default());
        if text == &READY[6] {
            println!("OCTO IS THERE");
            pause(cx).await;
            longest.take();
        }
    }
    good
}

/// Tries the next bad one for each line that comes in, and at the end a good one that is as red.
async fn asked(avatar: &Entity<Avatar>, cx: &mut AsyncApp) -> bool {
    let line = |cx: &AsyncApp| cx.background_executor().spawn(async { std::io::stdin().read_line(&mut String::new()).is_ok_and(|n| n > 0) });
    println!("ready");
    for (name, word, text) in bad() {
        if !line(cx).await {
            return false;
        }
        match wear(avatar, &text, cx).await {
            Err(why) if why.contains(word) => println!("refused\t{name}\t{why}"),
            Err(why) => println!("another reason\t{name}\t{why}"),
            Ok(()) => println!("taken\t{name}\t"),
        }
    }
    let good = format!("{RED}body: shape\nshape:\nfn shape(q: vec3<f32>) -> f32 {{\npaint = color;\nreturn length(q) - 0.9;\n}}\n");
    if !line(cx).await {
        return false;
    }
    println!("good\ta red ball\t{}", wear(avatar, &good, cx).await.err().unwrap_or_default());
    line(cx).await
}

async fn times() -> Result<(), String> {
    println!("ms for a picture        40 dots   260 dots");
    for text in READY {
        let mut took = Vec::new();
        for side in [40, 260] {
            let mut all = design::draw(text, move |w| vec![Life::shows(&w.design, w.look.reach(), State::Speaking, side, rgb(GROUND)); 15]).await?;
            all.sort_by_key(|a| a.0);
            took.push(all[7].0.as_secs_f32() * 1000.);
        }
        println!("{:20} {:10.2} {:10.1}", Design::read(text)?.name, took[0], took[1]);
    }
    Ok(())
}

async fn stills(folder: &str) -> Result<(), String> {
    for text in READY {
        let name = Design::read(text)?.name.to_lowercase();
        for (light, ground) in [(false, "dark"), (true, "light")] {
            let dots = design::still(text, light).await?;
            let file = std::path::Path::new(folder).join(format!("{name}-{ground}.png"));
            image::save_buffer(file, &dots, design::STILL, design::STILL, image::ColorType::Rgba8).map_err(|e| e.to_string())?;
        }
    }
    Ok(())
}

async fn pictures(folder: &str) -> Result<(), String> {
    std::fs::create_dir_all(folder).map_err(|e| e.to_string())?;
    for text in READY {
        let name = Design::read(text)?.name.to_lowercase();
        for (side, what) in [(260, "states"), (40, "small")] {
            let png = design::pictures(text, side, rgb(GROUND)).await?;
            std::fs::write(format!("{folder}/look-{name}-{what}.png"), png).map_err(|e| e.to_string())?;
            // Its light ends before the edge of its place, and nothing of it is cut there.
            let all = design::draw(text, move |w| STATES.map(|s| Life::shows(&w.design, w.look.reach(), s, side, rgb(GROUND))).to_vec()).await?;
            for ((_, dots), state) in all.iter().zip(STATES) {
                let side = side as usize;
                let most = (0..side * side).filter(|i| [i % side, i / side].iter().any(|n| *n < 1 || *n >= side - 1)).map(|i| dots[i * 4 + 3]).max();
                if most != Some(0) {
                    println!("{name} {state:?} at {side} reaches the edge: {most:?}");
                }
            }
        }
        println!("{name}");
    }
    Ok(())
}

fn main() {
    let args: Vec<String> = std::env::args().skip(1).collect();
    Application::new().run(move |cx: &mut App| {
        let options = WindowOptions { window_bounds: Some(WindowBounds::Windowed(Bounds::centered(None, size(px(300.), px(300.)), cx))), ..Default::default() };
        let mut avatar = None;
        cx.open_window(options, |_, cx| {
            let new = cx.new(|cx| {
                let mut a = Avatar::new(rgb(GROUND), true);
                a.is(State::Working, 4, cx);
                a
            });
            avatar = Some(new.clone());
            cx.new(|_| Show(new))
        })
        .expect("a window");
        let avatar = avatar.expect("an avatar");
        cx.spawn(async move |cx| {
            while avatar.read_with(cx, |a, _| a.worn().is_none()).unwrap_or(false) {
                cx.background_executor().timer(Duration::from_millis(5)).await;
            }
            let good = match args.iter().map(String::as_str).collect::<Vec<_>>()[..] {
                [] => refuses(&avatar, cx).await,
                ["asked"] => asked(&avatar, cx).await,
                ["stills", folder] => stills(folder).await.map_err(|e| println!("{e}")).is_ok(),
                ["times"] => times().await.map_err(|e| println!("{e}")).is_ok(),
                ["wear", file] => {
                    let answer = wear(&avatar, &std::fs::read_to_string(file).unwrap_or_default(), cx).await;
                    println!("{answer:?}");
                    return; // to be looked at
                }
                [folder, ..] => pictures(folder).await.map_err(|e| println!("{e}")).is_ok(),
            };
            println!("{}", if good { "ALL IS WELL" } else { "SOMETHING IS WRONG" });
            let _ = cx.update(|cx| cx.quit());
        })
        .detach();
    });
}
