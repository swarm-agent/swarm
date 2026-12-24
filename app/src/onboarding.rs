//! The first start, in three versions. They share every part and do the same:
//! connect one provider, see the repositories, let the Orchestrator sort them into
//! projects while the person can say anything, and add them.

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, FontWeight, div, img, px};

use crate::app::App;
use crate::chat::working;
use crate::kit::*;
use crate::swarm::Provider;

#[derive(Clone, Copy, PartialEq)]
pub enum Version {
    /// One question on each page.
    Steps,
    /// Everything happens in the chat, and the Orchestrator goes first.
    Talk,
    /// The projects on one side, the chat on the other.
    Board,
}

impl Version {
    pub const ALL: [Version; 3] = [Version::Steps, Version::Talk, Version::Board];

    pub fn name(self) -> &'static str {
        match self {
            Version::Steps => "Step by step",
            Version::Talk => "Conversation",
            Version::Board => "Side by side",
        }
    }
}

const LOOK: &str = "Look at the repositories I use and suggest which to add.";

/// "claude/claude-opus-5-6" as people say it.
fn model(id: &str) -> String {
    let id = id.rsplit('/').next().unwrap_or(id).trim_start_matches("claude-");
    let mut words = id.split('-');
    let name = words.next().unwrap_or("");
    let number: Vec<&str> = words.collect();
    format!("{}{} {}", name[..1.min(name.len())].to_uppercase(), &name[1.min(name.len())..], number.join("."))
}

impl App {
    pub fn onboarding(&mut self, cx: &mut Context<Self>) -> AnyElement {
        let s = self.swarm.read(cx);
        if self.step == 0 && s.chat.is_empty() && s.is_ready() && self.version == Version::Steps && s.signing_in {
            self.step = 1;
        }
        let hint = match (s.is_ready(), self.on_picks(), s.cards.is_empty()) {
            (false, _, _) => "Connect a provider first",
            (_, true, _) => "Anything I should know? For example: the three shop repositories are one project",
            (_, _, true) => "Say anything, such as: these three belong together",
            _ => "Say what to change, or ask for something",
        };
        self.input.update(cx, |i, _| i.set_placeholder(hint));
        match self.version {
            Version::Steps => self.steps(cx).into_any_element(),
            Version::Talk => self.talk(cx).into_any_element(),
            Version::Board => self.board(cx).into_any_element(),
        }
    }

    pub fn on_picks(&self) -> bool {
        self.version == Version::Steps && self.step == 1
    }

    // The parts.

    fn problem(&self, cx: &Context<Self>) -> Option<Div> {
        let p = &self.swarm.read(cx).problem;
        (!p.is_empty()).then(|| small(&self.theme, p.clone()).text_color(self.theme.err))
    }

    fn connect(&self, cx: &mut Context<Self>) -> Div {
        let t = self.theme;
        let s = self.swarm.read(cx);
        if s.providers.is_empty() {
            return col().when(s.problem.is_empty(), |d| d.child(working(&t, "starting", "Starting Swarm and looking for a login")));
        }
        let (out, waiting) = (s.signed_out, s.signing_in);
        let list: Vec<(String, Provider)> = s.providers.iter().map(|(k, p)| (k.clone(), p.clone())).collect();
        col().gap(px(10.)).children(list.into_iter().enumerate().map(|(i, (key, p))| {
            let ready = p.ready && !out;
            let who = match (p.recommended.get("orchestrator"), p.recommended.get("tasks")) {
                (Some(o), Some(k)) => format!("Orchestrator: {}, {} thinking.  Agents: {}, {} thinking.", model(&o.model), o.effort, model(&k.model), k.effort),
                _ => String::new(),
            };
            let label = p.fix.as_ref().map_or(format!("Sign in to {}", p.name), |f| f.label.clone());
            panel(&t).p(px(18.)).gap(px(10.)).when(ready, |d| d.border_color(t.ok.opacity(0.5))).child(
                row()
                    .gap(px(16.))
                    .child(col().flex_1().min_w_0().gap(px(2.)).child(div().text_size(px(17.)).font_weight(FontWeight::BOLD).child(p.name.clone())).child(small(&t, p.about.clone())))
                    .map(|d| match (ready, waiting) {
                        (true, _) => d.child(row().gap(px(8.)).text_size(px(14.)).text_color(t.ok).child("✓ Signed in")),
                        (_, true) => d.child(working(&t, "signing", "Finish in your browser")),
                        _ => d.child(button(&t, ("fix", i), label, true, true).on_click(cx.listener(move |a, _, _, cx| a.swarm.update(cx, |s, cx| s.fix(&key, cx))))),
                    }),
            ).when(ready && !who.is_empty(), |d| d.child(small(&t, who)))
        }))
    }

