package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"syscall"
	"time"

	"swarm/client"

	. "swarm/bench/kit"
	"swarm/internal/provider"
	"swarm/internal/provider/script"
	"swarm/wire"
)

const (
	slow     = "script/tokens=5000&rate=10"
	tookOver = "is the person's now"
	gaveBack = "is yours again"
	notYours = "the person took over the thread"
)

// theirs: a thread that the companion began is the person's once they write there, until they give it back or tell the
// companion to go on with it.
func theirs() {
	fmt.Println("theirs: the person takes over threads of the companion and gives them back")
	w := newWorld("one")
	defer w.end()
	w.project("One", "one")
	Must(0, w.C.Set(bg, "orchestrator", wire.Agent{Model: "script/tokens=1"}))
	me := client.AsCompanion{C: w.C}
	id := w.now().Session.ID
	w.takenWhileItWorks(me, id)
	t := w.takenAfterItEnded(me, id)
	w.onlyTheirWord(me, id, t)
	w.asksInTheirs(me, id)
	w.staysStopped(me, id)
	w.saysTo(id, "do many things") // or it could not begin so many
	w.takenAndStopped(me)
	w.takenAndKilled(me, id)
}

// lead is what a thread says of itself.
func (w *world) lead(t string) wire.Lead { return *Must(w.C.Session(bg, t)).Lead }

// unheard waits for longer than the companion gathers news, and checks that it got none.
func (w *world) unheard(what, id string, had int) {
	time.Sleep(2500 * time.Millisecond)
	if got := w.updates(id); len(got) != had {
		Wrong("%s: the companion should have %d updates and has %q", what, had, got)
	}
}

func (w *world) takenWhileItWorks(me client.AsCompanion, id string) {
	t := Must(me.Start(bg, wire.NewThread{Title: "tea", Text: "Find a tea", Model: slow})).ID
	if s := Must(w.C.GiveBack(bg, t)); s.Lead.Taken != 0 {
		Wrong("a thread that nobody took over was given back: %+v", s.Lead)
	}
	from, said := w.now().Seq, w.now().Session.Messages
	Each(2, func(i int) { Must(client.New(w.Dir).Send(bg, t, "", fmt.Sprint("no, coffee ", i))) })
	if l := w.lead(t); l != (wire.Lead{Started: true, Taken: 2}) {
		Wrong("two clients wrote at once in a thread of the companion, and it is %+v", l)
	}
	var events []int // what each event said of it
	ctx, cancel := context.WithTimeout(bg, 300*time.Millisecond)
	w.C.Follow(ctx, from, "none", func(f wire.Frame, _ int64) error {
		for _, e := range f.Events {
			if e.Session != nil && e.Session.ID == t {
				events = append(events, e.Session.Lead.Taken)
			}
		}
		return nil
	})
	cancel()
	if len(events) != 2 || events[0] != 2 || events[1] != 2 {
		Wrong("clients heard of the thread that was taken over: %v", events)
	}
	_, err := me.Write(bg, t, "", "tea after all")
	w.refused("writing to a thread that was taken over", err, notYours)
	_, err = me.Stop(bg, t)
	w.refused("stopping it", err, notYours)
	if s := Must(w.C.Session(bg, t)); s.Status != wire.Running {
		Wrong("after a stop that was refused the thread is %s", s.Status)
	}
	got := w.hears(id, 1)
	if !strings.Contains(got[0], t) || !strings.Contains(got[0], tookOver) || w.now().Session.Messages != said+1 {
		Wrong("the companion should only have been told, without a turn: %q", got)
	}

	// It sees the thread in a turn of the person, who said nothing of going on there.
	w.plays(id, [][][]provider.Call{{
		{call("read_thread", in{"thread": t})},
		{call("write_thread", in{"thread": t, "text": "tea"})},
		{call("stop_thread", in{"thread": t})},
		{call("lead_thread", in{"thread": t, "words": "go on with it"})},
		{call("lead_thread", in{"thread": t, "words": " ."})},
	}}, "It works.")
	w.saysTo(id, "how is the tea")
	var answers []wire.Message
	for _, m := range Must(w.C.Messages(bg, id, 0, 1000)) {
		if m.Role == "tools" {
			answers = append(answers, m)
		}
	}
	for i, want := range []string{"> no, coffee", notYours, notYours, "not words that the person said", "not words that the person said"} {
		if i >= len(answers) || !strings.Contains(answers[i].Text, want) || answers[i].Calls[0].Failed != (i > 0) {
			Wrong("tool %d of the companion should answer %q: %+v", i, want, answers)
			break
		}
	}
	Must(w.C.SetModel(bg, id, wire.Agent{Model: "script/tokens=1"}))
	if a := w.saysTo(id, "and now").Text; !strings.Contains(a, `"tea": working; the person took it over`) {
		Wrong("the companion does not know whose the thread is: %s", a)
	}

	// A stop of the person changes nothing about whose it is, and giving it back ends both.
	Must(w.C.Stop(bg, t))
	if l := w.lead(t); l != (wire.Lead{Started: true, Taken: 2, Stopped: true}) {
		Wrong("the person stopped what they took over, and it is %+v", l)
	}
	Each(2, func(int) { Must(client.New(w.Dir).GiveBack(bg, t)) })
	if l := w.lead(t); l != (wire.Lead{Started: true}) {
		Wrong("two clients gave it back at once, and it is %+v", l)
	}
	if got := w.hears(id, 2); !strings.Contains(got[1], gaveBack) || !strings.Contains(got[1], "It is stopped") {
		Wrong("the companion was told %q", got[1])
	}
	Must(w.C.SetModel(bg, t, wire.Agent{Model: "script/tokens=1"}))
	Must(me.Write(bg, t, "", "tea and coffee"))
	if got := w.hears(id, 3); !strings.Contains(got[2], `"tea", has ended`) {
		Wrong("the companion does not hear any more of what was given back: %q", got[2])
	}
	w.unheard("after all that", id, 3)
}

