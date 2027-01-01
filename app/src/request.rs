//! One request to the companion, said from any program: a key is held while the person speaks, what they said is sent, the answer is
//! read aloud, and then it is over. The window stays where it is, and pill.rs shows how it stands. Whose turn it is and
//! what of the answer is said when is decided in turns.rs, as in voice mode. Nothing goes on listening here.

use std::collections::HashSet;
use std::sync::PoisonError;
use std::sync::mpsc::{Sender, channel};
use std::time::{Duration, Instant};

use futures::StreamExt;
use futures::channel::mpsc::unbounded;
use gpui::{AnyWindowHandle, Context, Entity, Window};
use serde_json::Value;

use crate::aloud::aloud;
use crate::app::App;
use crate::asked::{Asking, answers};
use crate::avatar::State;
use crate::computers::key;
use crate::ears;
use crate::echo::LATEST;
use crate::heard::word;
use crate::mode::{last_words, waits_line};
use crate::over::join;
use crate::permit::sentence;
use crate::pill::{Look, Shown, Sign};
use crate::state::{Swarm, Told};
use crate::swarm::{Manner, Message, Question};
use crate::tail::{MOST, Tail};
use crate::talk::{MOMENT, told};
use crate::theme::Theme;
use crate::turns::{Do, FORGOTTEN, Phase, Turns};
use crate::unmarked::unmarked;
use crate::voice::{self, Heard, Hearing, Speaking, Spoke, Trouble};

/// Who lets go sooner has said nothing: that ends what went on.
const TAP: Duration = Duration::from_millis(300);
/// If the last words do not come in this time, what was heard until then counts.
const OWED: Duration = Duration::from_secs(8);
/// For so long after a question of the companion the next words are the answer to it.
const RECENT: Duration = Duration::from_secs(120);

struct Request {
    /// Tells what comes too late from what is wanted now.
    n: usize,
    on: Entity<Swarm>,
    id: String,
    /// With a key that is held, and not with a command that comes twice.
    held: bool,
    since: Instant,
    ear: Option<Hearing>,
    /// The microphone is on, and then: the person has finished, and the last words are still to come.
    hears: bool,
    ending: bool,
    /// The words that stay, and the guess.
    sure: String,
    guess: String,
    /// Up to where they heard the answer before, if they cut it off.
    cut_at: Option<String>,
    /// What went on when they began: something that was thought about, or anything at all.
    thought: bool,
    quieted: bool,
    /// Swarm was silent for so long when they began. None if nothing of its voice can still come out of the microphone.
    echoes: Option<Duration>,
    /// The person broke it off before it was known whether it arrived.
    stop: bool,
    /// None until the message arrived.
    turns: Option<Turns>,
    /// Up to which message its conversation was read, and which one it has at least.
    read: i64,
    least: i64,
    reading: bool,
    step: i64,
    mouth: Option<(Speaking, Option<Sender<String>>)>,
    /// What spoke when it was opened, see mode.rs.
    voice: Value,
    says: usize,
    sounds: bool,
    /// What is said now, and all that there was to say.
    saying: String,
    told: Vec<String>,
    /// Nobody can read it aloud.
    mute: Option<Trouble>,
    /// The commands that wait for an OK and were told, or did so before.
    asks: HashSet<String>,
    /// The companion itself waits for such an OK, so nothing comes before that.
    stuck: bool,
    /// Voice mode in another thread goes on afterwards.
    resumes: bool,
}

impl Request {
    fn words(&self) -> String {
        join(&self.sure, &self.guess).trim().to_string()
    }

    fn phase(&self) -> Option<Phase> {
        self.turns.as_ref().map(|t| t.phase)
    }

