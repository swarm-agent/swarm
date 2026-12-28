package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	"swarm/client"
	"swarm/wire"
)

// designs is the character of the companion: what is kept, what clients hear of it, and that nothing is lost.
func designs() {
	fmt.Println("designs: the character of the companion, and the last ones before it")
	w := newWorld()
	defer w.end()
	if d := Must(w.C.Designs(bg)); d.Worn != nil || d.Before == nil || len(d.Before) != 0 {
		Wrong("at first the companion wears %+v", d)
	}
	w.wears()
	w.badDesigns()
	w.wearTogether()
	w.wearKilled()
	was := w.kept("before a restart")
	w.End(syscall.SIGTERM)
	w.Start()
	if now := w.kept("after a restart"); !reflect.DeepEqual(now, was) {
		Wrong("a restart made %+v of %+v", now, was)
	}
}

func text(name string) wire.Wear { return wire.Wear{Text: "name: " + name + "\nbody: drop"} }

func named(list []wire.Design) (names []string) {
	for _, d := range list {
		names = append(names, d.Name)
	}
	return
}

// heard gives the designs of all events after a number, up to now.
func (w *world) heard(from int64) (list []wire.Design) {
	over, end := errors.New("that is all"), Must(w.C.Designs(bg)).Seq
	if end <= from {
		return
	}
	ctx, cancel := context.WithTimeout(bg, 10*time.Second)
	defer cancel()
	err := w.C.Follow(ctx, from, "none", func(f wire.Frame, at int64) error {
		for _, e := range f.Events {
			if e.Design != nil {
				list = append(list, *e.Design)
			}
		}
		if at >= end {
			return over
		}
		return nil
	})
	if !errors.Is(err, over) {
		Wrong("the events up to %d did not come: %v", end, err)
	}
	return
}

// kept gives what is worn and then what was before. That has to be what a client makes of the events.
func (w *world) kept(when string) []wire.Design {
	var want []wire.Design
	for _, d := range w.heard(0) {
		want = slices.DeleteFunc(want, func(o wire.Design) bool { return o.ID == d.ID })
		want = slices.Insert(want, 0, d)
		want = want[:min(len(want), 11)]
	}
	d := Must(w.C.Designs(bg))
	if d.Worn == nil {
		Wrong("%s nothing is worn", when)
		return nil
	}
	is := append([]wire.Design{*d.Worn}, d.Before...)
	if !reflect.DeepEqual(is, want) {
		Wrong("%s there are %q, and the events make %q", when, named(is), named(want))
	}
	return is
}

// wears puts on all characters of Swarm and goes back, while two clients listen.
func (w *world) wears() {
	files := Must(filepath.Glob("app/src/looks/*.txt"))
	if len(files) < 12 {
		Wrong("there are only %d characters of Swarm in app/src/looks", len(files))
		return
	}
	from := Must(w.C.Designs(bg)).Seq
	ctx, cancel := context.WithTimeout(bg, 20*time.Second)
	defer cancel()
	type news struct {
		client int
		design wire.Design
	}
	live := make(chan news, 1000)
	for i := range 2 {
		go client.New(w.Dir).Follow(ctx, from, "none", func(f wire.Frame, at int64) error {
			for _, e := range f.Events {
				if e.Design != nil {
					live <- news{i, *e.Design}
				}
			}
			return nil
		})
	}
	put := func(in wire.Wear) wire.Design {
		d := Must(w.C.Wear(bg, in))
		for range 2 {
			select {
			case n := <-live:
				if n.design != d {
					Wrong("client %d heard of %+v, not %+v", n.client, n.design, d)
				}
			case <-ctx.Done():
				Wrong("not both clients heard of %s", d.Name)
			}
		}
		return d
	}
	var all []wire.Design
	for _, f := range files {
		look := string(Must(os.ReadFile(f)))
		d := put(wire.Wear{Text: look})
		if d.Text != strings.TrimSpace(look) || !strings.Contains(look, "name: "+d.Name+"\n") || d.At == 0 {
			Wrong("%s became %+v", f, d)
		}
		all = append(all, d)
	}
	last := len(all) - 1
	is := w.kept("after all characters of Swarm")
	if len(is) != 11 || is[0] != all[last] || is[10] != all[last-10] {
		Wrong("after %q there are %q", named(all), named(is))
		return
	}
	_, err := w.C.Wear(bg, wire.Wear{ID: all[0].ID})
	w.refused("one that is no longer kept", err, "there is no design")

	back := put(wire.Wear{ID: is[10].ID})
	if back.ID != is[10].ID || back.Text != is[10].Text || back.At <= is[10].At {
		Wrong("going back to %+v gave %+v", is[10], back)
	}
	// The same text as it comes from another system, pasted in.
	pasted := put(wire.Wear{Text: "\r\n" + strings.ReplaceAll(is[5].Text, "\n", "\r\n") + "\r\n\r\n"})
	if pasted.ID != is[5].ID {
		Wrong("a text from before became a second %s", pasted.Name)
	}
	if now := w.kept("after going back"); len(now) != 11 || now[1].ID != back.ID || now[2].ID != is[0].ID {
		Wrong("after going back twice there are %q", named(now))
	}
	n := len(w.heard(0))
	for _, in := range []wire.Wear{{ID: pasted.ID}, {Text: pasted.Text}} {
		if d := Must(w.C.Wear(bg, in)); d != pasted || len(w.heard(0)) != n {
			Wrong("putting on what is worn made %+v of %+v", d, pasted)
		}
	}
}