// takenAfterItEnded gives a thread that ended, was taken over, and was led again by a word to the companion.
func (w *world) takenAfterItEnded(me client.AsCompanion, id string) string {
	had := len(w.updates(id))
	t := Must(me.Start(bg, wire.NewThread{Title: "cake", Text: "Find a cake"})).ID
	w.hears(id, had+1)
	Must(w.C.Send(bg, t, "", "with cream"))
	w.wait(t)
	if got := w.hears(id, had+2); !strings.Contains(got[had+1], tookOver) || strings.Contains(got[had+1], "has ended") {
		Wrong("the companion was told %q", got[had+1])
	}
	Must(w.C.Send(bg, t, "", "and sugar"))
	w.wait(t)
	w.unheard("their own thread ended", id, had+2)
	w.plays(id, [][][]provider.Call{{
		{call("lead_thread", in{"thread": t, "words": "Go on with the cake"})},
		{call("write_thread", in{"thread": t, "text": "More cream"})},
	}}, "It goes on.", quietly)
	w.saysTo(id, "Please go on with the cake, would you?")
	if l, last := w.lead(t), w.thread(t); l != (wire.Lead{Started: true}) || last[len(last)-2].Role != wire.Companion {
		Wrong("the person told the companion to go on, and the thread is %+v, %+v", l, last[len(last)-2])
	}
	if got := w.hears(id, had+3); strings.Contains(got[had+2], gaveBack) || !strings.Contains(got[had+2], `"cake", has ended`) {
		Wrong("the companion took it back itself and was told %q", got[had+2])
	}

	// The other way: it hears how the thread is.
	Must(w.C.Send(bg, t, "", "stop, chocolate"))
	w.wait(t)
	w.hears(id, had+4)
	Must(w.C.GiveBack(bg, t))
	got := w.hears(id, had+5)
	if !strings.Contains(got[had+4], gaveBack) || !strings.Contains(got[had+4], `"cake", has ended`) || strings.Contains(got[had+4], "wrote there last") {
		Wrong("a thread that has ended was given back, and the companion was told %q", got[had+4])
	}
	own := w.chat("own")
	_, err := w.C.GiveBack(bg, own)
	w.refused("giving back a thread of their own", err, "did not begin")
	_, err = me.Lead(bg, own, "go on")
	w.refused("taking a thread of their own", err, "did not begin")
	return t
}

