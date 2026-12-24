//! The conversation with the Orchestrator, as every screen shows it.

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, div, px};

use crate::app::App;
use crate::kit::*;
use crate::state::Swarm;
use crate::swarm::{Call, Message};

/// What the Orchestrator did, in words a person uses. Reading many files is one line.
fn did(calls: &[Call], done: bool) -> Vec<String> {
    let say = |past: &str, now: &str| if done { past.to_string() } else { now.to_string() };
    let field = |c: &Call, k: &str| c.input[k].as_str().unwrap_or("").to_string();
    let mut lines = vec![];
    let mut places: Vec<String> = vec![];
    for c in calls {
        match c.name.as_str() {
            "read" | "search" | "read_project" => {
                let path = if c.name == "read_project" { field(c, "project") } else { field(c, "path") };
                let path = path.trim_end_matches('/');
                let (dir, file) = path.rsplit_once('/').unwrap_or(("", path));
                // The folder says more than "README.md".
                let place = if file.contains('.') && !file.starts_with('.') { dir.rsplit('/').next().unwrap_or(dir) } else { file };
                if !place.is_empty() && !places.iter().any(|p| p == place) {
                    places.push(place.to_string());
                }
            }
            "find_folders" => lines.push(say("Looked for your repositories", "Looking for your repositories")),
            "suggest_projects" => {
                let n = c.input["projects"].as_array().map_or(0, Vec::len);
                lines.push(format!("{} {}", say("Put together", "Putting together"), count(n, "project")));
            }
            "add_project" => lines.push(format!("{} {}", say("Added", "Adding"), field(c, "name"))),
            "update_project" => lines.push(format!("{} {}", say("Changed", "Changing"), field(c, "project"))),
            "remove_project" => lines.push(format!("{} {} from your projects", say("Took", "Taking"), field(c, "project"))),
            "start_task" => lines.push(format!("{} an agent: {}", say("Started", "Starting"), field(c, "title"))),
            "remember" => lines.push(say("Made a note about you", "Making a note about you")),
            other => lines.push(other.replace('_', " ")),
        }
    }
    // The same thing twice in a row is one line.
    lines.dedup();
    if !places.is_empty() {
        let more = places.len().saturating_sub(4);
        let mut s = format!("{} {}", say("Read about", "Reading about"), places[..places.len() - more].join(", "));
        if more > 0 {
            s += &format!(" and {more} more");
        }
        lines.insert(0, s);
    }
    lines
}

fn done_line(t: &Theme, text: String) -> Div {
    row().items_start().gap(px(10.)).child(div().flex_none().w(px(12.)).text_size(px(13.)).line_height(px(19.)).text_color(t.ok).child("✓")).child(small(t, text).flex_1().min_w_0())
}

pub fn working(t: &Theme, id: &'static str, text: impl Into<gpui::SharedString>) -> Div {
    row().gap(px(10.)).child(row().w(px(12.)).justify_center().child(busy(t, id))).child(small(t, text).text_color(t.muted))
}

impl Swarm {
    /// What it does right now, if it works.
    pub fn doing(&self) -> Option<String> {
        if !self.running {
            return None;
        }
        let open: Vec<Call> = self.messages.iter().rev().find(|m| m.role == "assistant").iter().flat_map(|m| &m.calls).filter(|c| self.answer(&c.id).is_none()).cloned().collect();
        Some(match did(&open, false).pop() {
            Some(line) => line,
            None if self.messages.iter().any(|m| m.role == "tools") && self.cards.is_empty() => "Sorting out what belongs together".into(),
            None => "Thinking".into(),
        })
    }

    /// The last thing it wrote to the person, also while it is still writing.
    pub fn last_words(&self) -> String {
        if let Some(l) = self.live.as_ref().filter(|l| !l.text.trim().is_empty()) {
            return l.text.clone();
        }
        self.messages.iter().rev().find(|m| m.role == "assistant" && !m.text.trim().is_empty()).map(|m| m.text.clone()).unwrap_or_default()
    }

