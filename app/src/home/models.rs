//! Who thinks with what: the model and its effort for the Orchestrator and for agents, from all
//! providers that are ready. A list can have hundreds, so it is searched and only drawn in part.

use std::rc::Rc;

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, Entity, Focusable, FontWeight, UniformListScrollHandle, Window, div, px, uniform_list};

use crate::app::App;
use crate::computers::key;
use crate::kit::*;
use crate::state::{Role, Swarm};
use crate::text_input::TextInput;

/// So many of each provider are shown before somebody asks for more.
const FEW: usize = 6;
const LINE: f32 = 32.;

/// The open list.
pub struct Picker {
    pub role: Role,
    field: Entity<TextInput>,
    /// The provider whose models are shown alone.
    only: Option<String>,
    scroll: UniformListScrollHandle,
}

/// One line of the list. All are equally high.
enum Line {
    Provider(String),
    Model { id: String, name: String, about: String, now: bool, best: bool },
    /// The rest of a provider.
    More(String, usize),
}

/// 200000 as people say it.
fn tokens(n: i64) -> String {
    match n {
        0 => String::new(),
        1..1_000_000 => format!("{}k", n / 1000),
        _ if n % 1_000_000 < 100_000 => format!("{}M", n / 1_000_000),
        _ => format!("{:.1}M", n as f64 / 1e6),
    }
}

fn dollars(d: f64) -> String {
    if d == 0. || (d * 100.).fract().abs() < 1e-6 && d.fract() != 0. { format!("${d:.2}") } else { format!("${d}") }
}

impl Swarm {
    /// What a search in the models finds; `only` is one provider.
    fn lines(&self, role: Role, search: &str, only: Option<&str>) -> Vec<Line> {
        let words: Vec<String> = search.to_lowercase().split_whitespace().map(str::to_string).collect();
        let (now, best) = (self.agent(role).0.model, self.recommended(role).model);
        let ready: Vec<_> = self.providers.iter().filter(|(key, p)| p.ready && only.is_none_or(|o| o == *key)).collect();
        let mut all = vec![];
        for (key, p) in &ready {
            let found: Vec<_> = p.models.iter().filter(|m| {
                let text = format!("{} {} {}", m.name, m.id, p.name).to_lowercase();
                words.iter().all(|w| text.contains(w))
            }).collect();
            if found.is_empty() {
                continue;
            }
            all.push(Line::Provider(p.name.clone()));
            let most = if only.is_none() && words.is_empty() && ready.len() > 1 && found.len() > FEW + 1 { FEW } else { found.len() };
            for m in &found[..most] {
                // With a key each use is paid for. What a plan covers has no price.
                let price = self.prices.get(&m.price).filter(|_| p.connect == "key").map(|(read, write)| format!("{} / {}", dollars(*read), dollars(*write)));
                let about = Some(tokens(m.context)).filter(|c| !c.is_empty()).into_iter().chain(price).collect::<Vec<_>>().join("   ");
                all.push(Line::Model { id: m.id.clone(), name: m.name.clone(), about, now: m.id == now, best: m.id == best });
            }
            if most < found.len() {
                all.push(Line::More(key.to_string(), found.len()));
            }
        }
        all
    }
}

impl App {
    /// Both, one below the other.
    pub fn roles(&self, on: &Entity<Swarm>, cx: &Context<Self>) -> Div {
        col().gap(px(8.)).child(self.role(on, Role::Orchestrator, cx)).child(self.role(on, Role::Agents, cx))
    }