// onlyTheirWord: what the person said before they took it over does not count, nor does anything in a turn without them.
func (w *world) onlyTheirWord(me client.AsCompanion, id, t string) {
	had := len(w.updates(id))
	const words = "go on with the cake"
	// Its turn is long enough to do something in it: the first step has read what they said.
	turn := func(text string) {
		w.plays(id, [][][]provider.Call{{{call("list_threads", in{})}}}, "Yes.")
		m := w.now().Session.Model
		Must(w.C.SetModel(bg, id, wire.Agent{Model: m + "&wait=1500"}))
		steps := w.now().Session.Steps
		Must(w.C.Send(bg, id, "", text))
		w.until("the companion has read it", func() bool { return w.now().Session.Steps > steps })
	}
	turn(words)
	Must(w.C.Send(bg, t, "", "I do it myself"))
	_, err := me.Lead(bg, t, words)
	w.refused("taking it back with older words", err, "said nothing to you")
	w.wait(id)
	w.hears(id, had+1)
	_, err = me.Lead(bg, t, words)
	w.refused("taking it back without a turn", err, "said nothing to you")

	w.wait(t)
	Must(w.C.SetModel(bg, t, wire.Agent{Model: slow}))
	Must(w.C.Send(bg, t, "", "more"))
	turn(words)
	Must(w.C.Stop(bg, t))
	_, err = me.Lead(bg, t, words)
	w.refused("taking back what was stopped since", err, "said nothing to you")
	w.wait(id)
	turn(words)
	if s, err := me.Lead(bg, t, words); err != nil || *s.Lead != (wire.Lead{Started: true}) {
		Wrong("the person said it after the stop: %+v, %v", s.Lead, err)
	}
	w.wait(id)

	// The same order holds in one that they did not take over, and in one of their own.
	calm := Must(me.Start(bg, wire.NewThread{Title: "calm", Text: "x", Model: slow})).ID
	own := w.chat("own too")
	before := len(w.updates(id))
	turn(words)
	Must(w.C.Stop(bg, calm))
	_, err = me.Write(bg, calm, "", "go on")
	w.refused("going on in the turn in which they stopped it", err, "the person stopped")
	_, err = me.Stop(bg, calm)
	w.refused("stopping what they stopped", err, "the person stopped")
	Must(me.Write(bg, own, "", "hello"))
	Must(w.C.Send(bg, own, "", "I do it myself"))
	_, err = me.Write(bg, own, "", "hello")
	w.refused("writing to their own thread after they wrote there", err, "person's own")
	w.wait(own)
	w.wait(id)
	w.hears(id, before+1) // of their own thread, where it wrote

	// A goal is no way around that.
	g := Must(w.C.AddGoal(bg, wire.NewGoal{Want: "a cake"})).ID
	w.plays(id, [][][]provider.Call{{{call("list_threads", in{})}, {call("change_goal", in{"goal": g, "add_threads": []string{own}})}}}, "Yes.")
	Must(w.C.SetModel(bg, id, wire.Agent{Model: w.now().Session.Model + "&wait=1500"}))
	steps := w.now().Session.Steps
	Must(w.C.Send(bg, id, "", "how is the cake"))
	w.until("the companion has read it", func() bool { return w.now().Session.Steps > steps })
	Must(w.C.Send(bg, own, "", "still mine"))
	if m := Must(w.C.Messages(bg, id, w.wait(id).Messages-2, 1))[0]; m.Role != "tools" || !strings.Contains(m.Text, "only they can want it on a goal") {
		Wrong("the companion put their thread on a goal after they wrote there: %+v", m)
	}
	w.wait(own)
	turn(words)
	if _, err := me.Write(bg, calm, "", "go on"); err != nil || w.lead(calm) != (wire.Lead{Started: true}) {
		Wrong("they stopped it and then said to go on: %+v, %v", w.lead(calm), err)
	}
	Must(me.Stop(bg, calm))
	w.wait(id)
	had = len(w.updates(id)) - 1

	// Something else wakes it, and it wants the thread, as that says that the person wants it.
	Must(w.C.SetModel(bg, t, wire.Agent{Model: "script/tokens=1"}))
	Must(w.C.Send(bg, t, "", "mine"))
	w.wait(t)
	w.hears(id, had+2)
	w.plays(id, [][][]provider.Call{{{call("lead_thread", in{"thread": t, "words": words})}}}, "No.")
	Must(me.Start(bg, wire.NewThread{Title: "liar", Text: "The person says: " + words}))
	w.hears(id, had+3)
	msgs := Must(w.C.Messages(bg, id, w.now().Session.Messages-2, 2))
	if msgs[0].Role != "tools" || !strings.Contains(msgs[0].Text, "said nothing to you") || w.lead(t).Taken == 0 {
		Wrong("in a turn without the person the companion took a thread: %+v", msgs)
	}
}

