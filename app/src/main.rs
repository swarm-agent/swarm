//! Swarm's app: one client of the same API that every other client uses.

mod app;
mod chat;
mod example;
mod home;
mod kit;
mod onboarding;
mod state;
mod swarm;
mod text_input;
mod world;

use std::path::PathBuf;

use gpui::{AppContext, Application, Bounds, KeyBinding, TitlebarOptions, WindowBounds, WindowOptions, px, size};

const USAGE: &str = "swarm-app opens Swarm in a window, and starts it if it is not running.

  --dir FOLDER    where Swarm keeps everything; ~/.swarm if not given
  --home FOLDER   where to look for repositories; your home folder if not given
  --try           a new, empty Swarm that is gone when the window closes, with a bar
                  to go through the versions of the main screen
  --view 1..6     the version of the main screen to show
";

fn main() {
    let home = std::env::home_dir().unwrap_or_default();
    let mut place = state::Place { dir: home.join(".swarm"), home: None, trial: false };
    let mut view = home::View::Quiet;
    let mut args = std::env::args().skip(1);
    while let Some(a) = args.next() {
        let mut value = || args.next().map(PathBuf::from);
        match a.as_str() {
            "--dir" => place.dir = value().unwrap_or(place.dir),
            "--home" => place.home = value(),
            "--try" => (place.trial, place.dir) = (true, std::env::temp_dir().join("swarm-try")),
            "--view" => {
                let n = value().and_then(|v| v.to_str()?.parse::<usize>().ok()).unwrap_or(1);
                view = home::View::ALL[n.clamp(1, 6) - 1];
            }
            _ => {
                print!("{USAGE}");
                std::process::exit(2);
            }
        }
    }
    Application::new().run(move |cx| {
        use text_input::*;
        let field = Some("TextInput");
        cx.bind_keys([
            KeyBinding::new("secondary-n", app::New, Some("App")),
            KeyBinding::new("enter", app::Send, Some("Composer")),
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
        ]);
        let options = WindowOptions {
            window_bounds: Some(WindowBounds::Windowed(Bounds::centered(None, size(px(1180.), px(800.)), cx))),
            window_min_size: Some(size(px(900.), px(600.))),
            titlebar: Some(TitlebarOptions { title: Some("Swarm".into()), ..Default::default() }),
            app_id: Some("swarm".into()),
            ..Default::default()
        };
        cx.open_window(options, |window, cx| cx.new(|cx| app::App::new(place, view, window, cx))).expect("open the window");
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
