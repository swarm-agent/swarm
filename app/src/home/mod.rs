//! The app after the first start: threads on the left, what is open in the middle, and its
//! agents on the right. Both sides can be folded away.

mod automations;
mod computers;
mod now;
mod parts;
mod settings;
mod usage;

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, FontWeight, Stateful, div, px};
use serde::{Deserialize, Serialize};

use crate::app::App;
use crate::kit::*;
use crate::world::dollars;
pub use computers::Menu;
pub use now::Thread;
use parts::{Tip, heading};

/// What the middle shows.
#[derive(Clone, Copy, PartialEq, Deserialize, Serialize)]
pub enum Page {
    /// The open thread or agent, or the place to begin one.
    Thread,
    /// Everything that works.
    Now,
    Settings,
    Usage,
    Automations,
}

impl App {
    pub fn home(&mut self, cx: &mut Context<Self>) -> impl IntoElement + use<> {
        let s = self.swarm.read(cx);
        let hint = match s.world().session(&s.open) {
            _ if s.example.is_some() => "This is an example. Turn it off to talk to your Orchestrator",
            Some(x) if x.is_agent() => "Say something to this agent",
            Some(_) => "Reply, or ask for more",
            None => "Say what you want done, in any project",
        };
        self.input.update(cx, |i, _| i.set_placeholder(hint));
        let cx = &*cx;
        let s = self.swarm.read(cx);
        // What was just said is shown at once, also where the thread takes a moment to begin.
        let (look, new) = (self.look(), s.open.is_empty() && s.sending.is_none());
        let middle = match self.page {
            Page::Settings => self.settings(cx),
            Page::Usage => self.usage(cx),
            Page::Automations => self.automations(cx),
            Page::Now => self.now_page(cx),
            Page::Thread if new => self.start(cx),
            Page::Thread => self.thread(cx),
        };
        let plain = self.page == Page::Thread && new;
        row()
            .size_full()
            .items_start()
            .when(!look.no_left, |d| d.child(self.left(cx)))
            .child(col().flex_1().min_w_0().h_full().child(self.head(cx).when(!plain, |d| d.border_b_1())).child(div().flex_1().min_h_0().when(self.page != Page::Thread, |d| d.track_focus(&self.focus)).child(middle)))
            .when(!look.no_right && self.page == Page::Thread, |d| d.child(self.right(cx)))
    }

    /// Above the middle: what is open, with a button for each side at its ends.
    fn head(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let look = self.look();
        let about = |d: Div| match self.page {
            Page::Thread => self.thread_head(d, cx),
            p => d
                .child(cut(15., match p {
                    Page::Settings => "Settings",
                    Page::Automations => "Automations",
                    Page::Now => "Running now",
                    _ => "Usage",
                }).font_weight(FontWeight::BOLD))
                .child(link(&t, "close", "Close").on_click(cx.listener(|a, _, window, cx| a.show(Page::Thread, window, cx)))),
        };
        let bar = row().flex_none().h(px(52.)).px(px(14.)).gap(px(10.)).border_color(t.line);
        about(bar.child(self.fold(true, !look.no_left, cx))).when(self.page == Page::Thread, |d| d.child(self.fold(false, !look.no_right, cx)))
    }

    /// The button that folds a side away, or brings it back: a small picture of the window.
    fn fold(&self, left: bool, open: bool, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let side = div().w(px(5.)).h_full().when(open, |d| d.bg(t.muted));
        let side = if left { side.border_r_1() } else { side.border_l_1() }.border_color(t.muted);
        let keys = match (cfg!(target_os = "macos"), left) {
            (true, true) => "⌘B",
            (true, false) => "⌥⌘B",
            (false, true) => "Ctrl B",
            (false, false) => "Ctrl Alt B",
        };
        let tip = format!("{} the {}", if open { "Hide" } else { "Show" }, if left { "threads" } else { "agents" });
        row()
            .id(if left { "fold-left" } else { "fold-right" })
            .flex_none()
            .size(px(30.))
            .justify_center()
            .rounded(px(7.))
            .cursor_pointer()
            .hover(move |s| s.bg(t.hover))
            .child(div().flex().w(px(17.)).h(px(13.)).rounded(px(3.)).overflow_hidden().border_1().border_color(t.muted).when(!left, |d| d.justify_end()).child(side))
            .tooltip(move |_, cx| cx.new(|_| Tip(t, vec![tip.clone().into(), keys.into()])).into())
            .on_click(cx.listener(move |a, _, _, cx| a.fold_side(left, cx)))
    }

