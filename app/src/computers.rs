//! All computers that Swarm is on: this PC and the servers, each with a connection of its own.
//! What is asked about all of them is answered here, and always together with the computer it
//! is on: an ID says nothing without it.

use std::cmp::Reverse;
use std::collections::HashSet;

use gpui::{App, Entity};

use crate::home::Thread;
use crate::leads::Far;
use crate::remote::Line;
use crate::state::Swarm;
use crate::swarm::{Automation, Counts, Goal, Question, Session, Usage};
use crate::world::{Hour, State, World};

pub struct Computers {
    /// This PC is the first.
    all: Vec<Entity<Swarm>>,
}

/// Something, and where it is.
pub type There<'a, T> = Vec<(&'a Entity<Swarm>, T)>;

/// What waits for the person.
pub enum Need<'a> {
    Command(&'a Session),
    Chrome(&'a Session),
    Question(&'a Question),
    Goal(&'a Goal),
}

impl Computers {
    pub fn new(here: Entity<Swarm>) -> Computers {
        Computers { all: vec![here] }
    }

    pub fn here(&self) -> &Entity<Swarm> {
        &self.all[0]
    }

    pub fn servers(&self) -> &[Entity<Swarm>] {
        &self.all[1..]
    }

    pub fn iter(&self) -> impl Iterator<Item = &Entity<Swarm>> {
        self.all.iter()
    }

    pub fn has(&self, on: &Entity<Swarm>) -> bool {
        self.all.contains(on)
    }

    pub fn add(&mut self, server: Entity<Swarm>) {
        self.all.push(server);
    }

    /// This PC always stays.
    pub fn remove(&mut self, server: &Entity<Swarm>) {
        let mut first = true;
        self.all.retain(|on| std::mem::take(&mut first) || on != server);
    }

    /// By the name that `ssh` knows it by; "" is this PC.
    pub fn find(&self, name: &str, cx: &App) -> Option<&Entity<Swarm>> {
        self.all.iter().find(|on| on.read(cx).place.server.as_deref().unwrap_or("") == name)
    }

    /// The servers as the companion of this PC calls them, for the files there that it names: see leads.rs.
    pub fn called(&self, cx: &App) -> Vec<Far> {
        let far = |on: &Entity<Swarm>| {
            let s = on.read(cx);
            let name = s.place.ways.as_ref()?.called(s.place.server.as_deref()?)?;
            Some(Far { name, on: on.clone(), folder: s.files.folder.clone() })
        };
        self.servers().iter().filter_map(far).collect()
    }

    /// Its name, in short if no other one is called the same then.
    pub fn name(&self, on: &Entity<Swarm>, cx: &App) -> String {
        let place = &on.read(cx).place;
        let same = self.all.iter().filter(|o| o.read(cx).place.short() == place.short()).count();
        if same > 1 { place.name() } else { place.short() }.to_string()
    }

    /// The same inside a sentence.
    pub fn there(&self, on: &Entity<Swarm>, cx: &App) -> String {
        if on == self.here() { "this PC".into() } else { self.name(on, cx) }
    }

    /// Things from more than one computer are shown.
    pub fn is_mixed(&self, cx: &App) -> bool {
        self.all.iter().filter(|on| on.read(cx).loaded).count() > 1
    }

    /// What stands beside something that is not on this PC.
    pub fn label(&self, on: &Entity<Swarm>, cx: &App) -> Option<String> {
        (on != self.here() && self.is_mixed(cx)).then(|| self.name(on, cx))
    }

    /// Where a new thread goes: where the person wants it, if that one answers, then to a
    /// server, then to this PC.
    pub fn best(&self, wanted: Option<&str>, cx: &App) -> &Entity<Swarm> {
        let wanted = wanted.and_then(|name| self.find(name, cx));
        let all: Vec<_> = self.servers().iter().chain([self.here()]).collect();
        let first = |good: fn(&Swarm) -> bool| all.iter().copied().find(|on| good(on.read(cx)));
        wanted.filter(|on| on.read(cx).is_up()).or_else(|| first(|s| s.is_up() && s.is_ready())).or_else(|| first(Swarm::is_up)).or(wanted).unwrap_or(all[0])
    }

    fn worlds<'a>(&'a self, cx: &'a App) -> impl Iterator<Item = (&'a Entity<Swarm>, &'a World)> {
        self.all.iter().map(|on| (on, on.read(cx).world()))
    }

    /// Only where Swarm answers: elsewhere nobody knows what goes on.
    fn live<'a>(&'a self, cx: &'a App) -> impl Iterator<Item = (&'a Entity<Swarm>, &'a World)> {
        self.worlds(cx).filter(|(on, _)| on.read(cx).is_up())
    }

    /// The same, but a Swarm that is in the list twice only once.
    fn once<'a>(&'a self, list: impl Iterator<Item = (&'a Entity<Swarm>, &'a World)>) -> impl Iterator<Item = (&'a Entity<Swarm>, &'a World)> {
        let mut seen = HashSet::new();
        list.filter(move |(_, w)| w.companion().is_none_or(|x| seen.insert(x.id.as_str())))
    }

    /// Those that keep goals, also while they do not answer.
    pub fn with_goals<'a>(&'a self, cx: &'a App) -> Vec<&'a Entity<Swarm>> {
        self.once(self.worlds(cx)).filter(|(_, w)| w.goals.is_some()).map(|(on, _)| on).collect()
    }

    /// Those whose files are shown: of a Swarm that is in the list twice this PC, where they open without a copy.
    pub fn with_files<'a>(&'a self, cx: &'a App) -> Vec<&'a Entity<Swarm>> {
        self.once(self.worlds(cx)).map(|(on, _)| on).collect()
    }

    /// Those whose threads are shown. Of a Swarm that is in the list twice it is the one where something is open, or that answers.
    pub fn with_threads<'a>(&'a self, open: &Entity<Swarm>, cx: &'a App) -> There<'a, &'a World> {
        let mut list: Vec<_> = self.worlds(cx).collect();
        list.sort_by_key(|(on, _)| (*on != open || on.read(cx).open.is_empty(), !on.read(cx).is_up()));
        self.once(list.into_iter()).collect()
    }

    /// Those with a command that waits for the person, the longest wait first.
    pub fn asking<'a>(&'a self, cx: &'a App) -> There<'a, &'a Session> {
        let mut list: Vec<_> = self.live(cx).flat_map(|(on, w)| w.asking().into_iter().map(move |x| (on, x))).collect();
        list.sort_by_key(|(_, x)| x.asks.as_ref().map(|a| a.at));
        list
    }

    /// The questions that are with the person, the oldest first, and offers after them: for the block and for voice mode.
    /// One whose answer is on its way is none of them any more.
    pub fn questions<'a>(&'a self, cx: &'a App) -> There<'a, &'a Question> {
        let mut list: Vec<_> = self.once(self.live(cx)).flat_map(|(on, w)| w.for_person().filter(move |q| !on.read(cx).is_answering(&q.id)).map(move |q| (on, q))).collect();
        list.sort_by_key(|(_, q)| (q.offer, q.created));
        list
    }

    /// The questions that are with the person on each computer that does not answer now.
    pub fn questions_away<'a>(&'a self, cx: &'a App) -> There<'a, Vec<&'a Question>> {
        let mut list: Vec<_> = self.worlds(cx).filter(|(on, _)| on.read(cx).example.is_none()).collect();
        list.sort_by_key(|(on, _)| !on.read(cx).is_up());
        self.once(list.into_iter()).filter(|(on, _)| !on.read(cx).is_up()).map(|(on, w)| (on, w.for_person().filter(|q| !q.offer && q.run.is_none()).collect())).collect()
    }

    /// The commands that the person can run, and what became of them, the oldest first. Those of a computer that does not answer are there too.
    pub fn given<'a>(&'a self, cx: &'a App) -> There<'a, &'a Question> {
        let mut list: Vec<_> = self.once(self.worlds(cx)).flat_map(|(on, w)| w.questions.iter().flatten().filter(move |q| q.run.is_some() && !on.read(cx).is_answering(&q.id)).map(move |q| (on, q))).collect();
        list.sort_by_key(|(_, q)| q.created);
        list
    }

    /// All that waits for the person: commands, those that wait in Chrome, questions, and goals. A goal is there too if something in
    /// one of its threads waits: only the person can tell whether that is the same.
    pub fn needs<'a>(&'a self, cx: &'a App) -> There<'a, Need<'a>> {
        let mut list: Vec<_> = self.asking(cx).into_iter().map(|(on, x)| (on, Need::Command(x))).collect();
        list.extend(self.once(self.live(cx)).flat_map(|(on, w)| w.sessions.iter().filter(|x| x.waits_in_chrome() && x.asks.is_none()).map(move |x| (on, Need::Chrome(x)))));
        list.extend(self.questions(cx).into_iter().filter(|(_, q)| !q.offer).map(|(on, q)| (on, Need::Question(q))));
        // A goal waits as well while its computer does not answer.
        list.extend(self.once(self.worlds(cx)).flat_map(|(on, w)| w.goals.iter().flatten().filter(|g| g.is_open() && !g.waits.is_empty()).map(move |g| (on, Need::Goal(g)))));
        list
    }

    /// Those whose Swarm is too old for questions.
    pub fn without_questions<'a>(&'a self, cx: &'a App) -> Vec<&'a Entity<Swarm>> {
        self.live(cx).filter(|(on, w)| on.read(cx).loaded && w.questions.is_none()).map(|(on, _)| on).collect()
    }

    /// Those that wait for the person, those that work, the others.
    pub fn agents<'a>(&'a self, cx: &'a App) -> There<'a, &'a Session> {
        let mut list: Vec<_> = self.worlds(cx).flat_map(|(on, w)| w.agents(|_| true).into_iter().map(move |x| (on, x))).collect();
        list.sort_by_cached_key(|(on, x)| {
            let up = on.read(cx).is_up();
            (!up || x.state() != State::Asks, !up || x.state() != State::Working, -x.updated)
        });
        list
    }

    /// Threads in which something works, the busiest first.
    pub fn busy<'a>(&'a self, cx: &'a App) -> There<'a, (&'a Session, Thread)> {
        let mut list: Vec<_> = self.live(cx).flat_map(|(on, w)| w.busy().into_iter().map(move |x| (on, x))).collect();
        list.sort_by_key(|(_, (x, t))| (Reverse(t.asks), Reverse(t.runs()), -x.updated));
        list
    }

    /// Agents that were started without a chat, such as with "swarm do", or by the companion itself, and work.
    pub fn alone<'a>(&'a self, cx: &'a App) -> There<'a, &'a Session> {
        self.live(cx).flat_map(|(on, w)| w.alone().filter(|s| s.runs()).map(move |x| (on, x))).collect()
    }

    /// Those that run next come first.
    pub fn automations<'a>(&'a self, cx: &'a App) -> There<'a, &'a Automation> {
        let mut list: Vec<_> = self.worlds(cx).flat_map(|(on, w)| w.automations.iter().map(move |a| (on, a))).collect();
        list.sort_by_key(|(_, a)| a.order());
        list
    }

    /// Where automations could run and are paused, or are not.
    pub fn with_automations<'a>(&'a self, paused: bool, cx: &'a App) -> Vec<&'a Entity<Swarm>> {
        self.live(cx).filter(|(on, w)| on.read(cx).all_paused() == paused && w.automations.iter().any(|a| a.lives())).map(|(on, _)| on).collect()
    }

    /// How much works and waits, as each Swarm counts it.
    pub fn counts(&self, cx: &App) -> Counts {
        self.once(self.live(cx)).fold(Counts::default(), |all, (_, w)| Counts { working: all.working + w.counts.working, waits: all.waits + w.counts.waits })
    }

    /// In how many threads of a companion something works.
    pub fn led(&self, cx: &App) -> usize {
        self.once(self.live(cx)).map(|(_, w)| w.led()).sum()
    }

    pub fn goals_waiting(&self, cx: &App) -> usize {
        self.once(self.live(cx)).map(|(_, w)| w.goals_waiting()).sum()
    }

    /// How many work, wait for the person or lead others. The companion only counts when it waits.
    pub fn running(&self, cx: &App) -> usize {
        self.live(cx).map(|(_, w)| w.sessions.iter().filter(|s| s.runs() && (!s.is_companion() || s.asks.is_some())).count()).sum()
    }

    pub fn working(&self, cx: &App) -> usize {
        self.live(cx).map(|(_, w)| w.working(|_| true)).sum()
    }

    pub fn finished_today(&self, cx: &App) -> usize {
        self.worlds(cx).map(|(_, w)| w.finished_today()).sum()
    }

    pub fn failed_today(&self, cx: &App) -> usize {
        self.worlds(cx).map(|(_, w)| w.failed_today()).sum()
    }

    pub fn used_today(&self, cx: &App) -> Usage {
        total(self.worlds(cx).map(|(_, w)| &w.today))
    }

    /// The last 24 hours, oldest first.
    pub fn hours(&self, cx: &App) -> Vec<Hour> {
        let mut all: Vec<Hour> = vec![];
        for (_, w) in self.worlds(cx) {
            if all.is_empty() {
                all = w.hours.clone();
                continue;
            }
            for h in &mut all {
                if let Some(o) = w.hours.iter().find(|o| o.name == h.name) {
                    h.used.add(&o.used);
                }
            }
        }
        all
    }

    /// Those that should answer and do not.
    pub fn lost<'a>(&'a self, cx: &'a App) -> Vec<&'a Entity<Swarm>> {
        self.all.iter().filter(|on| on.read(cx).is_missed()).collect()
    }

    /// That there is no answer from there, in a few words.
    pub fn silence(&self, on: &Entity<Swarm>, cx: &App) -> String {
        let s = on.read(cx);
        match s.line {
            Line::Off => "Swarm is not running on this PC".into(),
            Line::Lost(_) if on == self.here() => "Swarm does not work on this PC".into(),
            _ if on == self.here() => s.awaits(),
            _ => format!("No answer from {}", self.there(on, cx)),
        }
    }
}

pub fn total<'a>(all: impl Iterator<Item = &'a Usage>) -> Usage {
    all.fold(Usage::default(), |mut sum, u| {
        sum.add(u);
        sum
    })
}

/// Names something of one computer among all of them.
pub fn key(on: &Entity<Swarm>, id: &str) -> String {
    format!("{}-{id}", on.entity_id().as_u64())
}
