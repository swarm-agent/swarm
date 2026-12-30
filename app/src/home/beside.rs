//! The files of what is open: a short list above its agents, and one of them in place of both, as wide as one reads.
//! beside.rs has what Swarm says of them, and files.rs the page with all files.

use std::sync::Arc;

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, Entity, FocusHandle, Focusable, FontWeight, ObjectFit, RenderImage, ScrollHandle, SharedString, Stateful, Window, div, img, px};

use super::Page;
use super::computers::Menu;
use super::files::much;
use super::parts::{Tip, heading};
use super::sides::Side;
use crate::app::App;
use crate::beside::{Beside, Drawn, What};
use crate::computers::key;
use crate::files::{File, Version};
use crate::kit::*;
use crate::page::{self, Colors};
use crate::reading::Reading;
use crate::state::Swarm;
use crate::world::since;

/// So many files are in the list before somebody asks for all.
const FEW: usize = 4;
/// Room between a file and the edges.
const ROOM: f32 = 18.;

/// The file that is shown, in the window.
pub struct Reader {
    /// There is one that belongs to what is open, and it is not folded away.
    pub shown: bool,
    /// There is one, but it is.
    pub folded: bool,
    /// The window has no room beside the middle for the threads, or for the agents and a file, so they are folded away meanwhile.
    pub lacks: [bool; 2],
    /// The one of them that the person opened over the middle.
    pub over: Option<Side>,
    /// How far the agents and the list of files are scrolled, also while they are folded away.
    pub agents: ScrollHandle,
    made: ScrollHandle,
    /// There is no room for the threads beside it, so they are folded away meanwhile.
    pub tight: bool,
    /// How wide and how high the window is.
    pub window: f32,
    pub high: f32,
    /// Which version of which file, and where in it the person reads.
    of: (String, Option<i64>),
    pub reading: Reading,
    focus: FocusHandle,
    /// The picture that the window keeps.
    picture: Option<Arc<RenderImage>>,
    /// The web page or video that is in sight, and what it is drawn from. Its Chrome ends with it.
    pub page: Option<(Drawn, Entity<page::Page>)>,
    all: bool,
    versions: bool,
}

impl Reader {
    pub fn new(focus: FocusHandle) -> Reader {
        Reader { shown: false, folded: false, lacks: [false; 2], over: None, agents: ScrollHandle::new(), made: ScrollHandle::new(), tight: false, window: 0., high: 0., of: Default::default(), reading: Reading::of_file(), focus, picture: None, page: None, all: false, versions: false }
    }
}

impl App {
    /// For each frame, before anything is laid out.
    pub(super) fn look_beside(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        (self.reader.window, self.reader.high) = (window.viewport_size().width.into(), window.viewport_size().height.into());
        self.reader.lacks[Side::Threads as usize] = self.lacks(Side::Threads, false);
        let has_file = self.page == Page::Thread && self.file_open(cx).is_some();
        self.reader.lacks[Side::Agents as usize] = self.lacks(Side::Agents, has_file);
        let (lacks, page) = (self.reader.lacks, self.page);
        self.reader.over.take_if(|side| !lacks[*side as usize] || *side == Side::Agents && page != Page::Thread);
        let (lacks, over) = (lacks[Side::Agents as usize], self.reader.over == Some(Side::Agents));
        let open = self.file_open(cx).filter(|_| self.page == Page::Thread);
        let b = open.map(|(_, b)| b);
        let shown = b.is_some_and(|b| if lacks { over } else { !b.folded });
        let folded = b.is_some() && !shown;
        let of = open.map(|(on, b)| (key(on, &b.file.id), b.old.as_ref().map(|v| v.n)));
        let picture = b.and_then(|b| if let What::Picture(p) = &b.what { Some(p.image.clone()) } else { None });
        // A page that is folded only for lack of room keeps what was typed into it. A video would be heard.
        let drawn = b.filter(|b| shown || !b.folded && matches!(b.what, What::Page(_))).and_then(|b| b.what.drawn());
        let r = &mut self.reader;
        let other = of.as_ref().is_some_and(|of| r.of != *of);
        (r.shown, r.folded) = (shown, folded);
        if let Some(of) = of.filter(|of| r.of != *of) {
            r.versions &= r.of.0 == of.0;
            (r.of, r.reading) = (of, Reading::of_file());
        }
        if r.picture.as_ref().map(|p| p.id) != picture.as_ref().map(|p| p.id)
            && let Some(old) = std::mem::replace(&mut r.picture, picture)
        {
            cx.drop_image(old, Some(window));
        }
        self.reader.tight = shown && !lacks && self.lacks_room();
        self.keep_page(drawn, other, window, cx);
        let on_name = matches!(&self.menu, Menu::Add(name) if name.focus_handle(cx).is_focused(window));
        let on_page = self.reader.page.as_ref().is_some_and(|(_, page)| page.focus_handle(cx).is_focused(window));
        if self.page == Page::Thread && !self.is_open(Side::Agents) && (on_name || on_page || self.reader.focus.is_focused(window)) {
            // It folded for lack of room, and no key of the app would work.
            window.focus(&self.input.focus_handle(cx));
        }
    }

