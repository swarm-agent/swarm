//! What a written answer is made of: blocks of code, tables and lines, and the links in a line.
//! What is shown and what is read aloud both ask here, so they never differ.

use std::iter::Peekable;
use std::str::Lines;

pub enum Block<'a> {
    Code(Vec<&'a str>),
    /// Its rows, the head first. All have as many cells as the head.
    Table(Vec<Vec<String>>),
    /// Any other line, also an empty one.
    Line(&'a str),
}

pub struct Blocks<'a> {
    lines: Peekable<Lines<'a>>,
    live: bool,
}

/// `live` is text that is still being written: what is at its end can be half of something.
pub fn blocks(text: &str, live: bool) -> Blocks<'_> {
    Blocks { lines: text.lines().peekable(), live }
}

impl<'a> Iterator for Blocks<'a> {
    type Item = Block<'a>;

    fn next(&mut self) -> Option<Block<'a>> {
        let line = self.lines.next()?;
        let l = line.trim();
        if let Some(fence) = ["```", "~~~"].into_iter().find(|f| l.starts_with(f)) {
            return Some(Block::Code(self.lines.by_ref().take_while(|l| !l.trim_start().starts_with(fence)).collect()));
        }
        if !self.is_head(l) {
            return Some(Block::Line(line));
        }
        let mut rows = vec![cells(l)];
        self.lines.next(); // the line below the head
        while let Some(l) = self.lines.next_if(|l| is_row(l.trim())) {
            let mut row = cells(l.trim());
            // Nothing that was written is left out.
            let more = row.split_off(row.len().min(rows[0].len()));
            if let Some(last) = row.last_mut().filter(|_| !more.is_empty()) {
                *last = format!("{last} | {}", more.join(" | "));
            }
            row.resize(rows[0].len(), String::new());
            rows.push(row);
        }
        Some(Block::Table(rows))
    }
}

impl Blocks<'_> {
    /// A table begins with a row that has a line like |---|:-:| below it, with as many cells.
    fn is_head(&mut self, l: &str) -> bool {
        if !is_row(l) {
            return false;
        }
        let Some(below) = self.lines.peek().map(|b| b.trim()) else { return self.live && l.starts_with('|') };
        let rule = below.contains('|') && cells(below).iter().all(|c| c.contains('-') && c.trim_matches(':').chars().all(|c| c == '-'));
        if rule && cells(below).len() == cells(l).len() {
            return true;
        }
        // Half of that line, or nothing of it yet.
        let half = below.chars().all(|c| matches!(c, '|' | '-' | ':' | ' ')) && !below.starts_with("- ") && (l.starts_with('|') || !below.is_empty());
        let mut after = self.lines.clone();
        after.next();
        self.live && half && after.next().is_none()
    }
}

/// With lines at its sides or without. A point or a heading can have such a sign in it too.
fn is_row(l: &str) -> bool {
    l.contains('|') && !["- ", "* ", "+ ", "#", ">", "```", "~~~"].iter().any(|p| l.starts_with(p))
}

fn cells(l: &str) -> Vec<String> {
    let l = l.strip_prefix('|').unwrap_or(l);
    let mut all = vec![String::new()];
    let mut rest = l;
    while let Some(c) = rest.chars().next() {
        let mut one = c.len_utf8();
        let cell = all.last_mut().unwrap();
        if rest.starts_with("\\|") {
            cell.push('|');
            one = 2;
        } else if c == '|' {
            all.push(String::new());
        } else if let Some(end) = rest.strip_prefix('`').and_then(|r| r.find('`')) {
            // In code it is no end of a cell.
            one = end + 2;
            *cell += &rest[..one].replace("\\|", "|");
        } else {
            cell.push(c);
        }
        rest = &rest[one..];
    }
    if all.len() > 1 && all.last().is_some_and(|c| c.trim().is_empty()) {
        all.pop();
    }
    all.into_iter().map(|c| c.trim().to_string()).collect()
}

pub struct Link<'a> {
    pub name: &'a str,
    pub address: &'a str,
    /// All of it is there. While it is written, a part of the address would lead elsewhere.
    pub whole: bool,
    pub rest: &'a str,
}

/// The link that a text begins with: [name](address), a picture, <address> or only the address.
/// `inside` is after a letter, where no address begins.
pub fn link(text: &str, inside: bool, live: bool) -> Option<Link<'_>> {
    if let Some((name, after)) = text.strip_prefix('!').unwrap_or(text).strip_prefix('[').and_then(|r| r.split_once("](")) {
        if name.trim().is_empty() || name.contains('[') {
            return None;
        }
        return match target(after) {
            Some((address, rest)) => Some(Link { name, address, whole: true, rest }),
            None => live.then_some(Link { name, address: "", whole: false, rest: "" }),
        };
    }
    if let Some((address, rest)) = text.strip_prefix('<').filter(|r| is_page(r)).and_then(|r| r.split_once('>')) {
        return (!address.contains(char::is_whitespace)).then_some(Link { name: address, address, whole: true, rest });
    }
    if inside || !is_page(text) && !text.starts_with("www.") {
        return None;
    }
    let end = end(text, |c| c.is_whitespace() || matches!(c, '<' | '>' | '"' | '|' | '`' | ']'));
    let address = text[..end].trim_end_matches(['.', ',', ':', ';', '!', '?', '*', '_', '\'']);
    let bare = matches!(address, "https://" | "http://" | "https" | "http" | "www");
    (!bare).then_some(Link { name: address, address, whole: !live || end < text.len(), rest: &text[address.len()..] })
}

/// Only these can be opened.
pub fn is_page(address: &str) -> bool {
    address.starts_with("https://") || address.starts_with("http://")
}

/// Where a text ends: at one of these, or at a bracket that was not opened in it.
fn end(text: &str, at: impl Fn(char) -> bool) -> usize {
    let mut open = 0;
    let found = text.char_indices().find(|(_, c)| {
        open += match c {
            '(' => 1,
            ')' => -1,
            _ => 0,
        };
        open < 0 || at(*c)
    });
    found.map_or(text.len(), |f| f.0)
}

/// The address and what comes after the link. It can have a title, "address "title")".
fn target(text: &str) -> Option<(&str, &str)> {
    let text = text.trim_start();
    let (address, rest) = match text.strip_prefix('<') {
        Some(t) => t.split_once('>')?,
        None => text.split_at(end(text, char::is_whitespace)),
    };
    let rest = rest.trim_start();
    let rest = match rest.chars().next().filter(|c| matches!(c, '"' | '\'')) {
        Some(q) => rest[1..].split_once(q)?.1.trim_start(),
        None => rest,
    };
    Some((address, rest.strip_prefix(')')?)).filter(|_| !address.is_empty())
}
