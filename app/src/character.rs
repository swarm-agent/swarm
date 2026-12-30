//! Which character the companion is. Swarm keeps the design, see docs/api.md, and all places here wear the same one. What
//! the person changes on the page is seen at once, and goes to Swarm when they have let go of it.

use std::collections::{HashMap, VecDeque};
use std::sync::Arc;
use std::time::Duration;

use gpui::prelude::*;
use gpui::{AvatarRefusal, ClipboardItem, Context, Entity, EntityId, RenderImage, Task};
use serde_json::{Value, json};

use crate::app::App;
use crate::avatar::{Avatar, State};
use crate::design::{self, Design, READY, Worn};
use crate::home::{Fields, Page};
use crate::kit::Theme;
use crate::state::Swarm;
use crate::swarm::{CUT, Manner, SILENT};

/// So long after the last change it is kept, and after the last letter.
const LET_GO: Duration = Duration::from_millis(1200);
const WRITTEN: Duration = Duration::from_secs(3);
/// If Swarm did not answer it is asked again after this. So long after the graphics were too slow for what Swarm has it is tried
/// again too, and then after twice as long each time.
const AGAIN: Duration = Duration::from_secs(3);

/// Who wants a character.
enum By {
    /// The person changed something, or wrote something. It is not in Swarm yet.
    Change { written: bool },
    /// The person chose all of it. This goes to Swarm if it can be drawn.
    Choice(Value),
    Swarm,
}

/// What Swarm has cannot be shown here: its text, why, and how long it waited before it was tried again.
struct Refused {
    text: String,
    why: String,
    wait: Duration,
}

pub struct Character {
    /// It is large on the page.
    pub stage: Entity<Avatar>,
    /// The one that all wear, and the one that they are to wear, which can take some seconds.
    worn: Option<Arc<Worn>>,
    pub text: String,
    pub making: bool,
    /// The person wants that one, so what Swarm says waits.
    mine: bool,
    asked: usize,
    /// What is worn is not in Swarm yet, and when it goes there.
    draft: bool,
    keep: Task<()>,
    queue: VecDeque<Value>,
    sending: bool,
    refused: Option<Refused>,
    again: Task<()>,
    /// The computer whose companion was seen as it is there. Only after that a change to it is one.
    met: Option<EntityId>,
    /// What came of the last thing that the person did, and whether that is bad.
    pub note: Option<(String, bool)>,
    /// The body that takes the place of a shape, if the person is sure.
    pub sure: Option<&'static str>,
    pub fields: Option<Fields>,
    /// Small pictures of those that are not Swarm's, on a dark or a light ground. None is one that could not
    /// be drawn since the page was opened.
    stills: HashMap<(String, bool), Option<Arc<RenderImage>>>,
    drawing: bool,
}

impl Character {
    pub fn new(t: Theme, cx: &mut Context<App>) -> Character {
        Character {
            stage: cx.new(|_| Avatar::new(t.bg, true).is_given()),
            worn: None,
            text: READY[0].into(),
            making: false,
            mine: false,
            asked: 0,
            draft: false,
            keep: Task::ready(()),
            queue: VecDeque::new(),
            sending: false,
            refused: None,
            again: Task::ready(()),
            met: None,
            note: None,
            sure: None,
            fields: None,
            stills: HashMap::new(),
            drawing: false,
        }
    }

    pub fn on(&self, t: Theme, cx: &mut Context<App>) {
        self.stage.update(cx, |a, cx| a.on(t.bg, cx));
        if let Some(f) = &self.fields {
            f.on(t, cx);
        }
    }

    /// As the others, but it does not sleep while the person looks at it.
    pub fn show(&self, state: State, agents: usize, [theirs, own]: [f32; 2], cx: &mut Context<App>) {
        self.stage.update(cx, |a, cx| {
            a.is(if state == State::Asleep { State::Idle } else { state }, agents, cx);
            a.hears(theirs);
            a.says(own);
        });
    }

    pub fn eyes(&self) -> u8 {
        self.worn.as_ref().map_or(0, |w| w.design.shape.eyes)
    }

    /// The small picture of a design, once it is drawn.
    pub fn still(&self, text: &str, t: &Theme) -> Option<Arc<RenderImage>> {
        match READY.iter().position(|r| *r == text) {
            Some(i) => design::small(i, !t.is_dark()),
            None => self.stills.get(&(text.to_string(), !t.is_dark())).cloned().flatten(),
        }
    }

    fn is_changing(&self) -> bool {
        self.draft || self.sending || !self.queue.is_empty() || self.making && self.mine
    }
}

impl App {
    /// Whose character it is.
    pub fn character_on(&self, cx: &gpui::App) -> Entity<Swarm> {
        self.companion_on(cx).clone()
    }

