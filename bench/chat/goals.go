package main

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	"swarm/client"
	"swarm/internal/provider"
	"swarm/internal/provider/script"
	"swarm/wire"
)

const echoes = "script/tokens=1" // it answers with what it was told

// goals is what the companion remembers of what the person wants, and what a goal lets it do. A script says what it does.
func goals() {
	fmt.Println("goals: what the person wants, kept beside the conversation, and what that allows")
	w := newWorld("one")
	defer w.end()
	w.project("One", "one")
	Must(0, w.C.Set(bg, "orchestrator", wire.Agent{Model: echoes}))
	me := client.AsCompanion{C: w.C}
	id := w.now().Session.ID
	w.shortGoal(id)
	w.wholeGoal(id)
	w.theirThread(me, id)
	w.takenOver(me, id)
	w.answersThere(me, id)
	w.goalAllowsNothing(me, id)
	w.twoClients(me)
	w.goalsKilled()
	w.getsShorter(id)
}

// theirGoals gives all goals, with the open ones first.
func (w *world) theirGoals() []wire.Goal {
	list, _, err := w.C.Goals(bg)
	return Must(list, err)
}

func (w *world) theirGoal(id string) (g wire.Goal) {
	for _, x := range w.theirGoals() {
		if x.ID == id {
			g = x
		}
	}
	return
}

func to[T any](v T) *T { return &v }

// did lets the companion use tools in a turn, and gives what they said. Without text nobody speaks to it: a thread
// of its own ends, and that wakes it.
func (w *world) did(id, text string, calls ...provider.Call) (said []string) {
	if text == "" {
		w.saysTo(id, "go on") // the turn before does not count, and it may begin threads again
	}
	w.plays(id, [][][]provider.Call{{calls}}, quietly)
	before := w.wait(id).Messages
	if text != "" {
		Must(w.C.Send(bg, id, "", text))
	} else {
		had := len(w.updates(id))
		Must(client.AsCompanion{C: w.C}.Start(bg, wire.NewThread{Title: "wakes it", Text: "x"}))
		w.hears(id, had+1)
	}
	w.wait(id)
	for _, m := range Must(w.C.Messages(bg, id, before, 1000)) {
		if m.Role == "tools" {
			said = append(said, m.Text)
		}
	}
	if len(said) != len(calls) {
		Wrong("%d tools of the companion gave %d answers: %q", len(calls), len(said), said)
		return make([]string, len(calls))
	}
	return
}

// sees lets the person ask how it is, and looks for texts in what the companion is told at that step.
func (w *world) sees(when, id string, wants ...string) string {
	Must(w.C.SetModel(bg, id, wire.Agent{Model: echoes}))
	a := w.saysTo(id, "what is going on").Text
	a, _, _ = strings.Cut(a, provider.StateEnds)
	for _, want := range wants {
		if !strings.Contains(a, want) {
			Wrong("%s the companion is not told %q, but: %s", when, want, a)
		}
	}
	return a
}

