//! Everything there is on one computer besides the open conversation: projects, threads,
//! agents and what was used.

use std::collections::{HashMap, HashSet};

use crate::swarm::{Automation, Counts, Goal, Machine, Project, Question, Session, Threads, Usage};

pub const HOUR: i64 = 60 * 60 * 1000;
/// A thread in which nothing happened for longer is hidden at first.
pub const OLD: i64 = 3 * 24 * HOUR;
/// The companion is called so until the person gives it a name.
pub const UNNAMED: &str = "Companion";

#[derive(Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
pub enum State {
    /// It wants to run a risky command and waits for the person.
    Asks,
    Working,
    Failed,
    Stopped,
    /// It has a question, or its work cannot go in yet.
    Waiting,
    Done,
}

impl State {
    pub fn word(self) -> &'static str {
        match self {
            State::Asks => "Waits for you",
            State::Working => "Working",
            State::Failed => "Failed",
            State::Stopped => "Stopped",
            State::Waiting => "Waiting",
            State::Done => "Done",
        }
    }
}

impl Session {
    pub fn state(&self) -> State {
        match self.status.as_str() {
            "running" if self.asks.is_some() => State::Asks,
            "running" => State::Working,
            "stopped" => State::Stopped,
            "failed" => State::Failed,
            _ if !self.error.is_empty() => State::Failed,
            _ if self.unfinished || !self.waits.is_empty() => State::Waiting,
            _ => State::Done,
        }
    }

    pub fn runs(&self) -> bool {
        self.status == "running"
    }

    /// What it waits for, if its plan is used up or the service has no room.
    pub fn rest(&self) -> Option<String> {
        let at = until(self.rests);
        (self.rests > 0).then(|| if self.tries { format!("Tries again at {at}") } else { format!("Waits until {at} and then goes on") })
    }

    /// Why it ended. What only makes it wait is no problem.
    pub fn problem(&self) -> String {
        if self.rests > 0 { String::new() } else { self.error.clone() }
    }

    pub fn is_agent(&self) -> bool {
        self.kind == "task"
    }

    pub fn is_companion(&self) -> bool {
        self.kind == "companion"
    }

    /// The companion that works for this Swarm in place of this one, which rests.
    pub fn rests_for(&self) -> Option<&str> {
        self.lead.as_ref().map(|l| l.afar.as_str()).filter(|by| self.is_companion() && !by.is_empty())
    }

    /// The companion began it.
    pub fn is_led(&self) -> bool {
        self.lead.as_ref().is_some_and(|l| l.started)
    }

    /// The companion began it, and the person did not take it over.
    pub fn is_companions(&self) -> bool {
        self.is_led() && self.taken().is_none()
    }

    /// The number of the message with which the person took it over from the companion.
    pub fn taken(&self) -> Option<i64> {
        self.lead.as_ref().map(|l| l.taken).filter(|n| *n > 0)
    }

    /// The person stopped it, and the companion, which began it, does nothing there until they say so. That is not the
    /// status: it can work or have ended.
    pub fn is_held(&self) -> bool {
        self.lead.as_ref().is_some_and(|l| l.started && l.stopped)
    }

    pub fn name(&self) -> String {
        if self.title.is_empty() { "New thread".into() } else { self.title.clone() }
    }
}

impl Automation {
    /// Those that run next come first. One that waits for new work has no time, but it has not
    /// ended. While it is off, the time for what went in says nothing.
    pub fn order(&self) -> (bool, bool, i64) {
        let at = if self.paused && !self.after.is_empty() { 0 } else { self.at };
        (!self.lives(), at == 0, at)
    }
}

impl Usage {
    pub fn add(&mut self, u: &Usage) {
        self.steps += u.steps;
        self.input += u.input;
        self.output += u.output;
        self.cost_nanos += u.cost_nanos;
        self.plan_nanos += u.plan_nanos;
        self.unpriced += u.unpriced;
    }
}

/// What was used in one hour of the day.
#[derive(Clone, Default)]
pub struct Hour {
    /// Such as "14:00".
    pub name: String,
    pub used: Usage,
}