    fn look(&self) -> Look {
        let look = |sign, word: &'static str, text: String| Look { sign, word: word.into(), text: text.into(), ends: "Stop" };
        let words = self.words();
        match self.phase() {
            None if self.ear.is_none() => look(Sign::Busy, "Sending", words),
            None if self.ending => look(Sign::Busy, "Writing the last words", words),
            None if !self.hears => look(Sign::Busy, "Turning the microphone on", String::new()),
            None if words.is_empty() => look(Sign::Loud, "Listening", if self.held { "Let go of the key to send it" } else { "The same key again sends it" }.into()),
            // The end is what the person looks for.
            None => look(Sign::Loud, "Listening", ending(&words, 88)),
            Some(Phase::Speaking) if self.sounds => look(Sign::Speaks, "Speaking", self.saying.trim().to_string()),
            _ => look(Sign::Busy, "Thinking", words),
        }
    }
}

/// The end of a text that has more letters than there is room for, such as 88 for two lines.
fn ending(text: &str, most: usize) -> String {
    let n = text.chars().count();
    if n <= most { text.to_string() } else { format!("… {}", text.chars().skip(n - most).collect::<String>()) }
}

/// And its beginning.
fn beginning(text: &str, most: usize) -> String {
    let text = text.trim();
    if text.chars().count() <= most { text.to_string() } else { format!("{}…", text.chars().take(most).collect::<String>().trim_end()) }
}

/// A question with its choices, to be read. None of them is cut off for another that is long.
fn asked(q: &Question) -> String {
    let choices = q.choices.iter().enumerate().map(|(i, c)| format!("\n{}. {}", i + 1, beginning(&unmarked(c), 88)));
    beginning(&unmarked(&q.text), 140) + &choices.collect::<String>()
}

#[derive(Default)]
pub struct Requests {
    now: Option<Request>,
    /// The sign, and what is on it.
    shown: Option<Shown>,
    look: Option<Look>,
    /// Something to read when nothing goes on, and its number.
    note: Option<(usize, Look)>,
    /// What went wrong last: who opens the window from there finds what helps.
    trouble: Option<Trouble>,
    /// Of the sound that who hears wants, from the last time.
    rate: Option<u32>,
    /// What the companion asked last, and when.
    question: Option<(Asking<Entity<Swarm>>, Instant)>,
    /// When the last one was over.
    over: Option<Instant>,
    /// Up to which step the last answer was heard.
    step: i64,
    /// The one of the app, and how large its dots are.
    pub window: Option<AnyWindowHandle>,
    pub scale: f32,
}

impl Requests {
    /// What the avatar shows of it.
    pub fn state(&self) -> Option<State> {
        let r = self.now.as_ref()?;
        Some(match r.phase() {
            None if r.hears && !r.ending => State::Listening,
            Some(Phase::Speaking) if r.sounds => State::Speaking,
            _ => State::Thinking,
        })
    }

    /// The theme is another one.
    pub fn on(&self, t: Theme, cx: &mut gpui::App) {
        if let Some(shown) = &self.shown {
            shown.on(t, cx);
        }
    }

    pub fn close(&mut self, cx: &mut gpui::App) {
        if let Some(shown) = self.shown.take() {
            shown.close(cx);
        }
    }
}

