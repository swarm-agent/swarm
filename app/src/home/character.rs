//! The page on which the person chooses what the companion looks like. What happens then is in src/character.rs.

use std::cell::Cell;
use std::rc::Rc;

use gpui::prelude::*;
use gpui::{AnyElement, Bounds, Context, Div, Empty, Entity, FontWeight, MouseButton, Pixels, SharedString, Size, Stateful, Window, canvas, div, img, px, relative, rgb};

use super::Page;
use crate::app::{App, Send};
use crate::companion::NAMED;
use crate::design::{self, BODIES, Design, EYES, FINISHES, HANDS, HEADWEAR, READY};
use crate::kit::*;
use crate::text_input::TextInput;

/// A body and its light that go together.
const PAIRS: [[u32; 2]; 8] = [[0x19c8a6, 0xc8ff4d], [0xff5a36, 0xffd23f], [0x7a5cff, 0x5df2ff], [0xff4f9a, 0xffc4a3], [0x2f7bff, 0xa8f0ff], [0xf2f0ea, 0xff7a3d], [0x24262b, 0x6cf0c2], [0xffb300, 0xff3d6e]];
const COLORS: [[u32; 8]; 2] = [[0xe8263c, 0xff7a59, 0xffb300, 0x1fbf6b, 0x19c8a6, 0x2f7bff, 0x7a4dff, 0xff4f9a], [0xffe9cf, 0xffd23f, 0xc8ff4d, 0x48ff9b, 0x5df2ff, 0xa8f0ff, 0xffc4a3, 0xff3d6e]];

/// What the person can write or pull there.
pub struct Fields {
    /// What the companion is called, which is no part of the character, and the name that was there last.
    name: Entity<TextInput>,
    named: String,
    pub describe: Entity<TextInput>,
    colors: [Entity<TextInput>; 2],
    /// Where the sliders are on the screen.
    energy: Rc<Cell<Bounds<Pixels>>>,
    glow: Rc<Cell<Bounds<Pixels>>>,
}

/// A slider that is held, by the line of the design.
struct Slide(&'static str);

const COLOR_KEYS: [&str; 2] = ["color", "light"];

impl Fields {
    pub fn new(t: Theme, cx: &mut Context<App>) -> Fields {
        let name = cx.new(|cx| TextInput::new("Its name", t.input(), cx).one_line().at_most(NAMED));
        let mut field = |hint: &'static str, line: bool| {
            cx.new(|cx| {
                let f = TextInput::new(hint, t.input(), cx);
                if line { f.one_line() } else { f }
            })
        };
        let fields = Fields { name, named: String::new(), describe: field("a grumpy cactus with a small hat", false), colors: [field("#2f7bff", true), field("#a8f0ff", true)], energy: Default::default(), glow: Default::default() };
        for (key, field) in COLOR_KEYS.into_iter().zip(&fields.colors) {
            cx.observe(field, move |a, f, cx| {
                let text = f.read(cx).text().trim().to_lowercase();
                let whole = text.len() == 7 && text.starts_with('#') && text[1..].bytes().all(|b| b.is_ascii_hexdigit());
                if whole && a.character.fields.is_some() && a.character_now().is_some_and(|d| hex(if key == "color" { d.color } else { d.light }) != text) {
                    a.change_character(key, &text, true, cx);
                }
            })
            .detach();
        }
        fields
    }

    /// The theme is another one.
    pub fn on(&self, t: Theme, cx: &mut Context<App>) {
        for f in [&self.name, &self.describe].into_iter().chain(&self.colors) {
            f.update(cx, |f, _| f.set_colors(t.input()));
        }
    }

    /// What stands in the field for the name, and whether the person wrote it.
    pub fn called(&self, cx: &gpui::App) -> (String, bool) {
        let name = self.name.read(cx).text().split_whitespace().collect::<Vec<_>>().join(" ");
        let own = !name.is_empty() && name != self.named;
        (if name.is_empty() { self.named.clone() } else { name }, own)
    }
}

fn hex(color: u32) -> String {
    format!("#{color:06x}")
}

