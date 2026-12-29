//! The left side: the companion, New thread, one line that says how it stands, and below it what waits for the person. Then
//! what works, or all threads (list.rs) once that line was clicked: see `list` in state.rs. What is only there at times,
//! such as a computer that does not answer, has a line of its own as long as it is so.

use gpui::prelude::*;
use gpui::{Context, Div, ElementId, Entity, FontWeight, SharedString, Stateful, Window, div, px};

use super::Page;
use super::parts::{heading, sign};
use super::sides::Side;
use crate::app::App;
use crate::computers::{Need, There, key};
use crate::icons::icon;
use crate::kit::*;
use crate::soft::soft_ends;
use crate::state::Swarm;
use crate::world::State;

/// Every line at the left is so high.
const LINE: f32 = 30.;
/// With more that wait than this, their number stands above them: they may not all be in sight.
const FEW: usize = 3;
/// So much of what waits is in sight above the open list. The half line says that it scrolls.
const WAITS: f32 = LINE * 4.5;

/// Something that waits for the person.
struct Wait {
    what: SharedString,
    /// The session that waits itself, by its key. None for a question, a goal or an automation.
    of: Option<String>,
    line: Stateful<Div>,
}

/// What a hover text says of something with these names.
fn named(mut names: Vec<SharedString>, first: String) -> Vec<SharedString> {
    let more = names.len().saturating_sub(6);
    names.truncate(6);
    names.insert(0, first.into());
    names.extend((more > 0).then(|| format!("and {more} more").into()));
    names
}

impl App {
    pub fn threads(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let list = self.look().list;
        let threads = self.stand(cx);
        let waits = self.waits(cx);
        let n = waits.len();
        // In numbers: what scrolls takes "full" for less.
        let of: Vec<String> = waits.iter().filter_map(|w| w.of.clone()).collect();
        let waiting = col().w(px(self.width(Side::Threads) - 17.)).children(waits.into_iter().map(|w| w.line));
        let scrolls = || div().id("side").flex_1().min_h_0().overflow_y_scroll().px(px(8.)).pb(px(10.));
        col()
            .size_full()
            .child(self.side_head(Side::Threads, row().justify_between().child(self.name()).child(self.companion_icon(cx)), cx))
            .child(
                col().flex_none().px(px(8.)).child(self.new_thread_row(cx)).child(self.stand_line(threads.works.len(), threads.active, cx)).children(self.troubles(cx).into_iter().map(|(_, line)| line))
                    .when(n > FEW, |d| d.child(heading(&t, format!("{n} wait for you")).text_size(px(12.)).text_color(t.accent).px(px(8.)).pt(px(6.)).pb(px(2.)))),
            )
            .map(|d| {
                if !list {
                    // One that waits itself has a line already.
                    let works = threads.works.iter().filter(|(on, x)| !of.contains(&key(on, &x.id)));
                    return d.child(scrolls().child(waiting).child(col().children(works.map(|(on, x)| self.thread_line(on, x, false, cx)))));
                }
                // The list scrolls below what waits, so that is always in sight.
                d.when(n > 0, |d| d.child(div().relative().flex_none().child(div().id("waits").max_h(px(WAITS)).overflow_y_scroll().track_scroll(&self.waits).px(px(8.)).child(waiting)).child(soft_ends(t.panel, &self.waits))))
                    .child(scrolls().child(self.thread_list(threads, n > 0, cx)))
            })
            .children(self.notice(true, cx))
            .child(self.pages(cx))
    }

    /// One line: a sign or a small picture, and what it is.
    pub fn left_line(&self, id: impl Into<ElementId>, mark: impl IntoElement) -> Stateful<Div> {
        let t = self.theme;
        row().id(id).group("left").relative().flex_none().h(px(LINE)).px(px(8.)).gap(px(8.)).rounded(t.round(7.)).cursor_pointer().hover(move |s| s.bg(t.hover)).child(row().flex_none().w(px(14.)).justify_center().child(mark))
    }

