//! Auto or Bypass at the box to write in: a button beside the model, and what each of them means before one is chosen.

use gpui::prelude::*;
use gpui::{Context, Corner, Div, FontWeight, Pixels, SharedString, Stateful, anchored, deferred, div, point, px};

use super::Menu;
use super::models::BELOW;
use super::parts::Tip;
use crate::app::App;
use crate::kit::*;
use crate::permit::AUTO;

impl App {
    /// Says which one is on, on the computer of the open thread. None while Swarm there has not said it yet.
    pub fn bypass_button(&self, cx: &Context<Self>) -> Option<Stateful<Div>> {
        let t = self.theme;
        let on = self.swarm.clone();
        let s = on.read(cx);
        if !s.loaded {
            return None;
        }
        let (free, up) = (s.bypass(), s.is_up());
        let open = self.menu == Menu::Commands(on.clone());
        let there = self.all.there(&on, cx);
        let tip: Vec<SharedString> = vec![
            if free { "Bypass: commands run unchecked".into() } else { "Auto: risky commands wait for you".into() },
            if up { format!("For all of Swarm on {there}. Click to change.") } else { format!("It cannot be changed while {there} does not answer.") }.into(),
        ];
        Some(
            row()
                .id("commands")
                .flex_none()
                .px(px(7.))
                .h(px(32.))
                .gap(px(5.))
                .rounded(t.round(6.))
                .text_size(px(13.))
                .map(|d| match free {
                    true => d.bg(t.err.opacity(0.13)).text_color(t.err).font_weight(FontWeight::BOLD).child("Bypass"),
                    false => d.when(open, |d| d.bg(t.pick)).child("Auto"),
                })
                .child(div().when(!free, |d| d.text_color(t.faint)).child(if open { "▴" } else { "▾" }))
                .tooltip(move |_, cx| cx.new(|_| Tip(t, tip.clone())).into())
                .map(|d| match up {
                    false => d.opacity(0.45),
                    true => d.cursor_pointer().hover(move |s| s.bg(if free { t.err.opacity(0.25) } else { t.hover })),
                })
                // While it is open, a click anywhere closes it.
                .when(up && !open, |d| {
                    d.on_click(cx.listener(move |a, _, _, cx| {
                        (a.picking, a.menu) = (None, Menu::Commands(on.clone()));
                        cx.notify();
                    }))
                }),
        )
    }

    /// Floats from the top edge of the box, as the list of models does.
    pub fn bypass_popup(&self, width: Pixels, height: Pixels, cx: &Context<Self>) -> Option<Div> {
        let s = self.swarm.read(cx);
        if self.menu != Menu::Commands(self.swarm.clone()) || !s.is_up() {
            return None;
        }
        let t = self.theme;
        let now = s.bypass();
        let runs = match s.world().asking().len() {
            0 => "Whatever waits for your OK then runs at once.".to_string(),
            1 => "What waits for your OK now runs at once: 1 command or call.".to_string(),
            n => format!("All that waits for your OK now runs at once: {n} commands or calls."),
        };
        let one = |id: &'static str, name: &'static str, tag: &'static str, about: Vec<String>, to: bool| {
            let on = self.swarm.clone();
            col()
                .id(id)
                .flex_none()
                .p(px(12.))
                .gap(px(4.))
                .rounded(t.round(8.))
                .border_1()
                .border_color(if now == to { t.accent } else { t.line })
                .cursor_pointer()
                .hover(move |s| s.bg(t.hover))
                .child(row().gap(px(10.)).child(tick(&t, now == to)).child(div().text_size(px(15.)).font_weight(FontWeight::BOLD).child(name)).child(small(&t, tag)))
                .children(about.into_iter().map(|l| body(&t, l).text_size(px(14.)).line_height(px(20.))))
                .on_click(cx.listener(move |a, _, window, cx| {
                    if now != to {
                        on.update(cx, |s, cx| s.set_bypass(to, cx));
                    }
                    a.close_menu(window, cx);
                }))
        };
        let popup = panel(&t)
            .id("commands-popup")
            // It is drawn after the rest of the window, and what it is in gives it no color or font then.
            .text_color(t.text)
            .font_family(t.font())
            .w(width.clamp(px(320.), px(460.)))
            .max_h(height - px(BELOW))
            .overflow_y_scroll()
            .p(px(12.))
            .gap(px(10.))
            .border_color(t.strong)
            .shadow_lg()
            .occlude()
            .on_mouse_down_out(cx.listener(|a, _, window, cx| {
                a.close_menu(window, cx);
                cx.stop_propagation();
            }))
            .child(
                col()
                    .flex_none()
                    .gap(px(2.))
                    .child(div().text_size(px(15.)).font_weight(FontWeight::BOLD).child(format!("Commands of agents on {}", self.all.there(&self.swarm, cx))))
                    .child(small(&t, "One setting for all threads and agents there, not only for this chat. Each computer has its own.")),
            )
            .child(one("commands-auto", "Auto", "Recommended", vec![AUTO.into()], false))
            .child(one("commands-bypass", "Bypass", "", vec!["Nothing is checked any more, and nobody asks you. Steps in your Chrome have a setting of their own, which you change in Chrome.".into(), runs], true));
        Some(div().absolute().top_0().left_0().w_full().child(deferred(
            anchored().anchor(Corner::BottomLeft).snap_to_window().offset(point(px(0.), px(-6.))).child(popup),
        )))
    }
}