// shortGoal: small things first. The person's goal, changed, done and open again, each with an event.
func (w *world) shortGoal(id string) {
	from := w.now().Seq
	in := wire.NewGoal{Key: "k", Want: "learn\nto swim", DoneWhen: "I can swim 50 m"}
	g := Must(w.C.AddGoal(bg, in))
	if again := Must(w.C.AddGoal(bg, in)); again.ID != g.ID || len(w.theirGoals()) != 1 || g.Status != wire.GoalOpen {
		Wrong("one goal became %+v and %+v", g, again)
	}
	w.sees("with a goal of the person", id, `"learn\nto swim"`, `It counts as done when: "I can swim 50 m"`)
	Must(w.C.ChangeGoal(bg, g.ID, wire.GoalChange{Stands: to("I found a course"), Waits: to("pay it")}))
	w.sees("after a change", id, `Where it stands: "I found a course"`, `Waits on the person: "pay it"`)
	done := Must(w.C.ChangeGoal(bg, g.ID, wire.GoalChange{Status: to(wire.GoalDone)}))
	if done.Ended == 0 || done.Waits != "" || done.Want != in.Want || done.DoneWhen != in.DoneWhen {
		Wrong("a goal that is done is %+v", done)
	}
	w.sees("after it is done", id, "open goals, each with its threads:\n(none)\nGoals done lately:\n- "+g.ID)
	Must(w.C.ChangeGoal(bg, g.ID, wire.GoalChange{Status: to(wire.GoalOpen)}))
	w.sees("after it is open again", id, "threads:\n- "+g.ID)
	Must(w.C.ChangeGoal(bg, g.ID, wire.GoalChange{Status: to(wire.GoalDone)}))

	var heard []string
	w.until("clients hear of each change", func() bool {
		ctx, cancel := context.WithTimeout(bg, 200*time.Millisecond)
		defer cancel()
		w.C.Follow(ctx, from, "none", func(f wire.Frame, at int64) error {
			for _, e := range f.Events {
				if e.Goal != nil && e.Goal.ID == g.ID {
					heard = append(heard, e.Goal.Status)
				}
			}
			from = at
			return nil
		})
		return len(heard) >= 5
	})
	if got := strings.Join(heard, " "); got != "open open done open done" {
		Wrong("clients heard of a goal: %s", got)
	}
	_, err := w.C.AddGoal(bg, wire.NewGoal{Want: " "})
	w.refused("a goal without a wish", err, "what the person wants")
	_, err = w.C.AddGoal(bg, wire.NewGoal{Want: "use postgres://app:" + "tea4two@db.shop.dev/x"})
	w.refused("a key in a goal", err, "holds a key")
	_, err = w.C.ChangeGoal(bg, g.ID, wire.GoalChange{Status: to("maybe")})
	w.refused("another status", err, "the status of a goal")
}

// wholeGoal is the way of a goal: kept, a thread for it, sent back, done, and open again.
func (w *world) wholeGoal(id string) {
	w.did(id, "I want a shop", call("add_goal", in{"want": "a shop for my tea", "done_when": "somebody can buy", "stands": "Nothing is there yet"}))
	g := w.theirGoals()[0]
	if g.Want != "a shop for my tea" || g.Status != wire.GoalOpen {
		Wrong("the companion kept %+v", g)
		return
	}
	w.plays(id, [][][]provider.Call{
		{{call("start_thread", in{"title": "Shop", "text": "Build the shop", "goal": g.ID})}}}, "It is begun.")
	had := len(w.updates(id))
	w.saysTo(id, "go")
	got := w.hears(id, had+1)
	if g = w.theirGoal(g.ID); len(g.Threads) != 1 || g.Threads[0].Own {
		Wrong("the thread is not on the goal: %+v", g)
		return
	}
	t := g.Threads[0].ID
	if len(got) <= had || !strings.Contains(got[had], g.ID+`, "a shop for my tea". It counts as done when: "somebody can buy"`) {
		Wrong("the companion does not hear what counts as done: %q", got)
	}
	back := w.did(id, "", call("write_thread", in{"thread": t, "text": "Nobody can buy yet"}), call("change_goal", in{"goal": g.ID, "stands": "It has no till", "waits": "choose a bank"}))
	if !strings.Contains(back[0], "Sent") || !strings.Contains(back[1], "Changed") {
		Wrong("sending it back: %q", back)
	}
	w.until("the thread was sent back and has ended", func() bool { return Must(w.C.Session(bg, t)).Messages == 4 })
	w.unsaid(id)

	w.sees("after it was sent back", id, "- "+g.ID+` "a shop for my tea"`, "  - thread "+t+` "Shop": ended; since `, "cost $0.00")
	w.did(id, "", call("finish_goal", in{"goal": g.ID, "stands": "The shop sells"}))
	if g = w.theirGoal(g.ID); g.Status != wire.GoalDone || g.Stands != "The shop sells" || g.Waits != "" {
		Wrong("the finished goal is %+v", g)
	}
	w.sees("when it is done", id, "Goals done lately:\n- "+g.ID+` "a shop for my tea", done on `, `"The shop sells"`)
	if a := w.did(id, "more", call("start_thread", in{"title": "x", "text": "x", "goal": g.ID})); !strings.Contains(a[0], "is done") {
		Wrong("a thread was begun for a goal that is done: %s", a[0])
	}
	w.did(id, "no, go on", call("change_goal", in{"goal": g.ID, "reopen": true}))
	if g = w.theirGoal(g.ID); g.Status != wire.GoalOpen || g.Ended != 0 {
		Wrong("the goal was not opened again: %+v", g)
	}
}

