//! The left side: the companion, how it stands and what went on today, and below that what waits for the person.
//! Then the automations, what threads wait for outside Swarm, what works and what was done (today.rs), and all threads (list.rs) once "Active today" was clicked: see `list` in state.rs.
//! At the lower edge are the pages. What is only there at times, such as a computer that does not answer, has a line of its
//! own as long as it is so.

use gpui::prelude::*;
use gpui::{Context, Div, ElementId, Entity, FontWeight, SharedString, Stateful, div, font, px};

use super::Page;
use super::list::part;
use super::parts::{heading, sign};
use super::sides::Side;
use crate::app::App;
use crate::computers::{Need, There, key};
use crate::icons::icon;
use crate::kit::*;
use crate::remote::Line;
use crate::soft::{soft_ends, two_lines};
use crate::state::Swarm;
use crate::swarm::{Automation, Session};
use crate::world::State;

/// A line at the left is so high, if one line of text is enough.
const LINE: f32 = 30.;
/// The sign or small picture before its words, and what is between them.
const MARK: f32 = 14.;
const GAP: f32 = 8.;
/// With more that wait than this, their number stands above them: they may not all be in sight.
const FEW: usize = 3;
/// So much of what waits is in sight above all else. The half line says that it scrolls.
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

const ALL_PAUSED: &str = "Automations paused";
/// The same beside that word.
const ALL_PAUSED_HERE: &str = "All paused";

impl App {
    pub fn threads(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let list = self.look().list;
        let threads = self.stand(cx);
        let waits = self.waits(&threads.works, cx);
        let n = waits.len();
        let of: Vec<String> = waits.iter().filter_map(|w| w.of.clone()).collect();
        // In numbers: what scrolls takes "full" for less.
        let wide = px(self.width(Side::Threads) - 17.);
        let waiting = col().w(wide).children(waits.into_iter().map(|w| w.line));
        let (routines, outside) = (self.routines(cx), self.outside(cx));
        let above = n > 0 || !routines.is_empty() || !outside.is_empty();
        let head = self.side_head(Side::Threads, row().justify_between().child(self.name()).child(self.companion_icon(cx)), cx);
        let top = col().flex_none().px(px(8.)).child(self.stand_line(threads.works.len(), threads.active, cx)).children(self.status(&threads, cx)).children(self.away_lines(cx).into_iter().map(|(_, line)| line));
        let section = self.automation_lines(&routines, threads.works.len(), cx);
        let outside = self.outside_lines(&outside, routines.is_empty(), cx);
        let working = self.working_now(&threads, &routines, !above, cx);
        let above = above || working.is_some();
        let done = self.done_today(&routines, !above, cx);
        let above = above || done.is_some();
        let threads = list.then(|| self.thread_list(threads, above, &of, cx));
        col()
            .size_full()
            .child(head)
            .child(top.when(n > FEW, |d| d.child(heading(&t, format!("{n} wait for you")).text_size(px(12.)).text_color(t.accent).px(px(8.)).pt(px(6.)).pb(px(2.)))))
            // All else scrolls below what waits, so that is always in sight.
            .when(n > 0, |d| d.child(div().relative().flex_none().child(div().id("waits").max_h(px(WAITS)).overflow_y_scroll().track_scroll(&self.waits).px(px(8.)).child(waiting)).child(soft_ends(t.panel, &self.waits))))
            .child(div().relative().flex().flex_col().flex_1().min_h_0().child(div().id("side").flex_1().min_h_0().overflow_y_scroll().track_scroll(&self.side).px(px(8.)).pb(px(10.)).child(col().w(wide).children(section).children(outside).children(working).children(done).children(threads))).child(soft_ends(t.panel, &self.side)))
            .children(self.notice(true, cx))
            .child(self.pages(cx))
    }

    /// One line: a sign or a small picture, and what it is. It is higher where the words need a second one.
    pub fn left_line(&self, id: impl Into<ElementId>, mark: impl IntoElement) -> Stateful<Div> {
        let t = self.theme;
        div().flex().items_start().id(id).flex_none().min_h(px(LINE)).px(px(8.)).py(px(5.)).gap(px(GAP)).rounded(t.round(7.)).cursor_pointer().hover(move |s| s.bg(t.hover)).child(row().flex_none().w(px(MARK)).h(px(20.)).justify_center().child(mark))
    }

