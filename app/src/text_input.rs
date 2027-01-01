//! A single-line text field, adapted from GPUI's `examples/input.rs` (Zed's gpui
//! 0.2.2, Apache-2.0). Changes: public API, theme colors, no example scaffolding.
//! A field that is only read is not used yet.
#![allow(dead_code)]

use std::ops::Range;

use gpui::{
    App, Bounds, ClipboardItem, Context, CursorStyle, ElementId, ElementInputHandler, Entity,
    EntityInputHandler, FocusHandle, Focusable, GlobalElementId, Hsla, LayoutId, MouseButton,
    MouseDownEvent, MouseMoveEvent, MouseUpEvent, PaintQuad, Pixels, Point, ScrollHandle, SharedString, Style,
    TextRun, TextStyle, UTF16Selection, UnderlineStyle, Window, actions, div, fill, point, prelude::*, px,
    relative, size,
};
use unicode_segmentation::*;

use crate::select::{Laid, around, offer};

/// So many rows are shown. More text scrolls in the field.
const ROWS: f32 = 10.;

actions!(
    text_input,
    [
        Backspace,
        Delete,
        Left,
        Right,
        SelectLeft,
        SelectRight,
        SelectAll,
        Home,
        End,
        ShowCharacterPalette,
        Paste,
        Cut,
        Copy,
        Newline,
        Up,
        Down,
    ]
);

/// Colors the field paints with; set from the theme.
#[derive(Clone, Copy)]
pub struct InputColors {
    pub placeholder: Hsla,
    pub cursor: Hsla,
    pub selection: Hsla,
}

/// Words that are heard. The guess is drawn paler, and the next one takes its place.
#[derive(Clone, Default)]
struct Heard {
    guess: Range<usize>,
    /// Nothing is there yet, so nobody took care of the space before it.
    first: bool,
    /// The person has changed the guess, so the rest of this piece does not count.
    skip: bool,
}

pub struct TextInput {
    focus_handle: FocusHandle,
    colors: InputColors,
    /// Selectable and copyable, never edited (codes, links).
    read_only: bool,
    /// Drawn as asterisks (a key being typed).
    secret: bool,
    /// Never wraps (a name).
    one_line: bool,
    /// So many letters fit.
    most: usize,
    line_height: f32,
    /// How wide it was the last time it was drawn.
    drawn: Pixels,
    content: SharedString,
    placeholder: SharedString,
    selected_range: Range<usize>,
    selection_reversed: bool,
    marked_range: Option<Range<usize>>,
    /// While somebody speaks: where their words go.
    heard: Option<Heard>,
    last_laid: Option<Laid>,
    last_bounds: Option<Bounds<Pixels>>,
    /// Clicks of the button that is down: a drag goes on by letters, words or lines.
    is_selecting: Option<usize>,
    /// What the first click of it chose.
    selected_first: Range<usize>,
    scroll: ScrollHandle,
    /// The cursor moved and may be out of view.
    reveal: bool,
}

impl TextInput {
    pub fn new(placeholder: impl Into<SharedString>, colors: InputColors, cx: &mut Context<Self>) -> Self {
        TextInput {
            focus_handle: cx.focus_handle(),
            colors,
            read_only: false,
            secret: false,
            one_line: false,
            most: usize::MAX,
            line_height: 20.,
            drawn: px(0.),
            content: "".into(),
            placeholder: placeholder.into(),
            selected_range: 0..0,
            selection_reversed: false,
            marked_range: None,
            heard: None,
            last_laid: None,
            last_bounds: None,
            is_selecting: None,
            selected_first: 0..0,
            scroll: ScrollHandle::new(),
            reveal: false,
        }
    }

    pub fn text(&self) -> String {
        self.content.to_string()
    }

    pub fn set_text(&mut self, text: impl Into<SharedString>, cx: &mut Context<Self>) {
        self.content = text.into();
        let end = self.content.len();
        self.selected_range = end..end;
        self.marked_range = None;
        if self.heard.is_some() {
            self.begin_hearing(cx);
        }
        self.reveal = true;
        cx.notify();
    }

    /// From now on `hear` puts words where the cursor is. Nothing that is there goes away.
    pub fn begin_hearing(&mut self, cx: &mut Context<Self>) {
        let at = self.selected_range.end;
        self.selected_range = at..at;
        self.heard = Some(Heard { guess: at..at, first: true, skip: false });
        cx.notify();
    }

