//! In the settings: what the companion learned about the person by itself, the picture of them now and below it the diary of what
//! they did and what the companion keeps of its own work, which are closed at first. It is about the one companion that works, and
//! not about the computer that is chosen below it. What the person asked to remember is another part, in settings.rs.

use std::collections::HashMap;

use gpui::prelude::*;
use gpui::{Context, Div, ElementId, Entity, Focusable, MouseButton, Window, div, px};

use super::Page;
use crate::app::{App, Send};
use crate::kit::*;
use crate::learned::{Item, Learned, Learning, Part};
use crate::state::Swarm;
use crate::text_input::TextInput;
use crate::world::{clock, date, dollars, since};

/// So many of the picture are shown until the person wants all.
const FEW: usize = 6;

#[derive(Default)]
pub struct LearnedPage {
    /// Stays until the person saves or cancels it, whatever is learned or opened meanwhile.
    form: Option<Correction>,
    all: bool,
    /// What is looked for in the diary and in what the companion keeps. There once that was opened.
    find: HashMap<Part, Entity<TextInput>>,
}

/// An entry that the person puts right.
struct Correction {
    on: Entity<Swarm>,
    /// As it was when they began.
    item: Item,
    part: Part,
    field: Entity<TextInput>,
    waits: bool,
    refused: String,
}

/// What it costs, in a sentence.
fn cost(l: &Learned) -> String {
    match (l.cost_nanos, l.unpriced) {
        (0, 0) => "It has cost nothing so far.".into(),
        (0, n) => format!("It learned {}, at a price that is not known.", count(n, "time")),
        (c, 0) => format!("It has cost {} so far, at list price.", dollars(c)),
        (c, n) => format!("It has cost {} so far, at list price, and {} at a price that is not known.", dollars(c), count(n, "time")),
    }
}

/// How it goes, in a sentence.
fn state(l: &Learned, called: &str) -> String {
    let end = |why: &str| why.trim_end_matches('.').to_string();
    match () {
        _ if !l.on && l.items.is_empty() && l.did.unwrap_or(0) == 0 => "Nothing is learned.".into(),
        _ if !l.on => format!("Nothing is learned, and {called} is not told what is here. It stays until you forget it."),
        _ if !l.held.is_empty() => format!("Nothing is learned now: {}.", end(&l.held)),
        _ if !l.failed.is_empty() => format!("The last time, {}, nothing was learned: {}. It is tried again.", ago(l.last), end(&l.failed)),
        _ if l.last > 0 => format!("Swarm reads what you write, soon after you wrote it. The last time was {}.", ago(l.last)),
        _ => "Swarm reads what you write, soon after you wrote it.".into(),
    }
}

/// When they wrote something, with the year if it was another one.
fn when(at: i64) -> String {
    if clock(at).0[..4] == clock(crate::state::now()).0[..4] { since(at) } else { date(at) }
}

/// What went with the last entry that was forgotten in this part, or why that failed.
fn changed(t: &Theme, l: &Learning, part: Part) -> Option<Div> {
    let went = || match l.went {
        (kept, 0) => format!("{} of the companion on its work", count(kept, "note")),
        (0, learned) => format!("{} of what it learned about you", count(learned, "other line")),
        (kept, learned) => format!("{} of the companion on its work and {} of what it learned about you", count(kept, "note"), count(learned, "other line")),
    };
    match () {
        _ if l.changed != part => None,
        _ if !l.problem.is_empty() => Some(small(t, l.problem.clone()).text_color(t.err)),
        _ if l.went != (0, 0) => Some(small(t, format!("{} went too, to have it really forgotten.", went()))),
        _ => None,
    }
}

fn named(what: &str, x: &Item) -> ElementId {
    ElementId::Name(format!("learned-{what}-{}", x.id).into())
}

impl LearnedPage {
    pub fn on(&self, t: Theme, cx: &mut Context<App>) {
        for field in self.find.values().chain(self.form.as_ref().map(|f| &f.field)) {
            field.update(cx, |f, _| f.set_colors(t.input()));
        }
    }
}

