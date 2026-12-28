//! What the person wants to get done, above the conversation of the companion: where it stands, what waits for them,
//! and its threads. Swarm keeps the goals, see docs/api.md.

use gpui::prelude::*;
use gpui::{ClickEvent, Context, Div, Entity, Focusable, FontWeight, Pixels, ScrollHandle, Size, Stateful, Window, div, px};
use serde_json::{Value, json};

use super::parts::{heading, sign};
use crate::app::App;
use crate::chat::COMPOSER_MAX;
use crate::computers::key;
use crate::kit::*;
use crate::state::{Swarm, now};
use crate::swarm::{Goal, Session};
use crate::text_input::TextInput;
use crate::world::State;

/// What can be said of a goal: the name that Swarm knows, what it is, and an example. A new one has only the first two.
const ASKS: [(&str, &str, &str); 4] = [
    ("want", "What do you want to get done?", "a shop for my tea"),
    ("done_when", "What counts as done?", "somebody can buy"),
    ("stands", "Where it stands", ""),
    ("waits", "What waits for you", ""),
];

#[derive(Default)]
pub struct Goals {
    /// The one of which all is shown, by its key.
    open: Option<String>,
    /// Those that are done are shown too.
    done: bool,
    pub form: Option<GoalForm>,
    scroll: ScrollHandle,
}

/// A goal that is being changed, or a new one.
pub struct GoalForm {
    on: Entity<Swarm>,
    id: Option<String>,
    /// With what each was when the form was opened: only what is different goes to Swarm.
    fields: Vec<(&'static str, &'static str, Entity<TextInput>, String)>,
    /// What was sent, and its key: the same again makes no second goal.
    sent: Option<(Value, String)>,
    waits: bool,
}

impl Goal {
    fn is_open(&self) -> bool {
        self.status == "open"
    }

    fn field(&self, name: &str) -> &str {
        match name {
            "want" => &self.want,
            "done_when" => &self.done_when,
            "stands" => &self.stands,
            _ => &self.waits,
        }
    }
}

/// Text of the person or of a model that wraps and is shown whole.
fn whole(size: f32, text: &str) -> Div {
    div().w_full().min_w_0().text_size(px(size)).line_height(px(size + 6.)).child(text.to_string())
}

impl App {
    /// In the head of the conversation, also while there is no goal.
    pub fn goal_links(&self, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let goals = s.world().goals.as_ref().filter(|_| self.in_companion(cx))?;
        let shown = self.goals.done;
        let adds = s.is_up() && s.example.is_none() && self.goals.form.is_none();
        Some(
            row()
                .flex_none()
                .when(goals.iter().any(|g| !g.is_open()), |d| {
                    d.child(link(&t, "goals-done", if shown { "Hide done goals" } else { "Done goals" }).on_click(cx.listener(|a, _, _, cx| {
                        a.goals.done = !a.goals.done;
                        cx.notify();
                    })))
                })
                .when(adds, |d| d.child(link(&t, "goal-add", "Add a goal").on_click(cx.listener(|a, _, window, cx| a.ask_goal(None, window, cx))))),
        )
    }

    /// Nothing, if there is nothing to show.
    pub fn goals(&self, space: Size<Pixels>, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let all = s.world().goals.as_ref().filter(|_| self.in_companion(cx))?;
        let form = self.goals.form.as_ref().filter(|f| f.on == self.swarm);
        // One that is being changed stays, also if somebody else has finished it meanwhile.
        let changes = |g: &Goal| form.is_some_and(|f| f.id.as_ref() == Some(&g.id));
        let open: Vec<_> = all.iter().filter(|g| g.is_open()).collect();
        let done: Vec<_> = all.iter().filter(|g| !g.is_open() && (self.goals.done || changes(g))).collect();
        let new = form.filter(|f| f.id.is_none());
        let problem = Some(&s.goal_problem).filter(|p| !p.is_empty() && form.is_none());
        if open.is_empty() && done.is_empty() && new.is_none() && problem.is_none() {
            return None;
        }
        // The conversation keeps most of the room, and more if a command waits there too.
        let most = space.height * if self.all.asking(cx).is_empty() { 0.36 } else { 0.2 };
        let mut first = true;
        let mut part = |d: Stateful<Div>| if std::mem::take(&mut first) { d } else { d.border_t_1().border_color(t.line) };
        let one = |g: &Goal| match form.filter(|_| changes(g)) {
            Some(f) => self.goal_form(f, cx),
            None => self.goal(g, cx),
        };
        let mut list = panel(&t);
        for d in new.map(|f| self.goal_form(f, cx)).into_iter().chain(open.iter().map(|g| one(g))) {
            list = list.child(part(d));
        }
        if !done.is_empty() {
            list = list.child(part(div().id("goals-ended").px(px(14.)).pt(px(10.)).child(heading(&t, "Done"))));
            list = list.children(done.iter().map(|g| one(g)));
        }
        Some(
            row().flex_none().justify_center().px(px(28.)).pt(px(12.)).child(
                col()
                    .w_full()
                    .min_w_0()
                    .max_w(px(COMPOSER_MAX))
                    .gap(px(6.))
                    .when(!open.is_empty(), |d| d.child(heading(&t, count(open.len(), "open goal"))))
                    .children(problem.map(|p| small(&t, p.clone()).text_color(t.err)))
                    .child(div().id("goals").w_full().max_h(most).overflow_y_scroll().track_scroll(&self.goals.scroll).child(list)),
            ),
        )
    }

