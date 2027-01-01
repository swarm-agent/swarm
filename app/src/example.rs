//! A made-up busy day, only with --try: many threads and agents on two computers, to see how
//! the screens hold up. None of it is in Swarm, and nothing here ever ran.

use serde_json::json;

use crate::chrome::Browser;
use crate::state::now;
use crate::swarm::{Ask, Automation, Call, Counts, Fill, Hand, Lead, Machine, Message, Outside, Project, Question, Session, Through, Usage};
use crate::world::{HOUR, Hour, World, clock};

const PROJECTS: [(&str, &str, &[&str]); 5] = [
    ("Acorn", "An online shop for garden tools: the website, the API and the mobile app.", &["~/code/acorn-web", "~/code/acorn-api", "~/code/acorn-mobile"]),
    ("Field Notes", "A desktop app for taking notes outdoors.", &["~/code/field-notes"]),
    ("Photo Sorter", "A command line tool that sorts photos by date and place.", &["~/code/photo-sorter"]),
    ("Bakery Bot", "Answers customers of a bakery in chat.", &["~/code/bakery-bot"]),
    ("Atlas", "Maps that work without a connection.", &["~/code/atlas"]),
];

/// Which of the projects are on the server too, where the first two threads that work are.
const SHARED: [usize; 2] = [0, 4];

/// Whether it is on the server, title, project, agents, how many of them work, minutes since
/// the last change.
const THREADS: [(bool, &str, usize, usize, usize, i64); 10] = [
    (true, "Move the shop to the new checkout", 0, 48, 21, 0),
    (true, "Translate Atlas into 12 languages", 4, 36, 12, 1),
    (false, "Find out why photos sort slowly", 2, 6, 3, 4),
    (false, "Answer in Spanish and French too", 3, 9, 2, 11),
    (true, "Write the missing tests of the API", 0, 24, 0, 52),
    (false, "Dark mode for Field Notes", 1, 5, 0, 130),
    (true, "What changed in Acorn this week?", 0, 0, 0, 200),
    (true, "Update all dependencies", 0, 14, 0, 1500),
    (false, "Plan the 2.0 of Field Notes", 1, 0, 0, 2900),
    (false, "Setting up", 0, 0, 0, 4400),
];

const WHAT: [&str; 12] = ["Cart page", "Address form", "Payment step", "Order emails", "Stock check", "Price rounding", "Coupon codes", "Guest checkout", "Error pages", "Speed of the list", "Search box", "Receipts"];
const DO: [&str; 4] = ["rebuild", "test", "clean up", "write docs"];
const NOW: [&str; 6] = ["Reading cart.ts", "Changing form.tsx", "Running the tests", "Searching for old calls", "Writing checkout.go", "Thinking"];

/// Whether it is on the server, thread there, agent, and the risky command that it waits with.
const ASKS: [(bool, usize, usize, &str, &str); 3] = [
    (true, 0, 2, "git push origin checkout-v2", "uploads the changes to the shared online project, where others see them"),
    (false, 1, 1, "rm -rf ~/code/bakery-bot/data", "deletes the folder data in your own project, not in the agent's copy"),
    (true, 0, 5, "npm publish", "puts the package online for everyone"),
];

/// Whether it is on the server, thread there, and what it has to do with the person's Chrome.
const CHROME: [(bool, usize, &str, &str, &str); 3] = [
    (false, 3, "asked", "look at how other apps for notes show their prices", ""),
    (true, 0, "on", "try the new checkout as a customer would", "reads shop.example"),
    (true, 1, "waits", "send the texts to the translators", "clicks on mail.example"),
];

