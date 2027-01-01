//! The first start: one question on each page, and the companion asks it. Which AI it thinks with, what it looks like and is
//! called, the projects (found.rs), and Auto or Bypass. It ends in the conversation with the companion. No AI is needed for it:
//! all that is said here is written here.

use gpui::prelude::*;
use gpui::{AnyElement, Context, Div, FontWeight, Window, div, px};

use crate::app::App;
use crate::companion::{NAMED, NEW};
use crate::design::READY;
use crate::found::Finding;
use crate::home::{Fields, Menu};
use crate::kit::*;
use crate::state::Swarm;
use crate::world::UNNAMED;

/// Set, with whatever is in it, the end of the first start is not counted. Swarm itself looks for it too, see internal/dev/onboarded.go.
const NOT_COUNTED: &str = "SWARM_NOT_COUNTED";
/// What is said about that before it happens.
const COUNTED: &str = "Swarm counts downloads, and that somebody finished this setup. Nothing about you is in that, and nothing is counted after it.";
/// The switch beside it. Off, Swarm is never asked to count, so nothing is sent.
const COUNT_ME: &str = "Count that I finished this setup";

/// Below this the parts of a page stand below each other.
const NARROW: f32 = 640.;

#[derive(Clone, Copy, Default, PartialEq)]
pub enum Step {
    #[default]
    Start,
    Provider,
    Companion,
    Projects,
    Safety,
}

impl Step {
    const ALL: [Step; 5] = [Step::Start, Step::Provider, Step::Companion, Step::Projects, Step::Safety];

    /// What the person reads, and what the app keeps.
    fn name(self) -> &'static str {
        ["Start", "Provider", "Companion", "Projects", "Safety"][self as usize]
    }

    fn of(name: &str) -> Step {
        Step::ALL.into_iter().find(|s| s.name() == name).unwrap_or_default()
    }

    fn before(self) -> Option<Step> {
        (self as usize).checked_sub(1).map(|i| Step::ALL[i])
    }
}

/// How far somebody new is.
#[derive(Default)]
pub struct First {
    /// It is known that they are new, and it goes on until they are at the companion.
    goes: bool,
    pub step: Step,
    /// Nobody could think when this last looked at the providers on their page. So one that can has just been connected.
    lacks: bool,
    /// The one that has just been connected: the next page says it.
    connected: Option<String>,
    pub finding: Finding,
    /// They want to build something that is not there yet.
    pub begins: bool,
}

impl App {
    /// Something is different while the first start is not over. It is only for who begins with an empty Swarm and has no server.
    /// That is kept, because later nothing tells them from who has used it for long.
    pub fn first_start(&mut self, cx: &mut Context<Self>) {
        if !self.all.servers().is_empty() {
            let there = self.all.iter().any(|on| on.read(cx).loaded) || self.all.iter().all(|on| on.read(cx).trouble().is_some());
            if there {
                self.enter(cx);
            }
            return;
        }
        if self.first.goes {
            return self.see_provider(cx);
        }
        let s = self.all.here().read(cx);
        if !s.loaded {
            return;
        }
        let w = s.world();
        let empty = w.projects.is_empty() && w.companion_name() == UNNAMED && s.designs.as_ref().is_some_and(|d| d.worn.is_none());
        let new = s.is_untouched() && self.known.companion_step.unwrap_or(empty && !self.look().skipped);
        if !new {
            return self.enter(cx);
        }
        self.known.change(|k| k.companion_step = Some(true));
        self.first.goes = true;
        self.go_step(Step::of(&self.known.step), cx);
    }

