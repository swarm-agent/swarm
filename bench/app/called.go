package main

import (
	"fmt"
	"image"
	"strings"
	"time"

	. "swarm/bench/kit"
	"swarm/client"
	"swarm/wire"
)

// Where the name of the companion stands: at the left, and above its conversation.
var (
	nameLeft  = image.Rect(62, 56, 214, 79)
	nameAbove = image.Rect(left.Max.X+20, 12, left.Max.X+280, 41)
	headLine  = image.Rect(left.Max.X+20, 8, right.Min.X, 44) // the title of a thread, and its tag
)

const longTitle = "Find a tea for this winter that my mother and all of her neighbors would like"

func (p *person) called() string { return need(p.C.Companion(bg)).Name }

func (p *person) double(at image.Point) {
	p.xdo("mousemove", fmt.Sprint(at.X), fmt.Sprint(at.Y), "sleep", "0.05", "click", "--repeat", "2", "--delay", "60", "1", "sleep", "0.05", "mousemove", fmt.Sprint(width/2), "2")
}

// tagIn says whether the tag of the companion is there, in the usual theme. Bold letters can look like its frame, but have
// another color.
func (p *picture) tagIn(in image.Rectangle) bool {
	for x := in.Min.X; x < in.Max.X; x++ {
		if at, ok := p.faceIn(image.Rect(x, in.Min.Y, x+1, in.Max.Y)); ok && !far(p.at(at.X, at.Y), accent) {
			return true
		}
	}
	return false
}

// faces is how many marks of the companion are in the list of threads.
func (p *picture) faces() (n int) {
	for in := image.Rect(12, companionRow.Max.Y, 30, height-180); ; n++ {
		at, ok := p.faceIn(in)
		if !ok {
			return
		}
		in.Min.Y = at.Y + 12
	}
}