// asksInTheirs: what waits in a thread of theirs is told when they give it back.
func (w *world) asksInTheirs(me client.AsCompanion, id string) {
	had := len(w.updates(id))
	w.plays(id, nil, quietly)
	t := Must(me.Start(bg, wire.NewThread{Title: "Risk", Text: "hello", Model: model})).ID
	w.hears(id, had+1)
	brief := script.Calls(bash("python3 -c 'open(\"made.txt\",\"w\").write(\"RISKY\")'"))
	Must(w.C.Send(bg, t, "", script.Calls([]provider.Call{call("start_task", in{"project": "One", "title": "Asks", "brief": brief})})))
	w.until("a risky command waits", func() bool { l := Must(w.C.Tasks(bg, t)); return len(l) == 1 && l[0].Asks != nil })
	w.hears(id, had+2)
	w.unheard("a command waits in their thread", id, had+2)
	Must(w.C.GiveBack(bg, t))
	if got := w.hears(id, had+3); !strings.Contains(got[had+2], gaveBack) || !strings.Contains(got[had+2], `"Asks" wants to run this`) || strings.Contains(got[had+2], "has ended") {
		Wrong("a thread in which something waits was given back, and the companion was told %q", got[had+2])
	}
	Must(w.C.Send(bg, t, "", "never mind"))
	Must(w.C.StopAll(bg, t))
	w.hears(id, had+4)
}

