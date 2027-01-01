//! Opens a file with another program of this PC, and never runs it. So the system is not asked to "open" it: a desktop
//! can start a script, a .desktop file or a program for Windows then. The app decides itself what a file is, takes only
//! kinds that are shown, and starts the program that this PC has for that kind. All that is text goes to the one for text.
//! Nothing here knows about windows.

use std::fs::{self, DirBuilder, File, OpenOptions};
use std::io::{ErrorKind, Read, Write};
use std::os::unix::fs::{DirBuilderExt, OpenOptionsExt};
use std::os::unix::process::CommandExt;
use std::path::{Component, Path, PathBuf};
use std::process::{Command, Stdio};
use std::time::{Duration, SystemTime};

pub const TEXT: &str = "text/plain";
const FOLDER: &str = "inode/directory";
/// Copies are kept so long after they were made, in case a program still shows one.
const KEPT: Duration = Duration::from_secs(7 * 24 * 60 * 60);

/// What a file that is no plain text can be, by the end of its name. What is not here and no text is not opened. The first type for
/// which there is a program counts.
fn types(end: &str) -> &'static [&'static str] {
    match end {
        "pdf" => &["application/pdf"],
        "html" | "htm" => &["text/html"],
        "xhtml" => &["application/xhtml+xml", "text/html"],
        "md" | "markdown" => &["text/markdown", TEXT],
        "csv" => &["text/csv", TEXT],
        "txt" | "log" => &[TEXT],
        "png" => &["image/png"],
        "jpg" | "jpeg" => &["image/jpeg"],
        "gif" => &["image/gif"],
        "webp" => &["image/webp"],
        "bmp" => &["image/bmp"],
        "tif" | "tiff" => &["image/tiff"],
        "avif" => &["image/avif"],
        "heic" => &["image/heic"],
        "ico" => &["image/vnd.microsoft.icon"],
        "svg" => &["image/svg+xml", "text/html"],
        "mp3" => &["audio/mpeg"],
        "ogg" | "oga" => &["audio/ogg"],
        "opus" => &["audio/x-opus+ogg", "audio/ogg"],
        "wav" => &["audio/x-wav", "audio/wav"],
        "flac" => &["audio/flac"],
        "m4a" => &["audio/mp4"],
        "mp4" => &["video/mp4"],
        "webm" => &["video/webm"],
        "mkv" => &["video/x-matroska"],
        "mov" => &["video/quicktime"],
        "m4v" => &["video/x-m4v", "video/mp4"],
        "ogv" => &["video/ogg"],
        "avi" => &["video/x-msvideo"],
        "mpg" | "mpeg" => &["video/mpeg"],
        "wmv" => &["video/x-ms-wmv"],
        "odt" => &["application/vnd.oasis.opendocument.text"],
        "ods" => &["application/vnd.oasis.opendocument.spreadsheet"],
        "odp" => &["application/vnd.oasis.opendocument.presentation"],
        "docx" => &["application/vnd.openxmlformats-officedocument.wordprocessingml.document"],
        "xlsx" => &["application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"],
        "pptx" => &["application/vnd.openxmlformats-officedocument.presentationml.presentation"],
        "rtf" => &["application/rtf", "text/rtf"],
        "epub" => &["application/epub+zip"],
        "zip" => &["application/zip"],
        "tar" => &["application/x-tar"],
        "tgz" => &["application/x-compressed-tar"],
        "gz" => &["application/gzip"],
        _ => &[],
    }
}

/// The same by the name of a file; the first one says best what it is. Nothing if the name says nothing.
pub fn known(path: &str) -> &'static [&'static str] {
    types(&end(Path::new(path)))
}

