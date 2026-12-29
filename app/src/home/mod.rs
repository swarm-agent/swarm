//! The app after the first start: threads on the left, what is open in the middle, and its
//! agents on the right. See sides.rs for how both can be moved and folded away.

mod automations;
mod beside;
mod character;
pub use character::Fields;
mod computers;
mod deliver;
mod files;
mod fill;
mod goals;
mod keys;
mod learned;
mod mcp;
mod list;
mod models;
mod now;
mod parts;
mod providers;
mod settings;
pub mod sides;
mod summary;
mod usage;
mod voice;

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, FontWeight, Pixels, Size, Window, div, px, relative};
use serde::{Deserialize, Serialize};

use crate::app::App;
use crate::kit::*;
use crate::world::{UNNAMED, dollars};
pub use beside::Reader;
pub use computers::Menu;
pub use files::Finds;
pub use deliver::Form;
pub use goals::Goals;
pub use learned::LearnedPage;
pub use mcp::McpPage;
pub use models::{NARROW, Picker};
pub use now::Thread;
pub use providers::KeyForm;
pub use parts::{Above, TALK, Tip, sign};
use parts::{HEAD, heading};
use sides::Side;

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
    /// The threads that the person put away.
    Archive,
    /// What agents and chats made, and how it changed.
    Files,
    /// What the companion looks like.
    Character,
}

