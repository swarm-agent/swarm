//! In the settings: the MCP servers of one computer, how each is, and the form to connect or change one. See mcp.rs for
//! what happens.

use gpui::prelude::*;
use gpui::{Context, Div, Entity, Focusable, FontWeight, Window, div, px};
use serde_json::{Map, Value, json};

use crate::app::{App, Send};
use crate::chat::working;
use crate::computers::key;
use crate::kit::*;
use crate::mcp::Server;
use crate::permit::sentence;
use crate::providers::open_page;
use crate::state::Swarm;
use crate::text_input::TextInput;

#[derive(Default)]
pub struct McpPage {
    form: Option<ServerForm>,
    /// The computer and the server whose tools are shown.
    tools: Option<String>,
}

/// The open form. What was typed is nowhere but in its fields, and goes with it.
struct ServerForm {
    on: Entity<Swarm>,
    /// None for a new one.
    id: Option<String>,
    /// It asks for nothing but keys, because the server wants another one.
    only_keys: bool,
    by_address: bool,
    name: Entity<TextInput>,
    command: Entity<TextInput>,
    address: Entity<TextInput>,
    keys: Vec<KeyRow>,
    /// The names of keys that Swarm has and is to forget.
    gone: Vec<String>,
    waits: bool,
    refused: String,
}

/// A variable or a header.
struct KeyRow {
    /// Swarm has it, under this name. An empty value leaves it as it is.
    had: Option<String>,
    name: Entity<TextInput>,
    value: Entity<TextInput>,
}

/// An example for the name of a key.
fn example(by_address: bool) -> &'static str {
    if by_address { "Authorization" } else { "API_KEY" }
}

impl ServerForm {
    fn fields(&self) -> impl Iterator<Item = &Entity<TextInput>> {
        [&self.name, &self.command, &self.address].into_iter().chain(self.keys.iter().flat_map(|k| [&k.name, &k.value]))
    }

    /// What Swarm is to be told, or what is wrong that it could not see.
    fn says(&self, cx: &Context<App>) -> Result<Value, String> {
        let text = |f: &Entity<TextInput>| f.read(cx).text().trim().to_string();
        let mut set = Map::new();
        let mut names: Vec<String> = vec![];
        for k in &self.keys {
            let (name, value) = (k.had.clone().unwrap_or_else(|| text(&k.name)), text(&k.value));
            if name.is_empty() && value.is_empty() {
                continue;
            }
            if names.iter().any(|n| *n == name || self.by_address && n.eq_ignore_ascii_case(&name)) {
                return Err(format!("{name} is there twice"));
            }
            names.push(name.clone());
            if k.had.is_none() || !value.is_empty() {
                set.insert(name, value.into());
            }
        }
        let mut all = json!({});
        if !self.only_keys {
            all["name"] = text(&self.name).into();
            let (what, field) = if self.by_address { ("address", &self.address) } else { ("command", &self.command) };
            all[what] = text(field).into();
        }
        let keys = if self.by_address { "headers" } else { "variables" };
        if self.id.is_some() {
            (all[format!("set_{keys}")], all[format!("remove_{keys}")]) = (set.into(), json!(self.gone));
        } else {
            all[keys] = set.into();
        }
        Ok(all)
    }

    /// Nothing is there to save yet.
    fn is_empty(&self, cx: &Context<App>) -> bool {
        self.only_keys && self.gone.is_empty() && self.keys.iter().all(|k| k.value.read(cx).is_empty())
    }
}

impl McpPage {
    pub fn on(&self, t: Theme, cx: &mut Context<App>) {
        for field in self.form.iter().flat_map(ServerForm::fields) {
            field.update(cx, |f, _| f.set_colors(t.input()));
        }
    }
}

impl App {
    pub fn mcp_servers(&self, on: &Entity<Swarm>, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let list = match &on.read(cx).mcp.known {
            Some(Ok(Some(list))) => list,
            Some(Ok(None)) => return col().child(small(&t, format!("Swarm on {} is too old for this. It needs a newer one.", self.all.there(on, cx)))),
            Some(Err(why)) => return col().child(small(&t, sentence(why)).text_color(t.err)),
            None => return col().child(working(&t, "mcp-list", "Looking")),
        };
        let form = self.mcp.form.as_ref().filter(|f| f.on == *on && f.id.is_none());
        let (add, of) = (on.clone(), key(on, "mcp/new"));
        let below = match form {
            Some(f) => panel(&t).relative().child(self.shown.keep(of, true, self.scrolls())).px(px(16.)).py(px(13.)).child(self.server_form(f, cx)),
            None => row().relative().child(self.shown.keep(of, false, self.scrolls())).ml(px(-8.)).child(link(&t, "mcp-add", if list.is_empty() { "Connect a server" } else { "Connect another" }).on_click(cx.listener(move |a, _, window, cx| a.ask_server_form(&add, None, false, window, cx)))),
        };
        col()
            .gap(px(8.))
            .child(panel(&t).when(list.is_empty(), |d| d.child(small(&t, "None yet.").p(px(16.)))).children(list.iter().enumerate().map(|(i, x)| self.mcp_server(on, i, x, cx).when(i > 0, |d| d.border_t_1().border_color(t.line)))))
            .child(below)
    }

