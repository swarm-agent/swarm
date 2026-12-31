//! What the person wants to get done, above the conversation of the companion: where it stands, what waits for them,
//! and its threads. Those of all computers are together. Swarm keeps each on the computer of its threads, see docs/api.md.

use gpui::prelude::*;
use gpui::{ClickEvent, Context, Div, Entity, Focusable, FontWeight, Pixels, ScrollHandle, Size, Stateful, Window, div, font, px, relative};
use serde_json::{Value, json};

use super::parts::{TALK, heading, sign};
use crate::app::App;
use crate::chat::COMPOSER_MAX;
use crate::computers::key;
use crate::kit::*;
use crate::soft::{soft_ends, two_lines, whole};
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

/// What is around the list: the line above it, its card and what is free there.
const AROUND: f32 = 64.;
/// With less room than this the list says nothing: then only the line above it is there.
const LEAST: f32 = 48.;
/// The fields of a form keep this.
const FORM: f32 = 70.;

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
    /// The conversation that it stands above.
    above: Entity<Swarm>,
    /// Where the goal is, or will be.
    on: Entity<Swarm>,
    id: Option<String>,
    /// With what each was when the form was opened: only what is different goes to Swarm.
    pub fields: Vec<(&'static str, &'static str, Entity<TextInput>, String)>,
    /// What was sent, and its key: the same again makes no second goal.
    sent: Option<(Value, String)>,
    waits: bool,
    scroll: ScrollHandle,
}

