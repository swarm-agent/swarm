package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	"swarm/client"
	"swarm/wire"
)

// names is what the companion is called: one setting, that the person and the companion change, and every client hears of.
func names() {
	fmt.Println("names: what the companion is called")
	w := newWorld()
	defer w.end()
	me := w.now().Session.ID
	Must(w.C.SetModel(bg, me, wire.Agent{Model: model}))
	set := func(name any) error { return w.C.Set(bg, wire.CompanionName, name) }
	is := func(when, want string) {
		if o := w.now(); o.Name != want || o.Session.Title != want {
			Wrong("%s the companion is called %q, with the title %q, not %q", when, o.Name, o.Session.Title, want)
		}
	}
	is("at first", "Companion")

	// Two clients hear of each name, also of one from the companion itself.
	ctx, cancel := context.WithTimeout(bg, 60*time.Second)
	defer cancel()
	live := [2]chan string{make(chan string, 1000), make(chan string, 1000)}
	from := w.now().Seq
	for i := range live {
		go client.New(w.Dir).Follow(ctx, from, "none", func(f wire.Frame, _ int64) error {
			for _, e := range f.Events {
				if e.Session != nil && e.Session.ID == me {
					live[i] <- e.Session.Title
				}
			}
			return nil
		})
	}
	heard := func(want string) {
		for i := range live {
			for got := ""; got != want; {
				select {
				case got = <-live[i]:
				case <-ctx.Done():
					Wrong("client %d did not hear that the companion is called %q", i, want)
					return
				}
			}
		}
	}
	Must(w.C.Wear(bg, text("Octo")))
	is("with a design that has a name", "Companion")
	Must(0, set("  Max \n the  Great "))
	is("after a change by the person", "Max the Great")
	heard("Max the Great")
	if d := Must(w.C.Designs(bg)); d.Worn == nil || d.Worn.Name != "Octo" {
		Wrong("a new name changed the design: %+v", d.Worn)
	}
	const tool = "character"
	w.yes(me, tool, in{"do": "read"}, `calls you "Max the Great"`, "name: Octo")
	w.yes(me, tool, in{"do": "name", "name": "Ada"}, "You are called Ada now")
	is("after the companion was told", "Ada")
	heard("Ada")
	w.no(me, tool, in{"do": "name"}, "name belongs to name")
	w.no(me, tool, in{"do": "read", "name": "Bob"}, "name belongs to name")
	w.no(me, tool, in{"do": "name", "name": strings.Repeat("x", 21)}, "too long")
	w.no(w.chat("Mine"), tool, in{"do": "name", "name": "Bob"}, "no tool called")

	for what, x := range map[string]struct {
		name any
		why  string
	}{
		"no name":               {"", "can be seen"},
		"only spaces":           {" \t ", "can be seen"},
		"what nobody can see":   {"\u200b\u200d", "can be seen"},
		"a long one":            {strings.Repeat("ü", 21), "too long"},
		"one that turns words":  {"Max\u202e", "only letters"},
		"one with an escape":    {"Max\x1b[2J", "only letters"},
		"one that is no text":   {"Max\ufffd", "only letters"},
		"a number":              {7, "cannot have this value"},
		"something with a name": {in{"name": "Max"}, "cannot have this value"},
	} {
		w.refused(what, set(x.name), x.why)
	}
	is("after bad names", "Ada")
	Must(0, set(strings.Repeat("ü", 20))) // letters, not bytes

	// Two at once: all agree in the end, and a kill loses nothing.
	Each(40, func(i int) { Must(0, client.New(w.Dir).Set(bg, wire.CompanionName, fmt.Sprint("Both ", i))) })
	name := w.now().Name
	is("after two clients at once", name)
	w.setting(name)
	w.End(syscall.SIGKILL)
	w.Start()
	is("after a kill", name)
	w.setting(name)
}

// setting checks that the setting says the same as the companion.
func (w *world) setting(want string) {
	var list []wire.Setting
	Must(0, w.C.Settings(bg, &list))
	for _, s := range list {
		if s.Key == wire.CompanionName {
			var got string
			if Must(0, json.Unmarshal(s.Value, &got)); got != want {
				Wrong("the setting has the name %q, not %q", got, want)
			}
			return
		}
	}
	Wrong("there is no setting with the name")
}