    /// Words in place of the last guess. The next ones come after them if they are final.
    pub fn hear(&mut self, text: &str, last: bool, cx: &mut Context<Self>) {
        let Some(mut h) = self.heard.take() else { return };
        if h.skip {
            h.skip = !last;
            self.heard = Some(h);
            return;
        }
        let (before, after) = (self.content[..h.guess.start].chars().next_back(), self.content[h.guess.end..].chars().next());
        let apart = before.is_none_or(char::is_whitespace);
        let mut words = if apart { text.trim_start().to_string() } else { text.to_string() };
        if !words.is_empty() {
            if h.first && !apart && !words.starts_with(char::is_whitespace) {
                words.insert(0, ' ');
            }
            if after.is_some_and(char::is_alphanumeric) && !words.ends_with(char::is_whitespace) {
                words.push(' ');
            }
        }
        let (old, end) = (h.guess.clone(), h.guess.start + words.len());
        self.content = (self.content[..old.start].to_owned() + &words + &self.content[old.end..]).into();
        // The cursor goes along behind the words, and stays with its letter further on.
        let moved = |at: usize| if at < old.start { at } else if at <= old.end { end } else { at - old.end + end };
        self.selected_range = moved(self.selected_range.start)..moved(self.selected_range.end);
        self.marked_range = self.marked_range.take().map(|m| moved(m.start)..moved(m.end));
        if last {
            h.first &= words.is_empty();
            h.guess = end..end;
        } else {
            h.guess.end = end;
        }
        self.heard = Some(h);
        self.reveal = true;
        cx.notify();
    }

    /// Nobody speaks any more. A guess that is still there stays, as text like any other.
    pub fn end_hearing(&mut self, cx: &mut Context<Self>) {
        self.heard = None;
        cx.notify();
    }

    /// Something was typed or deleted, so the place of the guess is another one.
    fn typed(&mut self, range: &Range<usize>, len: usize) {
        let Some(h) = &mut self.heard else { return };
        let g = h.guess.clone();
        if range.end <= g.start {
            h.guess = g.start - range.len() + len..g.end - range.len() + len;
        } else if range.start < g.end {
            let end = g.end.max(range.end) - range.len() + len;
            (h.guess, h.skip) = (end..end, true);
        }
    }

    /// Empties the field and hands over what was typed (a password on its
    /// way to sudo): the field keeps nothing of it.
    pub fn take_text(&mut self, cx: &mut Context<Self>) -> String {
        let taken = std::mem::replace(&mut self.content, "".into());
        self.heard = None;
        self.selected_range = 0..0;
        self.marked_range = None;
        cx.notify();
        taken.to_string()
    }

    /// Which part of the text is still a guess.
    pub fn guess(&self) -> Range<usize> {
        self.heard.as_ref().filter(|h| !h.skip).map_or(0..0, |h| h.guess.clone())
    }

    /// Empties the field and gives what was in it, with the guess apart.
    pub fn take_heard(&mut self, cx: &mut Context<Self>) -> (String, String) {
        let guess = self.guess();
        let all = self.take_text(cx);
        (all[..guess.start].to_string() + &all[guess.end..], all[guess].to_string())
    }

    pub fn cursor(&self) -> usize {
        self.cursor_offset()
    }

    pub fn set_cursor(&mut self, at: usize, cx: &mut Context<Self>) {
        if self.content.is_char_boundary(at) {
            self.move_to(at, cx);
        }
    }

    pub fn set_placeholder(&mut self, text: impl Into<SharedString>) {
        self.placeholder = text.into();
    }

    pub fn is_empty(&self) -> bool {
        self.content.is_empty()
    }

    pub fn set_colors(&mut self, colors: InputColors) {
        self.colors = colors;
    }

    /// A field that stays on one line, however long its text.
    pub fn one_line(mut self) -> Self {
        self.one_line = true;
        self
    }

    /// A field that takes no more letters than these.
    pub fn at_most(mut self, letters: usize) -> Self {
        self.most = letters;
        self
    }

    pub fn choose_all(&mut self, cx: &mut Context<Self>) {
        self.selected_range = 0..self.content.len();
        cx.notify();
    }