    /// Once somebody can think it goes on by itself, but not if that was so when they came to the page.
    fn see_provider(&mut self, cx: &mut Context<Self>) {
        let s = self.all.here().read(cx);
        if self.first.step != Step::Provider || s.providers.is_empty() || s.connecting.signing.is_some() || s.connecting.asking.is_some() {
            return;
        }
        if !s.is_ready() {
            self.first.lacks = true;
        } else if self.first.lacks {
            let name = s.connecting.fresh.clone().or_else(|| s.providers.iter().find(|(_, p)| p.ready && !p.voice_only).map(|(name, _)| name.clone()));
            self.go_step(Step::Companion, cx);
            if let Some(name) = &name {
                self.knows_use(&self.all.here().clone(), name, cx);
            }
            self.first.connected = name;
        }
    }

    pub fn go_step(&mut self, step: Step, cx: &mut Context<Self>) {
        self.keep_chosen_name(cx);
        (self.keying, self.picking, self.removing, self.more, self.menu) = (None, None, None, false, Menu::Closed);
        (self.first.step, self.first.lacks, self.first.connected, self.first.finding) = (step, false, None, Finding::default());
        self.first.begins &= step == Step::Safety;
        self.scroll = Default::default();
        self.known.change(|k| k.step = step.name().into());
        self.making = step == Step::Companion;
        self.character.fields = self.making.then(|| Fields::new(self.theme, cx));
        self.fill_name(cx);
        let counted = !self.trial && std::env::var_os(NOT_COUNTED).is_none();
        self.all.here().clone().update(cx, |s, cx| {
            s.refused.clear();
            match step {
                Step::Projects => s.find_repositories(cx),
                Step::Safety if counted => s.ask_counts(cx),
                _ => {}
            }
        });
        self.first_start(cx);
        cx.notify();
    }

    /// Without the questions that are left. Auto or Bypass is then on the page of the companion.
    fn skip_first(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.set_look(|l| l.skipped = true, cx);
        self.known.change(|k| k.safety = true);
        self.end_first(window, cx);
    }

    /// After the last question.
    fn finish_first(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if self.is_counted(cx) && !self.known.uncounted {
            self.all.here().clone().update(cx, |s, cx| s.count(cx));
        }
        let begins = self.first.begins;
        self.end_first(window, cx);
        if begins {
            self.start_with(NEW, window, cx);
        }
    }

    fn end_first(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.keep_first_name(cx);
        self.settled(cx);
        self.open_companion(window, cx);
    }

    /// The companion gets the name that was in sight, also if the person changed nothing.
    pub fn keep_first_name(&mut self, cx: &mut Context<Self>) {
        let name = self.character.fields.as_ref().map_or_else(|| self.name_to_be(cx), |f| f.called(cx).0);
        if self.first.goes && name != self.all.here().read(cx).world().companion_name() {
            self.call_it(name, cx);
        }
    }

    /// Whether the end of this will be counted, unless the person turns that off there. Nothing is counted that was not said before, so this also decides whether that is there.
    fn is_counted(&self, cx: &gpui::App) -> bool {
        let s = self.all.here().read(cx);
        s.counts && s.is_ready()
    }

    /// What stands in the field for the name until the person writes another one: the character has one already.
    pub fn name_to_be(&self, cx: &gpui::App) -> String {
        let name = self.character_on(cx).read(cx).world().companion_name();
        match () {
            _ if !self.known.named.is_empty() => self.known.named.clone(),
            _ if name != UNNAMED => name,
            _ => self.character_now().map_or(name, |d| called(&d.name)),
        }
    }

    /// The person wrote a name and went on to something else.
    pub fn keep_chosen_name(&mut self, cx: &mut Context<Self>) {
        if let Some((name, true)) = self.character.fields.as_ref().map(|f| f.called(cx)) {
            self.call_it(name, cx);
        }
        self.leave_name(cx);
    }

    fn call_it(&mut self, name: String, cx: &mut Context<Self>) {
        self.known.change(|k| k.named = name.clone());
        self.send_name(cx);
    }