fn label(name: &str) -> String {
    match name.chars().next() {
        Some(c) => c.to_uppercase().collect::<String>() + &name[c.len_utf8()..],
        None => String::new(),
    }
}

impl App {
    /// The one that is there, or that is being made.
    pub fn character_now(&self) -> Option<Design> {
        Design::read(&self.character.text).ok()
    }

    /// The fields say what is worn now.
    pub fn fill_fields(&mut self, cx: &mut Context<Self>) {
        let (Some(d), Some(f)) = (self.character_now(), &self.character.fields) else { return };
        for (field, text) in [(&f.colors[0], hex(d.color)), (&f.colors[1], hex(d.light))] {
            field.update(cx, |f, cx| {
                if f.text().trim() != text {
                    f.set_text(text, cx);
                }
            });
        }
    }

    /// The name in its field is that of the companion, also after another client changed it. What is half written stays
    /// until then.
    pub fn fill_name(&mut self, cx: &mut Context<Self>) {
        let name = if self.making { self.name_to_be(cx) } else { self.character_on(cx).read(cx).world().companion_name() };
        if let Some(f) = self.character.fields.as_mut().filter(|f| f.named != name) {
            f.named = name.clone();
            f.name.update(cx, |f, cx| f.set_text(name, cx));
        }
    }

    /// The person did not press Enter, so the old one stays.
    pub fn leave_name(&mut self, cx: &mut Context<Self>) {
        if let Some(f) = self.character.fields.as_mut() {
            f.named.clear();
        }
        self.fill_name(cx);
    }

    fn keep_name_there(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let Some(f) = &self.character.fields else { return };
        let name = f.name.read(cx).text();
        let on = self.character_on(cx);
        if self.call_companion_so(&on, &name, cx) {
            self.leave_name(cx);
            window.focus(&self.focus);
        }
    }

    /// In the settings: who it is, and the way to its page.
    pub fn character_line(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let name = self.character_now().map_or(String::new(), |d| d.name);
        row()
            .gap(px(12.))
            .child(self.small_picture(&self.character.text, 48.))
            .child(col().flex_1().min_w_0().child(div().text_size(px(14.5)).child(name)).child(small(&t, "What your companion looks like, on every computer that you open Swarm on.")))
            .child(chip(&t, "character", "Change").on_click(cx.listener(|a, _, window, cx| a.show(Page::Character, window, cx))))
    }

    /// Its colors stand there until the picture is drawn.
    fn small_picture(&self, text: &str, size: f32) -> Div {
        let place = div().flex_none().size(px(size));
        match self.character.still(text, &self.theme) {
            Some(picture) => place.child(img(picture).size_full()),
            None => {
                let color = Design::read(text).map_or(self.theme.pick, |d| rgb(d.color).into());
                place.flex().items_center().justify_center().child(div().size(px(size * 0.55)).rounded_full().bg(color))
            }
        }
    }

    pub fn character_page(&self, space: Size<Pixels>, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        // The agents are not beside this page.
        let wide = f32::from(space.width) + self.width(super::Side::Agents);
        let side = (wide * 0.36).clamp(210., 330.);
        let large = side.min(f32::from(space.height) - 400.).max(150.);
        let can = self.can_change_character(cx);
        let on = self.character_on(cx);
        let why = || match self.no_way(&on, cx) {
            Some(why) => why,
            None => small(&t, if on.read(cx).example.is_some() { "This is an example. Turn it off to change your companion." } else { "This Swarm is too old to keep a character." }),
        };
        let left = col()
            .w_full()
            .pt(px(20.))
            .pb(px(26.))
            .gap(px(12.))
            .child(row().flex_none().justify_center().child(div().flex_none().size(px(large)).child(self.character.stage.clone())))
            .child(self.character_name(side, can, cx))
            .child(
                row()
                    .flex_none()
                    .flex_wrap()
                    .justify_center()
                    .gap(px(6.))
                    .child(chip(&t, "character-copy", "Copy").on_click(cx.listener(|a, _, _, cx| a.copy_character(cx))))
                    .when(can, |d| d.child(chip(&t, "character-paste", "Paste").on_click(cx.listener(|a, _, _, cx| a.paste_character(cx))))),
            )
            .children(self.character_says())
            .when(can, |d| d.children(self.characters_before(cx)));
        let right = div().id("character-choices").flex_1().min_w_0().h_full().overflow_y_scroll().track_scroll(&self.scroll).child(
            col().w_full().max_w(px(560.)).py(px(26.)).gap(px(22.)).map(|d| match self.character_now().filter(|_| can) {
                Some(now) => self.choices(d, &now, cx),
                None => d.child(why()),
            }),
        );
        row().size_full().items_start().justify_center().px(px(28.)).gap(px(32.)).child(div().id("character-shown").flex_none().w(px(side)).h_full().overflow_y_scroll().child(left)).child(right).into_any_element()
    }

