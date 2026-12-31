//! The window: which screen it shows, the box to write in that they share, and the computers.

use std::sync::Arc;

use futures::StreamExt;
use futures::channel::mpsc::UnboundedReceiver;
use gpui::prelude::*;
use gpui::{Context, Entity, FocusHandle, Focusable, ScrollHandle, Window, actions, div, px};

use crate::character::Character;
use crate::chrome::Installing;
use crate::companion::Companion;
use crate::computers::Computers;
use crate::dropped::{Dropping, are};
use crate::given::Given;
use crate::home::sides::{Pull, Side};
use crate::hotkey::Hotkeys;
use crate::home::{Doing, Above, Finds, Form, Goals, KeyForm, LearnedPage, McpPage, Menu, Page, Picker, Reader, Styling};
use crate::kit::*;
use crate::look::Looks;
use crate::asked::Asked;
use crate::attached::Filed;
use crate::mode::Mode;
use crate::over::Over;
use crate::questions::{Goes, Questions};
use crate::reading::Reading;
use crate::request::Requests;
use crate::remote::{Change, Ways};
use crate::permit::Long;
use crate::seen::InSight;
use crate::shown::Shown;
use crate::spoken::Spoken;
use crate::place::{Known, Place};
use crate::state::{Look, Swarm, Told};
use crate::swarm::Held;
use crate::talk::Talk;
use crate::text_input::TextInput;
use crate::theme::themes;
use crate::unsent::Kept;
use crate::release::Click;
use crate::update::Update;
use crate::voice::Room;

actions!(app, [Send, Speak, New, FoldLeft, FoldRight, Settings, Back]);

pub struct App {
    pub all: Computers,
    /// The one of them whose thread is open, or where a new one goes. What is written goes
    /// there.
    pub swarm: Entity<Swarm>,
    /// What the app keeps itself.
    pub known: Known,
    /// The servers are only for this time, or those of another folder.
    pub once: bool,
    /// Who leads to the servers.
    pub ways: Option<Arc<Ways>>,
    /// The computer that the settings are shown of, if it is not that one.
    pub tab: Option<Entity<Swarm>>,
    pub menu: Menu,
    pub theme: Theme,
    pub looks: Looks,
    pub input: Entity<TextInput>,
    /// The files that go with it.
    pub dropped: Dropping,
    /// Why what is in it was not sent.
    pub kept: Option<Kept>,
    pub reading: Reading,
    /// Of the settings, and of the page before anything is said.
    pub scroll: ScrollHandle,
    pub shown: Shown,
    pub talk: Talk,
    /// Voice mode, while it is on in a thread.
    pub mode: Option<Mode>,
    /// One request to the companion that is said from any program.
    pub requests: Requests,
    pub hotkeys: Hotkeys,
    /// The questions that voice mode asks aloud.
    pub asked: Asked<Entity<Swarm>>,
    /// What voice mode knew of the room when it was left, and what Swarm said last. It is nowhere but here.
    pub left: Option<(Room, Over)>,
    /// What voice mode looks like, before the thread it is on in.
    pub spoken: Entity<Spoken>,
    pub companion: Companion,
    pub character: Character,
    /// In the settings: more than a few voices are shown.
    pub all_voices: bool,
    /// Has the keys while there is no box to write in.
    pub focus: FocusHandle,
    pub page: Page,
    /// A panel that is pulled wider or to another side now.
    pub pull: Pull,
    /// Whose models are shown to choose from.
    pub picking: Option<Picker>,
    /// The provider that a key is being pasted for.
    pub keying: Option<KeyForm>,
    /// On the first start: all providers are shown although one is ready.
    pub more: bool,
    /// The own theme that is being changed.
    pub styling: Option<Styling>,
    /// The project that is about to be removed, if the person is sure.
    pub removing: Option<String>,
    /// The project whose delivering is being set up.
    pub delivering: Option<Form>,
    pub above: Above,
    pub goals: Goals,
    pub learned: LearnedPage,
    pub mcp: McpPage,
    pub questions: Questions,
    pub given: Given,
    /// The commands that wait for an OK, and since when each is in sight.
    pub in_sight: InSight,
    pub long: Long,
    /// What is looked for among the files.
    pub finds: Finds,
    /// Installing the plugin for the person's Chrome.
    pub chrome: Installing,
    /// The file that is shown beside what is open.
    pub reader: Reader,
    /// What waits for the person, above the open list of threads.
    pub waits: ScrollHandle,
    /// What scrolls below that at the left.
    pub side: ScrollHandle,
    /// The old threads are in the list too.
    pub old_threads: bool,
    /// All that was done today is at the left, and not only the last of it.
    pub all_done: bool,
    /// The menu of a line, while it is open.
    pub doing: Option<Doing>,
    /// The first start is over.
    pub inside: bool,
    /// All of it but its last step: the companion.
    pub making: bool,
    /// A newer build of the app.
    pub update: Update,
    /// The releases that the person clicked, at most one for each computer.
    pub clicks: Vec<Click>,
    /// The command to sign in on a server was copied.
    pub copied: bool,
    /// With the bar to try things out.
    pub trial: bool,
}