impl App {
    /// The person begins to speak. What went on is silent at once.
    pub fn request_begins(&mut self, held: bool, cx: &mut Context<Self>) {
        if !self.inside {
            return self.request_note("Swarm is not set up yet", "Open its window first.".into(), cx);
        }
        let Some((on, id)) = self.companion(cx).filter(|(on, _)| on.read(cx).is_up() && on.read(cx).example.is_none()) else {
            let place = self.all.there(self.companion_on(cx), cx);
            return self.request_note("The companion does not answer", format!("Nothing was heard. There is no answer from Swarm on {place}."), cx);
        };
        if self.mode.as_ref().is_some_and(|m| m.is_in(&on, &id) && !m.is_paused()) {
            // It listens anyway, and cuts in as Space does.
            self.press_voice(cx);
            return self.request_note("Voice mode is on", "It hears you already, without a key.".into(), cx);
        }
        let old = self.requests.now.take();
        let resumes = old.as_ref().is_some_and(|r| r.resumes) || self.mode.as_ref().is_some_and(|m| !m.is_paused() || m.waits_for_sound());
        let thought = old.as_ref().is_some_and(|r| r.phase() == Some(Phase::Thinking));
        // Who presses it again before the last words were there says more.
        let before = old.as_ref().filter(|r| r.ear.is_some()).map(Request::words).unwrap_or_default();
        let cut_at = old.as_ref().and_then(|r| {
            r.turns.as_ref()?.says()?;
            let end = word(&r.saying, r.mouth.as_ref()?.0.heard().unwrap_or(0));
            (!r.saying[end..].trim().is_empty()).then(|| last_words(&r.saying[..end]))
        });
        let quieted = self.requests.note.take().is_some() || old.is_some();
        let sounded = old.is_some() || resumes || self.talk.sounds();
        let silent = self.requests.over.max(self.talk.played_at).map(|at| at.elapsed()).filter(|d| *d < Duration::from_millis(LATEST as u64));
        let echoes = if sounded { Some(Duration::ZERO) } else { silent };
        drop(old);
        self.stop_listening(cx);
        self.stop_speaking(cx);
        self.pause_voice(cx);
        self.requests.trouble = None;
        let asks = self.all.asking(cx).into_iter().filter_map(|(_, x)| Some(x.asks.as_ref()?.call.clone())).collect();
        self.requests.now = Some(Request { n: 0, on, id, held, since: Instant::now(), ear: None, hears: false, ending: false, sure: before, guess: String::new(), cut_at, thought, quieted, echoes, stop: false, turns: None, read: 0, least: 0, reading: false, step: 0, mouth: None, voice: Value::Null, says: 0, sounds: false, saying: String::new(), told: vec![], mute: None, asks, stuck: false, resumes });
        self.request_ear(cx);
        self.request_shows(cx);
    }

    /// The person let go of the key.
    pub fn request_let_go(&mut self, cx: &mut Context<Self>) {
        let Some(r) = self.requests.now.as_mut().filter(|r| r.ear.is_some() && !r.ending) else { return };
        if r.held && r.since.elapsed() < TAP {
            let (thought, quieted, on, id) = (r.thought, r.quieted, r.on.clone(), r.id.clone());
            // Words from before, if the key was pressed twice.
            let words = r.words();
            if !words.is_empty() {
                self.keep_request(&on, &id, &words, cx);
            }
            self.request_over(cx);
            if thought {
                on.update(cx, |s, cx| s.wait_for_more(id, cx));
            }
            if !quieted {
                self.request_note("Hold the key while you speak", "Let go of it to send what you said.".into(), cx);
            }
            return;
        }
        r.ending = true;
        let n = r.n;
        // What voice mode knew of the room.
        let room = self.mode.as_ref().map(|m| &m.room).or(self.left.as_ref().map(|(room, _)| room));
        let late = room.and_then(|r| r.lock().unwrap_or_else(PoisonError::into_inner).known_late());
        if let Some(ear) = &r.ear {
            ear.lets_go(Tail { let_go: Instant::now(), pressed: r.since, echoes: r.echoes, late });
        }
        cx.spawn(async move |this, cx| {
            cx.background_executor().timer(MOST + OWED).await;
            let _ = this.update(cx, |a, cx| a.request_heard(n, Heard::Ended(Ok(())), cx));
        })
        .detach();
        self.request_shows(cx);
    }

    /// The command came, which nobody can hold: it begins, then sends, and ends what is thought about or said.
    pub fn request_pressed(&mut self, cx: &mut Context<Self>) {
        match &self.requests.now {
            None => self.request_begins(false, cx),
            Some(r) if r.ear.is_some() => self.request_let_go(cx),
            Some(_) => self.request_stops(cx),
        }
    }

    /// The person breaks it off. What is only said is silent, and what is still thought about is stopped.
    pub fn request_stops(&mut self, cx: &mut Context<Self>) {
        let Some(r) = &mut self.requests.now else { return self.request_away(cx) };
        if r.ear.is_none() && r.turns.is_none() {
            // It is on its way, and is stopped when it is there.
            r.stop = true;
            return self.request_away(cx);
        }
        let thinks = (r.phase() == Some(Phase::Thinking) && !r.stuck).then(|| (r.on.clone(), r.id.clone()));
        self.request_over(cx);
        if let Some((on, id)) = thinks {
            on.update(cx, |s, cx| s.wait_for_more(id, cx));
        }
    }

