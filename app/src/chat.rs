//! The conversation with the Orchestrator, as every screen shows it.

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, ElementId, EntityInputHandler, FocusHandle, Focusable, KeyDownEvent, Pixels, Size, div, px};

use crate::app::App;
use crate::computers::key;
use crate::attached::sent_files;
use crate::dropped::tile;
use crate::home::{APART, NARROW};
use crate::kit::*;
use crate::leads;
use crate::questions::Goes;
use crate::reading::{Older, Part, Reading};
use crate::seen::Seen;
use crate::select::{BUBBLE, Kind};
use crate::state::{Live, Swarm};
use crate::swarm::{Call, Message, Shortened};
use crate::talk::To;
use crate::text_input::{Copy, Paste, SelectAll};
use crate::world::since;

pub const COMPOSER_MAX: f32 = 720.;
/// Rows of threads in the conversation have numbers from here on, and those at the left lower ones.
const BEGUN: usize = 1_000_000;

/// How the words of Swarm about an automation begin.
const AUTOMATION: &str = "The automation ";

/// The name of a file. Swarm leaves long inputs out of its live news, so it can be missing.
fn file(path: &str) -> &str {
    match path.rsplit('/').next().unwrap_or(path) {
        "" => "a file",
        name => name,
    }
}

/// How an agent ended.
enum End {
    Done,
    /// Finished, but something is in the way of its work.
    Waits,
    /// It stopped with a question, or could not make it work.
    Open,
    Failed,
    /// By the person.
    Stopped,
}

/// Swarm tells the Orchestrator how an agent ended, in words for it. A person only needs
/// the title, and whether it went well.
fn ended(text: &str) -> Option<(&str, End)> {
    let (_, rest) = text.lines().next()?.strip_prefix("The task ")?.split_once(", \"")?;
    let (title, how) = rest.rsplit_once("\", has ")?;
    let end = match how {
        h if h.starts_with("ended without") => End::Open,
        h if h.starts_with("ended") && h.contains("finished but not in ") => End::Waits,
        h if h.starts_with("ended") => End::Done,
        h if h.starts_with("been stopped") => End::Stopped,
        _ => End::Failed,
    };
    Some((title, end))
}

/// Swarm tells the companion what happened in its threads, in words for it. This is what of it a person needs.
fn happened(text: &str, companion: &str) -> Vec<String> {
    let line = |l: &str| {
        let (title, how) = l.strip_prefix("- The thread ")?.split_once(", \"")?.1.split_once("\", ")?;
        let how = match how {
            h if h.starts_with("has ended") => "has ended",
            h if h.starts_with("has failed") => "has failed",
            h if h.starts_with("waits") => "waits for you",
            h if h.starts_with("is the person's") => "is yours now",
            h if h.starts_with("is yours again") => return Some(format!("“{}” is {companion}'s again", title.replace("\\\"", "\""))),
            _ => "takes longer than was meant",
        };
        Some(format!("“{}” {how}", title.replace("\\\"", "\"")))
    };
    text.lines().filter_map(line).chain(asked(text)).collect()
}

/// Swarm tells who is asked, or was, about a question. What it is, and what became of it, is enough for a person.
fn asked(text: &str) -> Vec<String> {
    let mut lines = text.lines().peekable();
    let mut all = vec![];
    // Such as: The task s1, "Build the till", asks something.
    let named = |l: &str, before: &str| l.split_once(", \"").filter(|(who, _)| who.starts_with(before)).map(|(_, rest)| rest.to_string());
    while let Some(l) = lines.next() {
        let from = named(l, "The task ").or_else(|| named(l, "The thread ")).and_then(|r| Some(r.split_once("\", asks something.")?.0.to_string()));
        if let (Some(from), Some(q)) = (from, lines.peek().and_then(|l| l.strip_prefix("The question ")?.split_once(": "))) {
            all.push(format!("“{}” asks: {}", from.replace("\\\"", "\""), q.1.trim_matches('"').replace("\\\"", "\"")));
        } else if let Some((from, q)) = named(l, "The question ").as_deref().and_then(|r| r.split_once("\", that was with you: ")) {
            let over = if lines.peek().is_some_and(|l| l.contains(" answered it")) { "was answered" } else { "was taken back" };
            all.push(format!("The question of “{}” {over}: {}", from.replace("\\\"", "\""), q.trim_matches('"').replace("\\\"", "\"")));
        }
    }
    all
}

