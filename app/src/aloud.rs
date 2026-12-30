//! What to say of a written answer. Nobody wants to hear code, tables or addresses, so blocks of
//! code, changes and tables are left out, a file that is shown is its name, points, notes and quotes are said without their signs, a link is its name, and the path of a file is the file. No words
//! are added: the answer can be in any language.

use crate::written::{Block, blocks, link, point};

/// Whether there is something to see in it that nobody hears: code, a table, a file or a link.
pub fn leaves_out(text: &str) -> bool {
    blocks(text, false).any(|b| match b {
        Block::Line(l) => l.char_indices().any(|(i, c)| matches!(c, '[' | '!' | '<' | 'h' | 'w') && link(&l[i..], l[..i].ends_with(char::is_alphanumeric), false).is_some()),
        Block::Note(_, text) | Block::Quote(text) => leaves_out(&text),
        Block::Code(..) | Block::Table(_) | Block::File(_) => true,
    })
}

/// Each line that is to be heard, one after the other.
pub fn aloud(text: &str) -> impl Iterator<Item = String> {
    blocks(text, false).flat_map(|b| match b {
        Block::Line(l) => said(l).into_iter().collect(),
        Block::Note(_, text) | Block::Quote(text) => aloud(&text).collect(),
        Block::File(f) => said(file(f.name)).into_iter().collect(),
        Block::Code(..) | Block::Table(_) => vec![],
    })
}

fn said(l: &str) -> Option<String> {
    let l = l.trim().trim_start_matches(['>', '#', ' ']);
    let mut said = line(point(l, false).map_or(l, |p| p.text));
    if !said.chars().any(char::is_alphanumeric) {
        return None;
    }
    // A heading or a point has no end that can be heard.
    if said.ends_with(char::is_alphanumeric) {
        said.push('.');
    }
    Some(said)
}

fn line(l: &str) -> String {
    let mut out = String::new();
    let mut rest = l;
    while let Some(c) = rest.chars().next() {
        if c == '`' {
            let ticks = rest.len() - rest.trim_start_matches('`').len();
            if let Some((name, after)) = rest[ticks..].split_once(&rest[..ticks]) {
                out += file(name.trim());
                rest = after;
                continue;
            }
        }
        let first = !out.ends_with(char::is_alphanumeric);
        if let Some(l) = link(rest, !first, false) {
            // The name can be an address too.
            out += &if l.name == l.address { site(l.name).to_string() } else { line(l.name) };
            rest = l.rest;
            continue;
        }
        let after = &rest[c.len_utf8()..];
        let mark = match c {
            '*' | '~' => rest[1..].starts_with(c) || out.is_empty() || !after.starts_with(' ') || !out.ends_with(' '),
            // Inside of a name it is a part of it.
            '_' => first || !after.starts_with(char::is_alphanumeric),
            _ => false,
        };
        if !mark {
            out.push(c);
        }
        rest = after;
    }
    out.trim().to_string()
}

/// "https://www.example.com/a/b?c" is "example.com".
fn site(link: &str) -> &str {
    let name = link.split_once("://").map_or(link, |(_, r)| r);
    let name = name.split(['/', '?', '#', ':']).next().unwrap_or(name);
    name.strip_prefix("www.").unwrap_or(name)
}

/// "app/src/main.rs" is "main.rs". A command stays whole.
fn file(name: &str) -> &str {
    if name.contains("://") || name.starts_with("www.") {
        return site(name);
    }
    let path = !name.contains(char::is_whitespace) && name.contains('/');
    if path { name.trim_end_matches('/').rsplit('/').next().unwrap_or(name) } else { name }
}