    /// The microphone or the loudspeaker is for something else now, which the person does in the window.
    pub fn request_yields(&mut self, cx: &mut Context<Self>) {
        self.requests.note = None;
        if let Some(r) = self.requests.now.as_mut() {
            r.resumes = false;
            let (on, id, words) = (r.on.clone(), r.id.clone(), if r.ear.is_some() { r.words() } else { String::new() });
            self.keep_request(&on, &id, &words, cx);
            // One that is on its way still says it if it does not arrive.
            if self.requests.now.as_ref().is_some_and(|r| r.ear.is_some() || r.turns.is_some()) {
                self.requests.now = None;
            }
        }
        self.request_away(cx);
    }

    /// A click on the sign: the conversation, and what helps if something went wrong.
    pub fn request_opens(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let trouble = self.requests.trouble.take();
        if self.inside {
            self.open_companion(window, cx);
            if let Some(why) = trouble {
                self.went_wrong(why, cx);
            }
        }
        if self.requests.now.is_none() {
            self.request_away(cx);
        }
        window.activate_window();
        cx.notify();
    }

    fn request_ear(&mut self, cx: &mut Context<Self>) {
        let n = self.talk.next();
        let Some(on) = self.requests.now.as_ref().map(|r| self.who_can_from(&r.on, cx)) else { return };
        let (tell, mut news) = unbounded();
        // With a rate the microphone is on at once, before anybody is there who hears.
        let rate = self.requests.rate.unwrap_or(ears::RATE);
        let Some(r) = &mut self.requests.now else { return };
        (r.n, r.hears, r.ear) = (n, false, Some(voice::hear(on, Some(rate), None, tell)));
        cx.spawn(async move |this, cx| {
            while let Some(x) = news.next().await {
                if !this.update(cx, |a, cx| a.request_heard(n, x, cx)).unwrap_or(false) {
                    return;
                }
            }
        })
        .detach();
    }

    /// Whether somebody still wants to know.
    fn request_heard(&mut self, n: usize, news: Heard, cx: &mut Context<Self>) -> bool {
        let Some(r) = self.requests.now.as_mut().filter(|r| r.n == n && r.ear.is_some()) else { return false };
        match news {
            Heard::Begun => {
                r.hears = true;
                self.request_level(n, cx);
            }
            Heard::Words { text, last: true } => {
                r.sure = join(&r.sure, &text);
                r.guess.clear();
            }
            Heard::Words { text, .. } => r.guess = text,
            // Only the person says when it is over.
            Heard::Pause(_) | Heard::Over | Heard::Turn | Heard::Silence => {}
            Heard::Ended(how) => {
                self.requests.rate = r.ear.take().and_then(|e| e.rate()).or(self.requests.rate);
                (r.sure, r.guess) = (r.words(), String::new());
                match how {
                    // Nobody spoke for long, and the key is still held.
                    Ok(()) if !r.ending && r.held => self.request_ear(cx),
                    Ok(()) => self.request_sends(cx),
                    Err(why) => self.request_fails(why, cx),
                }
                self.request_shows(cx);
                return false;
            }
        }
        self.request_shows(cx);
        true
    }

    /// Moves the bars while the microphone is on.
    fn request_level(&self, n: usize, cx: &mut Context<Self>) {
        cx.spawn(async move |this, cx| {
            loop {
                cx.background_executor().timer(MOMENT).await;
                let go_on = this.update(cx, |a, cx| {
                    let level = a.requests.now.as_ref().filter(|r| r.n == n && !r.ending).and_then(|r| r.ear.as_ref()).map(Hearing::level);
                    if let (Some(level), Some(shown)) = (level, &a.requests.shown) {
                        shown.hears(level, cx);
                    }
                    level.is_some()
                });
                if !go_on.unwrap_or(false) {
                    return;
                }
            }
        })
        .detach();
    }