impl App {
    /// `ways` leads to the servers. There is none while trying things out.
    pub fn new(place: Place, servers: Vec<String>, once: bool, ways: Option<(Arc<Ways>, UnboundedReceiver<Change>)>, window: &mut Window, cx: &mut Context<Self>) -> App {
        let trial = place.trial;
        let known = if trial { Known { trial, ..Known::default() } } else { Known::read() };
        let soon = place.starts;
        let swarm = cx.new(|cx| Swarm::new(place, servers.is_empty(), cx));
        let theme = Theme::of(&known.look.clone().unwrap_or_default());
        let input = cx.new(|cx| TextInput::new("", theme.input(), cx));
        // When the window closes, this goes before the app quits. When a newer build takes
        // over, the app quits with the window open.
        cx.on_release(|a, cx| a.end(cx)).detach();
        cx.on_app_quit(|a, cx| {
            a.end(cx);
            async {}
        })
        .detach();
        cx.observe(&input, |a, _, cx| {
            a.box_typed(cx);
            if a.box_is_free(cx) {
                a.kept = None;
            }
            a.voice_typed(cx)
        })
        .detach();
        window.focus(&input.focus_handle(cx));
        let spoken = cx.new(|_| Spoken::new(theme));
        let companion = Companion::new(theme, cx);
        // Whatever is different here can be different for it too.
        cx.observe_self(|a, cx| {
            a.show_companion(cx);
            if a.making {
                a.fill_name(cx);
            }
        })
        .detach();
        let mut app = App { all: Computers::new(swarm.clone()), known, once, ways: None, tab: None, menu: Menu::Closed, copied: false, swarm, theme, looks: Looks::default(), input, dropped: Dropping::default(), kept: None, reading: Reading::default(), scroll: ScrollHandle::new(), shown: Shown::default(), talk: Talk::default(), mode: None, requests: Requests::default(), hotkeys: Hotkeys::default(), asked: Asked::new(), left: None, spoken, companion, character: Character::new(theme, cx), all_voices: false, focus: cx.focus_handle(), page: Page::Thread, pull: Pull::default(), picking: None, keying: None, more: false, styling: None, removing: None, delivering: None, above: Above::default(), goals: Goals::default(), learned: LearnedPage::default(), mcp: McpPage::default(), questions: Questions::default(), given: Given::default(), in_sight: InSight::default(), long: Long::default(), finds: Finds::default(), chrome: Installing::default(), reader: Reader::new(cx.focus_handle()), waits: ScrollHandle::new(), side: ScrollHandle::new(), old_threads: false, all_done: false, doing: None, inside: false, making: false, update: Update::None, clicks: vec![], trial };
        app.watch(&app.swarm, cx);
        app.first_dress(cx);
        let (ways, changes) = ways.unzip();
        app.ways = ways.clone();
        for name in servers {
            app.add(name, cx);
        }
        if let (Some(ways), Some(mut changes)) = (ways, changes) {
            ways.begin(soon);
            // Another window, or another client, changed the list.
            cx.spawn(async move |this, cx| {
                while let Some(change) = changes.next().await {
                    let done = this.update(cx, |a, cx| match change {
                        Change::New(name) => a.add(name, cx),
                        Change::Gone(name) => {
                            if let Some(on) = a.all.find(&name, cx).cloned() {
                                a.lose(&on, cx);
                            }
                        }
                    });
                    if done.is_err() {
                        return;
                    }
                }
            })
            .detach();
        }
        app
    }

