//! One picture of a page, for a place that shows no more of it than that. Its Chrome has the same wall as any other, and is gone
//! before the picture is given.

use std::thread;
use std::time::{Duration, Instant};

use futures::channel::mpsc::{UnboundedReceiver, unbounded};
use image::{ImageFormat, RgbaImage};
use serde_json::json;

use super::Site;
use super::chrome::{Chrome, Told, bytes, program};

/// How large the window is for the page, and how much of that the picture has to each side.
const SIZE: (u32, u32) = (1000, 625);
const PART: f32 = 0.84;
/// What it loads is waited for, but no longer than this. Then it has a moment, for what comes late or moves into its place.
const LOADS: Duration = Duration::from_secs(6);
const SETTLES: Duration = Duration::from_millis(1500);
/// While there is nothing to see it gets that moment again, so often in all.
const LOOKS: usize = 4;
/// All of it together. One that takes longer hangs.
const LIMIT: Duration = Duration::from_secs(20);
/// Chrome is killed long before that.
const ENDS: Duration = Duration::from_secs(10);

/// Whether this PC has a Chrome for it.
pub fn can() -> bool {
    program().is_some()
}

/// The picture as a JPEG. It takes seconds, so not in the window.
pub fn shot(site: Site) -> Result<Vec<u8>, String> {
    let (tell, mut told) = unbounded();
    let chrome = Chrome::start(site, SIZE, 1., tell);
    let got = look(&chrome, &mut told);
    drop(chrome);
    let end = Instant::now() + ENDS;
    while !matches!(next(&mut told, end), Next::Told(Told::Ended(_)) | Next::Gone | Next::Late) {}
    got
}

fn look(chrome: &Chrome, told: &mut UnboundedReceiver<Told>) -> Result<Vec<u8>, String> {
    // Nobody looks at each of its pictures.
    chrome.ask("Page.stopScreencast", json!({}));
    chrome.ask("Emulation.setScrollbarsHidden", json!({"hidden": true}));
    let end = Instant::now() + LIMIT;
    let (mut loads, mut shoots, mut due, mut looks) = (None, None, None, 0);
    loop {
        match next(told, due.unwrap_or(end).min(end)) {
            // It can go on to another page by itself, which begins anew.
            Next::Told(Told::Beside(what, world)) if what["begins"] == true => {
                let loaded = "new Promise(done => document.readyState === 'complete' ? done(true) : addEventListener('load', () => done(true)))";
                loads = Some(chrome.ask("Runtime.evaluate", json!({"expression": loaded, "contextId": world, "awaitPromise": true, "returnByValue": true})));
                (shoots, due) = (None, Some(Instant::now() + LOADS));
            }
            Next::Told(Told::Answer(id, with)) if loads == Some(id) && with["result"]["value"] == true => {
                loads = None;
                if shoots.is_none() {
                    due = Some(Instant::now() + SETTLES);
                }
            }
            Next::Told(Told::Answer(id, with)) if shoots == Some(id) => {
                let jpeg = bytes(with["data"].as_str().unwrap_or_default());
                let dots = image::load_from_memory_with_format(&jpeg, ImageFormat::Jpeg).map_err(|e| format!("Chrome gave no proper picture: {e}"))?.into_rgba8();
                looks += 1;
                if !is_empty(&dots) {
                    return Ok(jpeg);
                } else if looks == LOOKS {
                    return Err("There is nothing to see on the page.".into());
                }
                (shoots, due) = (None, Some(Instant::now() + SETTLES));
            }
            // Nobody is there to answer, and the page waits for it.
            Next::Told(Told::Asks { .. }) => _ = chrome.ask("Page.handleJavaScriptDialog", json!({"accept": false})),
            Next::Told(Told::Ended(why)) => return Err(why),
            Next::Told(_) => {}
            Next::Gone => return Err("Chrome could not be started.".into()),
            Next::Late if Instant::now() >= end => return Err("The page does not answer.".into()),
            Next::Late => {
                let clip = json!({"x": 0, "y": 0, "width": SIZE.0, "height": SIZE.1, "scale": PART});
                (shoots, due) = (Some(chrome.ask("Page.captureScreenshot", json!({"format": "jpeg", "quality": 85, "clip": clip}))), None);
            }
        }
    }
}

enum Next {
    Told(Told),
    Late,
    Gone,
}

fn next(told: &mut UnboundedReceiver<Told>, until: Instant) -> Next {
    loop {
        match told.try_recv() {
            Ok(one) => return Next::Told(one),
            Err(e) if e.is_closed() => return Next::Gone,
            Err(_) if Instant::now() >= until => return Next::Late,
            Err(_) => thread::sleep(Duration::from_millis(10)),
        }
    }
}

/// It has one color only.
fn is_empty(dots: &RgbaImage) -> bool {
    let first = dots.get_pixel(0, 0);
    dots.pixels().all(|d| d.0.iter().zip(first.0).all(|(a, b)| a.abs_diff(b) < 4))
}