    /// What was heard goes to the companion: as the answer, if it just asked something, or else as a message.
    fn request_sends(&mut self, cx: &mut Context<Self>) {
        let asked = self.requests.question.take().filter(|(_, at)| at.elapsed() < RECENT).map(|(of, _)| of);
        let Some(r) = &mut self.requests.now else { return };
        let (n, on, id, words) = (r.n, r.on.clone(), r.id.clone(), r.words());
        if words.is_empty() {
            self.request_over(cx);
            return self.request_note("No words were heard", "Hold the key and say it again.".into(), cx);
        }
        let s = on.read(cx);
        let x = s.world().session(&id);
        if !s.is_up() || s.sending.is_some() && s.open == id || s.changing_model || x.is_none_or(|x| s.model_unavailable(&x.model)) {
            return self.request_fails("What you said could not be sent now".into(), cx);
        }
        let had = x.map_or(0, |x| x.messages);
        let open = asked.filter(|of| of.on == on && s.world().for_person().any(|q| q.id == of.q.id));
        if let Some((of, reply)) = open.and_then(|of| answers(&of.q, &words).map(|reply| (of, reply))) {
            let app = cx.entity().downgrade();
            on.update(cx, |s, cx| s.reply(of.q.id, reply.body(), cx, move |why, cx| {
                // The computer is still being changed here.
                cx.defer(move |cx| {
                    let _ = app.update(cx, |a, cx| {
                        if !a.requests.now.as_ref().is_some_and(|r| r.n == n && r.turns.is_none()) {
                            return;
                        }
                        match why {
                            Some(why) => a.request_fails(why.as_str().into(), cx),
                            // Swarm writes it into the conversation itself.
                            None => a.request_arrived(had, had + 1, a.requests.step + 1, cx),
                        }
                    });
                });
            }));
            return;
        }
        let how = Manner { spoken: true, goes_on: false, cut_at: r.cut_at.take() };
        on.update(cx, |s, cx| s.send_to(id, words, how, cx));
    }

    /// News of a message.
    pub fn request_told(&mut self, on: &Entity<Swarm>, told: &Told, cx: &mut Context<Self>) {
        let Told::Sent { from, n, .. } = told else { return };
        let Some(r) = self.requests.now.as_ref().filter(|r| r.on == *on && r.id == *from && r.ear.is_none() && r.turns.is_none()) else { return };
        if let Some((n, step)) = n {
            return self.request_arrived(*n, *n, *step, cx);
        }
        // Where its conversation is open the words are in the box again, if that was empty. Else they are there when it is opened.
        let (id, words) = (r.id.clone(), r.words());
        let in_sight = self.swarm == *on && on.read(cx).open == id;
        if in_sight && !self.input.read(cx).text().contains(&words) {
            self.keep_request(on, &id, &words, cx);
        }
        self.request_over(cx);
        self.request_note("It did not arrive", "What you said is in the box of the companion. Click here to send it from there.".into(), cx);
    }

    /// It is in the conversation, which was read up to `read`. What is written from this step on is the answer.
    fn request_arrived(&mut self, read: i64, least: i64, step: i64, cx: &mut Context<Self>) {
        let Some(r) = &mut self.requests.now else { return };
        if r.stop {
            let (on, id) = (r.on.clone(), r.id.clone());
            self.request_over(cx);
            return on.update(cx, |s, cx| s.wait_for_more(id, cx));
        }
        let now = Instant::now();
        // It begins with listening, which was done here already.
        let (mut turns, _) = Turns::new(step - 1, FORGOTTEN, now);
        let to = turns.sent(now);
        (r.read, r.least, r.step, r.turns) = (read, least, step - 1, Some(turns));
        let on = r.on.clone();
        self.request_do(to, cx);
        self.request_changed(&on, cx);
    }