    /// What came of the last choice, or that it takes a moment.
    pub fn character_says(&self) -> Option<Div> {
        let t = self.theme;
        match self.character_note() {
            Some((text, bad)) => Some(small(&t, text).text_center().when(bad, |d| d.text_color(t.err))),
            None => self.character.making.then(|| small(&t, "Getting it ready").text_center()),
        }
    }

    pub fn character_name(&self, side: f32, can: bool, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let on = self.character_on(cx);
        let w = on.read(cx).world();
        match self.character.fields.as_ref().filter(|_| can && w.names) {
            Some(f) => self
                .character_field(&f.name)
                .w(px(side))
                .text_size(px(16.))
                .key_context("Composer")
                .on_action(cx.listener(|a, _: &Send, window, cx| if a.making { a.take_companion(window, cx) } else { a.keep_name_there(window, cx) }))
                .on_mouse_down_out(cx.listener(|a, _, _, cx| if a.making { a.keep_chosen_name(cx) } else { a.leave_name(cx) })),
            None => div().text_center().text_size(px(16.)).text_color(t.text).child(w.companion_name()),
        }
    }

    fn character_field(&self, field: &Entity<TextInput>) -> Div {
        let t = self.theme;
        div().flex_none().px(px(10.)).py(px(6.)).rounded(t.round(8.)).bg(t.card).border_1().border_color(t.frame).text_size(px(14.)).child(field.clone())
    }

    /// The way back.
    fn characters_before(&self, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let on = self.character_on(cx);
        let all = &on.read(cx).designs.as_ref()?.before;
        let one = |(i, d): (usize, &crate::swarm::Design)| {
            let (id, text) = (d.id.clone(), d.text.clone());
            div()
                .id(("before", i))
                .flex_none()
                .p(px(2.))
                .rounded(t.round(8.))
                .cursor_pointer()
                .hover(move |s| s.bg(t.hover))
                .child(self.small_picture(&d.text, 44.))
                .tooltip(self.tip(&d.name))
                .on_click(cx.listener(move |a, _, _, cx| a.choose_character(text.clone(), Some(id.clone()), cx)))
        };
        (!all.is_empty()).then(|| col().flex_none().gap(px(4.)).child(small(&t, "The last ones").text_center()).child(row().flex_wrap().justify_center().gap(px(2.)).children(all.iter().enumerate().map(one))))
    }