    /// One of the ready ones. Its name comes along, unless the person gave the companion one of their own.
    pub fn choose_ready(&mut self, text: &str, cx: &mut Context<Self>) {
        if !self.can_change_character(cx) {
            return;
        }
        if self.making {
            self.keep_chosen_name(cx);
        }
        let follows = self.making && self.character_now().is_some_and(|d| called(&d.name) == self.name_to_be(cx));
        self.choose_character(text.into(), None, cx);
        if follows {
            self.call_it(ready_name(text), cx);
            self.fill_name(cx);
        }
    }

    /// With what is chosen now.
    pub fn take_companion(&mut self, cx: &mut Context<Self>) {
        self.keep_first_name(cx);
        self.go_step(Step::Projects, cx);
    }

    fn keep_ready(&mut self, cx: &mut Context<Self>) {
        self.choose_character(READY[0].into(), None, cx);
        self.call_it(ready_name(READY[0]), cx);
        self.go_step(Step::Projects, cx);
    }

    pub fn onboarding(&mut self, window: &Window, cx: &mut Context<Self>) -> AnyElement {
        let t = self.theme;
        let wide = f32::from(window.viewport_size().width);
        // In numbers: with only a most, GPUI takes the height of the text for another width, and the end is cut off.
        let all = (wide - 56.).min(720.);
        let step = self.first.step;
        let (page, foot) = match step {
            Step::Start => (self.start_page(all, cx), None),
            Step::Provider => self.provider_page(all, cx),
            Step::Companion => self.companion_page((wide - 56.).min(780.), f32::from(crate::bar::room(window).height), cx),
            Step::Projects => self.projects_page(all, cx),
            Step::Safety => self.safety_page(all, cx),
        };
        let back = step.before().map(|to| link(&t, "step-back", "‹ Back").on_click(cx.listener(move |a, _, _, cx| a.go_step(to, cx))));
        // Who has a server is not new, and goes straight on.
        let server = match &self.menu {
            Menu::Add(name) => Some(panel(&t).absolute().top(px(46.)).right(px(12.)).w(px(320.)).p(px(14.)).border_color(t.strong).occlude().child(self.add_box(name, cx))),
            _ => None,
        };
        let early = matches!(step, Step::Start | Step::Provider);
        let add = link(&t, "add", "Add a server").on_click(cx.listener(|a, _, window, cx| a.ask_server(window, cx)));
        let skip = link(&t, "leave", "Skip for now").on_click(cx.listener(|a, _, window, cx| a.skip_first(window, cx)));
        let top = row().flex_none().px(px(12.)).pt(px(12.)).child(self.name()).children(back).child(div().flex_1()).when(early && !self.trial, |d| d.child(add)).when(early, |d| d.child(skip));
        let names = Step::ALL[1..].iter().map(|s| {
            let here = *s == step;
            let color = if here { t.text } else if (*s as usize) < step as usize { t.muted } else { t.faint };
            div().px(px(9.)).py(px(2.)).rounded(t.round(6.)).text_size(px(13.)).line_height(px(19.)).text_color(color).when(here, |d| d.bg(t.pick).font_weight(FontWeight::BOLD)).child(s.name())
        });
        // Not above the box to write in, which is not there: so whatever is in the way of Swarm itself is said here.
        let way = self.no_way(self.all.here(), cx).filter(|_| step != Step::Start);
        col()
            .size_full()
            .relative()
            .track_focus(&self.focus)
            .child(top)
            .when(step != Step::Start, |d| d.child(row().flex_none().justify_center().gap(px(4.)).pt(px(2.)).pb(px(6.)).children(names)))
            .child(
                div().id("first-start").flex_1().min_h_0().overflow_y_scroll().track_scroll(&self.scroll).flex().flex_col().child(col().flex_none().w(px(wide)).my_auto().items_center().py(px(16.)).child(page)),
            )
            .when(way.is_some() || foot.is_some(), |d| d.child(col().flex_none().items_center().gap(px(12.)).px(px(28.)).pt(px(12.)).pb(px(18.)).children(way.map(|d| d.w(px(all.min(560.))))).children(foot)))
            .children(server)
            .into_any_element()
    }