    /// Something is different on a computer: more of the answer, its end, or a command that waits.
    pub fn request_changed(&mut self, on: &Entity<Swarm>, cx: &mut Context<Self>) {
        let waiting: Vec<_> = match &self.requests.now {
            Some(r) if r.turns.is_some() => self.all.asking(cx).into_iter().filter_map(|(_, x)| Some((x.asks.as_ref()?.call.clone(), (x.id != r.id).then(|| x.name())))).filter(|(call, _)| !r.asks.contains(call)).collect(),
            _ => return,
        };
        for (call, name) in waiting {
            let Some(r) = &mut self.requests.now else { return };
            r.asks.insert(call);
            r.stuck |= name.is_none();
            self.request_says(&waits_line(name), cx);
        }
        let Some(r) = self.requests.now.as_mut().filter(|r| r.on == *on) else { return };
        let s = on.read(cx);
        let Some(x) = s.world().session(&r.id).filter(|_| s.is_up()) else { return };
        if x.messages > r.read && !r.reading {
            r.reading = true;
            let (app, n, id, after) = (cx.entity().downgrade(), r.n, r.id.clone(), r.read);
            on.update(cx, |s, cx| {
                let task = s.asked(cx, move |api| api.messages(&id, after), move |_, got, cx| {
                    cx.defer(move |cx| {
                        let _ = app.update(cx, |a, cx| a.request_read(n, got, cx));
                    });
                });
                task.detach();
            });
            return;
        }
        let Some(t) = r.turns.as_mut().filter(|_| !r.reading) else { return };
        let now = Instant::now();
        let mut to = vec![];
        if let Some((step, text)) = s.writes(&r.id).filter(|(step, _)| *step > r.step && x.messages == r.read) {
            to = t.answer(step, text, false, now);
        }
        let busy = x.runs() || r.read < r.least || x.messages != r.read;
        let failed = Some(x.problem()).filter(|p| !busy && !p.is_empty());
        to.extend(t.busy(busy, now));
        self.request_do(to, cx);
        if let Some(why) = failed {
            self.request_over(cx);
            self.request_note("The companion could not answer", sentence(&why), cx);
        }
    }

    fn request_read(&mut self, n: usize, got: Result<Vec<Message>, String>, cx: &mut Context<Self>) {
        let Some(r) = self.requests.now.as_mut().filter(|r| r.n == n) else { return };
        r.reading = false;
        let on = r.on.clone();
        let Ok(got) = got else {
            // Its Swarm can be away for a moment, and nothing else may tell when it is back.
            return cx
                .spawn(async move |this, cx| {
                    cx.background_executor().timer(Duration::from_secs(1)).await;
                    let _ = this.update(cx, |a, cx| a.request_changed(&on, cx));
                })
                .detach();
        };
        for m in got {
            let Some(r) = self.requests.now.as_mut().filter(|r| m.n > r.read) else { continue };
            r.read = m.n;
            let Some(t) = r.turns.as_mut().filter(|_| m.role == "assistant" && !m.quiet && m.step > r.step) else { continue };
            r.step = m.step;
            r.told.extend(Some(aloud(&m.text).collect::<Vec<_>>().join(" ")).filter(|text| !text.is_empty()));
            let to = t.answer(m.step, &m.text, true, Instant::now());
            self.request_do(to, cx);
        }
        self.request_changed(&on, cx);
    }

    /// Swarm says this itself.
    fn request_says(&mut self, line: &str, cx: &mut Context<Self>) {
        let Some(r) = &mut self.requests.now else { return };
        r.told.push(line.to_string());
        let to = r.turns.as_mut().map(|t| t.say(line, Instant::now())).unwrap_or_default();
        self.request_do(to, cx);
    }

    fn request_do(&mut self, to: Vec<Do>, cx: &mut Context<Self>) {
        for x in to {
            let Some(r) = &mut self.requests.now else { return };
            match x {
                Do::Ready if r.mouth.is_none() && r.mute.is_none() => self.request_mouth(cx),
                Do::Speak => {
                    r.saying.clear();
                    r.sounds = false;
                    if (r.mouth.is_none() || r.voice != r.on.read(cx).speaks_with()) && r.mute.is_none() {
                        self.request_mouth(cx);
                    }
                }
                Do::Words(text) => {
                    r.saying += &text;
                    if let Some((_, Some(words))) = &r.mouth {
                        let _ = words.send(text);
                    }
                }
                Do::Whole => {
                    if let Some((_, words)) = &mut r.mouth {
                        *words = None;
                    }
                }
                Do::Hush => r.mouth = None,
                _ => {}
            }
        }
        self.request_goes_on(cx);
    }

