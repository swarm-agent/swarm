//! Who thinks with what: the model and its effort for the Orchestrator and for agents, from all
//! providers that are ready. A list can have hundreds, so it is searched and only drawn in part.

use std::rc::Rc;

use gpui::prelude::*;
use gpui::{AnyElement, Context, Corner, Div, ElementId, Entity, Focusable, FontWeight, MouseButton, MouseDownEvent, Pixels, SharedString, Stateful, UniformListScrollHandle, Window, anchored, deferred, div, point, px, uniform_list};

use super::Menu;
use super::parts::Tip;
use crate::app::App;
use crate::computers::key;
use crate::kit::*;
use crate::state::{ModelFor, Role, Swarm};
use crate::swarm::Provider;
use crate::text_input::TextInput;

/// So many of each provider are shown before somebody asks for more.
const FEW: usize = 6;
const LINE: f32 = 32.;
/// What the list in the bar leaves free of the window: the bar with a line below it, and the edges.
pub const BELOW: f32 = 170.;

/// In a box narrower than this the model has a line of its own, with Auto or Bypass, above the microphone and Send.
pub const NARROW: f32 = 360.;
/// In one narrower than this the computer of a new thread has one, so that the model keeps its room.
pub const APART: f32 = 560.;

/// The open list.
pub struct Picker {
    on: Entity<Swarm>,
    target: ModelFor,
    pub field: Entity<TextInput>,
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
pub fn tokens(n: i64) -> String {
    match n {
        0 => String::new(),
        1..1000 => n.to_string(),
        1..1_000_000 => format!("{}k", n / 1000),
        _ if n % 1_000_000 < 100_000 => format!("{}M", n / 1_000_000),
        _ => format!("{:.1}M", n as f64 / 1e6),
    }
}

fn dollars(d: f64) -> String {
    if d == 0. || (d * 100.).fract().abs() < 1e-6 && d.fract() != 0. { format!("${d:.2}") } else { format!("${d}") }
}

impl Swarm {
    /// The providers to choose from: first that of the chosen model, then the one in use.
    fn choices(&self, target: &ModelFor) -> Vec<(&String, &Provider)> {
        let (now, used) = (self.chosen_model(target).model, self.in_use());
        let of = now.split('/').next().unwrap_or("");
        let mut ready: Vec<_> = self.providers.iter().filter(|(_, p)| p.ready && !p.voice_only && !self.signed_out).collect();
        ready.sort_by_key(|(key, _)| if *key == of { 0 } else if **key == used { 1 } else { 2 });
        ready
    }

    /// The model with how hard it thinks, and whether it cannot work now.
    fn model_label(&self, target: &ModelFor) -> (String, bool) {
        let now = self.chosen_model(target);
        let lost = self.model_unavailable(&now.model);
        let mut label = if now.model.is_empty() { "Choose a model".into() } else { self.model_name(&now.model) };
        if !now.effort.is_empty() {
            label.push_str(&format!(" · {}", now.effort));
        }
        (if lost { format!("Not ready · {label}") } else { label }, lost)
    }

    /// What a search in the models finds; `only` is one provider.
    fn lines(&self, target: &ModelFor, search: &str, only: Option<&str>) -> Vec<Line> {
        let words: Vec<String> = search.to_lowercase().split_whitespace().map(str::to_string).collect();
        let (now, best) = (self.chosen_model(target).model, self.recommended(target.role()).model);
        // Both by the name they have in the list.
        let [now, best] = [now, best].map(|id| self.model(&id).map_or(id, |m| m.id.clone()));
        let ready: Vec<_> = self.choices(target).into_iter().filter(|(key, _)| only.is_none_or(|o| o == *key)).collect();
        let mut all = vec![];
        for (key, p) in &ready {
            let mut found: Vec<_> = p.models.iter().filter(|m| {
                let text = format!("{} {} {}", m.name, m.id, p.name).to_lowercase();
                words.iter().all(|w| text.contains(w))
            }).collect();
            if found.is_empty() {
                continue;
            }
            all.push(Line::Provider(p.name.clone()));
            let most = if only.is_none() && words.is_empty() && ready.len() > 1 && found.len() > FEW + 1 { FEW } else { found.len() };
            // The chosen one is always among the few.
            if let Some(i) = found.iter().position(|m| m.id == now).filter(|i| *i >= most) {
                found.swap(most - 1, i);
            }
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
        let target = ModelFor::Setting(role);
        let picker = self.picker(on, &target);
        let many = s.providers.values().filter(|p| p.ready && !p.voice_only).count() > 1;
        let of = s.provider_of(&now.model);
        let lost = s.model_unavailable(&now.model).then(|| {
            let name = of.map_or("Its provider".to_string(), |p| p.name.clone());
            small(&t, format!("{name} is not ready on {}, so this model cannot work. Choose another one, or connect it.", s.place.computer())).text_color(t.err)
        });
        let label = match of {
            _ if now.model.is_empty() => "Choose a model".to_string(),
            Some(p) if many => format!("{} · {}", s.model_name(&now.model), p.name),
            _ => s.model_name(&now.model),
        };
        let (open, to, choose) = (picker.is_some(), on.clone(), target.clone());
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
                            .on_click(cx.listener(move |a, _, window, cx| if open { a.close_models(window, cx) } else { a.ask_model(&to, choose.clone(), window, cx) })),
                    ),
            )
            .children(lost)
            .children(picker.map(|p| self.models(p, false, cx)))
            .children(self.efforts(on, &target, n, cx))
    }