    /// The companion beside what it says.
    pub fn with_me(&self, all: f32, name: &'static str, about: &str) -> Div {
        let t = self.theme;
        let (side, gap) = if all < NARROW { (76., 12.) } else { (110., 20.) };
        row()
            .gap(px(gap))
            .child(div().flex_none().size(px(side)).child(self.character.stage.clone()))
            .child(col().flex_none().w(px(all - side - gap)).gap(px(5.)).child(title(&t, name)).child(body(&t, about.to_string())))
    }

    fn start_page(&self, all: f32, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let wide = px(all.min(480.));
        col()
            .items_center()
            .gap(px(14.))
            .child(div().flex_none().size(px(210.)).child(self.character.stage.clone()))
            .child(title(&t, format!("Hi, I'm {}", self.name_to_be(cx))))
            .child(body(&t, "You tell me what you want done, in any of your projects. I start the work, keep an eye on it, and tell you when something needs you.").w(wide).text_center())
            .child(small(&t, "Four short questions, and we can begin."))
            .child(button(&t, "lets-start", "Let's start", true, true).on_click(cx.listener(|a, _, _, cx| a.go_step(Step::Provider, cx))))
    }

    fn provider_page(&self, all: f32, cx: &Context<Self>) -> (Div, Option<Div>) {
        let t = self.theme;
        let here = self.all.here();
        let ready = here.read(cx).is_ready();
        let name = if ready { "I can think with this" } else { "I need an AI to think with" };
        let page = col().w(px(all)).gap(px(22.)).child(self.with_me(all, name, "One is enough. You can add others later, in the settings.")).child(self.providers(here, true, cx).w(px(all)));
        let go = || button(&t, "with-this", "Go on", true, true).on_click(cx.listener(|a, _, _, cx| a.go_step(Step::Companion, cx)));
        (page, ready.then(|| row().child(go())))
    }

    /// What can be chosen is that of the settings, in home/character.rs.
    fn companion_page(&self, all: f32, high: f32, cx: &Context<Self>) -> (Div, Option<Div>) {
        let t = self.theme;
        let narrow = all < NARROW;
        let side = if narrow { 150. } else { (all * 0.32).clamp(190., 250.) };
        let large = if narrow { 130. } else { side.min(high - 460.).max(130.) };
        let picture = div().flex_none().size(px(large)).child(self.character.stage.clone());
        // Its line is there before it says something, so that nothing moves then.
        let named = col().flex_none().w(px(side)).items_center().gap(px(6.)).child(small(&t, "My name")).child(self.character_name(side, true, cx)).child(div().w(px(side)).min_h(px(19.)).children(self.character_says()));
        // In numbers, so that the rows of the gallery are as high as they are.
        let room = if narrow { all } else { all - side - 36. };
        let gallery = div().flex_none().w(px(room.min(490.))).when(!self.can_change_character(cx), |d| d.opacity(0.5)).child(self.ready_ones(cx));
        let me = if narrow { row().justify_center().gap(px(16.)).child(picture).child(named) } else { col().flex_none().w(px(side)).items_center().gap(px(10.)).child(picture).child(named) };
        let words = |text: &'static str| body(&t, text).w(px(all.min(640.))).text_center();
        let page = col()
            .w(px(all))
            .items_center()
            .gap(px(20.))
            .children(self.connected_line(all.min(600.), cx))
            .child(
                col()
                    .items_center()
                    .gap(px(6.))
                    .child(title(&t, "This is me. Want to change that?").text_center())
                    .child(words("It is only how I look and what you call me. You find it again in the settings."))
                    .child(words("You can ask me for another look any time, even one of your own if my AI sees pictures.")),
            )
            .child(if narrow { col().items_center().gap(px(16.)).child(me).child(gallery) } else { row().items_start().justify_center().gap(px(36.)).child(me).child(gallery) });
        let name = self.character.fields.as_ref().map_or(String::new(), |f| f.called(cx).0);
        let pip = ready_name(READY[0]);
        let same = self.character.text == READY[0] && name == pip;
        let go = button(&t, "take-companion", if same { format!("Keep {pip}") } else { format!("Go on with {name}") }, true, true).on_click(cx.listener(|a, _, _, cx| a.take_companion(cx)));
        let keep = (!same).then(|| link(&t, "keep-ready", format!("Keep {pip}")).on_click(cx.listener(|a, _, _, cx| a.keep_ready(cx))));
        (page, Some(row().flex_wrap().justify_center().gap(px(10.)).child(go).children(keep)))
    }