    /// The repositories that were found, to tick.
    fn found(&self, cx: &mut Context<Self>) -> Div {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let Some(folders) = &s.folders else { return col().child(working(&t, "finding", "Looking for repositories in your home folder")) };
        let rows: Vec<_> = folders.iter().map(|f| (f.clone(), s.picked.contains(&f.path))).collect();
        col().children(rows.into_iter().enumerate().map(|(i, (f, on))| {
            let (dir, name) = f.name.rsplit_once('/').map(|(d, n)| (d.to_string(), n.to_string())).unwrap_or((String::new(), f.name.clone()));
            row()
                .id(("folder", i))
                .gap(px(14.))
                .px(px(14.))
                .py(px(9.))
                .rounded(px(8.))
                .cursor_pointer()
                .hover(move |s| s.bg(t.hover))
                .on_click(cx.listener(move |a, _, _, cx| {
                    a.swarm.update(cx, |s, cx| {
                        s.pick(&f.path);
                        cx.notify();
                    })
                }))
                .child(tick(&t, on))
                .child(row().flex_1().min_w_0().gap(px(10.)).child(div().flex_none().text_size(px(15.)).text_color(if on { t.text } else { t.muted }).child(name)).child(small(&t, dir).truncate()))
                .child(small(&t, ago(f.used)).flex_none())
        }))
    }

    /// The projects the Orchestrator suggests, and the button that adds them.
    pub fn cards(&self, with_button: bool, cx: &mut Context<Self>) -> Div {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let (cards, adding) = (s.cards.clone(), s.adding);
        let left = s.left_out();
        let new = cards.iter().filter(|c| !c.off && !c.added).count();
        let list = cards.into_iter().enumerate().map(|(i, c)| {
            panel(&t)
                .id(("card", i))
                .px(px(16.))
                .py(px(13.))
                .when(c.off, |d| d.opacity(0.5))
                .when(!c.added, |d| {
                    d.cursor_pointer().hover(move |s| s.border_color(t.strong)).on_click(cx.listener(move |a, _, _, cx| {
                        a.swarm.update(cx, |s, cx| {
                            s.cards[i].off = !s.cards[i].off;
                            cx.notify();
                        })
                    }))
                })
                .child(
                    row().items_start().gap(px(14.)).child(tick(&t, !c.off).mt(px(2.))).child(
                        col()
                            .flex_1()
                            .min_w_0()
                            .gap(px(3.))
                            .child(div().text_size(px(16.)).line_height(px(23.)).font_weight(FontWeight::BOLD).child(c.name))
                            .when(!c.about.is_empty(), |d| d.child(body(&t, c.about).text_size(px(14.)).line_height(px(20.))))
                            .child(div().text_size(px(12.)).line_height(px(18.)).font_family(MONO).text_color(t.faint).child(c.folders.join("   ")))
                            .when(!c.error.is_empty(), |d| d.child(small(&t, c.error).text_color(t.err))),
                    ),
                )
        });
        let mut all = col().gap(px(10.)).children(list);
        if !left.is_empty() {
            let more = left.len().saturating_sub(8);
            let mut chips = div().flex().flex_wrap().items_center().gap(px(6.)).pt(px(2.)).child(small(&t, "Left out:"));
            for (i, f) in left.into_iter().take(8).enumerate() {
                let name = f.name.rsplit('/').next().unwrap_or(&f.name).to_string();
                chips = chips.child(link(&t, ("left", i), format!("+ {name}")).border_1().border_color(t.line).on_click(cx.listener(move |a, _, _, cx| {
                    a.swarm.update(cx, |s, cx| {
                        s.add_card(&f);
                        cx.notify();
                    })
                })));
            }
            all = all.child(chips.when(more > 0, |d| d.child(small(&t, format!("and {more} more")))));
        }
        if with_button {
            all = all.child(row().pt(px(4.)).child(self.accept(new, adding, cx)));
        }
        all
    }

    fn accept(&self, n: usize, adding: bool, cx: &mut Context<Self>) -> impl IntoElement + use<> {
        let on = n > 0 && !adding;
        let label = if adding { "Adding".to_string() } else { format!("Add {}", count(n, "project")) };
        button(&self.theme, "accept", label, true, on).when(on, |d| d.on_click(cx.listener(|a, _, _, cx| a.swarm.update(cx, |s, cx| s.accept(cx)))))
    }

    fn accept_now(&self, cx: &mut Context<Self>) -> impl IntoElement + use<> {
        let s = self.swarm.read(cx);
        let (n, adding) = (s.cards.iter().filter(|c| !c.off && !c.added).count(), s.adding);
        self.accept(n, adding, cx)
    }

