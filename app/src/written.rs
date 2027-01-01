//! What a written answer is made of: blocks of code, notes, quotes, tables and lines, and the points and links in a line.
//! What is shown and what is read aloud both ask here, so they never differ.

use std::iter::Peekable;
use std::str::Lines;

pub enum Block<'a> {
    /// What stands after its fence, such as the language or the file, and its lines.
    Code(&'a str, Vec<&'a str>),
    /// Something that is not to be missed: which kind, and what is in it, written like an answer.
    Note(&'static Note, String),
    /// What is quoted, written like an answer.
    Quote(String),
    /// Its rows, the head first. All have as many cells as the head.
    Table(Vec<Vec<String>>),
    /// A file that is shown there, alone in its line.
    File(Attached<'a>),
    /// Any other line, also an empty one.
    Line(&'a str),
}

pub struct Attached<'a> {
    pub name: &'a str,
    pub address: &'a str,
    /// All of it, for where no file can be shown.
    pub line: &'a str,
}

pub struct Note {
    sign: &'static str,
    pub name: &'static str,
    pub warns: bool,
}

const NOTES: [Note; 5] = [
    Note { sign: "[!NOTE]", name: "Note", warns: false },
    Note { sign: "[!TIP]", name: "Tip", warns: false },
    Note { sign: "[!IMPORTANT]", name: "Important", warns: false },
    Note { sign: "[!WARNING]", name: "Warning", warns: true },
    Note { sign: "[!CAUTION]", name: "Caution", warns: true },
];

/// The note that a line begins, "> [!NOTE]", and what stands in that line after it.
pub fn note(line: &str) -> Option<(&'static Note, &str)> {
    let l = line.trim().strip_prefix('>')?.trim_start();
    NOTES.iter().find_map(|n| Some((n, l.get(n.sign.len()..).filter(|_| l[..n.sign.len()].eq_ignore_ascii_case(n.sign))?.trim_start())))
}

/// What a line quotes, "> this". With more signs than anybody means, such as a line of nothing else, it is only text.
fn quote(line: &str) -> Option<&str> {
    let l = line.trim_start();
    let deep = l.chars().take_while(|c| matches!(c, '>' | ' ')).filter(|c| *c == '>').count();
    let l = l.strip_prefix('>').filter(|_| deep <= 8)?;
    Some(l.strip_prefix(' ').unwrap_or(l))
}

/// The line that a block of code begins with.
pub struct Fence<'a> {
    sign: char,
    signs: usize,
    /// How far in it is. So far in its lines are too, which is not part of them.
    deep: usize,
    name: &'a str,
}

pub fn fence(line: &str) -> Option<Fence<'_>> {
    let l = line.trim_start();
    let sign = l.chars().next().filter(|c| matches!(c, '`' | '~'))?;
    let name = l.trim_start_matches(sign);
    let signs = l.len() - name.len();
    // ```this``` is code in a line.
    (signs >= 3 && !(sign == '`' && name.contains('`'))).then(|| Fence { sign, signs, deep: line.len() - l.len(), name: name.trim() })
}

impl Fence<'_> {
    /// A block can have shorter fences in it.
    pub fn ends(&self, line: &str) -> bool {
        self.only(line) && line.trim().len() >= self.signs
    }

    fn only(&self, line: &str) -> bool {
        !line.trim().is_empty() && line.trim().chars().all(|c| c == self.sign)
    }

    fn inside<'a>(&self, line: &'a str) -> &'a str {
        let room = line.len() - line.trim_start_matches([' ', '\t']).len();
        &line[room.min(self.deep)..]
    }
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
        let last = self.is_last();
        if last && is_half(l) {
            return Some(Block::Line(""));
        }
        if let Some(fence) = fence(line) {
            let mut lines = vec![];
            while let Some(l) = self.lines.next().filter(|l| !fence.ends(l)) {
                // Half of the fence at its end is no code.
                if !(self.is_last() && fence.only(l)) {
                    lines.push(fence.inside(l));
                }
            }
            // The name is whole once a line comes after it.
            return Some(Block::Code(if last { "" } else { fence.name }, lines));
        }
        if let Some((note, first)) = note(l) {
            let mut text = first.to_string();
            while let Some(l) = self.lines.next_if(|l| l.trim_start().starts_with('>')) {
                let l = &l.trim_start()[1..];
                if !text.is_empty() {
                    text.push('\n');
                }
                text += l.strip_prefix(' ').unwrap_or(l);
            }
            return Some(Block::Note(note, text));
        }
        if let Some(first) = quote(line) {
            let mut text = first.to_string();
            // A note can come right below it.
            while let Some(l) = self.lines.next_if(|l| quote(l).is_some() && note(l).is_none()) {
                if self.is_last() && is_half(l.trim()) {
                    break;
                }
                text.push('\n');
                text += quote(l).unwrap_or_default();
            }
            return Some(if text.trim().is_empty() { Block::Line("") } else { Block::Quote(text) });
        }
        if let Some(file) = attached(line) {
            return Some(Block::File(file));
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

/// The file that is all of a line, "![its name](its path)".
fn attached(line: &str) -> Option<Attached<'_>> {
    let (name, after) = line.trim().strip_prefix("![")?.split_once("](")?;
    let address = match target(after) {
        Some((address, rest)) => Some(address).filter(|_| rest.trim().is_empty())?,
        // With a space in it, and without the signs around it that this needs.
        None => after.strip_suffix(')').filter(|a| !a.contains(['(', ')', '<', '>', '"']))?.trim(),
    };
    let own = |c| name.contains(c);
    if address.is_empty() || own('[') || own(']') || is_page(address) || address.starts_with("www.") || address.starts_with("data:") {
        return None;
    }
    let name = if name.trim().is_empty() { address.rsplit('/').next().unwrap_or(address) } else { name.trim() };
    Some(Attached { name, address, line })
}

