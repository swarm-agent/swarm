//! The keys that work from any program, in the settings.

use gpui::prelude::*;
use gpui::{ClipboardItem, Context, Div, FontWeight, div, px};

use crate::app::App;
use crate::hotkey::{BOTH, Which};
use crate::kit::*;

impl App {
    pub fn any_keys(&self, cx: &Context<Self>) -> Div {
        let t = self.theme;
        let line = |which: Which| {
            let i = which as usize;
            let (name, about) = match which {
                Which::Request => ("Say one request to the companion", "Hold it, speak, let go. The answer comes by voice, and this window stays where it is."),
                Which::Open => ("Open the companion", "In voice mode, if somebody can hear and speak."),
            };
            let chord = self.known.chord(which);
            let choosing = self.hotkeys.choosing.filter(|(w, _)| *w == which);
            let taken = chord.is_some() && self.hotkeys.has.is_some_and(|has| !has[i]);
            let why = match choosing {
                Some((_, why)) if !why.is_empty() => why,
                None if taken => "This does not work now: another program has this key, or the keyboard does not. Choose another one.",
                _ => "",
            };
            let now = match (&choosing, &chord) {
                (Some(_), _) => "Press the new key".to_string(),
                (_, Some(c)) => c.name(),
                _ => "No key".into(),
            };
            row()
                .px(px(16.))
                .py(px(10.))
                .gap(px(8.))
                .when(i > 0, |d| d.border_t_1().border_color(t.line))
                .child(col().flex_1().min_w_0().child(div().text_size(px(14.5)).child(name)).child(small(&t, about)).when(!why.is_empty(), |d| d.child(small(&t, why).text_color(t.err))))
                .child(div().flex_none().text_size(px(14.)).font_weight(FontWeight::BOLD).text_color(if choosing.is_some() { t.accent } else { t.text }).child(now))
                .map(|d| match choosing {
                    Some(_) => d.child(link(&t, ("key-leave", i), "Cancel").on_click(cx.listener(|a, _, _, cx| a.leave_key(cx)))),
                    None => d
                        .child(link(&t, ("key-change", i), "Change").on_click(cx.listener(move |a, _, _, cx| a.new_key(which, cx))))
                        .when(chord.is_some(), |d| d.child(link(&t, ("key-off", i), "Off").on_click(cx.listener(move |a, _, _, cx| a.keep_key(which, "", cx))))),
                })
        };
        if self.hotkeys.are_there() {
            return panel(&t).children(BOTH.map(line));
        }
        if !cfg!(target_os = "linux") {
            return panel(&t).child(small(&t, "There are none on this system yet.").p(px(16.)));
        }
        // The program itself, because it can be nowhere that a desktop looks.
        let command = std::env::current_exe().map_or("swarm-app".into(), |f| f.display().to_string()) + " --request";
        let about = "Your desktop gives no program such a key. In its own settings for the keyboard you can bind one to this command: the first press begins to listen, the next one sends what you said, and one while it thinks or speaks ends that.";
        let copied = command.clone();
        let copy = link(&t, "key-command", "Copy").on_click(move |_, _, cx| cx.write_to_clipboard(ClipboardItem::new_string(copied.clone())));
        panel(&t).child(col().p(px(16.)).gap(px(8.)).child(small_words(&t, about)).child(row().gap(px(8.)).child(div().flex_1().min_w_0().text_size(px(13.)).font_family(MONO).child(command)).child(copy)))
    }
}
