//! Signing in on a page: the browser is sent back to this computer, and Swarm can be on another.
//! So the app waits here for the browser, and brings its answer to Swarm. That answer is secret:
//! it is in no message and in no file. Nothing here knows about windows.

use std::io::{Read, Write};
use std::net::{Ipv4Addr, TcpListener, TcpStream};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::mpsc::{Sender, channel};
use std::time::{Duration, Instant};

use serde::de::DeserializeOwned;

use crate::swarm::Api;

/// Who takes longer begins again.
const PATIENCE: Duration = Duration::from_secs(15 * 60);
/// What a browser sends before its request is over.
const MOST: usize = 64 * 1024;

const PAGE: &str = "<!doctype html><meta charset=utf-8><title>Swarm</title><style>body{font:18px sans-serif;margin:20vh auto;max-width:26em;padding:0 1em;text-align:center}</style>\
<script>history.replaceState(null,'','/')</script><h2>You can go back to Swarm</h2><p>It says there whether it worked. This page can be closed.</p>";

/// Signs in on the page of a provider or an MCP server: `of` is its path in the API, and what comes back is how it is
/// then. `opens` gets the page for the browser. None if `stop` was set before the browser came back.
pub fn run<T: DeserializeOwned>(api: &Api, of: &str, stop: &AtomicBool, opens: impl FnOnce(String)) -> Result<Option<T>, String> {
    let no = |e: std::io::Error| format!("This computer cannot wait for the browser: {e}");
    let door = TcpListener::bind((Ipv4Addr::LOCALHOST, 0)).map_err(no)?;
    door.set_nonblocking(true).map_err(no)?;
    let to = api.begin_sign_in(of, door.local_addr().map_err(no)?.port())?;
    let path = path_of(&to.back).ok_or("Swarm did not say where the browser comes back to.")?;
    opens(to.link);
    let (tell, came) = channel();
    let end = Instant::now() + PATIENCE;
    while !stop.load(Ordering::Relaxed) {
        // A browser also opens connections that it does not use, so none holds up the others.
        while let Ok((c, _)) = door.accept() {
            let (path, tell) = (path.clone(), tell.clone());
            std::thread::spawn(move || answer(c, &path, tell));
        }
        if let Ok(address) = came.recv_timeout(Duration::from_millis(50)) {
            return api.end_sign_in(of, &address).map(Some);
        }
        if Instant::now() > end {
            return Err("The browser did not come back in time. You can try it again.".into());
        }
    }
    Ok(None)
}

/// "/auth/callback" of "http://127.0.0.1:54321/auth/callback".
fn path_of(back: &str) -> Option<String> {
    let (_, rest) = back.split_once("://")?;
    let path = rest.find('/').map_or("/", |at| &rest[at..]);
    path.split(['?', '#']).next().map(str::to_string)
}

fn answer(mut c: TcpStream, path: &str, tell: Sender<String>) {
    let limit = Some(Duration::from_secs(10));
    // On a Mac it does not wait either, like the one it came from.
    if c.set_nonblocking(false).and(c.set_read_timeout(limit)).and(c.set_write_timeout(limit)).is_err() {
        return;
    }
    let (mut head, mut some) = (vec![], [0; 4096]);
    while !head.windows(4).any(|w| w == b"\r\n\r\n") {
        match c.read(&mut some) {
            Ok(n) if n > 0 && head.len() < MOST => head.extend_from_slice(&some[..n]),
            _ => return,
        }
    }
    let head = String::from_utf8_lossy(&head);
    let address = head.lines().next().and_then(|l| l.strip_prefix("GET ")).and_then(|l| l.split(' ').next()).unwrap_or_default();
    let good = address.split('?').next() == Some(path);
    let (code, page) = if good { ("200 OK", PAGE) } else { ("404 Not Found", "") };
    let _ = write!(c, "HTTP/1.1 {code}\r\nContent-Type: text/html\r\nContent-Length: {}\r\nCache-Control: no-store\r\nReferrer-Policy: no-referrer\r\nConnection: close\r\n\r\n{page}", page.len());
    if good {
        let _ = tell.send(address.to_string());
    }
}