    fn mcp_server(&self, on: &Entity<Swarm>, i: usize, x: &Server, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let of = key(on, &format!("mcp/{}", x.id));
        let form = self.mcp.form.as_ref().filter(|f| f.on == *on && f.id.as_ref() == Some(&x.id));
        let sure = self.removing.as_ref() == Some(&of);
        let listed = self.mcp.tools.as_ref() == Some(&of);
        let problem = on.read(cx).mcp.problem.as_ref().filter(|(id, _)| *id == x.id).map(|(_, why)| small(&t, sentence(why)).text_color(t.err));

        let state = match x.state.as_str() {
            "off" => small(&t, "Off"),
            "starting" => row().gap(px(8.)).child(busy(&t, ("mcp-starts", i))).child(small(&t, "Starting. This can take a minute.").text_color(t.muted)),
            "works" => small(&t, format!("✓ Works, with {}", count(x.tools.len(), "tool"))).text_color(t.ok),
            _ => small(&t, x.why.clone()).text_color(t.err),
        };
        // A server that is wrong now keeps the tools that it had.
        let tools = (!x.tools.is_empty() || x.left_out > 0).then(|| {
            let of = of.clone();
            row().ml(px(-8.)).child(link(&t, ("mcp-tools", i), if listed { "Hide the tools" } else { "Show the tools" }).on_click(cx.listener(move |a, _, _, cx| {
                a.mcp.tools = (!listed).then(|| of.clone());
                cx.notify();
            })))
        });
        let names = listed.then(|| {
            col()
                .gap(px(4.))
                .child(div().flex().flex_wrap().gap_x(px(14.)).gap_y(px(2.)).children(x.tools.iter().map(|tool| small(&t, tool.name.clone()).max_w_full().font_family(MONO).text_color(t.muted))))
                .when(x.left_out > 0, |d| d.child(small(&t, format!("Swarm cannot use {} of this server.", count(x.left_out, if x.tools.is_empty() { "tool" } else { "more tool" })))))
        });

        let act = |id: &'static str, label: &'static str, what: fn(&mut Swarm, &str, &mut Context<Swarm>)| {
            let (on, x) = (on.clone(), x.id.clone());
            link(&t, (id, i), label).on_click(cx.listener(move |_, _, _, cx| on.update(cx, |s, cx| what(s, &x, cx))))
        };
        let opens = |id: &'static str, label: &'static str, only_keys: bool| {
            let (on, x) = (on.clone(), x.clone());
            link(&t, (id, i), label).on_click(cx.listener(move |a, _, window, cx| a.ask_server_form(&on, Some(&x), only_keys, window, cx)))
        };
        let wrong = x.state == "wrong";
        let signing = on.read(cx).mcp.signing.as_ref().filter(|s| s.id == x.id);
        let waits = signing.map(|s| {
            let (again, host) = (s.link.clone(), s.host());
            let text = if host.is_empty() { "Asking for the page to sign in on".to_string() } else { format!("Finish in your browser, on {host}. It opens by itself.") };
            row()
                .flex_wrap()
                .gap(px(6.))
                .child(working(&t, "mcp-signing", text))
                .when(!again.is_empty(), |d| d.child(link(&t, "mcp-page", "Open the page again").on_click(cx.listener(move |_, _, _, cx| open_page(&again, cx)))))
                .child(act("mcp-signing-not", "Cancel", |s, _, cx| s.cancel_mcp_sign_in(cx)))
        });
        // The one thing to do is a button of its own, and not one of many links.
        let sign_in = (wrong && x.sign_in && signing.is_none() && form.is_none() && !sure).then(|| {
            let (on, id) = (on.clone(), x.id.clone());
            row().pt(px(4.)).child(button(&t, ("mcp-sign-in", i), "Sign in with the browser", true, true).on_click(cx.listener(move |_, _, _, cx| on.update(cx, |s, cx| s.sign_in_mcp(&id, cx)))))
        });
        let quiet = (form.is_none() && !sure && signing.is_none()).then(|| {
            let of = of.clone();
            row()
                .ml_auto()
                .gap(px(2.))
                .when(wrong && x.wants_key, |d| d.child(opens("mcp-key", "Enter a key", true).when(!x.sign_in, |l| l.text_color(t.accent))))
                .when(!wrong && x.on && x.signed_in, |d| d.child(act("mcp-again", "Sign in again", |s, id, cx| s.sign_in_mcp(id, cx))))
                .when(wrong, |d| d.child(act("mcp-try", "Try again", |s, id, cx| s.try_mcp(id, cx)).text_color(t.accent)))
                .child(if x.on { act("mcp-off", "Turn off", |s, id, cx| s.turn_mcp(id, false, cx)) } else { act("mcp-on", "Turn on", |s, id, cx| s.turn_mcp(id, true, cx)) })
                .child(opens("mcp-change", "Change", false))
                .child(link(&t, ("mcp-remove", i), "Remove").on_click(cx.listener(move |a, _, _, cx| {
                    a.removing = Some(of.clone());
                    cx.notify();
                })))
        });
        let ask = sure.then(|| {
            let (on, id) = (on.clone(), x.id.clone());
            row()
                .ml_auto()
                .gap(px(2.))
                .child(small(&t, if x.signed_in { "Its keys and the sign-in go too." } else { "Its keys go too." }).pr(px(6.)))
                .child(link(&t, ("mcp-sure", i), "Remove it").text_color(t.err).on_click(cx.listener(move |a, _, _, cx| {
                    a.removing = None;
                    on.update(cx, |s, cx| s.remove_mcp(&id, cx));
                })))
                .child(link(&t, ("mcp-keep", i), "Keep").on_click(cx.listener(|a, _, _, cx| {
                    a.removing = None;
                    cx.notify();
                })))
        });
        let what = if x.address.is_empty() { &x.command } else { &x.address };
        col()
            .relative()
            .child(self.shown.keep(of, form.is_some() || listed || problem.is_some(), self.scrolls()))
            .px(px(16.))
            .py(px(12.))
            .gap(px(4.))
            .child(row().flex_wrap().gap_x(px(12.)).child(div().flex_1().min_w(px(200.)).text_size(px(15.)).line_height(px(22.)).font_weight(FontWeight::BOLD).child(x.name.clone())).children(quiet).children(ask))
            .child(small(&t, what.clone()).text_size(px(12.)).font_family(MONO))
            .child(state)
            .children(sign_in)
            .children(waits)
            .children(problem)
            .children(tools)
            .children(names)
            .children(form.map(|f| self.server_form(f, cx).pt(px(8.))))
    }

