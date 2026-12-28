//! The page with the files that agents and chats made, of all computers: finding them, their versions, and opening them
//! with another program. files.rs has what Swarm says of them, and opening.rs how they are opened.

use std::collections::BTreeMap;
use std::path::PathBuf;

use gpui::prelude::*;
use gpui::{AnyElement, ClipboardItem, Context, Div, Entity, Focusable, FontWeight, MouseButton, Stateful, Window, div, px};

use crate::app::App;
use crate::computers::{There, key};
use crate::files::{File, Maker, Version, Versions};
use crate::kit::*;
use crate::opening::{self, Opened};
use crate::remote::Line;
use crate::state::Swarm;
use crate::text_input::TextInput;
use crate::world::since;

/// So many are drawn before somebody asks for more.
const FEW: usize = 200;
/// The same for tags.
const FEW_TAGS: usize = 24;

/// What the person looks for on this page.
#[derive(Default)]
pub struct Finds {
    /// There once the page was open.
    field: Option<Entity<TextInput>>,
    /// A file has to have all of them.
    tags: Vec<String>,
    deleted: bool,
    more: usize,
    all_tags: bool,
    /// What came of the last click, and below which file it stands.
    said: Option<Said>,
    clicks: usize,
    copied: bool,
}

struct Said {
    /// Which click it is about.
    nth: usize,
    of: String,
    text: String,
    bad: bool,
}

impl File {
    pub fn name(&self) -> &str {
        self.path.rsplit('/').next().unwrap_or(&self.path)
    }

    /// The folder in the one for files, or nothing.
    pub fn folder(&self) -> &str {
        self.path.rsplit_once('/').map_or("", |(f, _)| f)
    }
}

impl Maker {
    fn named(&self) -> String {
        match (self.kind.as_str(), self.title.is_empty()) {
            ("companion", true) => "your companion".into(),
            ("companion", false) => self.title.clone(),
            ("task", false) => format!("the agent “{}”", self.title),
            ("task", true) => "an agent".into(),
            (_, false) => format!("the thread “{}”", self.title),
            ("chat", true) => "a new thread".into(),
            _ => "an agent or thread that is gone".into(),
        }
    }
}

impl Version {
    /// Who made it, or deleted the file. What is not certain is never said as if it were.
    pub fn who(&self) -> String {
        let sure = |by: &Maker| if self.deleted { format!("Deleted by {}", by.named()) } else { format!("By {}", by.named()) };
        if let Some(by) = &self.by {
            return sure(by);
        }
        let mut can: Vec<_> = self.maybe.iter().map(Maker::named).collect();
        can.dedup();
        let perhaps = match can.len() {
            0 => "not known by whom".to_string(),
            1..=3 => format!("perhaps by {}", can.join(" or ")),
            n => format!("perhaps by {} or {} others", can[..2].join(", "), n - 2),
        };
        if self.deleted { format!("Deleted, {perhaps}") } else { perhaps[..1].to_uppercase() + &perhaps[1..] }
    }
}

pub(super) fn much(bytes: u64) -> String {
    let b = bytes as f64;
    match bytes {
        1 => "1 byte".into(),
        0..1000 => format!("{bytes} bytes"),
        1000..1_000_000 => format!("{:.1} KB", b / 1e3),
        1_000_000..1_000_000_000 => format!("{:.1} MB", b / 1e6),
        _ => format!("{:.1} GB", b / 1e9),
    }
}

impl App {
    /// The page opens.
    pub fn begin_finding(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let colors = self.theme.input();
        let field = self.finds.field.get_or_insert_with(|| {
            let field = cx.new(|cx| TextInput::new("Find by a part of the name", colors, cx).one_line());
            cx.observe(&field, |_, _, cx| cx.notify()).detach();
            field
        });
        field.update(cx, |f, _| f.set_colors(colors));
        window.focus(&field.focus_handle(cx));
        (self.finds.said, self.finds.more, self.finds.copied) = (None, 0, false);
    }