/// What it is, or nothing if it is not certain that it is only shown.
fn kind(file: &Path) -> Result<&'static [&'static str], String> {
    let known = types(&end(file));
    if !known.is_empty() {
        return Ok(known);
    }
    let mut begin = vec![];
    // Not through a link, and a pipe must not hold this up.
    let f = OpenOptions::new().read(true).custom_flags(libc::O_NOFOLLOW | libc::O_NONBLOCK).open(file).map_err(|e| e.to_string())?;
    f.take(1 << 16).read_to_end(&mut begin).map_err(|e| e.to_string())?;
    // A letter can be cut in two at the end.
    let text = !begin.contains(&0) && std::str::from_utf8(&begin).err().is_none_or(|e| e.error_len().is_none());
    Ok(if text { &[TEXT] } else { &[] })
}

fn end(file: &Path) -> String {
    file.extension().map(|e| e.to_string_lossy().to_lowercase()).unwrap_or_default()
}

/// How a file was opened.
pub struct Opened {
    /// The name of the program.
    pub with: String,
    /// It got a copy, because it may not read the folder.
    pub copy: bool,
}

pub fn open(file: &Path) -> Result<Opened, String> {
    let types = kind(file)?;
    if types.is_empty() {
        return Err("This is not opened, because it is no text and of no kind that the app knows: opening it could run it. You find it in its folder.".into());
    }
    show(file, types)
}

/// Shows a folder in the file manager.
pub fn open_folder(dir: &Path) -> Result<Opened, String> {
    show(dir, &[FOLDER])
}

/// Shows what a folder is in, with it chosen there, so that it can be dragged elsewhere.
pub fn show_inside(dir: &Path) -> Result<(), String> {
    #[cfg(not(target_os = "macos"))]
    {
        // File managers of Linux know this over the bus. `gdbus` comes with GLib.
        let ask = ["call", "--session", "--timeout", "10", "--dest", "org.freedesktop.FileManager1", "--object-path", "/org/freedesktop/FileManager1", "--method", "org.freedesktop.FileManager1.ShowItems"];
        let address = desktop::address(&dir.to_string_lossy());
        let asked = Command::new("gdbus").args(ask).args([format!("['{address}']"), String::new()]).stdin(Stdio::null()).stdout(Stdio::null()).stderr(Stdio::null()).status();
        match asked {
            Ok(how) if how.success() => Ok(()),
            _ => open_folder(dir.parent().unwrap_or(dir)).map(|_| ()),
        }
    }
    #[cfg(target_os = "macos")]
    open_folder(dir).map(|_| ())
}

/// A file in the folder for files, as it is now. Links lead nowhere there, for Swarm too.
pub fn inside(folder: &str, path: &str) -> Result<PathBuf, String> {
    let (folder, path) = (Path::new(folder), Path::new(path));
    let gone = || format!("{} is not there any more.", path.display());
    if !folder.is_absolute() || !path.components().all(|c| matches!(c, Component::Normal(_))) {
        return Err("Swarm gave no proper place for this file.".into());
    }
    let full = folder.join(path);
    if !fs::symlink_metadata(&full).map_err(|_| gone())?.is_file() || full.canonicalize().map_err(|_| gone())? != folder.canonicalize().map_err(|_| gone())?.join(path) {
        return Err("This is a link or no ordinary file, so it is not opened.".into());
    }
    Ok(full)
}

/// The folder that a file is in, or was in: the next one above it that is still there.
pub fn folder_of(folder: &str, path: &str) -> PathBuf {
    let top = Path::new(folder);
    let mut at = top.to_path_buf();
    for part in Path::new(path).parent().into_iter().flat_map(Path::components) {
        let next = at.join(part);
        if !matches!(part, Component::Normal(_)) || !fs::symlink_metadata(&next).is_ok_and(|s| s.is_dir()) {
            break;
        }
        at = next;
    }
    at
}

/// A name for a copy, that says what it is a copy of: "plan (old version 3 of 5).md".
pub fn copy_name(path: &str, about: &str) -> String {
    let name = Path::new(path).file_name().map(|n| n.to_string_lossy().replace(|c: char| c.is_control() || c == '/', " ")).unwrap_or("file".into());
    let (stem, end) = name.rsplit_once('.').filter(|(s, e)| !s.is_empty() && e.len() <= 10).map_or((name.as_str(), String::new()), |(s, e)| (s, format!(".{e}")));
    // A name has at most 255 bytes.
    let mut most = stem.len().min(150);
    while !stem.is_char_boundary(most) {
        most -= 1;
    }
    let about: String = about.chars().filter(|c| !c.is_control() && *c != '/').take(60).collect();
    format!("{} ({about}){end}", &stem[..most])
}

