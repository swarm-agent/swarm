//! Commands of agents: whether risky ones wait for the person, and those that wait.

use gpui::prelude::*;
use gpui::{Context, Div, Entity, FontWeight, MouseButton, Pixels, div, px};

use crate::app::App;
use crate::computers::key;
use crate::home::Menu;
use crate::kit::*;
use crate::named::PLACE;
use crate::seen::BUTTONS;
use crate::state::Swarm;

/// As many are shown at once; the next ones follow when these are answered.
const SHOWN: usize = 2;

/// Enough of a command to judge it. The agent's own page is one click away.
fn part(command: &str) -> String {
    let lines: Vec<&str> = command.trim().lines().collect();
    let mut s = lines[..lines.len().min(6)].join("\n");
    if s.chars().count() > 500 {
        s = s.chars().take(500).collect();
    }
    if s.len() < command.trim().len() { s + " …" } else { s }
}

pub fn sentence(text: &str) -> String {
    let mut c = text.trim().trim_end_matches('.').chars();
    c.next().map_or(String::new(), |f| f.to_uppercase().chain(c).chain(['.']).collect())
}

impl App {
    /// The choice between Auto and Bypass, in the first start and in the settings.
    pub fn permissions(&self, on: &Entity<Swarm>, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let now = on.read(cx).bypass();
        let one = |id: &'static str, name: &'static str, tag: &'static str, about: &'static str, to: bool| {
            let (swarm, on) = (on.clone(), now == to);
            panel(&t)
                .id(id)
                .flex_1()
                .min_w_0()
                .p(px(16.))
                .gap(px(6.))
                .cursor_pointer()
                .hover(move |s| s.border_color(t.strong))
                .when(on, |d| d.border_color(t.accent))
                .child(row().gap(px(10.)).child(tick(&t, on)).child(div().text_size(px(15.)).font_weight(FontWeight::BOLD).child(name)).child(small(&t, tag)))
                .child(body(&t, about).text_size(px(14.)).line_height(px(20.)))
                .on_click(cx.listener(move |_, _, _, cx| swarm.update(cx, |s, cx| s.set_bypass(to, cx))))
        };
        div()
            .flex()
            .gap(px(10.))
            .child(one("auto", "Auto", "Recommended", "Safe commands just run. A risky one waits for your OK, and the other agents go on.", false))
            .child(one("bypass", "Bypass", "", "Every command just runs. Nothing is checked, and nobody asks you.", true))
    }

    /// The commands that wait for the person, on whatever computer their agents are.
    pub fn asks(&self, width: Pixels, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let all = self.all.asking(cx);
        let inner = width - px(30.);
        // The computer has its place at the buttons: beside them below the reason, or above them where that is too narrow.
        let mixed = self.all.is_mixed(cx);
        let gap = px(8.);
        let beside = inner - ["Don't allow", "Allow"].iter().fold(px(0.), |sum, label| sum + wide_bold(&t, 14.5, label, cx) + px(38.) + gap);
        let above = mixed && beside < px(PLACE);
        let below = if !above { BUTTONS } else if beside >= -gap { BUTTONS + px(25.) } else { BUTTONS * 2. + px(25.) };
        let more = all.len().saturating_sub(SHOWN);
        // Each of these lists opens over what is above the box, or can.
        let covered = self.doing.is_some() || self.picking.is_some() || matches!(self.menu, Menu::Where | Menu::Commands(_));
        col()
            .gap(px(8.))
            .children(all.into_iter().take(SHOWN).enumerate().filter_map(|(i, (on, x))| {
                let a = x.asks.as_ref()?;
                let project = on.read(cx).world().project(&x.project).map(|p| format!("in {} ", p.name)).unwrap_or_default();
                let place = mixed.then(|| self.named(("asks-place", i), on, "Runs on", if above { inner } else { beside }, cx));
                let why = body(&t, sentence(&a.why)).text_size(px(14.)).line_height(px(20.));
                let (there, to) = (on.clone(), x.id.clone());
                let of = format!("{} {} {}", key(on, &x.id), a.call, a.command);
                let answer = |id: &'static str, label: &'static str, main: bool, allow: bool| {
                    let (on, session, call) = (on.clone(), x.id.clone(), a.call.clone());
                    let (sight, down, up) = (self.in_sight.clone(), of.clone(), of.clone());
                    button(&t, (id, i), label, main, true).on_mouse_down(MouseButton::Left, move |_, window, _| sight.press(&down, window)).on_click(cx.listener(move |a, _, window, cx| {
                        if a.in_sight.takes(&up, window) {
                            on.update(cx, |s, cx| s.decide(&session, &call, allow, cx));
                        }
                    }))
                };
                Some(
                    panel(&t)
                        .p(px(14.))
                        .gap(px(8.))
                        .border_color(t.accent)
                        .child(
                            row()
                                .gap(px(8.))
                                .child(div().id(("asks", i)).flex_none().w(wide_bold(&t, 14., &x.name(), cx).min(px(330.)).min(inner * 0.6)).py(px(4.)).text_size(px(14.)).font_weight(FontWeight::BOLD).cursor_pointer().hover(move |s| s.text_color(t.accent)).child(row().child(cut(14., x.name()))).on_click(cx.listener(move |a, _, window, cx| a.open(&there, &to, window, cx))))
                                .child(cut(13., format!("{project}wants to run")).text_color(t.faint)),
                        )
                        .child(
                            col()
                                .relative()
                                .gap(px(8.))
                                .map(|d| {
                                    let command = div().w_full().min_w_0().px(px(10.)).py(px(7.)).rounded(t.round(7.)).bg(t.bg).font_family(MONO).text_size(px(13.)).line_height(px(19.)).child(part(&a.command));
                                    let buttons = row().flex_none().when(above, |d| d.max_w_full().flex_wrap()).gap(gap).child(answer("refuse", "Don't allow", false, false)).child(answer("allow", "Allow", true, true));
                                    match place {
                                        Some(place) if above => d.child(why.w_full()).child(command).child(col().items_start().gap(px(6.)).child(place).child(buttons)),
                                        place => d.child(command).child(row().when(place.is_some(), |d| d.items_end()).gap(gap).child(col().flex_1().min_w_0().child(why.w_full()).children(place)).child(buttons)),
                                    }
                                })
                                .child(self.in_sight.keep(of, below, covered)),
                        ),
                )
            }))
            .when(more > 0, |d| d.child(small(&t, format!("{} after this", if more == 1 { "1 more waits".to_string() } else { format!("{more} more wait") }))))
    }
}