// callsIt gives the companion another name with a double click, at the left and above its conversation.
func (p *person) callsIt() {
	was := p.called()
	if was != "Companion" {
		fail("the companion is called %q at first", was)
	}
	side, above := image.Pt(nameLeft.Min.X+20, 68), image.Pt(nameAbove.Min.X+30, 26)
	field := func(in image.Rectangle) bool { return p.look().accents(in) > 150 } // its frame
	asks := func(at image.Point, in image.Rectangle) {
		p.still()
		p.double(at)
		p.until("a double click on the name did not make it a field", func() bool { return field(in) })
	}
	stays := func(how, name string, in image.Rectangle) {
		p.until(how+" did not close the field", func() bool { return !field(in) })
		time.Sleep(200 * time.Millisecond)
		if now := p.called(); now != name {
			fail("%s made the name %q, not %q", how, now, name)
		}
	}

	// One click only opens, at once.
	p.key("ctrl+n")
	p.until("the companion is still open", func() bool { return !p.companionOpen() })
	p.still()
	began := time.Now()
	p.click(side)
	p.until("a click on the name did not open the companion", p.companionOpen)
	Number("a click on the name opens the companion, s", time.Since(began).Seconds(), 0)
	p.still()
	if field(nameLeft) {
		fail("one click on the name made it a field")
	}

	// From another thread, and the whole old name goes with the first letter.
	p.key("ctrl+n")
	p.until("the companion is still open", func() bool { return !p.companionOpen() })
	old := p.look()
	asks(side, nameLeft)
	p.modelPicture("name, a field at the left")
	p.write("Max")
	p.key("Return")
	p.until("the companion did not get its name", func() bool { return p.called() == "Max" })
	stays("Enter", "Max", nameLeft)
	p.changes("the new name at the left", nameLeft, old)
	p.until("the companion is not open after the double click", p.companionOpen)
	p.still()
	p.modelPicture("name, Max")

	asks(side, nameLeft)
	p.write("Bob")
	p.key("Escape")
	stays("Escape", "Max", nameLeft)
	asks(side, nameLeft)
	p.write("Bob")
	p.click(box)
	stays("a click into the box", "Max", nameLeft)
	asks(above, nameAbove)
	p.write("Bob")
	p.click(image.Pt(middle.Max.X-12, middle.Max.Y-60)) // where nothing takes the keys
	stays("a click beside everything", "Max", nameAbove)

	asks(above, nameAbove)
	p.modelPicture("name, a field above the conversation")
	p.key("BackSpace")
	p.key("Return")
	time.Sleep(300 * time.Millisecond)
	if !field(nameAbove) || p.called() != "Max" {
		fail("an empty name was taken, or the field closed: %q", p.called())
	}
	p.write("Ada  of the whole world, and more")
	p.key("Return")
	p.until("the companion did not get the name from above", func() bool { return p.called() != "Max" })
	stays("Enter", "Ada of the whole wo", nameAbove)

	// Another client gives it one, in both places.
	p.still()
	old = p.look()
	p.set(wire.CompanionName, "Zoe")
	p.changes("the name from another client at the left", nameLeft, old)
	p.changes("the name from another client above the conversation", nameAbove, old)

	// The tag of a thread, and its tag after another name.
	n := p.look().faces()
	t := need(client.AsCompanion{C: p.C}.Start(bg, wire.NewThread{Title: longTitle, Text: "Find a tea."}))
	p.until("the new thread has no tag in the list", func() bool { return p.look().faces() == n+1 })
	p.rest()
	p.still()
	p.click(image.Pt(120, p.look().face()))
	p.until("the thread is not open, or has no tag at the top", func() bool { return p.look().tagIn(headLine) && !p.companionOpen() })
	p.still()
	old = p.look()
	p.set(wire.CompanionName, strings.Repeat("W", 20))
	p.changes("the new name in the tag at the top", headLine, old)
	p.still()
	p.modelPicture("name, the longest one")
	p.resize(900, 600)
	if !p.look().tagIn(image.Rect(headLine.Min.X, headLine.Min.Y, 900-right.Dx(), headLine.Max.Y)) {
		fail("the tag is not at the top of a small window")
	}
	p.modelPicture("name, the longest one, small")
	p.resize(width, height)
	p.still()

	p.write("I like the green one")
	p.key("Return")
	p.until("the thread is not the person's", func() bool { return need(p.C.Session(bg, t.ID)).Lead.Taken > 0 })
	p.rest()
	p.until("the thread has its tag after it was taken over", func() bool {
		s := p.look()
		return !s.tagIn(headLine) && s.faces() == n
	})
	p.modelPicture("name, taken over")
	need(p.C.GiveBack(bg, t.ID))
	p.until("the thread has no tag after it was given back", func() bool {
		s := p.look()
		return s.tagIn(headLine) && s.faces() == n+1
	})
	p.set(wire.CompanionName, was)
	p.rest()
}

// calledInAll only takes pictures, in every theme: a long title with a usual name and the longest one, and the field.
func (p *person) calledInAll() {
	t := need(client.AsCompanion{C: p.C}.Start(bg, wire.NewThread{Title: longTitle, Text: "Find a tea."}))
	p.until("the thread did not end", func() bool { return need(p.C.Session(bg, t.ID)).Status == wire.Idle })
	p.rest()
	for i := range 5 {
		p.goTo("settings", toSettings)
		p.still()
		p.click(graphite.Add(sand.Sub(graphite).Mul(i).Div(4)))
		p.still()
		theme := p.looks().Theme
		p.set(wire.CompanionName, "Max")
		p.until("there is no tag in the theme "+theme, func() bool { return p.look().face() > 0 })
		p.still()
		p.click(image.Pt(120, p.look().face()))
		p.still()
		p.modelPicture("name, " + theme)
		p.set(wire.CompanionName, "Maximilian the Third")
		time.Sleep(300 * time.Millisecond)
		p.resize(900, 600)
		p.modelPicture("name, long and small, " + theme)
		p.resize(width, height)
		p.still()
		p.double(image.Pt(nameLeft.Min.X+20, 68))
		p.still()
		p.modelPicture("name, a field, " + theme)
		p.key("Escape")
	}
	p.set(wire.CompanionName, "Companion")
}