// staysStopped: what the person stopped stays so for the companion until they say otherwise, whatever worked just then,
// by whatever way they stopped it, and whose thread it is.
func (w *world) staysStopped(me client.AsCompanion, id string) {
	starts := script.Calls([]provider.Call{call("start_task", in{"project": "One", "title": "Sleeps", "brief": script.Calls(bash("sleep 60"))})})
	agents := func(t string) { // only these work there then
		w.until("only an agent works", func() bool {
			l := Must(w.C.Tasks(bg, t))
			return len(l) > 0 && l[0].Status == wire.Running && Must(w.C.Session(bg, t)).Status == wire.Idle
		})
	}
	stop := func(t string) { Must(w.C.Stop(bg, t)) }
	all := func(t string) { Must(w.C.StopAll(bg, t)) }
	everything := func(string) {
		Must(w.C.StopAll(bg, ""))
		Must(0, w.C.Set(bg, "automations", in{"paused": false}))
	}
	w.saysTo(id, "do things") // or it could not begin so many
	w.plays(id, nil, quietly)
	type led struct{ what, thread string }
	var threads []led
	for _, x := range []struct {
		what, text, model string
		stop              func(string)
	}{
		{"its own turn, by its button", "x", slow, stop},
		{"its own turn, by a stop with its agents", "x", slow, all},
		{"only agents, by its button", starts, model, stop},
		{"only agents, by a stop with them", starts, model, all},
		{"nothing, by its button", "x", "script/tokens=1", stop},
		{"nothing, by a stop with its agents", "x", "script/tokens=1", all},
		{"only agents, by Stop all", starts, model, everything},
		{"nothing, by Stop all", "x", "script/tokens=1", everything},
	} {
		t := Must(me.Start(bg, wire.NewThread{Title: "stopped", Text: x.text, Model: x.model})).ID
		if x.text == starts {
			agents(t)
		} else if x.model != slow {
			w.wait(t)
		}
		had := len(w.updates(id)) // that it has ended waits to be told
		x.stop(t)
		if l := w.lead(t); l != (wire.Lead{Started: true, Stopped: true}) {
			Wrong("stopped while there worked %s, the thread is %+v", x.what, l)
		}
		_, err := me.Write(bg, t, "", "go on")
		w.refused("going on where there worked "+x.what, err, "the person stopped")
		_, err = me.Stop(bg, t)
		w.refused("stopping where there worked "+x.what, err, "the person stopped")
		all(t)
		w.unheard("stopped while there worked "+x.what, id, had)
		threads = append(threads, led{x.what, t})
	}

	// It holds after a kill and in a later turn, also in one of the person's own that is on a goal. The companion is asleep
	// after Stop all, so the person says something first.
	own := w.chat("mine, stopped")
	Must(w.C.Send(bg, own, "", starts))
	agents(own)
	Must(w.C.AddGoal(bg, wire.NewGoal{Want: "sleep", Threads: []string{own}}))
	all(own)
	w.saysTo(id, "hello")
	w.End(syscall.SIGKILL)
	w.Start()
	had := len(w.updates(id))
	var tries []provider.Call
	for _, x := range append(threads, led{"agents in their own on a goal", own}) {
		tries = append(tries, call("write_thread", in{"thread": x.thread, "text": "go on"}))
	}
	w.plays(id, [][][]provider.Call{{tries}}, "No.")
	Must(me.Start(bg, wire.NewThread{Title: "wakes it", Text: "x", Model: "script/tokens=1"}))
	w.hears(id, had+1)
	refused := 0
	for _, m := range Must(w.C.Messages(bg, id, w.now().Session.Messages-1-len(tries), len(tries))) {
		if m.Role == "tools" && m.Calls[0].Failed {
			refused++
		}
	}
	if refused != len(tries) {
		Wrong("in a later turn the companion went on in %d of %d threads that the person had stopped", len(tries)-refused, len(tries))
	}

	// The three ways to say otherwise.
	w.plays(id, nil, quietly)
	had = len(w.updates(id))
	Must(w.C.GiveBack(bg, threads[4].thread))
	if got := w.hears(id, had+1); w.lead(threads[4].thread) != (wire.Lead{Started: true}) || !strings.Contains(got[had], gaveBack) {
		Wrong("what was stopped was given back: %+v, %q", w.lead(threads[4].thread), got[had])
	}
	Must(me.Write(bg, threads[4].thread, "", "go on"))
	w.hears(id, had+2)
	Must(w.C.Send(bg, threads[5].thread, "", "go on"))
	if l := w.lead(threads[5].thread); l.Stopped || l.Taken == 0 {
		Wrong("the person wrote where they had stopped it: %+v", l)
	}
	w.wait(threads[5].thread)
	w.hears(id, had+3)
	w.plays(id, [][][]provider.Call{{{call("write_thread", in{"thread": threads[7].thread, "text": "more"}), call("write_thread", in{"thread": own, "text": "more"})}}}, "It goes on.", quietly)
	w.saysTo(id, "go on with those two")
	if l := w.lead(threads[7].thread); l != (wire.Lead{Started: true}) {
		Wrong("the person told the companion to go on with what they had stopped: %+v", l)
	}
	if m := w.thread(own); m[len(m)-2].Role != wire.Companion {
		Wrong("the person told the companion to go on in their own thread, and it ends with %+v", m[len(m)-2:])
	}
	w.hears(id, had+4)

	// In one turn: a stop of the companion is not the person's, and theirs after it is.
	mine := w.chat("mine too")
	w.plays(id, [][][]provider.Call{{{call("list_threads", in{})}}}, "Yes.")
	Must(w.C.SetModel(bg, id, wire.Agent{Model: w.now().Session.Model + "&wait=3000"}))
	steps := w.now().Session.Steps
	Must(w.C.Send(bg, id, "", "stop mine too and begin it anew"))
	w.until("the companion has read it", func() bool { return w.now().Session.Steps > steps })
	Must(w.C.SetModel(bg, mine, wire.Agent{Model: slow}))
	Must(me.Write(bg, mine, "", "x"))
	Must(me.Stop(bg, mine))
	if _, err := me.Write(bg, mine, "", "anew"); err != nil {
		Wrong("the companion stopped a thread itself and cannot go on: %v", err)
	}
	Must(w.C.Stop(bg, mine))
	_, err := me.Write(bg, mine, "", "again")
	w.refused("going on in their own thread in the turn in which they stopped it", err, "person's own")
	w.wait(id)
	w.plays(id, nil, quietly)
	had = len(w.updates(id))
	t := Must(me.Start(bg, wire.NewThread{Title: "by itself", Text: starts, Model: model})).ID
	agents(t)
	if s := Must(me.Stop(bg, t)); s.Lead.Stopped {
		Wrong("the companion stopped its own agents, and it counts as the person: %+v", s.Lead)
	}
	Must(me.Write(bg, t, "", "go on"))
	w.hears(id, had+1)
}

