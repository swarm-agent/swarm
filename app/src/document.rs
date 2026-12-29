//! A file of text for the window: Markdown laid out, all else as it is. It is cut into pieces that are named by what is in
//! them, so that the place where somebody reads is found again after the file has changed.

use std::collections::HashSet;
use std::hash::{DefaultHasher, Hash, Hasher};

use gpui::prelude::*;
use gpui::{Div, SharedString, div, px};

use crate::kit::*;
use crate::reading::Part;
use crate::select::words;
use crate::written::{fence, note};

pub struct Piece {
    pub part: Part,
    /// It is a point that comes after another one.
    goes_on: bool,
    what: What,
}

#[derive(Hash)]
enum What {
    Head(usize, String),
    Rule,
    Quote(String),
    /// How deep it is, its sign or number, and its text.
    Point(usize, String, String),
    Text(String),
    /// A block of code, a note or a table, as it was written.
    Block(String),
    /// Lines of a file that is no Markdown.
    Lines(SharedString),
}

impl What {
    /// What the next line goes on with, if there is no empty one between.
    fn text(&mut self) -> Option<&mut String> {
        match self {
            What::Quote(t) | What::Point(_, _, t) | What::Text(t) => Some(t),
            _ => None,
        }
    }
}

fn hash(x: impl Hash) -> u64 {
    let mut h = DefaultHasher::new();
    x.hash(&mut h);
    h.finish()
}

/// The pieces of a text, and whether it is Markdown.
pub fn pieces(text: &str, markdown: bool) -> Vec<Piece> {
    let (mut used, mut before, mut in_list) = (HashSet::new(), 0, false);
    let name = |what: What| {
        // With the one before it, as a file can have many that are the same.
        let own = hash(&what);
        let mut n = hash((before, own)) as i64;
        before = own;
        while !used.insert(n) {
            n = n.wrapping_add(1);
        }
        let is_point = matches!(what, What::Point(..));
        let goes_on = std::mem::replace(&mut in_list, is_point) && is_point;
        Piece { part: Part::Message(n), goes_on, what }
    };
    if markdown { laid_out(text) } else { lines(text) }.into_iter().map(name).collect()
}

/// Cuts after empty lines, and after lines that only what is in them chooses: so a new line changes only the piece it is in.
fn lines(text: &str) -> Vec<What> {
    let (mut all, mut now, mut any) = (vec![], vec![], false);
    for l in text.lines() {
        now.push(l);
        any |= !l.is_empty();
        if any && (l.is_empty() || hash(l) % 16 == 0) {
            all.push(What::Lines(now.join("\n").into()));
            (now, any) = (vec![], false);
        }
    }
    if any {
        all.push(What::Lines(now.join("\n").into()));
    }
    all
}

/// "- " or "12. " at the beginning, and the rest.
fn point(l: &str) -> Option<(String, &str)> {
    let rest = ["- ", "* ", "+ "].iter().find_map(|p| l.strip_prefix(p));
    if let Some(rest) = rest {
        let boxed = [("[ ] ", "☐"), ("[x] ", "☑"), ("[X] ", "☑")].iter().find_map(|(b, sign)| Some((sign.to_string(), rest.strip_prefix(b)?)));
        return Some(boxed.unwrap_or(("•".into(), rest)));
    }
    let digits = l.bytes().take_while(u8::is_ascii_digit).count();
    let rest = l[digits..].strip_prefix(['.', ')'])?.strip_prefix(' ')?;
    (1..=6).contains(&digits).then(|| (l[..digits + 1].to_string(), rest))
}

fn head(l: &str) -> Option<(usize, &str)> {
    let n = l.bytes().take_while(|b| *b == b'#').count();
    let rest = l[n..].strip_prefix(' ')?;
    (1..=6).contains(&n).then(|| (n, rest.trim_end_matches('#').trim()))
}

fn only(l: &str, signs: &str) -> bool {
    signs.chars().any(|s| l.chars().filter(|c| *c == s).count() >= 3 && l.chars().all(|c| c == s || c == ' '))
}