    fn server_form(&self, f: &ServerForm, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let place = f.on.read(cx).place.computer();
        let field = |f: &Entity<TextInput>| row().px(px(10.)).py(px(6.)).rounded(t.round(8.)).bg(t.bg).border_1().border_color(t.frame).overflow_hidden().text_size(px(14.)).child(f.clone());
        let named = |about: String, f: &Entity<TextInput>| col().gap(px(3.)).child(small(&t, about)).child(field(f));
        let sorts = f.id.is_none().then(|| {
            row().flex_wrap().gap(px(6.)).children([(format!("A program on {place}"), false), ("An address".into(), true)].map(|(name, to)| {
                self.choice(("mcp-sort", to as usize), name, f.by_address == to).on_click(cx.listener(move |a, _, _, cx| {
                    let Some(f) = &mut a.mcp.form else { return };
                    f.by_address = to;
                    f.keys.iter().for_each(|k| k.name.update(cx, |n, _| n.set_placeholder(example(to))));
                    cx.notify();
                }))
            }))
        });
        let what = if f.by_address { named("Its address".into(), &f.address) } else { named("The command that starts it".into(), &f.command) };
        let keys = f.keys.iter().enumerate().map(|(i, k)| {
            let name = match &k.had {
                Some(name) => small(&t, name.clone()).font_family(MONO).text_color(t.muted),
                None => field(&k.name),
            };
            row().gap(px(8.)).child(name.flex_none().w(px(180.))).child(field(&k.value).flex_1().min_w_0()).child(link(&t, ("mcp-key-gone", i), "Remove").on_click(cx.listener(move |a, _, _, cx| {
                let Some(f) = a.mcp.form.as_mut().filter(|f| i < f.keys.len()) else { return };
                let gone = f.keys.remove(i).had;
                f.gone.extend(gone);
                cx.notify();
            })))
        });
        let good = !f.waits && !f.is_empty(cx);
        col()
            .gap(px(10.))
            .key_context("Composer")
            .on_action(cx.listener(|a, _: &Send, window, cx| a.save_server(window, cx)))
            .when(!f.only_keys, |d| d.child(named("Name".into(), &f.name)).children(sorts).child(what))
            .child(
                col()
                    .gap(px(6.))
                    .child(small(&t, format!("Keys, if it needs any: each is a {}, with a name and a value. The values stay on {place}, in a file that only you can read, and are not shown again.{}", if f.by_address { "header" } else { "variable" }, if f.by_address && !f.only_keys { " If the server wants you to sign in with the browser, leave them out and connect: a button for that comes then." } else { "" })))
                    .children(keys)
                    .child(row().ml(px(-8.)).child(link(&t, "mcp-key-add", "Add a key").on_click(cx.listener(|a, _, window, cx| a.add_key_row(window, cx))))),
            )
            .when(!f.refused.is_empty(), |d| d.child(small(&t, sentence(&f.refused)).text_color(t.err)))
            .child(
                row()
                    .gap(px(8.))
                    .child(button(&t, "mcp-save", if f.id.is_none() { "Connect" } else { "Save" }, true, good).when(good, |d| d.on_click(cx.listener(|a, _, window, cx| a.save_server(window, cx)))))
                    .child(link(&t, "mcp-not", "Cancel").on_click(cx.listener(|a, _, window, cx| a.close_server(window, cx)))),
            )
    }

