//! In the settings: what the companion learned about the person by itself. It is about the one companion that works, and
//! not about the computer that is chosen below it. What the person asked to remember is another part, in settings.rs.

use gpui::prelude::*;
use gpui::{Context, Div, Entity, Focusable, Window, div, px};

use super::Page;
use crate::app::{App, Send};
use crate::kit::*;
use crate::learned::{Item, Learned};
use crate::state::Swarm;
use crate::text_input::TextInput;
use crate::world::{dollars, since};

/// So many are shown until the person wants all.
const FEW: usize = 6;

#[derive(Default)]
pub struct LearnedPage {
    /// Stays until the person saves or cancels it, whatever is learned or opened meanwhile.
    form: Option<Correction>,
    all: bool,
}

/// An entry that the person puts right.
struct Correction {
    on: Entity<Swarm>,
    id: String,
    field: Entity<TextInput>,
    /// What the entry said when they began.
    was: String,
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
        _ if !l.on && l.items.is_empty() => "Nothing is learned.".into(),
        _ if !l.on => format!("Nothing is learned, and {called} is not told what is here. It stays until you forget it."),
        _ if !l.held.is_empty() => format!("Nothing is learned now: {}.", end(&l.held)),
        _ if !l.failed.is_empty() => format!("The last time, {}, nothing was learned: {}. It is tried again.", ago(l.last), end(&l.failed)),
        _ if l.last > 0 => format!("Now and then Swarm reads what you wrote. The last time was {}.", ago(l.last)),
        _ => "Now and then Swarm reads what you wrote.".into(),
    }
}

impl App {
    /// Above the entries. None while an example is shown, which has nothing of it.
    pub fn learned_about(&self, cx: &Context<Self>) -> Option<String> {
        let s = self.companion_on(cx).read(cx);
        let place = if self.all.servers().is_empty() { String::new() } else { format!(" It is the one on {}, whatever you choose below.", self.all.there(self.companion_on(cx), cx)) };
        s.example.is_none().then(|| format!("Swarm concluded this from what you wrote, so it can be wrong. Only {} uses it.{place} What you asked to remember is further down, under \u{201c}What Swarm knows about you\u{201d}.", s.world().companion_called()))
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
        let gone = form.filter(|f| l.items.iter().all(|i| i.id != f.id));
        let shown = |(i, x): &(usize, &Item)| self.learned.all || *i < FEW || form.is_some_and(|f| f.id == x.id);
        let hidden = l.items.len().saturating_sub(FEW);
        let mut rows: Vec<_> = gone.map(|f| self.correction(f, None, cx)).into_iter().collect();
        rows.extend(l.items.iter().enumerate().filter(shown).map(|(i, x)| self.learned_item(i, on, x, form, cx)));
        let line = |(i, d): (usize, Div)| d.px(px(16.)).py(px(9.)).when(i > 0, |d| d.border_t_1().border_color(t.line));
        page.child(row().items_start().gap(px(6.)).children(choices).child(small(&t, format!("{} {}", state(l, &called), cost(l))).flex_1().min_w_0().pl(px(8.)).pt(px(5.))))
            .when(!s.learning.problem.is_empty(), |d| d.child(small(&t, s.learning.problem.clone()).text_color(t.err)))
            .child(panel(&t).when(rows.is_empty(), |d| d.child(small(&t, if l.on { "Nothing yet." } else { "Nothing is here." }).p(px(16.)))).children(rows.into_iter().enumerate().map(line)))
            .when(hidden > 0, |d| {
                let name = if self.learned.all { "Show less".to_string() } else { format!("Show {hidden} more") };
                d.child(row().ml(px(-8.)).child(link(&t, "learned-all", name).on_click(cx.listener(|a, _, _, cx| {
                    a.learned.all = !a.learned.all;
                    cx.notify();
                }))))
            })
    }