#[derive(Clone, Default)]
pub struct World {
    pub projects: Vec<Project>,
    /// Threads, agents and the companion.
    pub sessions: Vec<Session>,
    /// Old threads that are not among them, by their IDs.
    pub older: HashSet<String>,
    /// How much works and waits, as Swarm counts it.
    pub counts: Counts,
    /// Why the companion is not told now what happened in its threads. Empty if it is.
    pub held: String,
    /// The companion can get another name here.
    pub names: bool,
    /// The open ones, the first one first, and then those that are done, the last one first. None from a Swarm that knows none.
    pub goals: Option<Vec<Goal>>,
    /// Those that are open, the first one first, and then those that ended last. None from a Swarm that knows none.
    pub questions: Option<Vec<Question>>,
    /// How busy the computer is, while that is known.
    pub machine: Option<Machine>,
    /// Those that run next come first, those that have ended last.
    pub automations: Vec<Automation>,
    pub today: Usage,
    /// The last 24 hours, oldest first.
    pub hours: Vec<Hour>,
    /// What each automation used in the last 30 days.
    pub automated: Vec<Usage>,
    /// What each project used in the last 30 days, split by the kind of session. Hearing and
    /// speaking are the kind `voice`.
    pub month: Vec<Usage>,
    /// What each thread has cost with all of its agents.
    pub spent: HashMap<String, i64>,
    /// What each agent did last, in words.
    pub doing: HashMap<String, String>,
}

impl World {
    pub fn session(&self, id: &str) -> Option<&Session> {
        self.sessions.iter().find(|s| s.id == id)
    }

    pub fn companion(&self) -> Option<&Session> {
        self.sessions.iter().find(|s| s.is_companion())
    }

    /// What the companion is called.
    pub fn companion_name(&self) -> String {
        self.companion().map(|x| x.title.clone()).filter(|n| !n.is_empty()).unwrap_or(UNNAMED.into())
    }

    /// The same inside a sentence: "your companion" until it has a name.
    pub fn companion_called(&self) -> String {
        Some(self.companion_name()).filter(|n| n != UNNAMED).unwrap_or("your companion".into())
    }

    /// What the companion is called that works for this Swarm: the one of another computer while the own one rests. The threads
    /// that a companion began have this name.
    pub fn leader_name(&self) -> String {
        let other = self.companion().filter(|x| x.rests_for().is_some()).and_then(|x| x.lead.as_ref()).map(|l| l.name.clone());
        other.filter(|n| !n.is_empty()).unwrap_or_else(|| self.companion_name())
    }

    /// The same inside a sentence.
    pub fn leader_called(&self) -> String {
        Some(self.leader_name()).filter(|n| n != UNNAMED).unwrap_or("your companion".into())
    }

    /// The conversations with the Orchestrator, last changed first.
    /// What the person began. Chats that were runs of automations, before all runs went on in one thread, are on their page.
    pub fn threads(&self) -> Vec<&Session> {
        let mut list: Vec<_> = self.sessions.iter().filter(|s| s.kind == "chat" && s.automation.is_empty()).collect();
        list.sort_by_key(|s| -s.updated);
        list
    }

    /// Agents that were started without a chat, or by the companion itself.
    pub fn alone(&self) -> impl Iterator<Item = &Session> {
        let own = self.companion().map(|c| c.id.as_str());
        self.sessions.iter().filter(move |s| s.kind != "chat" && !s.is_companion() && (s.chat.is_empty() || own == Some(&s.chat)))
    }

    /// Threads, and agents without one, that ended since then. Not what the person stopped, or what has a question for them.
    pub fn ended_since(&self, at: i64) -> Vec<&Session> {
        let threads = self.threads().into_iter().filter(|s| s.since >= at && self.thread(s).runs() == 0);
        let all = threads.chain(self.alone().filter(|s| s.since >= at));
        all.filter(|s| !s.runs() && s.state() != State::Stopped && !s.waits_in_chrome() && !self.has_question(&s.id)).collect()
    }