fn laid_out(text: &str) -> Vec<What> {
    let mut all: Vec<What> = vec![];
    let mut lines = text.lines().peekable();
    // What programs put above the text, between two lines.
    if let Some(end) = text.strip_prefix("---\n").and_then(|t| t.find("\n---\n")) {
        let about = &text[4..4 + end];
        all.push(What::Block(format!("```\n{about}\n```")));
        lines.by_ref().take(about.lines().count() + 2).for_each(drop);
    }
    // The next line belongs to the last piece, and how it goes on there.
    let mut goes_on: Option<&str> = None;
    while let Some(line) = lines.next() {
        let l = line.trim();
        let on = goes_on.take();
        if l.is_empty() {
            continue;
        }
        if let Some(fence) = fence(line) {
            let mut block = vec![line];
            for l in lines.by_ref() {
                block.push(l);
                if fence.ends(l) {
                    break;
                }
            }
            all.push(What::Block(block.join("\n")));
            continue;
        }
        if note(l).is_some() {
            let mut block = vec![line];
            while let Some(l) = lines.next_if(|l| l.trim_start().starts_with('>')) {
                block.push(l);
            }
            all.push(What::Block(block.join("\n")));
            continue;
        }
        // A line below a text makes a heading of it.
        if on.is_some() && let Some(What::Text(t)) = all.last_mut() && (only(l, "=") || only(l, "-") && !l.contains(' ')) {
            let t = std::mem::take(t);
            all.pop();
            all.push(What::Head(if l.starts_with('=') { 1 } else { 2 }, t));
            continue;
        }
        if only(l, "-*_") {
            all.push(What::Rule);
            continue;
        }
        if let Some((n, text)) = head(l) {
            all.push(What::Head(n, text.into()));
            continue;
        }
        if l.contains('|') && lines.peek().is_some_and(|b| b.contains('-') && b.contains('|') && b.chars().all(|c| "|-: ".contains(c))) {
            let mut block = vec![line];
            while let Some(l) = lines.next_if(|l| l.contains('|')) {
                block.push(l);
            }
            all.push(What::Block(block.join("\n")));
            continue;
        }
        let space = if line.ends_with("  ") || l.ends_with('\\') { "\n" } else { " " };
        let l = l.trim_end_matches('\\');
        let quoted = l.strip_prefix('>').map(str::trim_start);
        let is_quote = matches!(all.last(), Some(What::Quote(_)));
        if let Some((sign, text)) = point(l) {
            let deep = line.chars().take_while(|c| c.is_whitespace()).map(|c| if c == '\t' { 4 } else { 1 }).sum::<usize>() / 2;
            all.push(What::Point(deep.min(8), sign, text.into()));
        } else if let Some((on, last)) = on.filter(|_| quoted.is_none() || is_quote).zip(all.last_mut().and_then(What::text)) {
            *last += on;
            *last += quoted.unwrap_or(l);
        } else {
            all.push(quoted.map_or_else(|| What::Text(l.into()), |q| What::Quote(q.into())));
        }
        goes_on = Some(space);
    }
    all
}

impl Piece {
    pub fn show(&self, t: &Theme, first: bool) -> Div {
        let text = |size: f32, high: f32| div().text_size(px(size)).line_height(px(high)).text_color(t.text);
        let above = |d: Div, room: f32| d.pt(px(if first { 0. } else { room }));
        match &self.what {
            What::Head(n, x) => {
                let (size, high, room) = [(24., 32., 26.), (19., 27., 24.), (16.5, 24., 18.)].get(n - 1).copied().unwrap_or((15., 23., 14.));
                above(text(size, high).child(styled(t, x, true, false).after(false, &format!("{} ", "#".repeat(*n)))), room)
            }
            What::Rule => above(div().child(div().h(px(1.)).bg(t.strong)), 20.),
            What::Quote(x) => above(div().child(text(15., 23.).pl(px(12.)).border_l_2().border_color(t.strong).text_color(t.muted).child(styled(t, x, false, false).after(false, "> "))), 14.),
            What::Point(deep, sign, x) => {
                let lead = format!("{}{} ", "  ".repeat(*deep), if sign == "•" { "-" } else { sign });
                let sign = div().flex_none().min_w(px(14.)).text_color(t.faint).child(sign.clone());
                let words = styled(t, x, false, false).close().after(false, &lead);
                let far = px(*deep as f32 * 11.);
                let line = text(15., 23.).flex().gap(px(8.));
                let line = if words.begins_right() { line.flex_row_reverse().pr(far) } else { line.pl(far) };
                above(line.child(sign).child(div().flex_1().min_w_0().child(words)), if self.goes_on { 6. } else { 12. })
            }
            What::Text(x) => above(text(15., 23.).child(styled(t, x, false, false)), 14.),
            What::Block(x) => above(div().child(prose(t, ("block", hash(x)), x, false)), 14.),
            What::Lines(x) => text(13., 20.).font_family(MONO).child(words(x.clone()).close()),
        }
    }
}