    /// The app ends, and everything that must not outlast it.
    fn end(&mut self, cx: &mut gpui::App) {
        Held::no_more();
        self.requests.close(cx);
        self.keep_character(cx);
        // What is half written in the last step of the first start.
        if let Some((name, true)) = self.character.fields.as_ref().filter(|_| self.making).map(|f| f.called(cx)) {
            self.known.change(|k| k.named = name.clone());
        }
        let ways: Vec<_> = self.all.iter().map(|on| on.update(cx, |s, _| s.end())).collect();
        // At the same time: each can take a moment.
        std::thread::scope(|all| {
            for way in ways {
                all.spawn(move || drop(way));
            }
        });
        // Those that the window had given up already, or that were only starting.
        Held::wait();
    }

    /// One more server, if it is not there yet.
    pub fn add(&mut self, name: String, cx: &mut Context<Self>) {
        if self.all.find(&name, cx).is_none() {
            let ways = self.ways.clone();
            self.join(|cx| Swarm::new(Place::server(name, ways), false, cx), cx);
        }
    }

    /// One more computer.
    pub fn join(&mut self, make: impl FnOnce(&mut Context<Swarm>) -> Swarm, cx: &mut Context<Self>) {
        let on = cx.new(make);
        on.update(cx, |s, cx| {
            (s.shows_old, s.shows_archive, s.learning.shown) = (self.old_threads, self.page == Page::Archive, self.page == Page::Settings);
            s.show_files(self.page == Page::Files, cx);
        });
        self.watch(&on, cx);
        self.all.add(on);
        cx.notify();
    }

    fn watch(&self, on: &Entity<Swarm>, cx: &mut Context<Self>) {
        cx.observe(on, |a, on, cx| {
            a.hear_release(&on, cx);
            a.changed(&on, cx)
        })
        .detach();
        cx.subscribe(on, |a, on, e: &Filed, cx| {
            if let Filed::Open(f) = e {
                a.show_file(&on, f, cx);
            }
        })
        .detach();
        cx.subscribe(on, |a, on, told: &Told, cx| {
            if let Told::Draw(d) = told {
                a.draw(&on, d.clone(), cx);
                return;
            }
            a.voice_told(&on, told, cx);
            a.request_told(&on, told, cx);
            if let Told::Sent { to, n: Some(_), .. } = told {
                a.wrote_to(&on, to, cx);
            }
            if on != a.swarm {
                if let Told::Unsent(text, _) = told {
                    on.update(cx, |s, _| s.untold(text));
                }
                return;
            }
            match told {
                Told::Sent { .. } | Told::Writes { .. } | Told::News(_) | Told::Stopped(_) | Told::Draw(_) => {}
                Told::End => a.reading.follow(),
                Told::Added if !a.inside => a.set_up(cx),
                Told::Added => {}
                // What is typed since stays.
                Told::Unsent(text, files) => a.may_be_lost(text, files, cx),
                Told::Arrived(text, files) => {
                    if a.input.read(cx).text() == *text && are(&a.dropped.files, files) {
                        a.dropped.files.clear();
                        a.input.update(cx, |i, cx| i.set_text("", cx));
                    }
                }
            }
            cx.notify();
        })
        .detach();
    }

    /// Something is different on one of the computers.
    fn changed(&mut self, on: &Entity<Swarm>, cx: &mut Context<Self>) {
        if !self.all.has(on) {
            return;
        }
        let s = on.read(cx);
        if let Some(old) = s.old_look().filter(|_| self.known.look.is_none()) {
            self.set_look(|l| *l = old, cx);
        }
        if !self.inside {
            if self.is_set_up(cx) { self.set_up(cx) } else { self.sees_new(cx) }
        }
        self.send_name(cx);
        self.meet_companion(cx);
        self.aim(cx);
        self.voice_changed(on, cx);
        self.request_changed(on, cx);
        self.character_changed(cx);
        self.follow_look(cx);
        self.seek_learned(cx);
        cx.notify();
    }

    /// Whether the first start is over. There is none for who has a server.
    fn is_set_up(&self, cx: &Context<Self>) -> bool {
        if !self.all.servers().is_empty() {
            return self.all.iter().any(|on| on.read(cx).loaded) || self.all.iter().all(|on| on.read(cx).trouble().is_some());
        }
        // Who has projects and no open suggestion is not new here, or not any more: projects
        // can also be added by just saying so.
        let s = self.swarm.read(cx);
        let done = !s.world().projects.is_empty() && !s.running && s.cards.iter().all(|c| c.off || c.added);
        s.loaded && (done || self.look().skipped)
    }

