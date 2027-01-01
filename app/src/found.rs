//! The repositories on this PC, and the cards on which they become projects: on the page of the first start, and in a thread
//! whose Orchestrator suggests some. No AI is needed to find them.

use futures::channel::oneshot;
use gpui::prelude::*;
use gpui::{Context, Div, Entity, Focusable, FontWeight, Stateful, Window, div, px};

use crate::app::{App, Send};
use crate::chat::working;
use crate::kit::*;
use crate::onboarding::Step;
use crate::state::{Card, Swarm, now};
use crate::text_input::TextInput;

/// Who was used in this time is ticked already.
const LATELY: i64 = 30 * 24 * 60 * 60_000;
/// So many are shown at first. Only they can be ticked already, so nothing is added that was not in sight.
const FEW: usize = 8;

/// What is open on the page.
#[derive(Default)]
pub struct Finding {
    /// The field for a folder, and why the last one was not taken.
    folder: Option<Entity<TextInput>>,
    wrong: String,
    /// All repositories are shown.
    all: bool,
}

impl Finding {
    pub fn asks(&self) -> bool {
        self.folder.is_some()
    }
}

impl Swarm {
    /// Looks again: something can be new since the app was opened.
    pub fn find_repositories(&mut self, cx: &mut Context<Self>) {
        self.make_cards();
        self.problem.clear();
        self.asked(cx, |api| api.folders(), |s, got, _| match got {
            Ok(all) => {
                s.folders = Some(all);
                s.make_cards();
            }
            Err(why) => s.problem = why,
        })
        .detach();
    }

    /// One card for each that has none.
    fn make_cards(&mut self) {
        for (i, f) in self.folders.clone().unwrap_or_default().into_iter().enumerate() {
            if self.cards.iter().any(|c| c.folders.contains(&f.name)) {
                continue;
            }
            let added = self.world().projects.iter().find(|p| p.folders.contains(&f.path)).map(|p| p.name.clone());
            let off = added.is_none() && (i >= FEW || f.used < now() - LATELY);
            let card = Card { off, added: added.is_some(), used: f.used, name: added.unwrap_or_else(|| self.free_name(&f.name)), folders: vec![f.name], ..Default::default() };
            self.cards.push(card);
        }
    }

    /// The name of the folder. No two projects have the same.
    fn free_name(&self, path: &str) -> String {
        let mut parts = path.trim_end_matches('/').rsplit('/');
        let name = parts.next().unwrap_or(path).to_string();
        let taken = |n: &str| self.cards.iter().map(|c| &c.name).chain(self.world().projects.iter().map(|p| &p.name)).any(|x| x.to_lowercase() == n.to_lowercase());
        let more = parts.next().map(|p| format!("{name} in {p}"));
        let all = [Some(name.clone()), more].into_iter().flatten().chain((2..).map(|i| format!("{name} {i}")));
        all.into_iter().find(|n| !taken(n)).unwrap_or_default()
    }

    /// Makes a project of a folder that the person named. Gives why it did not work, and nothing if it did.
    fn take_folder(&mut self, path: &str, cx: &mut Context<Self>) -> oneshot::Receiver<Option<String>> {
        let (tell, told) = oneshot::channel();
        let written = path.trim_end_matches('/').to_string();
        let path = self.full(path);
        let whole = path.trim_end_matches('/').to_string();
        let name = self.free_name(&path);
        self.adding = true;
        self.asked(cx, move |api| api.add_project(&name, "", &[path], &[]), move |s, got, _| {
            s.adding = false;
            let _ = tell.send(match got {
                Ok(p) => {
                    let folders: Vec<_> = p.folders.iter().map(|f| s.tidy(f)).collect();
                    s.cards.retain(|c| c.folders != folders);
                    s.cards.insert(0, Card { name: p.name.clone(), folders, added: true, ..Default::default() });
                    s.put_project(p);
                    None
                }
                // With the path as the person wrote it.
                Err(why) if !whole.is_empty() => Some(why.replace(&whole, &written)),
                Err(why) => Some(why),
            });
        })
        .detach();
        told
    }
}

impl App {
    fn card(&self, on: &Entity<Swarm>, i: usize, c: Card, cx: &Context<Self>) -> Stateful<Div> {
        let (t, on) = (self.theme, on.clone());
        let line = row()
            .gap(px(10.))
            .child(div().flex_1().min_w_0().text_size(px(16.)).line_height(px(23.)).font_weight(FontWeight::BOLD).child(c.name))
            .when(c.used > 0, |d| d.child(small(&t, ago(c.used)).flex_none()));
        panel(&t)
            .id(("card", i))
            .px(px(16.))
            .py(px(11.))
            .when(!c.added, |d| {
                d.cursor_pointer().hover(move |s| s.border_color(t.strong)).on_click(cx.listener(move |_, _, _, cx| {
                    on.update(cx, |s, cx| {
                        s.cards[i].off = !s.cards[i].off;
                        cx.notify();
                    })
                }))
            })
            .child(
                row().items_start().gap(px(14.)).child(tick(&t, !c.off).mt(px(2.))).child(
                    col()
                        .flex_1()
                        .min_w_0()
                        .gap(px(2.))
                        .child(line)
                        .when(!c.about.is_empty(), |d| d.child(body(&t, c.about).text_size(px(14.)).line_height(px(20.))))
                        .child(div().text_size(px(12.)).line_height(px(18.)).font_family(MONO).text_color(t.faint).child(c.folders.join("   ")))
                        .when(c.added, |d| d.child(small(&t, "✓ One of your projects").text_color(t.ok)))
                        .when(!c.error.is_empty(), |d| d.child(small(&t, c.error).text_color(t.err))),
                ),
            )
    }