impl App {
    /// Above the entries. None while an example is shown, which has nothing of it.
    pub fn learned_about(&self, cx: &Context<Self>) -> Option<String> {
        let on = self.companion_on(cx);
        let s = on.read(cx);
        let place = if self.all.servers().is_empty() { String::new() } else { format!(" It is the one on {}, whatever you choose below.", self.all.there(on, cx)) };
        // That part is about the computer that is chosen there.
        let there = if self.tab.as_ref().unwrap_or(&self.swarm) == on { String::new() } else { format!(" once you choose \u{201c}{}\u{201d} there", self.all.name(on, cx)) };
        // An older Swarm has another order.
        let order = if s.learning.get().is_some_and(|l| l.did.is_some()) { " What matters most comes first." } else { "" };
        s.example.is_none().then(|| format!("Swarm concluded this from what you wrote, so it can be wrong.{order} Only {} uses it.{place} What you asked to remember is further down, under \u{201c}What Swarm knows about you\u{201d}{there}.", s.world().companion_called()))
    }

    pub fn learned(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let on = self.companion_on(cx);
        let s = on.read(cx);
        let page = col().gap(px(10.)).children(self.no_way(on, cx));
        let l = match &s.learning.known {
            Some(Ok(Some(l))) => l,
            Some(Ok(None)) => return page.child(small(&t, format!("Swarm on {} is too old for this. It needs a newer one.", self.all.there(on, cx)))),
            Some(Err(why)) if s.is_up() => return page.child(small(&t, why.clone()).text_color(t.err)),
            _ => return page,
        };
        let choices = [("On", true), ("Off", false)].map(|(name, to)| {
            let on = on.clone();
            self.choice(("learning", to as usize), name, l.on == to).on_click(cx.listener(move |_, _, _, cx| {
                on.update(cx, |s, cx| {
                    if s.is_up() && s.learning.get().is_some_and(|l| l.on != to) {
                        s.set_learning(to, cx);
                    }
                })
            }))
        });
        let called = s.world().companion_called();
        let form = self.learned.form.as_ref().filter(|f| f.on == *on);
        let gone = form.filter(|f| f.part == Part::Now && l.items.iter().all(|i| i.id != f.item.id));
        let shown = |(i, x): &(usize, &Item)| self.learned.all || *i < FEW || form.is_some_and(|f| f.item.id == x.id);
        let hidden = l.items.len().saturating_sub(FEW);
        let mut rows: Vec<_> = gone.map(|f| self.correction(f, None, cx)).into_iter().collect();
        rows.extend(l.items.iter().enumerate().filter(shown).map(|(_, x)| self.learned_item(on, x, Part::Now, form, cx)));
        page.child(row().items_start().gap(px(6.)).children(choices).child(small(&t, format!("{} {}", state(l, &called), cost(l))).flex_1().min_w_0().pl(px(8.)).pt(px(5.))))
            .when(l.behind > 0, |d| d.child(small(&t, format!("Your old messages are still being read, so far up to {}. This list changes only after that. If you correct or forget something, or turn this off, the rest of them is not read any more.", date(l.behind))).text_color(t.muted)))
            .when(l.kept.is_some(), |d| d.child(small(&t, if l.on { "Off is also for the companion\u{2019}s notes on its work, further down: then nothing new goes in, and it cannot look in them." } else { "The companion\u{2019}s notes on its work, further down, are off too: nothing new goes in, and it cannot look in them." })))
            .children(changed(&t, &s.learning, Part::Now))
            .child(panel(&t).when(rows.is_empty(), |d| d.child(small(&t, if l.on { "Nothing yet." } else { "Nothing is here." }).p(px(16.)))).children(self.lines(rows)))
            .when(hidden > 0, |d| {
                let name = if self.learned.all { "Show less".to_string() } else { format!("Show {hidden} more") };
                d.child(row().ml(px(-8.)).child(link(&t, "learned-all", name).on_click(cx.listener(|a, _, _, cx| {
                    a.learned.all = !a.learned.all;
                    cx.notify();
                }))))
            })
            .child(self.diary(on, l, Part::Did, form, cx))
            .when(l.kept.is_some(), |d| d.child(self.diary(on, l, Part::Kept, form, cx)))
    }

    fn lines(&self, rows: Vec<Div>) -> impl Iterator<Item = Div> + use<> {
        let t = self.theme;
        rows.into_iter().enumerate().map(move |(i, d)| d.px(px(16.)).py(px(9.)).when(i > 0, |d| d.border_t_1().border_color(t.line)))
    }