    /// Those with a command that waits for the person, the longest wait first.
    pub fn asking(&self) -> Vec<&Session> {
        let mut list: Vec<_> = self.sessions.iter().filter(|s| s.state() == State::Asks).collect();
        list.sort_by_key(|s| s.asks.as_ref().map(|a| a.at));
        list
    }

    /// Agents that `which` wants: those that wait for the person, those that work, the others.
    pub fn agents(&self, which: impl Fn(&Session) -> bool) -> Vec<&Session> {
        let mut list: Vec<_> = self.sessions.iter().filter(|s| s.is_agent() && which(s)).collect();
        list.sort_by_key(|s| (s.state() != State::Asks, s.state() != State::Working, -s.updated));
        list
    }

    /// How many open goals say what waits for the person. If that can be the command, the question or the request for Chrome that waits in a thread of the goal,
    /// it is counted there.
    pub fn goals_waiting(&self) -> usize {
        let asks = |g: &Goal| g.threads.iter().filter_map(|h| self.session(&h.id)).any(|x| self.thread(x).asks > 0 || x.waits_in_chrome() || self.has_question(&x.id));
        self.goals.iter().flatten().filter(|g| g.is_open() && !g.waits.is_empty() && !asks(g)).count()
    }

    pub fn working(&self, which: impl Fn(&Session) -> bool) -> usize {
        self.sessions.iter().filter(|s| s.is_agent() && s.state() == State::Working && which(s)).count()
    }

    pub fn finished_since(&self, at: i64) -> usize {
        self.sessions.iter().filter(|s| s.is_agent() && s.state() == State::Done && s.since >= at).count()
    }

    pub fn project(&self, id: &str) -> Option<&Project> {
        self.projects.iter().find(|p| p.id == id)
    }

    /// Puts in what has changed.
    pub fn put(&mut self, s: Session) {
        if !s.runs() {
            self.doing.remove(&s.id);
        }
        match self.sessions.iter_mut().find(|o| o.id == s.id) {
            Some(o) => *o = s,
            None => {
                self.older.remove(&s.id);
                self.sessions.push(s);
            }
        }
    }

    /// Adds the threads that are not there yet. What is there can be newer.
    pub fn put_threads(&mut self, all: Threads) {
        let there: HashSet<String> = self.sessions.iter().map(|s| s.id.clone()).collect();
        self.sessions.extend(all.sessions.into_iter().filter(|s| !there.contains(&s.id)));
        self.older = all.older.into_iter().filter(|id| !there.contains(id)).collect();
    }

    /// What comes late does not replace what is newer.
    pub fn put_goal(&mut self, g: Goal) {
        let all = self.goals.get_or_insert_default();
        if all.iter().any(|o| o.id == g.id && o.updated > g.updated) {
            return;
        }
        all.retain(|o| o.id != g.id);
        all.push(g);
        all.sort_by(|a, b| (a.ended > 0, -a.ended, a.created, &a.id).cmp(&(b.ended > 0, -b.ended, b.created, &b.id)));
    }

    /// What comes late does not replace what is newer.
    pub fn put_question(&mut self, q: Question) {
        let all = self.questions.get_or_insert_default();
        if all.iter().any(|o| o.id == q.id && o.updated > q.updated) {
            return;
        }
        all.retain(|o| o.id != q.id);
        all.push(q);
        all.sort_by(|a, b| (a.ended > 0, -a.ended, a.created, &a.id).cmp(&(b.ended > 0, -b.ended, b.created, &b.id)));
    }

    pub fn question(&self, id: &str) -> Option<&Question> {
        self.questions.iter().flatten().find(|q| q.id == id)
    }

    /// Those that are with the person now, the first one first, and offers too.
    pub fn for_person(&self) -> impl Iterator<Item = &Question> {
        self.questions.iter().flatten().filter(|q| q.is_theirs())
    }