    /// The words of such a line, in two lines at most. `beside` is what is at their right, with its gap.
    pub fn words(&self, size: f32, text: &str, beside: f32, cx: &Context<Self>) -> Div {
        let room = px(self.room() - beside);
        two_lines(size, text, font(self.theme.font()), room, cx).flex_none().w(room)
    }

    /// The same with one small line below them that says how it stands. That one goes on below what is `beside`; `inside` is how
    /// much further in the line stands.
    pub fn words_and(&self, size: f32, text: &str, says: Option<String>, beside: f32, inside: f32, cx: &Context<Self>) -> Div {
        let faint = self.theme.faint;
        let below = says.map(|says| div().flex().w(px(self.room() - inside)).child(cut(12., says).text_color(faint)));
        col().flex_none().w(px(self.room() - inside - beside)).child(self.words(size, text, inside + beside, cx)).children(below)
    }

    /// So wide such words can be.
    fn room(&self) -> f32 {
        self.width(Side::Threads) - 17. - 16. - MARK - GAP
    }

    /// So much room a few small words take at the end of a line.
    pub fn takes(&self, text: &str, cx: &Context<Self>) -> f32 {
        f32::from(wide(&self.theme, 12., text, cx)) + GAP
    }

    /// How it stands: how many threads work, of those in which something happened today. A click shows all threads, or hides them.
    fn stand_line(&self, works: usize, active: usize, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let list = self.look().list;
        let running = self.all.running(cx);
        let known = self.all.iter().any(|on| on.read(cx).loaded);
        let does = if list { "Click to hide the threads" } else { "Click to show the threads" };
        let mut tip: Vec<SharedString> = if known { vec![format!("{} now, of {active} active today", if works == 1 { "1 works".into() } else { format!("{works} work") }).into(), does.into()] } else { vec![does.into()] };
        tip.extend((running > 0).then(|| format!("Right click: stop all {running}").into()));
        let number = row().flex_none().gap(px(4.)).text_size(px(13.)).text_color(t.faint).child(div().when(works > 0, |d| d.text_color(t.accent).font_weight(FontWeight::BOLD)).child(works.to_string())).child(format!("of {active}"));
        let name = match () {
            _ if !known => "Threads",
            _ if active == 0 => "Nothing today",
            _ => "Active today",
        };
        self.with_does_all(self.left_line("stand", icon(if list { "open" } else { "closed" }, 14., t.muted)), cx)
            .child(cut(14., name))
            .when(active > 0, |d| d.child(number))
            .tooltip(self.tip_beside(tip))
            .on_click(cx.listener(|a, _, _, cx| a.set_look(|l| l.list = !l.list, cx)))
    }

    /// The automations, each in one line that leads to its thread. None if there are none.
    fn automation_lines(&self, list: &There<&Automation>, works: usize, cx: &Context<Self>) -> Option<Div> {
        if list.is_empty() {
            return None;
        }
        Some(col().child(self.pausing_head("Automations", ALL_PAUSED_HERE, cx)).children(list.iter().enumerate().flat_map(|(i, (on, a))| {
            // Its agents are there once, also if two automations are in one thread.
            let first = !list[..i].iter().any(|(o, b)| o == on && a.chat == b.chat);
            [self.automation_line(on, a, cx)].into_iter().chain(first.then(|| self.workers(on, &a.chat, works, cx)).into_iter().flatten())
        })))
    }

    /// The word above automations, or above waits, with what is paused and the button that lets it go on.
    fn pausing_head(&self, name: &'static str, all: &'static str, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let again = self.small_button("go-on", "play", "Let the automations go on").on_click(cx.listener(|a, _, _, cx| a.pause_all(false, cx)));
        row().h(px(28.)).pr(px(4.)).gap(px(4.)).child(part(&t, name, false).flex_none()).children(self.paused(cx).map(|what| {
            let what = if what == ALL_PAUSED { all.into() } else { what };
            row().flex_1().min_w_0().pt(px(6.)).text_color(t.muted).child(cut(12., what)).child(again)
        }))
    }

