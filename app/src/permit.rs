//! Commands of agents: whether risky ones wait for the person, and those that wait.

use std::cell::{Cell, RefCell};
use std::collections::{HashMap, HashSet};
use std::rc::Rc;

use gpui::prelude::*;
use gpui::{Context, Div, ElementId, Entity, FontWeight, HighlightStyle, MouseButton, Pixels, div, font, px};

use crate::app::App;
use crate::computers::key;
use crate::given::{HIDDEN, is_hidden, visible};
use crate::home::Menu;
use crate::kit::*;
use crate::named::PLACE;
use crate::select::{Kind, words};
use crate::soft::{Soft, lines};
use crate::state::Swarm;
use crate::swarm::{Ask, Session};

/// What Auto does, in the same words wherever it can be chosen.
pub const AUTO: &str = "Commands that look safe just run. A risky one waits for your OK. This catches mistakes, not attacks: use only projects you trust.";

/// As many are shown at once; the next ones follow when these are answered.
const SHOWN: usize = 2;

/// With less room than this for the reason beside the buttons, it stands above them. The computer needs more.
const REASON: f32 = 110.;
/// So much of what is above the buttons is in sight, however low the window is: two lines of the command, and half of one that says that there is more.
const LEAST: Pixels = px(60.);
/// Two cards are shown only if each has so much of that: rather one that can be read than two that cannot.
const READ: Pixels = px(110.);
const GAP: Pixels = px(8.);

/// How high the parts of a card are. The buttons have to be in sight in full, so this is known before anything is drawn.
struct Heights {
    /// All but what scrolls.
    fixed: Pixels,
    /// The command, and the reason if that is not beside the buttons.
    text: Pixels,
    foot: Pixels,
    /// The reason is beside the buttons.
    beside: bool,
}

/// How many cards are shown in so much room, and how high each can be. One that needs less leaves the rest to the other.
fn share(all: &[Heights], high: Pixels) -> Vec<Pixels> {
    let whole = |h: &Heights| h.fixed + h.text;
    let least = |h: &Heights, text: Pixels| h.fixed + h.text.min(text);
    // The line that says how many more wait.
    let line = px(19.) + GAP;
    let two = high - GAP - if all.len() > SHOWN { line } else { px(0.) };
    match all {
        [] => vec![],
        [a, b, ..] if least(a, READ) + least(b, READ) <= two => {
            let first = whole(a).min((two / 2.).max(two - whole(b)).min(two - least(b, READ)).max(least(a, READ)));
            vec![first, two - first]
        }
        [a, rest @ ..] => vec![(high - if rest.is_empty() { px(0.) } else { line }).max(least(a, LEAST))],
    }
}

/// Stands at the top of a card while not all of its command and reason is in sight.
const SCROLL: &str = "Scroll to read all";

/// Whether the text of each card that is shown has to be scrolled, by its thread, its call and its words.
#[derive(Default)]
pub struct Long(RefCell<HashMap<String, Rc<Cell<bool>>>>);

pub fn sentence(text: &str) -> String {
    let mut c = text.trim().trim_end_matches('.').chars();
    c.next().map_or(String::new(), |f| f.to_uppercase().chain(c).chain(['.']).collect())
}