    /// A field whose text is drawn as asterisks: what is typed never shows.
    pub fn secret(mut self) -> Self {
        self.secret = true;
        self
    }

    /// A field you can select and copy from but not edit.
    pub fn read_only(mut self, line_height: f32) -> Self {
        self.read_only = true;
        self.line_height = line_height;
        self
    }

    /// In a line that begins at the right, what comes next is at the left.
    fn turned(&self) -> bool {
        self.last_laid.as_ref().is_some_and(|l| l.begins_right(self.cursor_offset()))
    }

    fn left(&mut self, _: &Left, _: &mut Window, cx: &mut Context<Self>) {
        if self.turned() { self.forth(cx) } else { self.back(cx) }
    }

    fn right(&mut self, _: &Right, _: &mut Window, cx: &mut Context<Self>) {
        if self.turned() { self.back(cx) } else { self.forth(cx) }
    }

    fn back(&mut self, cx: &mut Context<Self>) {
        if self.selected_range.is_empty() {
            self.move_to(self.previous_boundary(self.cursor_offset()), cx);
        } else {
            self.move_to(self.selected_range.start, cx)
        }
    }

    fn forth(&mut self, cx: &mut Context<Self>) {
        if self.selected_range.is_empty() {
            self.move_to(self.next_boundary(self.selected_range.end), cx);
        } else {
            self.move_to(self.selected_range.end, cx)
        }
    }

    fn select_left(&mut self, _: &SelectLeft, _: &mut Window, cx: &mut Context<Self>) {
        let to = if self.turned() { self.next_boundary(self.cursor_offset()) } else { self.previous_boundary(self.cursor_offset()) };
        self.select_to(to, cx);
    }

    fn select_right(&mut self, _: &SelectRight, _: &mut Window, cx: &mut Context<Self>) {
        let to = if self.turned() { self.previous_boundary(self.cursor_offset()) } else { self.next_boundary(self.cursor_offset()) };
        self.select_to(to, cx);
    }

    fn select_all(&mut self, _: &SelectAll, _: &mut Window, cx: &mut Context<Self>) {
        self.move_to(0, cx);
        self.select_to(self.content.len(), cx)
    }

    fn home(&mut self, _: &Home, _: &mut Window, cx: &mut Context<Self>) {
        self.move_to(0, cx);
    }

    fn end(&mut self, _: &End, _: &mut Window, cx: &mut Context<Self>) {
        self.move_to(self.content.len(), cx);
    }

    fn backspace(&mut self, _: &Backspace, window: &mut Window, cx: &mut Context<Self>) {
        if self.selected_range.is_empty() {
            self.select_to(self.previous_boundary(self.cursor_offset()), cx)
        }
        self.replace_text_in_range(None, "", window, cx)
    }

    fn delete(&mut self, _: &Delete, window: &mut Window, cx: &mut Context<Self>) {
        if self.selected_range.is_empty() {
            self.select_to(self.next_boundary(self.cursor_offset()), cx)
        }
        self.replace_text_in_range(None, "", window, cx)
    }

    fn on_mouse_down(
        &mut self,
        event: &MouseDownEvent,
        _window: &mut Window,
        cx: &mut Context<Self>,
    ) {
        // Double-click selects the whole of a short field (a code or a link in one go).
        if event.click_count >= 2 && (self.read_only || self.one_line || self.secret) {
            self.selected_range = 0..self.content.len();
            self.selection_reversed = false;
            self.publish_primary(cx);
            cx.notify();
            return;
        }
        let clicks = (event.click_count.max(1) - 1) % 3 + 1;
        self.is_selecting = Some(clicks);
        if event.modifiers.shift {
            self.selected_first = if self.selection_reversed { self.selected_range.end..self.selected_range.end } else { self.selected_range.start..self.selected_range.start };
            self.drag_to(event.position, cx);
        } else {
            self.selected_first = around(&self.content, self.index_for_mouse_position(event.position, clicks), clicks);
            self.selected_range = self.selected_first.clone();
            self.selection_reversed = false;
            cx.notify();
        }
    }

