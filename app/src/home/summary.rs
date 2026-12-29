//! With only the companion: in place of the threads its picture, and below it what waits for the person, what runs and what just
//! finished, over all computers. See `only` in state.rs.

use gpui::prelude::*;
use gpui::{Context, Div, ElementId, Entity, SharedString, Stateful, Window, div, px};

use super::Page;
use super::parts::{Tip, heading, sign};
use super::sides::Side;
use crate::app::App;
use crate::computers::{Need, key};
use crate::kit::*;
use crate::state::Swarm;
use crate::world::{HOUR, State};

/// Most lines of what runs and of what finished. What waits for the person is always all there.
const RUNS: usize = 8;
const ENDED: usize = 5;
/// What ended longer ago did not just finish.
const JUST: i64 = 12 * HOUR;

impl App {
    /// Turns it on, with the companion in the middle, or brings the threads back.
    pub fn set_only(&mut self, only: bool, window: &mut Window, cx: &mut Context<Self>) {
        self.set_look(
            |l| {
                l.only = only;
                // Who turns it on wants to see it.
                l.no_left &= !only;
            },
            cx,
        );
        if only {
            self.open_companion(window, cx);
        }
    }

    pub fn summary(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let go = |id: &'static str, name: &'static str| {
            row().id(id).px(px(10.)).py(px(6.)).rounded(t.round(8.)).cursor_pointer().text_size(px(14.)).text_color(t.muted).hover(move |s| s.bg(t.hover).text_color(t.text)).child(name)
        };
        let page = |id, name, page: Page| go(id, name).when(self.page == page, |d| d.bg(t.pick).text_color(t.text)).on_click(cx.listener(move |a, _, window, cx| a.show(page, window, cx)));
        let needs = self.needs_you(cx);
        let n = needs.len();
        col()
            .size_full()
            .child(self.side_head(Side::Threads, self.name(), cx))
            .child(col().flex_none().px(px(8.)).pb(px(8.)).gap(px(4.)).child(self.companion_row(cx)).child(self.now_card(cx)))
            // How many there are is in sight, however far the list below it is scrolled.
            .when(n > 0, |d| d.child(heading(&t, if n == 1 { "1 needs you".into() } else { format!("{n} need you") }).flex_none().text_color(t.accent).px(px(18.)).pb(px(3.))))
            .child(div().id("summary").flex_1().min_h_0().overflow_y_scroll().px(px(8.)).pb(px(12.)).child(col().gap(px(1.)).children(needs).children(self.runs_now(cx)).children(self.just_finished(cx))))
            .children(self.notice(true, cx))
            .child(
                col().flex_none().p(px(8.)).gap(px(1.)).border_t_1().border_color(t.edge)
                    .child(go("threads-back", "Show threads").on_click(cx.listener(|a, _, window, cx| a.set_only(false, window, cx))))
                    .child(page("files", "Files", Page::Files))
                    .child(page("settings", "Settings", Page::Settings)),
            )
    }

    /// One thing in two lines. All of it is under the mouse.
    fn told(&self, kind: &str, on: &Entity<Swarm>, id: &str, mark: Div, title: String, about: String, cx: &Context<Self>) -> Stateful<Div> {
        let t = self.theme;
        let open = self.page == Page::Thread && self.swarm == *on && !id.is_empty() && on.read(cx).open == id;
        let about = match self.all.label(on, cx) {
            Some(c) => format!("{c} · {about}"),
            None => about,
        };
        let tip: Vec<SharedString> = vec![title.clone().into(), about.clone().into()];
        row()
            .id(ElementId::Name(format!("told-{kind}-{}", key(on, id)).into()))
            .items_start()
            .px(px(10.))
            .py(px(5.))
            .gap(px(8.))
            .rounded(t.round(8.))
            .cursor_pointer()
            .hover(move |s| s.bg(t.hover))
            .when(open, |d| d.bg(t.pick))
            .child(mark.mt(px(3.)))
            .child(col().flex_1().min_w_0().child(row().child(cut(13.5, title))).child(row().child(cut(12.5, about).text_color(t.faint))))
            .tooltip(move |_, cx| cx.new(|_| Tip(t, tip.clone())).into())
    }

