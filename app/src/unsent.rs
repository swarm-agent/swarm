//! Enter never does nothing: what is in the box goes where the person sees that it goes, or a line at the box says why not
//! and the words stay. That line outlasts the reason, so that nobody finds their words there without one. It goes with
//! the words. What was sent and may not have arrived is said here too.

use std::time::{Duration, Instant};

use gpui::prelude::*;
use gpui::{Context, Div, px};

use crate::app::App;
use crate::dropped::{Dropped, names};
use crate::kit::*;
use crate::questions::Goes;
use crate::remote::Line;
use crate::state::Swarm;
use crate::swarm::{CUT, SILENT};

/// Whoever presses Enter so soon after the app went to another conversation by itself still means the one before.
pub const UNSEEN: Duration = Duration::from_secs(1);

/// Why the words are still in the box.
pub struct Kept {
    line: String,
    /// The app went to another conversation by itself, while they were in the box already.
    moved: Option<Instant>,
}

impl App {
    /// Why what is in the box cannot go now, for a line that still holds when that is over.
    fn why_not(&self, cx: &Context<Self>) -> Option<String> {
        let s = self.swarm.read(cx);
        let there = self.all.there(&self.swarm, cx);
        match self.box_goes(cx) {
            Goes::Answer(on, _) if !on.read(cx).is_up() => return Some(format!("{} did not answer", self.all.there(&on, cx))),
            Goes::Answer(..) => return None,
            Goes::Message | Goes::Over(_) => {}
        }
        let why = match &s.line {
            _ if s.example.is_some() => "this is an example".into(),
            Line::Off => format!("Swarm was not running on {there}"),
            Line::Lost(_) => format!("{there} did not answer"),
            _ if !s.is_up() || self.awaits_companion(cx) && !s.loaded => format!("{there} was not connected yet"),
            _ if self.awaits_companion(cx) => format!("Swarm on {there} knows no companion yet"),
            _ if s.is_resting() => "this companion rests".into(),
            _ if s.changing_model => "the model was just being changed".into(),
            _ if s.sending.is_some() => "your message before it was still on its way".into(),
            _ if self.voice_waits(cx) => "voice mode was not done with what came before it".into(),
            _ if s.can_send() => return None,
            _ if s.providers.is_empty() => format!("{there} had not said yet which models it has"),
            _ if s.has_no_ai() => self.no_ai(cx),
            _ => format!("its model could not be used on {there}"),
        };
        Some(why)
    }

    fn no_ai(&self, cx: &Context<Self>) -> String {
        format!("an AI has to be connected on {} first", self.all.there(&self.swarm, cx))
    }

    /// Whether what is in the box can go now. If not, the person is told.
    pub fn may_send(&mut self, cx: &mut Context<Self>) -> bool {
        if self.kept.as_ref().and_then(|k| k.moved).is_some_and(|at| at.elapsed() < UNSEEN) {
            return false; // the line says where they are
        }
        if self.was_just_over(cx) {
            cx.notify();
            return false; // the box says what they are now
        }
        let Some(why) = self.why_not(cx) else { return true };
        let then = if why == self.no_ai(cx) { " once that is done" } else { "" };
        self.keep(format!("Not sent: {why}. It is still in the box, and Enter sends it{then}."), None, cx);
        false
    }

    pub fn keep(&mut self, line: String, moved: Option<Instant>, cx: &mut Context<Self>) {
        if self.companion.says {
            eprintln!("kept {line}");
        }
        self.kept = Some(Kept { line, moved });
        cx.notify();
    }

    /// The app went to another conversation, and the person did not ask for that now.
    pub fn moved_itself(&mut self, why: String, cx: &mut Context<Self>) {
        if !self.nothing_to_send(cx) {
            self.keep(format!("{why} What you wrote was not sent: Enter sends it here."), Some(Instant::now()), cx);
        }
    }

    /// This was sent, and nobody knows whether it arrived. The person decides whether to send it again.
    pub fn may_be_lost(&mut self, text: &str, files: &[Dropped], cx: &mut Context<Self>) {
        if self.box_is_free(cx) {
            self.box_has_message(cx);
            self.dropped.files = files.to_vec();
            self.input.update(cx, |i, cx| i.set_text(text.to_string(), cx));
            if !self.is_voiced(cx) {
                let why = &self.swarm.read(cx).problem;
                let line = match ["", SILENT, CUT].contains(&why.as_str()) {
                    true => "This may not have arrived. It is in the box again, and Enter sends it.".into(),
                    false => format!("Not sent: {}. It is in the box again.", why.trim_end_matches('.')),
                };
                self.keep(line, None, cx);
            }
        } else if self.is_voiced(cx) {
            // What the person said since then is the rest of it.
            self.dropped.files.extend(files.iter().cloned());
            self.input.update(cx, |i, cx| i.set_text(format!("{text} {}", i.text().trim_start()), cx));
        } else {
            self.swarm.update(cx, |s, _| s.lies_apart(text));
        }
    }

    /// At the box.
    pub fn kept_line(&self) -> Option<Div> {
        let k = self.kept.as_ref()?;
        Some(small(&self.theme, k.line.clone()).text_color(self.theme.err).w_full().min_w_0())
    }

    /// Above the box: what may not have arrived, while there is something else in the box.
    pub fn lost_lines(&self, cx: &Context<Self>) -> Vec<Div> {
        let t = self.theme;
        let s = self.swarm.read(cx);
        let can = s.can_send() && s.sending.is_none() && !self.awaits_companion(cx);
        let line = |(i, (text, files)): (usize, (&str, &[Dropped]))| {
            let (words, files) = (text.to_string(), files.to_vec());
            let text = if text.is_empty() { names(files.iter().map(|f| f.name.as_str())) } else { format!("“{text}”") };
            let again = link(&t, ("lost", i), "Send it again").text_color(t.accent).on_click(cx.listener(move |a, _, _, cx| {
                let (words, files) = (words.clone(), files.clone());
                a.swarm.update(cx, |s: &mut Swarm, cx| s.send_with(s.open.clone(), words, files, Default::default(), cx));
            }));
            row().items_start().gap(px(8.)).child(small(&t, format!("{text} may not have arrived.")).text_color(t.err).flex_1().min_w_0()).when(can, |d| d.child(again))
        };
        s.apart().enumerate().map(line).collect()
    }
}