    fn left(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let list = col().gap(px(1.)).children(self.all.threads(cx).into_iter().enumerate().map(|(i, (on, x))| self.thread_row(i, on, x, cx)));
        let go = |id: &'static str, name: &'static str, side: String, page: Page| {
            row()
                .id(id)
                .px(px(10.))
                .py(px(6.))
                .justify_between()
                .rounded(px(8.))
                .cursor_pointer()
                .text_size(px(14.))
                .text_color(t.muted)
                .hover(move |s| s.bg(t.hover).text_color(t.text))
                .when(self.page == page, |d| d.bg(t.accent.opacity(0.14)).text_color(t.text))
                .child(name)
                .child(small(&t, side))
                .on_click(cx.listener(move |a, _, window, cx| a.show(page, window, cx)))
        };
        col()
            .flex_none()
            .w(px(250.))
            .h_full()
            .bg(t.panel)
            .border_r_1()
            .border_color(t.line)
            .child(
                col()
                    .flex_none()
                    .p(px(12.))
                    .gap(px(10.))
                    .child(self.name())
                    .child(self.now_card(cx))
                    .child(self.new_thread_row(cx)),
            )
            .child(div().id("side").flex_1().min_h_0().overflow_y_scroll().px(px(8.)).pb(px(12.)).child(list))
            .children(self.notice(true, cx))
            .child(col().flex_none().p(px(8.)).gap(px(1.)).border_t_1().border_color(t.line).child(go("automations", "Automations", self.automations_side(cx), Page::Automations)).child(go("usage", "Usage", String::new(), Page::Usage)).child(go("settings", "Settings", String::new(), Page::Settings)))
            .into_any_element()
    }

    /// Before anything is said.
    fn start(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let page = col().flex_1().min_h_0().items_center().justify_center().gap(px(12.)).px(px(28.)).child(mark(42.));
        let page = if s.is_up() && !s.providers.is_empty() && !s.is_ready() && s.example.is_none() {
            page.child(body(&t, format!("Swarm on {} needs an AI to think with. One is enough.", s.place.computer()))).child(div().w_full().max_w(px(640.)).child(self.connect(&self.swarm, false, cx)))
        } else {
            page.child(title(&t, "Ready").text_size(px(24.))).child(body(&t, self.now_line(cx))).child(div().pt(px(8.)).child(self.project_chips(cx).justify_center()))
        };
        col()
            .size_full()
            .child(page)
            .child(self.foot(cx))
            .into_any_element()
    }

    /// The open thread or agent.
    fn thread(&self, cx: &Context<Self>) -> AnyElement {
        col()
            .size_full()
            .child(div().id("chat").flex_1().min_h_0().overflow_y_scroll().track_scroll(&self.reading.scroll).on_scroll_wheel(cx.listener(|a, _, _, cx| a.turned(cx))).child(
                row().justify_center().px(px(28.)).py(px(24.)).child(div().w_full().min_w_0().max_w(px(720.)).child(self.transcript(cx))),
            ))
            .child(self.foot(cx))
            .into_any_element()
    }