    fn goal(&self, g: &Goal, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let of = key(&self.swarm, &g.id);
        let more = self.goals.open.as_ref() == Some(&of);
        let threads: Vec<_> = g.threads.iter().filter_map(|h| s.world().session(&h.id)).collect();
        let to = of.clone();
        let toggle = cx.listener(move |a: &mut App, _: &ClickEvent, _, cx| {
            a.goals.open = if a.goals.open.as_ref() == Some(&to) { None } else { Some(to.clone()) };
            cx.notify();
        });
        let head = row()
            .id("head")
            .items_start()
            .gap(px(10.))
            .cursor_pointer()
            .child(div().flex_1().min_w_0().child(whole(14.5, &g.want).font_weight(FontWeight::BOLD).when(!g.is_open(), |d| d.text_color(t.muted))))
            .child(small(&t, if more { "Less" } else { "More" }).flex_none())
            .hover(move |s| s.text_color(t.accent))
            .on_click(toggle);
        div()
            .id(gpui::ElementId::Name(format!("goal-{of}").into()))
            .relative()
            .px(px(14.))
            .py(px(10.))
            .flex()
            .flex_col()
            .gap(px(4.))
            .child(self.shown.keep(format!("goal-{of}"), more, &self.goals.scroll))
            .child(head)
            .when(!g.stands.is_empty(), |d| d.child(whole(13.5, &g.stands).text_color(t.muted)))
            .when(!g.waits.is_empty(), |d| {
                d.child(row().items_start().gap(px(8.)).child(sign(&t, State::Asks).mt(px(3.))).child(div().flex_1().min_w_0().child(whole(13.5, &format!("Waits for you: {}", g.waits)).text_color(t.accent))))
            })
            .when(!threads.is_empty(), |d| d.child(col().mx(px(-10.)).children(threads.into_iter().enumerate().map(|(i, x)| self.goal_thread(i, x, cx)))))
            .when(more, |d| d.child(self.goal_more(g, cx)))
    }