    /// What threads wait for outside Swarm, each in one line that leads to its thread. That one also stands where it would without it.
    fn outside_lines(&self, list: &There<&Automation>, alone: bool, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        if list.is_empty() {
            return None;
        }
        // Right below the automations the button is there already.
        let head = if alone { self.pausing_head("Waiting for", ALL_PAUSED, cx) } else { part(&t, "Waiting for", false) };
        Some(col().child(head).children(list.iter().filter_map(|(on, a)| {
            let (s, look) = (on.read(cx), a.look.as_ref()?);
            let rests = a.rests(s.all_paused());
            let (to, thread) = (Entity::clone(on), a.chat.clone());
            let end = if rests.is_empty() { a.ends(false) } else { "rests".into() };
            let beside = self.takes(&end, cx);
            let failed = (rests.is_empty() && !look.error.is_empty()).then(|| "The last look failed".to_string());
            let mut tip: Vec<SharedString> = vec![format!("Waits for {}", a.name).into(), look.url.clone().into(), a.ends(s.all_paused()).into(), look.looked().into()];
            tip.extend((!look.error.is_empty()).then(|| format!("The last look failed: {}", look.error).into()));
            let off = !rests.is_empty();
            tip.extend(off.then(|| rests.into()));
            tip.extend(self.all.label(on, cx).map(|c| format!("On {c}").into()));
            tip.extend(s.world().session(&a.chat).map(|x| format!("Thread: {}", x.name()).into()));
            let line = self.left_line(ElementId::Name(format!("outside-{}", key(on, &a.id)).into()), icon("automations", 14., if off { t.faint } else { t.muted }));
            Some(line
                .when(!s.is_up(), |d| d.opacity(0.55))
                .child(self.words_and(13.5, &a.name, failed, beside, 0., cx).when(off, |d| d.text_color(t.muted)))
                .child(small(&t, end).text_size(px(12.)).flex_none())
                .tooltip(self.tip_beside(tip))
                .on_click(cx.listener(move |a, _, window, cx| if thread.is_empty() { a.show(Page::Automations, window, cx) } else { a.open(&to, &thread, window, cx) })))
        })))
    }

    fn automation_line(&self, on: &Entity<Swarm>, a: &Automation, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let s = on.read(cx);
        let w = s.world();
        let chat = w.session(&a.chat);
        let runs = chat.filter(|_| s.is_up()).map_or(0, |x| w.thread(x).runs().max(x.runs() as usize));
        let off = a.paused || s.all_paused();
        let mark = match () {
            _ if a.calls() && a.paused => sign(&t, State::Waiting),
            _ if a.calls() => a.sign_of(&t),
            _ if runs > 0 || a.state == "running" && s.is_up() => sign(&t, State::Working),
            _ => row().child(icon("automations", 14., if off { t.faint } else { t.muted })),
        };
        let next = Some(a.next_in_short(s.all_paused())).filter(|n| runs == 0 && !n.is_empty());
        let beside = next.as_ref().map_or(0., |n| self.takes(n, cx));
        let mut tip: Vec<SharedString> = vec![a.name.clone().into(), a.starts(w).into(), a.next(s.all_paused()).into(), a.result().into()];
        tip.extend(self.all.label(on, cx).map(|c| format!("On {c}").into()));
        let open = !a.chat.is_empty() && self.page == Page::Thread && self.swarm == *on && s.open_thread() == a.chat;
        tip.extend(chat.and_then(|x| self.does_hint(on, x, runs, cx)));
        let (to, thread) = (on.clone(), a.chat.clone());
        let line = self.left_line(ElementId::Name(format!("automation-{}", key(on, &a.id)).into()), mark);
        self.with_does(line, on, &a.chat, cx)
            .when(!s.is_up(), |d| d.opacity(0.55))
            .when(open, |d| d.bg(t.pick))
            .child(self.words(13.5, &a.name, beside, cx).when(off, |d| d.text_color(t.muted)))
            .children(next.map(|n| small(&t, n).text_size(px(12.)).flex_none()))
            .tooltip(self.tip_beside(tip))
            // Its first run makes the thread. Until then its page says more.
            .on_click(cx.listener(move |a, _, window, cx| if thread.is_empty() { a.show(Page::Automations, window, cx) } else { a.open(&to, &thread, window, cx) }))
    }