    /// Why files of this computer are not there, or can be wrong. True if something is wrong, and not only still to come.
    fn files_trouble(&self, on: &Entity<Swarm>, cx: &Context<Self>) -> Option<(String, bool)> {
        let s = on.read(cx);
        let (f, name) = (&s.files, self.all.there(on, cx));
        let stay = if f.all.is_empty() { "Its files are not known now." } else { "Its files are shown as they were last." };
        let trouble = s.trouble();
        Some(match () {
            _ if s.example.is_some() => ("This is an example, and there are no files in it.".into(), false),
            _ if s.line == Line::Off && f.all.is_empty() => (format!("No Swarm runs on {name}, so files that are there are not shown."), false),
            _ if trouble.is_some() => (format!("{}: {} {stay}", self.all.name(on, cx), trouble.unwrap_or_default()), true),
            _ if !s.is_up() => (format!("Connecting to {name}… {stay}"), false),
            _ if f.old => (format!("The Swarm on {name} is too old for files. They show up here once it is updated."), true),
            _ if !f.failed.is_empty() => (format!("The files on {name} could not be read, and that is tried again: {} {stay}", f.failed), true),
            _ if !f.read => (format!("Reading the files on {name}…"), false),
            _ if !f.wrong.is_empty() => (format!("On {name} some changes are not kept now: {}", f.wrong), true),
            _ => return None,
        })
    }

    pub fn files_page(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let on_all = self.all.with_files(cx);
        let words: Vec<String> = self.finds.field.as_ref().map(|f| f.read(cx).text().to_lowercase().split_whitespace().map(str::to_string).collect()).unwrap_or_default();
        let mut tags: BTreeMap<&str, usize> = BTreeMap::new();
        let mut list: There<&File> = vec![];
        let (mut deleted, mut any) = (0, false);
        for on in &on_all {
            let s = on.read(cx);
            if s.example.is_some() {
                continue;
            }
            for f in &s.files.all {
                any = true;
                if self.finds.deleted || !f.now.deleted {
                    f.tags.iter().for_each(|g| *tags.entry(g).or_default() += 1);
                }
                let path = f.path.to_lowercase();
                if !words.iter().all(|w| path.contains(w)) || !self.finds.tags.iter().all(|g| f.tags.contains(g)) {
                    continue;
                }
                deleted += f.now.deleted as usize;
                if self.finds.deleted || !f.now.deleted {
                    list.push((on, f));
                }
            }
        }
        list.sort_by(|(_, a), (_, b)| b.now.when().cmp(&a.now.when()).then_with(|| a.path.cmp(&b.path)));
        let (found, most) = (list.len(), FEW + self.finds.more);
        let looks = !words.is_empty() || !self.finds.tags.is_empty();
        let all_read = on_all.iter().all(|on| on.read(cx).files.read);
        // Those that do not answer have a line of their own.
        let some_read = on_all.iter().any(|on| on.read(cx).files.read) && !on_all.iter().any(|on| on.read(cx).is_up() && !on.read(cx).files.read && !on.read(cx).files.old);
        let nothing = match () {
            _ if found > 0 => None,
            _ if looks && any && deleted > 0 => Some("No file that is there now fits, but a deleted one does."),
            _ if looks && any => Some("No file fits."),
            _ if any && deleted > 0 => Some("All files were deleted. Their versions are still there."),
            _ if all_read => Some("No files yet. Agents and chats put here what is to last, such as a report or a plan: just ask one for it. You can put files into the folder yourself too."),
            _ if some_read => Some("There are no files on the computers that answer."),
            _ => None,
        };
        let rows: Vec<_> = list.into_iter().take(most).enumerate().map(|(i, (on, f))| self.file_row(i, on, f, cx)).collect();
        let trouble = on_all.iter().filter_map(|on| self.files_trouble(on, cx)).map(|(text, bad)| small_words(&t, text).when(bad, |d| d.text_color(t.err)));
        let places = on_all.iter().filter(|on| !on.read(cx).files.folder.is_empty() && on.read(cx).example.is_none()).map(|on| self.files_place(on, cx));
        let field = self.finds.field.clone().map(|f| row().flex_1().min_w(px(180.)).px(px(12.)).py(px(7.)).rounded(t.round(8.)).bg(t.card).border_1().border_color(t.strong).overflow_hidden().text_size(px(14.)).child(f.clone()).on_mouse_down(MouseButton::Left, move |_, window, cx| {
            // Also beside the words, where the page would take the keys.
            window.focus(&f.focus_handle(cx));
            window.prevent_default();
        }));
        let gone = (deleted > 0 || self.finds.deleted).then(|| {
            let on = self.finds.deleted;
            row().id("deleted-files").flex_none().gap(px(8.)).cursor_pointer().child(tick(&t, on)).child(small(&t, if deleted > 0 { format!("Deleted ones too ({deleted})") } else { "Deleted ones too".into() })).on_click(cx.listener(|a, _, _, cx| {
                a.finds.deleted = !a.finds.deleted;
                cx.notify();
            }))
        });
        let page = col()
            .w_full()
            .min_w_0()
            .max_w(px(840.))
            .gap(px(14.))
            .child(small_words(&t, "What agents and chats made to last. A click opens a file with a program of this PC, and never runs it. Every change is kept as a version."))
            .child(col().gap(px(4.)).children(places))
            .children(trouble)
            .child(row().flex_wrap().gap(px(14.)).children(field).children(gone))
            .children(self.file_tags(tags, cx))
            .children(nothing.map(|n| body(&t, n)))
            .when(!rows.is_empty(), |d| d.child(panel(&t).children(rows)))
            .when(found > most, |d| {
                d.child(row().gap(px(10.)).child(small(&t, format!("{most} of {found} files"))).child(chip(&t, "more-files", "Show more").on_click(cx.listener(|a, _, _, cx| {
                    a.finds.more = a.finds.more * 2 + FEW;
                    cx.notify();
                }))))
            });
        div().id("files-page").size_full().overflow_y_scroll().track_scroll(&self.scroll).child(row().justify_center().px(px(28.)).py(px(24.)).child(page)).into_any_element()
    }

