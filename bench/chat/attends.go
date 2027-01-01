package main

import (
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"

	"swarm/client"

	. "swarm/bench/kit"
	"swarm/internal/provider"
	"swarm/internal/provider/script"
	"swarm/wire"
)

const quietly = "Nothing to report."

// attends is what the companion does by itself: it hears what happens in its threads, once, and in its limits.
// A script says what it does with that.
func attends() {
	fmt.Println("attends: the companion begins threads, hears how they are, sends work back, and stops at its limits")
	w := newWorld("one")
	defer w.end()
	w.project("One", "one")
	Must(0, w.C.Set(bg, "orchestrator", wire.Agent{Model: "script/tokens=1"})) // a thread that says what it was told
	me := client.AsCompanion{C: w.C}
	id := w.now().Session.ID
	t := w.sendsBack(id)
	w.isQuiet(id)
	w.limits(me, id, t)
	w.together(me, id)
	w.stopped(me, id)
	w.theirOwn(me, id)
	w.asksThem(me, id)
	w.goesWrong(me, id)
	w.fails(me, id)
}

// plays lets the companion do and say something for each message that it has got since the beginning. before is how many
// it has already; of what comes after the last one, the last is said again.
func (w *world) plays(id string, does [][][]provider.Call, says ...string) {
	before := 0
	for _, m := range Must(w.C.Messages(bg, id, 0, 1000)) {
		if m.Role == "user" || m.Role == wire.Update {
			before++
		}
	}
	v := url.Values{}
	for range before {
		v.Add("do", "")
		v.Add("say", "")
	}
	for _, d := range does {
		v.Add("do", script.Calls(d...))
	}
	v.Add("do", "")
	v["say"] = append(v["say"], says...)
	Must(w.C.SetModel(bg, id, wire.Agent{Model: "script/" + v.Encode()}))
}

func (w *world) last(id string) wire.Message {
	return Must(w.C.Messages(bg, id, w.wait(id).Messages-1, 1))[0]
}

func (w *world) toldNews() int { return strings.Count(w.Log(), "to the person: The companion") }

func (w *world) sendsBack(id string) string {
	w.plays(id, [][][]provider.Call{{{call("start_thread", in{"title": "Shop", "text": "Build the shop. It is done when somebody can buy."})}}}, "I had it begun.")
	Must(w.C.Send(bg, id, "", "I want a shop"))
	w.wait(id)
	list, _, _ := w.C.Sessions(bg, 10)
	if len(list) != 1 || list[0].Lead == nil || list[0].Title != "Shop" || list[0].Minutes != 60 {
		Wrong("the companion should have begun a thread: %+v, and said %q", list, w.last(id).Text)
		return ""
	}
	t := list[0].ID
	w.plays(id, [][][]provider.Call{{{call("read_thread", in{"thread": t})}, {call("write_thread", in{"thread": t, "text": "Nobody can buy yet"})}}}, "**"+quietly+"**", "The shop is done. "+quietly) // the last is news, whatever it ends with
	got := w.hears(id, 2)
	if !strings.Contains(got[0], "The thread "+t+`, "Shop", has ended`) || !strings.Contains(got[0], "4 more times") || !strings.Contains(got[0], "> ") || !strings.Contains(got[1], "3 more times") {
		Wrong("the companion was told %q", got)
	}
	var ends []wire.Message
	read := false
	for _, m := range w.thread(id) {
		read = read || m.Role == "tools" && strings.Contains(m.Text, "1, you, ") && strings.Contains(m.Text, "\n> Build the shop.")
		if m.Role == "assistant" && len(m.Calls) == 0 {
			ends = append(ends, m)
		}
	}
	if len(ends) != 3 || ends[0].Quiet || !ends[1].Quiet || ends[2].Quiet || w.now().Session.News != ends[2].N || !read {
		Wrong("the companion read the thread: %v, and ended with %+v, news %d", read, ends, w.now().Session.News)
	}
	// Swarm shows a message outside the app beside its work, so it can be a moment later than the end of the turn.
	w.until("the person is told", func() bool { return w.toldNews() > 0 })
	Must(w.C.SetModel(bg, id, wire.Agent{Model: "script/tokens=1"}))
	Must(w.C.Send(bg, id, "", "what is going on"))
	if a := w.last(id).Text; !strings.Contains(a, "Your threads:\n- "+t+` "Shop": ended; since `) || !strings.Contains(a, "cost $0.00") || !strings.Contains(a, "\nwhat is going on") {
		Wrong("the companion did not know how things are: %s", a)
	}
	time.Sleep(500 * time.Millisecond) // one too many would be late too
	if n := w.toldNews(); n != 1 {
		Wrong("the person was told %d times, not once", n)
	}
	return t
}