    fn drag_to(&mut self, position: Point<Pixels>, cx: &mut Context<Self>) {
        let Some(clicks) = self.is_selecting else { return };
        let to = around(&self.content, self.index_for_mouse_position(position, clicks), clicks);
        let first = &self.selected_first;
        self.selection_reversed = to.start < first.start;
        self.selected_range = first.start.min(to.start)..first.end.max(to.end);
        self.reveal = true;
        cx.notify();
    }

    fn on_mouse_up(&mut self, _: &MouseUpEvent, _window: &mut Window, cx: &mut Context<Self>) {
        if self.is_selecting.take().is_some() {
            self.publish_primary(cx);
        }
    }

    /// On Linux, selected text is what middle-click pastes.
    fn publish_primary(&self, cx: &mut Context<Self>) {
        // A secret (a key, a password) never reaches a clipboard.
        if !self.selected_range.is_empty() && !self.secret {
            offer(self.content[self.selected_range.clone()].to_string(), cx);
        }
    }

    fn show_character_palette(
        &mut self,
        _: &ShowCharacterPalette,
        window: &mut Window,
        _: &mut Context<Self>,
    ) {
        window.show_character_palette();
    }

    pub fn paste(&mut self, _: &Paste, window: &mut Window, cx: &mut Context<Self>) {
        let Some(text) = cx.read_from_clipboard().and_then(|item| item.text()) else { return };
        // Files that were copied in a file manager become their paths.
        let text = file_uris(&text).unwrap_or(text).replace("\r\n", "\n").replace('\r', "\n");
        let text = if self.one_line { text.trim().replace('\n', " ") } else { text };
        self.replace_text_in_range(None, &text, window, cx);
    }

    fn copy(&mut self, _: &Copy, _: &mut Window, cx: &mut Context<Self>) {
        if self.selected_range.is_empty() {
            // Something may be chosen elsewhere.
            cx.propagate();
        } else if !self.secret {
            cx.write_to_clipboard(ClipboardItem::new_string(
                self.content[self.selected_range.clone()].to_string(),
            ));
        }
    }
    fn cut(&mut self, _: &Cut, window: &mut Window, cx: &mut Context<Self>) {
        if !self.selected_range.is_empty() && !self.secret {
            cx.write_to_clipboard(ClipboardItem::new_string(
                self.content[self.selected_range.clone()].to_string(),
            ));
            self.replace_text_in_range(None, "", window, cx)
        }
    }

    fn move_to(&mut self, offset: usize, cx: &mut Context<Self>) {
        self.selected_range = offset..offset;
        self.reveal = true;
        cx.notify()
    }

    fn cursor_offset(&self) -> usize {
        if self.selection_reversed {
            self.selected_range.start
        } else {
            self.selected_range.end
        }
    }

    fn index_for_mouse_position(&self, position: Point<Pixels>, clicks: usize) -> usize {
        if self.content.is_empty() {
            return 0;
        }
        let (Some(bounds), Some(laid)) = (self.last_bounds.as_ref(), self.last_laid.as_ref()) else {
            return 0;
        };
        laid.index(point(position.x - bounds.left(), position.y - bounds.top()), clicks > 1)
    }

    /// A line break in the text (shift-enter); enter alone is the composer's.
    fn newline(&mut self, _: &Newline, window: &mut Window, cx: &mut Context<Self>) {
        if self.read_only {
            return;
        }
        let range = self.selected_range.clone();
        self.replace_text_in_range(Some(self.range_to_utf16(&range)), "\n", window, cx);
    }

    /// The cursor one row up or down, keeping its x.
    fn vertical(&mut self, rows: f32, cx: &mut Context<Self>) {
        let Some(laid) = self.last_laid.as_ref() else { return };
        let p = laid.position(self.cursor_offset());
        let target = point(p.x, p.y + laid.line_height * rows + laid.line_height / 2.);
        let at = laid.index(target, false);
        self.move_to(at, cx);
    }

    fn up(&mut self, _: &Up, _: &mut Window, cx: &mut Context<Self>) {
        self.vertical(-1., cx);
    }

    fn down(&mut self, _: &Down, _: &mut Window, cx: &mut Context<Self>) {
        self.vertical(1., cx);
    }