    fn key_row(&self, had: Option<&String>, by_address: bool, cx: &mut Context<Self>) -> KeyRow {
        let colors = self.theme.input();
        let hint = if had.is_some() { "Saved. Enter another value to replace it" } else { "Value" };
        KeyRow { had: had.cloned(), name: cx.new(|cx| TextInput::new(example(by_address), colors, cx).one_line()), value: cx.new(|cx| TextInput::new(hint, colors, cx).one_line().secret()) }
    }

    fn add_key_row(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let Some(by_address) = self.mcp.form.as_ref().map(|f| f.by_address) else { return };
        let k = self.key_row(None, by_address, cx);
        window.focus(&k.name.focus_handle(cx));
        if let Some(f) = &mut self.mcp.form {
            f.keys.push(k);
        }
        cx.notify();
    }

    /// For a new one, or to change this one.
    fn ask_server_form(&mut self, on: &Entity<Swarm>, x: Option<&Server>, only_keys: bool, window: &mut Window, cx: &mut Context<Self>) {
        let colors = self.theme.input();
        let old = x.cloned().unwrap_or_default();
        let by_address = !old.address.is_empty();
        let mut keys: Vec<_> = old.variables.iter().chain(&old.headers).map(|name| self.key_row(Some(name), by_address, cx)).collect();
        if only_keys && keys.is_empty() {
            let k = self.key_row(None, by_address, cx);
            k.name.update(cx, |f, cx| f.set_text(example(by_address), cx));
            keys.push(k);
        }
        let mut field = |hint: &'static str, text: String| {
            cx.new(|cx| {
                let mut f = TextInput::new(hint, colors, cx).one_line();
                f.set_text(text, cx);
                f
            })
        };
        let (name, command, address) = (field("Notes", old.name), field("npx -y some-server ~/notes", old.command), field("https://example.com/mcp", old.address));
        window.focus(&if only_keys { &keys[0].value } else { &name }.focus_handle(cx));
        self.mcp.form = Some(ServerForm { on: on.clone(), id: x.map(|x| x.id.clone()), only_keys, by_address, name, command, address, keys, gone: vec![], waits: false, refused: String::new() });
        (self.keying, self.removing) = (None, None);
        cx.notify();
    }

    pub fn is_connecting(&self) -> bool {
        self.mcp.form.is_some()
    }

    pub fn close_server(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.mcp.form = None;
        self.give_back_keys(window, cx);
    }

    /// The form stays as it is if Swarm says no, with what it says.
    fn save_server(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let Some(f) = self.mcp.form.as_ref().filter(|f| !f.waits && !f.is_empty(cx)) else { return };
        let (says, on, id, name) = (f.says(cx), f.on.clone(), f.id.clone(), f.name.clone());
        let asked = says.map(|what| on.update(cx, |s, cx| s.save_mcp(id.as_deref(), what, cx)));
        let Some(f) = &mut self.mcp.form else { return };
        (f.waits, f.refused) = (asked.is_ok(), asked.as_ref().err().cloned().unwrap_or_default());
        cx.notify();
        let Ok(asked) = asked else { return };
        cx.spawn_in(window, async move |this, cx| {
            asked.await;
            let _ = this.update_in(cx, |a, window, cx| {
                // It can be another one by now.
                let Some(f) = a.mcp.form.as_mut().filter(|f| f.name == name) else { return };
                (f.waits, f.refused) = (false, on.read(cx).mcp.refused.clone());
                if f.refused.is_empty() {
                    a.close_server(window, cx);
                }
                cx.notify();
            });
        })
        .detach();
    }
}
