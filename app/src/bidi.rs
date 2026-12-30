//! A line of text with Hebrew, Arabic or another script that is read from the right. GPUI 0.2.2 wraps
//! as if each next letter were further right, so such a line is laid out here: it is broken in the
//! order in which it is read, and only then each row is put in the order in which it is seen. Text
//! without such letters never comes here.

use std::ops::Range;
use std::sync::Arc;

use gpui::{App, Bounds, FontId, GlyphId, Hsla, LineLayout, Pixels, Point, StrikethroughStyle, TextRun, UnderlineStyle, Window, point, px, size};
use unicode_bidi::{BidiClass, Level, ParagraphBidiInfo, bidi_class};
use unicode_linebreak::linebreaks;
use unicode_segmentation::UnicodeSegmentation;

use crate::written::link;

/// A letter that is read from the right, or a sign that says so.
pub fn from_right(c: char) -> bool {
    matches!(c, '\u{590}'..='\u{8ff}' | '\u{200f}' | '\u{202b}' | '\u{202e}' | '\u{2067}' | '\u{fb1d}'..='\u{fdff}' | '\u{fe70}'..='\u{fefc}' | '\u{10800}'..='\u{10fff}' | '\u{1e800}'..='\u{1efff}')
}

pub fn is_mixed(text: &str) -> bool {
    !text.is_ascii() && text.chars().any(from_right)
}

/// Whether a line begins at the right: its first letter decides. A name or two in another script
/// before that do not count if most of the words are read from the right, and code never does.
pub fn begins_right(line: &str, code: &[Range<usize>]) -> bool {
    if !is_mixed(line) {
        return false;
    }
    let (mut before, mut left, mut right) = (0, 0, 0);
    for (_, word) in line.split_word_bound_indices().filter(|(at, _)| !code.iter().any(|c| c.contains(at))) {
        match word.chars().map(bidi_class).find(|c| matches!(c, BidiClass::L | BidiClass::R | BidiClass::AL)) {
            Some(BidiClass::L) => left += 1,
            Some(_) => {
                if right == 0 {
                    before = left;
                }
                right += 1;
            }
            None => {}
        }
    }
    right > 0 && (before == 0 || before <= 2 && right >= left)
}

/// What stays in one piece and from left to right: code between two ` and addresses, besides what is
/// known to be code already.
pub fn code_in(line: &str, known: &[Range<usize>]) -> Vec<Range<usize>> {
    let mut all = known.to_vec();
    let mut add = |r: Range<usize>| {
        if all.iter().all(|o| r.end <= o.start || o.end <= r.start) {
            all.push(r);
        }
    };
    let ticks: Vec<usize> = line.match_indices('`').map(|m| m.0).collect();
    for two in ticks.chunks_exact(2) {
        add(two[0]..two[1] + 1);
    }
    for (at, _) in line.match_indices("http").chain(line.match_indices("www.")) {
        let inside = line[..at].ends_with(|c: char| c.is_ascii_alphanumeric());
        if let Some(l) = link(&line[at..], inside, false) {
            add(at..at + l.name.len());
        }
    }
    all.sort_by_key(|r| r.start);
    all
}

/// What a person sees as one letter.
struct Unit {
    text: Range<usize>,
    level: Level,
    /// The number of its run.
    style: usize,
    blank: bool,
    /// It is itself read from the right, unlike a comma between two such words.
    right: bool,
}

/// A letter in its row.
struct Letter {
    text: Range<usize>,
    left: Pixels,
    right: Pixels,
    level: Level,
    blank: bool,
}

impl Letter {
    fn begin(&self) -> Pixels {
        if self.level.is_rtl() { self.right } else { self.left }
    }

    fn end(&self) -> Pixels {
        if self.level.is_rtl() { self.left } else { self.right }
    }
}

struct Glyph {
    at: Point<Pixels>,
    font: FontId,
    id: GlyphId,
    emoji: bool,
    color: Hsla,
}

struct Row {
    text: Range<usize>,
    width: Pixels,
    /// In the order in which they are read.
    letters: Vec<Letter>,
    glyphs: Vec<Glyph>,
    under: Vec<(Pixels, Pixels, UnderlineStyle)>,
    through: Vec<(Pixels, Pixels, StrikethroughStyle)>,
}