    /// What it has done since the person last wrote.
    pub fn steps(&self) -> Vec<String> {
        let from = self.messages.iter().rposition(|m| m.role == "user").unwrap_or(0);
        self.messages[from..].iter().filter(|m| m.role == "assistant").flat_map(|m| did(&self.answered(m), true)).collect()
    }

    fn answered(&self, m: &Message) -> Vec<Call> {
        m.calls.iter().filter(|c| self.answer(&c.id).is_some_and(|a| a.calls.iter().all(|c| !c.failed))).cloned().collect()
    }
}

/// The app itself wrote this when a button was pressed; a long list of folders is
/// shorter to read as a number.
fn said(text: &str) -> String {
    let Some(rest) = text.strip_prefix("Suggest projects for these repositories:\n") else { return text.to_string() };
    let (list, words) = rest.split_once("\n\n").unwrap_or((rest, ""));
    let s = format!("Suggest projects for these {}.", count(list.lines().count(), "repository").replace("repositorys", "repositories"));
    if words.is_empty() { s } else { format!("{s}\n{words}") }
}

impl App {
    pub fn transcript(&self, cards: bool, cx: &mut Context<Self>) -> Div {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let mut parts: Vec<AnyElement> = vec![];
        let bubble = |text: &str| {
            row().justify_end().child(div().max_w(px(460.)).px(px(16.)).py(px(10.)).rounded(px(14.)).bg(t.accent.opacity(0.14)).text_size(px(15.)).line_height(px(23.)).text_color(t.text).child(said(text))).into_any_element()
        };
        let mut show = None;
        for m in &s.messages {
            match m.role.as_str() {
                "user" => parts.push(bubble(&m.text)),
                "update" => parts.push(small(&t, m.text.lines().next().unwrap_or("").to_string()).into_any_element()),
                "assistant" => {
                    if !m.text.trim().is_empty() {
                        parts.push(prose(&t, m.text.trim()).into_any_element());
                    }
                    parts.extend(did(&s.answered(m), true).into_iter().map(|l| done_line(&t, l).into_any_element()));
                    if m.calls.iter().any(|c| s.is_shown(&c.id)) {
                        show = Some(parts.len());
                    }
                }
                _ => {}
            }
        }
        if let Some(text) = &s.sending {
            parts.push(bubble(text));
        }
        if let Some(l) = s.live.as_ref().filter(|l| !l.text.trim().is_empty()) {
            parts.push(prose(&t, l.text.trim()).into_any_element());
        }
        if let Some(d) = s.doing() {
            parts.push(working(&t, "doing", d).into_any_element());
        }
        if !s.problem.is_empty() {
            parts.push(small(&t, s.problem.clone()).text_color(t.err).into_any_element());
        }
        if let Some(at) = show.filter(|_| cards && !s.cards.is_empty()) {
            let shown = self.cards(true, cx).into_any_element();
            parts.insert(at, shown);
        }
        col().gap(px(16.)).children(parts)
    }

    /// The box to write in. `on` is false while there is nobody to write to.
    pub fn composer(&self, on: bool, cx: &mut Context<Self>) -> Div {
        let t = self.theme;
        // Something can also be said while it works.
        let stop = self.swarm.read(cx).running && self.input.read(cx).is_empty();
        row()
            .w_full()
            .key_context("Composer")
            .on_action(cx.listener(|a, _: &crate::app::Send, window, cx| a.send(window, cx)))
            .items_end()
            .gap(px(10.))
            .p(px(10.))
            .pl(px(16.))
            .rounded(px(14.))
            .bg(t.card)
            .border_1()
            .border_color(t.strong)
            .when(!on, |d| d.opacity(0.45))
            .child(div().flex_1().min_w_0().py(px(7.)).text_size(px(15.)).text_color(t.text).child(self.input.clone()))
            .map(|d| {
                if stop {
                    d.child(button(&t, "stop", "Stop", false, true).on_click(cx.listener(|a, _, _, cx| a.swarm.update(cx, |s, cx| s.halt(cx)))))
                } else {
                    d.child(button(&t, "send", "Send", false, on).when(on, |d| d.on_click(cx.listener(|a, _, window, cx| a.send(window, cx)))))
                }
            })
    }
}