    /// Where the text goes so that the cursor is in view.
    fn show_cursor(&mut self, laid: &Laid, mut bounds: Bounds<Pixels>, window: &Window) -> Bounds<Pixels> {
        if !std::mem::take(&mut self.reveal) {
            return bounds;
        }
        let view = laid.size().height.min(px(ROWS * self.line_height));
        let top = laid.position(self.cursor_offset()).y;
        let mut offset = self.scroll.offset();
        let to = offset.y.min(view - top - laid.line_height).max(-top);
        if to != offset.y {
            bounds.origin.y += to - offset.y;
            offset.y = to;
            self.scroll.set_offset(offset);
            window.on_next_frame(|window, _| window.refresh());
        }
        bounds
    }

    fn select_to(&mut self, offset: usize, cx: &mut Context<Self>) {
        if self.selection_reversed {
            self.selected_range.start = offset
        } else {
            self.selected_range.end = offset
        };
        if self.selected_range.end < self.selected_range.start {
            self.selection_reversed = !self.selection_reversed;
            self.selected_range = self.selected_range.end..self.selected_range.start;
        }
        self.reveal = true;
        cx.notify()
    }

    fn offset_from_utf16(&self, offset: usize) -> usize {
        let mut utf8_offset = 0;
        let mut utf16_count = 0;

        for ch in self.content.chars() {
            if utf16_count >= offset {
                break;
            }
            utf16_count += ch.len_utf16();
            utf8_offset += ch.len_utf8();
        }

        utf8_offset
    }

    fn offset_to_utf16(&self, offset: usize) -> usize {
        let mut utf16_offset = 0;
        let mut utf8_count = 0;

        for ch in self.content.chars() {
            if utf8_count >= offset {
                break;
            }
            utf8_count += ch.len_utf8();
            utf16_offset += ch.len_utf16();
        }

        utf16_offset
    }

    fn range_to_utf16(&self, range: &Range<usize>) -> Range<usize> {
        self.offset_to_utf16(range.start)..self.offset_to_utf16(range.end)
    }

    fn range_from_utf16(&self, range_utf16: &Range<usize>) -> Range<usize> {
        self.offset_from_utf16(range_utf16.start)..self.offset_from_utf16(range_utf16.end)
    }

    fn previous_boundary(&self, offset: usize) -> usize {
        self.content
            .grapheme_indices(true)
            .rev()
            .find_map(|(idx, _)| (idx < offset).then_some(idx))
            .unwrap_or(0)
    }

    fn next_boundary(&self, offset: usize) -> usize {
        self.content
            .grapheme_indices(true)
            .find_map(|(idx, _)| (idx > offset).then_some(idx))
            .unwrap_or(self.content.len())
    }

}

impl EntityInputHandler for TextInput {
    fn text_for_range(
        &mut self,
        range_utf16: Range<usize>,
        actual_range: &mut Option<Range<usize>>,
        _window: &mut Window,
        _cx: &mut Context<Self>,
    ) -> Option<String> {
        let range = self.range_from_utf16(&range_utf16);
        actual_range.replace(self.range_to_utf16(&range));
        Some(self.content[range].to_string())
    }

    fn selected_text_range(
        &mut self,
        _ignore_disabled_input: bool,
        _window: &mut Window,
        _cx: &mut Context<Self>,
    ) -> Option<UTF16Selection> {
        Some(UTF16Selection {
            range: self.range_to_utf16(&self.selected_range),
            reversed: self.selection_reversed,
        })
    }

    fn marked_text_range(
        &self,
        _window: &mut Window,
        _cx: &mut Context<Self>,
    ) -> Option<Range<usize>> {
        self.marked_range
            .as_ref()
            .map(|range| self.range_to_utf16(range))
    }

    fn unmark_text(&mut self, _window: &mut Window, _cx: &mut Context<Self>) {
        self.marked_range = None;
    }

    fn replace_text_in_range(
        &mut self,
        range_utf16: Option<Range<usize>>,
        new_text: &str,
        _: &mut Window,
        cx: &mut Context<Self>,
    ) {
        if self.read_only {
            return;
        }
        let range = range_utf16
            .as_ref()
            .map(|range_utf16| self.range_from_utf16(range_utf16))
            .or(self.marked_range.clone())
            .unwrap_or(self.selected_range.clone());
        let there = self.content[..range.start].chars().count() + self.content[range.end..].chars().count();
        let end = new_text.char_indices().nth(self.most.saturating_sub(there)).map_or(new_text.len(), |(at, _)| at);
        let new_text = &new_text[..end];

        self.typed(&range, new_text.len());
        self.content =
            (self.content[0..range.start].to_owned() + new_text + &self.content[range.end..])
                .into();
        self.selected_range = range.start + new_text.len()..range.start + new_text.len();
        self.marked_range.take();
        self.reveal = true;
        cx.notify();
    }

