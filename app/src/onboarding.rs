//! The first start is a conversation: the Orchestrator says hello, connects one
//! provider, looks at the repositories and suggests projects, while the person can say
//! anything. After the projects, or without them, its last step is the companion.

use gpui::prelude::*;
use gpui::{Context, Div, Focusable, FontWeight, Window, div, px};

use crate::app::App;
use crate::companion::NAMED;
use crate::home::{Fields, Menu, Page, TALK};
use crate::kit::*;
use crate::state::Role;
use crate::world::UNNAMED;

const LOOK: &str = "Look at the repositories I use and suggest which to add.";

impl App {
    pub fn onboarding(&mut self, window: &Window, cx: &mut Context<Self>) -> impl IntoElement + use<> {
        let s = self.swarm.read(cx);
        let hint = match (s.is_ready(), s.cards.is_empty()) {
            (false, _) => "Connect a provider first",
            (_, true) => "Say anything, such as: these three belong together",
            _ => "Say what to change, or ask for something",
        };
        self.input.update(cx, |i, _| i.set_placeholder(hint));
        let t = self.theme;
        let s = self.swarm.read(cx);
        let (ready, fresh, found) = (s.is_ready(), s.messages.is_empty() && s.sending.is_none(), s.folders.as_ref().map(Vec::len));
        let wide = window.viewport_size().width;
        // In numbers: with only a most, GPUI takes the height of the text for another width, and the end is cut off.
        let mut talk = col().flex_none().w((wide - px(56.)).min(px(720.))).gap(px(18.)).child(mark(&t, 38.)).child(
            col().gap(px(8.)).child(title(&t, "Hi, I'm your Orchestrator")).child(body(&t, "You tell me what you want done, in any of your projects. I give the work to agents, many at once, and come back when it is finished.")),
        );
        // Once one is connected, that it worked and what to click next are in sight together.
        // The form for a key closes a little later, and the page is lower then.
        let done = ready && fresh && found.is_some() && !self.more && self.keying.is_none();
        let mut part = col().relative().gap(px(18.)).child(self.shown.keep("first".into(), done, &self.reading.scroll));
        part = part.child(if ready { body(&t, "I think with this:") } else { body(&t, if s.agent(Role::Orchestrator).0.model.is_empty() { "First I need an AI to think with. One is enough.".into() } else { s.needs() }) }).child(self.providers(&self.swarm, true, cx));
        if ready {
            part = part.child(body(&t, format!("Agents run commands on {}, as you. When one could do harm:", self.swarm.read(cx).place.computer()))).child(self.permissions(&self.swarm, cx));
        }
        if ready && fresh {
            let some = found.unwrap_or(0) > 0;
            let next = match found {
                None => "I am looking for your repositories.".to_string(),
                Some(0) => "I found no repositories in your home folder. Tell me what you want to build, or where your code is.".into(),
                Some(n) => format!("I found {} in your home folder. Shall I look at the ones you use and suggest how to set them up? Or tell me yourself, below.", if n == 1 { "one repository".into() } else { format!("{n} repositories") }),
            };
            part = part.child(body(&t, next).text_color(t.text)).when(some, |d| {
                d.child(row().gap(px(10.)).child(button(&t, "look", "Yes, have a look", true, true).on_click(cx.listener(|a, _, _, cx| a.swarm.update(cx, |s, cx| s.send(LOOK.into(), Default::default(), cx))))).child(self.skip("skip", "Skip for now", cx)))
            });
        }
        talk = talk.child(part).child(self.transcript(cx));
        // Who has a server is not new, and goes straight on.
        let server = match &self.menu {
            Menu::Add(name) => Some(panel(&t).absolute().top(px(46.)).right(px(12.)).w(px(320.)).p(px(14.)).border_color(t.strong).occlude().child(self.add_box(name, cx))),
            _ => None,
        };
        let add = link(&t, "add", "Add a server").on_click(cx.listener(|a, _, window, cx| a.ask_server(window, cx)));
        let top = row().flex_none().px(px(12.)).pt(px(12.)).child(self.name()).child(div().flex_1()).when(!self.trial, |d| d.child(add)).child(self.skip("leave", "Skip for now", cx));
        let all = col()
            .size_full()
            .relative()
            .child(top)
            .child(div().id("talk").flex_1().min_h(px(TALK)).overflow_y_scroll().track_scroll(&self.reading.scroll).on_scroll_wheel(cx.listener(|a, _, _, cx| a.turned(cx))).child(row().w(wide).justify_center().px(px(28.)).pb(px(36.)).child(talk)))
            .child(self.foot(window.viewport_size(), cx))
            .children(server);
        self.takes_drops(all, cx)
    }