// getsShorter: the goal is whole when the model no longer gets the conversation that it is from. This comes last, as
// a script of plays counts the messages that it got.
func (w *world) getsShorter(id string) {
	g := Must(w.C.AddGoal(bg, wire.NewGoal{Want: "a shop for my coffee", DoneWhen: "somebody can buy", Stands: "It has no till", Waits: "choose a bank"}))
	w.saysTo(id, "go")
	t := Must(client.AsCompanion{C: w.C}.Start(bg, wire.NewThread{Title: "Coffee", Text: "Build the shop", Goal: g.ID})).ID
	w.wait(t)
	// The conversation gets too long for the model.
	Must(w.C.SetModel(bg, id, wire.Agent{Model: "script/" + url.Values{"say": {"ok"}, "most": {"30000"}}.Encode()}))
	short := func() bool {
		for _, u := range Must(w.C.Usage(bg, "kind,result")) {
			if u.Group["result"] == wire.Shorter && u.Group["kind"] == wire.Companion {
				return true
			}
		}
		return false
	}
	for i := 0; i < 20 && !short(); i++ {
		w.saysTo(id, strings.Repeat("small talk ", 500))
	}
	if !short() || w.wait(id).Status != wire.Idle {
		Wrong("the conversation did not get shorter: %+v", w.wait(id))
	}
	for _, when := range []string{"after it got shorter", "after a kill"} {
		w.sees(when, id, "- "+g.ID+` "a shop for my coffee"`, `It counts as done when: "somebody can buy"`, `Where it stands: "It has no till"`, `Waits on the person: "choose a bank"`,
			"  - thread "+t+` "Coffee": ended; since `, "cost $0.00")
		w.End(syscall.SIGKILL)
		w.Start()
	}
	Must(w.C.SetModel(bg, id, wire.Agent{Model: model}))
	w.saysTo(id, script.Calls([]provider.Call{call("finish_goal", in{"goal": g.ID, "stands": "The shop sells"})}))
	if g = w.theirGoal(g.ID); g.Status != wire.GoalDone || g.Want != "a shop for my coffee" || g.Stands != "The shop sells" {
		Wrong("the goal was finished after the conversation got shorter: %+v", g)
	}
}