    /// The tags to choose from: the chosen ones, then those that most files have.
    fn file_tags(&self, tags: BTreeMap<&str, usize>, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let chosen = &self.finds.tags;
        let mut all: Vec<(String, usize)> = tags.into_iter().map(|(g, n)| (g.to_string(), n)).collect();
        all.extend(chosen.iter().filter(|c| all.iter().all(|(g, _)| g != *c)).map(|c| (c.clone(), 0)).collect::<Vec<_>>());
        all.sort_by_key(|(g, n)| (!chosen.contains(g), std::cmp::Reverse(*n)));
        let more = all.len().saturating_sub(FEW_TAGS);
        let few = if self.finds.all_tags { all.len() } else { FEW_TAGS };
        let chips = all.iter().take(few).map(|(g, n)| {
            let on = chosen.contains(g);
            self.tag_chip("tag", g, format!("{g}  {n}"), cx).when(on, |d| d.bg(t.accent).border_color(t.accent).text_color(t.on_accent))
        });
        let rest = (more > 0).then(|| {
            link(&t, "all-tags", if self.finds.all_tags { "Fewer tags".to_string() } else { format!("{more} more tags") }).on_click(cx.listener(|a, _, _, cx| {
                a.finds.all_tags = !a.finds.all_tags;
                cx.notify();
            }))
        });
        (!all.is_empty()).then(|| row().flex_wrap().gap(px(6.)).children(chips).children(rest))
    }

    /// A click shows only files with this tag, or also others again.
    fn tag_chip(&self, place: &str, tag: &str, label: String, cx: &Context<Self>) -> Stateful<Div> {
        let to = tag.to_string();
        chip(&self.theme, gpui::ElementId::Name(format!("{place}-{tag}").into()), label).px(px(7.)).py(px(0.)).line_height(px(20.)).on_click(cx.listener(move |a, _, _, cx| {
            cx.stop_propagation(); // the row opens the file
            let tags = &mut a.finds.tags;
            match tags.iter().position(|g| *g == to) {
                Some(i) => drop(tags.remove(i)),
                None => tags.push(to.clone()),
            }
            a.finds.more = 0;
            cx.notify();
        }))
    }