    /// A new thread goes to the best computer there is now. Once something is written it stays
    /// where it is: nobody should send a message to another one than the box said.
    fn aim(&mut self, cx: &mut Context<Self>) {
        let s = self.swarm.read(cx);
        if self.inside && self.mode.is_none() && !self.companion.awaited && s.open.is_empty() && s.sending.is_none() && self.box_is_free(cx) {
            self.swarm = self.all.best(self.known.threads.as_deref(), cx).clone();
        }
    }

    /// What moves the providers and the models that are on the screen now.
    pub fn scrolls(&self) -> &ScrollHandle {
        if self.inside { &self.scroll } else { &self.reading.scroll }
    }

    pub fn look(&self) -> Look {
        self.known.look.clone().unwrap_or_default()
    }

    pub fn set_look(&mut self, change: impl FnOnce(&mut Look), cx: &mut Context<Self>) {
        let mut look = self.look();
        change(&mut look);
        let look = look.fits();
        self.known.change(|k| k.look = Some(look.clone()));
        self.show_look(cx);
        self.follow_look(cx);
    }

    /// The look is another one.
    pub fn show_look(&mut self, cx: &mut Context<Self>) {
        self.fill_own(cx);
        let theme = Theme::of(&self.look());
        if theme != self.theme {
            self.theme = theme;
            self.input.update(cx, |i, _| i.set_colors(self.theme.input()));
            self.learned.on(self.theme, cx);
            self.mcp.on(self.theme, cx);
            self.show_voice(cx);
            self.companion.on(self.theme, cx);
            self.character.on(self.theme, cx);
            self.requests.on(self.theme, cx);
            let open = [self.keying.as_ref().map(|f| &f.field), self.picking.as_ref().map(|f| &f.field), self.companion.naming.as_ref().map(|f| &f.field), if let Menu::Add(f) = &self.menu { Some(f) } else { None }];
            let forms = self.delivering.iter().flat_map(|f| &f.fields).map(|f| &f.2).chain(self.goals.form.iter().flat_map(|f| &f.fields).map(|f| &f.2));
            for field in open.into_iter().flatten().chain(forms).chain(self.styling.iter().flat_map(|s| s.fields())) {
                field.update(cx, |f, _| f.set_colors(self.theme.input()));
            }
        }
        cx.notify();
    }

    pub fn send(&mut self, _: &mut Window, cx: &mut Context<Self>) {
        self.send_box(cx);
    }

    pub fn send_box(&mut self, cx: &mut Context<Self>) {
        if self.nothing_to_send(cx) || !self.may_send(cx) {
            return;
        }
        let Some(files) = self.files_along(cx) else { return };
        if let Goes::Answer(on, id) = self.box_goes(cx) {
            self.kept = None; // files can stay in the box, and that line was about before
            return self.send_answer(&on, &id, cx);
        }
        // Later words would be in the box for the next message.
        self.stop_listening(cx);
        let how = self.voice_sends(cx);
        let text = self.input.update(cx, |i, cx| i.take_text(cx));
        self.voice_took(cx);
        self.wrote_message(cx);
        self.dropped.gone(&files, cx);
        self.swarm.update(cx, |s, cx| s.send_with(s.open.clone(), text, files, how, cx));
    }

    /// Opens a thread or an agent of a computer; nothing for a new thread there.
    pub fn open(&mut self, on: &Entity<Swarm>, id: &str, window: &mut Window, cx: &mut Context<Self>) {
        self.go_to(on, id, cx);
        self.show(Page::Thread, window, cx);
    }

    pub fn go_to(&mut self, on: &Entity<Swarm>, id: &str, cx: &mut Context<Self>) {
        self.left_talk(Page::Thread, cx);
        self.companion.awaited = false;
        if self.swarm != *on {
            self.swarm.update(cx, |s, cx| s.leave(cx));
            self.swarm = on.clone();
        }
        on.update(cx, |s, cx| s.open(id, cx));
        self.take_draft(cx);
        self.box_moved(cx);
        self.voice_moved(cx);
    }

    pub fn new_thread(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let on = self.all.best(self.known.threads.as_deref(), cx).clone();
        self.open(&on, "", window, cx);
    }

    /// Puts the beginning of a message in the box.
    pub fn start_with(&mut self, text: &str, window: &mut Window, cx: &mut Context<Self>) {
        self.input.update(cx, |i, cx| i.set_text(text.to_string(), cx));
        window.focus(&self.input.focus_handle(cx));
        cx.notify();
    }

