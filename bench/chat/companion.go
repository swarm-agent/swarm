package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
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

// companion is what the companion is in Swarm, and what it may do. The benchmark does what the
// companion would: its own judgment is not part of this.
func companion() {
	fmt.Println("companion: one of it, its threads and tasks, and who may allow what")
	two := newWorld("one")
	two.twoModels()
	two.end()
	w := newWorld("one")
	defer w.end()
	me := client.AsCompanion{C: w.C}
	w.oneOnly()
	Must(0, w.C.Set(bg, "automations", in{"paused": true})) // what its threads do does not wake it: that is in attends
	Must(0, w.C.Set(bg, "orchestrator", wire.Agent{Model: "script/tokens=1"}))
	w.leads(me)
	w.risky(me)
	w.rests()
	w.killed()
}

func (w *world) now() wire.Now { return Must(w.C.Companion(bg)) }

func (w *world) refused(what string, err error, want string) {
	var no *client.Refused
	if !errors.As(err, &no) || !strings.Contains(err.Error(), want) {
		Wrong("%s should be refused with %q, but: %v", what, want, err)
	}
}

func (w *world) until(what string, is func() bool) {
	for end := time.Now().Add(30 * time.Second); !is(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			Wrong("it never came to this: %s", what)
			return
		}
	}
}

func (w *world) oneOnly() {
	id := w.now().Session.ID
	var mu sync.Mutex
	seen := map[string]bool{}
	Each(40, func(int) {
		o, err := client.New(w.Dir).Companion(bg)
		_, made := w.C.Create(bg, wire.NewSession{Kind: wire.Companion, Title: "another", Model: model})
		mu.Lock()
		defer mu.Unlock()
		if seen[o.Session.ID] = true; err != nil || made == nil {
			Wrong("a second companion: %v, %v", err, made)
		}
	})
	for range 3 {
		w.End(syscall.SIGKILL)
		w.Start()
		seen[w.now().Session.ID] = true
	}
	if o := w.now(); len(seen) != 1 || !seen[id] || o.Session.Kind != wire.Companion || o.Session.Status != wire.Idle {
		Wrong("there are the companions %v, now %+v", seen, o)
	}
	if list, _, err := w.C.Sessions(bg, 1000); err != nil || len(list) != 0 {
		Wrong("the companion is in the list of threads: %+v, %v", list, err)
	}
}

// twoModels: one setting is for the companion and all threads and one for all agents, also for those that are there. What a program
// gave one of them holds until the next choice for its kind.
func (w *world) twoModels() {
	id := w.now().Session.ID
	model := func(n int) wire.Agent { return wire.Agent{Model: fmt.Sprint("script/tokens=", n)} }
	Must(w.C.Send(bg, id, "", "hello")) // nothing is chosen yet, and what is connected here nobody knows
	w.wait(id)
	Must(0, w.C.Set(bg, "orchestrator", model(1)))
	Must(0, w.C.Set(bg, "tasks", model(2)))
	thread, agent := Must(w.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "a"})).ID, Must(w.C.Create(bg, wire.NewSession{Title: "b"})).ID
	is := func(when string, want map[string]wire.Agent) {
		for id, a := range want {
			Must(w.C.Send(bg, id, "", "hello"))
			if s := w.wait(id); s.Model != a.Model {
				Wrong("%s %q uses %q, not %q", when, s.Title, s.Model, a.Model)
			}
		}
	}
	is("with both settings", map[string]wire.Agent{id: model(1), thread: model(1), agent: model(2)})
	Must(0, w.C.Set(bg, "orchestrator", model(3)))
	is("after a choice for threads", map[string]wire.Agent{id: model(3), thread: model(3), agent: model(2)})
	for _, one := range []string{id, thread, agent} {
		Must(w.C.SetModel(bg, one, model(4)))
	}
	is("with its own", map[string]wire.Agent{id: model(4), thread: model(4), agent: model(4)})
	Must(w.C.SetModel(bg, id, wire.Agent{}))
	is("without its own", map[string]wire.Agent{id: model(3), thread: model(4)})
	Must(0, w.C.Set(bg, "tasks", model(5)))
	is("after a choice for agents", map[string]wire.Agent{thread: model(4), agent: model(5)})
	Must(0, w.C.Set(bg, "orchestrator", model(1)))
	is("after one more for threads", map[string]wire.Agent{id: model(1), thread: model(1), agent: model(5)})
}

// answer is what the companion says to the person. The script begins with all that it was told.
func (w *world) answer(text string) string {
	id := w.now().Session.ID
	Must(w.C.Say(bg, id, "", text))
	return Must(w.C.Messages(bg, id, w.wait(id).Messages-1, 1))[0].Text
}