    /// Computers that do not answer: in words, and the line of each.
    fn away_lines(&self, cx: &Context<Self>) -> Vec<(SharedString, Stateful<Div>)> {
        let t = self.theme;
        self.all.lost(cx).into_iter().map(|on| {
            let what: SharedString = self.all.silence(on, cx).into();
            let why = on.read(cx).trouble().map(|w| SharedString::from(w.to_string()));
            let tip: Vec<_> = [what.clone()].into_iter().chain(why).collect();
            let start = (on == self.all.here()).then(|| self.try_again(("start", 0), on, cx));
            let label = if on.read(cx).line == Line::Off { "Start" } else { "Try again" };
            let beside = if start.is_some() { self.takes(label, cx) + 16. } else { 0. };
            let line = self.left_line(ElementId::Name(format!("lost-{}", key(on, "")).into()), sign(&t, State::Failed)).child(self.words(13., &what, beside, cx).text_color(t.muted)).children(start);
            (what, line.tooltip(self.tip_beside(tip)).on_click(cx.listener(|a, _, window, cx| a.show(Page::Now, window, cx))))
        }).collect()
    }

    /// That automations are paused, and where if not everywhere: each computer can be paused alone, such as from a terminal there.
    fn paused(&self, cx: &Context<Self>) -> Option<SharedString> {
        let (paused, go) = (self.all.with_automations(true, cx), self.all.with_automations(false, cx));
        (!paused.is_empty()).then(|| if go.is_empty() { ALL_PAUSED.into() } else { format!("Paused on {}", paused.iter().map(|on| self.all.there(on, cx)).collect::<Vec<_>>().join(", ")).into() })
    }

    /// All that waits for the person, over all computers.
    fn waits(&self, works: &There<&Session>, cx: &Context<Self>) -> Vec<Wait> {
        let t = self.theme;
        let one = |kind: &str, on: &Entity<Swarm>, id: &str, mark: Div, what: String, about: String| {
            let open = self.page == Page::Thread && self.swarm == *on && !id.is_empty() && on.read(cx).open == id;
            let what = SharedString::from(what);
            let mut tip = vec![what.clone(), about.into()];
            tip.extend(self.all.label(on, cx).map(|c| format!("On {c}").into()));
            let w = on.read(cx).world();
            tip.extend(w.session(id).and_then(|x| self.does_hint(on, x, w.runs_in(x), cx)));
            let line = self.left_line(ElementId::Name(format!("wait-{kind}-{}", key(on, id)).into()), mark);
            let line = self.with_does(line, on, id, cx).when(open, |d| d.bg(t.pick)).child(self.words(13.5, &what, 0., cx));
            Wait { what, of: None, line: line.tooltip(self.tip_beside(tip)) }
        };
        let of = |kind: &str, on: &Entity<Swarm>, id: &str, what: String, about: String| {
            let (to, thread) = (on.clone(), id.to_string());
            let w = one(kind, on, id, sign(&t, State::Asks), what, about);
            Wait { line: w.line.on_click(cx.listener(move |a, _, window, cx| a.open(&to, &thread, window, cx))), of: Some(key(on, id)), ..w }
        };
        let routines = self.routines(cx);
        // Its name is further down already, among the automations or what works. So its line here says what it wants.
        let named = |on: &Entity<Swarm>, id: &str| routines.iter().any(|(o, a)| *o == on && a.chat == id) || works.iter().any(|(o, x)| *o == on && x.id == id);
        let needs: There<Need> = self.all.needs(cx);
        let mut list: Vec<Wait> = needs.into_iter().map(|(on, need)| match need {
            Need::Command(x) => {
                let command = x.asks.as_ref().map_or("", |a| a.command.trim());
                let wants = format!("Wants to run {}", command.lines().next().unwrap_or(""));
                if named(on, &x.id) { of("asks", on, &x.id, wants, x.name()) } else { of("asks", on, &x.id, x.name(), wants) }
            }
            Need::Chrome(x) if named(on, &x.id) => of("chrome", on, &x.id, "Waits for you in Chrome".into(), x.name()),
            Need::Chrome(x) => of("chrome", on, &x.id, x.name(), "Waits for you in Chrome".into()),
            Need::Question(q) => {
                let (to, q_) = (on.clone(), q.clone());
                let w = one("question", on, &q.id, sign(&t, State::Waiting), q.text.clone(), format!("{} {}", if q.run.is_some() { "A command for you, from" } else { "Asked in" }, q.title));
                Wait { line: w.line.on_click(cx.listener(move |a, _, window, cx| a.open_question(&to, &q_, window, cx))), ..w }
            }
            Need::Goal(g) => {
                let (to, id) = (on.clone(), g.id.clone());
                let w = one("goal", on, &g.id, sign(&t, State::Waiting), g.waits.clone(), format!("Goal: {}", g.want));
                Wait { line: w.line.on_click(cx.listener(move |a, _, window, cx| a.open_goal(&to, &id, window, cx))), ..w }
            }
        }).collect();
        // Their names are in the section below, so this is what each wants. A question is there already.
        let asked = |on: &Entity<Swarm>, a: &Automation| a.state == "question" && !a.chat.is_empty() && self.all.questions(cx).iter().any(|(o, q)| *o == on && q.thread == a.chat);
        list.extend(routines.iter().filter(|(on, a)| a.calls() && !asked(on, a)).map(|(on, a)| {
            let w = one("automation", on, &a.id, if a.paused { sign(&t, State::Waiting) } else { a.sign_of(&t) }, a.wants(), format!("The automation {}", a.name));
            let (to, thread) = (Entity::clone(on), (a.state == "question" && !a.paused && !a.chat.is_empty()).then(|| a.chat.clone()));
            Wait { line: w.line.on_click(cx.listener(move |a, _, window, cx| match &thread {
                Some(id) => a.open(&to, id, window, cx),
                None => a.show(Page::Automations, window, cx),
            })), ..w }
        }));
        list
    }