// badDesigns: what is refused changes nothing.
func (w *world) badDesigns() {
	was, n := w.kept("before bad ones"), len(w.heard(0))
	for what, x := range map[string]struct{ in, why string }{
		"one that is too long":   {text("Long").Text + "\nabout: " + strings.Repeat("x", 16_000), "too long"},
		"one with a zero byte":   {text("Zero").Text + "\x00", "only text"},
		"one that is no text":    {text("Bytes").Text + "\nabout: \xff\xfe", "only text"},
		"one with an escape":     {text("Escape\x1b[2J").Text, "only text"},
		"nothing but spaces":     {" \n ", "no name"},
		"one without a name":     {"body: drop", "no name"},
		"one with an empty name": {text(" ").Text, "1 to 24 letters"},
		"one with a long name":   {text("Somebody with a whole sentence").Text, "1 to 24 letters"},
		"a name in the shape":    {"body: shape\nshape:\nname: Hidden", "no name"},
		"one with a key":         {text("Key").Text + "\nabout: use sk-ant-" + "api03-abcdefghijklmnop", "holds a key"},
		"nothing":                {"", "give the text"},
	} {
		_, err := w.C.Wear(bg, wire.Wear{Text: x.in})
		w.refused(what, err, x.why)
	}
	_, err := w.C.Wear(bg, wire.Wear{ID: was[1].ID, Text: was[1].Text})
	w.refused("an id and a text", err, "give the text")
	if now := w.kept("after bad ones"); !reflect.DeepEqual(now, was) || len(w.heard(0)) != n {
		Wrong("what was refused made %q of %q", named(now), named(was))
	}
	Must(w.C.Wear(bg, text(strings.Repeat("ü", 24)))) // letters, not bytes
}

// wearTogether: two clients put on different ones and the same one at once.
func (w *world) wearTogether() {
	const n = 40
	from := Must(w.C.Designs(bg)).Seq
	two := []*client.Client{client.New(w.Dir), client.New(w.Dir)}
	done := make([]wire.Design, n)
	Each(n, func(i int) { done[i] = Must(two[i%2].Wear(bg, text(fmt.Sprint("Both ", i/2)))) })
	w.kept("after two clients at once")
	w.allHeard("two clients at once", from, done)
	for i := 0; i < n; i += 2 {
		if done[i].Name != done[i+1].Name {
			Wrong("two clients put on %+v and %+v", done[i], done[i+1])
		}
	}
}

// allHeard: there is an event for each design that a client was told is worn.
func (w *world) allHeard(when string, from int64, done []wire.Design) {
	events := w.heard(from)
	for _, d := range done {
		if d.ID != "" && !slices.Contains(events, d) {
			Wrong("%s: %s was put on, and no event says so", when, d.Name)
		}
	}
}

// wearKilled: what was answered is there after a kill, and the rest is there whole or not at all.
func (w *world) wearKilled() {
	saved := 0
	for round := range 5 {
		from, done := Must(w.C.Designs(bg)).Seq, make([]wire.Design, 200)
		go func() {
			time.Sleep(time.Duration(10+7*round) * time.Millisecond)
			w.Cmd.Process.Signal(syscall.SIGKILL)
		}()
		Each(4, func(c int) {
			for i := c; i < len(done); i += 4 {
				d, err := w.C.Wear(bg, text(fmt.Sprintf("Kill %d %d", round, i)))
				if err != nil {
					return
				}
				done[i] = d
			}
		})
		w.Cmd.Wait()
		w.Start()
		w.kept("after a kill")
		w.allHeard("after a kill", from, done)
		for _, d := range done {
			if d.ID != "" {
				saved++
			}
		}
	}
	if saved == 0 {
		Wrong("nothing was put on before a kill, so this showed nothing")
	}
}
