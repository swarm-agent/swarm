//! Swarm's app: one client of the same API that every other client uses.

mod aloud;
mod app;
mod asked;
mod attached;
mod avatar;
mod bar;
mod beside;
mod bidi;
mod block;
mod character;
mod chat;
mod chrome;
mod companion;
mod computers;
mod cover;
mod deep;
// A part of it only examples/designs.rs uses.
#[allow(dead_code)]
mod design;
mod document;
mod dropped;
mod ears;
mod echo;
mod example;
mod files;
// A part of it only bench/finished uses.
#[allow(dead_code)]
mod finished;
mod found;
mod given;
mod growing;
mod heard;
mod here;
mod home;
mod hotkey;
mod icons;
mod kit;
mod leads;
mod learned;
mod logo;
mod look;
mod louder;
mod mcp;
mod mode;
mod named;
mod onboarding;
mod opening;
mod over;
mod own;
mod page;
mod permit;
mod picture;
mod pill;
mod place;
mod played;
mod providers;
mod questions;
mod reading;
mod reel;
mod release;
mod remote;
mod request;
mod seen;
mod select;
mod sent;
mod shown;
mod soft;
mod signin;
mod sound;
mod spoken;
mod state;
mod swarm;
mod table;
mod tail;
mod talk;
mod terminal;
mod text_input;
mod theme;
mod turns;
mod unmarked;
mod unsent;
mod update;
mod video;
mod voice;
mod world;
mod written;

use std::path::PathBuf;

use gpui::{AppContext, Application, Bounds, KeyBinding, TitlebarOptions, WindowBounds, WindowOptions, px, size};

const USAGE: &str = "swarm-app opens Swarm in a window. If the Swarm of this PC is not running, it is started, but not
with --server, and not if you have servers and never had a Swarm on this PC.

  --dir FOLDER    where Swarm keeps everything on this PC; ~/.swarm if not given. The servers
                  are those in that folder's list then
  --home FOLDER   where to look for repositories; your home folder if not given
  --server NAME   show the Swarm on this server, by its SSH name, in place of the servers that
                  the app knows, and only this time; can be given more than once
  --try           a new, empty Swarm that is gone when the window closes, with a bar
                  to begin again or to fill it with a made-up busy day
  --request       begin to say a request to the companion of the Swarm whose window is open, and the
                  next time send it: to bind to a key in the settings of a desktop where no
                  program can have one, as with Wayland. \"--request stop\" breaks it off
  --version       say which version this is
  --licenses      show the licenses of what others made for hearing: when somebody has finished, and
                  what of a sound is the loudspeaker
";