impl Goal {
    pub fn is_open(&self) -> bool {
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

impl App {
    /// The computers whose goals stand above the open conversation: all of them, unless it is a companion that rests or
    /// works for nobody else.
    fn goals_of<'a>(&'a self, cx: &'a Context<Self>) -> Vec<&'a Entity<Swarm>> {
        match () {
            _ if !self.in_companion(cx) => vec![],
            _ if self.swarm == *self.companion_on(cx) && self.swarm.read(cx).example.is_none() => self.all.with_goals(cx),
            _ => Some(&self.swarm).filter(|on| on.read(cx).world().goals.is_some()).into_iter().collect(),
        }
    }

    /// Where one can be added now, this conversation's computer first.
    fn goal_places(&self, cx: &Context<Self>) -> Vec<Entity<Swarm>> {
        let mut list: Vec<_> = self.goals_of(cx).into_iter().filter(|on| on.read(cx).is_up() && on.read(cx).example.is_none()).cloned().collect();
        list.sort_by_key(|on| *on != self.swarm);
        list
    }

    /// The computer of a goal, if there is more than one.
    fn goal_place(&self, on: &Entity<Swarm>, cx: &Context<Self>) -> Option<String> {
        (self.goals_of(cx).len() > 1).then(|| self.all.there(on, cx))
    }

    /// In the head of the conversation, also while there is no goal.
    pub fn goal_links(&self, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let of = self.goals_of(cx);
        if of.is_empty() {
            return None;
        }
        let mut goals = of.iter().flat_map(|on| on.read(cx).world().goals.iter().flatten());
        let shown = self.goals.done;
        let adds = !self.goal_places(cx).is_empty() && self.goals.form.is_none();
        Some(
            row()
                .flex_none()
                .when(goals.any(|g| !g.is_open()), |d| {
                    d.child(link(&t, "goals-done", if shown { "Hide done goals" } else { "Done goals" }).on_click(cx.listener(|a, _, _, cx| {
                        a.goals.done = !a.goals.done;
                        cx.notify();
                    })))
                })
                .when(adds, |d| d.child(link(&t, "goal-add", "Add a goal").on_click(cx.listener(|a, _, window, cx| a.ask_goal(None, window, cx))))),
        )
    }

    /// How high the goals are at least, where little room is left for them.
    pub fn goals_least(&self, cx: &Context<Self>) -> Pixels {
        let of = self.goals_of(cx);
        let form = !of.is_empty() && self.goals.form.as_ref().is_some_and(|f| f.above == self.swarm);
        let open = of.iter().any(|on| on.read(cx).world().goals.iter().flatten().any(|g| g.is_open()));
        px(if form { FORM + 130. } else { 0. } + if open { 48. } else { 0. })
    }

    /// Nothing, if there is nothing to show.
    pub fn goals(&self, space: Size<Pixels>, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let of = self.goals_of(cx);
        if of.is_empty() {
            return None;
        }
        let form = self.goals.form.as_ref().filter(|f| f.above == self.swarm);
        let all = || of.iter().flat_map(|on| on.read(cx).world().goals.iter().flatten().map(move |g| (*on, g)));
        let open: Vec<_> = all().filter(|(_, g)| g.is_open()).collect();
        let mut done: Vec<_> = all().filter(|(_, g)| !g.is_open() && self.goals.done).collect();
        done.sort_by_key(|(_, g)| -g.ended);
        let problem = of.iter().map(|on| &on.read(cx).goal_problem).find(|p| !p.is_empty() && form.is_none());
        if open.is_empty() && done.is_empty() && form.is_none() && problem.is_none() {
            return None;
        }
        // The conversation keeps most of the room, so this takes less if a command or a question waits there too.
        let waits = !self.all.asking(cx).is_empty() || !self.asked(cx).is_empty();
        let most = space.height
            * match (form.is_some(), !waits) {
                (true, true) => 0.45,
                (true, false) => 0.3,
                (false, true) => 0.36,
                (false, false) => 0.2,
            };
        // What waits above the box comes first, with its choices. A form that is being filled in stays.
        let left = self.above.left.get().map_or(most, |left| left - px(TALK + AROUND));
        let least = if form.is_some() { px(FORM) } else { px(0.) };
        let most = most.min(left).max(least);
        let crowded = form.is_none() && most < px(LEAST);
        let folded = crowded || self.goals_folded(&open, cx);
        // In numbers: else its text is first measured as if it had no room, and the list gets less wide than its card.
        let width = (space.width - px(56.)).max(px(0.)).min(px(COMPOSER_MAX));
        let list = width - px(2.);
        let (inside, scroll) = match form {
            // Alone, so that its buttons are always in sight.
            Some(f) => (Some(col().w(list).child(self.goal_form(f, cx))), &f.scroll),
            None => {
                let mut parts: Vec<_> = if folded { vec![] } else { open.iter().map(|(on, g)| self.goal(on, g, space, cx)).collect() };
                if !done.is_empty() && !crowded {
                    parts.push(div().id("goals-ended").pt(px(10.)).child(heading(&t, "Done")));
                }
                let (lines, any) = (parts.len(), !parts.is_empty());
                parts.extend(done.iter().filter(|_| !crowded).map(|(on, g)| self.goal(on, g, space, cx)));
                let line = |(i, d): (usize, Stateful<Div>)| if i == 0 || i >= lines { d } else { d.border_t_1().border_color(t.line) };
                (Some(col().w(list).px(px(14.)).children(parts.into_iter().enumerate().map(line))).filter(|_| any), &self.goals.scroll)
            }
        };
        Some(
            // The ground of the window is around it: the conversation begins below that.
            row().flex_none().justify_center().px(px(28.)).pt(px(12.)).pb(px(if inside.is_some() { 16. } else { 4. })).child(
                col()
                    .w(width)
                    .gap(px(6.))
                    .when(!open.is_empty(), |d| d.child(self.goals_line(&open, folded, crowded, cx)))
                    .children(problem.map(|p| small(&t, p.clone()).text_color(t.err)))
                    .children(inside.map(|list| {
                        // Nothing that scrolls comes into the round corners.
                        panel(&t)
                            .py(px(4.))
                            .child(
                                div()
                                    .relative()
                                    .w_full()
                                    .child(div().id(if form.is_some() { "goal-fields" } else { "goals" }).w_full().max_h(most).overflow_y_scroll().track_scroll(scroll).child(list))
                                    .child(soft_ends(t.card, scroll)),
                            )
                            .children(form.map(|f| self.goal_foot(f, cx)))
                    })),
            ),
        )
    }

    /// Shows this one above the conversation of the companion.
    pub fn open_goal(&mut self, on: &Entity<Swarm>, id: &str, window: &mut Window, cx: &mut Context<Self>) {
        self.open_companion(window, cx);
        if !self.goals_of(cx).contains(&on)
            && let Some(own) = on.read(cx).world().companion().map(|x| x.id.clone())
        {
            self.open(on, &own, window, cx);
        }
        self.goals.open = Some(key(on, id));
        let above = self.swarm.read(cx).place.server.clone().unwrap_or_default();
        self.known.change(|k| {
            k.goals_folded.insert(above.clone(), false);
        });
        cx.notify();
    }

    /// As the person left it. Before they said anything it is folded while nothing waits for them.
    fn goals_folded(&self, open: &[(&Entity<Swarm>, &Goal)], cx: &Context<Self>) -> bool {
        let on = self.swarm.read(cx).place.server.as_deref().unwrap_or("");
        self.known.goals_folded.get(on).copied().unwrap_or_else(|| open.iter().all(|(_, g)| g.waits.is_empty()))
    }

    /// How many there are and, while they are folded, what matters most. A click folds or unfolds them.
    fn goals_line(&self, open: &[(&Entity<Swarm>, &Goal)], folded: bool, crowded: bool, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let on = self.swarm.read(cx).place.server.clone().unwrap_or_default();
        let waiting: Vec<_> = open.iter().map(|(_, g)| g).filter(|g| !g.waits.is_empty()).collect();
        let waits = waiting.first().filter(|_| folded).map(|g| match waiting.len() {
            1 => format!("· waits for you: {}", g.waits),
            n => format!("· {n} wait for you: {}", g.waits),
        });
        row()
            .id("goals-fold")
            .w_full()
            .gap(px(5.))
            .child(heading(&t, count(open.len(), "open goal")).flex_none())
            .child(cut(13., waits.unwrap_or_default()).text_color(t.accent))
            .map(|d| match crowded {
                // They come back by themselves, as the person left them.
                true => d.tooltip(self.tip("There is room for them again once less waits for you, or in a higher window")),
                false => d.cursor_pointer().child(small(&t, if folded { "Show" } else { "Hide" }).flex_none()).hover(move |s| s.text_color(t.accent)).on_click(cx.listener(move |a, _, _, cx| {
                    a.known.change(|k| {
                        k.goals_folded.insert(on.clone(), !folded);
                    });
                    cx.notify();
                })),
            })
    }

    fn goal(&self, on: &Entity<Swarm>, g: &Goal, space: Size<Pixels>, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let s = on.read(cx);
        let of = key(on, &g.id);
        let place = self.goal_place(on, cx);
        let beside = place.as_ref().map_or(px(0.), |p| (wide(&t, 12., p, cx) + px(2.)).min(px(110.)) + px(10.));
        let more = self.goals.open.as_ref() == Some(&of);
        let threads: Vec<_> = g.threads.iter().filter_map(|h| s.world().session(&h.id)).collect();
        let to = of.clone();
        let toggle = cx.listener(move |a: &mut App, _: &ClickEvent, _, cx| {
            a.goals.open = if a.goals.open.as_ref() == Some(&to) { None } else { Some(to.clone()) };
            cx.notify();
        });
        // All of it is one click away. Beside it are the edges of the card, and what else is in its line.
        let wide = (space.width - px(56.)).min(px(COMPOSER_MAX)) - px(30.);
        let text = |size: f32, text: &str, bold: bool, beside: f32| match more {
            true => whole(size, text),
            false => two_lines(size, text, if bold { font(t.font()).bold() } else { font(t.font()) }, wide - px(beside), cx),
        };
        let head = row()
            .id("head")
            .items_start()
            .gap(px(10.))
            .cursor_pointer()
            .child(div().flex_1().min_w_0().child(text(14.5, &g.want, true, 46. + f32::from(beside)).font_weight(FontWeight::BOLD).when(!g.is_open(), |d| d.text_color(t.muted))))
            .children(place.map(|p| small(&t, p).text_size(px(12.)).flex_none().max_w(px(110.)).truncate()))
            .child(small(&t, if more { "Less" } else { "More" }).flex_none().w(px(36.)).text_right())
            .hover(move |s| s.text_color(t.accent))
            .on_click(toggle);
        div()
            .id(gpui::ElementId::Name(format!("goal-{of}").into()))
            .relative()
            .py(px(10.))
            .flex()
            .flex_col()
            .gap(px(4.))
            .child(self.shown.keep(format!("goal-{of}"), more, &self.goals.scroll))
            .child(head)
            .when(!g.stands.is_empty(), |d| d.child(text(13.5, &g.stands, false, 0.).text_color(t.muted)))
            .when(!g.waits.is_empty(), |d| {
                d.child(row().items_start().gap(px(8.)).child(sign(&t, State::Asks).mt(px(3.))).child(div().flex_1().min_w_0().child(text(13.5, &format!("Waits for you: {}", g.waits), false, 22.).text_color(t.accent))))
            })
            .when(!threads.is_empty(), |d| d.child(col().mx(px(-10.)).children(threads.into_iter().enumerate().map(|(i, x)| self.goal_thread(i, on, x, cx)))))
            .when(more, |d| d.child(self.goal_more(on, g, cx)))
    }

    /// What is one click away.
    fn goal_more(&self, on: &Entity<Swarm>, g: &Goal, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = on.read(cx);
        let counts = if g.done_when.is_empty() { "Nobody said what counts as done.".to_string() } else { format!("Done when: {}", g.done_when) };
        let turn = |id: &'static str, label: &'static str, to: &'static str| {
            let (on, goal) = (on.clone(), g.id.clone());
            link(&t, id, label).text_color(t.accent).on_click(cx.listener(move |_, _, _, cx| on.update(cx, |s, cx| s.set_goal(Some(goal.clone()), json!({ "status": to }), cx).detach())))
        };
        let goal = (on.clone(), g.clone());
        let change = link(&t, "change", "Change").on_click(cx.listener(move |a, _, window, cx| a.ask_goal(Some((&goal.0, &goal.1)), window, cx)));
        col()
            .gap(px(4.))
            .child(whole(13.5, &counts).text_color(t.muted))
            .when(!g.is_open(), |d| d.child(small(&t, format!("Done {}", ago(g.ended)))))
            .when(s.is_up() && s.example.is_none(), |d| {
                d.child(row().ml(px(-8.)).map(|d| if g.is_open() { d.child(turn("done", "It is done", "done")).child(change) } else { d.child(turn("again", "Open it again", "open")) }))
            })
    }

    fn goal_thread(&self, i: usize, on: &Entity<Swarm>, x: &Session, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let s = on.read(cx);
        let about = s.world().thread(x);
        let state = match x.state() {
            _ if about.asks > 0 || x.waits_in_chrome() => State::Asks,
            _ if about.runs() > 0 => State::Working,
            state => state,
        };
        let (state, word) = if s.is_up() { (state, state.word()) } else { (State::Stopped, "Not known now") };
        self.line(("goal-thread", i), on, x, cx).py(px(4.)).child(sign(&t, state)).child(cut(13.5, x.name())).children(self.led(i, on, x, cx).map(|d| d.max_w(relative(0.35)))).child(small(&t, word).flex_none())
    }

    fn goal_form(&self, form: &GoalForm, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        div()
            .id("goal-form")
            .px(px(14.))
            .py(px(8.))
            .flex()
            .flex_col()
            .gap(px(8.))
            .key_context("Composer")
            .on_action(cx.listener(|a, _: &crate::app::Send, window, cx| a.save_goal(window, cx)))
            .children(form.fields.iter().map(|(_, about, field, _)| {
                col().gap(px(3.)).child(small(&t, *about)).child(div().px(px(10.)).py(px(5.)).rounded(t.round(8.)).bg(t.bg).border_1().border_color(t.frame).text_size(px(14.)).child(field.clone()))
            }))
            .children(self.goal_wheres(form, cx))
    }

    /// A new goal is for threads of one computer. Nothing, if there is only one.
    fn goal_wheres(&self, form: &GoalForm, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let places = self.goal_places(cx);
        (form.id.is_none() && places.len() > 1).then(|| {
            col().gap(px(3.)).child(small(&t, "Where will it be worked on?")).child(row().ml(px(-8.)).flex_wrap().children(places.into_iter().enumerate().map(|(i, on)| {
                let picked = on == form.on;
                link(&t, ("goal-where", i), self.all.there(&on, cx)).when(picked, |d| d.text_color(t.accent)).on_click(cx.listener(move |a, _, _, cx| {
                    if let Some(form) = a.goals.form.as_mut().filter(|f| !f.waits) {
                        form.on = on.clone();
                    }
                    cx.notify();
                }))
            })))
        })
    }

    /// Below the fields. It does not scroll with them.
    fn goal_foot(&self, form: &GoalForm, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let refused = form.on.read(cx).goal_problem.clone();
        col()
            .px(px(14.))
            .py(px(4.))
            .gap(px(4.))
            .when(!refused.is_empty(), |d| d.child(small(&t, refused).text_color(t.err)))
            .child(
                row()
                    .ml(px(-8.))
                    .child(link(&t, "goal-save", if form.id.is_some() { "Save" } else { "Add" }).text_color(t.accent).when(form.waits, |d| d.opacity(0.4)).on_click(cx.listener(|a, _, window, cx| a.save_goal(window, cx))))
                    .child(link(&t, "goal-not", "Cancel").on_click(cx.listener(|a, _, window, cx| a.close_goal(window, cx)))),
            )
    }

    fn ask_goal(&mut self, goal: Option<(&Entity<Swarm>, &Goal)>, window: &mut Window, cx: &mut Context<Self>) {
        let Some(on) = goal.map(|(on, _)| on.clone()).or_else(|| self.goal_places(cx).into_iter().next()) else { return };
        let goal = goal.map(|(_, g)| g);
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
        self.goals.form = Some(GoalForm { above: self.swarm.clone(), on: on.clone(), id: goal.map(|g| g.id.clone()), fields, sent: None, waits: false, scroll: ScrollHandle::new() });
        on.update(cx, |s, _| s.goal_problem.clear());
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