impl App {
    /// The choice between Auto and Bypass, in the first start and in the settings.
    pub fn permissions(&self, on: &Entity<Swarm>, wide: Option<f32>, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let now = on.read(cx).bypass();
        // Side by side they get too narrow to read.
        let below = wide.is_some_and(|w| w < 480.);
        let one = |id: &'static str, name: &'static str, tag: &'static str, about: &'static str, to: bool| {
            let (swarm, on) = (on.clone(), now == to);
            panel(&t)
                .id(id)
                .map(|d| if below { d.w_full() } else { d.flex_1().min_w_0() })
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
            .when(below, |d| d.flex_col())
            .gap(px(10.))
            .child(one("auto", "Auto", "Recommended", AUTO, false))
            .child(one("bypass", "Bypass", "", "Every command just runs. Nothing is checked, and nobody asks you.", true))
    }

    /// The commands that wait for the person, each whole, on whatever computer their agents are. In less room than they need the text of each scrolls and the card says so, and fewer are shown: the buttons are always there in full.
    /// Also says how high they are.
    pub fn asks(&self, width: Pixels, high: Pixels, cx: &Context<Self>) -> (Div, Pixels) {
        let t = self.theme;
        let all = self.all.asking(cx);
        let inner = width - px(30.);
        // The computer has its place at the buttons: beside them below the reason, or above them where that is too narrow. A reason of more than two lines is below the command.
        let mixed = self.all.is_mixed(cx);
        let beside = inner - ["Don't allow", "Allow"].iter().fold(px(0.), |sum, label| sum + wide_bold(&t, 14.5, label, cx) + px(38.) + GAP);
        let above = beside < px(if mixed { PLACE } else { REASON });
        // All of each command, with what nobody could see in it.
        let texts: Vec<_> = all
            .iter()
            .filter_map(|(_, x)| x.asks.as_ref())
            .map(|a| {
                let (text, marks) = visible(a.command.trim_matches('\n'));
                let hidden = is_hidden(&text, &marks);
                (text, marks, hidden)
            })
            .collect();
        let heights: Vec<_> = all
            .iter()
            .filter_map(|(_, x)| x.asks.as_ref())
            .zip(&texts)
            .map(|(a, (command, _, hidden))| {
                let why = |width: Pixels| px(20.) * lines(font(t.font()), 14., &sentence(&a.why), width, cx) as f32;
                let short = why(beside);
                let next_to = !above && short <= px(40.);
                let place = if mixed { px(19.) } else { px(0.) };
                let foot = match above {
                    true => (if mixed { place + px(6.) } else { place }) + if beside >= -GAP { px(38.) } else { px(76.) + GAP },
                    false => px(38.).max(if next_to { short + place } else { place }),
                };
                let command = px(19.) * lines(font(MONO), 13., command, inner - px(20.), cx) as f32 + px(14.);
                let command = if *hidden { command + GAP + px(19.) * lines(font(t.font()), 13., HIDDEN, inner, cx) as f32 } else { command };
                // Around it are the room and the line of the card, and above it is who asks.
                Heights { fixed: px(30.) + px(31.) + GAP * 2. + foot, text: if next_to { command } else { command + GAP + why(inner) }, foot, beside: next_to }
            })
            .collect();
        let shares = share(&heights, high);
        let of = |on: &Entity<Swarm>, x: &Session, a: &Ask| format!("{} {} {}", key(on, &x.id), a.call, a.command);
        let mut long = self.long.0.borrow_mut();
        let waits: HashSet<_> = all.iter().filter_map(|(on, x)| Some(of(on, x, x.asks.as_ref()?))).collect();
        long.retain(|of, _| waits.contains(of));
        let more = all.len().saturating_sub(shares.len());
        let gaps = GAP * shares.len().saturating_sub(1) as f32 + if more > 0 { px(19.) + GAP } else { px(0.) };
        let taken = heights.iter().zip(&shares).fold(gaps, |sum, (h, most)| sum + (h.fixed + h.text).min(*most));
        // Each of these lists opens over what is above the box, or can.
        let covered = self.doing.is_some() || self.picking.is_some() || matches!(self.menu, Menu::Commands(_));
        let list = col()
            .gap(GAP)
            .children(all.into_iter().zip(texts).zip(heights).zip(shares).enumerate().filter_map(|(i, ((((on, x), (command, marks, hidden)), h), most))| {
                let a = x.asks.as_ref()?;
                let project = on.read(cx).world().project(&x.project).map(|p| format!("in {} ", p.name)).unwrap_or_default();
                let place = mixed.then(|| self.named(("asks-place", i), on, "Runs on", if above { inner } else { beside }, cx));
                let why = body(&t, sentence(&a.why)).text_size(px(14.)).line_height(px(20.));
                let (there, to) = (on.clone(), x.id.clone());
                let of = of(on, x, a);
                let long = long.entry(of.clone()).or_default().clone();
                // The name gives way to this, which has to be there in full.
                let scroll = long.get().then(|| wide_bold(&t, 13., SCROLL, cx));
                let name = wide_bold(&t, 14., &x.name(), cx).min(px(330.)).min(inner * 0.6).min(inner - scroll.map_or(px(0.), |w| w + px(16.))).max(px(0.));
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
                        .max_h(most)
                        .p(px(14.))
                        .gap(GAP)
                        .border_color(t.accent)
                        .child(
                            row()
                                .flex_none()
                                .gap(px(8.))
                                .child(div().id(("asks", i)).flex_none().w(name).py(px(4.)).text_size(px(14.)).font_weight(FontWeight::BOLD).cursor_pointer().hover(move |s| s.text_color(t.accent)).child(row().child(cut(14., x.name()))).on_click(cx.listener(move |a, _, window, cx| a.open(&there, &to, window, cx))))
                                .child(cut(13., format!("{project}wants to run")).text_color(t.faint))
                                .children(scroll.map(|w| div().flex_none().w(w).text_size(px(13.)).font_weight(FontWeight::BOLD).text_color(t.accent).child(SCROLL))),
                        )
                        .child(
                            col()
                                .relative()
                                .min_h_0()
                                .gap(GAP)
                                .map(|d| {
                                    let marks = marks.into_iter().map(|m| (m, HighlightStyle { color: Some(t.err), ..Default::default() })).collect();
                                    let command = div().w(inner).px(px(10.)).py(px(7.)).rounded(t.round(7.)).bg(t.bg).font_family(MONO).text_size(px(13.)).line_height(px(19.)).child(words(command).marks(marks).kind(Kind::Code));
                                    let buttons = row().flex_none().when(above, |d| d.max_w_full().flex_wrap()).gap(GAP).child(answer("refuse", "Don't allow", false, false)).child(answer("allow", "Allow", true, true));
                                    let (next_to, over) = if h.beside { (Some(why.w_full()), None) } else { (None, Some(why.w(inner))) };
                                    // Only this gets lower and scrolls, and never the buttons.
                                    let text = Soft::new(ElementId::Name(format!("asks-{of}").into()), t.card, long, col().w(inner).gap(GAP).child(command).when(hidden, |d| d.child(small(&t, HIDDEN).w(inner).text_color(t.err))).children(over));
                                    let foot = match above {
                                        true => col().items_start().gap(px(6.)).children(place).child(buttons),
                                        false => row().when(place.is_some(), |d| d.items_end()).gap(GAP).child(col().flex_1().min_w_0().children(next_to).children(place)).child(buttons),
                                    };
                                    d.child(text).child(foot.flex_none())
                                })
                                .child(self.in_sight.keep(of, h.foot + GAP, covered)),
                        ),
                )
            }))
            .when(more > 0, |d| d.child(small(&t, format!("{} after this", if more == 1 { "1 more waits".to_string() } else { format!("{more} more wait") }))));
        (list, taken)
    }
}