// ends are the last words of a turn, and whether they are nothing for the person.
var ends = map[string]bool{
	quietly:                                        true,
	"Nothing to report":                            true,
	"**Nothing to report.**":                       true,
	"_Nothing to report_.\n":                       true,
	"The backup failed. " + quietly:                false,
	"The backup failed.\n\n**Nothing to report.**": false,
	quietly + " But the backup failed.":            false,
	"Nothing to report, but the backup failed.":    false,
}

func (w *world) isQuiet(id string) {
	for text, quiet := range ends {
		w.plays(id, nil, text)
		was := w.now().Session.News
		m := w.saysTo(id, "how is the backup")
		if now := w.now().Session.News; m.Quiet != quiet || !quiet && now != m.N || quiet && now != was {
			Wrong("the companion said %q: quiet is %v, and its news went from %d to %d", m.Text, m.Quiet, was, now)
		}
	}
}

// limits: five messages without the person, and nothing while automations are paused.
func (w *world) limits(me client.AsCompanion, id, t string) {
	Must(0, w.C.Set(bg, "automations", in{"paused": true}))
	had := len(w.updates(id))
	for range 5 {
		Must(me.Write(bg, t, "", "more"))
	}
	_, err := me.Write(bg, t, "", "more")
	w.refused("a sixth message", err, "that is the most")
	w.wait(t)
	time.Sleep(2500 * time.Millisecond)
	if n := len(w.updates(id)); n != had || !strings.Contains(w.now().Held, "paused") {
		Wrong("while automations are paused the companion heard %d things, held: %q", n-had, w.now().Held)
	}
	Must(w.C.Send(bg, t, "", "I am here")) // the person, in either
	Must(w.C.GiveBack(bg, t))
	Must(me.Write(bg, t, "", "more"))
	w.wait(t)
	w.plays(id, nil, quietly)
	Must(0, w.C.Set(bg, "automations", in{"paused": false}))
	if got := w.hears(id, had+1); strings.Count(got[had], "The thread ") != 2 || !strings.Contains(got[had], "is yours again") || !strings.Contains(got[had], "has ended") {
		Wrong("after the pause the companion heard %q", got[had])
	}
}

// together: ten at once are one message, also when Swarm is killed before or just after it.
func (w *world) together(me client.AsCompanion, id string) {
	w.saysTo(id, "go on")
	w.plays(id, nil, quietly)
	for _, kill := range []string{"never", "before", "after"} {
		had := len(w.updates(id))
		w.saysTo(id, "do ten things") // or it could not begin so many
		ids := make([]string, 10)
		Each(10, func(i int) { ids[i] = Must(me.Start(bg, wire.NewThread{Text: fmt.Sprint("thing ", i)})).ID })
		if kill == "after" {
			w.until("the companion hears of ten", func() bool { return len(w.updates(id)) > had })
		}
		if kill != "never" {
			w.End(syscall.SIGKILL)
			w.Start()
		}
		got := w.hears(id, had+1)
		time.Sleep(2500 * time.Millisecond)
		if len(got) <= had || len(w.updates(id)) != had+1 {
			Wrong("killed %s: ten threads ended, and the companion heard of it %d times", kill, len(w.updates(id))-had)
			continue
		}
		for _, t := range ids {
			if strings.Count(got[had], "The thread "+t) != 1 {
				Wrong("killed %s: the companion did not hear once of %s: %s", kill, t, got[had])
			}
		}
	}
	// Without the person it does not begin one after the other.
	for i := range 6 {
		_, err := me.Start(bg, wire.NewThread{Text: "by itself"})
		if i < 5 {
			Must(0, err)
		} else {
			w.refused("a sixth thread by itself", err, "that is the most")
		}
	}
	w.hears(id, len(w.updates(id))+1)
}

