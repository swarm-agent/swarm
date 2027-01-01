//! Checked work of a project goes to a branch of a remote by itself: one line that says how that
//! is, and a small form for the person to set it up. Swarm does the work, see docs/delivering.md.

use gpui::prelude::*;
use gpui::{Context, Div, Entity, Focusable, Window, px};
use serde_json::{Value, json};

use crate::app::App;
use crate::computers::key;
use crate::kit::*;
use crate::state::Swarm;
use crate::swarm::{Delivery, Project};
use crate::text_input::TextInput;
use crate::world::zone;

/// What the form asks for: the name that Swarm knows, what it is, and an example.
const ASKS: [(&str, &str, &str); 6] = [
    ("check", "Check command: the code 0 is good, and nothing else", "make test"),
    ("quick", "Its quick part, before work goes in, for what no later commit can repair. It can stay empty", "sh keys.sh"),
    ("remote", "Address of the remote", "git@github.com:me/shop.git"),
    ("branch", "Its branch", "main"),
    ("from", "The branch here, if it has another name", "main"),
    ("key", "Path of the SSH key. Swarm never reads it", "~/.ssh/shop"),
];
/// Only for a project with several repositories.
const FOLDER: (&str, &str, &str) = ("folder", "Which of its folders", "~/code/shop");

/// The open form.
pub struct Form {
    /// The computer and the project.
    pub of: String,
    pub fields: Vec<(&'static str, &'static str, Entity<TextInput>)>,
}

fn short(commit: &str) -> String {
    commit.chars().take(9).collect()
}

/// The person's clock, such as 14:05.
fn time(at: i64) -> String {
    let min = (at + zone()) / 60_000;
    format!("{:02}:{:02}", min / 60 % 24, min % 60)
}

/// How it is, in one short line.
pub fn line(d: Option<&Delivery>) -> String {
    let Some(d) = d.filter(|d| d.on) else { return "Delivering is off".into() };
    let (commit, why) = (short(&d.commit), d.why.trim_end_matches('.'));
    let because = |s: String| if why.is_empty() { s } else { format!("{s}: {why}") };
    let text = match d.state.as_str() {
        "checks" => format!("Checks {commit} since {}", time(d.since)),
        "pushes" => format!("{commit} is good and goes to {}", d.branch),
        "done" => return format!("On {} up to {}", d.branch, short(&d.done)),
        "bad" => because(format!("{commit} is not good")),
        "stuck" => because(format!("{commit} was not delivered")),
        _ => because("Waits".into()),
    };
    let text: String = if text.chars().count() > 260 { text.chars().take(259).chain(['…']).collect() } else { text };
    if d.done.is_empty() { text } else { format!("{text}. On {} up to {}", d.branch, short(&d.done)) }
}

impl App {
    /// Below a project: the line, and the form if it is open.
    pub fn delivery(&self, on: &Entity<Swarm>, i: usize, p: &Project, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let d = on.read(cx).status.deliveries.iter().find(|d| d.project == p.id);
        let of = key(on, &p.id);
        let form = self.delivering.as_ref().filter(|f| f.of == of);
        let trouble = d.is_some_and(|d| d.on && matches!(d.state.as_str(), "bad" | "stuck"));
        let (to, project, now) = (on.clone(), p.clone(), d.cloned());
        let change = link(&t, ("deliver", i), "Change").py(px(0.)).on_click(cx.listener(move |a, _, window, cx| a.ask_delivery(&to, &project, now.as_ref(), window, cx)));
        let (to, id) = (on.clone(), p.id.clone());
        let again = link(&t, ("deliver-again", i), "Try again").py(px(0.)).text_color(t.accent).on_click(cx.listener(move |_, _, _, cx| to.update(cx, |s, cx| s.deliver(&id, json!({}), cx).detach())));
        col()
            .child(
                row()
                    .items_start()
                    .gap(px(4.))
                    .child(small(&t, line(d)).min_w_0().when(trouble, |s| s.text_color(t.err)))
                    .when(trouble, |s| s.child(again))
                    .when(form.is_none(), |s| s.child(change)),
            )
            .when_some(form, |s, f| s.child(self.delivery_form(on, i, p, d.is_some_and(|d| d.on), f, cx)))
    }