pub struct Mixed {
    len: usize,
    /// It begins at the right.
    right: bool,
    rows: Vec<Row>,
    wrap: Option<Pixels>,
    size: Pixels,
    ascent: Pixels,
    descent: Pixels,
}

struct Maker<'a> {
    line: &'a str,
    runs: &'a [TextRun],
    size: Pixels,
    base: Level,
    window: &'a Window,
}

impl Mixed {
    /// `runs` are those of this line alone. `code` is what stays from left to right in it.
    pub fn new(line: &str, runs: &[TextRun], size: Pixels, wrap: Option<Pixels>, code: &[Range<usize>], right: bool, window: &Window) -> Mixed {
        let base = if right { Level::rtl() } else { Level::ltr() };
        let maker = Maker { line, runs, size, base, window };
        let mut units = maker.units(code);
        let mut mixed = Mixed { len: line.len(), right, rows: vec![], wrap, size, ascent: px(0.), descent: px(0.) };
        let whole = maker.row(&units, &mut mixed);
        let cuts = match wrap.filter(|w| whole.width > *w) {
            Some(w) => cuts(line, &whole.letters, w),
            None => vec![units.len()],
        };
        let mut from = 0;
        for to in cuts {
            let row = &mut units[from..to];
            // Spaces at the end of a row are where the line ends, whatever is before them.
            row.iter_mut().rev().take_while(|u| u.blank).for_each(|u| u.level = base);
            let row = maker.row(row, &mut mixed);
            mixed.rows.push(row);
            from = to;
        }
        mixed
    }

    pub fn len(&self) -> usize {
        self.len
    }

    pub fn begins_right(&self) -> bool {
        self.right
    }

    pub fn rows(&self) -> usize {
        self.rows.len()
    }

    pub fn width(&self) -> Pixels {
        self.wrap.filter(|_| self.rows.len() > 1).unwrap_or(self.rows[0].width)
    }

    /// How wide its longest word is.
    pub fn word(&self) -> Pixels {
        let (mut most, mut now) = (px(0.), px(0.));
        for l in self.rows.iter().flat_map(|r| &r.letters) {
            now = if l.blank { px(0.) } else { now + l.right - l.left };
            most = most.max(now);
        }
        most
    }

    /// How far from the left a row begins, in a place that is so wide.
    fn shift(&self, row: &Row, wide: Pixels) -> Pixels {
        if self.right { wide - row.width } else { px(0.) }
    }

    /// The row and the place in it where the cursor is before a letter.
    pub fn position(&self, index: usize, wide: Pixels) -> (usize, Pixels) {
        let n = self.rows.partition_point(|r| r.text.start <= index).max(1) - 1;
        let row = &self.rows[n];
        let next = row.letters.partition_point(|l| l.text.end <= index);
        let x = match (next.checked_sub(1).map(|i| &row.letters[i]), row.letters.get(next)) {
            // Between two directions it is with what is written inside of the other.
            (Some(a), Some(b)) if index == b.text.start && a.level > b.level => a.end(),
            (_, Some(b)) => b.begin(),
            (Some(a), None) => a.end(),
            (None, None) => px(0.),
        };
        (n, x + self.shift(row, wide))
    }

    /// The nearest place between two letters in a row, or with `under` the letter there.
    pub fn index(&self, row: usize, x: Pixels, under: bool, wide: Pixels) -> usize {
        let row = &self.rows[row.min(self.rows.len() - 1)];
        let x = x - self.shift(row, wide);
        if x < px(0.) || x >= row.width {
            return if (x < px(0.)) == self.right { row.text.end } else { row.text.start };
        }
        let Some(l) = row.letters.iter().find(|l| l.left <= x && x < l.right) else { return row.text.end };
        let first = (x < (l.left + l.right) / 2.) != l.level.is_rtl();
        if under || first { l.text.start } else { l.text.end }
    }

