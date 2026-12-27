//! Shows the avatar without the rest of the app, with a made-up voice:
//!
//!     cargo run --release --example avatar                  all states, each at 260, 112 and 40 px
//!     cargo run --release --example avatar -- 112 idle      one of that size in one state
//!     cargo run --release --example avatar -- 112 idle gone the same, and after 7 seconds it has no place any more
//!
//! With `on fdf6e3` at the end it is on that color.
//!
//! It prints when the graphics are ready, how long one picture of 100 by 100 dots takes them, and the longest
//! time that the window did not answer until then. Every 5 seconds it prints how much of a processor
//! it used, with all threads: on software graphics that is the drawing too.

#[allow(dead_code)] // not everything is shown
#[path = "../src/avatar.rs"]
mod avatar;

use std::time::{Duration, Instant};

use avatar::{Avatar, State};
use gpui::prelude::*;
use gpui::{App, Application, AvatarState, Bounds, Entity, Window, WindowBounds, WindowOptions, avatar_state, div, px, rgb, size};

const STATES: [(&str, State); 9] = [
    ("idle", State::Idle),
    ("listening", State::Listening),
    ("thinking", State::Thinking),
    ("speaking", State::Speaking),
    ("working", State::Working),
    ("needs", State::Needs),
    ("done", State::Done),
    ("trouble", State::Trouble),
    ("asleep", State::Asleep),
];
const GROUND: u32 = 0x1f2022;

struct Show(Vec<(Entity<Avatar>, f32)>, u32);

impl Render for Show {
    fn render(&mut self, _: &mut Window, _: &mut Context<Self>) -> impl IntoElement {
        div().size_full().bg(rgb(self.1)).flex().flex_wrap().content_start().children(self.0.iter().map(|(a, side)| div().flex_none().size(px(*side)).child(a.clone())))
    }
}

/// Seconds of a processor that this program has used.
fn used() -> f32 {
    let all = std::fs::read_to_string("/proc/self/stat").unwrap_or_default();
    let ticks = all.rsplit(')').next().unwrap_or_default().split_whitespace().skip(11).take(2).filter_map(|n| n.parse::<f32>().ok());
    ticks.sum::<f32>() / 100.
}

fn main() {
    let mut args: Vec<String> = std::env::args().skip(1).collect();
    let ground = args.iter().position(|a| a == "on").map_or(GROUND, |i| u32::from_str_radix(&args.split_off(i)[1], 16).expect("a color"));
    let gone = args.last().is_some_and(|a| a == "gone");
    args.retain(|a| a != "gone");
    let one = args.first().map(|side| {
        let name = args.get(1).map_or("idle", String::as_str);
        let state = STATES.iter().find(|(n, _)| *n == name).unwrap_or_else(|| panic!("no state {name}")).1;
        (side.parse::<f32>().expect("a size in pixels"), state)
    });
    let places: Vec<(f32, State)> = match one {
        Some(one) => vec![one],
        None => [260., 112., 40.].into_iter().flat_map(|side| STATES.map(|(_, s)| (side, s))).collect(),
    };
    Application::new().run(move |cx: &mut App| {
        let (w, h) = one.map_or((1300., 680.), |(side, _)| (side.max(300.), side.max(300.)));
        let options = WindowOptions { window_bounds: Some(WindowBounds::Windowed(Bounds::centered(None, size(px(w), px(h)), cx))), ..Default::default() };
        let began = Instant::now();
        let mut all = Vec::new();
        let window = cx.open_window(options, |_, cx| {
            for (side, state) in places {
                let avatar = cx.new(|cx| {
                    let mut a = Avatar::new(rgb(ground), side > 200.);
                    a.is(state, 4, cx);
                    a
                });
                all.push((avatar, side));
            }
            cx.new(|_| Show(all.clone(), ground))
        })
        .expect("a window");
        cx.spawn(async move |cx| {
            let (mut ready, mut longest, mut last) = (false, Duration::ZERO, Instant::now());
            let mut gone = gone;
            let (mut since, mut before) = (Instant::now(), used());
            loop {
                cx.background_executor().timer(Duration::from_millis(if ready { 50 } else { 5 })).await;
                longest = longest.max(last.elapsed());
                last = Instant::now();
                if !ready && avatar_state() != AvatarState::Making {
                    ready = true;
                    println!("{:?} after {:?}, the window waited at most {longest:?}", avatar_state(), began.elapsed());
                }
                if gone && began.elapsed() > Duration::from_secs(7) {
                    gone = false;
                    let _ = window.update(cx, |show, _, cx| {
                        show.0.clear();
                        cx.notify();
                    });
                }
                let t = began.elapsed().as_secs_f32();
                let loud = ((t * 11.).sin() * 0.55 + (t * 6.3 + 1.).sin() * 0.45 + 0.15).max(0.);
                let _ = cx.update(|cx| {
                    for (a, _) in &all {
                        a.update(cx, |a, _| {
                            a.hears(loud);
                            a.says(loud);
                        });
                    }
                });
                if since.elapsed() > Duration::from_secs(5) {
                    println!("{:.1} % of a processor", (used() - before) / since.elapsed().as_secs_f32() * 100.);
                    (since, before) = (Instant::now(), used());
                }
            }
        })
        .detach();
    });
}