    fn delivery_form(&self, on: &Entity<Swarm>, i: usize, p: &Project, is_on: bool, form: &Form, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let act = |to: bool| {
            let (on, id) = (on.clone(), p.id.clone());
            cx.listener(move |a: &mut App, _: &gpui::ClickEvent, _, cx| a.set_delivery(&on, &id, to, cx))
        };
        let (send, id) = (on.clone(), p.id.clone());
        let refused = on.read(cx).refused.clone();
        col()
            .py(px(8.))
            .gap(px(8.))
            .key_context("Composer")
            .on_action(cx.listener(move |a, _: &crate::app::Send, _, cx| a.set_delivery(&send, &id, true, cx)))
            .child(small(&t, "Swarm checks the newest commit after work went in, and pushes it if it is good. It never forces, and pushes nothing else."))
            .children(form.fields.iter().map(|(_, about, field)| {
                col().gap(px(3.)).child(small(&t, *about)).child(row().px(px(10.)).py(px(5.)).rounded(t.round(8.)).bg(t.bg).border_1().border_color(t.frame).text_size(px(14.)).child(field.clone()))
            }))
            .when(!refused.is_empty(), |d| d.child(small(&t, refused).text_color(t.err)))
            .child(
                row()
                    .ml(px(-8.))
                    .child(link(&t, ("deliver-on", i), if is_on { "Save" } else { "Turn on" }).text_color(t.accent).on_click(act(true)))
                    .when(is_on, |d| d.child(link(&t, ("deliver-off", i), "Turn off").on_click(act(false))))
                    .child(link(&t, ("deliver-not", i), "Cancel").on_click(cx.listener(|a, _, _, cx| {
                        a.delivering = None;
                        cx.notify();
                    }))),
            )
    }

    fn ask_delivery(&mut self, on: &Entity<Swarm>, p: &Project, now: Option<&Delivery>, window: &mut Window, cx: &mut Context<Self>) {
        let colors = self.theme.input();
        let folder = (p.folders.len() > 1).then_some(FOLDER);
        let fields = ASKS.into_iter().chain(folder).map(|(name, about, example)| {
            let text = now.map_or("", |d| match name {
                "check" => &d.check,
                "quick" => &d.quick,
                "remote" => &d.remote,
                "branch" => &d.branch,
                "from" => &d.from,
                "key" => &d.key,
                _ => &d.folder,
            });
            let field = cx.new(|cx| TextInput::new(example, colors, cx).one_line());
            field.update(cx, |f, cx| f.set_text(text.to_string(), cx));
            (name, about, field)
        });
        let fields: Vec<_> = fields.collect();
        window.focus(&fields[0].2.focus_handle(cx));
        self.delivering = Some(Form { of: key(on, &p.id), fields });
        on.update(cx, |s, _| s.refused.clear());
        cx.notify();
    }

    /// The form stays open if Swarm says no, with what it says.
    fn set_delivery(&mut self, on: &Entity<Swarm>, project: &str, to: bool, cx: &mut Context<Self>) {
        let Some(form) = &self.delivering else { return };
        let mut change = json!({ "on": to });
        if to {
            for (name, _, field) in &form.fields {
                change[*name] = Value::String(field.read(cx).text());
            }
        }
        let (of, on, id) = (form.of.clone(), on.clone(), project.to_string());
        let asked = on.update(cx, |s, cx| s.deliver(&id, change, cx));
        cx.spawn(async move |this, cx| {
            asked.await;
            let _ = this.update(cx, |a, cx| {
                if on.read(cx).refused.is_empty() && a.delivering.as_ref().is_some_and(|f| f.of == of) {
                    a.delivering = None;
                }
                cx.notify();
            });
        })
        .detach();
    }
}
