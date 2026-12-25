//! The first start is a conversation: the Orchestrator says hello, connects one
//! provider, looks at the repositories and suggests projects, while the person can say
//! anything.

use gpui::prelude::*;
use gpui::{ClipboardItem, Context, Div, Entity, FontWeight, div, px};

use crate::app::App;
use crate::chat::working;
use crate::home::Menu;
use crate::kit::*;
use crate::state::Swarm;
use crate::swarm::Provider;

const LOOK: &str = "Look at the repositories I use and suggest which to add.";

impl App {
    pub fn onboarding(&mut self, cx: &mut Context<Self>) -> impl IntoElement + use<> {
        let s = self.swarm.read(cx);
        let hint = match (s.is_ready(), s.cards.is_empty()) {
            (false, _) => "Connect a provider first",
            (_, true) => "Say anything, such as: these three belong together",
            _ => "Say what to change, or ask for something",
        };
        self.input.update(cx, |i, _| i.set_placeholder(hint));
        let t = self.theme;
        let s = self.swarm.read(cx);
        let up = s.is_up();
        let (ready, fresh, found) = (s.is_ready(), s.messages.is_empty() && s.sending.is_none(), s.folders.as_ref().map(Vec::len));
        let mut talk = col().w_full().min_w_0().max_w(px(720.)).gap(px(18.)).child(mark(38.)).child(
            col().gap(px(8.)).child(title(&t, "Hi, I'm your Orchestrator")).child(body(&t, "You tell me what you want done, in any of your projects. I give the work to agents, many at once, and come back when it is finished.")),
        );
        talk = talk.child(if ready { body(&t, "I think with this:") } else { body(&t, "First I need an AI to think with. One is enough.") }).child(self.connect(&self.swarm, true, cx));
        if ready {
            talk = talk.child(body(&t, format!("Agents run commands on {}, as you. When one could do harm:", self.swarm.read(cx).place.computer()))).child(self.permissions(&self.swarm, cx));
        }
        if ready && fresh {
            let some = found.unwrap_or(0) > 0;
            let next = match found {
                None => "I am looking for your repositories.".to_string(),
                Some(0) => "I found no repositories in your home folder. Tell me what you want to build, or where your code is.".into(),
                Some(n) => format!("I found {} in your home folder. Shall I look at the ones you use and suggest how to set them up? Or tell me yourself, below.", if n == 1 { "one repository".into() } else { format!("{n} repositories") }),
            };
            talk = talk.child(body(&t, next).text_color(t.text)).when(some, |d| {
                d.child(row().gap(px(10.)).child(button(&t, "look", "Yes, have a look", true, true).on_click(cx.listener(|a, _, _, cx| a.swarm.update(cx, |s, cx| s.send(LOOK.into(), cx))))).child(self.skip("skip", "Skip for now", cx)))
            });
        }
        talk = talk.child(self.transcript(cx));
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
            .child(div().id("talk").flex_1().min_h_0().overflow_y_scroll().track_scroll(&self.reading.scroll).on_scroll_wheel(cx.listener(|a, _, _, cx| a.turned(cx))).child(row().justify_center().px(px(28.)).pb(px(36.)).child(talk)))
            .child(row().flex_none().justify_center().px(px(28.)).pb(px(20.)).child(div().w_full().min_w_0().max_w(px(720.)).child(col().gap(px(10.)).child(self.asks(cx)).children(self.no_way(&self.swarm, cx)).child(self.composer(ready && up, cx)))))
            .children(server)
    }

    /// The providers; `who_too` says which models are recommended, and leaves out those that nobody
    /// needs any more once one is ready: the settings have them all.
    pub fn connect(&self, on: &Entity<Swarm>, who_too: bool, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = on.read(cx);
        if s.providers.is_empty() {
            return col().when(s.problem.is_empty(), |d| d.child(working(&t, "starting", if s.place.server.is_some() { "Looking for a login" } else { "Starting Swarm and looking for a login" })));
        }
        let (out, waiting) = (s.signed_out, s.signing_in);
        let server = s.place.server.as_ref();
        let list: Vec<(String, Provider)> = s.providers.iter().filter(|(_, p)| p.ready || !who_too || !s.is_ready()).map(|(k, p)| (k.clone(), p.clone())).collect();
        col().gap(px(10.)).children(list.into_iter().enumerate().map(|(i, (key, p))| {
            let (ready, on) = (p.ready && !out, on.clone());
            let who = match (p.recommended.get("orchestrator"), p.recommended.get("tasks")) {
                (Some(o), Some(k)) => format!("Orchestrator: {}, {} thinking.  Agents: {}, {} thinking.", s.model_name(&o.model), o.effort, s.model_name(&k.model), k.effort),
                _ => String::new(),
            };
            // Only somebody on the server can sign in there.
            let there = server.zip(p.fix.as_ref()).filter(|(_, f)| !ready && !f.command.is_empty()).map(|(s, f)| {
                // Its folder for programs of one user is often not known to a command over ssh.
                let command = format!("ssh -t {s} \x27PATH=~/.local/bin:$PATH {}\x27", f.command.join(" "));
                self.in_terminal(format!("Sign in on {s}, in a terminal:"), command, cx)
            });
            let by_hand = there.is_some();
            let label = p.fix.as_ref().map_or(format!("Sign in to {}", p.name), |f| f.label.clone());
            panel(&t).p(px(18.)).gap(px(10.)).when(ready, |d| d.border_color(t.ok.opacity(0.5))).child(
                row()
                    .gap(px(16.))
                    .child(col().flex_1().min_w_0().gap(px(2.)).child(div().text_size(px(17.)).font_weight(FontWeight::BOLD).child(p.name.clone())).child(small(&t, p.about.clone())))
                    .map(|d| match (ready, waiting) {
                        (true, _) => d.child(row().gap(px(8.)).text_size(px(14.)).text_color(t.ok).child("✓ Signed in")),
                        _ if by_hand => d,
                        (_, true) => d.child(working(&t, "signing", "Finish in your browser")),
                        _ => d.child(button(&t, ("fix", i), label, true, true).on_click(cx.listener(move |_, _, _, cx| on.update(cx, |s, cx| s.fix(&key, cx))))),
                    }),
            ).children(there).when(ready && who_too && !who.is_empty(), |d| d.child(small(&t, who)))
        }))
    }

    /// Something the person has to run, with a button that copies it.
    fn in_terminal(&self, why: String, command: String, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let line = div().flex_1().min_w_0().font_family(MONO).text_size(px(13.)).line_height(px(19.)).child(command.clone());
        let copy = link(&t, "copy", if self.copied { "Copied" } else { "Copy" }).text_color(t.accent).on_click(cx.listener(move |a, _, _, cx| {
            cx.write_to_clipboard(ClipboardItem::new_string(command.clone()));
            a.copied = true;
            cx.notify();
        }));
        col().gap(px(6.)).child(small(&t, why)).child(row().gap(px(8.)).px(px(10.)).py(px(5.)).rounded(t.round(7.)).bg(t.bg).child(line).child(copy))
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