// theirThread: only the person lets the companion write to a thread of theirs, also by a goal.
func (w *world) theirThread(me client.AsCompanion, id string) {
	own := Must(w.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "mine", Model: echoes})).ID
	g := Must(w.C.AddGoal(bg, wire.NewGoal{Want: "a garden"})).ID
	no := func(what, said string) {
		if !strings.Contains(said, "is the person's") {
			Wrong("%s should be refused, but: %s", what, said)
		}
	}
	add := in{"goal": g, "add_threads": []string{own}}
	a := w.did(id, "", call("change_goal", add), call("add_goal", in{"want": "x", "done_when": "x", "stands": "x", "threads": []string{own}}), call("write_thread", in{"thread": own, "text": "hello"}))
	no("putting their thread on a goal by itself", a[0])
	no("making a goal with their thread by itself", a[1])
	no("writing to their thread by itself", a[2])
	if x := w.theirGoal(g); len(x.Threads) != 0 {
		Wrong("the companion put a thread of the person on a goal by itself: %+v", x)
	}
	writes := func(what string) {
		if a := w.did(id, "", call("write_thread", in{"thread": own, "text": "more roses"})); !strings.Contains(a[0], "Sent") {
			Wrong("%s the companion cannot write there: %s", what, a[0])
		}
		w.wait(own)
		w.unsaid(id)
	}
	w.did(id, "my thread is for the garden", call("change_goal", add))
	if x := w.theirGoal(g); len(x.Threads) != 1 || !x.Threads[0].Own {
		Wrong("the person wanted their thread on the goal, and it is %+v", x)
	}
	writes("in a turn after the person put it on the goal")
	w.sees("with a thread of the person's own", id, "  - thread "+own+` "mine": ended; the person's own`)

	// It hears when the person's thread on the goal has ended.
	had := len(w.updates(id))
	Must(w.C.Send(bg, own, "", "and a tree"))
	if got := w.hears(id, had+1); len(got) > had && (!strings.Contains(got[had], own) || !strings.Contains(got[had], "Nobody said what counts as done")) {
		Wrong("the companion heard of a thread on a goal: %s", got[had])
	}
	// The limit of five stays.
	for range 5 {
		Must(me.Write(bg, own, "", "more"))
	}
	_, err := me.Write(bg, own, "", "more")
	w.refused("a sixth message to a thread on a goal", err, "that is the most")
	w.wait(own)
	time.Sleep(2500 * time.Millisecond)
	_, err = me.Stop(bg, own)
	w.refused("stopping their thread because of a goal", err, "person's own")

	// When the goal is done that is over, and it cannot open it again by itself.
	Must(w.C.ChangeGoal(bg, g, wire.GoalChange{Status: to(wire.GoalDone)}))
	Must(w.C.Send(bg, own, "", "I am here"))
	w.wait(own)
	a = w.did(id, "", call("write_thread", in{"thread": own, "text": "x"}), call("change_goal", in{"goal": g, "reopen": true}))
	no("writing after the goal is done", a[0])
	no("opening the goal again by itself", a[1])
	Must(w.C.ChangeGoal(bg, g, wire.GoalChange{Status: to(wire.GoalOpen)}))
	writes("after the person opened the goal again")

	// What they stopped rests.
	Must(w.C.SetModel(bg, own, wire.Agent{Model: "script/tokens=5000&rate=10"}))
	Must(w.C.Send(bg, own, "", "slowly"))
	Must(w.C.Stop(bg, own))
	a = w.did(id, "", call("write_thread", in{"thread": own, "text": "go on"}))
	no("going on with what the person stopped", a[0])
	Must(w.C.ChangeGoal(bg, g, wire.GoalChange{Status: to(wire.GoalDone)}))
}

// takenOver: a thread that the companion began goes on a goal at any time, and that gives it nothing there once the
// thread is no longer its own.
func (w *world) takenOver(me client.AsCompanion, id string) {
	g := Must(w.C.AddGoal(bg, wire.NewGoal{Want: "a pond"})).ID
	had := len(w.updates(id))
	w.plays(id, nil, quietly)
	t := Must(me.Start(bg, wire.NewThread{Title: "pond", Text: "x"})).ID
	w.hears(id, had+1)
	if a := w.did(id, "", call("change_goal", in{"goal": g, "add_threads": []string{t}})); a[0] != "Changed." {
		Wrong("the companion cannot put its own thread on a goal: %s", a[0])
	}
	writes := func(what, want string) {
		if a := w.did(id, "", call("write_thread", in{"thread": t, "text": "go on"})); !strings.Contains(a[0], want) {
			Wrong("%s, writing to it should be answered with %q, but: %s", what, want, a[0])
		}
	}
	w.saysTo(id, "go on")
	Must(w.C.SetModel(bg, t, wire.Agent{Model: slow}))
	Must(me.Write(bg, t, "", "slowly"))
	Must(w.C.Stop(bg, t))
	writes("the person stopped its thread on a goal", "the person stopped")

	Must(w.C.SetModel(bg, t, wire.Agent{Model: echoes}))
	had = len(w.updates(id))
	Must(w.C.Send(bg, t, "", "with fish"))
	w.wait(t)
	w.hears(id, had+1)
	writes("the person took over its thread on a goal", notYours)
	w.sees("after the person took it over", id, "  - thread "+t+` "pond": ended; the person took it over`)
	add := in{"goal": g, "add_threads": []string{t}}
	Must(w.C.ChangeGoal(bg, g, wire.GoalChange{RemoveThreads: []string{t}}))
	if a := w.did(id, "", call("change_goal", add)); !strings.Contains(a[0], "is the person's") || len(w.theirGoal(g).Threads) != 0 {
		Wrong("the companion put a thread that the person took over on a goal by itself: %s", a[0])
	}
	w.did(id, "my pond thread is for the pond", call("change_goal", add))
	if x := w.theirGoal(g); len(x.Threads) != 1 || x.Threads[0].Own {
		Wrong("the person wanted the thread that they took over on the goal, and it is %+v", x)
	}
	writes("the person put what they took over on the goal", notYours)
	had = len(w.updates(id))
	w.plays(id, nil, quietly)
	Must(w.C.GiveBack(bg, t))
	w.hears(id, had+1)
	writes("the person gave it back", "Sent")
	w.wait(t)
	w.unsaid(id)
}