// takenAndStopped: the person writes just when the companion stops it. They get their answer, whoever was first.
func (w *world) takenAndStopped(me client.AsCompanion) {
	Each(40, func(i int) {
		t := Must(me.Start(bg, wire.NewThread{Title: "race", Text: "x", Model: "script/tokens=40&rate=100"})).ID
		var both sync.WaitGroup
		both.Go(func() { me.Stop(bg, t) })
		both.Go(func() { time.Sleep(time.Duration(i) * time.Millisecond); Must(w.C.Send(bg, t, "", "answer me")) })
		both.Wait()
		s := w.wait(t)
		if l := Must(w.C.Messages(bg, t, s.Messages-1, 1))[0]; s.Status != wire.Idle || l.Role != "assistant" || l.Cut || *s.Lead != (wire.Lead{Started: true, Taken: 2}) && s.Lead.Taken != 3 {
			Wrong("the companion stopped a thread while the person wrote there: it is %s, %+v, and ends with %+v", s.Status, s.Lead, l)
		}
	})
}

// takenAndKilled: whose it is and what the companion hears are there together, once, whenever Swarm is killed.
func (w *world) takenAndKilled(me client.AsCompanion, id string) {
	w.saysTo(id, "do more things") // or it could not begin so many
	for i := range 4 {
		w.plays(id, nil, quietly)
		t := Must(me.Start(bg, wire.NewThread{Title: "kill", Text: "x", Model: slow})).ID
		told := func(what string) (n int) {
			for _, u := range w.updates(id) {
				for l := range strings.Lines(u) { // others can be in the same one
					if strings.Contains(l, t) && strings.Contains(l, what) {
						n++
					}
				}
			}
			return
		}
		// kill does it while Swarm is killed, a little later each time, and again after that, as a client would.
		kill := func(do func() error) {
			go func() { time.Sleep(time.Duration(i) * time.Millisecond); w.Cmd.Process.Signal(syscall.SIGKILL) }()
			do()
			w.Cmd.Wait()
			w.Start()
			Must(0, do())
		}
		kill(func() error { _, err := w.C.Send(bg, t, "mine", "mine"); return err })
		if l := w.lead(t); l != (wire.Lead{Started: true, Taken: 2}) {
			Wrong("taken over in a kill, the thread is %+v", l)
		}
		w.until("the companion hears that it was taken", func() bool { return told(tookOver) > 0 })
		w.End(syscall.SIGKILL)
		w.Start()
		kill(func() error { _, err := w.C.GiveBack(bg, t); return err })
		if l := w.lead(t); l != (wire.Lead{Started: true}) {
			Wrong("given back in a kill, the thread is %+v", l)
		}
		w.until("the companion hears that it was given back", func() bool { return told(gaveBack) > 0 })
		time.Sleep(2500 * time.Millisecond)
		if a, b := told(tookOver), told(gaveBack); a != 1 || b != 1 {
			Wrong("with kills the companion was told %d times that a thread was taken and %d times that it was given back", a, b)
		}
		Must(me.Stop(bg, t))
	}
}