    /// What they did, or what the companion keeps of its own work: one line until the person opens it.
    fn diary(&self, on: &Entity<Swarm>, l: &Learned, part: Part, form: Option<&Correction>, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = on.read(cx);
        let page = col().gap(px(10.));
        let kept = part == Part::Kept;
        let Some(n) = (if kept { l.kept } else { l.did }) else { return page.child(small(&t, format!("What you did is not kept yet: that needs a newer Swarm on {}.", self.all.there(on, cx)))) };
        let diary = s.learning.diaries.get(&part);
        let (id, name, hide) = if kept { ("kept", "The companion\u{2019}s notes on its work", "Hide the companion\u{2019}s notes") } else { ("diary", "What you did", "Hide what you did") };
        let to = on.clone();
        let open = chip(&t, id, if diary.is_some() { hide.to_string() } else { format!("{name} ({n})") }).on_click(cx.listener(move |a, _, window, cx| a.turn_diary(&to, part, window, cx)));
        let about = match n {
            0 if kept => "The companion\u{2019}s notes on its work come here, with dates. Nothing yet.".to_string(),
            _ if kept => "What was decided, done, found, recommended and left open, as the companion noted it by itself. You did not say or write this. It keeps them right itself. If you have something forgotten, all that is about the same goes too.".to_string(),
            0 => "What you did comes here, with dates. Nothing yet.".to_string(),
            _ => format!("A diary with dates, in which {} looks things up.", s.world().companion_called()),
        };
        let page = page.child(row().gap(px(10.)).when(n > 0 || diary.is_some(), |d| d.child(open)).child(small(&t, about).flex_1().min_w_0()));
        let known = diary.and_then(|d| d.known.as_ref());
        let got = known.and_then(|k| k.as_ref().ok());
        let shown = || got.into_iter().flat_map(|g| g.did.iter()).take(diary.map_or(0, |d| d.most));
        // What is typed stays in sight, also if the diary is closed or other words are looked for.
        let apart = form.filter(|f| f.part == part && shown().all(|x| x.id != f.item.id));
        let mut rows: Vec<_> = apart.map(|f| self.correction(f, Some(&f.item), cx)).into_iter().collect();
        rows.extend(shown().map(|x| self.learned_item(on, x, part, form, cx)));
        let Some(d) = diary else { return page.children(changed(&t, &s.learning, part)).when(!rows.is_empty(), |p| p.child(panel(&t).children(self.lines(rows)))) };
        let field = self.learned.find.get(&part).cloned().map(|f| {
            row().px(px(12.)).py(px(7.)).rounded(t.round(8.)).bg(t.card).border_1().border_color(t.strong).overflow_hidden().text_size(px(14.)).child(f.clone()).on_mouse_down(MouseButton::Left, move |_, window, cx| {
                // Also beside the words, where the page would take the keys.
                window.focus(&f.focus_handle(cx));
                window.prevent_default();
            })
        });
        let empty = match known {
            _ if !rows.is_empty() => None,
            None => Some("Looking…"),
            Some(Err(_)) => None,
            Some(Ok(_)) if d.words.is_empty() => Some("Nothing yet."),
            Some(Ok(_)) => Some("Nothing fits."),
        };
        let (loaded, more) = got.map_or((0, 0), |g| (g.did.len(), g.more));
        let hidden = loaded.saturating_sub(d.most);
        let to = on.clone();
        page.children(field)
            .children(changed(&t, &s.learning, part))
            .children(known.and_then(|k| k.as_ref().err()).map(|why| small(&t, why.clone()).text_color(t.err)))
            .when(!rows.is_empty() || empty.is_some(), |p| p.child(panel(&t).children(empty.map(|e| small(&t, e).p(px(16.)))).children(self.lines(rows))))
            .map(|p| match () {
                _ if hidden > 0 || (more > 0 && d.words.is_empty()) => {
                    let name = format!("Show {} ({} more)", if d.words.is_empty() { "older ones" } else { "others" }, hidden + more);
                    p.child(row().ml(px(-8.)).child(link(&t, ElementId::Name(format!("{id}-more").into()), name).on_click(cx.listener(move |_, _, _, cx| to.update(cx, |s, cx| s.more_did(part, cx))))))
                }
                _ if more > 0 => p.child(small(&t, format!("{more} more have one of these words. Those with most of them are first."))),
                _ => p,
            })
    }