    pub fn show(&mut self, page: Page, window: &mut Window, cx: &mut Context<Self>) {
        self.left_talk(page, cx);
        self.leave_key(cx);
        self.at_character(page, cx);
        self.chrome_shown(page, cx);
        (self.styling, self.delivering, self.keying, self.mcp, self.scroll) = (None, None, None, McpPage::default(), ScrollHandle::new());
        self.reader.over = None;
        (self.page, self.picking, self.removing, self.doing, self.tab, self.copied, self.menu) = (page, None, None, None, None, false, Menu::Closed);
        for on in self.all.iter() {
            on.update(cx, |s, cx| {
                s.show_archive(page == Page::Archive, cx);
                s.learning.shown = page == Page::Settings;
                s.learning.diaries.clear();
                s.show_files(page == Page::Files, cx);
            });
        }
        if matches!(page, Page::Automations | Page::Settings) {
            self.start_with_computer(None, cx);
        }
        if page == Page::Settings {
            self.swarm.update(cx, |s, cx| s.look_at_providers(cx)).detach();
            self.companion_on(cx).clone().update(cx, |s, cx| {
                s.learning.quiet();
                s.look_at_learned(cx).detach();
            });
        }
        if page == Page::Thread {
            window.focus(&self.input.focus_handle(cx));
        } else if page == Page::Files {
            self.begin_finding(window, cx);
        } else {
            window.focus(&self.focus);
        }
        self.voice_moved(cx);
        cx.notify();
    }

    pub fn fold_side(&mut self, side: Side, cx: &mut Context<Self>) {
        if self.turn_over(side) {
            cx.notify();
        } else if self.reader.shown && (side == Side::Agents || self.reader.tight) {
            // The threads come back in place of the file.
            if side == Side::Threads && self.look().no_left {
                self.set_look(|l| l.no_left = false, cx);
            }
            self.with_file(cx, |s, _| s.beside.iter_mut().for_each(|b| b.folded = true));
            cx.notify();
        } else if side == Side::Agents && self.page == Page::Thread && self.file_open(cx).is_some() {
            self.with_file(cx, |s, _| s.beside.iter_mut().for_each(|b| b.folded = false));
            cx.notify();
        } else if self.inside {
            self.set_look(|l| match side {
                Side::Threads => l.no_left = !l.no_left,
                Side::Agents => l.no_right = !l.no_right,
            }, cx);
        }
    }

    /// From the first start into the app. If agents work already it stays with them; if
    /// not, everything is ready for the first thing to do.
    pub fn enter(&mut self, cx: &mut Context<Self>) {
        (self.keying, self.picking) = (None, None);
        self.settled(cx);
        let moved = self.swarm.update(cx, |s, cx| {
            let had = !s.open.is_empty();
            if s.world().agents(|a| a.chat == s.open).is_empty() {
                s.open("", cx);
            }
            had && s.open.is_empty()
        });
        if moved {
            self.moved_itself("Swarm is set up, and this is a new thread.".into(), cx);
        }
        cx.notify();
    }

    pub fn settled(&mut self, cx: &mut Context<Self>) {
        self.inside = true;
        if std::mem::take(&mut self.making) {
            self.character.fields = None;
        }
        self.known.change(|k| k.companion_step = Some(false));
        self.all.here().update(cx, |s, _| s.first = false);
    }

    /// Straight into the app, without projects.
    pub fn skip(&self, id: &'static str, label: &'static str, cx: &Context<Self>) -> impl IntoElement + use<> {
        link(&self.theme, id, label).on_click(cx.listener(|a, _, _, cx| {
            a.set_look(|l| l.skipped = true, cx);
            a.set_up(cx);
        }))
    }

    fn again(&mut self, cx: &mut Context<Self>) {
        self.show_example(false, cx);
        (self.inside, self.making, self.character.fields) = (false, false, None);
        self.known.change(|k| (k.companion_step, k.named) = (None, String::new()));
        self.reader.page = None;
        (self.keying, self.picking, self.more) = (None, None, false);
        self.reading = Reading::default();
        self.dropped = Dropping::default();
        self.input.update(cx, |i, cx| i.set_text("", cx));
        self.set_look(|l| l.skipped = false, cx);
        self.swarm.update(cx, |s, cx| s.restart(cx));
    }

