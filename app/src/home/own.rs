//! The themes that the person makes, and the font. Each change is seen at once, so there is nothing to save.

use gpui::prelude::*;
use gpui::{Context, Div, Entity, Focusable, Window, div, px, rgb};

use crate::app::{App, Send};
use crate::kit::*;
use crate::state::{Look, OWN, OWN_NAME, Own};
use crate::text_input::TextInput;
use crate::theme::{hex, to_hex};

/// The three colors, each with some to click.
const COLORS: [(&str, [u32; 10]); 3] = [
    ("Background", [0x101113, 0x12211a, 0x0f1c2e, 0x211a2e, 0x2a1a17, 0xffffff, 0xf7f1e3, 0xe8f1e6, 0xe6eef7, 0xf7e8ea]),
    ("Text", [0xffffff, 0xececee, 0xf3e9d8, 0xd9ead9, 0xd6e4f5, 0x000000, 0x1f1f22, 0x2e241a, 0x17301f, 0x16263d]),
    ("Accent", [0x8fbbe0, 0x6fd3c0, 0x8fd18a, 0xf0c35a, 0xf39a5b, 0xf08585, 0xe58fc4, 0xb9a7f7, 0x2f6fe0, 0xa8481f]),
];

/// The open form.
pub struct Styling {
    id: String,
    name: Entity<TextInput>,
    colors: [Entity<TextInput>; 3],
}

impl Styling {
    pub fn fields(&self) -> impl Iterator<Item = &Entity<TextInput>> {
        [&self.name].into_iter().chain(&self.colors)
    }
}

fn color(o: &mut Own, i: usize) -> &mut String {
    [&mut o.bg, &mut o.text, &mut o.accent].into_iter().nth(i).expect("one of three")
}

fn typed(field: &Entity<TextInput>, cx: &gpui::App) -> String {
    field.read(cx).text().trim().to_lowercase()
}

impl App {
    /// The own theme that is on.
    fn own_now(&self) -> Option<Own> {
        let Look { theme, own, .. } = self.look();
        own.into_iter().find(|o| self.theme.id.is_empty() && o.id == theme)
    }

    /// To make one, and to change or delete the one that is on.
    pub fn own_line(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let now = self.own_now();
        let sure = now.as_ref().is_some_and(|o| self.removing.as_ref() == Some(&o.id));
        row()
            .gap(px(6.))
            .child(small(&t, "Your own").w(px(76.)))
            .when(self.look().own.len() < OWN, |d| d.child(chip(&t, "own-new", "New theme").on_click(cx.listener(|a, _, window, cx| a.new_own(window, cx)))))
            .when(now.is_some() && self.styling.is_none(), |d| d.child(link(&t, "own-change", "Change").on_click(cx.listener(|a, _, window, cx| a.change_own(window, cx)))))
            .when_some(now.filter(|_| !sure), |d, o| {
                d.child(link(&t, "own-delete", "Delete").on_click(cx.listener(move |a, _, _, cx| {
                    a.removing = Some(o.id.clone());
                    cx.notify();
                })))
            })
            .when(sure, |d| {
                d.child(link(&t, "own-sure", "Delete it").text_color(t.err).on_click(cx.listener(|a, _, window, cx| a.delete_own(window, cx)))).child(link(&t, "own-keep", "Keep").on_click(cx.listener(|a, _, _, cx| {
                    a.removing = None;
                    cx.notify();
                })))
            })
    }

    pub fn font_line(&self, cx: &Context<Self>) -> Div {
        let now = self.look().font;
        let one = |(name, to): (&'static str, &'static str)| self.choice(("font", to.len()), name, now == to).on_click(cx.listener(move |a, _, _, cx| a.set_look(|l| l.font = to.into(), cx)));
        row().gap(px(6.)).child(small(&self.theme, "Font").w(px(76.))).children([("As the theme", ""), ("Lato", "lato"), ("JetBrains Mono", "jetbrains")].map(one))
    }