    fn picker(&self, on: &Entity<Swarm>, target: &ModelFor) -> Option<&Picker> {
        self.picking.as_ref().filter(|p| p.on == *on && p.target == *target)
    }

    /// The model of the thread or the agent that is open. That of the agents is in its list, and
    /// only stands here too, below or beside, when it keeps them from working. Auto or Bypass is right of the model.
    pub fn model_buttons(&self, width: Pixels, cx: &Context<Self>) -> Div {
        let s = self.swarm.read(cx);
        let (target, next) = (s.composer_model(), ModelFor::NextAgents(s.open.clone()));
        let narrow = width < px(NARROW);
        let bar = if narrow { col().w_full() } else { row().flex_1() }.min_w_0().gap(px(2.));
        // In a line of its own a button is as wide as its words.
        let one = |b: Stateful<Div>| if narrow { row().w_full().min_w_0().child(b).into_any_element() } else { b.into_any_element() };
        let first = |b: Stateful<Div>| {
            let bypass = self.bypass_button(cx);
            if narrow { bar.child(row().w_full().min_w_0().gap(px(2.)).child(b).children(bypass)) } else { bar.child(b).children(bypass) }
        };
        if matches!(target, ModelFor::Companion(_)) {
            return first(self.model_button(s.world().companion_name(), target, false, cx));
        }
        if matches!(target, ModelFor::Agent(_)) {
            return first(self.model_button("Agent", target, width >= px(500.), cx));
        }
        let lost = |target| s.model_label(target).1;
        let warn = lost(&next) && !lost(&target);
        first(self.model_button("Orchestrator", target, false, cx)).when(warn, |d| d.child(one(self.model_button("Agents", next, false, cx))))
    }

    fn model_button(&self, role: impl Into<SharedString>, target: ModelFor, show_role: bool, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let role: SharedString = role.into();
        let on = self.swarm.clone();
        let s = on.read(cx);
        let (mut label, lost) = s.model_label(&target);
        // The button of a thread opened the list for agents too.
        let open = self.picking.as_ref().is_some_and(|p| p.on == on && (p.target == target || matches!(target, ModelFor::Lead(_)) && p.target == ModelFor::NextAgents(s.open.clone())));
        let tip = vec![role.clone(), label.clone().into()];
        if matches!(target, ModelFor::NextAgents(_)) {
            label = "Agents not ready".into();
        }
        let arrow = if open { "▴" } else { "▾" };
        let [a, b, c] = [&label, arrow, &role].map(|text| wide(&t, 13., text, cx));
        let all = a + b + px(5. + 2. * 6.) + if show_role { c + px(5.) } else { px(0.) };
        let (to, choose) = (on.clone(), target.clone());
        row()
            .id(ElementId::Name(role.clone()))
            // Both get the same room, and what one does not need goes to the other.
            .flex_1()
            .min_w_0()
            .max_w(all)
            .px(px(6.))
            .h(px(32.))
            .gap(px(5.))
            .rounded(t.round(6.))
            .text_size(px(13.))
            .text_color(if lost { t.err } else { t.text })
            .when(open, |d| d.bg(t.pick))
            .when(show_role, |d| d.child(div().flex_none().text_color(t.faint).child(role)))
            .child(cut(13., label))
            .child(div().flex_none().text_color(t.faint).child(arrow))
            .tooltip(move |_, cx| cx.new(|_| Tip(t, tip.clone())).into())
            .cursor_pointer()
            .hover(move |s| s.bg(t.hover))
            // A list that is open takes the next click for itself, only to close. This comes before it.
            .when(self.picking.is_some() && !open, |d| {
                d.capture_any_mouse_down(cx.listener(move |a, e: &MouseDownEvent, window, cx| {
                    if e.button == MouseButton::Left {
                        a.ask_model(&to, choose.clone(), window, cx);
                        cx.stop_propagation();
                    }
                }))
            })
            .on_click(cx.listener(move |a, _, window, cx| {
                if open { a.close_models(window, cx) } else { a.ask_model(&on, target.clone(), window, cx) }
            }))
    }

