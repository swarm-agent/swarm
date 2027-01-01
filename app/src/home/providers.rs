//! The providers of one computer: how each one is, and connecting, changing and removing it. All
//! names and texts of a provider come from Swarm. See providers.rs for what happens.

use gpui::prelude::*;
use gpui::{ClickEvent, ClipboardItem, Context, Div, Entity, Focusable, FontWeight, MouseButton, Window, div, px};

use super::Page;
use crate::app::App;
use crate::chat::working;
use crate::computers::key;
use crate::kit::*;
use crate::permit::sentence;
use crate::providers::{Way, open_page};
use crate::state::{Role, Swarm};
use crate::swarm::{Provider, Use};
use crate::text_input::TextInput;

/// The open form for a key.
pub struct KeyForm {
    /// The computer and the provider.
    of: String,
    pub field: Entity<TextInput>,
    /// Why the last key was not taken. It goes with the form.
    refused: Option<String>,
}

/// How the app keeps that the first message of a sign-in was read.
fn told(s: &Swarm, name: &str) -> String {
    format!("{}/{name}", s.place.server.as_deref().unwrap_or_default())
}

impl App {
    /// All of them. On the first start only those that can think, and once one is ready those that still matter.
    pub fn providers(&self, on: &Entity<Swarm>, first: bool, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = on.read(cx);
        if s.example.is_some() {
            return col().child(small(&t, "This is an example, so nothing is connected."));
        }
        if s.providers.is_empty() {
            return col().when(s.problem.is_empty(), |d| d.child(working(&t, "starting", format!("Looking at what is connected on {}", s.place.computer()))));
        }
        let mut all = s.shown_providers();
        all.retain(|_, p| !first || !p.voice_only);
        let short = first && s.is_ready() && !self.more;
        let n = all.len();
        let list: Vec<_> = all.into_iter().filter(|(_, p)| !short || p.ready || p.connected).collect();
        let more = (short && list.len() < n).then(|| {
            row().ml(px(-8.)).child(link(&t, "more", "Connect another").on_click(cx.listener(|a, _, _, cx| {
                a.more = true;
                cx.notify();
            })))
        });
        let wrong = first && (s.connecting.said.is_some() || self.keying.as_ref().is_some_and(|f| f.refused.is_some()));
        col().gap(px(8.)).child(panel(&t).children(list.into_iter().enumerate().map(|(i, (name, p))| self.provider(on, i, name, p, cx).when(i > 0, |d| d.border_t_1().border_color(t.line))))).children(more).when(wrong, |d| d.child(small(&t, "You can try again, or take another one.").text_center()))
    }

    /// The person was told what it means that they signed in there.
    pub fn knows_use(&mut self, on: &Entity<Swarm>, name: &str, cx: &mut Context<Self>) {
        let told = told(on.read(cx), name);
        self.known.change(|k| {
            if !k.told.contains(&told) {
                k.told.push(told.clone());
            }
        });
        on.update(cx, |s, cx| {
            s.connecting.new = None;
            cx.notify();
        });
    }

