package main

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"swarm/client"

	. "swarm/bench/kit"
	"swarm/wire"
)

// paid checks that only the provider that would answer holds back what begins by itself, for the companion
// and for each kind of automation.
func paid() {
	fmt.Println("paid: a used-up plan holds back only what would use it, whatever a voice or another provider costs")
	w := newWorld("one", "two")
	defer w.end()
	w.project("One", "one")
	w.project("Two", "two")
	w.runsWith(plays())
	w.chatsWith(plays())
	me, id, c := client.AsCompanion{C: w.C}, w.now().Session.ID, w.chat("home")
	w.plays(id, nil, quietly)
	kinds := []string{
		w.makes(wire.Automation{Name: "Task", Chat: c, After: "One", Project: "Two", Wait: 1}),
		w.makes(wire.Automation{Name: "New chat", Chat: c, After: "One", Wait: 1}),
		w.makes(wire.Automation{Name: "Same chat", Chat: c, After: "One", Same: true, Wait: 1}),
	}
	pays := func(how string) string {
		s := Must(w.C.Create(bg, wire.NewSession{Title: how, Model: "script/tokens=1&rate=1000&paid=" + how + "&as=anthropic/claude-opus-5-6&in=10&out=10"})).ID
		Must(w.C.Send(bg, s, "", "x"))
		w.wait(s)
		return s
	}
	// The script is one provider and its voice costs nothing, so its steps are made into those of others.
	changes := func(table, set, where, id string) {
		db := Must(sql.Open("sqlite", "file:"+filepath.Join(w.Dir, "swarm.db")))
		if n := Must(Must(db.Exec("update "+table+" set "+set+" where "+where+"=?", id)).RowsAffected()); n != 1 {
			Wrong("%s of %s changed %d rows, so this checks nothing", set, table, n)
		}
		Must(0, db.Close())
	}
	was := func(set, session string) { // the step of a session was another one
		w.End(syscall.SIGTERM)
		changes("steps", set, "session", session)
		changes("usage", set, "session", session)
		w.Start()
		me.C = w.C
	}
	begins := func() { Must(me.Start(bg, wire.NewThread{Text: "x"})) }

	pays("plan")
	was("model='script/voice', result='speak'", pays("money"))
	first := w.work("One", "with a voice")
	begins()
	w.hears(id, 1)
	woke := len(w.updates(id)) == 1
	for _, a := range kinds {
		w.ran(a, 1, first)
		woke = woke && w.automation(a).Runs == 1
	}
	if !woke { // the rest builds on it
		return
	}

	more := pays("money")
	second := w.work("One", "beyond the plan")
	begins()
	for _, a := range kinds {
		w.waits(a, 1, 1, "the plan was used up and it would have cost money")
	}
	for end := time.Now().Add(10 * time.Second); w.now().Held == "" && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(3 * time.Second) // longer than it gathers what happened
	if held, n := w.now().Held, len(w.updates(id)); n != 1 || !strings.Contains(held, "the plan was used up and it would have cost money") {
		Wrong("beyond the plan the companion heard %d things and is held for %q", n-1, held)
	}

	// Now another provider has taken the money. What waited is told, with nothing new.
	was("model='other/x'", more)
	w.hears(id, 2)
	if held := w.now().Held; held != "" {
		Wrong("the companion is held for what another provider cost: %q", held)
	}
	for _, a := range kinds {
		w.ran(a, 2, second)
	}

	// The plan of that one is used up, so only the chat that uses it waits.
	more = pays("plan")
	w.End(syscall.SIGTERM)
	changes("sessions", "model='other/x'", "id", c)
	w.Start()
	was("model='other/x'", more)
	third := w.work("One", "with another provider")
	w.waits(kinds[2], 2, 1, "cost money")
	for _, a := range kinds[:2] {
		w.ran(a, 3, third)
	}
}
