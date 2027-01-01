//! A table. Its columns are as wide as their text if there is room for that, and otherwise their
//! text wraps. Where not even the longest words fit beside each other, each row is a list: the
//! head of each column with its cell beside it.

use std::rc::Rc;

use gpui::prelude::*;
use gpui::{App, AvailableSpace, Bounds, Element, ElementId, GlobalElementId, Hsla, InspectorElementId, LayoutId, Pixels, Size, Style, Window, fill, point, px, size};

use crate::select::{Placed, Shape, Words};

/// Between two columns, and above and below a row.
const GAP: Pixels = px(18.);
const ROOM: Pixels = px(6.);
/// A longer word, such as an address, can break.
const WORD: Pixels = px(160.);
/// Between two cells of a row that is a list.
const NEAR: Pixels = px(2.);

pub struct Table {
    cells: Vec<Words>,
    columns: usize,
    line: Hsla,
}

/// Its cells, row by row and the head first.
pub fn table(cells: Vec<Words>, columns: usize, line: Hsla) -> Table {
    Table { cells, columns, line }
}

struct Plan {
    /// Where each cell is. In a list the head has no place of its own.
    cells: Vec<Bounds<Pixels>>,
    /// The heads that a list has beside its cells, and where.
    heads: Vec<(usize, Bounds<Pixels>)>,
    /// Between the rows.
    lines: Vec<Pixels>,
    size: Size<Pixels>,
}

fn plan(cells: &[Rc<Shape>], columns: usize, room: Option<Pixels>, window: &Window) -> Plan {
    let most = |c: usize, f: &dyn Fn(&Shape) -> Pixels| cells.iter().skip(c).step_by(columns).map(|s| f(s)).fold(px(0.), Pixels::max).ceil();
    let full: Vec<Pixels> = (0..columns).map(|c| most(c, &|s| s.size(None, window).width)).collect();
    let sum = |w: &[Pixels]| w.iter().fold(px(0.), |a, b| a + *b);
    let gaps = GAP * (columns - 1) as f32;
    let free = room.map_or(sum(&full), |r| r - gaps);
    let mut p = Plan { cells: vec![], heads: vec![], lines: vec![], size: size(room.unwrap_or(px(0.)), px(0.)) };
    let mut y = px(0.);
    let mut widths = full.clone();
    if sum(&full) > free {
        let least: Vec<Pixels> = (0..columns).map(|c| most(c, &|s| s.word(window).min(WORD))).collect();
        if sum(&least) > free {
            let room = room.unwrap_or(px(0.));
            let side = cells[..columns].iter().map(|s| s.size(None, window).width).fold(px(1.), Pixels::max).min(room * 0.4).ceil();
            let wide = (room - side - GAP / 2.).max(px(1.)).floor();
            p.cells = vec![Bounds::default(); columns];
            for (i, cell) in cells.iter().enumerate().skip(columns) {
                let c = i % columns;
                if c == 0 && i > columns {
                    p.lines.push(y + ROOM);
                    y += ROOM * 2.;
                }
                let (head, own) = (cells[c].size(Some(side), window).height, cell.size(Some(wide), window).height);
                p.heads.push((c, Bounds::new(point(px(0.), y), size(side, head))));
                p.cells.push(Bounds::new(point(side + GAP / 2., y), size(wide, head.max(own))));
                y += head.max(own) + NEAR;
            }
            // Only a head yet.
            if cells.len() == columns {
                p.cells.clear();
                for cell in cells {
                    let s = size(room, cell.size(Some(room), window).height);
                    p.cells.push(Bounds::new(point(px(0.), y), s));
                    y += s.height;
                }
            }
            p.size.height = y;
            return p;
        }
        // Who needs more gets more of what is left.
        let part = (free - sum(&least)) / (sum(&full) - sum(&least));
        widths = least.iter().zip(&full).map(|(l, f)| (*l + (*f - *l) * part).floor().max(*l)).collect();
    }
    for (n, row) in cells.chunks(columns).enumerate() {
        if n > 0 {
            y += ROOM;
            p.lines.push(y);
            y += ROOM;
        }
        let high = row.iter().zip(&widths).map(|(s, w)| s.size(Some(*w), window).height).fold(px(0.), Pixels::max);
        let mut x = px(0.);
        for w in widths.iter().take(row.len()) {
            p.cells.push(Bounds::new(point(x, y), size(*w, high)));
            x += *w + GAP;
        }
        y += high;
    }
    p.size = size(sum(&widths) + gaps, y);
    p
}

pub struct Laid {
    cells: Vec<Placed>,
    heads: Vec<(usize, Bounds<Pixels>, Placed)>,
    plan: Plan,
}

impl IntoElement for Table {
    type Element = Self;

    fn into_element(self) -> Self {
        self
    }
}

impl Element for Table {
    type RequestLayoutState = Vec<Rc<Shape>>;
    type PrepaintState = Laid;

    fn id(&self) -> Option<ElementId> {
        None
    }

    fn source_location(&self) -> Option<&'static std::panic::Location<'static>> {
        None
    }

    fn request_layout(&mut self, _: Option<&GlobalElementId>, _: Option<&InspectorElementId>, window: &mut Window, _: &mut App) -> (LayoutId, Vec<Rc<Shape>>) {
        let shapes: Vec<Rc<Shape>> = self.cells.iter_mut().map(|c| c.shape(window)).collect();
        let (own, columns) = (shapes.clone(), self.columns);
        let id = window.request_measured_layout(Style::default(), move |known, available, window, _| {
            let room = match (known.width, available.width) {
                (Some(w), _) | (None, AvailableSpace::Definite(w)) => Some(w),
                (None, AvailableSpace::MaxContent) => None,
                // It fits everywhere if it has to.
                (None, AvailableSpace::MinContent) => return size(px(0.), window.line_height()),
            };
            plan(&shapes, columns, room, window).size
        });
        (id, own)
    }

    fn prepaint(&mut self, _: Option<&GlobalElementId>, _: Option<&InspectorElementId>, bounds: Bounds<Pixels>, shapes: &mut Vec<Rc<Shape>>, window: &mut Window, cx: &mut App) -> Laid {
        let plan = plan(shapes, self.columns, Some(bounds.size.width), window);
        let at = |b: &Bounds<Pixels>| Bounds::new(bounds.origin + b.origin, b.size);
        let cells = self.cells.iter().zip(shapes.iter()).zip(&plan.cells).map(|((c, s), b)| c.place(at(b), s, true, window, cx)).collect();
        let heads = plan.heads.iter().map(|(c, b)| (*c, at(b), self.cells[*c].place(at(b), &shapes[*c], false, window, cx))).collect();
        Laid { cells, heads, plan }
    }

    fn paint(&mut self, _: Option<&GlobalElementId>, _: Option<&InspectorElementId>, bounds: Bounds<Pixels>, _: &mut Vec<Rc<Shape>>, laid: &mut Laid, window: &mut Window, cx: &mut App) {
        for y in &laid.plan.lines {
            window.paint_quad(fill(Bounds::new(bounds.origin + point(px(0.), *y), size(laid.plan.size.width, px(1.))), self.line));
        }
        for ((c, placed), b) in self.cells.iter().zip(&laid.cells).zip(&laid.plan.cells) {
            c.draw(Bounds::new(bounds.origin + b.origin, b.size), placed, window, cx);
        }
        for (c, b, placed) in &laid.heads {
            self.cells[*c].draw(*b, placed, window, cx);
        }
    }
}