/// What Swarm quotes in its words for the Orchestrator.
fn quoted(text: &str) -> String {
    text.lines().filter_map(|l| l.strip_prefix('>')).map(str::trim).collect::<Vec<_>>().join("\n")
}

/// What an automation did. One run follows the other in a thread, for days, so each says when that was.
fn automated(m: &Message) -> String {
    let first = m.text.lines().next().unwrap_or("").split(". It started by itself").next().unwrap_or("");
    if !first.starts_with(AUTOMATION) || m.at == 0 {
        return first.to_string();
    }
    let first = first.trim_end_matches('.');
    let first = first.strip_suffix("needs the person").map_or(first.to_string(), |f| format!("{f}needs you"));
    format!("{first} · {}", since(m.at))
}

/// What the Orchestrator did, in words a person uses. Reading many files is one line.
pub fn did(calls: &[Call], done: bool) -> Vec<String> {
    let say = |past: &str, now: &str| if done { past.to_string() } else { now.to_string() };
    let field = |c: &Call, k: &str| c.input[k].as_str().unwrap_or("").to_string();
    let mut lines = vec![];
    // Such as the environment Tests, or an environment if its name is not there.
    let environment = |c: &Call, k: &str| match field(c, k) {
        name if name.is_empty() => "an environment".to_string(),
        name => format!("the environment {name}"),
    };
    let mut places: Vec<String> = vec![];
    for c in calls {
        match c.name.as_str() {
            "search" if field(c, "path").is_empty() => lines.push(say("Searched the project", "Searching the project")),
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
            "start_thread" => lines.push(format!("{} a thread: {}", say("Began", "Beginning"), field(c, "title"))),
            "write_thread" => lines.push(say("Wrote to a thread", "Writing to a thread")),
            "stop_thread" => lines.push(say("Stopped a thread", "Stopping a thread")),
            "lead_thread" => lines.push(say("Took a thread back", "Taking a thread back")),
            "add_goal" => lines.push(format!("{} a goal: {}", say("Added", "Adding"), field(c, "want"))),
            "change_goal" if c.input["reopen"] == true => lines.push(say("Opened a goal again", "Opening a goal again")),
            "change_goal" => lines.push(say("Changed a goal", "Changing a goal")),
            "finish_goal" => lines.push(say("Finished a goal", "Finishing a goal")),
            "character" => lines.push(match field(c, "do").as_str() {
                "list" => say("Looked at the ready characters", "Looking at the ready characters"),
                "try" => say("Tried a character", "Trying a character"),
                "wear" => say("Put on a character", "Putting on a character"),
                "name" => say("Took another name", "Taking another name"),
                _ => say("Looked at its character", "Looking at its character"),
            }),
            "look_back" => lines.push(say("Looked in its memory", "Looking in its memory")),
            "read_computer" => lines.push(say("Looked at another computer", "Looking at another computer")),
            "read_thread" | "list_threads" => lines.push(say("Looked at your threads", "Looking at your threads")),
            "search_threads" => lines.push(say("Searched your threads", "Searching your threads")),
            "arrange_threads" => lines.push(say("Arranged your threads", "Arranging your threads")),
            "read_task" | "list_tasks" => lines.push(say("Looked at your agents", "Looking at your agents")),
            "message_task" => lines.push(say("Wrote to an agent", "Writing to an agent")),
            "stop_task" => lines.push(say("Stopped an agent", "Stopping an agent")),
            "merge_task" => lines.push(say("Brought in the work of an agent", "Bringing in the work of an agent")),
            "take_tasks" => lines.push(say("Took over agents of another thread", "Taking over agents of another thread")),
            "read_environment" => lines.push(format!("{} {}", say("Looked at", "Looking at"), environment(c, "environment"))),
            "add_environment" => lines.push(format!("{} {}", say("Added", "Adding"), environment(c, "name"))),
            "update_environment" => lines.push(format!("{} {}", say("Changed", "Changing"), environment(c, "environment"))),
            "remove_environment" => lines.push(format!("{} {}", say("Removed", "Removing"), environment(c, "environment"))),
            "edit" => lines.push(format!("{} {}", say("Changed", "Changing"), file(&field(c, "path")))),
            "write" => lines.push(format!("{} {}", say("Wrote", "Writing"), file(&field(c, "path")))),
            "bash" => {
                let line = field(c, "command");
                let (line, most) = (line.lines().next().unwrap_or(""), if done { 70 } else { 26 });
                let line = if line.chars().count() > most { line.chars().take(most).collect::<String>() + "…" } else { line.to_string() };
                lines.push(if line.is_empty() { say("Ran a command", "Running a command") } else { format!("{} {line}", say("Ran", "Running")) });
            }
            "wait" if c.input["stop"] == true => lines.push(say("Stopped a command", "Stopping a command")),
            "wait" => lines.push(say("Waited for a command", "Waiting for a command")),
            "not_done" => lines.push(say("Said that it is not finished", "Saying that it is not finished")),
            "automations" => lines.push(say("Looked at your automations", "Looking at your automations")),
            "set_automation" => lines.push(format!("{} an automation", if c.input["automation"].is_string() { say("Changed", "Changing") } else { say("Set up", "Setting up") })),
            "run_automation" => lines.push(say("Started an automation", "Starting an automation")),
            "remove_automation" => lines.push(say("Removed an automation", "Removing an automation")),
            "ask" => lines.push(format!("{}: {}", say("Asked", "Asking"), field(c, "question"))),
            "answer_question" => lines.push(say("Answered a question", "Answering a question")),
            "pass_question" => lines.push(say("Passed a question on", "Passing a question on")),
            "take_back" => lines.push(say("Took a question back", "Taking a question back")),
            "give_command" => lines.push(say("Gave you a command to run", "Giving you a command to run")),
            "offer_next" => lines.push(say("Offered what to do next", "Offering what to do next")),
            "remember" => lines.push(say("Made a note about you", "Making a note about you")),
            "use_browser" => lines.push(say("Asked for your Chrome", "Asking for your Chrome")),
            "leave_browser" => lines.push(say("Gave your Chrome back", "Giving your Chrome back")),
            "browser" => lines.push(match field(c, "do").as_str() {
                "open" | "go" => say("Opened a page in your Chrome", "Opening a page in your Chrome"),
                "read" | "tabs" | "scroll" => say("Looked at a page in your Chrome", "Looking at a page in your Chrome"),
                _ => say("Used a page in your Chrome", "Using a page in your Chrome"),
            }),
            "find_tools" => lines.push(say("Looked for tools of your MCP servers", "Looking for tools of your MCP servers")),
            "use_tool" => lines.push(match (field(c, "server"), field(c, "tool")) {
                (server, tool) if server.is_empty() || tool.is_empty() => say("Used an MCP server", "Using an MCP server"),
                (server, tool) => format!("{} {tool} of {server}", say("Used", "Using")),
            }),
            "save_file" => lines.push(format!("{} {}", say("Saved", "Saving"), file(&field(c, "path")))),
            // Such as from a newer Swarm.
            other => lines.push(format!("{} {}", say("Used the tool", "Using the tool"), other.replace('_', " "))),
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
    row().items_start().gap(px(10.)).child(div().flex_none().w(px(12.)).text_size(px(13.)).line_height(px(19.)).text_color(t.ok).child("✓")).child(small_words(t, text).flex_1().min_w_0())
}

pub fn working(t: &Theme, id: &'static str, text: impl Into<gpui::SharedString>) -> Div {
    row().gap(px(10.)).child(row().w(px(12.)).justify_center().child(busy(t, id))).child(small(t, text).min_w_0().text_color(t.muted))
}

impl Swarm {
    /// What it does right now, if it works.
    pub fn doing(&self) -> Option<String> {
        if !self.running {
            return None;
        }
        if self.world().session(&self.open).is_some_and(|x| x.asks.is_some()) {
            return Some("Waits for your OK, below".into());
        }
        if self.world().session(&self.open).and_then(|x| x.context.as_ref()).is_some_and(|c| c.shortening) {
            return Some("Compacting the conversation".into());
        }
        if self.turn.woken && self.world().session(&self.open).is_some_and(|x| x.is_companion()) {
            return Some("Working".into());
        }
        if let Some((x, rest)) = self.world().session(&self.open).and_then(|x| Some((x, x.rest()?))) {
            return Some(format!("{} · {rest}", x.error));
        }
        let open: Vec<Call> = self.messages.iter().rev().find(|m| m.role == "assistant").iter().flat_map(|m| &m.calls).filter(|c| self.answer(&c.id).is_none()).cloned().collect();
        Some(match did(&open, false).pop() {
            Some(line) => line,
            None if self.first && self.messages.iter().any(|m| m.role == "tools") && self.cards.is_empty() => "Sorting out what belongs together".into(),
            None => "Thinking".into(),
        })
    }

    fn answered(&self, m: &Message) -> Vec<Call> {
        m.calls.iter().filter(|c| self.answer(&c.id).is_some_and(|a| a.calls.iter().all(|c| !c.failed))).cloned().collect()
    }
}

impl App {
    pub fn turned(&self, cx: &mut Context<Self>) {
        self.reading.turned();
        cx.notify();
    }

    /// All that was said in the open thread or agent, and what is going on.
    pub fn transcript(&self, cx: &Context<Self>) -> impl IntoElement + use<> {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let mut parts: Vec<(Part, AnyElement)> = vec![];
        leads::begin(s.place.server.is_none(), &self.swarm, &s.files.folder);
        // Only what the companion of this PC says can name a file on another computer.
        let others = if self.swarm == *self.all.here() && s.world().session(&s.open).is_some_and(|x| x.is_companion()) { self.all.called(cx) } else { vec![] };
        let select = &self.reading.select;
        let written = |l: &Live| {
            select.written(Part::Text(l.step), l.text.trim());
            (Part::Text(l.step), leads::naming(&others, || prose(&t, ("text", l.step as u64), l.text.trim(), true)).into_any_element())
        };
        let mut lives = s.lives().peekable();
        self.reading.select.of(&s.open, t);
        let bubble = |text: &str| {
            row().justify_end().child(div().min_w_0().max_w(px(460.)).px(px(BUBBLE)).py(px(10.)).rounded(t.round(14.)).bg(t.fill).border_1().border_color(t.frame).text_size(px(15.)).line_height(px(23.)).text_color(t.text).child(plain(&t, text.trim().to_string()).kind(Kind::Bubble))).into_any_element()
        };
        let mut show = None;
        let mut stopped = 0; // many can be stopped at once, and that is one line
        let hidden = s.hidden();
        let called = s.world().leader_called();
        let begins = s.begins();
        if let Some(first) = begins {
            parts.push((Part::Passing, small(&t, "Older messages come when you scroll up").into_any_element()));
            // It belongs to one of those, and is there with it later.
            if let Some(x) = s.world().session(&s.open).filter(|x| x.taken().is_some_and(|n| n < first) && !x.is_held()) {
                parts.push((Part::Passing, self.whose_line(x, cx).into_any_element()));
            }
        }
        // Those before the first message that is there come with the older ones.
        let first = s.messages.first().filter(|_| begins.is_some()).map_or(0, |m| m.step);
        let mut marks = s.shortened.iter().filter(|m| m.step > first).peekable();
        let mark = |m: &Shortened| (Part::Shortened(m.step), self.shortened(m, cx).into_any_element());
        for (i, m) in s.messages.iter().enumerate().filter(|(_, m)| !hidden.contains(&m.n)) {
            // What was said while this is being written comes after it.
            while let Some(l) = lives.next_if(|l| l.step < m.step) {
                while let Some(x) = marks.next_if(|x| x.step <= l.step) {
                    parts.push(mark(x));
                }
                parts.push(written(l));
            }
            // It was done after what the person had said for this step, and before the answer.
            while let Some(x) = marks.next_if(|x| x.step < m.step || x.step == m.step && m.role == "assistant") {
                parts.push(mark(x));
            }
            match m.role.as_str() {
                "user" => {
                    // No items_end here: the row of the bubble would not be as wide as the chat, and in a narrow one go over its left edge.
                    let to = self.answers_line(m, cx).map(|l| col().gap(px(4.)).child(row().justify_end().child(l.min_w_0())));
                    let files = sent_files(&t, m);
                    parts.push((Part::Message(m.n), match to.or(files.is_some().then(|| col().gap(px(6.)))) {
                        Some(d) => d.children(files).when(!m.text.trim().is_empty(), |d| d.child(bubble(&m.text))).into_any_element(),
                        None => bubble(&m.text),
                    }));
                    if let Some(x) = s.world().session(&s.open).filter(|x| x.taken() == Some(m.n) && !x.is_held()) {
                        parts.push((Part::Whose, self.whose_line(x, cx).into_any_element()));
                    }
                }
                "companion" => parts.push((Part::Message(m.n), self.from_companion(&m.text, cx))),
                "update" if matches!(ended(&m.text), Some((_, End::Stopped))) => {
                    stopped += 1;
                    let next = s.messages.get(i + 1).is_some_and(|m| m.role == "update" && matches!(ended(&m.text), Some((_, End::Stopped))));
                    if !next {
                        let what = if stopped == 1 { ended(&m.text).map(|(title, _)| title.to_string()).unwrap_or_default() } else { count(stopped, "agent") };
                        parts.push((Part::Message(s.messages[i + 1 - stopped].n), small_words(&t, format!("You stopped {what}")).into_any_element()));
                        stopped = 0;
                    }
                }
                "update" if !happened(&m.text, &called).is_empty() => parts.push((Part::Message(m.n), col().gap(px(4.)).children(happened(&m.text, &called).into_iter().map(|l| small_words(&t, l))).into_any_element())),
                "update" => parts.push((Part::Message(m.n), match ended(&m.text) {
                    Some((title, End::Done)) => done_line(&t, format!("Finished: {title}")).into_any_element(),
                    Some((title, End::Waits)) => small_words(&t, format!("Finished, but not in yet: {title}")).into_any_element(),
                    Some((title, End::Open)) => small_words(&t, format!("Not finished: {title}")).into_any_element(),
                    Some((title, End::Failed | End::Stopped)) => small_words(&t, format!("Did not finish: {title}")).text_color(t.err).into_any_element(),
                    // What an automation did, or what it wants done: the lines that are quoted.
                    None => {
                        let (first, quoted) = (automated(m), quoted(&m.text));
                        col().gap(px(4.)).child(small_words(&t, first)).when(!quoted.is_empty(), |d| d.child(prose(&t, ("quoted", m.n as u64), &quoted, false))).into_any_element()
                    }
                })),
                "assistant" => {
                    if !m.text.trim().is_empty() {
                        self.reading.select.written(Part::Text(m.step), m.text.trim());
                        parts.push((Part::Text(m.step), div().child(leads::naming(&others, || prose(&t, ("text", m.step as u64), m.text.trim(), false))).children(self.read_button(m.n, &m.text, cx)).into_any_element()));
                    }
                    if !m.failed.is_empty() {
                        parts.push((Part::Failed(m.n), small_words(&t, m.failed.clone()).text_color(t.err).into_any_element()));
                    }
                    // An agent that was started here is shown as it is now.
                    let (started, other): (Vec<Call>, Vec<Call>) = s.answered(m).into_iter().partition(|c| ["start_task", "start_thread"].contains(&c.name.as_str()));
                    let lines = did(&other, true);
                    if !lines.is_empty() {
                        parts.push((Part::Message(m.n), col().gap(px(16.)).children(lines.into_iter().map(|l| done_line(&t, l))).into_any_element()));
                    }
                    let ids = started.iter().filter_map(|c| s.world().agents(|a| s.answer(&c.id).is_some_and(|m| m.text.contains(&a.id))).first().map(|a| a.id.clone()));
                    let rows: Vec<_> = ids.collect::<Vec<_>>().iter().filter_map(|id| s.world().session(id)).map(|a| self.agent_row("said", &self.swarm, a, cx)).collect();
                    // And so is a thread that the companion began.
                    let threads = started.iter().filter_map(|c| s.answer(&c.id)).filter_map(|a| s.world().threads().into_iter().find(|x| a.text.contains(&x.id)));
                    let rows: Vec<_> = rows.into_iter().chain(threads.enumerate().map(|(i, x)| self.thread_row(BEGUN + m.n as usize * 100 + i, &self.swarm, x, cx))).collect();
                    if !rows.is_empty() {
                        parts.push((Part::Agents(m.n), panel(&t).p(px(5.)).children(rows).into_any_element()));
                    }
                    if m.calls.iter().any(|c| s.is_shown(&c.id)) {
                        show = Some(parts.len());
                    }
                }
                _ => {}
            }
        }
        for l in lives {
            while let Some(x) = marks.next_if(|x| x.step <= l.step) {
                parts.push(mark(x));
            }
            parts.push(written(l));
        }
        parts.extend(marks.map(mark));
        // A stop comes after all that was said.
        if let Some(x) = s.world().session(&s.open).filter(|x| x.is_held()) {
            parts.push((Part::Whose, self.whose_line(x, cx).into_any_element()));
        }
        if let Some(text) = &s.sending {
            let files = s.sending_files.iter().map(|f| row().justify_end().child(tile(&t, f)));
            parts.push((Part::Passing, col().gap(px(6.)).children(files).when(!text.is_empty(), |d| d.child(bubble(text))).into_any_element()));
        }
        if let Some(d) = s.doing().filter(|_| s.is_up()) {
            parts.push((Part::Passing, working(&t, "doing", d).into_any_element()));
        } else if s.is_opening() && s.is_up() && s.place.server.is_some() {
            parts.push((Part::Passing, working(&t, "opening", "Opening").into_any_element()));
        }
        // Of the companion it stands with the message, and of a run of an automation with its end.
        let said = s.messages.iter().rev().find(|m| m.role == "assistant").is_some_and(|m| m.failed == s.problem)
            || s.messages.last().is_some_and(|m| m.role == "update" && m.text.starts_with(AUTOMATION) && quoted(&m.text) == s.problem.trim());
        if !s.problem.is_empty() && !said {
            parts.push((Part::Passing, small_words(&t, s.problem.clone()).text_color(t.err).into_any_element()));
        }
        if let Some(at) = show.filter(|_| s.cards.iter().any(|c| !c.added)) {
            let shown = self.cards(cx).into_any_element();
            parts.insert(at, (Part::Cards, shown));
        }
        let (paths, wanted) = leads::end();
        for w in wanted {
            // Not while this frame is made.
            cx.spawn(async move |this, cx| {
                let me = w.on.clone();
                let look = move |api| leads::look_in(&api, &w.addresses, &w.folder);
                let asked = w.on.update(cx, |s, cx| s.asked(cx, look, move |_, got, _| _ = got.map(|l| leads::found_in(&me, l))));
                if let Ok(asked) = asked {
                    asked.await;
                    // One on another computer is not in what this window looks at.
                    let _ = this.update(cx, |_, cx| cx.notify());
                }
            })
            .detach();
        }
        if !paths.is_empty() {
            let there = cx.background_executor().spawn(async move { leads::look_up(paths) });
            cx.spawn(async move |this, cx| {
                if leads::found(there.await) {
                    let _ = this.update(cx, |_, cx| cx.notify());
                }
            })
            .detach();
        }
        let on = self.swarm.clone();
        let older = begins.map(|_| Box::new(move |cx: &mut gpui::App| on.update(cx, |s, cx| s.read_older(cx))) as Older);
        self.reads(&self.focus, |a| &a.reading, cx).child(self.reading.show(parts, self.focus.clone(), older))
    }

    /// Around text that somebody reads. After a click there it has the keys, to copy. Writing goes on in the box.
    pub fn reads(&self, focus: &FocusHandle, of: fn(&App) -> &Reading, cx: &Context<Self>) -> Div {
        div()
            .key_context(if self.has_space(cx) { "Composer Conversation Voiced" } else { "Composer Conversation" })
            .on_action(cx.listener(|a, _: &crate::app::Speak, _, cx| a.press_voice(cx)))
            .track_focus(focus)
            .on_action(cx.listener(|a, _: &crate::app::Send, window, cx| a.send(window, cx)))
            .on_action(cx.listener(move |a, _: &Copy, _, cx| of(a).select.copy(cx)))
            .on_action(cx.listener(move |a, _: &SelectAll, _, cx| {
                of(a).select.all(cx);
                cx.notify();
            }))
            .on_action(cx.listener(|a, _: &Paste, window, cx| {
                window.focus(&a.input.focus_handle(cx));
                if !a.paste_files(cx) {
                    a.input.update(cx, |i, cx| i.paste(&Paste, window, cx));
                }
            }))
            .on_key_down(cx.listener(|a, e: &KeyDownEvent, window, cx| {
                let (k, m) = (&e.keystroke, e.keystroke.modifiers);
                let letters = k.key_char.as_ref().filter(|c| !c.chars().any(char::is_control) && !m.control && !m.alt && !m.platform);
                if letters.is_some() || k.key == "backspace" {
                    window.focus(&a.input.focus_handle(cx));
                    cx.stop_propagation();
                }
                if let Some(c) = letters {
                    a.input.update(cx, |i, cx| i.replace_text_in_range(None, c, window, cx));
                }
            }))
    }

    /// The box to write in, with the model and where the words go.
    pub fn composer(&self, space: Size<Pixels>, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = self.swarm.read(cx);
        if s.is_resting() {
            return div().w_full().child(self.rests_line(cx)).children(self.files_line(cx));
        }
        // Something can also be said while it works.
        let goes = self.box_goes(cx);
        let send = match &goes {
            Goes::Answer(on, _) => on.read(cx).is_up(),
            Goes::Message | Goes::Over(_) => s.can_send() && s.example.is_none() && !self.is_bringing(),
        };
        let label = if matches!(goes, Goes::Answer(..)) { "Answer" } else { "Send" };
        let (stop, open, there) = (s.running && s.is_up() && self.box_is_free(cx), s.open.clone(), self.swarm.clone());
        let width = space.width.min(px(COMPOSER_MAX));
        let narrow = width < px(NARROW);
        // Then voice mode is beside the text, and the model keeps its room.
        let small = width < px(400.);
        let apart = width < px(APART);
        let computer = self.goes_to(if apart { width - px(18.) } else { (width * 0.27).min(px(220.)) }, cx);
        let models = self.model_buttons(width, cx);
        let (above, beside) = match (narrow, apart) {
            (true, _) => (Some(models.children(computer)), None),
            (false, true) => (computer, Some(models)),
            _ => (None, Some(row().flex_1().min_w_0().gap(px(6.)).child(models).children(computer))),
        };
        let foot = row()
            .min_w_0()
            .gap(px(6.))
            .when(narrow, |d| d.justify_end())
            .children(beside)
            .when(!small, |d| d.children(self.voice_button(38., cx)))
            // Its place stays, so that nothing moves under the mouse.
            .map(|d| if self.is_voiced(cx) { d.child(div().flex_none().w(px(38.))) } else { d.child(self.microphone(cx)) })
            .map(|d| {
                if stop {
                    let of = ElementId::Name(format!("stop-{}", key(&there, &open)).into());
                    d.child(Seen::new(of, button(&t, "stop", "Stop", false, true), cx.listener(move |_, _, _, cx| there.update(cx, |s, cx| s.halt(&open, false, cx)))))
                } else {
                    d.child(button(&t, "send", label, false, send).on_click(cx.listener(|a, _, window, cx| a.send(window, cx))))
                }
            });
        let bar = col()
            .w_full()
            .key_context(if self.has_space(cx) { "Composer Voiced" } else { "Composer" })
            .on_action(cx.listener(|a, _: &crate::app::Speak, _, cx| a.press_voice(cx)))
            .on_action(cx.listener(|a, _: &crate::app::Send, window, cx| a.send(window, cx)))
            .on_action(cx.listener(|a, _: &Copy, _, cx| a.reading.select.copy(cx)))
            .capture_action(cx.listener(|a, _: &Paste, _, cx| {
                if a.paste_files(cx) {
                    cx.stop_propagation();
                }
            }))
            .gap(px(4.))
            .p(px(8.))
            .rounded(t.round(14.))
            .bg(t.card)
            .border_1()
            .border_color(t.frame)
            .children(self.goes_line(&goes, cx))
            .children(self.kept_line().map(|d| d.px(px(7.))))
            .children(self.listening(&To::Box).map(|d| d.px(px(7.))))
            .children(self.voice_line(cx))
            .children(self.files_line(cx))
            .child(
                row()
                    .w_full()
                    .items_start()
                    .child(div().flex_1().min_w_0().px(px(7.)).py(px(5.)).text_size(px(15.)).text_color(t.text).when(!s.is_up(), |d| d.opacity(0.45)).child(self.input.clone()))
                    .when(small, |d| d.children(self.voice_button(30., cx))),
            )
            .children(above)
            .child(foot);
        div().relative().w_full().child(bar).children(self.model_popup(width, space.height, cx)).children(self.bypass_popup(width, space.height, cx))
    }
}
