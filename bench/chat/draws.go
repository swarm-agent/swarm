package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"strings"
	"sync/atomic"
	"time"

	. "swarm/bench/kit"
	"swarm/client"
	"swarm/internal/provider"
	"swarm/internal/provider/script"
	"swarm/wire"
)

// painter is a client that can draw. What it says to a design is up to the benchmark.
type painter struct {
	asked atomic.Int32
	leave context.CancelFunc
	gone  chan struct{}
}

func (w *world) painter(f func(ctx context.Context, text string) wire.Drawn) *painter {
	n := Must(w.C.Status(bg)).Clients
	ctx, cancel := context.WithCancel(bg)
	p := &painter{leave: cancel, gone: make(chan struct{})}
	go func() {
		defer close(p.gone)
		client.New(w.Dir).Draws(ctx, func(text string) wire.Drawn { p.asked.Add(1); return f(ctx, text) })
	}()
	w.until("a client that draws is there", func() bool { return Must(w.C.Status(bg)).Clients > n })
	return p
}

// goes ends the connection of a client, and waits until Swarm knows.
func (w *world) goes(p *painter) {
	n := Must(w.C.Status(bg)).Clients
	p.leave()
	<-p.gone
	w.until("a client that draws is gone", func() bool { return Must(w.C.Status(bg)).Clients < n })
}

// sheet is what a client answers. It finds a word in a design wrong.
func sheet(_ context.Context, text string) wire.Drawn {
	if strings.Contains(text, "BROKEN") {
		return wire.Drawn{Wrong: "Line 2 of the shape: there is no BROKEN."}
	}
	var b bytes.Buffer
	Must(0, png.Encode(&b, image.NewGray(image.Rect(0, 0, 300, 300))))
	return wire.Drawn{PNG: b.Bytes()}
}