    fn learned_item(&self, i: usize, on: &Entity<Swarm>, x: &Item, form: Option<&Correction>, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let about = col()
            .when(!x.note.is_empty(), |d| d.child(small(&t, format!("This seems to go against \u{201c}{}\u{201d}, which you asked to remember.", x.note)).text_color(t.muted)))
            .child(self.learned_from(i, on, x, cx))
            .when(x.corrected > 0, |d| d.child(small(&t, format!("You corrected it {}.", ago(x.corrected)))));
        if let Some(f) = form.filter(|f| f.id == x.id) {
            return self.correction(f, Some(x), cx).child(about);
        }
        let (at, item) = (on.clone(), x.clone());
        let correct = link(&t, ("learned-correct", i), "Correct").on_click(cx.listener(move |a, _, window, cx| a.correct(&at, &item, window, cx)));
        let (at, id) = (on.clone(), x.id.clone());
        let forget = link(&t, ("learned-forget", i), "Forget").on_click(cx.listener(move |_, _, _, cx| at.update(cx, |s, cx| s.forget_learned(&id, cx))));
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
    fn learned_from(&self, i: usize, on: &Entity<Swarm>, x: &Item, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let there = self.learned_on(on, x, cx);
        let place = there.map_or_else(|| x.name.clone(), |o| self.all.there(o, cx));
        let thread = there.and_then(|o| o.read(cx).world().session(&x.thread).map(|s| (o.clone(), s.name())));
        let line = format!("You wrote it on {place}, {}{}", since(x.at), if thread.is_some() { ", in" } else { "" });
        div().flex().flex_wrap().gap_x(px(4.)).child(small(&t, line)).children(thread.map(|(o, name)| {
            let id = x.thread.clone();
            small(&t, name).id(("learned-thread", i)).max_w_full().truncate().text_color(t.muted).cursor_pointer().hover(move |s| s.text_color(t.accent)).on_click(cx.listener(move |a, _, window, cx| a.open(&o, &id, window, cx)))
        }))
    }

    /// Their threads can be too old to be known yet.
    pub fn seek_learned(&mut self, cx: &mut Context<Self>) {
        if self.page != Page::Settings {
            return;
        }
        let on = self.companion_on(cx).clone();
        let items = on.read(cx).learning.get().map(|l| &l.items[..]).unwrap_or_default();
        let missing: Vec<_> = items.iter().filter_map(|x| Some((self.learned_on(&on, x, cx)?.clone(), x.thread.clone()))).filter(|(o, id)| o.read(cx).world().session(id).is_none()).collect();
        for (o, id) in missing {
            o.update(cx, |s, cx| s.seek_thread(&id, cx));
        }
    }

    /// `now` is the entry as it is in the list, if it still is.
    fn correction(&self, f: &Correction, now: Option<&Item>, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let meanwhile = match now {
            None => Some("Meanwhile this one is no longer in the list, so it cannot be corrected. Your text stays until you close it.".to_string()),
            Some(x) if x.text != f.was => Some(format!("Meanwhile it says: {}", x.text)),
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

    fn correct(&mut self, on: &Entity<Swarm>, x: &Item, window: &mut Window, cx: &mut Context<Self>) {
        let colors = self.theme.input();
        let field = cx.new(|cx| TextInput::new("What is right", colors, cx));
        field.update(cx, |f, cx| f.set_text(x.text.clone(), cx));
        window.focus(&field.focus_handle(cx));
        self.learned.form = Some(Correction { on: on.clone(), id: x.id.clone(), field, was: x.text.clone(), waits: false, refused: String::new() });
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
        if text.trim() == f.was {
            return self.close_correction(window, cx);
        }
        (f.waits, f.refused) = (true, String::new());
        let (on, field) = (f.on.clone(), f.field.clone());
        let asked = on.update(cx, |s, cx| s.correct_learned(&f.id, text.trim().to_string(), cx));
        cx.spawn_in(window, async move |this, cx| {
            asked.await;
            let _ = this.update_in(cx, |a, window, cx| {
                // It can be another one by now.
                let Some(f) = a.learned.form.as_mut().filter(|f| f.field == field) else { return };
                (f.waits, f.refused) = (false, on.read(cx).learning.refused.clone());
                if f.refused.is_empty() {
                    f.was = text.trim().to_string();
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
