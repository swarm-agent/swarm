//! Who hears and who speaks on one computer, which voice it is, and a button to try each. All
//! names come from Swarm.

use gpui::prelude::*;
use gpui::{Context, Div, Entity, FontWeight, HighlightStyle, SharedString, StyledText, div, px};
use serde_json::json;

use crate::app::App;
use crate::computers::key;
use crate::kit::*;
use crate::permit::sentence;
use crate::state::Swarm;
use crate::swarm::{Provider, VoiceModel, VoiceState};
use crate::talk::To;

/// So many voices are shown before somebody asks for more.
const FEW: usize = 12;
const SAMPLE: &str = "Hello. This is how I sound when I read an answer to you.";

#[derive(Clone, Copy, PartialEq)]
enum What {
    Hear,
    Speak,
}

impl What {
    fn key(self) -> &'static str {
        match self {
            What::Hear => "hear",
            What::Speak => "speak",
        }
    }

    fn models(self, p: &Provider) -> &[VoiceModel] {
        match self {
            What::Hear => &p.hears,
            What::Speak => &p.speaks,
        }
    }
}

impl Swarm {
    fn set_voice(&mut self, what: What, provider: &str, model: &str, voice: &str, cx: &mut Context<Self>) {
        let mut v = json!({"provider": provider, "model": model});
        if !voice.is_empty() {
            v["voice"] = json!(voice);
        }
        self.refused.clear();
        let n = self.ask_voices();
        self.asked(cx, move |api| {
            api.set(what.key(), v)?;
            api.voices()
        }, move |s, got, _| match got {
            Ok(v) => s.got_voices(n, Ok(v)),
            Err(e) => s.refused = e,
        })
        .detach();
    }
}

impl App {
    pub fn voice(&self, on: &Entity<Swarm>, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = on.read(cx);
        let all = col().relative().gap(px(8.)).child(self.shown.keep(key(on, "voice"), self.talk.wanted, self.scrolls()));
        if s.example.is_some() {
            return all.child(small(&t, "This is an example, so nobody hears or speaks."));
        }
        match &s.voices {
            None => all.child(small(&t, "Asking who can.")),
            Some(Err(why)) => all.child(small(&t, sentence(why))),
            Some(Ok(v)) => all.child(self.one_voice(on, What::Hear, &v.hear, cx)).child(self.one_voice(on, What::Speak, &v.speak, cx)),
        }
        .children(self.talk.trouble().map(|why| small(&t, why).text_color(t.err)))
    }

    fn one_voice(&self, on: &Entity<Swarm>, what: What, now: &VoiceState, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let s = on.read(cx);
        let (name, about) = match what {
            What::Hear => ("Hears you", "Writes what you say into the box. Nothing is sent by itself."),
            What::Speak => ("Speaks to you", "Reads an answer aloud when you ask for it."),
        };
        let to = To::Trial(on.clone());
        let test = now.ready.then(|| match what {
            What::Hear => {
                let (hears, to) = (self.talk.hears(&to), to.clone());
                self.choice("try-hear", if hears { "Stop" } else { "Try it" }, false).on_click(cx.listener(move |a, _, window, cx| a.listen(to.clone(), window, cx)))
            }
            What::Speak => {
                self.speaker("try-speak", "Try it", key(on, "try"), SAMPLE.into(), Some(on.clone()), cx).px(px(11.)).bg(t.fill).border_1().border_color(t.frame).text_color(t.muted)
            }
        });
        let head = row()
            .gap(px(12.))
            .child(col().flex_1().min_w_0().child(div().text_size(px(15.)).font_weight(FontWeight::BOLD).child(name)).child(small(&t, about)))
            .children(test);

        let chips = || div().flex().flex_wrap().gap(px(6.));
        let ready: Vec<_> = s.providers.iter().filter(|(_, p)| p.ready && !what.models(p).is_empty()).collect();
        let models = ready.iter().enumerate().map(|(i, (id, p))| {
            let list = what.models(p).iter().enumerate().map(|(k, m)| {
                let is = now.provider == **id && now.model == m.id;
                let (on, id, model) = (on.clone(), id.to_string(), m.id.clone());
                // Another model of the same provider keeps the voice.
                let voice = if now.provider == id { now.voice.clone() } else { String::new() };
                self.choice((what.key(), i * 1000 + k), m.name.clone(), is).on_click(cx.listener(move |_, _, _, cx| on.update(cx, |s, cx| s.set_voice(what, &id, &model, &voice, cx))))
            });
            col().gap(px(5.)).child(small(&t, p.name.clone())).child(chips().children(list))
        });

        let voices = (what == What::Speak && now.ready).then(|| s.providers.get(&now.provider)).flatten().filter(|p| !p.voices.is_empty()).map(|p| {
            let one = |i: usize, id: String, name: SharedString, about: String| {
                let (on, provider, model, is) = (on.clone(), now.provider.clone(), now.model.clone(), now.voice == id);
                self.choice(("voice", i), name, is)
                    .when(!about.is_empty(), |d| d.tooltip(self.tip(&about)))
                    .on_click(cx.listener(move |_, _, _, cx| on.update(cx, |s, cx| s.set_voice(what, &provider, &model, &id, cx))))
            };
            let all = self.all_voices || p.voices.len() <= FEW + 1;
            // The chosen one is always in sight.
            let list = p.voices.iter().enumerate().filter(|(i, v)| all || *i < FEW || v.id == now.voice);
            let more = (!all).then(|| {
                link(&t, "all-voices", format!("Show all {}", p.voices.len())).text_color(t.accent).on_click(cx.listener(|a, _, _, cx| {
                    a.all_voices = true;
                    cx.notify();
                }))
            });
            let first = one(0, String::new(), "Usual".into(), String::new());
            col().gap(px(5.)).child(small(&t, "Voice")).child(chips().child(first).children(list.map(|(i, v)| one(i + 1, v.id.clone(), v.name.clone().into(), v.about.clone()))).children(more))
        });

        // Who could do it, once connected.
        let could = (!now.ready).then(|| s.providers.iter().filter(|(_, p)| !p.ready && p.can.iter().any(|c| c == what.key())).collect::<Vec<_>>()).filter(|l| !l.is_empty()).map(|list| {
            chips().children(list.into_iter().enumerate().map(|(i, (id, p))| {
                let (on, id) = (on.clone(), id.clone());
                button(&t, (if what == What::Hear { "to-hear" } else { "to-speak" }, i), format!("Connect {}", p.name), false, true).on_click(cx.listener(move |a, _, window, cx| a.connect(&on, &id, window, cx)))
            }))
        });
        let (sure, guess) = &self.talk.tried;
        let heard = (what == What::Hear && !(sure.is_empty() && guess.is_empty())).then(|| {
            // One text, so that a mark in the guess stays with the word before it.
            let sure = sure.trim_start();
            let pale = HighlightStyle { color: Some(t.faint), ..Default::default() };
            div().text_size(px(15.)).line_height(px(22.)).child(StyledText::new(format!("{sure}{guess}")).with_highlights((!guess.is_empty()).then(|| (sure.len()..sure.len() + guess.len(), pale))))
        });
        panel(&t)
            .p(px(16.))
            .gap(px(12.))
            .child(head)
            .when(!now.ready, |d| d.child(small(&t, sentence(&now.problem)).text_color(if now.provider.is_empty() { t.muted } else { t.err })))
            .children(could)
            .children(models)
            .children(voices)
            .children(self.listening(&to).filter(|_| what == What::Hear))
            .children(heard)
    }
}