    /// Ends it once all was said and nobody works on more.
    fn request_goes_on(&mut self, cx: &mut Context<Self>) {
        let Some(r) = &mut self.requests.now else { return };
        let Some(t) = &mut r.turns else { return };
        if r.mute.is_some() && t.phase == Phase::Speaking {
            // It is there to be read once it is whole.
            let to = t.spoke(Instant::now());
            return self.request_do(to, cx);
        }
        let over = t.phase == Phase::Listening || r.stuck && t.phase == Phase::Thinking;
        if !over {
            return self.request_shows(cx);
        }
        // A question with choices is no part of what it wrote.
        let (on, id) = (r.on.clone(), r.id.clone());
        let s = on.read(cx);
        let open = s.world().for_person().find(|q| q.thread == id && !q.offer && !r.stuck && (q.run.is_none() || q.waits_to_run() && !self.asked.is_said(&q.id))).cloned();
        if let Some(q) = open.filter(|q| !self.requests.question.as_ref().is_some_and(|(of, _)| of.q.id == q.id)) {
            self.asked.was_said(&q.id);
            let of = Asking { on: on.clone(), q, from: s.world().companion_name() };
            let line = of.line();
            // Nothing that is said runs a command.
            if of.q.run.is_none() {
                self.requests.question = Some((of, Instant::now()));
            }
            return self.request_says(&line, cx);
        }
        if let Some((_, at)) = &mut self.requests.question {
            *at = Instant::now();
        }
        let Some(r) = &mut self.requests.now else { return };
        let (told_, mute) = (std::mem::take(&mut r.told), r.mute.take());
        self.request_over(cx);
        let asks = told_.last().filter(|l| l.trim_end().ends_with(['?', '？'])).map(|l| match &self.requests.question {
            Some((of, _)) if of.line() == *l => asked(&of.q),
            _ => ending(l.trim(), 230),
        });
        match mute {
            Some(why) if !told_.is_empty() => {
                let text = format!("{}\n{}", told_.join(" "), told(&why));
                self.requests.trouble = Some(why);
                self.request_note("The answer, which nobody could read aloud", text, cx);
            }
            _ if told_.is_empty() => self.request_note("Done", "The companion had nothing to say.".into(), cx),
            _ => {
                if let Some(asks) = asks {
                    self.request_note("Your answer?", asks + "\nHold the key again and say it. If not, it waits in the conversation.", cx);
                }
            }
        }
    }

    fn request_mouth(&mut self, cx: &mut Context<Self>) {
        let n = self.talk.next();
        let Some(on) = self.requests.now.as_ref().map(|r| self.who_can_from(&r.on, cx)) else { return };
        let Some(r) = &mut self.requests.now else { return };
        let ((words, text), (tell, mut news)) = (channel(), unbounded());
        (r.says, r.mouth, r.voice) = (n, Some((voice::speak(on, text, None, tell), Some(words))), r.on.read(cx).speaks_with());
        cx.spawn(async move |this, cx| {
            while let Some(x) = news.next().await {
                let go_on = this.update(cx, |a, cx| {
                    let Some(r) = a.requests.now.as_mut().filter(|r| r.says == n && r.mouth.is_some()) else { return false };
                    match x {
                        Spoke::Begun => {
                            r.sounds = true;
                            a.request_shows(cx);
                        }
                        Spoke::Ended(how) => {
                            r.mouth = None;
                            r.mute = how.err();
                            let to = r.turns.as_mut().filter(|_| r.mute.is_none()).map(|t| t.spoke(Instant::now())).unwrap_or_default();
                            a.request_do(to, cx);
                        }
                    }
                    true
                });
                if !go_on.unwrap_or(false) {
                    return;
                }
            }
        })
        .detach();
    }