    fn replace_and_mark_text_in_range(
        &mut self,
        range_utf16: Option<Range<usize>>,
        new_text: &str,
        new_selected_range_utf16: Option<Range<usize>>,
        _window: &mut Window,
        cx: &mut Context<Self>,
    ) {
        if self.read_only {
            return;
        }
        let range = range_utf16
            .as_ref()
            .map(|range_utf16| self.range_from_utf16(range_utf16))
            .or(self.marked_range.clone())
            .unwrap_or(self.selected_range.clone());

        self.typed(&range, new_text.len());
        self.content =
            (self.content[0..range.start].to_owned() + new_text + &self.content[range.end..])
                .into();
        if !new_text.is_empty() {
            self.marked_range = Some(range.start..range.start + new_text.len());
        } else {
            self.marked_range = None;
        }
        self.selected_range = new_selected_range_utf16
            .as_ref()
            .map(|range_utf16| self.range_from_utf16(range_utf16))
            .map(|new_range| new_range.start + range.start..new_range.end + range.end)
            .unwrap_or_else(|| range.start + new_text.len()..range.start + new_text.len());

        cx.notify();
    }

    fn bounds_for_range(
        &mut self,
        range_utf16: Range<usize>,
        bounds: Bounds<Pixels>,
        _window: &mut Window,
        _cx: &mut Context<Self>,
    ) -> Option<Bounds<Pixels>> {
        let laid = self.last_laid.as_ref()?;
        let range = self.range_from_utf16(&range_utf16);
        let (a, b) = (laid.position(range.start), laid.position(range.end));
        Some(Bounds::from_corners(point(bounds.left() + a.x.min(b.x), bounds.top() + a.y), point(bounds.left() + a.x.max(b.x), bounds.top() + b.y + laid.line_height)))
    }

    fn character_index_for_point(
        &mut self,
        point: gpui::Point<Pixels>,
        _window: &mut Window,
        _cx: &mut Context<Self>,
    ) -> Option<usize> {
        let bounds = self.last_bounds?;
        let laid = self.last_laid.as_ref()?;
        let utf8_index = laid.index(gpui::point(point.x - bounds.left(), point.y - bounds.top()), false);
        Some(self.offset_to_utf16(utf8_index))
    }
}

struct TextElement {
    input: Entity<TextInput>,
}

struct PrepaintState {
    /// Where the text is, if it was scrolled to show the cursor.
    bounds: Bounds<Pixels>,
    laid: Option<Laid>,
    cursor: Option<PaintQuad>,
    selection: Vec<PaintQuad>,
}

impl IntoElement for TextElement {
    type Element = Self;

    fn into_element(self) -> Self::Element {
        self
    }
}

impl TextElement {
    /// Shapes the field's text (or its placeholder) wrapped at `width`.
    fn lay_out(&self, width: Pixels, style: &TextStyle, window: &mut Window, cx: &mut App) -> (Laid, bool) {
        let input = self.input.read(cx);
        let content = input.content.clone();
        let placeholder = content.is_empty();
        let (display_text, text_color) = if placeholder {
            (input.placeholder.clone(), input.colors.placeholder)
        } else if input.secret {
            // One asterisk per byte keeps every index into the drawn text valid.
            (SharedString::from(content.chars().map(|c| "*".repeat(c.len_utf8())).collect::<String>()), style.color)
        } else {
            (content, style.color)
        };
        let run = TextRun { len: display_text.len(), font: style.font(), color: text_color, background_color: None, underline: None, strikethrough: None };
        let (marked, guess) = match placeholder {
            true => (0..0, 0..0),
            false => (input.marked_range.clone().unwrap_or_default(), input.heard.as_ref().map(|h| h.guess.clone()).unwrap_or_default()),
        };
        let mut ends = [marked.start, marked.end, guess.start, guess.end, display_text.len()];
        ends.sort();
        let mut at = 0;
        let mut runs = vec![];
        for end in ends {
            if end > at {
                let color = if guess.contains(&at) { input.colors.placeholder } else { run.color };
                let underline = marked.contains(&at).then_some(UnderlineStyle { color: Some(color), thickness: px(1.0), wavy: false });
                runs.push(TextRun { len: end - at, color, underline, ..run.clone() });
                at = end;
            }
        }
        let font_size = style.font_size.to_pixels(window.rem_size());
        let line_height = style.line_height_in_pixels(window.rem_size());
        // A read-only field (a sign-in code, a link) stays on one line.
        let wrap = { let input = self.input.read(cx); (!input.read_only && !input.one_line).then(|| width.max(px(1.))) };
        let mut laid = Laid::new(&display_text, font_size, &runs, wrap, line_height, &[], false, window);
        laid.wide = width;
        (laid, placeholder)
    }
}