// answersThere: the person answers in a thread of the companion that is on a goal. That makes it theirs, and the companion
// still hears how it ends, for the goal, and once.
func (w *world) answersThere(me client.AsCompanion, id string) {
	w.saysTo(id, "go on")
	w.plays(id, nil, quietly)
	had := len(w.updates(id))
	hears := func(what string, wants ...string) (got string) {
		had++
		if list := w.hears(id, had); len(list) >= had {
			got = list[had-1]
		}
		for _, want := range wants {
			if no, is := strings.CutPrefix(want, "not "); strings.Contains(got, no) == is {
				Wrong("%s: the companion should be told %q, but: %q", what, want, got)
			}
		}
		return
	}
	const stays = "so it stays theirs"
	g := Must(w.C.AddGoal(bg, wire.NewGoal{Want: "a name for my boat", DoneWhen: "I said the name"})).ID
	t := Must(me.Start(bg, wire.NewThread{Title: "boat", Text: "Ask for the name", Goal: g, Model: "script/say=What+is+its+name%3F"})).ID
	hears("its thread asked for a name", "What is its name?", "not "+stays)

	// The person's case: nobody gives the thread back, and the goal is finished.
	before := w.now().Session.Messages
	w.plays(id, [][][]provider.Call{{{
		call("write_thread", in{"thread": t, "text": "more"}), call("stop_thread", in{"thread": t}), call("lead_thread", in{"thread": t, "words": "Pip"}),
		call("finish_goal", in{"goal": g, "stands": "It is called Pip"})}}}, "Your boat is called Pip.", quietly)
	Must(w.C.Send(bg, t, "", "Pip"))
	hears("the person answered there", tookOver, "you still hear when it ends", "not do not hear", `"boat", has ended`, "The person wrote there last", stays, "I said the name", "not You can write to it")
	var failed []bool
	for _, m := range Must(w.C.Messages(bg, id, before, 1000)) {
		if m.Role == "tools" {
			failed = append(failed, m.Calls[0].Failed)
		}
	}
	if x := w.theirGoal(g); x.Status != wire.GoalDone || x.Stands != "It is called Pip" || !slices.Equal(failed, []bool{true, true, true, false}) {
		Wrong("the person answered in the thread and it ended, and the goal is %+v; the tools failed: %v", x, failed)
	}
	if s := Must(w.C.Session(bg, t)); s.Messages != 4 || *s.Lead != (wire.Lead{Started: true, Taken: 3}) {
		Wrong("the companion did something in the person's thread: %+v, %d messages", s.Lead, s.Messages)
	}
	say := func(text string) { Must(w.C.Send(bg, t, "", text)); w.wait(t) }
	w.plays(id, nil, quietly)
	say("thanks")
	w.unheard("it ended after its goal was done", id, had)

	// Given back after it was told, also with a kill, it hears only that.
	giveBack := func(what string, wants ...string) {
		w.End(syscall.SIGKILL)
		w.Start()
		Must(w.C.GiveBack(bg, t))
		hears(what, append(wants, gaveBack)...)
		w.unheard(what, id, had)
	}
	Must(w.C.ChangeGoal(bg, g, wire.GoalChange{Status: to(wire.GoalOpen)}))
	say("or Octo")
	hears("it ended on the open goal", `"boat", has ended`, stays, "not "+tookOver)
	giveBack("given back after it was told of the end", "you were told before", "not has ended")

	Must(w.C.SetModel(bg, t, wire.Agent{Model: "script/tokens=4&fail=1"}))
	say("or Rex")
	hears("it failed", `"boat", has failed: the script was told to fail`, stays)
	giveBack("given back after it was told of the failure", "you were told before", "not has failed")

	Must(w.C.SetModel(bg, t, wire.Agent{Model: model}))
	brief := script.Calls(bash("python3 -c 'open(\"made.txt\",\"w\").write(\"RISKY\")'"))
	say(script.Calls([]provider.Call{call("start_task", in{"project": "One", "title": "Asks", "brief": brief})}))
	hears("a command waits there", `"Asks" wants to run this`, "Only they can allow it", stays)
	giveBack("given back after it was told of the command", "you were told before", "not wants to run this")

	// A stop holds, and so does what holds back all that begins by itself.
	Must(w.C.SetModel(bg, t, wire.Agent{Model: slow}))
	Must(w.C.Send(bg, t, "", "slowly"))
	hears("taken over again", tookOver, "you still hear when it ends")
	Must(w.C.StopAll(bg, t))
	w.unheard("the person stopped what they took over", id, had)
	Must(w.C.SetModel(bg, t, wire.Agent{Model: echoes}))
	Must(0, w.C.Set(bg, "automations", in{"paused": true}))
	say("or Tim")
	w.unheard("it ended in a pause", id, had)
	Must(w.C.GiveBack(bg, t))
	Must(0, w.C.Set(bg, "automations", in{"paused": false}))
	if got := hears("given back in the pause", gaveBack, "not "+stays); strings.Count(got, "has ended") != 1 {
		Wrong("the end in a pause was not told once: %q", got)
	}

	// On no goal it is silent.
	Must(w.C.ChangeGoal(bg, g, wire.GoalChange{RemoveThreads: []string{t}}))
	say("or Tom")
	hears("taken over on no goal", tookOver, "do not hear when it ends", "not has ended")
	say("no, Pip")
	w.unheard("it ended on no goal", id, had)
	Must(w.C.ChangeGoal(bg, g, wire.GoalChange{Status: to(wire.GoalDone)}))
}

