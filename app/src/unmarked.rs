//! The words of a short text without the signs of Markdown, for a notification or a question that is said, where nothing draws them.
//! Unlike in aloud.rs nothing is left out or made shorter, and what may be no sign stays, such as in my_file.rs, 2 * 3 or *.rs.
//! internal/desktop/plain.go does the same for the notifications of Swarm itself.

use crate::written::{Block, blocks, link, point};

pub fn unmarked(text: &str) -> String {
    let all = blocks(text, false).map(|b| match b {
        Block::Line(l) => line(point(l, false).map_or_else(|| heading(l.trim()), |p| p.text)),
        Block::Note(_, text) => unmarked(&text),
        Block::Quote(text) => unmarked(&text),
        Block::File(f) => f.name.to_string(),
        Block::Code(_, lines) => lines.join(" "),
        Block::Table(rows) => rows.iter().map(|r| r.iter().map(|c| line(c)).collect::<Vec<_>>().join(", ")).collect::<Vec<_>>().join("; "),
    });
    let all = all.map(|s| s.trim().to_string()).filter(|s| !s.is_empty()).collect::<Vec<_>>().join(" ");
    if all.is_empty() { text.trim().to_string() } else { all }
}

fn heading(l: &str) -> &str {
    let rest = l.trim_start_matches('#');
    if l.len() - rest.len() <= 6 && rest.starts_with(' ') { rest } else { l }
}

/// Signs without an end yet: where they are in the text that comes out, how many, and what stands after them in the one that came in.
struct Open {
    at: usize,
    signs: usize,
    after: usize,
}

fn line(l: &str) -> String {
    let (mut out, mut open) = (String::new(), Vec::<Open>::new());
    let mut i = 0;
    while let Some(c) = l[i..].chars().next() {
        let rest = &l[i..];
        let before = l[..i].chars().next_back();
        let n = rest.len() - rest.trim_start_matches(c).len();
        if c == '`' {
            if let Some((code, after)) = rest[n..].split_once(&rest[..n]) {
                out += code.trim();
                i = l.len() - after.len();
                continue;
            }
        } else if matches!(c, '*' | '_') && n <= 3 || c == '~' && n == 2 {
            let after = rest[n..].chars().next();
            if ends(c, n, before, &rest[n..]) {
                let from = open.iter().rposition(|o| out[o.at..].starts_with(c) && o.signs == n);
                if let Some(o) = from.map(|f| &open[f]).filter(|o| is_marked(c, n, &l[o.after..i]) && !(c == '_' && is_pattern(&l[..o.after - n], &rest[n..]))) {
                    out.replace_range(o.at..o.at + n, "");
                    open.truncate(from.unwrap_or_default());
                    i += n;
                    continue;
                }
            }
            if begins(c, n, before, after) {
                open.push(Open { at: out.len(), signs: n, after: i + n });
            }
            out += &rest[..n];
            i += n;
            continue;
        } else if let Some(k) = link(rest, before.is_some_and(|b| b.is_ascii_alphanumeric()), false).filter(|k| k.name == k.address || !before.is_some_and(|b| b.is_ascii_alphanumeric()) || k.address.contains('/')) {
            // Signs in an address belong to it.
            out += &if k.name == k.address { k.name.to_string() } else { line(k.name) };
            i = l.len() - k.rest.len();
            continue;
        }
        out.push(c);
        i += c.len_utf8();
    }
    out
}

/// Chinese and Japanese have no space beside the signs.
fn foreign(c: char, beside: char) -> bool {
    !beside.is_ascii() && (c != '_' || !beside.is_alphabetic())
}

fn begins(c: char, n: usize, before: Option<char>, after: Option<char>) -> bool {
    after.is_some_and(|a| !a.is_whitespace() && !"/\\,;:)]}>=&|%?".contains(a) && (n > 1 || a != '.'))
        && before.is_none_or(|b| b.is_whitespace() || foreign(c, b) || "([{-|*_~".contains(b) || n > 1 && "\"'".contains(b))
}

fn ends(c: char, n: usize, before: Option<char>, rest: &str) -> bool {
    let mut after = rest.chars();
    before.is_some_and(|b| !b.is_whitespace() && !"/\\([{=$".contains(b))
        && after.next().is_none_or(|a| a.is_whitespace() || foreign(c, a) || ".,;:!?)]}\"'|*_~".contains(a) || n > 1 && a == '-')
        && !(rest.starts_with('.') && after.next().is_some_and(|a| a.is_ascii_alphanumeric()))
}

/// The sign after the star of *_test.rs.
fn is_pattern(before: &str, after: &str) -> bool {
    before.ends_with('*') && !before.ends_with("**") && !after.starts_with('*')
}

/// Not in 2 *3* 4, *_old*, _my_name_ and __init__.
fn is_marked(c: char, n: usize, inside: &str) -> bool {
    let name = !inside.contains(' ') && (inside.contains('_') || n == 2 && inside.chars().all(|c| c.is_ascii_lowercase() || c.is_ascii_digit()));
    !inside.trim_matches(['*', '_', '~', ' ']).is_empty() && !(c == '*' && n == 1 && !inside.contains(char::is_alphabetic)) && !(c == '*' && inside.starts_with('_') && !inside.ends_with('_')) && !(c == '_' && name)
}