    /// Something went wrong before it was sent. The person is told, and what was heard is kept.
    fn request_fails(&mut self, why: Trouble, cx: &mut Context<Self>) {
        let Some(r) = &self.requests.now else { return };
        let (on, id, words) = (r.on.clone(), r.id.clone(), r.words());
        self.keep_request(&on, &id, &words, cx);
        self.request_over(cx);
        let kept = if words.is_empty() { "" } else { " What was heard is in the box of the companion." };
        let text = told(&why) + kept;
        self.requests.trouble = Some(why);
        self.request_note("That did not work", text, cx);
    }

    /// Words that were heard and not sent are in the box of the companion, or will be when it is opened.
    fn keep_request(&mut self, on: &Entity<Swarm>, id: &str, words: &str, cx: &mut Context<Self>) {
        if words.is_empty() {
            return;
        }
        if self.swarm == *on && on.read(cx).open == id {
            return self.input.update(cx, |i, cx| i.set_text(join(&i.text(), words), cx));
        }
        let draft = self.companion.drafts.entry(key(on, id)).or_default();
        *draft = join(draft, words);
    }

    /// Nothing goes on any more. Voice mode does, where it paused for this.
    fn request_over(&mut self, cx: &mut Context<Self>) {
        let Some(r) = self.requests.now.take() else { return };
        self.requests.step = r.step.max(self.requests.step);
        self.requests.over = Some(Instant::now());
        if let Some(m) = self.mode.as_mut().filter(|m| m.is_in(&r.on, &r.id)) {
            m.knows(r.step);
        }
        let resumes = r.resumes;
        drop(r);
        if resumes && self.mode.as_ref().is_some_and(|m| m.is_paused() && m.is_well()) {
            self.press_voice(cx);
        }
        self.request_away(cx);
    }

    /// Something to read, for as long as that takes.
    fn request_note(&mut self, word: &'static str, text: String, cx: &mut Context<Self>) {
        let n = self.talk.next();
        let time = Duration::from_millis((3000 + 60 * text.chars().count() as u64).min(25_000));
        self.requests.note = Some((n, Look { sign: Sign::Note, word: word.into(), text: text.into(), ends: "Close" }));
        self.request_shows(cx);
        cx.spawn(async move |this, cx| {
            cx.background_executor().timer(time).await;
            let _ = this.update(cx, |a, cx| {
                if a.requests.note.as_ref().is_some_and(|(now, _)| *now == n) {
                    a.request_away(cx);
                }
            });
        })
        .detach();
    }

    fn request_away(&mut self, cx: &mut Context<Self>) {
        self.requests.note = None;
        cx.notify();
        // Often something comes in its place at once.
        let app = cx.entity().downgrade();
        cx.defer(move |cx| {
            let _ = app.update(cx, |a, cx| {
                let r = &mut a.requests;
                if r.shown.is_none() || r.note.is_some() || r.now.as_ref().is_some_and(|r| !r.stop) {
                    return;
                }
                if std::env::var_os("SWARM_APP_SAYS_KEY").is_some() {
                    eprintln!("request away");
                }
                r.look = None;
                r.close(cx);
            });
        });
    }

    fn request_shows(&mut self, cx: &mut Context<Self>) {
        let now = self.requests.now.as_ref().filter(|r| !r.stop).map(Request::look);
        let Some(look) = now.or_else(|| self.requests.note.as_ref().map(|(_, look)| look.clone())) else { return };
        if self.requests.look.as_ref() == Some(&look) {
            return;
        }
        self.requests.look = Some(look.clone());
        // For bench/app, which cannot read it.
        if std::env::var_os("SWARM_APP_SAYS_KEY").is_some() {
            eprintln!("request {}: {}", look.word, look.text);
        }
        cx.notify(); // the avatar of the companion shows it too
        if let Some(shown) = &self.requests.shown {
            return shown.show(look, cx);
        }
        if let Some(window) = self.requests.window {
            self.requests.shown = Shown::new(look, self.theme, cx.entity().downgrade(), window, self.requests.scale, cx);
        }
    }
}