    /// Something in this thread waits for the person's answer.
    pub fn has_question(&self, thread: &str) -> bool {
        self.for_person().any(|q| !q.offer && q.thread == thread)
    }

    pub fn put_automation(&mut self, a: Automation) {
        self.automations.retain(|o| o.id != a.id);
        self.automations.push(a);
        self.sort_automations();
    }

    pub fn sort_automations(&mut self) {
        self.automations.sort_by(|a, b| (a.order(), &a.id).cmp(&(b.order(), &b.id)));
    }

    pub fn put_project(&mut self, p: Project) {
        match self.projects.iter_mut().find(|o| o.id == p.id) {
            Some(o) => *o = p,
            None => self.projects.push(p),
        }
    }
}

/// A time on the person's clock: "14:05", with the day if it is another one.
pub fn until(at: i64) -> String {
    let local = |ms: i64| {
        let mut t: libc::tm = unsafe { std::mem::zeroed() };
        let secs = (ms / 1000) as libc::time_t;
        unsafe { libc::localtime_r(&secs, &mut t) };
        t
    };
    let (t, now) = (local(at), local(crate::state::now()));
    let day = if (t.tm_yday, t.tm_year) == (now.tm_yday, now.tm_year) { "" } else { ["Sunday ", "Monday ", "Tuesday ", "Wednesday ", "Thursday ", "Friday ", "Saturday "][t.tm_wday as usize] };
    format!("{day}{:02}:{:02}", t.tm_hour, t.tm_min)
}

/// When something was: "14:05" today, and "24 Dec 14:05" on any other day.
pub fn since(at: i64) -> String {
    let (day, time) = (clock(at), until(at));
    if day.1 == clock(crate::state::now()).1 {
        return time;
    }
    format!("{} {}", day_of(&day.0), time.rsplit(' ').next().unwrap_or(""))
}

/// "24 Dec 2025", for what can be years ago.
pub fn date(at: i64) -> String {
    let day = clock(at).0;
    format!("{} {}", day_of(&day), &day[..4])
}

/// "24 Dec" of what `clock` says.
fn day_of(day: &str) -> String {
    let month = day[5..7].parse::<usize>().unwrap_or(1);
    let name = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"][month - 1];
    format!("{} {name}", day[8..10].trim_start_matches('0'))
}

/// The time of the person's clock: "2026-12-24 14:00", like Swarm names an hour, and the
/// moment this day began.
pub fn clock(at: i64) -> (String, i64) {
    let mut t: libc::tm = unsafe { std::mem::zeroed() };
    let secs = at / 1000;
    unsafe { libc::localtime_r(&secs, &mut t) };
    let name = format!("{:04}-{:02}-{:02} {:02}:00", t.tm_year + 1900, t.tm_mon + 1, t.tm_mday, t.tm_hour);
    (t.tm_hour, t.tm_min, t.tm_sec) = (0, 0, 0);
    t.tm_isdst = -1;
    (name, unsafe { libc::mktime(&mut t) } * 1000)
}

/// How far the clock on the wall is ahead of UTC, in milliseconds.
pub fn zone() -> i64 {
    let mut t: libc::tm = unsafe { std::mem::zeroed() };
    let secs = (crate::state::now() / 1000) as libc::time_t;
    unsafe { libc::localtime_r(&secs, &mut t) };
    t.tm_gmtoff as i64 * 1000
}

pub fn dollars(nanos: i64) -> String {
    let d = nanos as f64 / 1e9;
    if d > 0. && d < 0.01 { "under $0.01".into() } else if d < 1000. { format!("${d:.2}") } else { format!("${d:.0}") }
}

pub fn short(n: i64) -> String {
    let n = n as f64;
    match n {
        ..1e3 => format!("{n}"),
        ..1e4 => format!("{:.1}K", n / 1e3),
        ..1e6 => format!("{:.0}K", n / 1e3),
        ..1e7 => format!("{:.1}M", n / 1e6),
        ..1e9 => format!("{:.0}M", n / 1e6),
        _ => format!("{:.1}B", n / 1e9),
    }
}
