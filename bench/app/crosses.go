package main

import (
	"fmt"
	"image"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	"swarm/internal/provider"
	"swarm/internal/provider/script"
	"swarm/wire"
)

// crosses is a question that goes from one computer to another: the person has the companion begin a thread on a server, and
// that one asks while its task works. The companion passes the question on, the person clicks a choice, and the thread
// has the answer. The question is of two lines, and a goal is open above it: the box to write in stays in sight. The server is a second Swarm here, with an ssh server of the benchmark's own between them.
func (p *person) crosses() {
	home := p.path(named)
	shop, ticks, enough := filepath.Join(home, "shop"), filepath.Join(home, "ticks"), filepath.Join(home, "enough")
	need(0, os.MkdirAll(shop, 0o700))
	p.git("-C", shop, "init", "-q", "-b", "main")
	p.git("-C", shop, "commit", "-q", "--allow-empty", "-m", "first")
	ssh := Afar(named, home, p.path("bin"))
	if ssh == nil {
		fmt.Println("  no sshd here: a question from another computer is left out")
		return
	}
	defer ssh.End()
	box := &Swarm{Dir: filepath.Join(home, ".swarm"), Args: []string{"--home", home, "--stand-in", p.shop.URL}, Env: []string{"HOME=" + home, "PATH=" + p.path("bin") + ":" + os.Getenv("PATH")}}
	need(0, os.Mkdir(box.Dir, 0o700))
	box.Start()
	defer box.End(syscall.SIGTERM)
	need(0, box.C.Set(bg, "checks", wire.Agent{Model: "script/judge=RISKY"}))
	need(box.C.CreateProject(bg, wire.Project{Name: "Shop", Folders: []string{shop}}))
	// The task says all the time that it works, in one command that only ends once the thread has its answer.
	need(0, box.C.Set(bg, "tasks", plays("The till works.",
		call("bash", in{"command": "while [ ! -e " + enough + " ]; do date +%s%3N >> " + ticks + "; sleep 0.05; done", "seconds": 300}))))
	// The thread takes a second for each step, so the task is at work when it asks. What it says begins with what it heard.
	asks := script.Calls([]provider.Call{call("start_task", in{"project": "Shop", "title": "Build the till", "brief": "Build it"})},
		[]provider.Call{call("ask", in{"question": "What are the shop's opening hours, with days and times, for the line in the README?", "choices": []string{"The ones you have", "New ones"}})})
	need(0, box.C.Set(bg, "orchestrator", wire.Agent{Model: "script/" + url.Values{"do": {asks, "[]"}, "tokens": {"20"}, "rate": {"20"}}.Encode()}))

	server := need(p.C.AddServer(bg, named))
	companion := p.companionID()
	p.until("the companion does not work for the server", func() bool { l := need(box.C.Companion(bg)).Session.Lead; return l != nil && l.Afar == companion })
	if !p.companionOpen() {
		p.click(center(companionIcon))
		p.until("a click did not open the companion", p.companionOpen)
	}
	defer func() { need(p.C.SetModel(bg, companion, wire.Agent{})) }() // that of the setting again
	goal := need(p.C.AddGoal(bg, wire.NewGoal{Want: "A shop where people can buy my tea", Stands: "The till is being built.", Waits: "say when it opens"}))
	p.actsAfter(0, [][][]provider.Call{
		{{call("start_thread", in{"computer": named, "title": "Till", "text": "Build a till."})}},
		{{call("pass_question", in{})}},
	}, "I have it built.", "Passed on.", "The till works.")
	p.write("Build a till on the server")
	p.key("Return")

	// Both choices are buttons of the same color beside each other. What the person wrote has that color too, but only at the right.
	choices := func(s *picture) (second image.Point, ok bool) {
		half := center(middle).X
		first, one := s.quiet(image.Rect(middle.Min.X, middle.Min.Y, half, middle.Max.Y))
		second, two := s.quiet(image.Rect(half, middle.Min.Y, middle.Max.X, middle.Max.Y))
		return second, one && two && max(first.Y-second.Y, second.Y-first.Y) < 10
	}
	var shown time.Time
	var second image.Point
	p.until("the question is not on the screen", func() (ok bool) {
		second, ok = choices(p.look())
		shown = time.Now()
		return ok
	})
	p.until("the box to write in is not in sight below the question", p.boxInSight)
	question := func() wire.Question {
		list, _, err := box.C.Questions(bg)
		if need(list, err); len(list) != 1 {
			fail("there are %d questions on the server: %+v", len(list), list)
		}
		return list[0]
	}
	q := question()
	var way []string
	for _, h := range q.Way {
		way = append(way, h.Who)
	}
	if !slices.Equal(way, []string{wire.ByOrchestrator, wire.Companion, wire.ByPerson}) {
		fail("the question went to %v", way)
	}
	if !slices.ContainsFunc(need(p.C.Messages(bg, companion, 0, 1000)), func(m wire.Message) bool {
		return slices.ContainsFunc(m.Calls, func(c wire.Call) bool { return c.Name == "pass_question" && !c.Failed })
	}) {
		fail("the companion did not pass the question on with its own tool")
	}
	works := func() wire.Session {
		list := need(box.C.Tasks(bg, q.Thread))
		if len(list) != 1 || list[0].Status != wire.Running {
			fail("the task does not work on: %+v", list)
		}
		return list[0]
	}
	task, ticked := works(), len(strings.Fields(p.log(named+"/ticks")))
	if p.all != "" {
		p.keep(p.all, "a question from the server")
	}
	clicked := time.Now()
	p.click(second)
	p.until("the thread does not have the answer", func() bool { q = question(); return q.Status == wire.QuestionAnswered })
	if q.Answer.By != wire.ByPerson || q.Answer.Choice != 2 {
		fail("the second choice was clicked, and the answer is %+v", q.Answer)
	}
	var heard, said wire.Message // it can still be saying something from before
	p.until("the thread did not go on with the answer", func() bool {
		for _, m := range need(box.C.Messages(bg, q.Thread, 0, 100)) {
			if m.Answers == q.ID {
				heard = m
			} else if heard.N > 0 && m.Role == "assistant" && strings.Contains(m.Text, "New ones") {
				said = m
			}
		}
		return said.N > 0
	})
	if heard.Text != "New ones" || heard.Role != "user" {
		fail("the thread heard %q from %s", heard.Text, heard.Role)
	}
	p.until("the task did not work on after the answer", func() bool { return len(strings.Fields(p.log(named+"/ticks"))) > ticked })
	if now := works(); now.Since != task.Since || now.Messages != task.Messages {
		fail("the task was interrupted: %+v, and before %+v", now, task)
	}
	p.until("the question is still on the screen", func() bool { _, there := choices(p.look()); return !there })
	var beats []int64
	gap := int64(0)
	for i, f := range strings.Fields(p.log(named + "/ticks")) {
		beats = append(beats, need(strconv.ParseInt(f, 10, 64)))
		if i > 0 {
			gap = max(gap, beats[i]-beats[i-1])
		}
	}
	Number("asked to on the screen, s", shown.Sub(time.UnixMilli(q.Way[0].At)).Seconds(), 0)
	Number("asked to with the companion's tool, s", float64(q.Way[2].At-q.Way[0].At)/1000, 0)
	Number("clicked to answer in the thread, s", time.UnixMilli(heard.At).Sub(clicked).Seconds(), 0)
	Number("the task at work before that, s", float64(q.Way[0].At-beats[0])/1000, 0)
	Number("longest gap in the task's work, s", float64(gap)/1000, 0)

	need(0, os.WriteFile(enough, nil, 0o600))
	p.until("the task did not end", func() bool { return need(box.C.Session(bg, task.ID)).Status == wire.Idle })
	done := "done"
	need(p.C.ChangeGoal(bg, goal.ID, wire.GoalChange{Status: &done}))
	need(0, p.C.RemoveServer(bg, server.ID))
}