    /// Where the files of a computer are.
    fn files_place(&self, on: &Entity<Swarm>, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let (s, here) = (on.read(cx), on == self.all.here());
        let of = key(on, "folder");
        let folder = s.files.folder.clone();
        let shown = if here { s.tidy(&folder) } else { folder.clone() };
        let place = row().gap(px(10.)).child(small_words(&t, format!("The files on {} are in {shown}", self.all.there(on, cx))).flex_1().min_w_0());
        let place = place.when(here, |d| d.child(chip(&t, "files-folder", "Open the folder").on_click(cx.listener(move |a, _, _, cx| a.show_folder(of.clone(), PathBuf::from(&folder), cx)))));
        col().gap(px(4.)).child(place).children(self.said_of(&key(on, "folder")))
    }

    pub(super) fn said_of(&self, of: &str) -> Option<Div> {
        let t = self.theme;
        self.finds.said.as_ref().filter(|s| s.of == of).map(|s| small_words(&t, s.text.clone()).text_color(if s.bad { t.err } else { t.text }))
    }

    fn file_row(&self, i: usize, on: &Entity<Swarm>, f: &File, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = on.read(cx);
        let (of, here) = (key(on, &f.id), on == self.all.here());
        let open = s.files.versions.id == f.id;
        let gone = f.now.deleted;
        let mut about = vec![];
        if !f.folder().is_empty() {
            about.push(format!("in {}", f.folder()));
        }
        if !gone {
            about.push(much(f.now.size));
        }
        about.push(f.now.who());
        // Also while no other computer answers, so not as the names in other lists.
        let computer = (!here).then(|| small(&t, format!("on {}", self.all.name(on, cx))).flex_none().max_w(px(160.)).truncate());
        let (to, file) = (on.clone(), f.clone());
        let head = col()
            .id(("file", i))
            .flex_1()
            .min_w_0()
            .cursor_pointer()
            .child(row().gap(px(10.)).child(cut(14.5, f.name().to_string()).font_weight(FontWeight::BOLD).when(gone, |d| d.text_color(t.muted).line_through())).children(computer).child(small(&t, ago(f.now.when())).flex_none()))
            .child(div().flex().min_w_0().text_color(t.muted).child(cut(13., about.join(" · "))))
            .when(!f.tags.is_empty(), |d| d.child(row().flex_wrap().gap(px(5.)).pt(px(4.)).children(f.tags.iter().map(|g| self.tag_chip(&format!("tag-{i}"), g, g.clone(), cx)))))
            .on_click(cx.listener(move |a, _, _, cx| {
                // Of a deleted one there is only what it was before.
                if file.now.deleted { to.update(cx, |s, cx| s.show_versions(&file.id, cx)) } else { a.open_file(&to, &file, &file.now, cx) }
            }));
        let (to, id) = (on.clone(), f.id.clone());
        let versions = chip(&t, ("versions", i), if open { "Hide versions".to_string() } else { count(f.now.n as usize, "version") }).on_click(cx.listener(move |a, _, _, cx| {
            a.finds.copied = false;
            to.update(cx, |s, cx| s.show_versions(&id, cx))
        }));
        col()
            .when(i > 0, |d| d.border_t_1().border_color(t.line))
            .child(row().px(px(16.)).py(px(11.)).gap(px(14.)).when(!s.is_up() && !here, |d| d.opacity(0.55)).child(head).child(versions))
            .children(self.said_of(&of).map(|d| d.px(px(16.)).pb(px(11.))))
            .when(open, |d| d.child(self.file_versions(on, f, cx).px(px(16.)).pb(px(14.))))
    }