/// Makes a copy that can only be read, in a folder that only this user can open. `at` tells copies apart. Older ones go.
pub fn copy(at: &str, name: &str, from: impl FnOnce(&mut File) -> Result<(), String>) -> Result<PathBuf, String> {
    copy_in(&cache("opened").ok_or("There is no home folder for the copy.")?, at, name, from)
}

/// A folder of the app for what can be made again.
pub fn cache(name: &str) -> Option<PathBuf> {
    let all = std::env::var_os("XDG_CACHE_HOME").map(PathBuf::from).filter(|d| d.is_absolute()).or_else(|| std::env::home_dir().map(|h| h.join(".cache")));
    Some(all?.join("swarm-app").join(name))
}

fn copy_in(all: &Path, at: &str, name: &str, from: impl FnOnce(&mut File) -> Result<(), String>) -> Result<PathBuf, String> {
    let wrong = |e: std::io::Error| format!("There could be no copy in {}: {e}", all.display());
    forget(all);
    let at: String = at.chars().map(|c| if c.is_ascii_alphanumeric() { c } else { '-' }).collect();
    let dir = all.join(at);
    DirBuilder::new().recursive(true).mode(0o700).create(&dir).map_err(wrong)?;
    let (draft, to) = (dir.join(format!(".{}-{:?}.new", std::process::id(), std::thread::current().id())), dir.join(name));
    let mut f = OpenOptions::new().write(true).create_new(true).mode(0o400).open(&draft).map_err(wrong)?;
    let done = from(&mut f).and_then(|()| f.flush().and_then(|()| fs::rename(&draft, &to)).map_err(wrong));
    if done.is_err() {
        let _ = fs::remove_file(&draft);
    }
    done.map(|()| to)
}

fn forget(all: &Path) {
    for old in fs::read_dir(all).into_iter().flatten().flatten() {
        let made = old.metadata().and_then(|m| m.modified());
        if made.is_ok_and(|m| SystemTime::now().duration_since(m).is_ok_and(|d| d > KEPT)) {
            let _ = fs::remove_dir_all(old.path());
        }
    }
}

/// Starts a program that goes on by itself, also when the app ends. What fails at once is said.
pub fn start(c: &mut Command, name: &str) -> Result<(), String> {
    let mut child = c.stdin(Stdio::null()).stdout(Stdio::null()).stderr(Stdio::null()).process_group(0).spawn().map_err(|e| format!("{name} could not be started: {e}"))?;
    for _ in 0..20 {
        match child.try_wait() {
            Ok(Some(how)) if !how.success() => return Err(format!("{name} could not open it.")),
            Ok(None) => std::thread::sleep(Duration::from_millis(50)),
            _ => return Ok(()),
        }
    }
    std::thread::spawn(move || child.wait());
    Ok(())
}

#[cfg(target_os = "macos")]
fn show(file: &Path, types: &[&str]) -> Result<Opened, String> {
    let mut c = Command::new("open");
    match types {
        // A folder can be a program there, so it is only shown in the one around it.
        [FOLDER] => c.arg("-R"),
        [.., TEXT] => c.arg("-t"),
        _ => &mut c,
    };
    start(c.arg(file), "Your Mac").map(|()| Opened { with: "its program".into(), copy: false })
}