// leads: what the companion writes is marked everywhere, and only its own threads get it.
func (w *world) leads(me client.AsCompanion) {
	in := wire.NewThread{Key: "start", Text: "look at the parser", Model: "script/tokens=1"}
	t := Must(me.Start(bg, in))
	if again := Must(me.Start(bg, in)); again.ID != t.ID || t.Title != "look at the parser" || t.Lead == nil || !t.Lead.Started {
		Wrong("the companion began %+v and %+v", t, again)
	}
	msgs := w.thread(t.ID)
	if len(msgs) != 2 || msgs[0].Role != wire.Companion || !strings.Contains(msgs[1].Text, "from the companion, not the person") || !strings.Contains(msgs[1].Text, "\nlook at the parser") {
		Wrong("the thread has %+v", msgs)
	}
	if a, b := Must(me.Write(bg, t.ID, "k", "more")), Must(me.Write(bg, t.ID, "k", "more")); a.N != b.N || a.Role != wire.Companion {
		Wrong("one message of the companion became %+v and %+v", a, b)
	}
	w.wait(t.ID)
	Must(w.C.Send(bg, t.ID, "", "and I"))
	if a := w.thread(t.ID); a[len(a)-2].Role != "user" || strings.Contains(a[len(a)-1].Text, "companion") {
		Wrong("the person wrote in the thread, and it has %+v", a[len(a)-2:])
	}
	list, _, err := w.C.Sessions(bg, 100)
	if err != nil || len(list) != 1 || list[0].Lead == nil || !list[0].Lead.Started {
		Wrong("the list of threads does not say who began one: %+v, %v", list, err)
	}
	own := Must(w.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "own", Model: "script/tokens=1"})).ID
	_, err = me.Write(bg, own, "", "hello")
	w.refused("writing to a thread of their own", err, "person's own")
	_, err = me.Write(bg, w.now().Session.ID, "", "hello")
	w.refused("writing to itself", err, "not a thread")
	_, err = me.Start(bg, wire.NewThread{Text: "use postgres://app:" + "tea4two@db.shop.dev/x", Model: "script/tokens=1"})
	w.refused("a key in a message", err, "holds a key")

	if a := w.answer("how is it"); !strings.Contains(a, "from the person, spoken]") || !strings.Contains(a, "read aloud") || !strings.Contains(a, "\nhow is it") {
		Wrong("the companion got what was said as %q", a)
	}
	kinds := map[string]int64{}
	for _, u := range Must(w.C.Usage(bg, "kind")) {
		kinds[u.Group["kind"]] = u.Steps
	}
	if kinds[wire.Companion] == 0 || kinds[wire.Chat] == 0 {
		Wrong("the companion does not count by itself: %v", kinds)
	}
}