    fn provider(&self, on: &Entity<Swarm>, i: usize, name: String, p: Provider, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = on.read(cx);
        let c = &s.connecting;
        let of = key(on, &format!("provider/{name}"));
        let form = self.keying.as_ref().filter(|f| f.of == of);
        let signing = c.signing.as_ref().filter(|x| x.provider == name);
        let asking = c.asking.as_ref() == Some(&name);
        let sure = self.removing.as_ref() == Some(&of);
        let way = p.way();
        let by_key = p.connect == "key";
        let used = !s.signed_out && s.in_use() == name;
        let scroll = self.scroll.clone();

        // How it is, in words that say what to do.
        let who = if p.account.is_empty() { String::new() } else { format!(" as {}", p.account) };
        let state = match (p.ready, p.connected) {
            (true, _) => Some(small(&t, format!("✓ {}{who}", if by_key { "Connected" } else { "Signed in" })).text_color(t.ok)),
            (_, true) => Some(small(&t, if by_key { "There is a key, but it cannot be used now".to_string() } else { format!("Signed in{who}, but it cannot be used yet") }).text_color(t.err).font_weight(FontWeight::BOLD)),
            _ if used => Some(small(&t, "New work cannot begin until this is connected again, or you use another one").text_color(t.err)),
            _ => None,
        };
        // Where a button connects it, nobody has to read what to run. On a server there is none for a command.
        let by_button = matches!(way, Way::Key | Way::Page) || matches!(way, Way::Command(_)) && s.place.server.is_none();
        let problem = (!p.ready && !p.problem.is_empty() && (p.connected || !by_button)).then(|| small(&t, sentence(&p.problem)).text_color(t.muted));
        let said = form.and_then(|f| f.refused.as_ref()).or(c.said.as_ref().filter(|(n, _)| *n == name).map(|(_, why)| why)).map(|why| small(&t, sentence(why)).text_color(t.err));

        // Only somebody on the server can run a program there.
        let there = s.place.server.as_ref().and_then(|host| match &way {
            Way::Command(line) if !p.ready => {
                // Its folder for programs of one user is often not known to a command over ssh.
                let command = format!("ssh -t {host} \x27PATH=~/.local/bin:$PATH {}\x27", line.join(" "));
                Some(self.in_terminal(format!("Sign in on {host}, in a terminal:"), command, cx))
            }
            _ => None,
        });

        let main = match &way {
            _ if p.ready && !used && !p.recommended.is_empty() && !s.signed_out => {
                let (on, name) = (on.clone(), name.clone());
                let fresh = c.fresh.as_ref() == Some(&name);
                Some(button(&t, ("use-this", i), "Use this one", fresh, true).on_click(cx.listener(move |_, _, _, cx| on.update(cx, |s, cx| s.use_provider(&name, cx)))))
            }
            _ if p.ready || asking || signing.is_some() || form.is_some() || there.is_some() => None,
            Way::None => None,
            way => {
                let label = match (&p.fix, way) {
                    (Some(f), _) if !f.label.is_empty() => f.label.clone(),
                    (_, Way::Key) => "Paste a key".into(),
                    _ => format!("Sign in to {}", p.name),
                };
                let (on, name) = (on.clone(), name.clone());
                Some(button(&t, ("connect", i), label, false, true).on_click(cx.listener(move |a, _, window, cx| a.connect(&on, &name, window, cx))))
            }
        };

        // What can be done with one that is connected.
        let calm = !asking && signing.is_none() && form.is_none() && !sure;
        let quiet = calm.then(|| {
            let mut d = row().gap(px(2.));
            if (p.connected && !p.ready) || there.is_some() {
                let on = on.clone();
                d = d.child(link(&t, ("check", i), "Check again").on_click(cx.listener(move |_, _, _, cx| on.update(cx, |s, cx| s.check_providers(cx)))));
            }
            if p.connected && by_key && (p.ready || main.is_none()) {
                let (on, name) = (on.clone(), name.clone());
                d = d.child(link(&t, ("change", i), "Change key").on_click(cx.listener(move |a, _, window, cx| a.ask_key(&on, &name, window, cx))));
            }
            if let Some(u) = p.in_use.as_ref().filter(|u| p.ready && !u.link.is_empty()) {
                let to = u.link.clone();
                d = d.child(link(&t, ("usage", i), u.label.clone()).on_click(move |_, _, cx| open_page(&to, cx)));
            }
            if p.ready && p.connect == "page" {
                let (on, name) = (on.clone(), name.clone());
                d = d.child(link(&t, ("sign-in", i), "Sign in again").on_click(cx.listener(move |_, _, _, cx| on.update(cx, |s, cx| s.sign_in(&name, cx)))));
            }
            if p.connected && (by_key || p.connect == "page") {
                let of = of.clone();
                d = d.child(link(&t, ("remove-provider", i), if by_key { "Remove" } else { "Sign out" }).on_click(cx.listener(move |a, _, _, cx| {
                    (a.removing, a.keying) = (Some(of.clone()), None);
                    cx.notify();
                })));
            }
            d
        });

        let waits = signing.map(|x| {
            let (again, stop) = (x.link.clone(), on.clone());
            row()
                .flex_wrap()
                .gap(px(6.))
                .child(working(&t, "signing", "Finish in your browser. It opens by itself."))
                .when(!again.is_empty(), |d| d.child(link(&t, "again", "Open the page again").on_click(cx.listener(move |_, _, _, cx| open_page(&again, cx)))))
                .child(link(&t, "cancel", "Cancel").on_click(cx.listener(move |_, _, _, cx| stop.update(cx, |s, cx| s.cancel_sign_in(cx)))))
        });
        let told = told(s, &name);
        let new = (c.new.as_ref() == Some(&name) && p.ready && !self.known.told.contains(&told)).then(|| {
            let on = on.clone();
            let (title, about) = match &p.in_use {
                Some(u) if !u.title.is_empty() => (u.title.clone(), u.about.clone()),
                _ => (format!("You are signed in to {}", p.name), "What your agents do with it counts on your own account there.".into()),
            };
            row()
                .gap(px(12.))
                .child(col().flex_1().min_w_0().gap(px(2.)).child(div().text_size(px(15.)).font_weight(FontWeight::BOLD).child(title)).child(small(&t, about).text_color(t.muted)))
                .child(button(&t, "got-it", "Got it", true, true).on_click(cx.listener({
                    let name = name.clone();
                    move |a, _, _, cx| a.knows_use(&on, &name, cx)
                })))
        });
        let ask = sure.then(|| {
            let (on, name) = (on.clone(), name.clone());
            row()
                .gap(px(2.))
                .child(small(&t, format!("Agents on {} cannot use {} then.{}", s.place.computer(), p.name, if used { " New work waits until you use another one." } else { "" })).pr(px(6.)))
                .child(link(&t, "provider-sure", if by_key { "Remove the key" } else { "Sign out" }).text_color(t.err).on_click(cx.listener(move |a, _, _, cx| {
                    a.removing = None;
                    on.update(cx, |s, cx| s.disconnect(&name, cx));
                })))
                .child(link(&t, "provider-keep", "Keep").on_click(cx.listener(|a, _, _, cx| {
                    a.removing = None;
                    cx.notify();
                })))
        });

        let open = form.is_some() || waits.is_some() || said.is_some() || new.is_some() || ask.is_some();
        col()
            .relative()
            .child(self.shown.keep(of.clone(), open, &scroll))
            .px(px(16.))
            .py(px(13.))
            .gap(px(8.))
            .child(
                row()
                    .flex_wrap()
                    .gap_x(px(14.))
                    .gap_y(px(8.))
                    .child(
                        col()
                            .flex_1()
                            .min_w(px(270.))
                            .gap(px(1.))
                            .child(
                                row()
                                    .gap(px(8.))
                                    .child(div().text_size(px(15.)).line_height(px(22.)).font_weight(FontWeight::BOLD).child(p.name.clone()))
                                    .when(used, |d| d.child(div().px(px(7.)).rounded(t.round(6.)).bg(t.pick).text_size(px(12.)).line_height(px(18.)).child("In use"))),
                            )
                            .child(small(&t, p.about.clone()))
                            .children(state)
                            .children(problem),
                    )
                    .when(asking, |d| d.child(working(&t, "asking", format!("Asking {}", p.name)).flex_none()))
                    .when(calm, |d| d.child(row().ml_auto().gap(px(12.)).children(quiet).children(main))),
            )
            .children(waits)
            .children(form.map(|f| self.key_form(on, &name, &p, f, asking, cx)))
            .children(said)
            .children(there)
            .children(new)
            .children(ask)
    }