    fn turn_diary(&mut self, on: &Entity<Swarm>, part: Part, window: &mut Window, cx: &mut Context<Self>) {
        let open = !on.read(cx).learning.diaries.contains_key(&part);
        if open {
            let colors = self.theme.input();
            let hint = if part == Part::Kept { "Find a note by its words" } else { "Find what you did by its words" };
            let field = cx.new(|cx| TextInput::new(hint, colors, cx).one_line());
            let to = on.clone();
            cx.observe(&field, move |_, f, cx| {
                let words = f.read(cx).text();
                to.update(cx, |s, cx| s.find_did(part, words.trim(), cx));
            })
            .detach();
            window.focus(&field.focus_handle(cx));
            self.learned.find.insert(part, field);
        } else {
            window.focus(&self.focus);
        }
        on.update(cx, |s, cx| s.open_diary(part, open, cx));
    }

    fn learned_item(&self, on: &Entity<Swarm>, x: &Item, part: Part, form: Option<&Correction>, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let about = col()
            .child(self.learned_from(on, x, part, cx))
            .when(x.corrected > 0, |d| d.child(small(&t, format!("You corrected it {}.", ago(x.corrected)))));
        if let Some(f) = form.filter(|f| f.item.id == x.id) {
            return self.correction(f, Some(x), cx).child(about);
        }
        let (at, item) = (on.clone(), x.clone());
        let correct = link(&t, named("correct", x), "Correct").on_click(cx.listener(move |a, _, window, cx| a.correct(&at, &item, part, window, cx)));
        let (at, id) = (on.clone(), x.id.clone());
        let forget = link(&t, named("forget", x), "Forget").on_click(cx.listener(move |_, _, _, cx| at.update(cx, |s, cx| s.forget_learned(&id, part, cx))));
        // One at a time: what is typed in another one is not lost so.
        let can = row().flex_none().when(form.is_none(), |d| d.child(correct)).child(forget);
        col().child(
            row()
                .items_start()
                .gap(px(12.))
                .child(col().flex_1().min_w_0().gap(px(2.)).child(div().text_size(px(14.)).line_height(px(20.)).child(x.text.clone())).child(about))
                .when(on.read(cx).is_up(), |d| d.child(can)),
        )
    }