    /// In a thread: the projects that its Orchestrator suggests, and the button that adds them.
    pub fn cards(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let left = s.left_out();
        let mut all = col().gap(px(10.)).children(s.cards.iter().cloned().enumerate().map(|(i, c)| self.card(&self.swarm, i, c, cx)));
        if !left.is_empty() {
            let more = left.len().saturating_sub(8);
            let mut chips = div().flex().flex_wrap().items_center().gap(px(6.)).pt(px(2.)).child(small(&t, "Left out:"));
            for (i, f) in left.into_iter().take(8).enumerate() {
                let name = f.name.rsplit('/').next().unwrap_or(&f.name).to_string();
                chips = chips.child(chip(&t, ("left", i), format!("+ {name}")).on_click(cx.listener(move |a, _, _, cx| {
                    a.swarm.update(cx, |s, cx| {
                        s.add_card(&f);
                        cx.notify();
                    })
                })));
            }
            all = all.child(chips.when(more > 0, |d| d.child(small(&t, format!("and {more} more")))));
        }
        all.child(row().pt(px(4.)).child(self.accept(&self.swarm, cx)))
    }

    /// Adds those that are ticked.
    fn accept(&self, on: &Entity<Swarm>, cx: &Context<Self>) -> Stateful<Div> {
        let s = on.read(cx);
        let n = s.cards.iter().filter(|c| !c.off && !c.added).count();
        let good = n > 0 && !s.adding;
        let label = if s.adding { "Adding".to_string() } else if n == 0 { "Add projects".into() } else { format!("Add {}", count(n, "project")) };
        let on = on.clone();
        button(&self.theme, "accept", label, true, good).when(good, |d| d.on_click(cx.listener(move |_, _, _, cx| on.update(cx, |s, cx| s.accept(cx)))))
    }