    fn choices(&self, page: Div, now: &Design, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let part = |name: &'static str, what: Div| col().gap(px(8.)).child(div().text_size(px(15.)).font_weight(FontWeight::BOLD).child(name)).child(what);
        let of = |key: &'static str, list: &'static [&'static str], is: u8| {
            wrap().children(list.iter().enumerate().map(|(i, v)| self.choice((key, i), label(v), is as usize == i).on_click(cx.listener(move |a, _, _, cx| a.change_character(key, v, false, cx)))))
        };
        let own = now.shape.body == 4;
        let called = self.character_on(cx).read(cx).world().companion_called();
        // A shape of its own is no body to choose: it is only there while the character has it.
        let bodies = BODIES[..4].iter().enumerate().map(|(i, v)| {
            let name = if *v == "swarm" { "Cubes".into() } else { label(v) };
            self.choice(("body", i), name, now.shape.body as usize == i).on_click(cx.listener(move |a, _, _, cx| {
                if own {
                    a.character.sure = Some(v);
                    return cx.notify();
                }
                a.change_to(design::with_body(&a.character.text, v), false, cx);
            }))
        });
        let hands = if !now.hands { 0 } else if now.shape.blocks { 2 } else { 1 };
        page.child(part("Start from", self.ready_ones(cx)))
            .child(part("Body", col().gap(px(8.)).child(wrap().when(own, |d| d.child(self.choice("body-own", "Its own", true))).children(bodies)).children(self.sure_of_body(now, cx))))
            .child(part("Colors", self.character_colors(now, cx)))
            .child(part("Finish", of("finish", &FINISHES, now.shape.finish)))
            .child(part("Eyes", of("eyes", &EYES, now.shape.eyes)))
            .child(part("On its head", of("headwear", &HEADWEAR, now.shape.headwear)))
            .child(part("Hands", of("hands", &HANDS, hands)))
            .children(self.character.fields.as_ref().map(|f| {
                part("Character", col().gap(px(4.)).child(self.slider("energy", "Energy", &f.energy, now.energy, cx)).child(self.slider("glow", "Glow", &f.glow, now.glow, cx)))
            }))
            .children(self.character.fields.as_ref().map(|f| {
                let ask = link(&t, "describe", format!("Ask {called}")).text_color(t.accent).on_click(cx.listener(|a, _, window, cx| a.describe_character(window, cx)));
                let field = self.character_field(&f.describe).w_full().key_context("Composer").on_action(cx.listener(|a, _: &Send, window, cx| a.describe_character(window, cx)));
                part("Describe one", col().gap(px(6.)).child(small(&t, format!("It goes to {called} as a message, and your conversation opens."))).child(field).child(row().ml(px(-8.)).child(ask)))
            }))
    }

    pub fn ready_ones(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        wrap().children(READY.iter().enumerate().map(|(i, text)| {
            let on = self.character.text == *text;
            let name = text.lines().find_map(|l| l.strip_prefix("name:")).unwrap_or("").trim();
            col()
                .id(("ready", i))
                .w(px(76.))
                .items_center()
                .py(px(6.))
                .rounded(t.round(8.))
                .border_1()
                .border_color(if on { t.accent } else { t.bg })
                .cursor_pointer()
                .hover(move |s| s.bg(t.hover))
                .child(self.small_picture(text, 56.))
                .child(small(&t, name).text_color(if on { t.text } else { t.muted }))
                .on_click(cx.listener(move |a, _, _, cx| a.choose_character(text.to_string(), None, cx)))
        }))
    }

    /// Before a shape of its own goes.
    fn sure_of_body(&self, now: &Design, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let body = self.character.sure.filter(|_| now.shape.body == 4)?;
        let yes = cx.listener(move |a: &mut App, _: &gpui::ClickEvent, _, cx| {
            // The one with the shape is among the last ones then, also if it was just changed.
            a.keep_character_now(cx);
            a.change_to(design::with_body(&a.character.text, body), false, cx);
        });
        let line = format!("{} has a shape of its own, which goes with another body. You find it again among the last ones.", now.name);
        Some(col().gap(px(4.)).child(small(&t, line)).child(
            row().ml(px(-8.)).child(link(&t, "body-yes", "Change the body").text_color(t.accent).on_click(yes)).child(link(&t, "body-no", "Keep it").on_click(cx.listener(|a, _, _, cx| {
                a.character.sure = None;
                cx.notify();
            }))),
        ))
    }