// risky lets the companion's thread start agents. Only the person allows what one of them asks.
func (w *world) risky(me client.AsCompanion) {
	w.project("One", "one")
	start := func(title string, steps ...[]provider.Call) []provider.Call {
		return []provider.Call{call("start_task", in{"project": "One", "title": title, "brief": script.Calls(steps...)})}
	}
	from, ask := w.now().Seq, ""
	t := Must(me.Start(bg, wire.NewThread{Title: "runs", Text: script.Calls(start("Asks", bash("python3 -c 'open(\"made.txt\",\"w\").write(\"RISKY\")'"))), Model: model}))
	waits := func(id string) *wire.Ask {
		for _, x := range Must(w.C.Tasks(bg, id)) {
			if x.Asks != nil {
				ask = x.ID
				return x.Asks
			}
		}
		return nil
	}
	w.until("a risky command waits", func() bool { return waits(t.ID) != nil })
	w.wait(t.ID)
	call := waits(t.ID)
	if call == nil {
		return
	}
	if o := w.now(); o.Waits != 1 || o.Working != 0 {
		Wrong("while a command waits, %d work and %d wait", o.Working, o.Waits)
	}
	brief := Must(w.C.Messages(bg, ask, 0, 1))[0].Text
	if strings.Contains(brief, "the person's own words") || !strings.Contains(brief, "the words of the companion") {
		Wrong("a task of the companion's thread was told: %s", brief)
	}
	// The companion says yes, and then a command of an agent does.
	other := `curl -s --unix-socket ` + client.Socket(w.Dir) + ` -X `
	Must(me.Write(bg, t.ID, "", script.Calls(start("Allows",
		bash(other+"POST http://swarm/v1/sessions/"+ask+"/answer -d '{\"call\":\""+call.Call+"\",\"allow\":true}'"),
		bash(other+"PUT http://swarm/v1/settings/permissions -d '\"bypass\"'"),
		bash(other+"POST http://swarm/v1/companion/threads/"+t.ID+"/messages")))))
	w.until("the second agent has ended", func() bool { return len(w.updates(t.ID)) == 1 })
	if waits(t.ID) == nil {
		Wrong("the command that waited was allowed by somebody else than the person")
	}
	said := ""
	for _, x := range Must(w.C.Tasks(bg, t.ID)) {
		if x.Title == "Allows" {
			for _, m := range Must(w.C.Messages(bg, x.ID, 0, 100)) {
				if m.Role == "tools" {
					said += m.Text + "\n"
				}
			}
		}
	}
	for _, want := range []string{"only the person allows", "only the person changes what agents may do", "only the companion does this"} {
		if !strings.Contains(said, want) {
			Wrong("a command of an agent was not told %q, but: %s", want, said)
		}
	}
	Must(w.C.Answer(bg, ask, call.Call, true))
	w.wait(ask)
	w.until("the work is in", func() bool { return git(filepath.Join(w.home, "one"), "ls-files", "made.txt") != "" })
	w.wait(t.ID)

	// With the person's own message a task has their words, and not the companion's.
	Must(w.C.Send(bg, t.ID, "", script.Calls(start("Mine"))))
	w.wait(t.ID)
	for _, x := range Must(w.C.Tasks(bg, t.ID)) {
		if x.Title == "Mine" {
			if b := Must(w.C.Messages(bg, x.ID, 0, 1))[0].Text; !strings.Contains(b, "the person's own words") || strings.Contains(b, "the words of the companion") {
				Wrong("a task of the person was told: %s", b)
			}
		}
	}
	w.WaitIdle(time.Minute)

	// Clients heard of the counts each time, up to nothing.
	var last wire.Counts
	asked := false
	w.until("clients hear that nothing goes on", func() bool {
		ctx, cancel := context.WithTimeout(bg, 200*time.Millisecond)
		defer cancel()
		w.C.Follow(ctx, from, "none", func(f wire.Frame, at int64) error {
			for _, e := range f.Events {
				if e.Counts != nil {
					last = *e.Counts
					asked = asked || last == wire.Counts{Waits: 1}
				}
			}
			from = at
			return nil
		})
		return last == wire.Counts{}
	})
	if !asked {
		Wrong("no client heard that something waits")
	}

	// Tasks of the companion itself: each counts, and it hears how they ended.
	id := w.now().Session.ID
	a := Must(w.C.StartTask(bg, wire.NewTask{Chat: id, Project: "One", Title: "A", Brief: "x", Model: "script/tokens=5000&rate=10"}))
	b := Must(w.C.StartTask(bg, wire.NewTask{Chat: id, Project: "One", Title: "B", Brief: "x", Model: "script/tokens=30&rate=60"}))
	if n := w.now().Working; n != 2 {
		Wrong("two tasks of the companion work, and it says %d", n)
	}
	if got := w.hears(id, 1); !strings.Contains(got[0], b.ID) {
		Wrong("the companion heard %q", got)
	}
	Must(w.C.StopAll(bg, id))
	if o := w.now(); o.Working != 0 || o.Session.Status != wire.Stopped || Must(w.C.Session(bg, a.ID)).Status != wire.Stopped {
		Wrong("the companion was stopped with its tasks: %+v", o)
	}
	w.answer("go on")
}

// rests: after a stop only the person lets the companion go on.
func (w *world) rests() {
	id := w.now().Session.ID
	if s := Must(w.C.Stop(bg, id)); s.Status != wire.Stopped {
		Wrong("a companion that did nothing and was stopped is %s", s.Status)
	}
	Must(w.C.StartTask(bg, wire.NewTask{Chat: id, Project: "One", Title: "C", Brief: "x", Model: "script/tokens=1"}))
	w.until("it is told of a task", func() bool { return strings.Contains(strings.Join(w.updates(id), ""), "\"C\"") })
	if s := w.now().Session; s.Status != wire.Stopped {
		Wrong("a stopped companion that is told something is %s", s.Status)
	}
	w.answer("go on")
	if s := w.now().Session; s.Status != wire.Idle {
		Wrong("the person wrote to the companion again, and it is %s", s.Status)
	}
	Must(w.C.StopAll(bg, ""))
	if s := w.now().Session; s.Status != wire.Stopped {
		Wrong("after everything was stopped the companion is %s", s.Status)
	}
	w.answer("go on")
}

// killed: what the companion begins is there whole and once, whenever Swarm is killed.
func (w *world) killed() {
	const n = 30
	begin := func(i int) (wire.Session, error) {
		in := wire.NewThread{Key: fmt.Sprint("many-", i), Text: fmt.Sprint("number ", i), Model: "script/tokens=3&rate=100"}
		return client.AsCompanion{C: w.C}.Start(bg, in)
	}
	go func() { time.Sleep(15 * time.Millisecond); w.Cmd.Process.Signal(syscall.SIGKILL) }()
	Each(n, func(i int) { begin(i) })
	w.Cmd.Wait()
	w.Start()
	ids := make([]string, n)
	Each(n, func(i int) { ids[i] = Must(begin(i)).ID })
	w.WaitIdle(time.Minute)
	for i, id := range ids {
		from := 0
		for _, m := range Must(w.C.Messages(bg, id, 0, 100)) {
			if m.Role == wire.Companion {
				from++
			}
		}
		if s := Must(w.C.Session(bg, id)); from != 1 || s.Status != wire.Idle || s.Lead == nil || !s.Lead.Started {
			Wrong("thread %d has %d messages of the companion after a kill: %+v", i, from, s)
		}
	}
}
