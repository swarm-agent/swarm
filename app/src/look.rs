//! Theme, font and the person's own themes are the same in Swarm and in every app: those of the computer whose companion is
//! shown, so that it can change them. docs/api.md says what Swarm does, under "How the app looks".
//!
//! Beside the look the app keeps what Swarm had when the two were last the same. What is different from that the person changed
//! here, and only that is sent. So nothing goes back and forth, and what they did while Swarm was away gets there later.

use std::time::Duration;

use gpui::{Context, Task};
use serde::{Deserialize, Serialize};

use crate::app::App;
use crate::state::{Look, OWN, Own};
use crate::swarm::{CUT, SILENT};

/// So long after the last change in the form of a theme it is sent: each one that Swarm gets is one step back.
const LET_GO: Duration = Duration::from_secs(2);
/// If Swarm did not answer it is asked again after this.
const AGAIN: Duration = Duration::from_secs(3);

/// What of the look Swarm keeps too, in the same form.
#[derive(Clone, Debug, Default, PartialEq, Deserialize, Serialize)]
#[serde(default)]
pub struct Style {
    pub theme: String,
    pub font: String,
    pub own: Vec<Own>,
}

/// As Swarm gives it. Without a style nobody told it one yet.
#[derive(Clone, Deserialize)]
pub struct KeptStyle {
    pub seq: i64,
    pub look: Option<Style>,
}

impl Look {
    pub fn style(&self) -> Style {
        let theme = if self.theme.is_empty() { "graphite" } else { &self.theme };
        Style { theme: theme.into(), font: self.font.clone(), own: self.own.clone() }
    }

    fn put_on(&mut self, s: Style) {
        (self.theme, self.font, self.own) = (s.theme, s.font, s.own);
    }
}

impl Style {
    fn find(&self, id: &str) -> Option<&Own> {
        self.own.iter().find(|o| o.id == id)
    }

    /// What Swarm can take. Themes that have no room there stay in the app, and go there once there is some.
    fn that_fits(mut self) -> Style {
        self.own.truncate(OWN);
        self
    }
}

/// What Swarm has, with what the person changed here since it had `base`. If the two were never the same, that is only their
/// own themes: how it looks is up to Swarm then.
fn changed(base: Option<&Style>, mine: &Style, theirs: &Style) -> Style {
    let had = |id: &str| base.and_then(|b| b.find(id));
    let mut new = theirs.clone();
    // Deleted here, and still as it was.
    new.own.retain(|o| mine.find(&o.id).is_some() || had(&o.id) != Some(o));
    let mut theme = mine.theme.clone();
    for o in &mine.own {
        let was = had(&o.id);
        if was == Some(o) {
            continue;
        }
        match new.own.iter_mut().find(|n| n.id == o.id) {
            Some(n) if n == o => {}
            // Apps before this one only counted, so two themes can have the same ID. Its colors make one that is the same each time.
            Some(n) if was.is_none_or(|w| w.name != n.name) => {
                let id = format!("own{}{}{}", o.bg, o.text, o.accent).replace('#', "-");
                if theme == o.id {
                    theme = id.clone();
                }
                if new.find(&id).is_none() {
                    new.own.push(Own { id, ..o.clone() });
                }
            }
            Some(n) => *n = o.clone(),
            None => new.own.push(o.clone()),
        }
    }
    if let Some(b) = base {
        if b.theme != mine.theme {
            new.theme = theme;
        }
        if b.font != mine.font {
            new.font = mine.font.clone();
        }
    }
    // Deleted on one side and put on at the other.
    if new.find(&new.theme).is_none()
        && let Some(o) = theirs.find(&new.theme).or_else(|| mine.find(&new.theme))
    {
        new.own.push(o.clone());
    }
    new
}

/// What goes on between the app and Swarm.
#[derive(Default)]
pub struct Looks {
    sending: bool,
    /// The person may still be changing a color or a name.
    held: Option<Task<()>>,
    /// What Swarm did not take, and why. The app shows it all the same.
    refused: Option<(Style, String)>,
}

impl App {
    /// Shows what Swarm keeps, and sends what the person changed here. An older Swarm, or one that never answered, says
    /// nothing: then it is all as the app has it.
    pub fn follow_look(&mut self, cx: &mut Context<Self>) {
        let on = self.companion_on(cx).clone();
        let s = on.read(cx);
        let Some(kept) = s.look.as_ref().map(|k| &k.look).filter(|_| !self.looks.sending) else { return };
        if let Some(theirs) = kept.as_ref().filter(|k| self.known.look_there.as_ref() != Some(k)) {
            let mine = self.look().style();
            let new = changed(self.known.look_there.as_ref(), &mine, theirs);
            self.known.change(|k| {
                k.look.get_or_insert_default().put_on(new.clone());
                k.look_there = Some(theirs.clone());
            });
            if new != mine {
                self.show_look(cx);
            }
        }
        let s = on.read(cx);
        let to = self.look().style().that_fits();
        if s.look.as_ref().is_some_and(|k| k.look.as_ref() == Some(&to)) {
            self.looks.refused = None;
            return;
        }
        if !s.is_up() || self.looks.held.is_some() || self.looks.refused.as_ref().is_some_and(|r| r.0 == to) {
            return;
        }
        self.looks.sending = true;
        let asks = on.update(cx, |s, cx| s.keep_look(to.clone(), cx));
        cx.spawn(async move |this, cx| {
            asks.await;
            let Ok(why) = on.update(cx, |s, _| s.look_problem.take()) else { return };
            // It may have arrived. The same again changes nothing then.
            let lost = why.as_ref().is_some_and(|w| w == SILENT || w == CUT);
            if lost {
                cx.background_executor().timer(AGAIN).await;
            }
            let _ = this.update(cx, |a, cx| {
                a.looks.sending = false;
                a.looks.refused = None;
                match why {
                    None => a.known.change(|k| k.look_there = Some(to.clone())),
                    Some(why) if !lost => a.looks.refused = Some((to, why)),
                    Some(_) => {}
                }
                a.follow_look(cx);
                cx.notify();
            });
        })
        .detach();
    }

    /// The person is changing a color or a name: it is sent once they let go.
    pub fn hold_look(&mut self, cx: &mut Context<Self>) {
        self.looks.held = Some(cx.spawn(async move |this, cx| {
            cx.background_executor().timer(LET_GO).await;
            let _ = this.update(cx, |a, cx| {
                a.looks.held = None;
                a.follow_look(cx);
            });
        }));
    }

    /// Why the companion does not know the look that is on.
    pub fn look_refused(&self) -> Option<String> {
        self.looks.refused.as_ref().map(|(_, why)| format!("Only this app has this look, as Swarm did not take it: {why}"))
    }
}