impl App {
    pub fn home(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement + use<> {
        self.look_beside(window, cx);
        let s = self.swarm.read(cx);
        let hint = match s.world().session(&s.open) {
            _ if s.example.is_some() => "This is an example. Turn it off to talk to your Orchestrator",
            Some(x) if x.is_agent() => "Say something to this agent",
            Some(x) if x.is_companion() => &format!("Say something to {}", s.world().companion_called()),
            Some(_) => "Reply, or ask for more",
            None if self.companion.awaited => "Say something to your companion",
            None => "Say what you want done, in any project",
        };
        let hint = self.answer_hint(cx).unwrap_or_else(|| hint.to_string());
        self.input.update(cx, |i, _| i.set_placeholder(hint));
        let cx = &*cx;
        let s = self.swarm.read(cx);
        // What was just said is shown at once, also where the thread takes a moment to begin.
        let new = s.open.is_empty() && s.sending.is_none();
        let mut space = window.viewport_size();
        // What scrolls gets its width in numbers: with long text in it, GPUI takes "full" for less.
        space.width = (space.width - px(self.width(Side::Threads) + self.width(Side::Agents))).max(px(0.));
        // While voice mode comes or goes there is some of both.
        let (seen, going) = (self.spoken.read(cx).seen(), self.spoken.read(cx).is_going());
        if going {
            window.request_animation_frame();
        }
        if seen == 1. && !going {
            return self.with_sides(div().flex_1().min_w_0().h_full().child(self.talking(seen, space.width, cx)), cx);
        }
        let middle = match self.page {
            Page::Settings => self.settings(space, cx),
            Page::Usage => self.usage(cx),
            Page::Character => self.character_page(space, cx),
            Page::Automations => self.automations(cx),
            Page::Archive => self.archive_page(cx),
            Page::Files => self.files_page(cx),
            Page::Now => self.now_page(cx),
            Page::Thread if self.companion.awaited => self.companion_start(space, cx),
            Page::Thread if new => self.start(space, cx),
            Page::Thread if s.is_unused() && s.problem.is_empty() => self.companion_start(space, cx),
            Page::Thread => self.thread(space, cx),
        };
        let plain = self.page == Page::Thread && new;
        let middle = div().flex_1().min_h_0().when(self.page != Page::Thread, |d| d.track_focus(&self.focus)).child(middle);
        let middle = col().size_full().when(!plain, |d| d.child(self.head(space.width, cx))).child(middle);
        let middle = div().flex_1().min_w_0().h_full().relative().child(middle.when(seen > 0., |d| d.opacity(1. - seen)));
        self.with_sides(middle.when(seen > 0., |d| d.child(self.talking(seen, space.width, cx).absolute().top_0().left_0())), cx)
    }

    /// Above the middle: what is open.
    fn head(&self, wide: Pixels, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let named = Some(self.character_on(cx).read(cx).world().companion_name()).filter(|n| n != UNNAMED);
        let about = |d: Div| match self.page {
            Page::Thread => self.thread_head(d, wide, cx),
            p => d
                .child(cut(15., match p {
                    Page::Settings => "Settings",
                    Page::Automations => "Automations",
                    Page::Archive => "Archive",
                    Page::Files => "Files",
                    Page::Now => "Running now",
                    Page::Character => named.as_deref().unwrap_or("Your companion"),
                    _ => "Usage",
                }.to_string()).font_weight(FontWeight::BOLD))
                .child(link(&t, "close", if p == Page::Character { "Back to the settings" } else { "Close" }).on_click(cx.listener(move |a, _, window, cx| a.show(if p == Page::Character { Page::Settings } else { Page::Thread }, window, cx)))),
        };
        about(row().flex_none().h(px(HEAD)).px(px(28.)).gap(px(10.)).border_b_1().border_color(t.edge))
    }

    fn threads(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let go = |id: &'static str, name: &'static str, side: String, page: Page| {
            row()
                .id(id)
                .px(px(10.))
                .py(px(6.))
                .justify_between()
                .rounded(t.round(8.))
                .cursor_pointer()
                .text_size(px(14.))
                .text_color(t.muted)
                .hover(move |s| s.bg(t.hover).text_color(t.text))
                .when(self.page == page, |d| d.bg(t.pick).text_color(t.text))
                .child(name)
                .child(small(&t, side))
                .on_click(cx.listener(move |a, _, window, cx| a.show(page, window, cx)))
        };
        col()
            .size_full()
            .child(self.side_head(Side::Threads, row().justify_between().child(self.name()).child(self.companion_icon(cx)), cx))
            .child(col().flex_none().px(px(8.)).pb(px(10.)).gap(px(2.)).child(self.now_card(cx)).child(self.new_thread_row(cx)))
            .child(div().id("side").flex_1().min_h_0().overflow_y_scroll().px(px(8.)).pb(px(12.)).child(self.thread_list(cx)))
            .children(self.notice(true, cx))
            .child(col().flex_none().p(px(8.)).gap(px(1.)).border_t_1().border_color(t.edge).child(go("files", "Files", String::new(), Page::Files)).child(go("archive", "Archive", self.archive_side(cx), Page::Archive)).child(go("automations", "Automations", self.automations_side(cx), Page::Automations)).child(go("usage", "Usage", String::new(), Page::Usage)).child(go("settings", "Settings", String::new(), Page::Settings)))
    }

    /// Before anything is said.
    fn start(&self, space: Size<Pixels>, cx: &Context<Self>) -> AnyElement {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let page = col().w_full().items_center().gap(px(12.)).px(px(28.)).py(px(20.)).child(mark(42.));
        let page = if s.is_up() && !s.providers.is_empty() && !s.is_ready() && s.example.is_none() {
            page.child(body(&t, s.needs())).child(div().w_full().max_w(px(640.)).child(self.providers(&self.swarm, false, cx)))
        } else {
            page.child(title(&t, "Ready").text_size(px(24.))).child(body(&t, self.now_line(cx))).child(div().pt(px(8.)).child(self.project_chips(cx).justify_center()))
        };
        col()
            .size_full()
            .child(div().id("start").flex_1().min_h(px(TALK)).overflow_y_scroll().track_scroll(&self.scroll).child(col().w(space.width).min_h_full().justify_center().child(page)))
            .child(self.foot(space, cx))
            .into_any_element()
    }

    /// The companion, before anything was said to it.
    fn companion_start(&self, space: Size<Pixels>, cx: &Context<Self>) -> AnyElement {
        col()
            .size_full()
            .children(self.goals(space, cx))
            .child(div().id("start").flex_1().min_h(px(TALK)).overflow_y_scroll().track_scroll(&self.scroll).flex().flex_col().justify_center().child(div().w(space.width).child(self.companion_greets(cx))))
            .child(self.foot(space, cx))
            .into_any_element()
    }

    /// The open thread or agent.
    fn thread(&self, space: Size<Pixels>, cx: &Context<Self>) -> AnyElement {
        col()
            .size_full()
            .children(self.goals(space, cx))
            .child(div().id("chat").flex_1().min_h(px(TALK)).overflow_y_scroll().track_scroll(&self.reading.scroll).on_scroll_wheel(cx.listener(|a, _, _, cx| a.turned(cx))).child(
                row().w(space.width).justify_center().px(px(28.)).py(px(24.)).child(div().w(space.width - px(56.)).min_w_0().max_w(px(720.)).child(self.transcript(cx))),
            ))
            .child(self.foot(space, cx))
            .into_any_element()
    }

    fn agents(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let w = s.world();
        // With a thread open its agents, also when one of them is open; if not, all. The companion is about all.
        let of = w.session(&s.open).filter(|x| !x.is_companion()).map(|x| if x.is_agent() { x.chat.clone() } else { x.id.clone() });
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
        let head = row().px(px(6.)).justify_between().child(heading(&t, if of.is_some() { "This thread" } else { "Agents" })).children(about.as_ref().filter(|(_, x)| x.runs() > 0 && s.is_up()).map(|(id, x)| self.stop("side", Some(&self.swarm), id, x.runs(), cx)));
        col()
            .size_full()
            .pb(px(16.))
            .gap(px(8.))
            .child(self.side_head(Side::Agents, head, cx).mb(px(-6.)))
            .child(
                col()
                    .px(px(18.))
                    .gap(px(3.))
                    .children(about.as_ref().map(|(_, x)| row().justify_between().child(small(&t, x.agents())).child(small(&t, dollars(x.cost)).text_color(t.text))))
                    .children(about.as_ref().filter(|_| s.is_up()).map(|(_, x)| small(&t, x.lead())))
                    .children(chat.and_then(|c| self.whose_side(c, cx))),
            )
            .children(self.made(cx))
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
            .child(col().flex_none().px(px(18.)).pt(px(12.)).border_t_1().border_color(t.edge).child(self.computers(cx)))
    }

    /// The title of the open thread, and the way back from an agent to its thread.
    fn thread_head(&self, head: Div, wide: Pixels, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let w = s.world();
        let Some(x) = w.session(&s.open) else { return head.child(div().flex_1()) };
        let name = if x.is_companion() { self.companion_title(&self.swarm, 15., cx) } else { cut(15., x.name()).font_weight(FontWeight::BOLD) };
        let on = self.swarm.clone();
        let computer = self.tag(&on, cx);
        if !x.is_agent() {
            let on_it = on.clone();
            let (all, on) = (w.agents(|a| a.chat == x.id).len(), w.working(|a| a.chat == x.id));
            let about = match (all, on) {
                (0, _) => String::new(),
                (1, 0) => "1 agent, finished".into(),
                (n, 0) => format!("{}, all finished", count(n, "agent")),
                (n, on) => format!("{on} of {} working", count(n, "agent")),
            };
            // The right side says it too, when it is there.
            return head.child(name).children(self.led(0, &on_it, x, cx).map(|d| d.max_w(relative(0.4)))).children(computer).when(self.look().no_right || self.reader.shown, |d| d.child(small(&t, about).flex_none())).children(self.fill(x, wide, cx)).children(self.goal_links(cx)).children(self.take_out("head", &on_it, x, cx));
        }
        let back = w.session(&x.chat).map(|c| (c.id.clone(), c.name()));
        head.when_some(back, |d, (id, title)| {
            let mut back = link(&t, "back", format!("‹  {title}")).max_w(px(240.)).min_w(px(28.)).truncate();
            back.style().flex_shrink = Some(50.); // where there is little room, it gives way before the others
            d.child(back.on_click(cx.listener(move |a, _, window, cx| a.open(&on, &id, window, cx))))
        })
        .child(self.agent_sign(&self.swarm, x, cx).flex_none())
        .child(name.min_w(relative(0.2)))
        .children(w.project(&x.project).map(|p| small(&t, p.name.clone()).flex_shrink().min_w_0().truncate()))
        .children(computer)
        .children(self.fill(x, wide, cx))
    }
}