    /// Where the thread of an entry is, if that computer is still in the list.
    fn learned_on<'a>(&'a self, on: &'a Entity<Swarm>, x: &Item, cx: &'a gpui::App) -> Option<&'a Entity<Swarm>> {
        if x.computer.is_empty() {
            return Some(on);
        }
        let others = || self.all.iter().filter(|o| *o != on);
        let is = |o: &&Entity<Swarm>| o.read(cx).place.server.as_ref().is_some_and(|name| *name == x.name) || o.read(cx).place.short() == x.name;
        others().find(|o| o.read(cx).world().session(&x.thread).is_some()).or_else(|| others().find(is))
    }

    /// When, on which computer and in which thread the person wrote what this is from.
    fn learned_from(&self, on: &Entity<Swarm>, x: &Item, part: Part, cx: &Context<Self>) -> Div {
        let t = self.theme;
        if part == Part::Kept {
            return small(&t, format!("{}, noted by the companion", date(x.at))).text_color(t.muted);
        }
        let did = part == Part::Did;
        let there = self.learned_on(on, x, cx);
        let place = there.map_or_else(|| x.name.clone(), |o| self.all.there(o, cx));
        let thread = there.and_then(|o| o.read(cx).world().session(&x.thread).map(|s| (o.clone(), s.name())));
        let and = if thread.is_some() { ", in" } else { "" };
        let line = if did { format!("written on {place}{and}") } else { format!("You wrote it on {place}, {}{and}", when(x.at)) };
        div().flex().flex_wrap().gap_x(px(4.)).when(did, |d| d.child(small(&t, format!("{},", date(x.at))).text_color(t.muted))).child(small(&t, line)).children(thread.map(|(o, name)| {
            let id = x.thread.clone();
            small(&t, name).id(named("thread", x)).max_w_full().truncate().text_color(t.muted).cursor_pointer().hover(move |s| s.text_color(t.accent)).on_click(cx.listener(move |a, _, window, cx| a.open(&o, &id, window, cx)))
        }))
    }

    /// Their threads can be too old to be known yet.
    pub fn seek_learned(&mut self, cx: &mut Context<Self>) {
        if self.page != Page::Settings {
            return;
        }
        let on = self.companion_on(cx).clone();
        let known = &on.read(cx).learning;
        let did = known.diaries.get(&Part::Did).and_then(|d| Some(d.known.as_ref()?.as_ref().ok()?.did.iter().take(d.most)));
        let items = known.get().into_iter().flat_map(|l| &l.items).chain(did.into_iter().flatten());
        let missing: Vec<_> = items.filter_map(|x| Some((self.learned_on(&on, x, cx)?.clone(), x.thread.clone()))).filter(|(o, id)| o.read(cx).world().session(id).is_none()).collect();
        for (o, id) in missing {
            o.update(cx, |s, cx| s.seek_thread(&id, cx));
        }
    }

    /// `now` is the entry as it is in the list, if it still is.
    fn correction(&self, f: &Correction, now: Option<&Item>, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let meanwhile = match now {
            None => Some("Meanwhile this one is no longer in the list, so it cannot be corrected. Your text stays until you close it.".to_string()),
            Some(x) if x.text != f.item.text => Some(format!("Meanwhile it says: {}", x.text)),
            _ => None,
        };
        col()
            .gap(px(4.))
            .key_context("Composer")
            .on_action(cx.listener(|a, _: &Send, window, cx| a.save_correction(window, cx)))
            .child(div().px(px(10.)).py(px(5.)).rounded(t.round(8.)).bg(t.bg).border_1().border_color(t.frame).text_size(px(14.)).child(f.field.clone()))
            .children(meanwhile.map(|m| small(&t, m).text_color(t.muted)))
            .when(now.is_some() && !f.refused.is_empty(), |d| d.child(small(&t, f.refused.clone()).text_color(t.err)))
            .child(
                row()
                    .ml(px(-8.))
                    .when(now.is_some(), |d| d.child(link(&t, "learned-save", "Save").text_color(t.accent).when(f.waits, |d| d.opacity(0.4)).on_click(cx.listener(|a, _, window, cx| a.save_correction(window, cx)))))
                    .child(link(&t, "learned-not", if now.is_some() { "Cancel" } else { "Close" }).on_click(cx.listener(|a, _, window, cx| a.close_correction(window, cx)))),
            )
    }

    fn correct(&mut self, on: &Entity<Swarm>, x: &Item, part: Part, window: &mut Window, cx: &mut Context<Self>) {
        let colors = self.theme.input();
        let field = cx.new(|cx| TextInput::new("What is right", colors, cx));
        field.update(cx, |f, cx| f.set_text(x.text.clone(), cx));
        window.focus(&field.focus_handle(cx));
        self.learned.form = Some(Correction { on: on.clone(), item: x.clone(), part, field, waits: false, refused: String::new() });
        cx.notify();
    }

    pub fn is_correcting(&self) -> bool {
        self.page == Page::Settings && self.learned.form.is_some()
    }

    pub fn close_correction(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.learned.form = None;
        window.focus(&self.focus);
        cx.notify();
    }

    /// The field stays as it is if Swarm says no, with what it says.
    fn save_correction(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let Some(f) = self.learned.form.as_mut().filter(|f| !f.waits) else { return };
        let text = f.field.read(cx).text();
        if text.trim() == f.item.text {
            return self.close_correction(window, cx);
        }
        (f.waits, f.refused) = (true, String::new());
        let (on, field) = (f.on.clone(), f.field.clone());
        let asked = on.update(cx, |s, cx| s.correct_learned(&f.item.id, text.trim().to_string(), cx));
        cx.spawn_in(window, async move |this, cx| {
            asked.await;
            let _ = this.update_in(cx, |a, window, cx| {
                // It can be another one by now.
                let Some(f) = a.learned.form.as_mut().filter(|f| f.field == field) else { return };
                (f.waits, f.refused) = (false, on.read(cx).learning.refused.clone());
                if f.refused.is_empty() {
                    f.item.text = text.trim().to_string();
                    // What was typed since then is not saved yet.
                    if f.field.read(cx).text() == text && a.page == Page::Settings {
                        a.close_correction(window, cx);
                    } else if f.field.read(cx).text() == text {
                        a.learned.form = None;
                    }
                }
                cx.notify();
            });
        })
        .detach();
        cx.notify();
    }
}