    /// What is at the end of such a line only while the mouse is on it. It covers the end of the text.
    pub fn at_end(&self, what: impl IntoIterator<Item = gpui::AnyElement>) -> Div {
        let t = self.theme;
        row().absolute().top_0().right(px(4.)).h_full().pl(px(6.)).gap(px(2.)).bg(t.panel.blend(t.hover)).invisible().group_hover("left", |s| s.visible()).children(what)
    }

    fn new_thread_row(&self, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let here = self.page == Page::Thread && !self.companion.awaited && self.swarm.read(cx).open.is_empty();
        self.left_line("new", icon("plus", 15., t.accent))
            .when(here, |d| d.bg(t.pick))
            .child(cut(14., "New thread"))
            .child(small(&t, if cfg!(target_os = "macos") { "⌘N" } else { "Ctrl N" }).text_size(px(12.)).flex_none())
            .on_click(cx.listener(|a, _, window, cx| a.new_thread(window, cx)))
    }

    /// How it stands: how many threads work, of those in which something happened today. A click shows all threads, or hides them.
    fn stand_line(&self, works: usize, active: usize, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let list = self.look().list;
        let running = self.all.running(cx);
        let known = self.all.iter().any(|on| on.read(cx).loaded);
        let sure = self.stopping.as_deref() == Some("left");
        let does = if list { "Click to hide the threads" } else { "Click to show the threads" };
        let tip: Vec<SharedString> = if known { vec![format!("{} now, of {active} active today", if works == 1 { "1 works".into() } else { format!("{works} work") }).into(), does.into()] } else { vec![does.into()] };
        let number = row().flex_none().gap(px(4.)).text_size(px(13.)).text_color(t.faint).child(div().when(works > 0, |d| d.text_color(t.accent).font_weight(FontWeight::BOLD)).child(works.to_string())).child(format!("of {active}"));
        let name = match () {
            _ if !known => "Threads",
            _ if active == 0 => "Nothing today",
            _ => "Active today",
        };
        self.left_line("stand", icon(if list { "open" } else { "closed" }, 14., t.muted))
            .child(cut(14., name))
            .when(active > 0, |d| d.child(number.when(sure, |d| d.invisible()).when(running > 0, |d| d.group_hover("left", |s| s.invisible()))))
            .when(running > 0, |d| d.child(self.at_end([self.stop("left", None, "", running, cx).into_any_element()]).when(sure, |d| d.visible())))
            .tooltip(self.tip_beside(tip))
            .on_click(cx.listener(|a, _, _, cx| a.set_look(|l| l.list = !l.list, cx)))
    }

    /// What keeps things from going on, in words, and the line of it: computers that do not answer, and paused automations.
    fn troubles(&self, cx: &Context<Self>) -> Vec<(SharedString, Stateful<Div>)> {
        let t = self.theme;
        let mut list: Vec<(SharedString, _)> = vec![];
        for on in self.all.lost(cx) {
            let what: SharedString = format!("No answer from {}", self.all.there(on, cx)).into();
            let why = on.read(cx).trouble().map(|w| SharedString::from(w.to_string()));
            let tip: Vec<_> = [what.clone()].into_iter().chain(why).collect();
            let line = self.left_line(ElementId::Name(format!("lost-{}", key(on, "")).into()), sign(&t, State::Failed)).child(cut(13., what.clone()).text_color(t.muted));
            list.push((what, line.tooltip(self.tip_beside(tip)).on_click(cx.listener(|a, _, window, cx| a.show(Page::Now, window, cx)))));
        }
        // Each computer can be paused alone, such as from a terminal there.
        let (paused, go) = (self.all.with_automations(true, cx), self.all.with_automations(false, cx));
        if !paused.is_empty() {
            let what: SharedString = if go.is_empty() { "Automations paused".into() } else { format!("Paused on {}", paused.iter().map(|on| self.all.there(on, cx)).collect::<Vec<_>>().join(", ")).into() };
            let again = self.small_button("go-on", "play", "Let the automations go on").on_click(cx.listener(|a, _, _, cx| {
                cx.stop_propagation(); // the line opens their page
                a.pause_all(false, cx)
            }));
            let line = self.left_line("paused", icon("automations", 14., t.muted)).pr(px(4.)).child(cut(13., what.clone()).text_color(t.muted)).child(again);
            list.push((what, line.on_click(cx.listener(|a, _, window, cx| a.show(Page::Automations, window, cx)))));
        }
        list
    }