    /// What has to be said about a provider while it is used, with its link.
    fn use_line(&self, i: usize, u: &Use) -> Div {
        let (t, to) = (self.theme, u.link.clone());
        row().gap(px(2.)).child(small(&t, u.text.clone())).when(!to.is_empty(), |d| d.child(link(&t, ("use", i), u.label.clone()).py(px(0.)).text_color(t.accent).on_click(move |_, _, cx| open_page(&to, cx))))
    }

    /// Below the box to write in: about the model that answers there.
    pub fn using(&self, cx: &Context<Self>) -> Option<Div> {
        let s = self.swarm.read(cx);
        if s.example.is_some() {
            return None;
        }
        let model = s.world().session(&s.open).map_or_else(|| s.agent(Role::Orchestrator).0.model, |x| x.model.clone());
        let u = s.provider_of(&model).filter(|p| p.ready)?.in_use.as_ref()?;
        Some(self.use_line(0, u).justify_center())
    }

    /// On the page usage: all that are ready, on any computer.
    pub fn all_in_use(&self, cx: &Context<Self>) -> Vec<Div> {
        let mut all: Vec<&Use> = self.all.iter().flat_map(|on| on.read(cx).providers.values()).filter(|p| p.ready).filter_map(|p| p.in_use.as_ref()).collect();
        all.sort_by_key(|u| &u.text);
        all.dedup_by_key(|u| &u.text);
        all.into_iter().enumerate().map(|(i, u)| self.use_line(i + 1, u)).collect()
    }