    /// Each version of each file gets a view of its own, so what is seen always belongs to what stands above it.
    fn keep_page(&mut self, drawn: Option<Drawn>, other: bool, window: &mut Window, cx: &mut Context<Self>) {
        if (other || drawn.is_none())
            && let Some((_, old)) = self.reader.page.take()
            && old.focus_handle(cx).is_focused(window)
        {
            // Without it no key of the app would work.
            window.focus(&self.input.focus_handle(cx));
        }
        let Some(drawn) = drawn else { return };
        let t = self.theme;
        let colors = Colors { ground: t.panel, text: t.text, faint: t.muted, card: t.card, line: t.strong, hover: t.pick };
        match &mut self.reader.page {
            Some((was, page)) => page.update(cx, |p, cx| {
                p.on(colors, cx);
                if !was.is(&drawn) {
                    p.show(drawn.site(), cx);
                    *was = drawn;
                }
            }),
            none => {
                let site = drawn.site();
                *none = Some((drawn, cx.new(|cx| page::Page::new(site, colors, window, cx))));
            }
        }
    }

    /// What a file is shown beside now. The companion that nobody spoke with yet is no conversation, but has a place too.
    fn beside_what(&self, cx: &gpui::App) -> String {
        key(&self.swarm, if self.companion.awaited { "companion" } else { &self.swarm.read(cx).open })
    }