    /// All that waits for the person, over all computers.
    fn waits(&self, cx: &Context<Self>) -> Vec<Wait> {
        let t = self.theme;
        let one = |kind: &str, on: &Entity<Swarm>, id: &str, mark: Div, what: String, about: String| {
            let open = self.page == Page::Thread && self.swarm == *on && !id.is_empty() && on.read(cx).open == id;
            let what = SharedString::from(what);
            let mut tip = vec![what.clone(), about.into()];
            tip.extend(self.all.label(on, cx).map(|c| format!("On {c}").into()));
            let line = self.left_line(ElementId::Name(format!("wait-{kind}-{}", key(on, id)).into()), mark).when(open, |d| d.bg(t.pick)).child(cut(13.5, what.clone()));
            Wait { what, of: None, line: line.tooltip(self.tip_beside(tip)) }
        };
        let of = |kind: &str, on: &Entity<Swarm>, id: &str, what: String, about: String| {
            let (to, thread) = (on.clone(), id.to_string());
            let w = one(kind, on, id, sign(&t, State::Asks), what, about);
            Wait { line: w.line.on_click(cx.listener(move |a, _, window, cx| a.open(&to, &thread, window, cx))), of: Some(key(on, id)), ..w }
        };
        let needs: There<Need> = self.all.needs(cx);
        let mut list: Vec<Wait> = needs.into_iter().map(|(on, need)| match need {
            Need::Command(x) => {
                let command = x.asks.as_ref().map_or("", |a| a.command.trim());
                of("asks", on, &x.id, x.name(), format!("Wants to run {}", command.lines().next().unwrap_or("")))
            }
            Need::Chrome(x) => of("chrome", on, &x.id, x.name(), "Waits for you in Chrome".into()),
            Need::Question(q) => {
                let (to, q_) = (on.clone(), q.clone());
                let w = one("question", on, &q.id, sign(&t, State::Waiting), q.text.clone(), format!("Asked in {}", q.title));
                Wait { line: w.line.on_click(cx.listener(move |a, _, window, cx| a.open_question(&to, &q_, window, cx))), ..w }
            }
            Need::Goal(g) => {
                let (to, id) = (on.clone(), g.id.clone());
                let w = one("goal", on, &g.id, sign(&t, State::Waiting), g.waits.clone(), format!("Goal: {}", g.want));
                Wait { line: w.line.on_click(cx.listener(move |a, _, window, cx| a.open_goal(&to, &id, window, cx))), ..w }
            }
        }).collect();
        // Their page says what each wants.
        list.extend(self.all.automations(cx).into_iter().filter(|(_, a)| a.calls()).map(|(on, a)| {
            let w = one("automation", on, &a.id, a.sign_of(&t), a.name.clone(), "This automation needs you".into());
            Wait { line: w.line.on_click(cx.listener(|a, _, window, cx| a.show(Page::Automations, window, cx))), ..w }
        }));
        list
    }

    /// The pages, as small pictures.
    fn pages(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let runs = match self.all.working(cx) {
            0 => String::new(),
            n => format!("{} working", count(n, "agent")),
        };
        let all = [
            ("now", "Running now", runs, Page::Now),
            ("files", "Files", String::new(), Page::Files),
            ("archive", "Archive", self.archive_side(cx), Page::Archive),
            ("automations", "Automations", self.automations_side(cx), Page::Automations),
            ("usage", "Usage", String::new(), Page::Usage),
            ("settings", "Settings", keys_of_settings(), Page::Settings),
        ];
        let all = all.map(|(id, name, about, page)| self.page_button(id, name, about, page, cx));
        div().flex_none().px(px(8.)).py(px(7.)).border_t_1().border_color(t.edge).child(row().w(px((self.width(Side::Threads) - 17.).min(280.))).justify_between().children(all))
    }