    fn character_colors(&self, now: &Design, cx: &Context<Self>) -> Div {
        let t = self.theme;
        // One color, or two halves.
        let dot = |id: (&'static str, usize), colors: [u32; 2], on: bool| -> Stateful<Div> {
            let half = |c: u32| div().w(px(12.)).h(px(24.)).bg(rgb(c));
            let round = t.round(6.);
            div()
                .id(id)
                .flex_none()
                .p(px(2.))
                .rounded(t.round(9.))
                .border_2()
                .border_color(if on { t.accent } else { t.bg })
                .cursor_pointer()
                .child(row().rounded(round).border_1().border_color(t.strong).child(half(colors[0]).rounded_l(round)).child(half(colors[1]).rounded_r(round)))
        };
        let pairs = PAIRS.iter().enumerate().map(|(i, [a, b])| {
            dot(("pair", i), [*a, *b], (now.color, now.light) == (*a, *b)).on_click(cx.listener(move |x, _, _, cx| {
                let text = design::with(&x.character.text, "color", &hex(*a));
                x.change_to(design::with(&text, "light", &hex(*b)), false, cx);
            }))
        });
        let lines = self.character.fields.iter().flat_map(|f| 0..f.colors.len()).map(|n| {
            let (key, is) = (COLOR_KEYS[n], if n == 0 { now.color } else { now.light });
            let dots = COLORS[n].iter().enumerate().map(|(i, c)| dot((key, i), [*c, *c], is == *c).on_click(cx.listener(move |a, _, _, cx| a.change_character(key, &hex(*c), false, cx))));
            let field = self.character.fields.as_ref().map(|f| self.character_field(&f.colors[n]).w(px(92.)));
            wrap().items_center().child(small(&t, ["Body", "Light"][n]).w(px(44.))).children(field).children(dots)
        });
        col().gap(px(6.)).child(wrap().children(pairs)).children(lines)
    }

    fn slider(&self, key: &'static str, name: &'static str, place: &Rc<Cell<Bounds<Pixels>>>, is: f32, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let (least, most) = range(key);
        let (k, place) = (((is - least) / (most - least)).clamp(0., 1.), place.clone());
        let track = div()
            .id(key)
            .relative()
            .flex_1()
            .max_w(px(260.))
            .h(px(28.))
            .cursor_pointer()
            .child(canvas(move |at, _, _| place.set(at), |_, _, _, _| {}).absolute().size_full())
            .child(div().absolute().top(px(12.)).w_full().h(px(4.)).rounded(t.round(2.)).bg(t.strong))
            .child(div().absolute().top(px(12.)).w(relative(k)).h(px(4.)).rounded(t.round(2.)).bg(t.accent))
            .child(div().absolute().top(px(6.)).left(relative(k)).ml(px(-8.)).size(px(16.)).rounded(t.round(8.)).bg(t.accent))
            .on_mouse_down(MouseButton::Left, cx.listener(move |a, e: &gpui::MouseDownEvent, _, cx| a.slides(key, e.position.x, cx)))
            .on_drag(Slide(key), |_, _, _, cx| cx.new(|_| Empty))
            .on_drag_move(cx.listener(move |a, e: &gpui::DragMoveEvent<Slide>, _, cx| {
                if e.drag(cx).0 == key {
                    a.slides(key, e.event.position.x, cx);
                }
            }));
        row().gap(px(10.)).child(small(&t, SharedString::from(name)).w(px(60.))).child(track)
    }

    fn slides(&mut self, key: &'static str, x: Pixels, cx: &mut Context<Self>) {
        let Some(at) = self.character.fields.as_ref().map(|f| if key == "energy" { f.energy.get() } else { f.glow.get() }) else { return };
        let ((least, most), k) = (range(key), ((x - at.left()) / at.size.width.max(px(1.))).clamp(0., 1.));
        let value = ((least + (most - least) * k) * 20.).round() / 20.;
        if self.character_now().is_some_and(|d| (if key == "energy" { d.energy } else { d.glow } - value).abs() > 0.001) {
            self.change_character(key, &format!("{value}"), false, cx);
        }
    }
}

/// As docs/avatar.md has it.
fn range(key: &str) -> (f32, f32) {
    if key == "energy" { (0.3, 1.8) } else { (0., 1.5) }
}

fn wrap() -> Div {
    div().flex().flex_row().flex_wrap().gap(px(6.))
}