    /// The same for a session, which a click opens.
    fn told_of(&self, kind: &str, on: &Entity<Swarm>, id: &str, mark: Div, title: String, about: String, cx: &Context<Self>) -> Stateful<Div> {
        let (to, of) = (on.clone(), id.to_string());
        self.told(kind, on, id, mark, title, about, cx).on_click(cx.listener(move |a, _, window, cx| a.open(&to, &of, window, cx)))
    }

    fn needs_you(&self, cx: &Context<Self>) -> Vec<Stateful<Div>> {
        let t = self.theme;
        let mut list: Vec<_> = self.all.needs(cx).into_iter().map(|(on, need)| match need {
            Need::Command(x) => {
                let command = x.asks.as_ref().map_or("", |a| a.command.trim());
                self.told_of("asks", on, &x.id, sign(&t, State::Asks), x.name(), format!("Wants to run {}", command.lines().next().unwrap_or("")), cx)
            }
            Need::Chrome(x) => self.told_of("chrome", on, &x.id, sign(&t, State::Asks), x.name(), "Waits for you in Chrome".into(), cx),
            Need::Question(q) => {
                let (to, q_) = (on.clone(), q.clone());
                self.told("question", on, &q.id, sign(&t, State::Waiting), q.text.clone(), q.title.clone(), cx).on_click(cx.listener(move |a, _, window, cx| a.open_question(&to, &q_, window, cx)))
            }
            Need::Goal(g) => {
                let (to, id) = (on.clone(), g.id.clone());
                self.told("goal", on, &g.id, sign(&t, State::Waiting), g.waits.clone(), format!("Goal: {}", g.want), cx).on_click(cx.listener(move |a, _, window, cx| a.open_goal(&to, &id, window, cx)))
            }
        }).collect();
        // Their page says what each wants.
        list.extend(self.all.automations(cx).into_iter().filter(|(_, a)| a.calls()).map(|(on, a)| {
            self.told("automation", on, &a.id, a.sign_of(&t), a.name.clone(), "Automation".into(), cx).on_click(cx.listener(|a, _, window, cx| a.show(Page::Automations, window, cx)))
        }));
        list
    }

    fn part_of(&self, name: &'static str) -> Div {
        heading(&self.theme, name).px(px(10.)).pt(px(10.)).pb(px(3.))
    }

    fn runs_now(&self, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let busy = self.all.busy(cx).into_iter().filter(|(_, (_, x))| x.working > 0 || x.leads).map(|(on, (chat, x))| {
            let about = if x.working > 0 { x.agents() } else { x.lead().into() };
            self.told_of("runs", on, &chat.id, sign(&t, State::Working), chat.name(), about, cx)
        });
        let alone = self.all.alone(cx).into_iter().filter(|(_, x)| x.state() == State::Working).map(|(on, x)| self.told_of("runs", on, &x.id, sign(&t, State::Working), x.name(), self.what(on, x, cx), cx));
        let mut list: Vec<_> = busy.chain(alone).collect();
        let more = list.len().saturating_sub(RUNS);
        list.truncate(RUNS);
        (!list.is_empty()).then(|| {
            col().gap(px(1.)).child(self.part_of("Running")).children(list).when(more > 0, |d| {
                d.child(link(&t, "runs-more", format!("and {more} more")).ml(px(24.)).on_click(cx.listener(|a, _, window, cx| a.show(Page::Now, window, cx))))
            })
        })
    }

    fn just_finished(&self, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let all = self.all.ended_since(crate::state::now() - JUST, cx);
        let more = all.len().saturating_sub(ENDED);
        let list: Vec<_> = all.into_iter().take(ENDED).map(|(on, x)| self.told_of("ended", on, &x.id, self.agent_sign(on, x, cx), x.name(), self.what(on, x, cx), cx)).collect();
        (!list.is_empty()).then(|| col().gap(px(1.)).child(self.part_of("Just finished")).children(list).when(more > 0, |d| d.child(small(&t, format!("and {more} more")).px(px(32.)))))
    }
}