    // Version 1: one question on each page.

    fn steps(&mut self, cx: &mut Context<Self>) -> impl IntoElement + use<> {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let ready = s.is_ready();
        let picks = s.picked.len();
        let found = s.folders.as_ref().map(Vec::len);
        let marks = row().gap(px(6.)).children((0..3).map(|i| div().h(px(4.)).w(px(34.)).rounded_full().bg(if i <= self.step { t.accent } else { t.line })));
        let page = |d: Div| d.size_full().py(px(36.)).gap(px(20.));
        let inner = match self.step {
            0 => page(col())
                .justify_center()
                .child(img(mark()).size(px(56.)))
                .child(col().gap(px(8.)).child(title(&t, "Welcome to Swarm")).child(body(&t, "You talk to one Orchestrator. It gives the work to many agents at once. First it needs an AI to think with. One is enough.")))
                .child(self.connect(cx))
                .children(self.problem(cx))
                .child(row().justify_between().child(marks).child(button(&t, "next", "Continue", true, ready).when(ready, |d| {
                    d.on_click(cx.listener(|a, _, _, cx| {
                        a.step = 1;
                        cx.notify();
                    }))
                }))),
            1 => {
                let about = match found {
                    None => "Looking in your home folder.".to_string(),
                    Some(0) => "There are no repositories in your home folder yet. Say what you want to build, and the Orchestrator starts it.".into(),
                    Some(1) => "There is one repository in your home folder.".into(),
                    Some(n) => format!("There are {n} repositories in your home folder. The ones you used in the last month are ticked."),
                };
                let on = picks > 0 || !self.input.read(cx).is_empty();
                page(col())
                    .child(col().flex_none().gap(px(8.)).child(title(&t, "What are you working on?")).child(body(&t, about)))
                    .child(panel(&t).flex_1().min_h_0().p(px(6.)).child(div().id("found").size_full().overflow_y_scroll().child(self.found(cx))))
                    .child(self.words(cx))
                    .child(small(&t, "The Orchestrator reads what each one is and groups those that belong together. It changes nothing in them."))
                    .child(row().flex_none().gap(px(10.)).child(marks).child(div().flex_1()).child(self.skip(cx)).child(button(&t, "begin", "Continue", true, on).when(on, |d| d.on_click(cx.listener(|a, _, window, cx| a.begin(window, cx))))))
            }
            _ => {
                let s = self.swarm.read(cx);
                let (cards, doing, words, done) = (!s.cards.is_empty(), s.doing(), s.last_words(), s.steps());
                let head = if cards { "Here is how I would set it up" } else if s.running { "Having a look" } else { "Tell me more" };
                let mut middle = col().gap(px(16.));
                if !words.is_empty() {
                    middle = middle.child(prose(&t, &words));
                }
                if doing.is_some() || !cards {
                    middle = middle.children(done.into_iter().map(|l| row().gap(px(10.)).child(div().text_color(t.ok).child("✓")).child(small(&t, l))));
                }
                if let Some(d) = doing {
                    middle = middle.child(working(&t, "doing", d));
                }
                middle = middle.children(self.problem(cx));
                if cards {
                    middle = middle.child(self.cards(false, cx));
                }
                page(col())
                    .child(title(&t, head).flex_none())
                    .child(div().id("setup").flex_1().min_h_0().overflow_y_scroll().child(middle))
                    .child(div().flex_none().child(self.composer(true, cx)))
                    .child(row().flex_none().h(px(38.)).gap(px(10.)).child(marks).child(div().flex_1()).child(self.skip(cx)).when(cards, |d| d.child(self.accept_now(cx))))
            }
        };
        row().size_full().justify_center().px(px(28.)).child(div().w_full().max_w(px(640.)).h_full().child(inner))
    }

    /// The box without a button: the page has its own.
    fn words(&self, cx: &mut Context<Self>) -> Div {
        let t = self.theme;
        div()
            .key_context("Composer")
            .on_action(cx.listener(|a, _: &crate::app::Send, window, cx| a.send(window, cx)))
            .flex_none()
            .px(px(16.))
            .py(px(13.))
            .rounded(px(12.))
            .bg(t.card)
            .border_1()
            .border_color(t.strong)
            .text_size(px(15.))
            .child(self.input.clone())
    }

    // Version 2: everything in the chat.

