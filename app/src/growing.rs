//! An answer that is read aloud while it is still being written: what of it can be said already.

use crate::aloud::aloud;

/// What was said of one answer until now.
#[derive(Default)]
pub struct Growing {
    said: String,
}

impl Growing {
    /// What can be said now and was not before. `text` is all that is written; with `done` it is whole.
    /// Without, only finished sentences and lines count, because the rest can still turn out to be
    /// something that is left out.
    pub fn more(&mut self, text: &str, done: bool) -> String {
        let text = if done { text } else { &text[..finished(text)] };
        let now = aloud(text).collect::<Vec<_>>().join("\n");
        let same: usize = now.chars().zip(self.said.chars()).take_while(|(a, b)| a == b).map(|(a, _)| a.len_utf8()).sum();
        // What was said cannot be taken back. If it is another text now, such as after the service
        // was cut off, it goes on with the first sentence that is new.
        let from = if same == now.len() || same == self.said.len() {
            same
        } else {
            now[..same].char_indices().rfind(|(_, c)| "\n.!?。！？".contains(*c)).map_or(0, |(i, c)| i + c.len_utf8())
        };
        let new = &now[from..];
        if new.is_empty() {
            return String::new();
        }
        // The space behind a sentence says that it is over.
        let new = format!("{} ", new.trim_start_matches(' '));
        self.said = now;
        new
    }
}

/// How far the finished lines and sentences reach.
fn finished(text: &str) -> usize {
    let lines = text.rfind('\n').map_or(0, |i| i + 1);
    let (whole, last) = text.split_at(lines);
    // The line below the head of a table says that it is one.
    if last.contains('|') || last.is_empty() && whole.lines().next_back().is_some_and(|l| l.contains('|')) {
        return whole.trim_end_matches('\n').rfind('\n').map_or(0, |i| i + 1);
    }
    let (mut end, mut code, mut open) = (0, false, 0i32);
    let mut signs = last.char_indices().peekable();
    while let Some((i, c)) = signs.next() {
        match c {
            '`' => code = !code,
            '[' | '(' => open += 1,
            ']' | ')' => open -= 1,
            _ => {}
        }
        let after = i + c.len_utf8();
        let over = match c {
            '。' | '！' | '？' => true,
            // "2. " begins a point.
            '.' | '!' | '?' | '…' => signs.peek().is_some_and(|(_, n)| n.is_whitespace()) && last[..i].chars().any(|c| !c.is_ascii_digit() && !c.is_whitespace()),
            _ => false,
        };
        if over && !code && open <= 0 {
            end = after;
        }
    }
    lines + end
}