    /// The projects the Orchestrator suggests, and the button that adds them.
    pub fn cards(&self, cx: &Context<Self>) -> Div {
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
                chips = chips.child(chip(&t, ("left", i), format!("+ {name}")).on_click(cx.listener(move |a, _, _, cx| {
                    a.swarm.update(cx, |s, cx| {
                        s.add_card(&f);
                        cx.notify();
                    })
                })));
            }
            all = all.child(chips.when(more > 0, |d| d.child(small(&t, format!("and {more} more")))));
        }
        // What cannot be added keeps nobody here.
        let failed = s.cards.iter().any(|c| !c.off && !c.added && !c.error.is_empty());
        all.child(row().pt(px(4.)).gap(px(10.)).child(self.accept(new, adding, cx)).when(failed, |d| d.child(self.skip("without", "Go on without these", cx))))
    }

    fn accept(&self, n: usize, adding: bool, cx: &Context<Self>) -> impl IntoElement + use<> {
        let on = n > 0 && !adding;
        let label = if adding { "Adding".to_string() } else { format!("Add {}", count(n, "project")) };
        button(&self.theme, "accept", label, true, on).when(on, |d| d.on_click(cx.listener(|a, _, _, cx| a.swarm.update(cx, |s, cx| s.accept(cx)))))
    }

    /// Somebody begins with an empty Swarm. That is kept, because later nothing tells them from who has used it for long.
    pub fn sees_new(&mut self, cx: &mut Context<Self>) {
        let s = self.all.here().read(cx);
        let w = s.world();
        let empty = w.projects.is_empty() && w.companion_name() == UNNAMED && s.designs.as_ref().is_some_and(|d| d.worn.is_none());
        if self.known.companion_step.is_none() && empty && s.is_untouched() {
            self.known.change(|k| k.companion_step = Some(true));
        }
    }

    /// The projects are there, or the person goes on without. Who is new makes their companion now.
    pub fn set_up(&mut self, cx: &mut Context<Self>) {
        if self.making {
            return;
        }
        if self.known.companion_step != Some(true) || !self.all.servers().is_empty() || !self.all.here().read(cx).is_untouched() {
            return self.enter(cx);
        }
        self.making = true;
        (self.keying, self.picking, self.menu) = (None, None, Menu::Closed);
        self.left_talk(Page::Character, cx);
        self.character.fields = Some(Fields::new(self.theme, cx));
        self.fill_name(cx);
        cx.notify();
    }

    /// What stands in the field for the name until the person writes another one: the character has one already.
    pub fn name_to_be(&self, cx: &gpui::App) -> String {
        let name = self.character_on(cx).read(cx).world().companion_name();
        match () {
            _ if !self.known.named.is_empty() => self.known.named.clone(),
            _ if name != UNNAMED => name,
            _ => self.character_now().map_or(name, |d| d.name.chars().take(NAMED).collect()),
        }
    }

    /// The person wrote a name and went on to something else.
    pub fn keep_chosen_name(&mut self, cx: &mut Context<Self>) {
        if let Some((name, true)) = self.character.fields.as_ref().map(|f| f.called(cx)) {
            self.call_it(name, cx);
        }
        self.leave_name(cx);
    }

    fn call_it(&mut self, name: String, cx: &mut Context<Self>) {
        self.known.change(|k| k.named = name.clone());
        self.send_name(cx);
    }

    /// With what is chosen now, into its conversation.
    pub fn take_companion(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let name = self.character.fields.as_ref().map_or_else(|| self.name_to_be(cx), |f| f.called(cx).0);
        if name != self.all.here().read(cx).world().companion_name() {
            self.call_it(name.clone(), cx);
        }
        self.settled(cx);
        self.open_companion(window, cx);
        self.moved_itself(format!("Swarm is set up, and this is your conversation with {name}."), cx);
    }

    /// The last step of the first start. What can be chosen is that of the settings, in home/character.rs.
    pub fn companion_step(&self, window: &Window, cx: &Context<Self>) -> impl IntoElement + use<> {
        let t = self.theme;
        let place = window.viewport_size();
        let all = (f32::from(place.width) - 56.).min(780.);
        let side = (all * 0.32).clamp(190., 250.);
        let large = side.min(f32::from(place.height) - 420.).max(130.);
        let can = self.can_change_character(cx);
        let name = self.character.fields.as_ref().map_or(String::new(), |f| f.called(cx).0);
        let left = col()
            .flex_none()
            .w(px(side))
            .items_center()
            .gap(px(10.))
            .child(div().flex_none().size(px(large)).child(self.character.stage.clone()))
            .child(small(&t, "Its name"))
            .child(self.character_name(side, true, cx))
            // Its line is there before it says something, so that nothing moves then.
            .child(div().w(px(side)).min_h(px(19.)).children(self.character_says()));
        // In numbers, so that the rows of the gallery are as high as they are.
        let right = div().flex_none().w(px((all - side - 36.).min(490.))).when(!can, |d| d.opacity(0.5)).child(self.ready_ones(cx));
        let page = col()
            .w(px(all))
            .gap(px(26.))
            .child(
                col()
                    .items_center()
                    .gap(px(8.))
                    .child(title(&t, "Make your companion"))
                    .child(body(&t, "It is who you talk to about all of your projects: it starts the work, keeps an eye on it, and tells you when something needs you.").w(px(all.min(560.))).text_center()),
            )
            .child(row().items_start().justify_center().gap(px(36.)).child(left).child(right));
        let go = button(&t, "take-companion", format!("Go on with {name}"), true, true).on_click(cx.listener(|a, _, window, cx| a.take_companion(window, cx)));
        let skip = link(&t, "skip-companion", "Skip for now").on_click(cx.listener(|a, _, window, cx| {
            a.enter(cx);
            window.focus(&a.input.focus_handle(cx));
        }));
        col()
            .size_full()
            .child(row().flex_none().px(px(12.)).pt(px(12.)).child(self.name()))
            .child(div().id("companion-step").flex_1().min_h_0().overflow_y_scroll().track_scroll(&self.scroll).flex().flex_col().child(col().flex_none().w(place.width).my_auto().items_center().py(px(16.)).child(page)))
            .child(
                col()
                    .flex_none()
                    .items_center()
                    .gap(px(10.))
                    .px(px(28.))
                    .py(px(16.))
                    .children(self.no_way(self.all.here(), cx).map(|d| d.w(px(all.min(560.)))))
                    .child(row().gap(px(10.)).child(go).child(skip)),
            )
    }
}