    /// Where a part of the text is: the row, and from where to where in it. In one row it can be in
    /// more than one place.
    pub fn marks(&self, part: &Range<usize>, wide: Pixels) -> Vec<(usize, Pixels, Pixels)> {
        let mut all = vec![];
        for (n, row) in self.rows.iter().enumerate() {
            let shift = self.shift(row, wide);
            let mut there: Vec<_> = row.letters.iter().filter(|l| l.text.start < part.end && l.text.end > part.start && l.left < l.right).map(|l| (l.left, l.right)).collect();
            there.sort_by(|a, b| a.0.partial_cmp(&b.0).unwrap_or(std::cmp::Ordering::Equal));
            let mut one: Option<(Pixels, Pixels)> = None;
            for (a, b) in there {
                match &mut one {
                    Some(o) if a - o.1 < px(0.5) => o.1 = o.1.max(b),
                    _ => all.extend(one.replace((a, b)).map(|o| (n, o.0 + shift, o.1 + shift))),
                }
            }
            all.extend(one.map(|o| (n, o.0 + shift, o.1 + shift)));
        }
        // The space where a row ends can be past the edge.
        all.into_iter().map(|(n, a, b)| (n, a.max(px(0.)), b)).filter(|(_, a, b)| a < b).collect()
    }

    pub fn paint(&self, at: Point<Pixels>, line_height: Pixels, wide: Pixels, window: &mut Window, _: &mut App) {
        let high = line_height * self.rows.len() as f32;
        let base = (line_height - self.ascent - self.descent) / 2. + self.ascent;
        window.paint_layer(Bounds::new(at, size(wide.max(self.width()), high)), |window| {
            for (n, row) in self.rows.iter().enumerate() {
                let at = at + point(self.shift(row, wide), line_height * n as f32);
                for (from, to, style) in &row.under {
                    window.paint_underline(at + point(*from, base + self.descent * 0.618), *to - *from, style);
                }
                for g in &row.glyphs {
                    let at = at + g.at + point(px(0.), base);
                    let _ = if g.emoji { window.paint_emoji(at, g.font, g.id, self.size) } else { window.paint_glyph(at, g.font, g.id, self.size, g.color) };
                }
                for (from, to, style) in &row.through {
                    window.paint_strikethrough(at + point(*from, (self.ascent * 0.5 + base) * 0.5), *to - *from, style);
                }
            }
        });
    }
}

/// After which letters the rows end. A space that has no room any more stays in its row.
fn cuts(line: &str, letters: &[Letter], wrap: Pixels) -> Vec<usize> {
    let mut breaks = linebreaks(line).map(|b| b.0).peekable();
    let wide = |l: &Letter| l.right - l.left;
    let (mut all, mut from, mut last, mut now) = (vec![], 0, 0, px(0.));
    for (i, l) in letters.iter().enumerate() {
        while breaks.next_if(|b| *b < l.text.start).is_some() {}
        if breaks.peek() == Some(&l.text.start) {
            last = i;
        }
        now += wide(l);
        while now > wrap + px(0.1) && !l.blank && i > from {
            // A word that is wider than the row breaks anywhere.
            from = if last > from { last } else { i };
            all.push(from);
            now = letters[from..=i].iter().map(wide).fold(px(0.), |a, b| a + b);
        }
    }
    all.push(letters.len());
    all
}

