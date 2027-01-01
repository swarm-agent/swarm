package main

import (
	"fmt"
	"image"
	"strings"
)

// marksStay looks whether a line begins with a mark that belongs to the word before it. Every line of this answer ends
// with one, and the window gets less wide in steps that are smaller than a mark, so in some of them only the mark
// does not fit. A line that is hardly wider than one letter is such a mark.
func (p *person) marksStay() {
	const begins = "Say how the small green tea from the end of the very long road is "
	var lines []string
	for _, end := range []string{"called?", "**called**?", "`called`?", "[called](https://example.com/tea)?", "called!", "“called”", "(called)", "`called`;", "\"called\"?)", "**called** ?"} {
		lines = append(lines, begins+end)
	}
	p.set("orchestrator", plays(strings.Join(lines, "\n\n")))
	p.say("Show me")
	wrapped := 0
	for w := width; w > width-125; w -= 5 {
		p.resize(w, height)
		p.still()
		p.modelPicture(fmt.Sprintf("marks at %d wide", w))
		bar := p.composer()
		s := p.look()
		in := image.Rect(bar.Min.X-4, 110, bar.Max.X, bar.Min.Y-20)
		rows := s.rowsOf(in)
		if len(rows) < len(lines) {
			fail("at %d wide there are only %d lines of text", w, len(rows))
		}
		wrapped = max(wrapped, len(rows)-len(lines))
		for _, r := range rows {
			if r.Dx() < 14 && r.Min.X < in.Min.X+14 {
				p.modelPicture("a mark alone")
				fail("at %d wide a mark stands alone at the beginning of a line, at %v", w, r)
			}
		}
	}
	if wrapped < len(lines) {
		fail("only %d of %d lines wrapped, so this shows nothing", wrapped, len(lines))
	}
	p.resize(width, height)
	p.still()
}

// rowsOf is where the ink of each line of text is. In a mark such as ; there is a small gap.
func (p *picture) rowsOf(in image.Rectangle) (rows []image.Rectangle) {
	back, gap := p.back(in), 9
	for y := in.Min.Y; y < in.Max.Y; y++ {
		from, to := in.Max.X, 0
		for x := in.Min.X; x < in.Max.X; x++ {
			if far(p.at(x, y), back) {
				from, to = min(from, x), x+1
			}
		}
		if to == 0 {
			gap++
			continue
		}
		row := image.Rect(from, y, to, y+1)
		if gap > 4 {
			rows = append(rows, row)
		} else {
			rows[len(rows)-1] = rows[len(rows)-1].Union(row)
		}
		gap = 0
	}
	return
}