#[cfg(not(target_os = "macos"))]
fn show(file: &Path, types: &[&str]) -> Result<Opened, String> {
    use desktop::Program;
    let what = match types {
        [FOLDER] => "folders".into(),
        [TEXT] => "text".into(),
        _ => format!(".{} files", end(file)),
    };
    let program = types.iter().find_map(|t| Program::shows(t)).ok_or(format!("This PC has no program for {what}, or none that is set for them."))?;
    let mut to = file.to_path_buf();
    let copy = program.cage.as_ref().filter(|_| types != [FOLDER]);
    if let Some(cage) = copy {
        let name = file.file_name().map(|n| n.to_string_lossy().into_owned()).unwrap_or_default();
        to = copy_in(&cage.join("swarm-opened"), &file.parent().unwrap_or(file).to_string_lossy(), &name, |f| {
            File::open(file).and_then(|mut from| std::io::copy(&mut from, f)).map(|_| ()).map_err(|e| e.to_string())
        })?;
    }
    let line = program.line(&to);
    let mut c = Command::new(&line[0]);
    if let Some(home) = std::env::home_dir() {
        c.current_dir(home);
    }
    start(c.args(&line[1..]), &program.name).map_err(|e| if copy.is_some() { format!("{e} It got a copy, because it may not read hidden folders.") } else { e })?;
    Ok(Opened { with: program.name, copy: copy.is_some() })
}

/// Which program shows what, as Linux desktops keep it: the lists `mimeapps.list` and `mimeinfo.cache`, and a `.desktop` file for
/// each program. See the specifications "Association between MIME types and applications" and "Desktop Entry".
#[cfg(not(target_os = "macos"))]
mod desktop {
    use super::*;

    pub struct Program {
        file: PathBuf,
        pub name: String,
        exec: Vec<String>,
        /// It is a snap that may not read hidden folders. This is the folder that it can read.
        pub cage: Option<PathBuf>,
    }

    fn dirs(own: &str, below: &str, all: &str, usual: &str) -> Vec<PathBuf> {
        let own = std::env::var_os(own).map(PathBuf::from).or_else(|| std::env::home_dir().map(|h| h.join(below)));
        let all = std::env::var(all).ok().filter(|v| !v.is_empty()).unwrap_or(usual.into());
        own.into_iter().chain(all.split(':').map(PathBuf::from)).filter(|d| d.is_absolute()).collect()
    }