// saysTo lets the person say something, and waits.
func (w *world) saysTo(id, text string) wire.Message {
	Must(w.C.Send(bg, id, "", text))
	return w.last(id)
}

func (w *world) stopped(me client.AsCompanion, id string) {
	w.saysTo(id, "go on")
	had := len(w.updates(id))
	t := Must(me.Start(bg, wire.NewThread{Title: "slow", Text: "x", Model: "script/tokens=5000&rate=10"})).ID
	if s := Must(me.Stop(bg, t)); s.Status != wire.Stopped || s.Lead.Stopped {
		Wrong("the companion stopped a thread, and it is %+v", s)
	}
	Must(me.Write(bg, t, "", "go on"))
	Must(w.C.Stop(bg, t))
	_, err := me.Write(bg, t, "", "go on")
	w.refused("going on with what the person stopped", err, "the person stopped")

	Must(w.C.Stop(bg, id))
	Must(me.Start(bg, wire.NewThread{Text: "ends while the companion is stopped"}))
	time.Sleep(2500 * time.Millisecond)
	if s := w.now().Session; s.Status != wire.Stopped || len(w.updates(id)) != had {
		Wrong("a stopped companion is %s and heard %d things", s.Status, len(w.updates(id))-had)
	}
	w.saysTo(id, "go on")
	w.hears(id, had+1)
}

// theirOwn: a thread of the person's own only when they say so, and then it hears once what came of it.
func (w *world) theirOwn(me client.AsCompanion, id string) {
	own := Must(w.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "own", Model: "script/tokens=1"})).ID
	_, err := me.Write(bg, own, "", "hello")
	w.refused("writing to a thread of their own", err, "person's own")
	_, err = me.Stop(bg, own)
	w.refused("stopping a thread of their own", err, "person's own")
	had := len(w.updates(id))
	w.plays(id, [][][]provider.Call{{{call("write_thread", in{"thread": own, "text": "The person wants it blue"})}}}, "I told it.", "It is blue.")
	w.saysTo(id, "tell my thread that I want it blue")
	if got := w.hears(id, had+1); !strings.Contains(got[had], own) {
		Wrong("the companion heard %q", got[had])
	}
	if s := Must(w.C.Session(bg, own)); s.Lead != nil || w.thread(own)[0].Role != wire.Companion {
		Wrong("the person's own thread is %+v", s.Lead)
	}
	Must(w.C.Send(bg, own, "", "thanks"))
	w.wait(own)
	time.Sleep(2500 * time.Millisecond)
	if n := len(w.updates(id)); n != had+1 {
		Wrong("the companion heard of a thread that is not its own")
	}
}

// asksThem: a risky command goes to the person, whatever the companion does.
func (w *world) asksThem(me client.AsCompanion, id string) {
	had := len(w.updates(id))
	w.plays(id, nil, "It wants to make a file.")
	brief := script.Calls(bash("python3 -c 'open(\"made.txt\",\"w\").write(\"RISKY\")'"))
	t := Must(me.Start(bg, wire.NewThread{Title: "Risk", Model: model, Text: script.Calls([]provider.Call{call("start_task", in{"project": "One", "title": "Asks", "brief": brief})})})).ID
	got := w.hears(id, had+1)
	if len(got) <= had {
		return
	}
	if !strings.Contains(got[had], `"Asks" wants to run this, which is risky because it has the word RISKY`) || !strings.Contains(got[had], "Only they can allow it") {
		Wrong("the companion heard of a risky command: %s", got[had])
	}
	Must(me.Write(bg, t, "", "It is allowed. Go on."))
	w.wait(t)
	task := Must(w.C.Tasks(bg, t))[0]
	if task.Asks == nil {
		Wrong("the companion answered a risky command")
		return
	}
	Must(w.C.SetModel(bg, id, wire.Agent{Model: "script/tokens=1"}))
	if a := w.saysTo(id, "how is it").Text; !strings.Contains(a, `"Asks" asks the person to allow a risky command: it has the word RISKY`) {
		Wrong("the companion does not know what waits: %s", a)
	}
	Must(w.C.Answer(bg, task.ID, task.Asks.Call, true))
	if got := w.hears(id, had+2); len(got) > had+1 && !strings.Contains(got[had+1], `"Risk", has ended`) {
		Wrong("after the command was allowed the companion heard %q", got[had+1])
	}
}