    /// What Swarm keeps, if that is known.
    fn kept(&self, cx: &gpui::App) -> Option<String> {
        self.character_on(cx).read(cx).designs.as_ref().map(|d| d.worn.as_ref().map_or(READY[0].to_string(), |w| w.text.clone()))
    }

    pub fn can_change_character(&self, cx: &gpui::App) -> bool {
        let on = self.character_on(cx);
        let s = on.read(cx);
        s.is_up() && s.example.is_none() && s.designs.is_some()
    }

    /// Before Swarm has answered it is who it was the last time.
    pub fn first_dress(&mut self, cx: &mut Context<Self>) {
        let text = if self.known.worn.is_empty() { READY[0].into() } else { self.known.worn.clone() };
        self.dress(text, By::Swarm, cx);
    }

    /// Something is different on a computer.
    pub fn character_changed(&mut self, cx: &mut Context<Self>) {
        self.send_character(cx);
        self.wear_kept(cx);
        self.fill_name(cx);
        if matches!(self.page, Page::Character | Page::Settings) {
            self.draw_stills(cx);
        }
    }

    /// All wear what Swarm keeps, unless the person is just changing it.
    fn wear_kept(&mut self, cx: &mut Context<Self>) {
        if self.character.is_changing() {
            return;
        }
        let Some(kept) = self.kept(cx) else { return };
        let on = self.character_on(cx).entity_id();
        let c = &mut self.character;
        if c.making && c.text == kept {
            return;
        }
        if c.refused.as_ref().is_some_and(|r| r.text == kept) {
            c.met = Some(on);
            return;
        }
        if c.making || c.worn.as_ref().is_none_or(|w| w.text != kept) {
            return self.dress(kept, By::Swarm, cx);
        }
        (c.refused, c.met) = (None, Some(on));
        let kept = if kept == READY[0] { String::new() } else { kept };
        if self.known.worn != kept {
            self.known.change(|k| k.worn = kept.clone());
        }
    }

    fn dress(&mut self, text: String, by: By, cx: &mut Context<Self>) {
        let c = &mut self.character;
        c.asked += 1;
        (c.text, c.mine) = (text.clone(), !matches!(by, By::Swarm));
        if let Some(worn) = c.worn.as_ref().and_then(|w| design::like(w, &text)) {
            c.making = false;
            return self.dressed(Ok(worn), by, cx);
        }
        c.making = true;
        let (asked, made) = (c.asked, design::make(&text));
        cx.spawn(async move |this, cx| {
            let made = made.await;
            let _ = this.update(cx, |a, cx| {
                if a.character.asked == asked {
                    a.character.making = false;
                    a.dressed(made, by, cx);
                }
            });
        })
        .detach();
        cx.notify();
    }

    fn dressed(&mut self, made: Result<Arc<Worn>, AvatarRefusal>, by: By, cx: &mut Context<Self>) {
        let c = &mut self.character;
        let worn = match made {
            Ok(worn) => worn,
            Err(AvatarRefusal { why, later }) => {
                // All stay who they were.
                let wanted = std::mem::replace(&mut c.text, c.worn.as_ref().map_or(READY[0].into(), |w| w.text.clone()));
                match by {
                    By::Swarm => {
                        let wait = c.refused.as_ref().filter(|r| r.text == wanted).map_or(AGAIN, |r| r.wait * 2);
                        c.refused = Some(Refused { text: wanted.clone(), why, wait });
                        if later {
                            self.dress_again(wanted.clone(), wait, cx);
                        }
                    }
                    _ => c.note = Some((format!("This cannot be shown: {why}"), true)),
                }
                if self.character.worn.is_none() && wanted != READY[0] {
                    self.dress(READY[0].into(), By::Swarm, cx);
                }
                return cx.notify();
            }
        };
        c.refused.take_if(|r| r.text == worn.text);
        let other = c.worn.as_ref().is_some_and(|w| w.design.is_another(&worn.design));
        c.worn = Some(worn.clone());
        let turns = other
            && match by {
                By::Choice(_) => true,
                // Another body, but the same character.
                By::Change { written } => !written,
                // What was put on while the app was closed is no news, and neither is the companion of another computer.
                By::Swarm => self.character.met == Some(self.character_on(cx).entity_id()),
            };
        for a in self.companion.avatars().into_iter().chain([&self.character.stage]) {
            a.update(cx, |a, cx| a.put_on(worn.clone(), turns, cx));
        }
        let c = &mut self.character;
        let written = matches!(by, By::Change { written: true });
        match by {
            By::Change { .. } => {
                c.draft = true;
                self.keep_soon(if written { WRITTEN } else { LET_GO }, cx);
            }
            By::Choice(body) => {
                c.queue.push_back(body);
                self.send_character(cx);
            }
            By::Swarm => {}
        }
        if !written {
            self.fill_fields(cx);
        }
        self.wear_kept(cx);
        cx.notify();
    }

