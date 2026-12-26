//! What to say of a written answer. Nobody wants to hear code, tables or addresses, so blocks of
//! code and tables are left out, a link is its name, and the path of a file is the file. No words
//! are added: the answer can be in any language.

/// Each line that is to be heard, one after the other.
pub fn aloud(text: &str) -> impl Iterator<Item = String> {
    let mut code = false;
    text.lines().filter_map(move |l| {
        let l = l.trim();
        if l.starts_with("```") || l.starts_with("~~~") {
            code = !code;
            return None;
        }
        if code || is_table(l) {
            return None;
        }
        let l = l.trim_start_matches(['>', '#', ' ']);
        let l = ["- ", "* ", "+ "].iter().find_map(|p| l.strip_prefix(p)).unwrap_or(l);
        let l = ["[ ] ", "[x] ", "[X] "].iter().find_map(|p| l.strip_prefix(p)).unwrap_or(l);
        let mut said = line(l);
        if !said.chars().any(char::is_alphanumeric) {
            return None;
        }
        // A heading or a point has no end that can be heard.
        if said.ends_with(char::is_alphanumeric) {
            said.push('.');
        }
        Some(said)
    })
}

/// A row, also of a table without lines at its sides, which has one of these below its head.
fn is_table(l: &str) -> bool {
    l.starts_with('|') || l.contains('|') && l.chars().all(|c| matches!(c, '|' | '-' | ':' | ' '))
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
        // [name](address), and a picture, which has a sign before it.
        if let Some((name, after)) = rest.strip_prefix('!').unwrap_or(rest).strip_prefix('[').and_then(|r| r.split_once("](")) {
            if !name.contains('[') && let Some((_, after)) = after.split_once(')') {
                out += &line(name);
                rest = after;
                continue;
            }
        }
        let first = !out.ends_with(char::is_alphanumeric);
        if first && ["https://", "http://", "www."].iter().any(|p| rest.starts_with(p)) {
            let end = rest.find(|c: char| c.is_whitespace() || matches!(c, '>' | ')' | '"' | '|')).unwrap_or(rest.len());
            let link = rest[..end].trim_end_matches(['.', ',', ':', ';', '!', '?', '*', '_']);
            out += site(link);
            rest = &rest[link.len()..];
            continue;
        }
        let after = &rest[c.len_utf8()..];
        let mark = match c {
            '*' | '~' => rest[1..].starts_with(c) || out.is_empty() || !after.starts_with(' ') || !out.ends_with(' '),
            // Inside of a name it is a part of it.
            '_' => first || !after.starts_with(char::is_alphanumeric),
            '<' => after.starts_with("http"),
            '>' => out.ends_with(char::is_alphanumeric) && l.contains("<http"),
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
    if name.contains("://") {
        return site(name);
    }
    let path = !name.contains(char::is_whitespace) && name.contains('/');
    if path { name.trim_end_matches('/').rsplit('/').next().unwrap_or(name) } else { name }
}