impl Element for TextElement {
    type RequestLayoutState = ();
    type PrepaintState = PrepaintState;

    fn id(&self) -> Option<ElementId> {
        None
    }

    fn source_location(&self) -> Option<&'static core::panic::Location<'static>> {
        None
    }

    fn request_layout(
        &mut self,
        _id: Option<&GlobalElementId>,
        _inspector_id: Option<&gpui::InspectorElementId>,
        window: &mut Window,
        _cx: &mut App,
    ) -> (LayoutId, Self::RequestLayoutState) {
        let mut style = Style::default();
        style.size.width = relative(1.).into();
        // As tall as the wrapped text: the field grows as you type. It is measured when the window no
        // longer knows the size, font and line height that hold here, so they go along.
        let text = window.text_style();
        let element = TextElement { input: self.input.clone() };
        let id = window.request_measured_layout(style, move |known, available, window, cx| {
            let width = known.width.or(match available.width {
                gpui::AvailableSpace::Definite(w) => Some(w),
                _ => None,
            });
            let line_height = text.line_height_in_pixels(window.rem_size());
            // The layout also tries it in places that are too narrow for a word. The box would
            // become as tall as that, so there it says how tall it really is.
            let height = match width.filter(|w| *w > px(80.)).unwrap_or(element.input.read(cx).drawn) {
                w if w > px(0.) => element.lay_out(w, &text, window, cx).0.size().height.max(line_height),
                _ => line_height,
            };
            size(width.unwrap_or(px(0.)), height)
        });
        (id, ())
    }

    fn prepaint(
        &mut self,
        _id: Option<&GlobalElementId>,
        _inspector_id: Option<&gpui::InspectorElementId>,
        bounds: Bounds<Pixels>,
        _request_layout: &mut Self::RequestLayoutState,
        window: &mut Window,
        cx: &mut App,
    ) -> Self::PrepaintState {
        if self.input.read(cx).drawn != bounds.size.width {
            self.input.update(cx, |i, _| i.drawn = bounds.size.width);
            window.request_animation_frame();
        }
        let (laid, placeholder) = self.lay_out(bounds.size.width, &window.text_style(), window, cx);
        let bounds = self.input.update(cx, |input, _| input.show_cursor(&laid, bounds, window));
        let input = self.input.read(cx);
        let selected_range = input.selected_range.clone();
        let cursor_at = input.cursor_offset();
        let line_height = laid.line_height;
        let at = |index: usize| {
            let p = if placeholder { point(px(0.), px(0.)) } else { laid.position(index) };
            point(bounds.left() + p.x, bounds.top() + p.y)
        };
        let (selection, cursor) = if selected_range.is_empty() {
            let mut p = at(cursor_at);
            // Before the first letter of Hebrew it would be past the edge.
            p.x = p.x.min(bounds.right() - px(2.)).max(bounds.left());
            (Vec::new(), Some(fill(Bounds::new(p, size(px(2.), line_height)), input.colors.cursor)))
        } else {
            let quads = laid.marks(&selected_range).into_iter().map(|m| fill(Bounds::new(bounds.origin + m.origin, m.size), input.colors.selection)).collect();
            (quads, None)
        };
        PrepaintState { bounds, laid: Some(laid), cursor, selection }
    }