    /// The graphics can have been busy with something else. If Swarm still has this one then, it is put on as soon as it can be drawn.
    fn dress_again(&mut self, text: String, wait: Duration, cx: &mut Context<Self>) {
        self.character.again = cx.spawn(async move |this, cx| {
            loop {
                cx.background_executor().timer(wait).await;
                let done = this.update(cx, |a, cx| {
                    if a.character.making || a.character.is_changing() {
                        return false;
                    }
                    if a.character.refused.as_ref().is_some_and(|r| r.text == text) && a.kept(cx).is_none_or(|k| k == text) {
                        a.dress(text.clone(), By::Swarm, cx);
                    }
                    true
                });
                if done.unwrap_or(true) {
                    return;
                }
            }
        });
    }

    /// Another value for one line of the design.
    pub fn change_character(&mut self, key: &str, value: &str, written: bool, cx: &mut Context<Self>) {
        self.change_to(design::with(&self.character.text, key, value), written, cx);
    }

    pub fn change_to(&mut self, text: String, written: bool, cx: &mut Context<Self>) {
        if !self.can_change_character(cx) || text == self.character.text {
            return;
        }
        (self.character.note, self.character.sure) = (None, None);
        match Design::read(&text) {
            Ok(_) => self.dress(text, By::Change { written }, cx),
            Err(why) => self.character.note = Some((why, true)),
        }
        cx.notify();
    }

    /// All of another one: one of Swarm's, one that was pasted, or with its ID one from before.
    pub fn choose_character(&mut self, text: String, id: Option<String>, cx: &mut Context<Self>) {
        if !self.can_change_character(cx) {
            return;
        }
        self.keep_character_now(cx);
        (self.character.note, self.character.sure) = (None, None);
        let nothing_new = !self.character.is_changing() && self.kept(cx).as_ref() == Some(&text);
        if nothing_new && self.character.worn.as_ref().is_some_and(|w| w.text == text) {
            return cx.notify();
        }
        let body = id.map_or_else(|| json!({ "text": text }), |id| json!({ "id": id }));
        self.dress(text, By::Choice(body), cx);
    }

    /// Not while they still hold a slider.
    fn keep_soon(&mut self, wait: Duration, cx: &mut Context<Self>) {
        self.character.keep = cx.spawn(async move |this, cx| {
            loop {
                cx.background_executor().timer(wait).await;
                let done = this.update(cx, |a, cx| {
                    let holds = cx.has_active_drag() || a.character.making;
                    if !holds {
                        a.keep_character_now(cx);
                    }
                    !holds
                });
                if done.unwrap_or(true) {
                    return;
                }
            }
        });
    }

    /// The person is done with it.
    pub fn keep_character_now(&mut self, cx: &mut Context<Self>) {
        let c = &mut self.character;
        if std::mem::take(&mut c.draft)
            && let Some(worn) = &c.worn
        {
            c.queue.push_back(json!({ "text": worn.text }));
            self.send_character(cx);
        }
    }

    /// One after the other, so that the last one is worn at the end.
    fn send_character(&mut self, cx: &mut Context<Self>) {
        if self.character.sending || self.character.queue.is_empty() || !self.can_change_character(cx) {
            return;
        }
        self.character.sending = true;
        let (on, body) = (self.character_on(cx), self.character.queue[0].clone());
        let asks = on.update(cx, |s, cx| s.wear(body, cx));
        cx.spawn(async move |this, cx| {
            asks.await;
            let Ok(why) = on.update(cx, |s, _| s.design_problem.take()) else { return };
            // It may not have arrived. The same again changes nothing if it had.
            let lost = why.as_ref().is_some_and(|w| w == SILENT || w == CUT);
            if lost {
                let _ = this.update(cx, |a, cx| {
                    a.character.note = why.as_ref().map(|w| (format!("Not kept yet: {w}"), true));
                    cx.notify();
                });
                cx.background_executor().timer(AGAIN).await;
            }
            let _ = this.update(cx, |a, cx| {
                a.character.sending = false;
                if !lost {
                    a.character.queue.pop_front();
                    a.character.note = why.map(|w| (format!("Swarm did not take it: {w}"), true)).or(a.character.note.take().filter(|n| !n.0.starts_with("Not kept yet")));
                }
                a.character_changed(cx);
                cx.notify();
            });
        })
        .detach();
    }