    /// What is one click away.
    fn goal_more(&self, g: &Goal, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let counts = if g.done_when.is_empty() { "Nobody said what counts as done.".to_string() } else { format!("Done when: {}", g.done_when) };
        let turn = |id: &'static str, label: &'static str, to: &'static str| {
            let goal = g.id.clone();
            link(&t, id, label).text_color(t.accent).on_click(cx.listener(move |a, _, _, cx| a.swarm.update(cx, |s, cx| s.set_goal(Some(goal.clone()), json!({ "status": to }), cx).detach())))
        };
        let goal = g.clone();
        let change = link(&t, "change", "Change").on_click(cx.listener(move |a, _, window, cx| a.ask_goal(Some(&goal), window, cx)));
        col()
            .gap(px(4.))
            .child(whole(13.5, &counts).text_color(t.muted))
            .when(!g.is_open(), |d| d.child(small(&t, format!("Done {}", ago(g.ended)))))
            .when(s.is_up() && s.example.is_none(), |d| {
                d.child(row().ml(px(-8.)).map(|d| if g.is_open() { d.child(turn("done", "It is done", "done")).child(change) } else { d.child(turn("again", "Open it again", "open")) }))
            })
    }

    fn goal_thread(&self, i: usize, x: &Session, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let about = s.world().thread(x);
        let state = match x.state() {
            _ if about.asks > 0 => State::Asks,
            _ if about.runs() > 0 => State::Working,
            state => state,
        };
        let (state, word) = if s.is_up() { (state, state.word()) } else { (State::Stopped, "Not known now") };
        self.line(("goal-thread", i), &self.swarm, x, cx).py(px(4.)).child(sign(&t, state)).children(self.led(i, x)).child(cut(13.5, x.name())).child(small(&t, word).flex_none())
    }

    fn goal_form(&self, form: &GoalForm, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let refused = self.swarm.read(cx).goal_problem.clone();
        let of = form.id.clone().unwrap_or_default();
        div()
            .id("goal-form")
            .relative()
            .px(px(14.))
            .py(px(12.))
            .flex()
            .flex_col()
            .gap(px(8.))
            .key_context("Composer")
            .on_action(cx.listener(|a, _: &crate::app::Send, window, cx| a.save_goal(window, cx)))
            .child(self.shown.keep(format!("goal-form-{of}"), true, &self.goals.scroll))
            .children(form.fields.iter().map(|(_, about, field, _)| {
                col().gap(px(3.)).child(small(&t, *about)).child(div().px(px(10.)).py(px(5.)).rounded(t.round(8.)).bg(t.bg).border_1().border_color(t.frame).text_size(px(14.)).child(field.clone()))
            }))
            .when(!refused.is_empty(), |d| d.child(small(&t, refused).text_color(t.err)))
            .child(
                row()
                    .ml(px(-8.))
                    .child(link(&t, "goal-save", if form.id.is_some() { "Save" } else { "Add" }).text_color(t.accent).when(form.waits, |d| d.opacity(0.4)).on_click(cx.listener(|a, _, window, cx| a.save_goal(window, cx))))
                    .child(link(&t, "goal-not", "Cancel").on_click(cx.listener(|a, _, window, cx| a.close_goal(window, cx)))),
            )
    }

    fn ask_goal(&mut self, goal: Option<&Goal>, window: &mut Window, cx: &mut Context<Self>) {
        let colors = self.theme.input();
        let asks = if goal.is_some() { &ASKS[..] } else { &ASKS[..2] };
        let fields: Vec<_> = asks
            .iter()
            .map(|(name, about, example)| {
                let was = goal.map_or("", |g| g.field(name)).to_string();
                let field = cx.new(|cx| TextInput::new(*example, colors, cx));
                field.update(cx, |f, cx| f.set_text(was.clone(), cx));
                (*name, *about, field, was)
            })
            .collect();
        window.focus(&fields[0].2.focus_handle(cx));
        self.goals.form = Some(GoalForm { on: self.swarm.clone(), id: goal.map(|g| g.id.clone()), fields, sent: None, waits: false });
        self.swarm.update(cx, |s, _| s.goal_problem.clear());
        cx.notify();
    }

    pub fn close_goal(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if let Some(form) = self.goals.form.take() {
            form.on.update(cx, |s, _| s.goal_problem.clear());
        }
        window.focus(&self.input.focus_handle(cx));
        cx.notify();
    }

    /// The form stays open if Swarm says no, with what it says.
    fn save_goal(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let Some(form) = self.goals.form.as_mut().filter(|f| !f.waits) else { return };
        let mut body = json!({});
        for (name, _, field, was) in &form.fields {
            let text = field.read(cx).text().trim().to_string();
            if text != *was {
                body[*name] = text.into();
            }
        }
        if form.id.is_some() && body == json!({}) {
            return self.close_goal(window, cx);
        }
        if form.id.is_none() {
            let key = match form.sent.take() {
                Some((same, key)) if same == body => key,
                _ => format!("app-goal-{}-{}", std::process::id(), now()),
            };
            form.sent = Some((body.clone(), key.clone()));
            body["key"] = key.into();
        }
        form.waits = true;
        let (on, id, first) = (form.on.clone(), form.id.clone(), form.fields[0].2.entity_id());
        let asked = on.update(cx, |s, cx| s.set_goal(id, body, cx));
        cx.spawn_in(window, async move |this, cx| {
            asked.await;
            let _ = this.update_in(cx, |a, window, cx| {
                // It can be another form by now.
                let Some(form) = a.goals.form.as_mut().filter(|f| f.fields[0].2.entity_id() == first) else { return };
                form.waits = false;
                if on.read(cx).goal_problem.is_empty() {
                    a.close_goal(window, cx);
                }
                cx.notify();
            });
        })
        .detach();
        cx.notify();
    }
}