    /// Where the file is, and how it was before.
    fn file_versions(&self, on: &Entity<Swarm>, f: &File, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = on.read(cx);
        let (v, here) = (&s.files.versions, on == self.all.here());
        let full = format!("{}/{}", s.files.folder.trim_end_matches('/'), f.path);
        let shown = if here { s.tidy(&full) } else { full.clone() };
        let (of, folder, path) = (key(on, &f.id), s.files.folder.clone(), f.path.clone());
        let place = row()
            .gap(px(10.))
            .child(small_words(&t, format!("{} {}: {shown}", if f.now.deleted { "It was on" } else { "On" }, self.all.there(on, cx))).flex_1().min_w_0())
            .map(|d| match here {
                true => d.child(chip(&t, "file-folder", "Open its folder").on_click(cx.listener(move |a, _, _, cx| a.show_folder(of.clone(), opening::folder_of(&folder, &path), cx)))),
                false => d.child(chip(&t, "file-place", if self.finds.copied { "Copied" } else { "Copy the path" }).on_click(cx.listener(move |a, _, _, cx| {
                    cx.write_to_clipboard(ClipboardItem::new_string(full.clone()));
                    a.finds.copied = true;
                    cx.notify();
                }))),
            });
        let lines = v.list.iter().map(|x| {
            let now = x.n == f.now.n;
            let state = match () {
                _ if x.deleted => "Deleted",
                _ if now => "As it is now",
                _ => "Old",
            };
            let about = if x.deleted { x.who() } else { format!("{} · {}", much(x.size), x.who()) };
            let (to, file, version) = (on.clone(), f.clone(), x.clone());
            let open = (!x.deleted).then(|| {
                chip(&t, ("version", x.n as usize), if now { "Open" } else { "Open old version" }).on_click(cx.listener(move |a, _, _, cx| a.open_file(&to, &file, &version, cx)))
            });
            row()
                .gap(px(12.))
                .min_h(px(30.))
                .child(small(&t, format!("Version {}", x.n)).flex_none().w(px(84.)).text_color(t.text))
                .child(small(&t, state).flex_none().w(px(84.)).when(now && !x.deleted, |d| d.text_color(t.ok)))
                .child(small(&t, since(x.when())).flex_none().w(px(92.)))
                .child(cut(13., about).text_color(t.muted))
                .children(open)
        });
        col().gap(px(5.)).child(place).children(lines.collect::<Vec<_>>()).children(self.versions_end(on, v, false, cx))
    }

    /// Below the versions of a file: what has to be said about them, and the older ones. `beside` is for the file beside a thread.
    pub(super) fn versions_end(&self, on: &Entity<Swarm>, v: &Versions, beside: bool, cx: &Context<Self>) -> Vec<Div> {
        let t = self.theme;
        let mut all = vec![];
        if v.list.iter().any(|x| x.by.is_none() && !x.maybe.is_empty()) {
            all.push(small_words(&t, "“Perhaps” is only that an agent had a command running that names the folder. It can also have been you or somebody else."));
        }
        let aside: Vec<_> = v.list.iter().filter(|x| x.aside > 0).map(|x| format!("{} in version {}", x.aside, x.n)).collect();
        if !aside.is_empty() {
            all.push(small_words(&t, format!("An agent changed it again in the same turn, but these states can have been yours too, so Swarm keeps them: {}. docs/files.md says how to get them.", aside.join(", "))));
        }
        if v.reading && v.list.is_empty() {
            all.push(small(&t, "Reading its versions…"));
        }
        if !v.failed.is_empty() {
            all.push(small_words(&t, format!("Its versions could not be read: {}", v.failed)).text_color(t.err));
        }
        if v.has_more() || !v.failed.is_empty() {
            let on = on.clone();
            all.push(row().child(chip(&t, "older-versions", if v.has_more() { "Older versions" } else { "Try again" }).on_click(cx.listener(move |_, _, _, cx| {
                on.update(cx, |s, cx| if beside { s.versions_beside(true, cx) } else { s.read_versions(true, cx) });
                cx.notify();
            }))));
        }
        all
    }