// draws is the companion that changes its character: it tries designs, clients draw them, and it wears what was drawn.
func draws() {
	fmt.Println("draws: the companion tries a character, a client draws it, and it wears what was drawn")
	w := newWorld()
	defer w.end()
	me := w.now().Session.ID
	Must(w.C.SetModel(bg, me, wire.Agent{Model: model}))
	const tool = "character"
	try := func(name string) in { return in{"do": "try", "design": text(name).Text} }
	wear := in{"do": "wear"}
	worn := func(name string) {
		if d := Must(w.C.Designs(bg)); d.Worn == nil && name != "" || d.Worn != nil && d.Worn.Name != name {
			Wrong("the companion wears %+v and not %q", d.Worn, name)
		}
	}
	// drawn is the picture of the last answer.
	drawn := func() {
		all := Must(w.C.Messages(bg, me, 0, 1000))
		for i := len(all) - 1; i >= 0; i-- {
			if all[i].Role != "tools" {
				continue
			}
			if p := all[i].Calls[0].Pictures; len(p) != 1 || p[0].Width != 300 || !bytes.Equal(Must(w.C.Picture(bg, p[0].ID)), sheet(bg, "").PNG) {
				Wrong("the companion got the pictures %+v", p)
			}
			return
		}
	}

	w.no(w.chat("Mine"), tool, in{"do": "read"}, "no tool called")
	w.yes(me, tool, in{"do": "read"}, "name: Pip", "fn shape(q: vec3<f32>)", "What is not allowed")
	w.no(me, tool, wear, "nothing to wear")
	w.no(me, tool, in{"do": "wear", "design": text("Sly").Text}, "design belongs to try")

	// Nobody can draw: a client that only listens is not asked.
	ctx, cancel := context.WithCancel(bg)
	go w.C.Follow(ctx, -1, "all", func(f wire.Frame, _ int64) error {
		if f.Draw != nil {
			Wrong("a client that cannot draw was asked to")
		}
		return nil
	})
	w.until("a client listens", func() bool { return Must(w.C.Status(bg)).Clients == 1 })
	w.no(me, tool, try("Nobody"), "nothing that can draw is connected")
	w.no(me, tool, wear, "nothing to wear")

	// A ready one needs nobody who draws.
	w.yes(me, tool, in{"do": "list"}, "- Pip: ", "(you wear this one)", "- Oona: a night owl", "- Momo: a drop, jelly, with cat ears")
	w.no(me, tool, in{"do": "wear", "ready": "Fox"}, "no ready character")
	worn("")
	w.yes(me, tool, in{"do": "wear", "ready": "oona"}, "You wear Oona now")
	worn("Oona")

	// A broken one, a correction, and wearing it.
	first := w.painter(sheet)
	w.no(me, tool, try("BROKEN"), "cannot be drawn: Line 2 of the shape")
	w.no(me, tool, wear, "nothing to wear")
	w.no(me, tool, in{"do": "try", "design": "body: drop"}, "no name")
	worn("Oona")
	w.yes(me, tool, try("Octo"), "It can be drawn", "asleep")
	drawn()
	w.yes(me, tool, wear, "You wear Octo now")
	worn("Octo")
	w.no(me, tool, wear, "nothing to wear")
	w.yes(me, tool, in{"do": "read"}, "name: Octo")
	if n := first.asked.Load(); n != 2 {
		Wrong("the client was asked %d times and not 2", n)
	}

	// A new look does not keep the name of the one that it was made from, and a small change may.
	snail := text("Pip").Text + "\nabout: a snail"
	asked := first.asked.Load()
	w.no(me, tool, in{"do": "try", "design": snail}, "another look is called Pip already")
	w.no(me, tool, in{"do": "try", "design": text("octo").Text + "\nabout: a snail"}, "another look is called octo already")
	w.no(me, tool, wear, "nothing to wear")
	if n := first.asked.Load(); n != asked {
		Wrong("a look with the name of another one was drawn")
	}
	w.yes(me, tool, in{"do": "try", "design": strings.Replace(snail, "Pip", "Snail", 1)}, "It can be drawn")
	w.yes(me, tool, wear, "You wear Snail now")
	worn("Snail")
	w.yes(me, tool, in{"do": "try", "design": text("Snail").Text + "\neyes: big", "same": true}, "It can be drawn")
	w.yes(me, tool, wear, "You wear Snail now")
	w.yes(me, tool, try("Octo"), "It can be drawn") // as it was before

	// What was good is not worn after something else was wrong, nor before anybody saw it.
	w.yes(me, tool, try("Good"))
	w.no(me, tool, try("BROKEN"), "cannot be drawn")
	w.no(me, tool, wear, "nothing to wear")
	was := w.wait(me).Messages
	Must(w.C.Send(bg, me, "", script.Calls([]provider.Call{call(tool, try("Blind")), call(tool, wear)}, []provider.Call{call(tool, wear)})))
	w.wait(me)
	var said []string
	for _, m := range Must(w.C.Messages(bg, me, was, 1000)) {
		if m.Role == "tools" {
			said = append(said, m.Text)
		}
	}
	if len(said) != 3 || !strings.Contains(said[1], "not seen the pictures") || !strings.Contains(said[2], "You wear Blind now") {
		Wrong("trying and wearing in one step gave %q", said)
	}

	// Two clients: one is asked, once. When it goes away in the middle, that is said at once.
	before := first.asked.Load()
	begun := make(chan struct{}, 1)
	second := w.painter(func(ctx context.Context, text string) wire.Drawn {
		if strings.Contains(text, "Leaves") {
			begun <- struct{}{}
			<-ctx.Done()
		}
		return sheet(ctx, text)
	})
	w.yes(me, tool, try("Two"))
	if a, b := first.asked.Load()-before, second.asked.Load(); a != 0 || b != 1 {
		Wrong("of two clients one was asked %d times and the other %d", a, b)
	}
	go func() { <-begun; second.leave() }()
	w.no(me, tool, try("Leaves"), "went away")
	<-second.gone
	w.no(me, tool, wear, "nothing to wear")
	w.yes(me, tool, try("One"))
	if a := first.asked.Load() - before; a != 1 {
		Wrong("the client that is left was asked %d times", a)
	}
	w.goes(first)

	// Answers that are no picture.
	torn := w.painter(func(context.Context, string) wire.Drawn { return wire.Drawn{PNG: []byte("no picture")} })
	w.no(me, tool, try("Torn"), "cannot be used", "no PNG")
	w.no(me, tool, wear, "nothing to wear")
	w.goes(torn)

	// One that never answers: the person can stop the companion. What happens else is in silent.
	silent := w.painter(func(ctx context.Context, _ string) wire.Drawn { <-ctx.Done(); return wire.Drawn{} })
	Must(w.C.Send(bg, me, "", script.Calls([]provider.Call{call(tool, try("Stopped"))})))
	w.until("the silent client is asked", func() bool { return silent.asked.Load() == 1 })
	Must(w.C.Stop(bg, me))
	w.wait(me)
	w.goes(silent)
	w.refused("an answer that comes too late", w.C.Drawn(bg, "w1", sheet(bg, "")), "nobody waits")
	w.refused("an empty answer", w.C.Drawn(bg, "w1", wire.Drawn{}), "give the picture")
	worn("Blind")
	cancel()
}

// silent is a client that never draws what it was asked for. It takes the whole limit of 45 seconds.
func silent() {
	fmt.Println("silent: the companion tries a character, and the client never answers")
	w := newWorld()
	defer w.end()
	me := w.now().Session.ID
	Must(w.C.SetModel(bg, me, wire.Agent{Model: model}))
	p := w.painter(func(ctx context.Context, _ string) wire.Drawn { <-ctx.Done(); return wire.Drawn{} })
	began := time.Now()
	w.no(me, "character", in{"do": "try", "design": text("Silent").Text}, "did not draw this within 45 seconds")
	Number("silent: until that is said, s", time.Since(began).Seconds(), 50)
	w.goes(p)
}
