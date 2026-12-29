//! Opens the person's own terminal program with `swarm run` in it, for a command that an AI gave them: see "Commands for the
//! person" in docs/api.md. Only a click on the block in given.rs leads here. Nothing here knows about windows.

use std::path::{Path, PathBuf};
use std::process::Command;

use crate::opening::start;
use crate::place::Place;

/// Where one is looked for if the person and the desktop chose none, or if that one does not start.
const COMMON: [&str; 17] = [
    "ptyxis", "kgx", "gnome-terminal", "konsole", "xfce4-terminal", "mate-terminal", "lxterminal", "qterminal", "tilix", "terminator", "ghostty", "kitty", "alacritty", "wezterm", "foot", "xterm", "urxvt",
];

/// What stands between the name of such a program and the command that it runs, with each word as its own.
fn before(name: &str) -> &'static [&'static str] {
    match name {
        "gnome-terminal" | "kgx" | "ptyxis" => &["--"],
        "xfce4-terminal" | "mate-terminal" | "terminator" => &["-x"],
        "wezterm" => &["start", "--"],
        "kitty" | "foot" | "xdg-terminal-exec" => &[],
        // Debian wants this of each that can be x-terminal-emulator.
        _ => &["-e"],
    }
}

/// Runs at the server. If ssh itself fails, the window stays until that was read; else `--stay` sees to it there.
const AFAR: &str = r#"ssh -t "$1" "$2"; [ $? -ne 255 ] || { printf '\nThe connection to %s did not work, or it broke. Press Enter to close this. ' "$1"; read -r _; }"#;

pub enum Wrong {
    /// There is no terminal program.
    Nowhere,
    /// Why it did not open.
    Failed(String),
}

/// The words of the command that runs this at its computer.
fn words(place: &Place, id: &str, stay: bool) -> Vec<String> {
    let stay = stay.then_some("--stay");
    let run = |program: &str, dir: Option<&str>| [program, "run"].into_iter().chain(stay).chain(dir.map(|d| ["--dir", d]).into_iter().flatten()).chain([id]).map(str::to_string).collect::<Vec<_>>();
    if place.server.is_some() {
        return run("~/.swarm/program", None);
    }
    let dir = std::path::absolute(&place.dir).unwrap_or(place.dir.clone());
    let usual = std::env::home_dir().is_some_and(|h| h.join(".swarm") == dir);
    run(&dir.join("program").to_string_lossy(), (!usual).then_some(&*dir.to_string_lossy()))
}

fn quoted(word: &str) -> String {
    let plain = !word.is_empty() && word.chars().all(|c| c.is_ascii_alphanumeric() || "/._-+@:=".contains(c));
    if plain { word.into() } else { format!("'{}'", word.replace('\'', r"'\''")) }
}

/// The line that a person types in a terminal of their own.
pub fn line(place: &Place, id: &str) -> String {
    let words = words(place, id, false);
    match &place.server {
        Some(name) => format!("ssh -t {} {}", quoted(name), quoted(&words.join(" "))),
        None => words.iter().map(|w| quoted(w)).collect::<Vec<_>>().join(" "),
    }
}

/// Opens a terminal in which this runs, and says which program that is. It takes up to a second for each that does not start.
pub fn open(place: &Place, id: &str) -> Result<String, Wrong> {
    // It comes from another computer, and goes to a shell.
    if id.is_empty() || !id.chars().all(|c| c.is_ascii_alphanumeric() || c == '-' || c == '_') {
        return Err(Wrong::Failed("Swarm gave no proper name for this command.".into()));
    }
    let run = words(place, id, true);
    let run = match &place.server {
        Some(name) => ["sh", "-c", AFAR, "sh", name, &run.join(" ")].map(str::to_string).to_vec(),
        None if !Path::new(&run[0]).exists() => return Err(Wrong::Failed(format!("{} is not there. Start Swarm again: it puts it there.", run[0]))),
        None => run,
    };
    let mut wrong = Wrong::Nowhere;
    for own in chosen().into_iter().chain(COMMON.map(str::to_string)) {
        let mut own = own.split_whitespace();
        let Some(program) = own.next().and_then(find) else { continue };
        let name = name(&program);
        // Behind the common name can be a script that knows only the common way.
        let known = program.file_name().and_then(|n| n.to_str()).unwrap_or_default();
        let mut c = Command::new(&program);
        c.args(own).args(before(known)).args(&run);
        if let Some(home) = std::env::home_dir() {
            c.current_dir(home);
        }
        match start(&mut c, &name) {
            Ok(()) => return Ok(name),
            Err(why) => wrong = Wrong::Failed(why),
        }
    }
    Err(wrong)
}

/// Those that the person or their desktop chose, the clearest choice first.
fn chosen() -> Vec<String> {
    let desktop = std::env::var("XDG_CURRENT_DESKTOP").unwrap_or_default().to_lowercase();
    let is = |name: &str| desktop.split(':').any(|d| d == name || d.strip_prefix("x-") == Some(name));
    let config = std::env::var_os("XDG_CONFIG_HOME").map(PathBuf::from).filter(|d| d.is_absolute()).or_else(|| std::env::home_dir().map(|h| h.join(".config"))).unwrap_or_default();
    // Without such a list that program takes any.
    let listed = [config.clone(), "/etc/xdg".into()].iter().any(|d| {
        std::fs::read_dir(d).into_iter().flatten().flatten().any(|f| f.file_name().to_string_lossy().ends_with("xdg-terminals.list"))
    });
    let read = |file: &str, key: &str| {
        let text = std::fs::read_to_string(config.join(file)).ok()?;
        text.lines().find_map(|l| Some(l.strip_prefix(key)?.trim_start().strip_prefix('=')?.trim().to_string()))
    };
    let asked = |schema: &str| {
        let out = Command::new("gsettings").args(["get", schema, "exec"]).output().ok().filter(|o| o.status.success())?;
        Some(String::from_utf8_lossy(&out.stdout).trim().trim_matches('\'').to_string())
    };
    let of_desktop = match () {
        _ if is("kde") => read("kdeglobals", "TerminalApplication").or(Some("konsole".into())),
        _ if is("xfce") => read("xfce4/helpers.rc", "TerminalEmulator").or(Some("xfce4-terminal".into())),
        _ if is("cinnamon") => asked("org.cinnamon.desktop.default-applications.terminal"),
        _ if is("mate") => asked("org.mate.applications-terminal"),
        _ if is("gnome") => asked("org.gnome.desktop.default-applications.terminal"),
        _ => None,
    };
    let any = || Some("xdg-terminal-exec".to_string());
    [std::env::var("TERMINAL").ok(), any().filter(|_| listed), of_desktop, any(), Some("x-terminal-emulator".into())].into_iter().flatten().collect()
}

fn find(program: &str) -> Option<PathBuf> {
    use std::os::unix::fs::PermissionsExt;
    let path = std::env::var_os("PATH").unwrap_or_default();
    let runs = |f: &PathBuf| f.is_absolute() && f.metadata().is_ok_and(|m| m.is_file() && m.permissions().mode() & 0o111 != 0);
    // A path of its own stays as it is.
    std::env::split_paths(&path).map(|d| d.join(program)).find(runs)
}

/// What to call it: behind a common name is the real one.
fn name(program: &Path) -> String {
    let real = program.canonicalize().unwrap_or(program.into());
    let name = real.file_name().map(|n| n.to_string_lossy().into_owned()).unwrap_or_default();
    name.trim_end_matches(".wrapper").into()
}