    fn right(&self, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let w = s.world();
        // With a thread open its agents, also when one of them is open; if not, all.
        let of = w.session(&s.open).map(|x| if x.is_agent() { x.chat.clone() } else { x.id.clone() });
        let agents = match &of {
            Some(chat) => w.agents(|a| a.chat == *chat).into_iter().map(|a| (&self.swarm, a)).collect(),
            None => self.all.agents(cx),
        };
        // Those that run come first, and all of them are shown.
        let runs = agents.iter().filter(|(on, a)| a.runs() && on.read(cx).is_up()).count();
        let most = runs + 40;
        let more = agents.len().saturating_sub(most);
        let chat = of.as_ref().and_then(|id| w.session(id));
        let about = chat.map(|c| (c.id.clone(), w.thread(c)));
        col()
            .flex_none()
            .w(px(290.))
            .h_full()
            .py(px(16.))
            .gap(px(8.))
            .bg(t.panel)
            .border_l_1()
            .border_color(t.line)
            .child(
                col()
                    .px(px(18.))
                    .gap(px(3.))
                    .child(row().h(px(22.)).justify_between().child(heading(&t, if of.is_some() { "This thread" } else { "Agents" })).children(about.as_ref().filter(|(_, x)| x.runs() > 0 && s.is_up()).map(|(id, x)| self.stop("side", Some(&self.swarm), id, x.runs(), cx))))
                    .children(about.as_ref().map(|(_, x)| row().justify_between().child(small(&t, x.agents())).child(small(&t, dollars(x.cost)).text_color(t.text))))
                    .children(about.as_ref().filter(|_| s.is_up()).map(|(_, x)| small(&t, x.lead()))),
            )
            .child(
                div().id("agents").flex_1().min_h_0().overflow_y_scroll().px(px(8.)).child(
                    col()
                        .when(agents.is_empty(), |d| d.child(small(&t, "Agents show up here when you ask for something.").px(px(10.))))
                        .children(agents.into_iter().take(most).map(|(on, a)| {
                            let mut tip = vec![a.name().into(), self.what(on, a, cx).into()];
                            tip.extend(self.all.label(on, cx).map(|c| format!("On {c}").into()));
                            tip.extend((!a.waits.is_empty()).then(|| a.waits.clone().into()));
                            self.agent_card(on, a, of.is_none(), cx).tooltip(move |_, cx| cx.new(|_| Tip(t, tip.clone())).into())
                        }))
                        .when(more > 0, |d| d.child(small(&t, format!("and {more} more")).px(px(34.)))),
                ),
            )
            .child(col().flex_none().px(px(18.)).pt(px(12.)).border_t_1().border_color(t.line).child(self.computers(cx)))
            .into_any_element()
    }

    /// The title of the open thread, and the way back from an agent to its thread.
    fn thread_head(&self, head: Div, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let w = s.world();
        let Some(x) = w.session(&s.open) else { return head.child(div().flex_1()) };
        let name = cut(15., x.name()).font_weight(FontWeight::BOLD);
        let on = self.swarm.clone();
        let computer = self.tag(&on, cx);
        if !x.is_agent() {
            let (all, on) = (w.agents(|a| a.chat == x.id).len(), w.working(|a| a.chat == x.id));
            let about = match (all, on) {
                (0, _) => String::new(),
                (1, 0) => "1 agent, finished".into(),
                (n, 0) => format!("{}, all finished", count(n, "agent")),
                (n, on) => format!("{on} of {} working", count(n, "agent")),
            };
            // The right side says it too, when it is there.
            return head.child(name).children(computer).when(self.look().no_right, |d| d.child(small(&t, about).flex_none()));
        }
        let back = w.session(&x.chat).map(|c| (c.id.clone(), c.name()));
        head.when_some(back, |d, (id, title)| {
            d.child(link(&t, "back", format!("‹  {title}")).max_w(px(240.)).truncate().on_click(cx.listener(move |a, _, window, cx| a.open(&on, &id, window, cx))))
        })
        .child(self.agent_sign(&self.swarm, x, cx))
        .child(name)
        .children(w.project(&x.project).map(|p| small(&t, p.name.clone()).flex_none()))
        .children(computer)
    }
}

