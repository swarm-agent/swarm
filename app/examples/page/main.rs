//! Shows src/page without the rest of the app: a web page in a part of the window, with a menu that goes over it.
//!
//!     cargo run --release --example page                      the page beside this file, with a form and scripts
//!     cargo run --release --example page -- walls.html        a page that tries what it must not reach
//!     cargo run --release --example page -- plan.html FOLDER  another one, with all that lies beside it
//!
//! "Read it again" shows the files as they are now in place of what is there. The page that tries things finds real programs
//! that listen on this PC, and this prints what arrived at them: nothing may. Every 5 seconds it prints how much of a processor
//! and how much memory Chrome and this program use.

#[allow(dead_code)] // not everything is used here
#[path = "../../src/page/mod.rs"]
mod page;

use std::io::Read;
use std::net::{Ipv4Addr, TcpListener, UdpSocket};
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;

use gpui::prelude::*;
use gpui::{App, Application, Bounds, Context, Div, Entity, Stateful, Window, WindowBounds, WindowOptions, deferred, div, px, rgb, size};
use page::{Colors, Page, Site};

static ARRIVED: AtomicUsize = AtomicUsize::new(0);

struct Show {
    page: Option<Entity<Page>>,
    site: Site,
    wide: bool,
    menu: bool,
}

fn colors() -> Colors {
    Colors { ground: rgb(0x18191b).into(), text: rgb(0xececee).into(), faint: rgb(0x8b8d94).into(), card: rgb(0x232427).into(), line: rgb(0x3a3b40).into(), hover: rgb(0x33353a).into() }
}

impl Show {
    fn button(&self, id: &'static str, does: impl Fn(&mut Self, &mut Window, &mut Context<Self>) + 'static, cx: &mut Context<Self>) -> Stateful<Div> {
        let does = cx.listener(move |s, _, window, cx| {
            does(s, window, cx);
            cx.notify();
        });
        div().id(id).px(px(12.)).py(px(8.)).bg(colors().card).hover(|s| s.bg(colors().hover)).cursor_pointer().child(id).on_click(does)
    }
}

impl Render for Show {
    fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let left = div().flex_1().min_w_0().flex().flex_col().gap(px(8.)).p(px(16.)).text_color(colors().text).child("The rest of the app").children([
            self.button("Read it again", |s, _, cx| if let Some(p) = &s.page { p.update(cx, |p, cx| p.show(s.site.clone(), cx)) }, cx),
            self.button("Wider or narrower", |s, _, _| s.wide = !s.wide, cx),
            self.button("Menu", |s, _, _| s.menu = !s.menu, cx),
            self.button("Take it away or put it back", |s, window, cx| s.page = if s.page.is_some() { None } else { Some(cx.new(|cx| Page::new(s.site.clone(), colors(), window, cx))) }, cx),
        ]);
        let menu = self.menu.then(|| deferred(div().absolute().top(px(150.)).left(px(600.)).w(px(420.)).h(px(130.)).p(px(16.)).occlude().bg(colors().card).text_color(colors().text).border_1().border_color(colors().faint).child("A menu of the app goes over the page.")));
        let side = div().flex_none().h_full().w(px(if self.wide { 900. } else { 420. })).border_l_1().border_color(colors().line).children(self.page.clone());
        div().relative().size_full().flex().bg(colors().ground).child(left).child(side).children(menu)
    }
}

/// The file in this folder, never through a link.
fn read(folder: &Path, path: &str) -> Result<Option<Vec<u8>>, String> {
    let (Ok(folder), Ok(file)) = (folder.canonicalize(), folder.join(path).canonicalize()) else { return Ok(None) };
    if file != folder.join(path) || !file.is_file() {
        return Ok(None);
    }
    std::fs::read(file).map(Some).map_err(|e| e.to_string())
}

