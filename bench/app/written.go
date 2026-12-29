package main

import (
	"fmt"
	"image"
	"slices"
	"strings"
	"time"
)

const (
	guide = "https://example.com/guide_(new)?a=1"
	bare  = "https://example.com/bare"
)

// linksAndTables looks at answers with links and tables: what a click opens, that a table is one
// with and without lines at its sides, in a wide and a narrow window, also while it is written, and
// what is copied.
func (p *person) linksAndTables() {
	first := image.Rect(reply.Min.X, 140, reply.Min.X+90, 158) // the first words of an answer
	at := first.Min.Add(image.Pt(20, 9))
	answers := func(text string) {
		p.set("orchestrator", plays(text))
		p.say("Show me")
		p.still()
	}
	opened := func() []string { return strings.Fields(p.log("opened")) }
	before := opened()
	opens := func(link string) {
		before = append(before, link)
		p.until("a click did not open "+link, func() bool { return slices.Equal(opened(), before) })
	}

	// What must open nothing comes first, so it has the time of all the others to do it.
	for _, other := range []string{"[Read this](file:///etc/hosts)", "[Read this](javascript:alert(1))", "[Read this](xdg-open)", "`[Read this](" + guide + ")`", "```\n" + bare + "\n```"} {
		answers(other)
		p.click(at)
		p.click(at.Add(image.Pt(12, 34))) // in a block of code, below its name
	}
	answers(bare + ". And more.")
	p.click(at)
	opens(bare)
	for text, link := range map[string]string{"www.example.com/tea. And more.": "https://www.example.com/tea", "`" + bare + "` is code.": bare} {
		answers(text)
		p.click(at)
		opens(link)
	}
	p.set("orchestrator", plays("Yes."))
	p.say("Look at " + bare)
	p.still()
	p.click(image.Pt(p.composer().Max.X-40, 99)) // in the message of the person
	opens(bare)
	text := "[Read this](" + guide + " \"The guide\") and **more**."
	answers(text)
	p.pull(at, at.Add(image.Pt(40, 0))) // selects
	time.Sleep(600 * time.Millisecond)  // or the next click is the second of two
	p.click(at)
	opens(guide)
	p.click(image.Pt(middle.Max.X-40, middle.Max.Y-40)) // nothing is selected any more
	p.still()
	was := p.look()
	p.xdo("mousemove", fmt.Sprint(at.X), fmt.Sprint(at.Y))
	p.until("the address of a link is not shown under the mouse", func() bool {
		return p.look().changed(was, image.Rect(first.Min.X, first.Max.Y+4, first.Min.X+200, first.Max.Y+34)) > 300
	})
	p.modelPicture("link under the mouse")
	p.copiesAll(text)

	// Both kinds of table look the same, and other than the same lines in a block of code.
	sides := "| Tea | Price | About |\n|---|:-:|--:|\n| [Green](" + guide + ") | 4 | Light, and best with water that does not boil |\n| Black | `a|b` | Strong, for the morning, also with milk |"
	none := "Tea | Price | About\n--- | --- | ---\n[Green](" + guide + ") | 4 | Light, and best with water that does not boil\nBlack | `a|b` | Strong, for the morning, also with milk"
	wide := func() image.Rectangle { return image.Rect(p.composer().Min.X-4, 120, p.composer().Max.X, 290) }
	answers("```\n" + none + "\n```")
	code := p.look()
	// In a narrow window the columns of this one do not fit beside each other, so its rows are lists.
	many := []string{"Tea | Country | Price | Minutes | Temperature | Reviews\n--- | --- | --- | --- | --- | ---\nGreen | Japan | 4 | 2 | 70 | Excellent\nBlack | India | 3 | 4 | 95 | Good", ""}
	for l := range strings.Lines(many[0]) {
		many[1] += "| " + strings.TrimSuffix(l, "\n") + " |\n"
	}
	many[1] = strings.TrimSpace(many[1])
	widths := []int{width, 900, 760}
	var looks [2][]*picture
	for i, texts := range [][]string{{many[0], none}, {many[1], sides}} {
		for j, text := range texts {
			answers(text)
			for _, w := range widths {
				if w == 760 {
					p.tile(w)
				} else if w != width {
					p.resize(w, height)
				}
				looks[i] = append(looks[i], p.look())
				p.modelPicture(fmt.Sprintf("table %d%d at %d wide", i+1, j+1, w))
			}
			p.resize(width, height)
		}
	}
	for i, one := range looks[0] {
		w := widths[i%len(widths)]
		in := image.Rect(left.Max.X+10, 130, w-right.Dx()-4, 480)
		if n := one.changed(looks[1][i], in); n > least(in) {
			fail("at %d wide a table without lines at its sides looks different: %d dots", w, n)
		}
	}
	if looks[0][len(widths)].changed(code, wide()) < least(wide()) {
		fail("a table looks like code")
	}
	p.click(at.Add(image.Pt(0, 36)))
	opens(guide)
	p.copiesAll(sides)

	// It stops with half of a link, then with half of the line below a head, then with half a row.
	p.set("orchestrator", plays("[Read this](https://exam\fple.com/x)\n\nTea | Price\n--\f- | ---\nGreen | 4\nBla\fck | 5"))
	var model struct{ Model string }
	p.setting("orchestrator", &model)
	need(0, p.C.Set(bg, "orchestrator", map[string]string{"model": model.Model + "&hold=2500"}))
	p.key("ctrl+n")
	p.click(box)
	p.write("Write slowly")
	p.still()
	was = p.look()
	p.key("Return")
	p.shows("the first half of a link", first, was)
	time.Sleep(300 * time.Millisecond)
	half := p.look()
	p.click(at) // there is no whole address yet
	p.modelPicture("half a link")
	beside := image.Rect(first.Max.X, first.Min.Y, middle.Max.X, first.Max.Y)
	if n := half.ink(beside); n > 0 {
		fail("half a link shows its address: %d dots beside its name", n)
	}
	under := image.Rect(first.Min.X, first.Max.Y+4, middle.Max.X, first.Max.Y+34)
	p.until("the head of a table is not shown", func() bool { return p.look().changed(half, under) > 150 })
	time.Sleep(300 * time.Millisecond)
	head := p.look()
	p.modelPicture("half a head")
	p.until("no more of the table is shown", func() bool {
		return p.look().changed(head, under.Add(image.Pt(0, 34))) > 300
	})
	p.modelPicture("half a table")
	p.until("the slow answer does not end", func() bool { return need(p.C.Status(bg)).Running == 0 })
	p.still()
	tea := image.Rect(under.Min.X, under.Min.Y, under.Min.X+26, under.Max.Y) // what is beside it moves when a longer word comes below
	if n := p.look().changed(head, tea); n > 20 {
		fail("the head of a table looked different while it was written: %d dots", n)
	}
	if !slices.Equal(opened(), before) {
		fail("the browser was asked for %q, and it should be %q", opened(), before)
	}
}

// copiesAll clicks the small button at the first answer, and sends what it copied: so Swarm can say
// what that was.
func (p *person) copiesAll(text string) {
	p.xdo("mousemove", fmt.Sprint(middle.Max.X-100), "150")
	p.still()
	edge := p.composer().Max.X
	p.click(image.Pt(edge-20, 137))
	p.click(box)
	p.key("ctrl+v")
	p.key("Return")
	p.until("what was copied did not arrive", func() bool { return len(p.messages(p.thread, "user")) == 2 })
	if got := p.messages(p.thread, "user")[1]; got != text {
		fail("the message %q was copied as %q", text, got)
	}
	p.until("there is no answer to it", func() bool { return need(p.C.Status(bg)).Running == 0 })
}