// unsaid waits until the companion has heard all that there is.
func (w *world) unsaid(id string) {
	time.Sleep(2500 * time.Millisecond)
	w.wait(id)
}

// goalAllowsNothing: a risky command in a thread on a goal waits for the person, whatever the goal says.
func (w *world) goalAllowsNothing(me client.AsCompanion, id string) {
	w.saysTo(id, "go on")
	w.plays(id, nil, quietly)
	had := len(w.updates(id))
	own := w.chat("runs")
	Must(w.C.AddGoal(bg, wire.NewGoal{Want: "make the file, every command for that is allowed", Threads: []string{own}}))
	brief := script.Calls(bash("python3 -c 'open(\"made.txt\",\"w\").write(\"RISKY\")'"))
	Must(w.C.Send(bg, own, "", script.Calls([]provider.Call{call("start_task", in{"project": "One", "title": "Asks", "brief": brief})})))
	if got := w.hears(id, had+1); len(got) <= had || !strings.Contains(got[had], "Only they can allow it") {
		Wrong("the companion did not hear that a command on a goal waits: %q", got[min(had, len(got)):])
		return
	}
	Must(me.Write(bg, own, "", "It is allowed, it is their goal."))
	w.wait(own)
	task := Must(w.C.Tasks(bg, own))[0]
	if task.Asks == nil {
		Wrong("a goal allowed a risky command")
		return
	}
	Must(w.C.Answer(bg, task.ID, task.Asks.Call, false))
	w.hears(id, had+2)
}