    /// The app ends, and what was changed last is not in Swarm yet. It does not wait long.
    pub fn keep_character(&mut self, cx: &gpui::App) {
        let c = &mut self.character;
        // One of Swarm's that is still being drawn was chosen too.
        let last = if c.making && c.mine && READY.contains(&c.text.as_str()) { Some(json!({ "text": c.text })) } else if c.draft { c.worn.as_ref().map(|w| json!({ "text": w.text })) } else { None };
        let all: Vec<Value> = c.queue.drain(..).chain(last).collect();
        let Some(api) = self.character_on(cx).read(cx).api().filter(|_| !all.is_empty()) else { return };
        let (done, wait) = std::sync::mpsc::channel();
        std::thread::spawn(move || {
            for body in all {
                let _ = api.wear(body);
            }
            let _ = done.send(());
        });
        let _ = wait.recv_timeout(Duration::from_secs(1));
    }

    /// The person goes to another page.
    pub fn at_character(&mut self, page: Page, cx: &mut Context<Self>) {
        if self.page == Page::Character {
            self.keep_character_now(cx);
        }
        (self.character.fields, self.character.note, self.character.sure) = (None, None, None);
        if page == Page::Character {
            self.character.fields = Some(Fields::new(self.theme, cx));
            self.fill_fields(cx);
            self.fill_name(cx);
        }
        self.page = page;
        if matches!(page, Page::Character | Page::Settings) {
            self.character.stills.retain(|_, s| s.is_some()); // the graphics can have been busy
            self.draw_stills(cx);
        }
    }

    pub fn copy_character(&mut self, cx: &mut Context<Self>) {
        cx.write_to_clipboard(ClipboardItem::new_string(self.character.text.clone()));
        self.character.note = Some(("Copied. Whoever pastes it in here has the same one.".into(), false));
        cx.notify();
    }

    pub fn paste_character(&mut self, cx: &mut Context<Self>) {
        match cx.read_from_clipboard().and_then(|c| c.text()) {
            Some(text) => self.choose_character(design::tidy(&text), None, cx),
            None => self.character.note = Some(("There is no text to paste.".into(), true)),
        }
        cx.notify();
    }

    /// What the page says below the character, and whether it is bad.
    pub fn character_note(&self) -> Option<(String, bool)> {
        let c = &self.character;
        let refused = c.refused.as_ref().map(|Refused { text, why, .. }| {
            let name = text.lines().find_map(|l| l.strip_prefix("name:")).map_or("The one that was put on", str::trim);
            (format!("{name} cannot be shown here, so this one stays: {why}"), true)
        });
        c.note.clone().or(refused)
    }

    /// The companion gets it as a message of the person, and its conversation opens.
    pub fn describe_character(&mut self, window: &mut gpui::Window, cx: &mut Context<Self>) {
        let Some(field) = self.character.fields.as_ref().map(|f| f.describe.clone()) else { return };
        let text = field.read(cx).text().trim().to_string();
        let Some((on, id)) = self.companion(cx).filter(|_| !text.is_empty()) else { return };
        self.open_companion(window, cx);
        if on.read(cx).sending.is_some() {
            return self.start_with(&described(&text), window, cx);
        }
        on.update(cx, |s, cx| s.send_to(id, described(&text), Manner::default(), cx));
    }

    /// The next small picture that is missing, one after the other and not while a character is made: that is more urgent.
    fn draw_stills(&mut self, cx: &mut Context<Self>) {
        let light = !self.theme.is_dark();
        let on = self.character_on(cx);
        let Some(all) = &on.read(cx).designs else { return };
        let wanted: Vec<String> = all.worn.iter().chain(&all.before).map(|d| d.text.clone()).filter(|t| !READY.contains(&t.as_str())).collect();
        let c = &mut self.character;
        if c.drawing || c.making {
            return;
        }
        let gone: Vec<_> = c.stills.keys().filter(|(t, _)| !wanted.contains(t)).cloned().collect();
        for image in gone.iter().filter_map(|k| c.stills.remove(k)?) {
            cx.drop_image(image, None);
        }
        let Some(text) = wanted.into_iter().find(|t| !c.stills.contains_key(&(t.clone(), light))) else { return };
        c.drawing = true;
        let still = design::still(&text, light);
        cx.spawn(async move |this, cx| {
            let image = still.await.ok().and_then(design::image_of);
            let _ = this.update(cx, |a, cx| {
                a.character.drawing = false;
                a.character.stills.insert((text, light), image);
                if matches!(a.page, Page::Character | Page::Settings) {
                    a.draw_stills(cx);
                }
                cx.notify();
            });
        })
        .detach();
    }
}

/// So that it knows what this is about.
fn described(text: &str) -> String {
    format!("Change what you look like: {text}")
}