    /// The file that is shown beside what is open, and the computer that has it: of a question that can be another one.
    pub fn file_open<'a>(&'a self, cx: &'a gpui::App) -> Option<(&'a Entity<Swarm>, &'a Beside)> {
        if self.swarm.read(cx).example.is_some() {
            return None;
        }
        let of = self.beside_what(cx);
        self.all.iter().find_map(|on| on.read(cx).beside.as_ref().filter(|b| b.of == of).map(|b| (on, b)))
    }

    /// Does something where the file is that is shown.
    pub fn with_file(&self, cx: &mut Context<Self>, act: impl FnOnce(&mut Swarm, &mut Context<Swarm>)) {
        if let Some(on) = self.file_open(cx).map(|(on, _)| on.clone()) {
            on.update(cx, act);
        }
    }

    /// Shows a file of this computer beside what is open, in place of the one that was there.
    pub fn show_file(&mut self, on: &Entity<Swarm>, f: &File, cx: &mut Context<Self>) {
        self.with_file(cx, |s, cx| s.close_beside(cx));
        let of = self.beside_what(cx);
        on.update(cx, |s, cx| s.show_beside(f, of, cx));
        self.reader.over = Some(Side::Agents); // only where there is no room beside
        cx.notify();
    }

    /// Escape. What a page has open on top goes first.
    pub fn leave_file(&mut self, cx: &mut Context<Self>) {
        if !self.reader.page.as_ref().is_some_and(|(_, page)| page.update(cx, |p, cx| p.escapes(cx))) {
            self.close_file(cx);
        }
    }

    pub fn close_file(&mut self, cx: &mut Context<Self>) {
        self.with_file(cx, |s, cx| s.close_beside(cx));
        self.reader.over = None;
        cx.notify();
    }

    /// Instead of the word that a panel is folded: how many files there are.
    pub(super) fn files_small(&self, cx: &Context<Self>) -> Option<Stateful<Div>> {
        let t = self.theme;
        let n = self.swarm.read(cx).made.files().count();
        let label = if n == 1 { "file" } else { "files" };
        (n > 0).then(|| {
            col().id("made-small").items_center().px(px(4.)).py(px(3.)).rounded(t.round(7.)).cursor_pointer().hover(move |s| s.bg(t.hover)).child(small(&t, n.to_string()).text_color(t.text)).child(small(&t, label).text_size(px(11.)).line_height(px(13.)))
                .tooltip(self.tip("Show what was made here"))
                .on_click(cx.listener(|a, _, _, cx| a.fold_side(Side::Agents, cx)))
        })
    }

    /// Above the agents: what was made in what is open.
    pub(super) fn made(&self, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let s = self.swarm.read(cx);
        if s.example.is_some() || s.open.is_empty() {
            return None;
        }
        let there = self.all.there(&self.swarm, cx);
        let files: Vec<_> = s.made.files().collect();
        let said = match () {
            _ if s.made.old => Some((format!("The Swarm on {there} is too old to show the files of a thread here."), false)),
            _ if !s.is_up() && files.is_empty() => Some((format!("There is no answer from {there}, so files that were made here are not known now."), false)),
            _ if s.is_up() && !s.made.failed.is_empty() => Some((format!("The files that were made here could not be read: {}", s.made.failed), true)),
            _ => None,
        };
        if files.is_empty() && said.is_none() {
            return None;
        }
        let (n, all) = (files.len(), self.reader.all);
        let more = (n > FEW).then(|| {
            link(&t, "made-more", if all { "Fewer".to_string() } else { format!("All {n}") }).py(px(1.)).on_click(cx.listener(|a, _, _, cx| {
                a.reader.all = !a.reader.all;
                cx.notify();
            }))
        });
        let rows = files.into_iter().take(if all { n } else { FEW }).enumerate().map(|(i, f)| {
            let perhaps = f.its.as_ref().is_some_and(|i| i.by.is_empty());
            let mut tip: Vec<SharedString> = vec![f.path.clone().into(), format!("{}, {}", f.now.who(), since(f.now.when())).into()];
            tip.extend(perhaps.then(|| "It is not certain that it was made here".into()));
            let file = f.clone();
            row()
                .id(("made", i))
                // In numbers, or it is as narrow as its words.
                .w(px(self.width(Side::Agents) - 17.))
                .px(px(10.))
                .py(px(4.))
                .gap(px(8.))
                .rounded(t.round(8.))
                .cursor_pointer()
                .hover(move |s| s.bg(t.hover))
                .child(cut(13.5, f.name().to_string()))
                .when(perhaps, |d| d.child(small(&t, "perhaps").flex_none()))
                .child(small(&t, ago(f.now.when())).flex_none())
                .tooltip(move |_, cx| cx.new(|_| Tip(t, tip.clone())).into())
                .on_click(cx.listener(move |a, _, _, cx| a.show_file(&a.swarm.clone(), &file, cx)))
        });
        Some(
            col()
                .flex_none()
                .px(px(8.))
                .pt(px(4.))
                .pb(px(8.))
                .gap(px(2.))
                .child(row().px(px(10.)).justify_between().child(heading(&t, "Files")).children(more))
                .child(div().id("made").max_h(px(260.)).overflow_y_scroll().track_scroll(&self.reader.made).children(rows))
                .children(said.map(|(text, bad)| {
                    let again = bad.then(|| row().child(chip(&t, "made-again", "Try again").on_click(cx.listener(|a, _, _, cx| a.swarm.update(cx, |s, cx| s.read_made(cx))))));
                    col().px(px(10.)).gap(px(4.)).child(small_words(&t, text).when(bad, |d| d.text_color(t.err))).children(again)
                })),
        )
    }

    /// How much room there is between the edges. In numbers: with long text further down, GPUI takes "full" for less.
    fn beside_wide(&self) -> f32 {
        self.width(Side::Agents) - 1. - 2. * ROOM
    }

    /// The file in place of the agents.
    pub(super) fn file_beside(&self, on: &Entity<Swarm>, b: &Beside, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let (s, open) = (on.read(cx), self.swarm.read(cx));
        let (f, v) = (&b.file, b.version());
        let gone = f.now.deleted;
        let working = open.world().session(&open.open).map(|x| if x.is_agent() { x.chat.clone() } else { x.id.clone() }).map_or(0, |id| open.world().working(|a| a.chat == id));
        let back = if working > 0 { format!("‹  Agents ({working})") } else { "‹  Agents".into() };
        let head = row()
            .gap(px(4.))
            .child(link(&t, "to-agents", back).tooltip(self.tip("Back to the agents and files")).on_click(cx.listener(|a, _, _, cx| {
                a.close_file(cx);
                if a.lacks(Side::Agents, false) {
                    a.reader.over = Some(Side::Agents);
                } else {
                    a.set_look(|l| l.no_right = false, cx);
                }
            })))
            .child(cut(14.5, f.name().to_string()).font_weight(FontWeight::BOLD).when(gone, |d| d.text_color(t.muted).line_through()))
            .child(link(&t, "close-file", "Close").on_click(cx.listener(|a, _, _, cx| a.close_file(cx))));
        let mut about = vec![];
        if *on != self.swarm {
            about.push(format!("on {}", self.all.there(on, cx)));
        }
        if !f.folder().is_empty() {
            about.push(format!("in {}", f.folder()));
        }
        if !v.deleted {
            about.push(much(v.size));
        }
        about.extend([v.who(), since(v.when())]);
        let (to, file, version) = (on.clone(), f.clone(), v.clone());
        let is_page = b.is_page();
        let open = (!v.deleted).then(|| {
            let label = if is_page { "Open in the browser" } else { "Open with a program" };
            chip(&t, "open-file", label).on_click(cx.listener(move |a, _, _, cx| a.open_file(&to, &file, &version, cx)))
        });
        let shows = self.reader.versions;
        let versions = chip(&t, "file-versions", if shows { "Hide versions".to_string() } else { count(f.now.n as usize, "version") }).on_click(cx.listener(|a, _, _, cx| {
            a.reader.versions = !a.reader.versions;
            cx.notify();
        }));
        let there = self.all.there(on, cx);
        let lost = !s.is_up();
        let failed = b.trouble();
        let wrong = match () {
            _ if lost && matches!(b.what, What::Reading) => Some(format!("There is no answer from {there}, so this cannot be shown now.")),
            _ if lost => Some(format!("There is no answer from {there}. The file is shown as it was last.")),
            _ if !b.failed.is_empty() => Some(format!("It could not be read: {failed}")),
            _ if !failed.is_empty() => Some(format!("Something beside the page could not be read: {failed}")),
            _ => None,
        };
        let again = (!lost && !failed.is_empty()).then(|| row().child(chip(&t, "read-again", "Try again").on_click(cx.listener(|a, _, _, cx| a.with_file(cx, |s, cx| s.read_beside(false, cx))))));
        col()
            .size_full()
            .child(self.side_head(Side::Agents, head, cx))
            .child(
                col()
                    .flex_none()
                    .w(px(self.beside_wide() + 2. * ROOM))
                    .px(px(ROOM))
                    .pb(px(12.))
                    .gap(px(8.))
                    .border_b_1()
                    .border_color(t.edge)
                    .child(small_words(&t, about.join(" · ")).w(px(self.beside_wide())))
                    .child(row().flex_wrap().gap(px(8.)).child(versions).children(open))
         .children(self.said_of(&key(on, &f.id)).map(|d| d.w(px(self.beside_wide()))))
                    .when(shows, |d| d.child(self.versions_beside(on, b, cx)))
                    .children(b.old.as_ref().map(|v| self.is_old(b, v, cx)))
                    .children(wrong.map(|w| small_words(&t, w).w(px(self.beside_wide())).text_color(t.err)))
                    .children(again),
            )
            .child(self.content(b, wrong_is_all(b, lost), cx))
    }

    /// Nobody can take an old version for the file.
    fn is_old(&self, b: &Beside, v: &Version, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let now = b.file.now.clone();
        let text = match now.deleted {
            true => format!("Old version {}. The file was deleted after it.", v.n),
            false => format!("Old version {} of {}. This is not the file as it is now.", v.n, now.n),
        };
        let beside = matches!(&b.what, What::Page(p) if p.has_more());
        let text = if beside { text + " The files beside it that it uses are those of now." } else { text };
        row()
            .w(px(self.beside_wide()))
            .gap(px(10.))
            .px(px(12.))
            .py(px(7.))
            .rounded(t.round(8.))
            .border_1()
            .border_color(t.accent)
            .bg(t.accent.opacity(0.13))
            .child(small_words(&t, text).flex_1().min_w_0().text_color(t.text).font_weight(FontWeight::BOLD))
            .when(!now.deleted, |d| d.child(chip(&t, "show-now", "Show it as it is now").on_click(cx.listener(move |a, _, _, cx| a.with_file(cx, |s, cx| s.show_version(&now, cx))))))
    }

    fn versions_beside(&self, on: &Entity<Swarm>, b: &Beside, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let shown = b.version().n;
        let rows = b.versions.list.iter().map(|x| {
            let (version, now) = (x.clone(), x.n == b.file.now.n);
            let tip: Vec<SharedString> = vec![x.who().into(), if x.deleted { "Nothing of it is there then".into() } else { much(x.size).into() }];
            row()
                .id(("beside-version", x.n as usize))
                .w(px(self.beside_wide()))
                .px(px(8.))
                .py(px(3.))
                .gap(px(10.))
                .rounded(t.round(6.))
                .when(x.n == shown, |d| d.bg(t.pick))
                .child(small(&t, format!("Version {}", x.n)).flex_none().w(px(74.)).text_color(t.text))
                .child(small(&t, since(x.when())).flex_none().w(px(88.)))
                .child(cut(13., x.who()).text_color(t.muted))
                .when(now && !x.deleted, |d| d.child(small(&t, "now").flex_none().text_color(t.ok)))
                .tooltip(move |_, cx| cx.new(|_| Tip(t, tip.clone())).into())
                .when(!x.deleted, |d| d.cursor_pointer().hover(move |s| s.bg(t.hover)).on_click(cx.listener(move |a, _, _, cx| a.with_file(cx, |s, cx| s.show_version(&version, cx)))))
        });
        div().id("beside-versions").max_h(px(220.)).overflow_y_scroll().child(col().children(rows)).child(col().gap(px(5.)).pt(px(5.)).children(self.versions_end(on, &b.versions, true, cx).into_iter().map(|d| d.w(px(self.beside_wide())))))
    }

    /// What is in the version that is shown.
    fn content(&self, b: &Beside, empty: bool, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let wide = self.beside_wide();
        let r = &self.reader.reading;
        let says = |text: String| col().flex_1().px(px(ROOM)).py(px(20.)).gap(px(12.)).child(small_words(&t, text).w(px(wide)).text_size(px(14.)).text_color(t.muted));
        let v = b.version();
        if v.deleted {
            let before = b.versions.list.iter().find(|x| x.n < v.n && !x.deleted).cloned();
            let made = if before.is_some() { " What was in it before is still there." } else { "" };
            return says(format!("This file is not there any more. {}.{made}", v.who()))
                .children(before.map(|x| row().child(chip(&t, "before-deletion", format!("Show version {}", x.n)).on_click(cx.listener(move |a, _, _, cx| a.with_file(cx, |s, cx| s.show_version(&x, cx)))))))
                .into_any_element();
        }
        let shown = match &b.what {
            What::Reading => return says(if empty { String::new() } else { "Reading it…".into() }).into_any_element(),
            What::TooLarge => return says(format!("With {} this is too large to be shown here. You can open it with a program.", much(v.size))).into_any_element(),
            What::Not(why) => return says(format!("{why} You can open it with a program.")).into_any_element(),
            What::Page(_) | What::Video(_) => return self.page_beside(),
            What::Text(pieces) if pieces.is_empty() => return says("There is nothing in this file.".into()).into_any_element(),
            What::Text(pieces) => {
                r.select.of(&self.reader.of.0, t);
                let parts = pieces.iter().enumerate().map(|(i, p)| (p.part, p.show(&t, i == 0).into_any_element())).collect();
                self.reads(&self.reader.focus, |a| &a.reader.reading, cx).max_w(px(760.)).child(r.show(parts, self.reader.focus.clone(), None)).into_any_element()
            }
            What::Picture(p) => {
                let w = p.size.0.min(wide).max(1.);
                let picture = img(p.image.clone()).w(px(w)).h(px((w * p.size.1 / p.size.0.max(1.)).max(1.))).object_fit(ObjectFit::Fill);
                let moves = p.moves.then(|| small_words(&t, "This is only its first picture. With a program you see it move."));
                col().gap(px(10.)).child(picture).children(moves).into_any_element()
            }
        };
        let text = matches!(b.what, What::Text(_));
        div()
            .id("beside")
            .flex_1()
            .min_h_0()
            .bg(t.bg)
            .overflow_y_scroll()
            .track_scroll(&r.scroll)
            .when(text, |d| d.on_scroll_wheel(cx.listener(|a, _, _, cx| {
                a.reader.reading.turned();
                cx.notify();
            })))
            .child(row().w(px(wide + 2. * ROOM)).justify_center().items_start().p(px(ROOM)).child(div().w(px(wide)).min_w_0().child(shown)))
            .into_any_element()
    }

    /// A web page or a video fills all below the head.
    fn page_beside(&self) -> AnyElement {
        div().flex_1().min_h_0().w(px(self.width(Side::Agents) - 1.)).children(self.reader.page.as_ref().map(|(_, page)| page.clone())).into_any_element()
    }
}

/// What is wrong stands above already, and there is nothing else to say.
fn wrong_is_all(b: &Beside, lost: bool) -> bool {
    lost || !b.failed.is_empty()
}