    fn role(&self, on: &Entity<Swarm>, role: Role, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = on.read(cx);
        let (now, about) = s.agent(role);
        let (name, what, n) = match role {
            Role::Orchestrator => ("Orchestrator", "Talks to you and hands out the work", 0),
            Role::Agents => ("Agents", "Do the work", 1),
        };
        let picker = self.picking.as_ref().filter(|p| p.role == role);
        let efforts = s.model(&now.model).map(|m| m.efforts.clone()).unwrap_or_default();
        let pick = now.effort.clone();
        let many = s.providers.values().filter(|p| p.ready).count() > 1;
        let of = s.provider_of(&now.model);
        let lost = (!now.model.is_empty() && s.example.is_none() && !s.providers.is_empty() && of.is_none_or(|p| !p.ready)).then(|| {
            let name = of.map_or("Its provider".to_string(), |p| p.name.clone());
            small(&t, format!("{name} is not ready on {}, so this model cannot work. Choose another one, or connect it.", s.place.computer())).text_color(t.err)
        });
        let label = match of {
            _ if now.model.is_empty() => "Choose a model".to_string(),
            Some(p) if many => format!("{} · {}", s.model_name(&now.model), p.name),
            _ => s.model_name(&now.model),
        };
        let (open, to) = (picker.is_some(), on.clone());
        panel(&t)
            .relative()
            .child(self.shown.keep(key(on, &format!("models/{}", role.key())), open, self.scrolls()))
            .p(px(16.))
            .gap(px(12.))
            .child(
                row()
                    .gap(px(12.))
                    .child(col().flex_1().min_w_0().child(div().text_size(px(15.)).font_weight(FontWeight::BOLD).child(name)).child(small(&t, what)))
                    .when(!now.model.is_empty(), |d| d.child(small(&t, about).flex_none()))
                    .child(
                        self.choice(("model", n), "", false)
                            .text_color(t.text)
                            .flex()
                            .max_w(px(300.))
                            .child(row().gap(px(8.)).child(div().min_w_0().truncate().child(label)).child(div().flex_none().child(if open { "▴" } else { "▾" })))
                            .on_click(cx.listener(move |a, _, window, cx| if open { a.close_models(window, cx) } else { a.ask_model(&to, role, window, cx) })),
                    ),
            )
            .children(lost)
            .children(picker.map(|p| self.models(on, p, cx)))
            .when(!efforts.is_empty(), |d| {
                d.child(row().flex_wrap().gap(px(6.)).child(small(&t, "Thinking").pr(px(6.))).children(efforts.into_iter().enumerate().map(|(i, e)| {
                    let (on, to) = (on.clone(), e.clone());
                    self.choice(("effort", n * 100 + i), e.clone(), e == pick).on_click(cx.listener(move |_, _, _, cx| on.update(cx, |s, cx| s.choose_effort(role, &to, cx))))
                })))
            })
    }

    /// The field to search in, the providers, and what was found.
    fn models(&self, on: &Entity<Swarm>, picker: &Picker, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = on.read(cx);
        let ready: Vec<_> = s.providers.iter().filter(|(_, p)| p.ready).collect();
        let search = picker.field.read(cx).text();
        let lines = Rc::new(s.lines(picker.role, &search, picker.only.as_deref()));
        let paid = lines.iter().any(|l| matches!(l, Line::Model { about, .. } if about.contains('$')));
        let of = |i: usize, name: String, to: Option<String>| {
            self.choice(("of", i), name, picker.only == to).on_click(cx.listener(move |a, _, _, cx| {
                if let Some(p) = &mut a.picking {
                    p.only = to.clone();
                    p.scroll.scroll_to_item(0, gpui::ScrollStrategy::Top);
                }
                cx.notify();
            }))
        };
        let chips = (ready.len() > 1).then(|| div().flex().flex_wrap().gap(px(6.)).child(of(0, "All".into(), None)).children(ready.iter().enumerate().map(|(i, (key, p))| of(i + 1, p.name.clone(), Some(key.to_string())))));
        let (n, role, first, to, enter) = (lines.len(), picker.role, !search.trim().is_empty(), on.clone(), on.clone());
        let list = uniform_list("models", n, cx.processor(move |a, range: std::ops::Range<usize>, _, cx| range.map(|i| a.model_line(&to, role, i, &lines[i], first && i == 1, cx)).collect::<Vec<_>>()));
        col()
            .gap(px(10.))
            .key_context("Composer")
            .on_action(cx.listener(move |a, _: &crate::app::Send, window, cx| a.take_first(&enter, window, cx)))
            .child(row().px(px(10.)).py(px(6.)).rounded(t.round(8.)).bg(t.bg).border_1().border_color(t.strong).overflow_hidden().text_size(px(14.)).child(picker.field.clone()))
            .children(chips)
            .map(|d| match n {
                0 if ready.is_empty() => d.child(small(&t, "Connect a provider first.")),
                0 => d.child(small(&t, "No model is called that.")),
                _ => d.child(list.h(px(LINE * n.min(10) as f32)).w_full().track_scroll(picker.scroll.clone())),
            })
            .when(paid, |d| d.child(small(&t, "How much text it holds, and dollars for a million tokens, read and written.")))
    }