    /// That it worked, and what that means, such as whose plan is used.
    fn connected_line(&self, wide: f32, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let p = self.all.here().read(cx).providers.get(self.first.connected.as_ref()?)?;
        let (name, about) = p.in_use.as_ref().filter(|u| !u.title.is_empty()).map_or((format!("{} is connected", p.name), ""), |u| (u.title.clone(), &u.about));
        let said = col().flex_none().w(px(wide - 22.)).child(div().text_size(px(14.)).line_height(px(20.)).font_weight(FontWeight::BOLD).child(name)).when(!about.is_empty(), |d| d.child(small(&t, about.to_string()).text_color(t.muted)));
        Some(row().items_start().gap(px(10.)).child(div().flex_none().w(px(12.)).text_size(px(14.)).line_height(px(20.)).text_color(t.ok).child("✓")).child(said))
    }

    fn safety_page(&self, all: f32, cx: &Context<Self>) -> (Div, Option<Div>) {
        let t = self.theme;
        let here = self.all.here();
        let s = here.read(cx);
        let page = col()
            .w(px(all))
            .gap(px(20.))
            .child(self.with_me(all, "How careful shall we be?", &risk(s)))
            .child(self.permissions(here, Some(all), cx).w(px(all)))
            .when(!s.refused.is_empty(), |d| d.child(small(&t, s.refused.clone()).text_color(t.err)))
            .child(small(&t, "You can change it any time, at the box where you write to me."));
        let go = button(&t, "finish", if s.bypass() { "Go on with Bypass" } else { "Go on with Auto" }, true, true).on_click(cx.listener(|a, _, window, cx| a.finish_first(window, cx)));
        // With the button, so that it is in sight however low the window is.
        let counted = self.is_counted(cx).then(|| self.counted_line(all, cx));
        (page, Some(col().items_center().gap(px(12.)).children(counted).child(go)))
    }

    /// What is counted, with the switch for it.
    fn counted_line(&self, all: f32, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let said = |wide: f32| small(&t, COUNTED).flex_none().w(px(wide)).text_color(t.muted);
        let on = !self.known.uncounted;
        let switch = switch(&t, "count-me", COUNT_ME, on).on_click(cx.listener(move |a, _, _, cx| {
            a.known.change(|k| k.uncounted = on);
            cx.notify();
        }));
        if all < NARROW { col().items_center().gap(px(6.)).child(said(all.min(560.)).text_center()).child(switch) } else { row().gap(px(16.)).child(said(430.)).child(switch) }
    }

    /// On the page of the companion, for who skipped the first start.
    pub fn safety_later(&self, wide: f32, cx: &Context<Self>) -> Option<Div> {
        let own = self.known.safety && self.swarm == *self.all.here();
        own.then(|| col().w(px(wide)).gap(px(10.)).pt(px(8.)).child(body(&self.theme, risk(self.swarm.read(cx)))).child(self.permissions(&self.swarm, Some(wide), cx)))
    }
}

fn risk(s: &Swarm) -> String {
    format!("Agents run commands on {}, as you. When one could do harm:", s.place.computer())
}

/// What somebody with this character is called.
fn called(name: &str) -> String {
    name.chars().take(NAMED).collect()
}

fn ready_name(text: &str) -> String {
    called(text.lines().find_map(|l| l.strip_prefix("name:")).unwrap_or_default().trim())
}