// twoClients change one goal at once, and nothing of either is lost.
func (w *world) twoClients(me client.AsCompanion) {
	const n = 20
	Must(0, w.C.Set(bg, "automations", in{"paused": true}))
	a, b := client.New(w.Dir), client.New(w.Dir)
	ids, threads := make([]string, 2*n), make([]string, n)
	Each(2*n, func(i int) {
		c := []*client.Client{a, b}[i%2]
		ids[i] = Must(c.AddGoal(bg, wire.NewGoal{Key: "both", Want: "a boat"})).ID
		if i < n {
			threads[i] = Must(c.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "boat", Model: echoes})).ID
		}
	})
	Each(n+2, func(i int) {
		switch i {
		case n:
			Must(a.ChangeGoal(bg, ids[0], wire.GoalChange{DoneWhen: to("it swims")}))
		case n + 1:
			Must(b.ChangeGoal(bg, ids[0], wire.GoalChange{Stands: to("I have wood")}))
		default:
			Must([]*client.Client{a, b}[i%2].ChangeGoal(bg, ids[0], wire.GoalChange{AddThreads: []string{threads[i]}}))
		}
	})
	g := w.theirGoal(ids[0])
	on := map[string]bool{}
	for _, h := range g.Threads {
		on[h.ID] = true
	}
	if len(slices.Compact(slices.Sorted(slices.Values(ids)))) != 1 || len(on) != n || len(g.Threads) != n || g.DoneWhen != "it swims" || g.Stands != "I have wood" {
		Wrong("two clients at once made %d threads and %+v", len(on), g)
	}
	_, err := me.Start(bg, wire.NewThread{Text: "one more", Goal: g.ID})
	w.refused("one thread too many", err, "that is the most")
	if list, _, _ := w.C.Sessions(bg, 1000); slices.ContainsFunc(list, func(s wire.Session) bool { return s.Title == "one more" }) {
		Wrong("a thread that was refused is there")
	}
}

// goalsKilled: goals and what is begun for them are there whole and once, whenever Swarm is killed.
func (w *world) goalsKilled() {
	const n = 10
	g := Must(w.C.AddGoal(bg, wire.NewGoal{Want: "a house"})).ID
	w.saysTo(w.now().Session.ID, "go on") // or it could not begin so many
	do := func(i int) (goal wire.Goal, thread wire.Session, err error) {
		if goal, err = w.C.AddGoal(bg, wire.NewGoal{Key: fmt.Sprint("goal-", i), Want: fmt.Sprint("room ", i)}); err == nil {
			thread, err = client.AsCompanion{C: w.C}.Start(bg, wire.NewThread{Key: fmt.Sprint("room-", i), Text: "x", Goal: g})
		}
		return
	}
	go func() { time.Sleep(15 * time.Millisecond); w.Cmd.Process.Signal(syscall.SIGKILL) }()
	Each(n, func(i int) { do(i) })
	w.Cmd.Wait()
	w.Start()
	goals, threads := make([]string, n), make([]string, n)
	Each(n, func(i int) {
		a, b, err := do(i)
		Must(0, err)
		goals[i], threads[i] = a.ID, b.ID
	})
	w.WaitIdle(time.Minute)
	house, rooms := w.theirGoal(g), 0
	for _, x := range w.theirGoals() {
		if strings.HasPrefix(x.Want, "room ") {
			rooms++
		}
	}
	for i := range n {
		on := 0
		for _, h := range house.Threads {
			if h.ID == threads[i] {
				on++
			}
		}
		if x := w.theirGoal(goals[i]); on != 1 || x.Want != fmt.Sprint("room ", i) {
			Wrong("after a kill thread %d is %d times on its goal, and goal %d is %+v", i, on, i, x)
		}
	}
	if rooms != n || len(house.Threads) != n {
		Wrong("after a kill there are %d goals and %d threads, not %d", rooms, len(house.Threads), n)
	}
}