    pub fn own_form(&self, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let form = self.styling.as_ref()?;
        let line = |name: &'static str, field: &Entity<TextInput>, wide: f32| {
            row().gap(px(10.)).child(small(&t, name).w(px(90.))).child(div().flex_none().w(px(wide)).px(px(10.)).py(px(5.)).rounded(t.round(8.)).bg(t.bg).border_1().border_color(t.line).text_size(px(14.)).child(field.clone()))
        };
        let colors = COLORS.iter().zip(&form.colors).enumerate().map(|(i, ((name, some), field))| {
            let now = hex(&typed(field, cx));
            let dots = some.iter().map(|c| {
                let (c, field) = (*c, field.clone());
                let dot = div().size(px(18.)).rounded(t.round(5.)).border_1().border_color(t.strong).bg(rgb(c));
                div().id((*name, c as usize)).p(px(2.)).rounded(t.round(8.)).border_2().border_color(if now == Some(c) { t.accent } else { t.card }).cursor_pointer().child(dot).on_click(cx.listener(move |_, _, _, cx| field.update(cx, |f, cx| f.set_text(format!("#{c:06x}"), cx))))
            });
            line(name, field, 100.).child(row().flex_1().min_w_0().flex_wrap().children(dots)).id(("own-color", i))
        });
        let whole = form.colors.iter().all(|f| hex(&typed(f, cx)).is_some());
        let about = if whole { "What could not be read is made lighter or darker, as far as needed." } else { "A color is # and six digits or letters from a to f, such as #2f6fe0." };
        Some(
            panel(&t)
                .p(px(14.))
                .gap(px(8.))
                .key_context("Composer")
                .on_action(cx.listener(|a, _: &Send, window, cx| a.close_own(window, cx)))
                .child(line("Name", &form.name, 240.))
                .children(colors)
                .child(row().gap(px(8.)).child(small(&t, about).flex_1().min_w_0()).child(link(&t, "own-done", "Done").text_color(t.accent).on_click(cx.listener(|a, _, window, cx| a.close_own(window, cx))))),
        )
    }

    /// It begins with the colors that are there now.
    fn new_own(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let (look, t) = (self.look(), self.theme);
        let free = |is: &dyn Fn(&Own, usize) -> bool| (1..).find(|n| !look.own.iter().any(|o| is(o, *n))).unwrap_or(1);
        let id = format!("own-{}", free(&|o, n| o.id == format!("own-{n}")));
        let called = |n| if n == 1 { "My theme".to_string() } else { format!("My theme {n}") };
        let name = called(free(&|o, n| o.name == called(n)));
        let [bg, text, accent] = [t.bg, t.text, t.accent].map(to_hex);
        self.set_look(
            |l| {
                l.theme = id.clone();
                l.own.push(Own { id, name, bg, text, accent });
            },
            cx,
        );
        self.change_own(window, cx);
    }

    fn change_own(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let Some(mut now) = self.own_now() else { return };
        let colors = self.theme.input();
        let mut field = |hint: &'static str, text: String, most: usize| {
            let field = cx.new(|cx| TextInput::new(hint, colors, cx).one_line().at_most(most));
            field.update(cx, |f, cx| f.set_text(text, cx));
            cx.observe(&field, |a, _, cx| a.own_typed(cx)).detach();
            field
        };
        let name = field("Its name", now.name.clone(), OWN_NAME);
        let colors = [0, 1, 2].map(|i| field("#2f6fe0", color(&mut now, i).clone(), 7));
        name.update(cx, |f, cx| f.choose_all(cx));
        window.focus(&name.focus_handle(cx));
        self.removing = None;
        self.styling = Some(Styling { id: now.id, name, colors });
        cx.notify();
    }

    /// What is whole counts at once. The rest stays as it was.
    fn own_typed(&mut self, cx: &mut Context<Self>) {
        let (Some(form), Some(now)) = (&self.styling, self.own_now()) else { return };
        let mut new = now.clone();
        let name = form.name.read(cx).text().trim().to_string();
        if !name.is_empty() {
            new.name = name;
        }
        for (i, field) in form.colors.iter().enumerate() {
            let text = typed(field, cx);
            if hex(&text).is_some() {
                *color(&mut new, i) = text;
            }
        }
        if form.id == now.id && new != now {
            self.set_look(|l| l.own.iter_mut().filter(|o| o.id == new.id).for_each(|o| *o = new.clone()), cx);
        } else {
            cx.notify();
        }
    }

    /// The look is another one, perhaps not from the form: it closes if its theme is not on any more, and else has what is kept.
    pub fn fill_own(&mut self, cx: &mut Context<Self>) {
        let look = self.look();
        let Some(form) = &self.styling else { return };
        let Some(mut now) = look.own.into_iter().find(|o| o.id == form.id && o.id == look.theme) else {
            self.styling = None;
            return;
        };
        let name = now.name.clone();
        let colors = form.colors.iter().enumerate().map(|(i, f)| (f, color(&mut now, i).to_lowercase()));
        for (field, text) in colors.chain([(&form.name, name)]) {
            if !field.read(cx).text().trim().eq_ignore_ascii_case(&text) {
                field.update(cx, |f, cx| f.set_text(text, cx));
            }
        }
    }

    pub fn close_own(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.styling = None;
        window.focus(&self.focus);
        cx.notify();
    }

    fn delete_own(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let Some(now) = self.own_now() else { return };
        self.removing = None;
        self.set_look(
            |l| {
                l.own.retain(|o| o.id != now.id);
                l.theme = "graphite".into();
            },
            cx,
        );
        window.focus(&self.focus);
    }
}