    /// A made-up busy day, on this PC and on servers that do not exist.
    fn show_example(&mut self, on: bool, cx: &mut Context<Self>) {
        self.leave_voice(cx);
        self.page = Page::Thread;
        self.swarm = self.all.here().clone();
        for server in self.all.servers().to_vec() {
            self.all.remove(&server);
        }
        let mut worlds = on.then(crate::example::worlds).into_iter().flatten();
        let here = worlds.next().map(|(_, w)| w);
        self.swarm.update(cx, |s, cx| s.show_example(here, cx));
        for (name, world) in worlds {
            self.join(|_| Swarm::made_up(Place::server(name.into(), None), world), cx);
        }
    }

    /// Only with --try.
    fn trial_bar(&self, cx: &Context<Self>) -> impl IntoElement + use<> {
        let t = self.theme;
        let s = self.all.here().read(cx);
        let (out, example) = (s.signed_out, s.example.is_some());
        let on = move |d: gpui::Stateful<gpui::Div>| d.bg(t.pick).text_color(t.text);
        let mut bar = row().flex_none().h(px(44.)).px(px(12.)).gap(px(2.)).bg(t.panel).border_t_1().border_color(t.edge);
        bar = bar.child(link(&t, "again", "First start").when(!self.inside, on).on_click(cx.listener(|a, _, _, cx| a.again(cx))));
        bar.child(div().flex_1())
            .when(self.inside, |d| {
                d.child(link(&t, "example", if example { "Example: on" } else { "Show a busy example" }).when(example, on).on_click(cx.listener(move |a, _, _, cx| {
                    a.show_example(!example, cx);
                })))
            })
            .when(!self.inside, |d| {
                d.child(link(&t, "out", if out { "As signed in" } else { "As not signed in" }).on_click(cx.listener(|a, _, _, cx| {
                    a.all.here().update(cx, |s, _| s.signed_out = !s.signed_out);
                    a.again(cx);
                })))
            })
            .children(themes().map(|x| link(&t, x.id, x.name).when(x.id == t.id, on).on_click(cx.listener(move |a, _, _, cx| a.set_look(|l| l.theme = x.id.into(), cx)))))
    }
}

impl Render for App {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        self.in_sight.next();
        let t = self.theme;
        let screen = match () {
            _ if self.inside => self.home(window, cx).into_any_element(),
            _ if !self.trial && !self.all.iter().any(|on| on.read(cx).loaded) => self.waiting(cx),
            _ if self.making => self.companion_step(window, cx).into_any_element(),
            _ => self.onboarding(window, cx).into_any_element(),
        };
        let menu = self.does_menu(window, cx);
        let trial = self.trial.then(|| self.trial_bar(cx).into_any_element());
        col()
            .size_full()
            .relative()
            .key_context("App")
            .on_action(cx.listener(|a, _: &New, window, cx| {
                if a.inside {
                    a.new_thread(window, cx);
                }
            }))
            .on_action(cx.listener(|a, _: &FoldLeft, _, cx| a.fold_side(Side::Threads, cx)))
            .on_action(cx.listener(|a, _: &FoldRight, _, cx| a.fold_side(Side::Agents, cx)))
            .on_action(cx.listener(|a, _: &Settings, window, cx| {
                if a.inside {
                    a.show(Page::Settings, window, cx);
                }
            }))
            .on_action(cx.listener(|a, _: &Back, window, cx| {
                if a.companion.naming.is_some() {
                    a.end_naming(window, cx);
                } else if a.menu != Menu::Closed {
                    a.close_menu(window, cx);
                } else if a.keying.is_some() {
                    a.close_key(window, cx);
                } else if a.styling.is_some() && a.page == Page::Settings {
                    a.close_own(window, cx);
                } else if a.is_connecting() {
                    a.close_server(window, cx);
                } else if a.picking.is_some() {
                    a.close_models(window, cx);
                } else if a.is_correcting() {
                    a.close_correction(window, cx);
                } else if a.goals.form.is_some() && a.in_companion(cx) && !a.is_voiced(cx) {
                    a.close_goal(window, cx);
                } else if a.hush(cx) || a.escape_voice(cx) {
                } else if a.reader.over.is_some() && !a.reader.shown {
                    a.reader.over = None;
                    cx.notify();
                } else if a.page == Page::Character {
                    a.show(Page::Settings, window, cx);
                } else if a.page != Page::Thread {
                    a.show(Page::Thread, window, cx);
                } else if a.reader.shown {
                    a.leave_file(cx);
                }
            }))
            .bg(t.bg)
            .font_family(t.font())
            .text_color(t.text)
            .child(div().flex_1().min_h_0().child(screen))
            .children(self.voice_sign(cx))
            .children(self.notice(false, cx))
            .children(trial)
            .children(menu)
    }
}