    fn paint(
        &mut self,
        _id: Option<&GlobalElementId>,
        _inspector_id: Option<&gpui::InspectorElementId>,
        _: Bounds<Pixels>,
        _request_layout: &mut Self::RequestLayoutState,
        prepaint: &mut Self::PrepaintState,
        window: &mut Window,
        cx: &mut App,
    ) {
        let bounds = prepaint.bounds;
        let focus_handle = self.input.read(cx).focus_handle.clone();
        window.handle_input(&focus_handle, ElementInputHandler::new(bounds, self.input.clone()), cx);
        // While the button is down the mouse counts everywhere, also outside of the field.
        if self.input.read(cx).is_selecting.is_some() {
            let input = self.input.clone();
            window.on_mouse_event(move |e: &MouseMoveEvent, phase, _, cx| {
                if phase.bubble() {
                    input.update(cx, |i, cx| i.drag_to(e.position, cx));
                }
            });
        }
        // What is chosen shows where the keys go.
        if focus_handle.is_focused(window) {
            for quad in prepaint.selection.drain(..) {
                window.paint_quad(quad);
            }
        }
        let laid = prepaint.laid.take().unwrap();
        laid.paint(bounds.origin, window, cx);
        if focus_handle.is_focused(window)
            && let Some(cursor) = prepaint.cursor.take()
        {
            window.paint_quad(cursor);
        }
        self.input.update(cx, |input, _cx| {
            input.last_laid = Some(laid);
            input.last_bounds = Some(bounds);
        });
    }
}

impl Render for TextInput {
    fn render(&mut self, _window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        div()
            .flex()
            .key_context("TextInput")
            .track_focus(&self.focus_handle(cx))
            .cursor(CursorStyle::IBeam)
            .on_action(cx.listener(Self::backspace))
            .on_action(cx.listener(Self::delete))
            .on_action(cx.listener(Self::left))
            .on_action(cx.listener(Self::right))
            .on_action(cx.listener(Self::select_left))
            .on_action(cx.listener(Self::select_right))
            .on_action(cx.listener(Self::select_all))
            .on_action(cx.listener(Self::home))
            .on_action(cx.listener(Self::end))
            .on_action(cx.listener(Self::show_character_palette))
            .on_action(cx.listener(Self::paste))
            .on_action(cx.listener(Self::cut))
            .on_action(cx.listener(Self::copy))
            .on_action(cx.listener(Self::newline))
            .on_action(cx.listener(Self::up))
            .on_action(cx.listener(Self::down))
            .on_mouse_down(MouseButton::Left, cx.listener(Self::on_mouse_down))
            .on_mouse_up(MouseButton::Left, cx.listener(Self::on_mouse_up))
            .on_mouse_up_out(MouseButton::Left, cx.listener(Self::on_mouse_up))
            .w_full()
            .line_height(px(self.line_height))
            .child(
                div()
                    .id("text")
                    .w_full()
                    .max_h(px(ROWS * self.line_height))
                    .overflow_y_scroll()
                    .track_scroll(&self.scroll)
                    .child(TextElement { input: cx.entity() }),
            )
    }
}

impl Focusable for TextInput {
    fn focus_handle(&self, _: &App) -> FocusHandle {
        self.focus_handle.clone()
    }
}

/// The files of a text/uri-list paste: every non-empty line a file:// URI.
pub fn file_uris(text: &str) -> Option<String> {
    let lines: Vec<&str> = text.lines().map(str::trim).filter(|l| !l.is_empty() && !l.starts_with('#')).collect();
    if lines.is_empty() {
        return None;
    }
    lines.iter().map(|l| l.strip_prefix("file://").map(percent_decode)).collect::<Option<Vec<_>>>().map(|l| l.join("\n"))
}

/// %XX escapes in a file URI's path.
fn percent_decode(path: &str) -> String {
    let bytes = path.as_bytes();
    let mut out = Vec::with_capacity(bytes.len());
    let mut i = 0;
    while i < bytes.len() {
        if bytes[i] == b'%' && i + 2 < bytes.len() {
            if let Ok(b) = u8::from_str_radix(&path[i + 1..i + 3], 16) {
                out.push(b);
                i += 3;
                continue;
            }
        }
        out.push(bytes[i]);
        i += 1;
    }
    String::from_utf8_lossy(&out).into_owned()
}

