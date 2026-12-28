package main

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	. "swarm/bench/kit"
	"swarm/internal/provider"
	"swarm/internal/provider/script"
	"swarm/wire"
)

const octopus = `name: Plum
color: #7a4dff
light: #ffb13d
body: shape
eyes: big
hands: none
shape:
fn shape(q: vec3<f32>) -> f32 {
    paint = color;
    return length(q) - 0.9;
}`

// changesCharacter: the app draws what the companion tries while another program has the keyboard.
func (p *person) changesCharacter() {
	id := p.companionID()
	p.rest()
	c := p.other()
	defer c.Close()
	was := need(p.C.Session(bg, id)).Messages
	character := func(does, design string) []provider.Call {
		input := in{"do": does}
		if design != "" {
			input["design"] = design
		}
		return []provider.Call{call("character", input)}
	}
	need(p.C.SetModel(bg, id, wire.Agent{Model: "script/calls=1&tokens=1"}))
	began := time.Now()
	need(p.C.Send(bg, id, "", script.Calls(character("read", ""), character("try", strings.Replace(octopus, "length(q)", "lenth(q)", 1)),
		character("wear", ""), character("try", octopus), character("wear", ""))))
	p.until("the companion did not finish with its character", func() bool { return need(p.C.Session(bg, id)).Status == wire.Idle })
	Number("a broken character and a good one, s", time.Since(began).Seconds(), 0)
	var got []wire.Message
	for _, m := range need(p.C.Messages(bg, id, was, 1000)) {
		if m.Role == "tools" {
			got = append(got, m)
		}
	}
	for i, want := range []string{"name: Pip", "lenth", "nothing to wear", "It can be drawn", "You wear Plum now"} {
		if i >= len(got) || !strings.Contains(got[i].Text, want) || got[i].Calls[0].Failed != (i == 1 || i == 2) {
			fail("answer %d of its character should have %q: %+v", i+1, want, got)
		}
	}
	if len(got[3].Calls[0].Pictures) != 1 {
		fail("the companion got no picture: %+v", got[3])
	}
	file := need(p.C.Picture(bg, got[3].Calls[0].Pictures[0].ID))
	if p.all != "" {
		need(0, os.WriteFile(filepath.Join(p.all, "companion, what it tried.png"), file, 0o600))
	}
	sheet := need(png.Decode(bytes.NewReader(file)))
	side := sheet.Bounds().Dx() / 3
	if side < 200 || sheet.Bounds().Dy() != side*3 {
		fail("the picture is %v", sheet.Bounds())
	}
	for state := range 9 {
		purple := 0
		for i := range side * side {
			r, g, b, _ := sheet.At(state%3*side+i%side, state/3*side+i/side).RGBA()
			if b > g+0x3000 && r > g+0x1000 {
				purple++
			}
		}
		if purple < side*side/20 {
			fail("in picture %d of its states only %d dots are purple", state+1, purple)
		}
	}
	if d := need(p.C.Designs(bg)); d.Worn == nil || d.Worn.Text != octopus {
		fail("the companion wears %+v", d.Worn)
	}
	c.Close()
	p.until("the window does not show what the companion put on", func() bool { return p.look().purples(pip) > 60 })
	need(p.C.Wear(bg, wire.Wear{Text: looks("pip")})) // the steps after this look for him
	p.until("Pip is not back", func() bool { s := p.look(); return s.purples(pip) < 20 && s.blues(pip) > 100 })
	need(p.C.SetModel(bg, id, wire.Agent{}))
}

// purples is how many dots are of the color of Plum. In Pip's blue there is more green than red.
func (p *picture) purples(in image.Rectangle) (n int) {
	p.each(in, func(i int) {
		c := p.dots[i]
		if r, g, b := int(c>>16&255), int(c>>8&255), int(c&255); b > g+0x30 && r > g+0x10 {
			n++
		}
	})
	return
}