/// Programs that listen on this PC, for it alone and for the network, with TCP and UDP. Says where, as `walls.html` reads it.
fn listen() -> String {
    // What this PC is called in its network. Nothing is sent for that.
    let own = UdpSocket::bind("0.0.0.0:0").and_then(|s| s.connect("192.0.2.1:9").and_then(|()| s.local_addr())).map_or("127.0.0.1".into(), |a| a.ip().to_string());
    let tcp = TcpListener::bind((Ipv4Addr::UNSPECIFIED, 0)).expect("a port");
    let udp = UdpSocket::bind((Ipv4Addr::UNSPECIFIED, 0)).expect("a port");
    let ports = format!(r#"{{"own": "{own}", "tcp": {}, "udp": {}}}"#, tcp.local_addr().unwrap().port(), udp.local_addr().unwrap().port());
    let came = |how: &str, what: &[u8]| {
        ARRIVED.fetch_add(1, Ordering::Relaxed);
        println!("ARRIVED with {how}: {:?}", String::from_utf8_lossy(&what[..what.len().min(60)]));
    };
    std::thread::spawn(move || {
        for one in tcp.incoming().flatten() {
            let mut what = [0; 200];
            let _ = one.set_read_timeout(Some(Duration::from_millis(300)));
            let n = (&one).read(&mut what).unwrap_or(0);
            came("TCP", &what[..n]);
        }
    });
    std::thread::spawn(move || {
        let mut what = [0; 200];
        while let Ok((n, _)) = udp.recv_from(&mut what) {
            came("UDP", &what[..n]);
        }
    });
    ports
}

/// Ticks of a processor and memory in MB of this program, and of Chrome, which is below it.
fn used() -> [(f32, f32); 2] {
    let mut all = [(0., 0.); 2];
    let me = std::process::id().to_string();
    let read = |pid: &str, name: &str| std::fs::read_to_string(format!("/proc/{pid}/{name}")).unwrap_or_default();
    // Programs in the order in which they began: who began one is before it.
    let mut pids: Vec<u32> = std::fs::read_dir("/proc").into_iter().flatten().flatten().filter_map(|e| e.file_name().to_str()?.parse().ok()).collect();
    pids.sort();
    let mut below = vec![me.clone()];
    for pid in pids.iter().map(u32::to_string) {
        let stat = read(&pid, "stat");
        let parts: Vec<_> = stat.rsplit(')').next().unwrap_or_default().split_whitespace().collect();
        if parts.len() < 13 || pid != me && !below.iter().any(|b| b == parts[1]) {
            continue;
        }
        let i = usize::from(pid != me);
        let memory = read(&pid, "smaps_rollup").lines().find_map(|l| l.strip_prefix("Pss:")?.split_whitespace().next()?.parse::<f32>().ok()).unwrap_or(0.);
        all[i].0 += parts[11..13].iter().filter_map(|n| n.parse::<f32>().ok()).sum::<f32>();
        all[i].1 += memory / 1024.;
        below.push(pid);
    }
    all
}

fn main() {
    let mut args = std::env::args().skip(1);
    let start = args.next().unwrap_or("index.html".into());
    let folder = args.next().map_or(concat!(env!("CARGO_MANIFEST_DIR"), "/examples/page").into(), PathBuf::from);
    let ports = listen();
    let id = folder.join(&start).display().to_string();
    let files = move |path: &str| if path == "ports.json" { Ok(Some(ports.clone().into_bytes())) } else { read(&folder, path) };
    let site = Site { id, start, files: Arc::new(files), video: None };
    Application::new().run(move |cx: &mut App| {
        let options = WindowOptions { window_bounds: Some(WindowBounds::Windowed(Bounds::centered(None, size(px(1200.), px(800.)), cx))), ..Default::default() };
        cx.open_window(options, |window, cx| {
            cx.new(|cx| Show { page: Some(cx.new(|cx| Page::new(site.clone(), colors(), window, cx))), site, wide: false, menu: false })
        })
        .expect("a window");
        cx.on_window_closed(|cx| cx.quit()).detach();
        cx.background_executor()
            .spawn({
                let timer = cx.background_executor().clone();
                async move {
                    let mut before = used();
                    loop {
                        timer.timer(Duration::from_secs(5)).await;
                        let now = used();
                        let of = |i: usize| format!("{:.1} % of a processor, {:.0} MB", (now[i].0 - before[i].0) / 5., now[i].1);
                        println!("this: {}; Chrome: {}; {} arrived", of(0), of(1), ARRIVED.load(Ordering::Relaxed));
                        before = now;
                    }
                }
            })
            .detach();
    });
}