/// The beginning of a fence, of a note or of a file, which is no text.
fn is_half(l: &str) -> bool {
    let quoted = l.strip_prefix('>').map(str::trim_start);
    let file = l.strip_prefix("![").is_some_and(|f| f.split_once(']').is_none_or(|(_, a)| a.is_empty() || a.starts_with('(') && !a.contains(')')));
    file || matches!(l, "`" | "``" | "~" | "~~" | "!") || quoted.is_some_and(|q| matches!(q, "" | "[") || q.starts_with("[!") && !q.contains(']'))
}

impl Blocks<'_> {
    /// Whether the line that was just read is the one that is being written.
    fn is_last(&mut self) -> bool {
        self.live && self.lines.peek().is_none()
    }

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

/// A point of a list.
pub struct Point<'a> {
    /// For one of a checklist whether it is done.
    pub done: Option<bool>,
    pub text: &'a str,
}

/// The point that a line is, "- this" or "- [x] this". With `live` the line is still being written.
pub fn point(line: &str, live: bool) -> Option<Point<'_>> {
    let l = line.trim_start();
    let rest = ["- ", "* ", "+ "].iter().find_map(|p| l.strip_prefix(p))?;
    if live && matches!(rest, "[" | "[ " | "[x" | "[X") {
        return Some(Point { done: None, text: "" });
    }
    let boxed = [("[ ]", false), ("[x]", true), ("[X]", true)].iter().find_map(|(b, done)| Some((*done, rest.strip_prefix(b)?)));
    Some(match boxed.filter(|(_, r)| r.is_empty() || r.starts_with(' ')) {
        Some((done, r)) => Point { done: Some(done), text: r.trim_start() },
        None => Point { done: None, text: rest },
    })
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

/// At the end of an address or a path they belong to the words around it.
const MARKS: [char; 9] = ['.', ',', ':', ';', '!', '?', '*', '_', '\''];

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
    let end = end(text, |c| c.is_whitespace() || matches!(c, '<' | '>' | '"' | '|' | '`' | ']' | '…'));
    let address = text[..end].trim_end_matches(MARKS);
    if text[address.len()..].starts_with('…') {
        return None; // it was cut there, so it would lead elsewhere
    }
    let bare = matches!(address, "https://" | "http://" | "https" | "http" | "www");
    (!bare).then_some(Link { name: address, address, whole: !live || end < text.len(), rest: &text[address.len()..] })
}

/// The full path that a text begins with, after this letter. Without the line that can stand behind it, as in "main.rs:12".
pub fn path(text: &str, before: Option<char>, live: bool) -> Option<&str> {
    let begins = text.starts_with("~/") || text.starts_with('/') && !text.starts_with("//");
    if !begins || before.is_some_and(|c| !c.is_whitespace() && !matches!(c, '(' | '[' | '"' | '\'' | '=' | ':' | '“' | '‘' | '„' | '«')) {
        return None;
    }
    let end = end(text, |c| c.is_whitespace() || matches!(c, '<' | '>' | '"' | '”' | '|' | '`' | ']' | '…'));
    if live && end == text.len() || text[end..].starts_with('…') {
        return None;
    }
    let mut path = text[..end].trim_end_matches(MARKS);
    while let Some((p, _)) = path.rsplit_once(':').filter(|(_, n)| n.chars().all(|c| c.is_ascii_digit())) {
        path = p;
    }
    Some(path)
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