    fn key_form(&self, on: &Entity<Swarm>, name: &str, p: &Provider, form: &KeyForm, asking: bool, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let good = !asking && !form.field.read(cx).text().trim().is_empty();
        let (send, to, enter, to_too) = (on.clone(), name.to_string(), on.clone(), name.to_string());
        let keys = form.field.focus_handle(cx);
        let page = Some(p.key_page.clone()).filter(|l| !l.is_empty()).or_else(|| p.fix.as_ref().map(|f| f.link.clone()).filter(|l| !l.is_empty()));
        col()
            .gap(px(8.))
            .key_context("Composer")
            .on_action(cx.listener(move |a, _: &crate::app::Send, window, cx| a.give_key(&enter, &to_too, window, cx)))
            .on_mouse_down(MouseButton::Left, move |_, window, _| {
                // Else what is around the form takes the keys, and a key pasted after "Get a key" goes into the box for messages.
                window.focus(&keys);
                window.prevent_default();
            })
            .child(row().px(px(10.)).py(px(7.)).rounded(t.round(8.)).bg(t.bg).border_1().border_color(t.strong).overflow_hidden().text_size(px(14.)).child(form.field.clone()))
            .child(small(&t, format!("{} is asked first whether the key works. Then it stays on {}, in a file that only you can read, and is not shown again.", p.name, on.read(cx).place.computer())))
            .child(
                row()
                    .gap(px(8.))
                    .child(button(&t, "give", "Connect", true, good).when(good, |d| d.on_click(cx.listener(move |a, _, window, cx| a.give_key(&send, &to, window, cx)))))
                    .children(page.map(|l| link(&t, "key-page", "Get a key").text_color(t.accent).on_click(cx.listener(move |_, _: &ClickEvent, _, cx| open_page(&l, cx)))))
                    .child(link(&t, "key-not", "Cancel").on_click(cx.listener(|a, _, window, cx| a.close_key(window, cx)))),
            )
    }

    /// Asks for a key, or sends the person to where they sign in. It goes on in the list of
    /// providers, which scrolls there.
    pub fn connect(&mut self, on: &Entity<Swarm>, name: &str, window: &mut Window, cx: &mut Context<Self>) {
        match on.read(cx).providers.get(name).map(Provider::way) {
            Some(Way::Key) => self.ask_key(on, name, window, cx),
            _ => on.update(cx, |s, cx| s.sign_in(name, cx)),
        }
    }

    fn ask_key(&mut self, on: &Entity<Swarm>, name: &str, window: &mut Window, cx: &mut Context<Self>) {
        let colors = self.theme.input();
        let field = cx.new(|cx| TextInput::new("Paste the key here", colors, cx).one_line().secret());
        window.focus(&field.focus_handle(cx));
        (self.keying, self.removing) = (Some(KeyForm { of: key(on, &format!("provider/{name}")), field, refused: None }), None);
        on.update(cx, |s, _| s.connecting.said = None);
        cx.notify();
    }

    /// The field is empty from here on. The form stays open if the key is not taken.
    fn give_key(&mut self, on: &Entity<Swarm>, name: &str, window: &mut Window, cx: &mut Context<Self>) {
        let Some(form) = &mut self.keying else { return };
        if on.read(cx).connecting.asking.is_some() || !on.read(cx).is_up() || form.field.read(cx).text().trim().is_empty() {
            return;
        }
        form.refused = None;
        let (of, field, given) = (form.of.clone(), form.field.clone(), form.field.update(cx, |f, cx| f.take_text(cx)));
        let asked = on.update(cx, |s, cx| s.set_key(name, given.trim().to_string(), cx));
        cx.spawn_in(window, async move |this, cx| {
            let refused = asked.await.unwrap_or_default();
            let _ = this.update_in(cx, |a, window, cx| match &mut a.keying {
                // One that was opened since then is not about this key.
                Some(f) if refused.is_some() && f.field == field => {
                    f.refused = refused;
                    cx.notify();
                }
                Some(f) if refused.is_none() && f.of == of => a.close_key(window, cx),
                _ => {}
            });
        })
        .detach();
    }

    pub fn close_key(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.keying = None;
        self.give_back_keys(window, cx);
    }

    /// A field is gone, and what is typed goes where it went before.
    pub fn give_back_keys(&self, window: &mut Window, cx: &mut Context<Self>) {
        window.focus(&if !self.inside || self.page != Page::Thread { self.focus.clone() } else { self.input.focus_handle(cx) });
        cx.notify();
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
}