impl Maker<'_> {
    fn units(&self, code: &[Range<usize>]) -> Vec<Unit> {
        // Signs around code say that it is a piece of its own. They are only there to find the order.
        let mut signed = String::with_capacity(self.line.len() + code.len() * 6);
        let mut done = 0;
        let mut moved = vec![]; // from here on the text is so much further on
        for c in code {
            signed += &self.line[done..c.start];
            signed.push('\u{2066}');
            moved.push((c.start, signed.len() - c.start));
            signed += &self.line[c.clone()];
            signed.push('\u{2069}');
            moved.push((c.end, signed.len() - c.end));
            done = c.end;
        }
        signed += &self.line[done..];
        let levels = ParagraphBidiInfo::new(&signed, Some(self.base)).levels;

        let mut moved = moved.into_iter().peekable();
        let (mut by, mut style, mut end) = (0, 0, self.runs.first().map_or(0, |r| r.len));
        let mut all = vec![];
        for (at, letter) in self.line.grapheme_indices(true) {
            while let Some(m) = moved.next_if(|m| m.0 <= at) {
                by = m.1;
            }
            while at >= end && style + 1 < self.runs.len() {
                style += 1;
                end += self.runs[style].len;
            }
            let first = letter.chars().next().unwrap_or(' ');
            let level = if first == '\t' { self.base } else { levels.get(at + by).copied().unwrap_or(self.base) };
            all.push(Unit { text: at..at + letter.len(), level, style, blank: first.is_whitespace(), right: matches!(bidi_class(first), BidiClass::R | BidiClass::AL) });
        }
        for c in code {
            let (from, to) = (all.partition_point(|u| u.text.start < c.start), all.partition_point(|u| u.text.start < c.end));
            self.keep_order(&mut all[from..to]);
        }
        all
    }

    /// In code the parts stay in their order, also if there is Hebrew on both sides of a = or a //.
    fn keep_order(&self, code: &mut [Unit]) {
        let right = |u: Option<&Unit>| u.is_some_and(|u| u.right);
        for i in 0..code.len() {
            let sign = &self.line[code[i].text.clone()];
            // Such a sign inside of a word is part of it, as in many short forms.
            let inside = i > 0 && right(code.get(i - 1)) && right(code.get(i + 1)) && matches!(sign, "\"" | "'");
            if inside || !code[i].level.is_rtl() || !"=;(){}[]<>\"'`/\\|&+*:#".contains(sign) {
                continue;
            }
            let below = Level::new(code[i].level.number() - 1).unwrap_or(self.base);
            code[i].level = below;
            code[..i].iter_mut().rev().take_while(|u| u.blank).for_each(|u| u.level = below);
            code[i + 1..].iter_mut().take_while(|u| u.blank).for_each(|u| u.level = below);
        }
    }

    /// Pieces that can be shaped alone and come out right on every system, whatever it takes for the
    /// direction of the whole: from the right, a piece begins and ends with a letter that is read so,
    /// and each sign around it is a piece of its own.
    fn pieces(&self, units: &[Unit]) -> Vec<Range<usize>> {
        let mut all = vec![];
        let mut from = 0;
        while from < units.len() {
            let u = &units[from];
            let to = units[from..].iter().position(|o| o.level != u.level || o.style != u.style).map_or(units.len(), |n| from + n);
            if u.level.is_ltr() {
                all.push(from..to);
            } else {
                let first = units[from..to].iter().position(|u| u.right).map_or(to, |n| from + n);
                let last = units[first..to].iter().rposition(|u| u.right).map_or(first, |n| first + n + 1);
                all.extend((from..first).map(|i| i..i + 1));
                all.extend((first < last).then_some(first..last));
                all.extend((last..to).map(|i| i..i + 1));
            }
            from = to;
        }
        all
    }

    fn row(&self, units: &[Unit], line: &mut Mixed) -> Row {
        let text = units.first().map_or(0, |u| u.text.start)..units.last().map_or(0, |u| u.text.end);
        let mut row = Row { text, width: px(0.), letters: vec![], glyphs: vec![], under: vec![], through: vec![] };
        let mut places = vec![(px(0.), px(0.)); units.len()];
        let pieces = self.pieces(units);
        let levels: Vec<Level> = pieces.iter().map(|p| units[p.start].level).collect();
        for i in ParagraphBidiInfo::reorder_visual(&levels) {
            let piece = &units[pieces[i].clone()];
            let (from, to) = (piece[0].text.start, piece[piece.len() - 1].text.end);
            let run = &self.runs[piece[0].style];
            let mut said = &self.line[from..to];
            if piece.len() == 1 && levels[i].is_rtl() {
                said = mirrored(said);
            }
            let shaped = self.window.text_system().layout_line(said, self.size, &[TextRun { len: said.len(), ..run.clone() }], None);
            let found = place(piece, &shaped);
            for r in &shaped.runs {
                for g in &r.glyphs {
                    let at = g.position.x + found[whose(piece, g.index)].2 + row.width + g.offset.x;
                    row.glyphs.push(Glyph { at: point(at, g.offset.y), font: r.font_id, id: g.id, emoji: g.is_emoji, color: run.color });
                }
            }
            for (place, (left, right, _)) in places[pieces[i].clone()].iter_mut().zip(found) {
                *place = (row.width + left, row.width + right);
            }
            let (from, to) = (row.width, row.width + shaped.width);
            if let Some(style) = run.underline {
                along(&mut row.under, from, to, UnderlineStyle { color: style.color.or(Some(run.color)), ..style });
            }
            if let Some(style) = run.strikethrough {
                along(&mut row.through, from, to, StrikethroughStyle { color: style.color.or(Some(run.color)), ..style });
            }
            row.width = to;
            line.ascent = line.ascent.max(shaped.ascent);
            line.descent = line.descent.max(shaped.descent);
        }
        row.letters = units.iter().zip(places).map(|(u, (left, right))| Letter { text: u.text.clone(), left, right, level: u.level, blank: u.blank }).collect();
        row
    }
}