    /// The list floats from the top edge of the composer, not in the conversation's layout.
    pub fn model_popup(&self, width: Pixels, height: Pixels, cx: &Context<Self>) -> Option<Div> {
        let p = self.picking.as_ref()?;
        let s = self.swarm.read(cx);
        if p.on != self.swarm || !(p.target == s.composer_model() || p.target == ModelFor::NextAgents(s.open.clone())) {
            return None;
        }
        let t = self.theme;
        let popup = panel(&t)
            .id("model-popup")
            // It is drawn after the rest of the window, and what it is in gives it no color or font then.
            .text_color(t.text)
            .font_family(t.font())
            .w(width)
            .max_h(height - px(BELOW))
            .p(px(12.))
            .gap(px(10.))
            .border_color(t.strong)
            .shadow_lg()
            .occlude()
            .on_mouse_down_out(cx.listener(|a, _, window, cx| {
                a.close_models(window, cx);
                cx.stop_propagation();
            }))
            .children(self.whose(p, width, cx))
            .child(self.models(p, width < px(430.), cx).min_h_0())
            .children(self.efforts(&p.on, &p.target, 0, cx));
        Some(div().absolute().top_0().left_0().w_full().child(deferred(
            anchored().anchor(Corner::BottomLeft).snap_to_window().offset(point(px(0.), px(-6.))).child(popup),
        )))
    }