    fn talk(&mut self, cx: &mut Context<Self>) -> impl IntoElement + use<> {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let (ready, fresh, found) = (s.is_ready(), s.messages.is_empty() && s.sending.is_none(), s.folders.as_ref().map(Vec::len));
        let mut talk = col().w_full().max_w(px(720.)).gap(px(18.)).child(img(mark()).size(px(44.))).child(
            col().gap(px(8.)).child(title(&t, "Hi, I'm your Orchestrator")).child(body(&t, "You tell me what you want done, in any of your projects. I give the work to agents, many at once, and come back when it is finished.")),
        );
        talk = talk.child(if ready { body(&t, "I think with this:") } else { body(&t, "First I need an AI to think with. One is enough.") }).child(self.connect(cx));
        if ready && fresh {
            let some = found.unwrap_or(0) > 0;
            let next = match found {
                None => "I am looking for your repositories.".to_string(),
                Some(0) => "I found no repositories in your home folder. Tell me what you want to build, or where your code is.".into(),
                Some(n) => format!("I found {} in your home folder. Shall I look at the ones you use and suggest how to set them up? Or tell me yourself, below.", if n == 1 { "one repository".into() } else { format!("{n} repositories") }),
            };
            talk = talk.child(body(&t, next).text_color(t.text)).when(some, |d| {
                d.child(row().child(button(&t, "look", "Yes, have a look", true, true).on_click(cx.listener(|a, _, _, cx| a.swarm.update(cx, |s, cx| s.send(LOOK.into(), cx))))))
            });
        }
        talk = talk.child(self.transcript(true, cx));
        col()
            .size_full()
            .child(div().id("talk").flex_1().min_h_0().overflow_y_scroll().track_scroll(&self.scroll).child(row().justify_center().px(px(28.)).py(px(36.)).child(talk)))
            .child(row().flex_none().justify_center().px(px(28.)).pb(px(20.)).child(div().w_full().max_w(px(720.)).child(self.composer(ready, cx))))
    }

    // Version 3: the projects beside the chat.

    fn board(&mut self, cx: &mut Context<Self>) -> impl IntoElement + use<> {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let (ready, cards, fresh, picks, busy) = (s.is_ready(), !s.cards.is_empty(), s.messages.is_empty() && s.sending.is_none(), s.picked.len(), s.running);
        let (head, about) = match (ready, cards) {
            (false, _) => ("Connect an AI", "The Orchestrator and its agents think with it. One is enough."),
            (_, false) => ("Your repositories", "Tick what you work on. The Orchestrator groups what belongs together."),
            _ => ("Your projects", "Turn off what you do not want, or say what to change."),
        };
        let left = match (ready, cards) {
            (false, _) => self.connect(cx),
            (_, false) => self.found(cx),
            _ => self.cards(false, cx),
        };
        let foot = match (ready, cards) {
            (false, _) => None,
            (_, true) => Some(self.accept_now(cx).into_any_element()),
            _ => {
                let on = picks > 0 && !busy;
                Some(button(&t, "begin", format!("Set up {picks} of them"), true, on).when(on, |d| d.on_click(cx.listener(|a, _, window, cx| a.begin(window, cx)))).into_any_element())
            }
        };
        let hello = "I'm your Orchestrator. You tell me what you want done, and I give the work to agents, many at once. Let's set up your projects: tick them on the left, or just tell me how you work, for example which repositories belong together.";
        let talk = col().w_full().gap(px(18.)).child(prose(&t, hello)).child(self.transcript(false, cx));
        row()
            .size_full()
            .items_start()
            .child(
                col()
                    .w(gpui::relative(0.54))
                    .h_full()
                    .px(px(28.))
                    .py(px(28.))
                    .gap(px(18.))
                    .child(col().flex_none().gap(px(4.)).child(title(&t, head).text_size(px(24.))).child(body(&t, about)))
                    .child(div().id("left").flex_1().min_h_0().overflow_y_scroll().child(left))
                    .children(self.problem(cx).filter(|_| fresh))
                    .children(foot.map(|f| row().flex_none().gap(px(10.)).child(f).child(self.skip(cx)))),
            )
            .child(
                col()
                    .flex_1()
                    .min_w_0()
                    .h_full()
                    .bg(t.panel)
                    .border_l_1()
                    .border_color(t.line)
                    .child(div().id("talk").flex_1().min_h_0().overflow_y_scroll().track_scroll(&self.scroll).p(px(24.)).child(talk))
                    .child(div().flex_none().px(px(18.)).pb(px(18.)).child(self.composer(ready, cx))),
            )
    }
}

/// Swarm's mark, which is part of the program.
fn mark() -> std::sync::Arc<gpui::Image> {
    static MARK: std::sync::OnceLock<std::sync::Arc<gpui::Image>> = std::sync::OnceLock::new();
    MARK.get_or_init(|| std::sync::Arc::new(gpui::Image::from_bytes(gpui::ImageFormat::Svg, include_bytes!("../assets/mark.svg").to_vec()))).clone()
}