/// One line below pieces that are beside each other.
fn along<S: PartialEq>(all: &mut Vec<(Pixels, Pixels, S)>, from: Pixels, to: Pixels, style: S) {
    match all.last_mut() {
        Some((_, end, s)) if *end == from && *s == style => *end = to,
        _ => all.push((from, to, style)),
    }
}

/// The letter of a piece that a glyph belongs to.
fn whose(piece: &[Unit], index: usize) -> usize {
    let index = piece[0].text.start + index;
    piece.partition_point(|u| u.text.start <= index).max(1) - 1
}

/// From where to where each letter of a piece is, and how far its glyphs have to move for that: Windows
/// gives them from left to right also if they are read from the right.
fn place(piece: &[Unit], shaped: &Arc<LineLayout>) -> Vec<(Pixels, Pixels, Pixels)> {
    if piece.len() == 1 {
        return vec![(px(0.), shaped.width, px(0.))];
    }
    let mut lefts: Vec<Option<Pixels>> = vec![None; piece.len()];
    for g in shaped.runs.iter().flat_map(|r| &r.glyphs) {
        let left = &mut lefts[whose(piece, g.index)];
        *left = Some(left.map_or(g.position.x, |l| l.min(g.position.x)));
    }
    let mut seen: Vec<(usize, Pixels)> = lefts.iter().enumerate().filter_map(|(i, l)| Some((i, (*l)?))).collect();
    seen.sort_by(|a, b| a.1.partial_cmp(&b.1).unwrap_or(std::cmp::Ordering::Equal));
    let mut wide = vec![px(0.); piece.len()];
    for (n, (i, left)) in seen.iter().enumerate() {
        wide[*i] = seen.get(n + 1).map_or(shaped.width, |s| s.1) - *left;
    }
    let right = piece[0].level.is_rtl();
    let mut x = if right { shaped.width } else { seen.first().map_or(px(0.), |s| s.1) };
    let mut all = Vec::with_capacity(piece.len());
    let mut i = 0;
    while i < piece.len() {
        // Letters without a glyph are part of the one before them, as in the Arabic sign for "la".
        let n = 1 + lefts[i + 1..].iter().take_while(|l| l.is_none()).count();
        let from = if right { x - wide[i] } else { x };
        let (part, moved) = (wide[i] / n as f32, lefts[i].map_or(px(0.), |l| from - l));
        for k in 0..n {
            let left = from + part * (if right { n - 1 - k } else { k }) as f32;
            all.push((left, left + part, moved));
        }
        x = if right { from } else { from + wide[i] };
        i += n;
    }
    all
}

/// A bracket that is read from the right opens to the other side.
fn mirrored(sign: &str) -> &str {
    const TWO: [(&str, &str); 9] = [("(", ")"), ("[", "]"), ("{", "}"), ("<", ">"), ("«", "»"), ("‹", "›"), ("≤", "≥"), ("⟨", "⟩"), ("（", "）")];
    TWO.iter().find_map(|(a, b)| if sign == *a { Some(*b) } else if sign == *b { Some(*a) } else { None }).unwrap_or(sign)
}