    pub fn projects_page(&self, all: f32, cx: &Context<Self>) -> (Div, Option<Div>) {
        let t = self.theme;
        let here = self.all.here();
        let s = here.read(cx);
        let f = &self.first.finding;
        let on = |id: &'static str, label: &'static str| link(&t, id, label).on_click(cx.listener(|a, _, _, cx| a.go_step(Step::Safety, cx)));
        let ask = || link(&t, "name-folder", "Name another folder").on_click(cx.listener(|a, _, window, cx| a.ask_folder(window, cx)));
        let page = col().w(px(all)).gap(px(20.));
        let wrong = (!s.problem.is_empty()).then(|| small(&t, s.problem.clone()).text_color(t.err));
        if s.cards.is_empty() {
            if s.folders.is_none() {
                let looks = s.problem.is_empty().then(|| working(&t, "looks", "Looking for them"));
                let again = (!s.problem.is_empty()).then(|| row().ml(px(-8.)).child(link(&t, "look-again", "Look again").text_color(t.accent).on_click(cx.listener(|a, _, _, cx| a.go_step(Step::Projects, cx)))));
                let page = page.child(self.with_me(all, "Where are your projects?", "I look for the Git repositories in your home folder.")).children(looks).children(wrong).children(again);
                return (page, Some(row().child(on("without", "Go on without projects"))));
            }
            let way = |id: &'static str, name: &'static str, about: &'static str| {
                panel(&t).id(id).px(px(16.)).py(px(12.)).gap(px(2.)).cursor_pointer().hover(move |s| s.border_color(t.strong)).child(div().text_size(px(15.)).line_height(px(22.)).font_weight(FontWeight::BOLD).child(name)).child(small(&t, about))
            };
            let page = page.child(self.with_me(all, "I found no repositories in your home folder", "That is no problem. We can go on in three ways:"));
            let page = match self.folder_form(cx) {
                Some(form) => page.child(form),
                None => page.child(
                    col()
                        .gap(px(8.))
                        .child(way("way-folder", "Name a folder", "You say where your code is, and it becomes a project.").on_click(cx.listener(|a, _, window, cx| a.ask_folder(window, cx))))
                        .child(way("way-new", "Start something new", "You tell me what you want to build, and I have it made.").on_click(cx.listener(|a, _, _, cx| {
                            a.first.begins = true;
                            a.go_step(Step::Safety, cx);
                        })))
                        .child(way("way-without", "Go on without projects", "You can tell me later where your code is.").on_click(cx.listener(|a, _, _, cx| {
                            a.first.begins = false;
                            a.go_step(Step::Safety, cx);
                        }))),
                ),
            };
            return (page.children(wrong), None);
        }
        let more = if f.all { 0 } else { s.cards.len().saturating_sub(FEW) };
        let list = col().gap(px(8.)).children(s.cards.iter().cloned().enumerate().take(s.cards.len() - more).map(|(i, c)| self.card(here, i, c, cx)));
        let links = row().ml(px(-8.)).when(more > 0, |d| {
            d.child(link(&t, "all-repositories", format!("Show {more} more")).on_click(cx.listener(|a, _, _, cx| {
                a.first.finding.all = true;
                cx.notify();
            })))
        });
        let form = self.folder_form(cx);
        let links = links.when(form.is_none(), |d| d.child(ask()));
        let (name, about) = match s.folders.as_ref().is_some_and(|f| f.is_empty()) {
            true => ("I know where it is now", "You can name another folder, or go on."),
            false => ("I found these on your computer", "The Git repositories in your home folder, last used first. Which ones shall be your projects?"),
        };
        let page = page.child(self.with_me(all, name, about)).child(list).child(links).children(form).children(wrong);
        let new = s.cards.iter().any(|c| !c.off && !c.added);
        // What cannot be added keeps nobody here.
        let failed = s.cards.iter().any(|c| !c.off && !c.added && !c.error.is_empty());
        let added = s.cards.iter().any(|c| c.added);
        let foot = row().flex_wrap().justify_center().gap(px(10.));
        let foot = if added && !new {
            foot.child(button(&t, "with-these", "Go on", true, true).on_click(cx.listener(|a, _, _, cx| a.go_step(Step::Safety, cx))))
        } else {
            foot.child(self.accept(here, cx)).child(if failed || added { on("without-these", "Go on without these") } else { on("without", "Go on without projects") })
        };
        (page, Some(foot))
    }

    fn folder_form(&self, cx: &Context<Self>) -> Option<Div> {
        let t = self.theme;
        let f = &self.first.finding;
        let field = f.folder.as_ref()?;
        let good = !self.all.here().read(cx).adding && !field.read(cx).text().trim().is_empty();
        Some(
            panel(&t)
                .relative()
                .child(self.shown.keep("folder".into(), true, &self.scroll))
                .px(px(16.))
                .py(px(13.))
                .gap(px(8.))
                .key_context("Composer")
                .on_action(cx.listener(|a, _: &Send, window, cx| a.give_folder(window, cx)))
                .child(div().text_size(px(15.)).line_height(px(22.)).font_weight(FontWeight::BOLD).child("Where is it?"))
                .child(row().px(px(10.)).py(px(7.)).rounded(t.round(8.)).bg(t.bg).border_1().border_color(t.strong).overflow_hidden().text_size(px(14.)).child(field.clone()))
                .child(small(&t, "It has to be a Git repository."))
                .when(!f.wrong.is_empty(), |d| d.child(small(&t, crate::permit::sentence(&f.wrong)).text_color(t.err)))
                .child(
                    row()
                        .gap(px(8.))
                        .child(button(&t, "give-folder", "Take this folder", true, good).when(good, |d| d.on_click(cx.listener(|a, _, window, cx| a.give_folder(window, cx)))))
                        .child(link(&t, "folder-not", "Cancel").on_click(cx.listener(|a, _, window, cx| a.close_folder(window, cx)))),
                ),
        )
    }

    fn ask_folder(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let colors = self.theme.input();
        let field = cx.new(|cx| TextInput::new("~/code/shop", colors, cx).one_line());
        cx.observe(&field, |_, _, cx| cx.notify()).detach();
        window.focus(&field.focus_handle(cx));
        (self.first.finding.folder, self.first.finding.wrong) = (Some(field), String::new());
        cx.notify();
    }

    pub fn close_folder(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.first.finding.folder = None;
        window.focus(&self.focus);
        cx.notify();
    }

    fn give_folder(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let Some(field) = self.first.finding.folder.clone() else { return };
        let here = self.all.here().clone();
        let path = field.read(cx).text().trim().to_string();
        if path.is_empty() || here.read(cx).adding {
            return;
        }
        self.first.finding.wrong.clear();
        let asked = here.update(cx, |s, cx| s.take_folder(&path, cx));
        cx.spawn_in(window, async move |this, cx| {
            let wrong = asked.await.unwrap_or_default();
            let _ = this.update_in(cx, |a, window, cx| match wrong {
                _ if a.first.finding.folder.as_ref() != Some(&field) => {}
                Some(why) => {
                    a.first.finding.wrong = why;
                    cx.notify();
                }
                None => a.close_folder(window, cx),
            });
        })
        .detach();
        cx.notify();
    }

    /// The field has the colors of the theme.
    pub fn folder_field(&self) -> Option<&Entity<TextInput>> {
        self.first.finding.folder.as_ref()
    }
}