    fn say_of(&mut self, of: String, text: impl Into<String>, bad: bool, cx: &mut Context<Self>) {
        self.finds.clicks += 1;
        self.finds.said = Some(Said { nth: self.finds.clicks, of, text: text.into(), bad });
        cx.notify();
    }

    /// Opens a version with another program. The file itself only if it is that version and on this PC; everything else is a copy
    /// that says in its name what it is, and that can only be read.
    pub(super) fn open_file(&mut self, on: &Entity<Swarm>, f: &File, v: &Version, cx: &mut Context<Self>) {
        let here = on == self.all.here();
        let there = self.all.name(on, cx);
        let s = on.read(cx);
        let of = key(on, &f.id);
        let now = v.n == f.now.n;
        let about = match () {
            _ if now => format!("copy from {there}"),
            _ if f.now.deleted => format!("deleted, version {}", v.n),
            _ => format!("old version {} of {}", v.n, f.now.n),
        };
        let about = if here || now { about } else { format!("{about} from {there}") };
        let (api, up, folder) = (s.api(), s.is_up(), s.files.folder.clone());
        if !(here && now) && (api.is_none() || !up) {
            return self.say_of(of, format!("There is no answer from {}, so this cannot be opened now.", self.all.there(on, cx)), true, cx);
        }
        self.say_of(of.clone(), if here { "Opening…".to_string() } else { format!("Getting it from {there}…") }, false, cx);
        let (file, v) = (f.clone(), v.clone());
        let (n, name) = (v.n, about.clone());
        let work = move || {
            if here && now {
                return opening::open(&opening::inside(&folder, &file.path)?);
            }
            let api = api.ok_or("There is no way to it now.")?;
            let copy = opening::copy(&format!("{there}-{}-{n}-{:.12}", file.id, v.hash), &opening::copy_name(&file.path, &name), |to| api.content(&file.id, &v, to))?;
            opening::open(&copy)
        };
        let computer = self.all.there(on, cx);
        let deleted = f.now.deleted;
        self.opens(of, work, move |o| match () {
            _ if here && now && !o.copy => format!("Opened with {}.", o.with),
            _ if here && now => format!("Opened with {}, which may not read the folder. So it has a copy that can only be read: to change the file, open it in its folder.", o.with),
            _ if deleted => format!("Opened version {n} of the deleted file with {}. It is a copy that can only be read.", o.with),
            _ if !now => format!("Opened with {}: this is the old version {n}, not the file as it is now. It is a copy that can only be read.", o.with),
            _ => format!("Opened with {}. It is a copy that can only be read: the file itself is on {computer}.", o.with),
        }, cx);
    }

    fn show_folder(&mut self, of: String, dir: PathBuf, cx: &mut Context<Self>) {
        self.say_of(of.clone(), "Opening the folder…", false, cx);
        let to = dir.display().to_string();
        self.opens(of, move || opening::open_folder(&dir).map_err(|e| format!("{e} The folder is {}", dir.display())), move |_| format!("Opened {to}"), cx);
    }

    /// Does this away from the window, and then says what came of it.
    fn opens(&mut self, of: String, work: impl FnOnce() -> Result<Opened, String> + Send + 'static, say: impl FnOnce(Opened) -> String + 'static, cx: &mut Context<Self>) {
        let nth = self.finds.clicks;
        let (done, got) = futures::channel::oneshot::channel();
        std::thread::spawn(move || done.send(work()));
        cx.spawn(async move |this, cx| {
            let Ok(got) = got.await else { return };
            let _ = this.update(cx, |a, cx| {
                // Something else was clicked since.
                if a.finds.said.as_ref().is_some_and(|s| s.nth == nth) {
                    match got {
                        Ok(o) => a.say_of(of, say(o), false, cx),
                        Err(why) => a.say_of(of, why, true, cx),
                    }
                }
            });
        })
        .detach();
    }
}