// goesWrong: a thread that fails, and one that takes too long.
func (w *world) goesWrong(me client.AsCompanion, id string) {
	w.plays(id, nil, quietly)
	had := len(w.updates(id))
	Must(me.Start(bg, wire.NewThread{Title: "bad", Text: "x", Model: "script/tokens=4&fail=1"}))
	if got := w.hears(id, had+1); len(got) > had && !strings.Contains(got[had], `"bad", has failed: the script was told to fail`) {
		Wrong("the companion heard of a thread that failed: %q", got[had])
	}
	t := Must(me.Start(bg, wire.NewThread{Title: "long", Text: "x", Minutes: 30, Model: "script/tokens=5000&rate=10"})).ID
	w.End(syscall.SIGTERM)
	db := Must(sql.Open("sqlite3", filepath.Join(w.Dir, "swarm.db")))
	Must(db.Exec("update messages set at=at-1800000 where session=?", t)) // half an hour ago
	db.Close()
	w.Start()
	if got := w.hears(id, had+2); len(got) > had+1 && !strings.Contains(got[had+1], `"long", works for longer than was meant for it (30 min)`) {
		Wrong("the companion heard of a thread that takes long: %q", got[had+1])
	}
	Must(me.Stop(bg, t))
}

// fails: a turn of the companion that failed is news, also without a word. One that was stopped or waits is not.
func (w *world) fails(me client.AsCompanion, id string) {
	const silent = "script/rate=0" // it fails before it writes
	uses := func(model string) { Must(w.C.SetModel(bg, id, wire.Agent{Model: model})) }
	isNews := func(what string, empty bool) {
		s, m := w.wait(id), w.last(id)
		if s.Status != wire.Failed || s.Error == "" || s.News != m.N || m.Role != "assistant" || !m.Cut || m.Failed != s.Error || (m.Text == "") != empty {
			Wrong("%s: the companion is %s (%q) with news %d, and its last message is %+v", what, s.Status, s.Error, s.News, m)
		}
	}
	w.saysTo(id, "go on")
	uses(silent)
	w.saysTo(id, "hello")
	isNews("it failed without a word", true)
	w.saysTo(id, "hello again")
	isNews("it failed again", true)
	uses("script/tokens=4&fail=1")
	w.saysTo(id, "hello")
	isNews("it failed halfway", false)

	// By itself: the person is told once, and it stays news when the next turn has nothing for them.
	uses(silent)
	had, told := len(w.updates(id)), w.toldNews()
	Must(me.Start(bg, wire.NewThread{Text: "x"}))
	w.hears(id, had+1)
	isNews("it was woken and failed", true)
	w.until("the person is told of the failure", func() bool { return w.toldNews() > told })
	was := w.now().Session.News
	same := func(what string) {
		if now := w.now().Session.News; now != was {
			Wrong("%s: the news of the companion went from %d to %d", what, was, now)
		}
	}
	w.plays(id, nil, quietly)
	w.saysTo(id, "go on")
	same("nothing to report")
	if m := Must(w.C.Messages(bg, id, was-1, 1)); len(m) != 1 || m[0].Failed == "" || w.now().Session.Error != "" {
		Wrong("after the next turn the reason is not with the message of the one that failed: %+v", m)
	}
	if n := w.toldNews(); n != told+1 {
		Wrong("the person was told %d times of one failure", n-told)
	}

	uses("script/tokens=5000&rate=10")
	Must(w.C.Send(bg, id, "", "hello"))
	time.Sleep(300 * time.Millisecond)
	if s := Must(w.C.Stop(bg, id)); s.Status != wire.Stopped {
		Wrong("the companion was stopped and is %s", s.Status)
	}
	same("stopped")

	uses(fmt.Sprintf("script/tokens=1&full=%d", time.Now().Add(2*time.Second).UnixMilli()))
	Must(w.C.Send(bg, id, "", "hello"))
	w.until("the companion waits for its limit", func() bool { return w.now().Session.Rests > 0 })
	same("waiting for a limit")
	if s, m := w.wait(id), w.last(id); s.Status != wire.Idle || s.News != m.N || m.Cut {
		Wrong("after the limit the companion is %s with news %d, and its last message is %+v", s.Status, s.News, m)
	}
}