    fn page_button(&self, id: &'static str, name: &'static str, about: String, page: Page, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let here = self.page == page;
        let mut tip: Vec<SharedString> = vec![name.into()];
        tip.extend((!about.is_empty()).then(|| about.into()));
        self.cell(id, tip).when(here, |d| d.bg(t.pick)).child(icon(id, 16., if here { t.text } else { t.muted })).on_click(cx.listener(move |a, _, window, cx| a.show(page, window, cx)))
    }

    /// A square to click, with a hover text.
    fn cell(&self, id: &'static str, tip: Vec<SharedString>) -> Stateful<Div> {
        let t = self.theme;
        row().id(id).flex_none().size(px(30.)).justify_center().rounded(t.round(7.)).cursor_pointer().hover(move |s| s.bg(t.hover)).tooltip(self.tip_beside(tip))
    }

    /// A small picture to click in a line.
    pub fn small_button(&self, id: impl Into<ElementId>, picture: &'static str, tip: &str) -> Stateful<Div> {
        let t = self.theme;
        row().id(id).flex_none().size(px(22.)).justify_center().rounded(t.round(5.)).cursor_pointer().hover(move |s| s.bg(t.hover)).child(icon(picture, 14., t.muted)).tooltip(self.tip_beside(vec![tip.to_string().into()]))
    }

    /// The same folded away: numbers in place of lines. `d` has the button that brings the lines back.
    pub fn threads_folded(&self, d: Div, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let unfold = |d: Stateful<Div>| d.on_click(cx.listener(|a, _, _, cx| a.fold_side(Side::Threads, cx)));
        let number = |id: &'static str, mark: Div, n: usize, tip: Vec<SharedString>| unfold(self.cell(id, tip)).h(px(40.)).flex_col().gap(px(1.)).child(mark).child(div().text_size(px(12.)).line_height(px(15.)).font_weight(FontWeight::BOLD).text_color(t.muted).child(n.to_string()));
        let works: Vec<SharedString> = self.stand(cx).works.iter().map(|(_, x)| x.name().into()).collect();
        let waits: Vec<SharedString> = self.waits(cx).into_iter().map(|w| w.what).collect();
        let troubles: Vec<SharedString> = self.troubles(cx).into_iter().map(|(what, _)| what).collect();
        let (on, wait) = (works.len(), waits.len());
        let new = vec!["New thread".into(), if cfg!(target_os = "macos") { "⌘N" } else { "Ctrl N" }.into()];
        d.child(self.companion_icon(cx))
            .child(self.cell("strip-new", new).child(icon("plus", 16., t.accent)).on_click(cx.listener(|a, _, window: &mut Window, cx| a.new_thread(window, cx))))
            .when(wait > 0, |d| d.child(number("strip-waits", sign(&t, State::Asks), wait, named(waits, if wait == 1 { "1 waits for you".into() } else { format!("{wait} wait for you") }))))
            .when(on > 0, |d| d.child(number("strip-works", sign(&t, State::Working), on, named(works, if on == 1 { "1 works now".into() } else { format!("{on} work now") }))))
            .when(!troubles.is_empty(), |d| d.child(unfold(self.cell("strip-troubles", troubles)).child(sign(&t, State::Failed))))
            .child(div().flex_1())
            .child(self.page_button("files", "Files", String::new(), Page::Files, cx))
            .child(self.page_button("settings", "Settings", keys_of_settings(), Page::Settings, cx))
    }
}

fn keys_of_settings() -> String {
    if cfg!(target_os = "macos") { "⌘," } else { "Ctrl ," }.into()
}