fn main() {
    let home = std::env::home_dir().unwrap_or_default();
    let mut place = place::Place { dir: home.join(".swarm"), home: None, server: None, trial: false, starts: true, own: false, ways: None };
    let (mut servers, mut once) = (vec![], false);
    let mut arrival = None;
    let mut args = std::env::args().skip(1);
    while let Some(a) = args.next() {
        let mut value = || args.next().map(PathBuf::from);
        match a.as_str() {
            "--dir" => (place.dir, once) = (value().unwrap_or(place.dir), true),
            "--server" => match args.next().as_deref().and_then(remote::host) {
                Some(name) => {
                    once = true;
                    if !servers.contains(&name) {
                        servers.push(name);
                    }
                }
                None => {
                    print!("{USAGE}");
                    std::process::exit(2);
                }
            },
            "--home" => place.home = value(),
            "--try" => (place.trial, place.dir) = (true, std::env::temp_dir().join(swarm::TRIALS)),
            // How an older build starts this one, to go on where the person is.
            "--take-over" => arrival = update::Arrival::new(),
            "--request" => {
                if let Err(why) = hotkey::command(args.next().as_deref() == Some("stop")) {
                    eprintln!("{why}");
                    std::process::exit(1);
                }
                return;
            }
            "--version" => {
                println!("swarm-app {}", env!("SWARM_VERSION"));
                return;
            }
            "--licenses" => {
                print!("{}", finished::LICENSES);
                return;
            }
            _ => {
                print!("{USAGE}");
                std::process::exit(2);
            }
        }
    }
    if let Some(a) = &mut arrival {
        let on = a.on(&servers).to_string();
        once = a.spot.once;
        if !once {
            servers = Some(on).filter(|s| !s.is_empty()).into_iter().collect();
        }
    }
    // With --server only these. If not, those in the list, and what an older app kept until the list has that too.
    let only = if once { servers.clone() } else { vec![] };
    let mut old = vec![];
    if place.trial {
        servers.clear();
    } else if only.is_empty() {
        if !once {
            let known = place::Known::read();
            old = known.servers.into_iter().filter(|s| !known.given.contains(s)).collect();
        }
        let mut all = remote::listed(&place.dir);
        for name in old.iter().chain(&servers) {
            if !all.contains(name) {
                all.push(name.clone());
            }
        }
        servers = all;
    }
    if !place.trial {
        // With --server nothing here is needed. Where Swarm never ran, the servers have a companion of their own each, and
        // the one of a Swarm here would take their place: only the person starts that. And an app that goes on for an older
        // build finds out whether Swarm ended while that was open, which can be meant so.
        place.own = only.is_empty() && place.dir.join("swarm.db").exists();
        place.starts = arrival.is_none() && only.is_empty() && (servers.is_empty() || place.own);
    }
    let ways = (!place.trial).then(|| remote::Ways::new(place.dir.clone(), only, old));
    Application::new().with_assets(icons::Icons).run(move |cx| {
        use text_input::*;
        cx.text_system().add_fonts(theme::fonts()).expect("add the fonts");
        let field = Some("TextInput");
        cx.bind_keys([
            KeyBinding::new("secondary-b", app::FoldLeft, Some("App")),
            KeyBinding::new("secondary-alt-b", app::FoldRight, Some("App")),
            KeyBinding::new("secondary-,", app::Settings, Some("App")),
            KeyBinding::new("escape", app::Back, Some("App")),
            KeyBinding::new("enter", app::Send, Some("Composer")),
            // Voice mode, with an empty box.
            KeyBinding::new("space", app::Speak, Some("Voiced")),
            KeyBinding::new("shift-enter", Newline, field),
            KeyBinding::new("backspace", Backspace, field),
            KeyBinding::new("delete", Delete, field),
            KeyBinding::new("left", Left, field),
            KeyBinding::new("right", Right, field),
            KeyBinding::new("up", Up, field),
            KeyBinding::new("down", Down, field),
            KeyBinding::new("shift-left", SelectLeft, field),
            KeyBinding::new("shift-right", SelectRight, field),
            KeyBinding::new("home", Home, field),
            KeyBinding::new("end", End, field),
            KeyBinding::new("secondary-a", SelectAll, field),
            KeyBinding::new("secondary-v", Paste, field),
            KeyBinding::new("secondary-c", Copy, field),
            KeyBinding::new("secondary-x", Cut, field),
            // A thread that was clicked.
            KeyBinding::new("secondary-a", SelectAll, Some("Conversation")),
            KeyBinding::new("secondary-v", Paste, Some("Conversation")),
            KeyBinding::new("secondary-c", Copy, Some("Conversation")),
        ]);
        let before = arrival.as_ref().and_then(|a| a.spot.window());
        let options = WindowOptions {
            window_bounds: Some(before.unwrap_or_else(|| WindowBounds::Windowed(Bounds::centered(None, size(px(1180.), px(800.)), cx)))),
            window_min_size: Some(size(px(900.), px(600.))),
            titlebar: Some(TitlebarOptions { title: Some("Swarm".into()), ..Default::default() }),
            app_id: Some("swarm".into()),
            ..Default::default()
        };
        let app = |window: &mut gpui::Window, cx: &mut gpui::Context<app::App>| {
            let mut app = app::App::new(place, servers, once, ways, window, cx);
            app.watch_program(window, cx);
            app.watch_key(window, cx);
            if let Some(from) = arrival {
                app.arrive(from, window, cx);
            }
            app
        };
        cx.open_window(options, |window, cx| {
            let app = cx.new(|cx| app(window, cx));
            let spoken = app.read(cx).spoken.clone();
            bar::give_icon(window);
            cx.new(|_| spoken::Front { app, spoken, theme: |a| a.theme, held: Default::default() })
        }).expect("open the window");
        cx.on_window_closed(|cx| {
            if cx.windows().is_empty() {
                // Not from inside the event that closed the window: gpui 0.2.2 panics then.
                cx.spawn(async |cx| cx.update(|cx| cx.quit())).detach();
            }
        })
        .detach();
        cx.activate(true);
    });
}
