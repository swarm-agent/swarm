package main

import (
	"fmt"
	"os"
	"syscall"
	"time"

	. "swarm/bench/kit"
	"swarm/wire"
)

// works answers one question: does the app work? One person does what everybody does with it, from the
// first start on. It looks at what comes out, and at no time that anything takes.
var works = []doing{
	{"first start", (*person).firstStart},
	{"first project", (*person).firstProject},
	{"a message gets an answer", (*person).newThread},
	{"an agent's work goes into the project", (*person).task},
	{"a risky command waits for an OK", (*person).asks},
	{"an agent is stopped", (*person).stops},
	{"the companion answers", (*person).answers},
	{"a question from another computer", (*person).crosses},
	{"settings", (*person).settings},
	{"Swarm is killed while an agent works", (*person).comesBack},
	{"close the window", (*person).closes},
}

func (p *person) answers() {
	p.click(center(companionIcon))
	p.until("a click did not open the companion", p.companionOpen)
	p.set("orchestrator", plays("All is quiet."))
	was := p.look()
	p.asksCompanion("How are things?", "All is quiet.")
	p.shows("the answer of the companion", middle, was)
}

// comesBack kills Swarm and shuts the app in the middle of an agent's command. Once the app is open again, all
// threads are there, and the agent brings its work in without help.
func (p *person) comesBack() {
	began := p.path("began")
	chat := p.starts("Write down the opening hours", "Opening hours", plays("The hours are there.",
		call("bash", in{"command": "touch " + began + "; sleep 3"}), call("write", in{"path": "hours.txt", "text": "9 to 5\n"})))
	p.until("the agent does not run its command", func() bool { _, err := os.Stat(began); return err == nil })
	had := len(p.sessions())
	need(0, syscall.Kill(p.daemon(), syscall.SIGKILL))
	p.key("alt+F4")
	select {
	case <-p.ended:
		p.ended = nil
	case <-time.After(patience):
		fail("the app did not end")
	}
	p.until("the window is still on the screen", func() bool { return p.look().ink(window) == 0 })
	empty := p.look()
	p.open()
	p.until("Swarm is not there again", func() bool { _, err := p.C.Status(bg); return err == nil })
	if n := len(p.sessions()); n != had {
		fail("there were %d threads and agents, and now there are %d", had, n)
	}
	p.agentOf(chat.ID, "did not bring its work in after Swarm was killed", func(t wire.Session) bool { return t.Status == wire.Idle && t.Merged != "" })
	if got := p.git("show", "main:hours.txt"); got != "9 to 5" {
		fail("the work that came in is %q", got)
	}
	p.until("the app does not open on the companion", p.companionOpen)
	p.shows("the threads after a new start", left, empty)
	p.shows("the main screen after a new start", window, empty)
}

// itWorks goes through all of it once.
func (r *run) itWorks() {
	all := Must(os.MkdirTemp(r.tmp, "swarm-works"))
	newRun(r.tmp).all("", works, all)
	fmt.Println("  pictures of every step are in", all)
}