    fn model_line(&self, on: &Entity<Swarm>, role: Role, i: usize, line: &Line, first: bool, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let base = row().w_full().h(px(LINE)).px(px(10.)).gap(px(10.)).rounded(t.round(7.));
        match line {
            Line::Provider(name) => base.child(small(&t, name.clone()).font_weight(FontWeight::BOLD)).into_any_element(),
            Line::Model { id, name, about, now, best } => {
                let (on, id) = (on.clone(), id.clone());
                base.id(("pick", i))
                    .cursor_pointer()
                    .when(first, |d| d.bg(t.fill))
                    .when(*now, |d| d.bg(t.pick))
                    .hover(move |s| s.bg(t.hover))
                    .child(cut(14., name.clone()))
                    .when(*best, |d| d.child(small(&t, "Recommended").flex_none().text_color(t.ok)))
                    .child(small(&t, about.clone()).flex_none())
                    .child(div().flex_none().w(px(12.)).text_size(px(13.)).text_color(t.accent).when(*now, |d| d.child("✓")))
                    .on_click(cx.listener(move |a, _, window, cx| {
                        on.update(cx, |s, cx| s.choose_model(role, &id, cx));
                        a.close_models(window, cx);
                    }))
                    .into_any_element()
            }
            Line::More(key, n) => {
                let key = key.clone();
                base.id(("more", i))
                    .cursor_pointer()
                    .hover(move |s| s.bg(t.hover))
                    .child(small(&t, format!("Show all {n}")).text_color(t.accent))
                    .on_click(cx.listener(move |a, _, _, cx| {
                        if let Some(p) = &mut a.picking {
                            p.only = Some(key.clone());
                            p.scroll.scroll_to_item(0, gpui::ScrollStrategy::Top);
                        }
                        cx.notify();
                    }))
                    .into_any_element()
            }
        }
    }

    fn ask_model(&mut self, on: &Entity<Swarm>, role: Role, window: &mut Window, cx: &mut Context<Self>) {
        let n = on.read(cx).providers.values().filter(|p| p.ready).map(|p| p.models.len()).sum();
        let colors = self.theme.input();
        let field = cx.new(|cx| TextInput::new(format!("Search in {}", count(n, "model")), colors, cx).one_line());
        window.focus(&field.focus_handle(cx));
        self.picking = Some(Picker { role, field, only: None, scroll: UniformListScrollHandle::new() });
        cx.notify();
    }

    pub fn close_models(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.picking = None;
        self.give_back_keys(window, cx);
    }

    /// Enter takes the first one that was found.
    fn take_first(&mut self, on: &Entity<Swarm>, window: &mut Window, cx: &mut Context<Self>) {
        let Some(p) = &self.picking else { return };
        let (role, search) = (p.role, p.field.read(cx).text());
        if search.trim().is_empty() {
            return;
        }
        let first = on.read(cx).lines(role, &search, p.only.as_deref()).into_iter().find_map(|l| if let Line::Model { id, .. } = l { Some(id) } else { None });
        if let Some(id) = first {
            on.update(cx, |s, cx| s.choose_model(role, &id, cx));
            self.close_models(window, cx);
        }
    }
}