    /// The value of a key in one part of such a file.
    fn value<'a>(text: &'a str, part: &str, key: &str) -> Option<&'a str> {
        let mut here = false;
        for l in text.lines().map(str::trim) {
            if let Some(name) = l.strip_prefix('[').and_then(|l| l.strip_suffix(']')) {
                here = name == part;
            } else if here && let Some((k, v)) = l.split_once('=') && k.trim() == key {
                return Some(v.trim());
            }
        }
        None
    }

    impl Program {
        /// The one that shows this type: what the person chose, then what the system names, then any.
        pub fn shows(kind: &str) -> Option<Program> {
            let apps: Vec<_> = dirs("XDG_DATA_HOME", ".local/share", "XDG_DATA_DIRS", "/usr/local/share:/usr/share").into_iter().map(|d| d.join("applications")).collect();
            let lists: Vec<_> = dirs("XDG_CONFIG_HOME", ".config", "XDG_CONFIG_DIRS", "/etc/xdg").into_iter().chain(apps.iter().cloned()).collect();
            let of: Vec<_> = std::env::var("XDG_CURRENT_DESKTOP").unwrap_or_default().to_lowercase().split(':').filter(|d| !d.is_empty()).map(|d| format!("{d}-mimeapps.list")).chain(["mimeapps.list".into()]).collect();
            let chosen: Vec<_> = lists.iter().flat_map(|d| of.iter().map(|n| d.join(n))).filter_map(|f| fs::read_to_string(f).ok()).collect();
            let known: Vec<_> = apps.iter().filter_map(|d| fs::read_to_string(d.join("mimeinfo.cache")).ok()).collect();
            let named = |texts: &[String], part: &str| -> Vec<String> { texts.iter().filter_map(|t| value(t, part, kind)).flat_map(|v| v.split(';')).filter(|id| !id.is_empty()).map(str::to_string).collect() };
            let removed = named(&chosen, "Removed Associations");
            let more = named(&chosen, "Added Associations").into_iter().chain(named(&known, "MIME Cache")).filter(|id| !removed.contains(id));
            named(&chosen, "Default Applications").into_iter().chain(more).find_map(|id| Program::read(&apps, &id))
        }

        fn read(apps: &[PathBuf], id: &str) -> Option<Program> {
            if id.contains('/') {
                return None;
            }
            // In a folder below, its name has a "-" for each "/".
            let file = apps.iter().find_map(|d| [id.to_string(), id.replacen('-', "/", 1)].into_iter().map(|n| d.join(n)).find(|f| f.is_file()))?;
            let text = fs::read_to_string(&file).ok()?;
            let get = |key| value(&text, "Desktop Entry", key);
            if get("Terminal") == Some("true") || get("Hidden") == Some("true") {
                return None; // nobody would see it
            }
            let exec = words(get("Exec")?);
            exec.first()?;
            let cage = get("X-SnapInstanceName").filter(|n| !n.contains('/')).filter(|n| {
                // Some may read all.
                fs::read_to_string(format!("/snap/{n}/current/meta/snap.yaml")).is_ok_and(|t| !t.lines().any(|l| l.trim() == "confinement: classic"))
            });
            let cage = cage.and_then(|n| Some(std::env::home_dir()?.join("snap").join(n).join("common")));
            Some(Program { name: get("Name").unwrap_or(id).into(), exec, cage, file })
        }

        /// The command that opens this.
        pub fn line(&self, to: &Path) -> Vec<String> {
            let path = to.to_string_lossy().into_owned();
            let (mut line, mut put) = (vec![], false);
            for word in &self.exec {
                let (mut out, mut rest, mut coded) = (String::new(), word.chars(), false);
                while let Some(c) = rest.next() {
                    if c != '%' {
                        out.push(c);
                        continue;
                    }
                    coded = true;
                    match rest.next() {
                        Some('f' | 'F') => (put, _) = (true, out.push_str(&path)),
                        Some('u' | 'U') => (put, _) = (true, out.push_str(&address(&path))),
                        Some('c') => out.push_str(&self.name),
                        Some('k') => out.push_str(&self.file.to_string_lossy()),
                        Some('%') => out.push('%'),
                        _ => {}
                    }
                }
                if !(coded && out.is_empty()) {
                    line.push(out);
                }
            }
            if !put {
                line.push(path);
            }
            line
        }
    }

    pub fn address(path: &str) -> String {
        let letter = |b: u8| if b.is_ascii_alphanumeric() || b"/-._~".contains(&b) { (b as char).to_string() } else { format!("%{b:02X}") };
        format!("file://{}", path.bytes().map(letter).collect::<String>())
    }

    /// The words of a command as such a file has it: with quotes, and "\" before a sign inside of them.
    fn words(line: &str) -> Vec<String> {
        let line = line.replace("\\s", " ").replace("\\\\", "\\");
        let (mut all, mut word, mut quoted) = (vec![], None::<String>, false);
        let mut rest = line.chars();
        while let Some(c) = rest.next() {
            match c {
                '"' => {
                    quoted = !quoted;
                    word.get_or_insert_default();
                }
                '\\' if quoted => word.get_or_insert_default().extend(rest.next()),
                ' ' | '\t' if !quoted => all.extend(word.take()),
                c => word.get_or_insert_default().push(c),
            }
        }
        all.extend(word);
        all
    }
}

/// Takes exactly so many bytes. If it is another number, the connection was cut or the file is another one.
pub fn take(from: impl Read, to: &mut impl Write, size: u64) -> Result<(), String> {
    match std::io::copy(&mut from.take(size.saturating_add(1)), to) {
        Ok(n) if n == size => Ok(()),
        Ok(_) => Err("Not all of it arrived. Try again.".into()),
        Err(e) if e.kind() == ErrorKind::StorageFull => Err("The disk of this PC is full.".into()),
        Err(e) => Err(format!("It did not arrive: {e}")),
    }
}
