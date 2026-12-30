//! The first start is a conversation: the Orchestrator says hello, connects one
//! provider, looks at the repositories and suggests projects, while the person can say
//! anything.

use gpui::prelude::*;
use gpui::{Context, Div, FontWeight, Window, div, px};

use crate::app::App;
use crate::home::{Menu, TALK};
use crate::kit::*;
use crate::state::Role;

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
        col()
            .size_full()
            .relative()
            .child(top)
            .child(div().id("talk").flex_1().min_h(px(TALK)).overflow_y_scroll().track_scroll(&self.reading.scroll).on_scroll_wheel(cx.listener(|a, _, _, cx| a.turned(cx))).child(row().w(wide).justify_center().px(px(28.)).pb(px(36.)).child(talk)))
            .child(self.foot(window.viewport_size(), cx))
            .children(server)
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

}