/// This PC, and a server. The same IDs are on both, which happens to nobody but has to work.
pub fn worlds() -> [(&'static str, World); 2] {
    [("", world(false)), ("garage", world(true))]
}

fn world(server: bool) -> World {
    let at = now();
    let mut w = World::default();
    for (i, (name, about, folders)) in PROJECTS.iter().enumerate().filter(|(i, _)| !server || SHARED.contains(i)) {
        w.projects.push(Project { id: format!("p{i}"), name: name.to_string(), about: about.to_string(), folders: folders.iter().map(|f| f.to_string()).collect() });
    }
    for (t, (_, title, project, agents, working, min)) in THREADS.into_iter().filter(|x| x.0 == server).enumerate() {
        let chat = format!("t{t}");
        let status = |on| if on { "running" } else { "idle" }.to_string();
        w.sessions.push(Session { id: chat.clone(), kind: "chat".into(), title: title.into(), context: fill(61_000 + 83_000 * t as i64), status: status(server && t == 0), since: at - min * 60_000, updated: at - min * 60_000, lead: (t == 1).then_some(Lead { started: true, ..Default::default() }), ..Default::default() });
        w.spent.insert(chat.clone(), agents as i64 * 730_000_000 + 410_000_000);
        for a in 0..agents {
            let id = format!("{chat}a{a}");
            let failed = a >= working && a % 17 == 13;
            if a < working {
                w.doing.insert(id.clone(), NOW[(a + t) % NOW.len()].into());
            }
            w.sessions.push(Session {
                id,
                kind: "task".into(),
                chat: chat.clone(),
                project: format!("p{project}"),
                title: format!("{}: {}", WHAT[a % WHAT.len()], DO[(a / WHAT.len() + t) % DO.len()]),
                status: if failed { "failed".into() } else { status(a < working) },
                error: if failed { "The tests of this project do not start.".into() } else { String::new() },
                context: fill(24_000 + a as i64 * 9_700 % 610_000),
                into: "main".into(),
                merged: if a < working || failed { String::new() } else { format!("example-{t}-{a}") },
                asks: ASKS.iter().find(|x| (x.0, x.1, x.2) == (server, t, a)).map(|x| Ask { call: "example".into(), command: x.3.into(), why: x.4.into(), at: at - 60_000 }),
                cost_nanos: (a as i64 * 37 % 90 + 12) * 10_000_000,
                since: at - (min + if a < working { a as i64 * 3 % 19 } else { a as i64 * 3 }) * 60_000,
                updated: at - (min + if a < working { 0 } else { a as i64 * 3 }) * 60_000,
                ..Default::default()
            });
        }
    }
    let busy: Vec<_> = w.busy().into_iter().map(|(_, x)| x.asks > 0).collect();
    let waits = busy.iter().filter(|asks| **asks).count();
    w.counts = Counts { working: busy.len() - waits, waits };
    w.questions = Some(vec![]);
    if let Some(x) = w.sessions.iter().find(|x| !server && x.kind == "chat" && !x.runs() && w.thread(x).asks == 0) {
        let hand = |who: &str, session: &str| Hand { who: who.into(), session: session.into(), ..Default::default() };
        let choices = vec!["Keep the old prices until Friday".into(), "Show the new ones now".into()];
        let way = vec![hand("orchestrator", &x.id), hand("person", "")];
        let q = Question { id: "example".into(), thread: x.id.clone(), title: x.title.clone(), text: "Which prices should the shop show this week?".into(), choices, waits: true, with: "person".into(), way, status: "open".into(), created: at - 120_000, updated: at - 120_000, ..Default::default() };
        w.questions = Some(vec![q]);
        w.counts.working -= (w.thread(x).runs() > 0) as usize;
        w.counts.waits += 1;
    }
    for (_, t, state, why, doing) in CHROME.into_iter().filter(|x| x.0 == server) {
        let works = w.session(&format!("t{t}")).is_some_and(|x| w.thread(x).runs() > 0);
        if state != "on" {
            w.counts.working -= works as usize;
            w.counts.waits += 1;
        }
        let browser = Browser { state: state.into(), why: why.into(), since: at - 7 * 60_000, doing: doing.into() };
        w.sessions.iter_mut().filter(|x| x.id == format!("t{t}")).for_each(|x| x.browser = Some(browser.clone()));
    }
    w.sessions.push(Session { id: if server { "companion-garage" } else { "companion" }.into(), kind: "companion".into(), title: "Companion".into(), status: "idle".into(), context: fill(148_000), messages: 2, since: at - 60_000, updated: at - 60_000, ..Default::default() });
    let auto = |i: usize, name: &str, project: usize, hours: i64, every: i64, state: &str, said: &str| Automation {
        id: format!("a{i}"),
        name: name.into(),
        note: format!("{name}."),
        project: format!("p{project}"),
        at: at + hours * HOUR,
        every: every * HOUR,
        last_at: at - (every - hours) * HOUR,
        state: state.into(),
        said: said.into(),
        ..Default::default()
    };
    w.automations = vec![
        // Work that just went in, and the run for it is coming.
        Automation { after: "p4".into(), wait: HOUR, new: 3, at: at + 50 * 60_000, last_at: at - 20 * HOUR, ..auto(4, "Try the new maps in Field Notes", 1, 0, 0, "news", "The maps of Atlas load twice as fast in Field Notes now. Nothing broke.") },
        Automation { made: Some(Through { name: "Companion".into(), words: "Have somebody look at the errors of the shop every two hours".into(), at: at - 72 * HOUR }), ..auto(0, "Watch the shop for errors", 0, 1, 2, "quiet", "") },
        auto(1, "Run all tests and fix what broke", 0, 9, 24, "news", "Two tests of the checkout failed since yesterday. Both are fixed and in main."),
        auto(2, "Check the maps of Atlas", 4, 11, 24, "question", "The map of Norway has two sources now. Which one should count?"),
        auto(3, "Update packages with known holes", 2, 80, 168, "quiet", ""),
    ];
    // Two run in a thread that is in the list above. The others had no run yet that made one.
    for (id, chat) in [("a1", "t2"), ("a4", "t2")] {
        w.automations.iter_mut().filter(|a| a.id == id).for_each(|a| a.chat = chat.into());
    }
    // What is about a project of the server is there.
    w.automations.retain(|a| server == ["p0", "p4"].contains(&a.project.as_str()));
    // And each computer has a thread that waits for something outside.
    let (name, url, error) = match server {
        true => ("the nightly build", "https://example.com/builds/latest", "it answered with the error 502"),
        false => ("the approval of the new address", "https://example.com/status", ""),
    };
    let look = Outside { url: url.into(), seen: at - 40_000, error: error.into() };
    w.automations.push(Automation { id: "a5".into(), name: name.into(), chat: "t1".into(), at: at + 20_000, every: 60_000, until: at + 5 * HOUR, look: Some(look), ..Default::default() });
    let gb = 1024f64.powi(3);
    let machine = |name: &str, cores, cpu, all: f64, used: f64| Machine { name: name.into(), system: "linux".into(), cores, cpu: Some(cpu), memory: Some(all * gb), memory_used: Some(used * gb) };
    w.machine = Some(if server { machine("garage", 32, 0.71, 64., 38.) } else { machine("desk", 12, 0.46, 16., 9.2) });
    let share = |n: i64| if server { n * 3 / 4 } else { n - n * 3 / 4 };
    let hour = |i: i64| {
        let n = [0, 0, 0, 0, 0, 0, 1, 3, 8, 14, 19, 12, 9, 17, 23, 26, 21, 15, 9, 6, 4, 2, 1, 0][clock(at - i * HOUR).0[11..13].parse::<usize>().unwrap_or(0)];
        Hour { name: clock(at - i * HOUR).0[11..].to_string(), used: used(share(n)) }
    };
    w.hours = (0..24).rev().map(hour).collect();
    w.today = used(share(94));
    let part = |(i, n): (usize, i64)| Usage { group: [("project".to_string(), if i < 5 { format!("p{i}") } else { String::new() })].into(), ..used(n) };
    let month = [810, 95, 140, 60, 420, 230].into_iter().enumerate();
    w.month = month.map(|(i, n)| if i == 5 || SHARED.contains(&i) { (i, share(n)) } else { (i, if server { 0 } else { n }) }).map(part).collect();
    let voice = [("kind".to_string(), "voice".to_string())].into();
    w.month.push(Usage { group: voice, steps: 41, input: 96_000, output: 210_000, cost_nanos: 3_400_000_000, ..Default::default() });
    w
}

fn fill(used: i64) -> Option<Fill> {
    Some(Fill { used, holds: 1_000_000, shortens: 800_000, by: "claude".into(), shortening: false })
}

fn used(n: i64) -> Usage {
    Usage { input: n * 2_100_000, output: n * 31_000, cost_nanos: n * 1_170_000_000, plan_nanos: n * 1_170_000_000, ..Default::default() }
}

/// A short conversation for a thread, or the work of an agent.
pub fn messages(w: &World, s: &Session) -> Vec<Message> {
    let mut list: Vec<Message> = vec![];
    let mut say = |role: &str, text: String, calls: Vec<Call>| {
        let n = list.len() as i64 + 1;
        list.push(Message { session: s.id.clone(), n, step: n, role: role.into(), text, calls, ..Default::default() });
    };
    // Each call with the answer to it, which for a new agent has its ID.
    let call = |say: &mut dyn FnMut(&str, String, Vec<Call>), text: &str, calls: Vec<(&str, serde_json::Value, String)>| {
        let made: Vec<_> = calls.iter().enumerate().map(|(i, (name, input, _))| Call { id: format!("{text}{i}"), name: name.to_string(), input: input.clone(), failed: false }).collect();
        say("assistant", text.into(), made.clone());
        for (c, (_, _, answer)) in made.into_iter().zip(calls) {
            say("tools", answer, vec![c]);
        }
    };
    if s.is_agent() {
        say("user", format!("{}. Keep the look as it is, and run the tests before you are done.", s.title), vec![]);
        call(&mut say, "I'll look at how it works today.", vec![("read", json!({"path": "src/cart/cart.ts"}), String::new()), ("search", json!({"text": "cart", "path": "src"}), String::new())]);
        call(&mut say, "The total is added up in two places. I'll keep one.", vec![("edit", json!({"path": "src/cart/cart.ts"}), String::new()), ("bash", json!({"command": "npm test"}), String::new())]);
        if s.status == "idle" {
            say("assistant", "Done. The total now comes from one place, and all tests pass.".into(), vec![]);
        }
        return list;
    }
    if s.is_companion() {
        say("user", "How are things?".into(), vec![]);
        say("assistant", "Two threads are busy, and one agent waits for your OK. Nothing else needs you.".into(), vec![]);
        return list;
    }
    let mine = w.agents(|a| a.chat == s.id);
    say(if s.is_led() { "companion" } else { "user" }, format!("{}, please. Split it up as you like.", s.title), vec![]);
    if mine.is_empty() {
        say("assistant", "Here is what I found:\n\n- the checkout has a new address form\n- prices are rounded in one place now\n- two old pages are gone".into(), vec![]);
        return list;
    }
    let start = mine.iter().take(6).map(|a| ("start_task", json!({"title": a.title}), a.id.clone())).collect();
    call(&mut say, "I'll split this by page, so the parts do not get in each other's way.", start);
    say("assistant", format!("{} agents are on it. I'll tell you when the first parts are ready to look at.", mine.len()), vec![]);
    list
}