    /// Above the list of a thread: its model and that of its agents. A click on one changes that one.
    fn whose(&self, picker: &Picker, width: Pixels, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let s = picker.on.read(cx);
        let lead = s.composer_model();
        if matches!(lead, ModelFor::Agent(_) | ModelFor::Companion(_)) {
            return None;
        }
        let one = |role: &'static str, target: ModelFor| {
            let ((label, lost), on, now) = (s.model_label(&target), picker.on.clone(), picker.target == target);
            col()
                .id(("whose", target.role() as usize))
                .min_w_0()
                .px(px(10.))
                .py(px(5.))
                .rounded(t.round(8.))
                .border_1()
                .border_color(if now { t.strong } else { t.line })
                .child(small(&t, role))
                .child(cut(14., label).w_full().when(lost, |d| d.text_color(t.err)))
                .map(|d| match now {
                    true => d.bg(t.pick),
                    false => d.cursor_pointer().hover(move |s| s.bg(t.hover)).on_click(cx.listener(move |a, _, window, cx| a.ask_model(&on, target.clone(), window, cx))),
                })
        };
        let both = [one("Orchestrator", lead), one("Agents", ModelFor::NextAgents(s.open.clone()))];
        Some(if width < px(NARROW) { col().gap(px(6.)).children(both) } else { row().gap(px(8.)).children(both.map(|d| d.flex_1())) }.flex_none())
    }

    fn efforts(&self, on: &Entity<Swarm>, target: &ModelFor, n: usize, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let s = on.read(cx);
        let now = s.chosen_model(target);
        let model = s.model(&now.model).filter(|m| !m.efforts.is_empty())?;
        let in_bar = !matches!(target, ModelFor::Setting(_));
        let levels = in_bar.then(String::new).into_iter().chain(model.efforts.iter().cloned());
        Some(row().flex_none().flex_wrap().gap(px(6.)).child(small(&t, "Thinking").pr(px(6.))).children(levels.enumerate().map(|(i, e)| {
            let (on, target) = (on.clone(), target.clone());
            let label = if e.is_empty() { "Default".into() } else { e.clone() };
            self.choice(("effort", n * 100 + i), label, e == now.effort).on_click(cx.listener(move |_, _, _, cx| on.update(cx, |s, cx| s.choose_effort(&target, &e, cx))))
        })))
    }

    /// The field to search in, the providers, and what was found.
    fn models(&self, picker: &Picker, compact: bool, cx: &Context<Self>) -> Div {
        let on = &picker.on;
        let t = self.theme;
        let s = on.read(cx);
        let ready = s.choices(&picker.target);
        let search = picker.field.read(cx).text();
        let lines = Rc::new(s.lines(&picker.target, &search, picker.only.as_deref()));
        let paid = !compact && lines.iter().any(|l| matches!(l, Line::Model { about, .. } if about.contains('$')));
        let of = |i: usize, name: String, to: Option<String>| {
            self.choice(("of", i), name, picker.only == to).on_click(cx.listener(move |a, _, _, cx| {
                if let Some(p) = &mut a.picking {
                    p.only = to.clone();
                    p.scroll.scroll_to_item(0, gpui::ScrollStrategy::Top);
                }
                cx.notify();
            }))
        };
        let chips = (ready.len() > 1).then(|| div().id("model-providers").flex().flex_none().flex_wrap().gap(px(6.)).max_h(px(78.)).overflow_y_scroll().child(of(0, "All".into(), None)).children(ready.iter().enumerate().map(|(i, (key, p))| of(i + 1, p.name.clone(), Some(key.to_string())))));
        let (n, first, to, target) = (lines.len(), !search.trim().is_empty(), on.clone(), picker.target.clone());
        let list = uniform_list("models", n, cx.processor(move |a, range: std::ops::Range<usize>, _, cx| range.map(|i| a.model_line(&to, &target, i, &lines[i], first && i == 1, compact, cx)).collect::<Vec<_>>()));
        col()
            .gap(px(10.))
            .key_context("Composer")
            .on_action(cx.listener(|a, _: &crate::app::Send, window, cx| {
                cx.stop_propagation();
                a.take_first(window, cx);
            }))
            .child(row().flex_none().px(px(10.)).py(px(6.)).rounded(t.round(8.)).bg(t.bg).border_1().border_color(t.strong).overflow_hidden().text_size(px(14.)).child(picker.field.clone()))
            .children(chips)
            .map(|d| match n {
                0 if ready.is_empty() => d.child(small(&t, "Connect a provider first.")),
                0 => d.child(small(&t, "No model is called that.")),
                _ => d.child(list.h(px(LINE * n.min(10) as f32)).min_h_0().w_full().track_scroll(picker.scroll.clone())),
            })
            .when(paid, |d| d.child(small(&t, "How much text it holds, and dollars for a million tokens, read and written.")))
    }

    fn model_line(&self, on: &Entity<Swarm>, target: &ModelFor, i: usize, line: &Line, first: bool, compact: bool, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let base = row().w_full().h(px(LINE)).px(px(10.)).gap(px(10.)).rounded(t.round(7.));
        match line {
            Line::Provider(name) => base.child(small(&t, name.clone()).font_weight(FontWeight::BOLD)).into_any_element(),
            Line::Model { id, name, about, now, best } => {
                let (on, target, id) = (on.clone(), target.clone(), id.clone());
                base.id(("pick", i))
                    .cursor_pointer()
                    .when(first, |d| d.bg(t.fill))
                    .when(*now, |d| d.bg(t.pick))
                    .hover(move |s| s.bg(t.hover))
                    .child(cut(14., name.clone()))
                    .when(*best && !compact, |d| d.child(small(&t, "Recommended").flex_none().text_color(t.ok)))
                    .when(!compact, |d| d.child(small(&t, about.clone()).flex_none()))
                    .child(div().flex_none().w(px(12.)).text_size(px(13.)).text_color(t.accent).when(*now, |d| d.child("✓")))
                    .on_click(cx.listener(move |a, _, window, cx| {
                        on.update(cx, |s, cx| s.choose_model(&target, &id, cx));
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

    fn ask_model(&mut self, on: &Entity<Swarm>, target: ModelFor, window: &mut Window, cx: &mut Context<Self>) {
        let n = on.read(cx).providers.values().filter(|p| p.ready && !on.read(cx).signed_out).map(|p| p.models.len()).sum();
        let colors = self.theme.input();
        let field = cx.new(|cx| TextInput::new(format!("Search in {}", count(n, "model")), colors, cx).one_line());
        window.focus(&field.focus_handle(cx));
        self.menu = Menu::Closed;
        on.update(cx, |s, cx| s.look_at_providers(cx)).detach();
        let scroll = UniformListScrollHandle::new();
        if let Some(i) = on.read(cx).lines(&target, "", None).iter().position(|l| matches!(l, Line::Model { now: true, .. })) {
            scroll.scroll_to_item(i, gpui::ScrollStrategy::Center);
        }
        self.picking = Some(Picker { on: on.clone(), target, field, only: None, scroll });
        cx.notify();
    }

    pub fn close_models(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.picking = None;
        self.give_back_keys(window, cx);
    }

    /// Enter takes the first one that was found.
    fn take_first(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let Some(p) = &self.picking else { return };
        let (on, target, search) = (p.on.clone(), p.target.clone(), p.field.read(cx).text());
        if search.trim().is_empty() {
            return;
        }
        let first = on.read(cx).lines(&target, &search, p.only.as_deref()).into_iter().find_map(|l| if let Line::Model { id, .. } = l { Some(id) } else { None });
        if let Some(id) = first {
            on.update(cx, |s, cx| s.choose_model(&target, &id, cx));
            self.close_models(window, cx);
        }
    }
}
