//! How full the model of the open thread is, and where its conversation was compacted. What is not known is said to be so,
//! and nothing here is reckoned: Swarm says all numbers.

use gpui::prelude::*;
use gpui::{Context, Div, Pixels, SharedString, Stateful, div, px, relative};

use super::Tip;
use super::models::tokens;
use crate::app::App;
use crate::kit::*;
use crate::state::Swarm;
use crate::swarm::{Fill, Session, Shortened};

impl Swarm {
    fn fill_of(&self, x: &Session) -> Fill {
        let now = self.model_of(x).model;
        // What the model from before counted says nothing of the one that answers next.
        let mut f = x.context.clone().filter(|_| x.model.is_empty() || now.is_empty() || self.same(&now, &x.model)).unwrap_or_default();
        // Before the first answer of a model its size can be known from the list.
        if f.holds == 0 {
            f.holds = self.model(&now).map_or(0, |m| m.context);
        }
        f
    }

    fn who_compacts(&self, by: &str) -> String {
        if by == "swarm" { "Swarm".into() } else { self.providers.get(by).map_or(by.to_string(), |p| p.name.clone()) }
    }
}

impl App {
    /// At the top of an open thread, which is so wide. Nothing before something was said there.
    pub fn fill(&self, x: &Session, wide: Pixels, cx: &Context<Self>) -> Option<Stateful<Div>> {
        if x.messages == 0 && x.context.is_none() {
            return None;
        }
        let t = self.theme;
        let s = self.swarm.read(cx);
        let f = s.fill_of(x);
        let label = match (f.used, f.holds) {
            _ if f.shortening => "Compacting…".to_string(),
            (0, 0) => "Context not known".into(),
            (0, all) => format!("? of {}", tokens(all)),
            (n, 0) => format!("{} tokens", tokens(n)),
            (n, all) => format!("{} of {}", tokens(n), tokens(all)),
        };
        let mut tip: Vec<SharedString> = vec![match s.model_name(&s.model_of(x).model) {
            name if name.is_empty() => "Context window".into(),
            name => format!("Context window of {name}").into(),
        }];
        tip.push(match f.used {
            0 => "How much of it is taken is not known. If the model counts it, it is after its next answer.".into(),
            n => format!("{} tokens were taken after its last answer.", tokens(n)).into(),
        });
        tip.push(if f.holds == 0 { "How much it holds is not known.".into() } else { format!("It holds {}.", tokens(f.holds)).into() });
        // Only what Swarm does itself is certain. A provider such as Claude Code names another point from time to time, and does not always keep to it.
        let point = Some(f.shortens).filter(|n| *n > 0 && f.by == "swarm");
        tip.push(match (point, f.shortens) {
            (Some(n), _) => format!("The conversation is compacted from about {} on.", tokens(n)).into(),
            (None, n) if n > 0 && !f.by.is_empty() => format!("{} compacts the conversation by itself. It last named about {} for that, but it can be earlier or later.", s.who_compacts(&f.by), tokens(n)).into(),
            _ => "When the conversation is compacted is not known.".into(),
        });
        let part = |n: i64| (n as f32 / f.holds as f32).clamp(0., 1.);
        let near = point.is_some_and(|n| f.used >= n * 9 / 10);
        // The line in it is where it is compacted, if that is certain. Where there is little room, the names need it more.
        let bar = (f.used > 0 && f.holds > 0 && wide >= px(440.)).then(|| {
            div()
                .relative()
                .flex_none()
                .w(px(48.))
                .h(px(6.))
                .rounded(t.round(3.))
                .bg(t.strong)
                .overflow_hidden()
                .child(div().h_full().w(relative(part(f.used))).min_w(px(1.)).bg(if near { t.accent } else { t.muted }))
                .when_some(point.filter(|n| *n < f.holds), |d, n| d.child(div().absolute().top_0().left(relative(part(n))).w(px(1.)).h_full().bg(t.text)))
        });
        Some(row().id("fill").flex_none().gap(px(7.)).children(bar).child(small(&t, label)).tooltip(move |_, cx| cx.new(|_| Tip(t, tip.clone())).into()))
    }

    /// A line across the conversation.
    pub fn shortened(&self, m: &Shortened, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let who = self.swarm.read(cx).who_compacts(&m.by);
        let had = if m.tokens > 0 { format!(" at {} tokens", tokens(m.tokens)) } else { String::new() };
        let line = || div().flex_1().min_w(px(12.)).h(px(1.)).bg(t.line);
        row().w_full().gap(px(10.)).child(line()).child(
            row().id(("shortened", m.step as usize)).flex_none().child(small(&t, format!("Compacted by {who}{had}")))
                .tooltip(self.tip("From here on the model has what was before in short. You still see all of it.")),
        ).child(line())
    }
}