    /// The pages by their names, two in a line. Where the side is too narrow for both, the small pictures give way.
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
        let half = ((self.width(Side::Threads) - 17.) / 2.).floor();
        let widest = all.iter().map(|(_, name, ..)| f32::from(wide(&t, 13., name, cx))).fold(0., f32::max);
        let pictures = widest + 7. + MARK + 6. <= half;
        let mut all = all.into_iter().map(|(id, name, about, page)| {
            let color = if self.page == page { t.text } else { t.muted };
            let tip: Vec<SharedString> = if about.is_empty() { vec![] } else { vec![name.into(), about.into()] };
            row().id(id).flex_none().w(px(half)).h(px(28.)).pl(px(7.)).gap(px(6.)).rounded(t.round(7.)).cursor_pointer().hover(move |s| s.bg(t.hover)).when(self.page == page, |d| d.bg(t.pick))
                .when(pictures, |d| d.child(icon(id, MARK, color)))
                .child(cut(13., name).text_color(color))
                .when(!tip.is_empty(), |d| d.tooltip(self.tip_beside(tip)))
                .on_click(cx.listener(move |a, _, window, cx| a.show(page, window, cx)))
        });
        let lines: Vec<_> = std::iter::from_fn(|| all.next().map(|one| row().child(one).children(all.next()))).collect();
        col().flex_none().px(px(8.)).py(px(6.)).border_t_1().border_color(t.edge).children(lines)
    }

    /// The same in the strip, which only has room for a small picture.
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
        let stand = self.stand(cx);
        let works: Vec<SharedString> = stand.works.iter().map(|(_, x)| x.name().into()).collect();
        let waits: Vec<SharedString> = self.waits(&stand.works, cx).into_iter().map(|w| w.what).collect();
        let troubles: Vec<SharedString> = self.away_lines(cx).into_iter().map(|(what, _)| what).chain(self.paused(cx)).collect();
        let (on, wait) = (works.len(), waits.len());
        d.child(self.companion_icon(cx))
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
