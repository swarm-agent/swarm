//! Small pictures for buttons, drawn with lines on a square of 16. GPUI takes only their shape: the color is that of the text.

use std::borrow::Cow;

use gpui::prelude::*;
use gpui::{AssetSource, Hsla, SharedString, Svg, px, svg};

const ALL: [(&str, &str); 16] = [
    ("closed", r#"<path d="M6.2 4.2 10 8l-3.8 3.8"/>"#),
    ("open", r#"<path d="M4.2 6.2 8 10l3.8-3.8"/>"#),
    ("now", r#"<path d="M1.5 8.5h2.8l2.2-5.3 3 9.6 2.1-4.3h2.9"/>"#),
    ("files", r#"<path d="M1.9 4.4c0-.7.5-1.2 1.2-1.2h2.8l1.5 1.7h5.5c.7 0 1.2.5 1.2 1.2v5.6c0 .7-.5 1.2-1.2 1.2H3.1c-.7 0-1.2-.5-1.2-1.2z"/>"#),
    ("file", r#"<path d="M4 1.9h5l3.2 3.2v9H4zM8.8 2.1v3.2H12"/>"#),
    ("archive", r#"<path d="M2 3h12v3H2zM3 6v6c0 .6.4 1 1 1h8c.6 0 1-.4 1-1V6M6.4 8.8h3.2"/>"#),
    ("automations", r#"<circle cx="8" cy="8" r="6"/><path d="M8 4.6V8l2.3 1.5"/>"#),
    ("usage", r#"<path d="M3.2 13V9M8 13V3.2M12.8 13V6.4"/>"#),
    ("settings", r#"<path d="M1.8 4.8h6.6M12.2 4.8h2M1.8 11.2h2M7.6 11.2h6.6"/><circle cx="10.3" cy="4.8" r="1.8"/><circle cx="5.7" cy="11.2" r="1.8"/>"#),
    ("pin", r#"<path d="M5.4 2.2h5.2M6.2 2.2v4L4 8.6v1.2h8V8.6L9.8 6.2v-4M8 9.8V14"/>"#),
    ("unpin", r#"<path fill="black" d="M6.2 2.2v4L4 8.6v1.2h8V8.6L9.8 6.2v-4z"/><path d="M5.4 2.2h5.2M8 9.8V14"/>"#),
    ("play", r#"<path fill="black" d="M5.2 3.6v8.8L12 8z"/>"#),
    ("minimize", r#"<path d="M3.5 8h9"/>"#),
    ("maximize", r#"<path d="M3.8 3.8h8.4v8.4H3.8z"/>"#),
    ("restore", r#"<path d="M3.2 5.8h7v7h-7zM5.8 5.6V3.2h7v7h-2.4"/>"#),
    ("close", r#"<path d="M4 4l8 8M12 4l-8 8"/>"#),
];

/// Where GPUI finds them.
pub struct Icons;

impl AssetSource for Icons {
    fn load(&self, name: &str) -> gpui::Result<Option<Cow<'static, [u8]>>> {
        let lines = ALL.iter().find(|(n, _)| *n == name).map(|(_, lines)| lines);
        Ok(lines.map(|lines| format!(r#"<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16"><g fill="none" stroke="black" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round">{lines}</g></svg>"#).into_bytes().into()))
    }

    fn list(&self, _: &str) -> gpui::Result<Vec<SharedString>> {
        Ok(vec![])
    }
}

pub fn icon(name: &'static str, size: f32, color: Hsla) -> Svg {
    svg().path(name).flex_none().size(px(size)).text_color(color)
}
