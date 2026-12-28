package main

import (
	"fmt"
	"image"
	"slices"
	"strings"
	"syscall"
	"time"

	"swarm/client"
	"swarm/wire"
)

// Where the goals are: in the head of the conversation, and below it.
var (
	addGoal   = image.Pt(right.Min.X-67, 26)
	doneGoals = image.Pt(right.Min.X-146, 26)
	goalList  = image.Rect(left.Max.X+28, 56, right.Min.X-28, 340)
	moreGoal  = image.Pt(right.Min.X-60, 111) // of the first one
)

// lowestAccent is the middle of the lowest words that have the color of what can be clicked.
func (p *picture) lowestAccent(in image.Rectangle) (at image.Point, ok bool) {
	low, from, to := 0, in.Max.X, in.Min.X
	for y := in.Max.Y - 1; y >= in.Min.Y && (low == 0 || y > low-10); y-- {
		for x := in.Min.X; x < in.Max.X; x++ {
			if !far(p.at(x, y), accent) {
				low, from, to = max(low, y), min(from, x), max(to, x)
			}
		}
	}
	return image.Pt((from+to)/2, low-4), low > 0
}

// goalCard is the area that the goals have now.
func (p *picture) goalCard() image.Rectangle {
	in, x, from, to := goalList, goalList.Min.X+4, 0, 0
	for y := in.Min.Y; y < middle.Max.Y && (to == 0 || y < to+4); y++ { // a line is between two of them
		if p.at(x, y) == card {
			if from == 0 {
				from = y
			}
			to = y
		}
	}
	return image.Rect(in.Min.X, from, in.Max.X, to+1)
}

// goalButton is the lowest words there that can be clicked.
func (p *picture) goalButton() (image.Point, bool) { return p.lowestAccent(p.goalCard()) }

func (p *person) goals(status string) (list []wire.Goal) {
	all, _, err := p.C.Goals(bg)
	for _, g := range need(all, err) {
		if g.Status == status {
			list = append(list, g)
		}
	}
	return
}

func (p *person) rest() {
	p.until("something still works", func() bool { return need(p.C.Status(bg)).Running == 0 })
}

// quietCompanion opens it, and lets it have nothing to say to what happens.
func (p *person) quietCompanion() {
	p.rest()
	p.acts(nil, "Nothing to report.")
	p.set("orchestrator", plays("Here is a tea."))
	p.click(center(companionRow))
	p.until("a click did not open the companion", p.companionOpen)
	if p.count(p.companionID()) == 0 { // or Pip is large there, and moves
		p.asksCompanion("How are things?", "Nothing to report.")
	}
	time.Sleep(4 * time.Second) // the app asks every three whether it is held back, and that has a line there
	p.still()
}

// keepsGoals: the person adds a goal, looks at it, finishes it and opens it again; others change them at the same time.
func (p *person) keepsGoals() {
	p.quietCompanion()
	empty := p.look()
	p.click(addGoal)
	p.shows("the form for a goal", goalList, empty)
	p.write("a shop for my tea")
	p.modelPicture("goals, a new one")
	p.key("Return")
	p.until("the goal was not added", func() bool { g := p.goals(wire.GoalOpen); return len(g) == 1 && g[0].Want == "a shop for my tea" })
	id := p.goals(wire.GoalOpen)[0].ID
	p.still()

	// One click away: what counts as done, and the buttons.
	p.click(moreGoal)
	p.until("a click does not show more of the goal", func() bool { _, ok := p.look().goalButton(); return ok })
	p.still()
	p.modelPicture("goals, more of one")
	at, _ := p.look().goalButton()   // "It is done"
	p.click(at.Add(image.Pt(70, 0))) // "Change"
	p.still()
	p.modelPicture("goals, changing one")
	stands := "Somebody else changed this."
	need(p.C.ChangeGoal(bg, id, wire.GoalChange{Stands: &stands}))
	p.write(", online")
	p.key("Return")
	p.until("the goal was not changed, or what another client changed was lost", func() bool {
		g := p.goals(wire.GoalOpen)[0]
		return g.Want == "a shop for my tea, online" && g.Stands == stands
	})
	p.still()
	at, ok := p.look().goalButton()
	if !ok {
		fail("the button that finishes a goal is not there")
	}
	p.click(at)
	p.until("the goal was not finished", func() bool { return len(p.goals(wire.GoalDone)) == 1 })
	p.as("a goal that is done is still there", goalList, empty)
	p.click(doneGoals)
	p.shows("the goals that are done", goalList, empty)
	p.still()
	p.modelPicture("goals, a done one")
	at, ok = p.look().goalButton()
	if !ok {
		fail("the button that opens a goal again is not there")
	}
	p.click(at)
	p.until("the goal was not opened again", func() bool { return len(p.goals(wire.GoalOpen)) == 1 })
	p.click(moreGoal) // less
	p.still()
}

// takesOver: the person goes from a goal to its thread, writes there, and gives it back.
func (p *person) takesOver() {
	me := client.AsCompanion{C: p.C}
	goal := p.goals(wire.GoalOpen)[0]
	was := p.look()
	t := need(me.Start(bg, wire.NewThread{Title: "The till of the shop", Text: "Find a till for the shop.", Goal: goal.ID}))
	own := p.sessions()[slices.IndexFunc(p.sessions(), func(s wire.Session) bool { return s.Lead == nil })]
	waits, stands, counts := "choose a bank", "The pages are there, but it has no till yet.", "somebody can buy"
	need(p.C.ChangeGoal(bg, goal.ID, wire.GoalChange{Waits: &waits, Stands: &stands, DoneWhen: &counts, AddThreads: []string{own.ID}}))
	p.shows("what another client changed in a goal", goalList, was)
	p.rest()
	p.still()
	p.modelPicture("goals, with threads")
	face, ok := p.look().faceIn(p.look().goalCard())
	if !ok {
		fail("the thread of the goal is not there with its mark")
	}
	p.click(face.Add(image.Pt(60, 3)))
	p.until("a click on its thread did not open it", func() bool { return !p.companionOpen() })
	p.still()

	color := func() uint32 { // of the mark of this thread, which is open
		s := p.look()
		at, ok := s.faceIn(image.Rect(12, companionRow.Max.Y, 30, height-180))
		if !ok {
			return 0
		}
		return s.at(at.X, at.Y)
	}
	taken := func() int { return need(p.C.Session(bg, t.ID)).Lead.Taken }
	before := p.look().accents(middle)
	if far(color(), accent) {
		fail("the thread of the companion does not have its mark")
	}
	line := func() bool { return p.look().accents(middle) > before+40 }
	p.write("I like the small one")
	p.key("Return")
	p.until("the thread is not the person's", func() bool { return taken() > 0 })
	p.rest()
	p.until("nothing in the thread says that it is theirs", line)
	p.until("its mark does not show whose it is", func() bool { c := color(); return c != 0 && far(c, accent) })
	p.still()
	p.modelPicture("a thread that is theirs now")
	at, _ := p.look().lowestAccent(middle)
	p.click(at)
	p.until("the thread was not given back", func() bool { return taken() == 0 })
	p.until("the thread still says that it is theirs", func() bool { return !line() && !far(color(), accent) })
	p.rest()
	p.modelPicture("a thread that was given back")

	// Another client gives it back.
	p.write("The red one")
	p.key("Return")
	p.until("the thread is not the person's again", func() bool { return taken() > 0 && line() })
	need(p.C.GiveBack(bg, t.ID))
	p.until("the thread still says that it is theirs after another client gave it back", func() bool { return !line() && !far(color(), accent) })
	p.rest()

	// A stop, first while it is the companion's and then while it is the person's: one line each time, and one place to click.
	atEnd := func() bool { // the last thing in the conversation can be clicked
		s := p.look()
		at, ok := s.lowestAccent(middle)
		return ok && s.ink(image.Rect(middle.Min.X, at.Y+12, middle.Max.X, middle.Max.Y)) < 10
	}
	stopped := func() bool { return need(p.C.Session(bg, t.ID)).Lead.Stopped }
	works := func() bool { return need(p.C.Session(bg, t.ID)).Status == wire.Running }
	need(p.C.SetModel(bg, t.ID, thinks(5*time.Second)))
	need(me.Write(bg, t.ID, "", "Look at the blue one too."))
	p.until("the thread does not work for the companion", works)
	need(p.C.Stop(bg, t.ID))
	p.until("the stop was not noted", stopped)
	p.until("nothing at the end says that the person stopped the thread", atEnd)
	p.still()
	p.modelPicture("a thread that they stopped")
	at, _ = p.look().lowestAccent(middle)
	p.click(at)
	p.until("the thread was not given back after a stop", func() bool { return !stopped() })
	p.until("the thread still says that they stopped it, and it is the companion's", func() bool { return !atEnd() })
	p.rest()
	p.write("And a blue one")
	p.key("Return")
	p.until("the thread is not the person's after a stop", func() bool { return taken() > 0 && !stopped() && works() })
	need(p.C.Stop(bg, t.ID))
	p.until("the stop was not noted", stopped)
	p.until("nothing at the end says that the person stopped their thread", atEnd)
	p.still()
	p.modelPicture("a thread that is theirs and that they stopped")
	at, _ = p.look().lowestAccent(middle)
	p.click(at)
	p.until("the thread that they stopped was not given back", func() bool { return taken() == 0 && !stopped() })
	p.until("the thread still says that they stopped it", func() bool { return !atEnd() })
	need(p.C.SetModel(bg, t.ID, plays("Here is a tea.")))
	p.rest()
}

// manyGoals: as many as there can be, a long one, and Swarm goes and comes back.
func (p *person) manyGoals() {
	p.click(center(companionRow))
	p.until("a click did not open the companion", p.companionOpen)
	p.still()
	was := p.look()

	pid := p.daemon()
	need(0, syscall.Kill(pid, syscall.SIGTERM))
	p.until("Swarm did not end", func() bool { return p.daemon() == 0 })
	p.until("the window does not show that Swarm is away", func() bool { return p.look().changed(was, goalList) > 40 })
	need(0, p.start(p.command("swarm", "daemon", "--dir", p.swarm, "--home", p.home), "swarm/app-start.log"))
	p.until("Swarm is not there again", func() bool { _, err := p.C.Status(bg); return err == nil })
	const long = "a book about tea that my mother can read, with a chapter for each country where it grows, and pictures "
	need(p.C.AddGoal(bg, wire.NewGoal{Want: strings.TrimSpace(strings.Repeat(long, 9)), Stands: "Two chapters are written."}))
	p.until("the window does not have what changed while it had no Swarm", func() bool {
		return p.look().changed(was, goalList.Intersect(image.Rect(0, 230, width, 340))) > 1000
	})
	p.still()
	p.modelPicture("goals, a long one")
	for i := range 28 {
		need(p.C.AddGoal(bg, wire.NewGoal{Want: fmt.Sprint("a tea for day ", i+1), Stands: "Nobody looked for it yet."}))
	}
	p.still()
	p.modelPicture("goals, 30 of them")
	was = p.look()
	if s := was.ink(image.Rect(middle.Min.X, 400, middle.Max.X, middle.Max.Y)); s < 100 {
		fail("the goals leave no room for the conversation")
	}
	p.xdo("mousemove", "600", "250", "click", "--repeat", "60", "--delay", "10", "5", "mousemove", fmt.Sprint(width/2), "2")
	p.shows("the last goals", goalList, was)
	p.modelPicture("goals, the last of 30")
	p.click(addGoal)
	p.write("one too many")
	p.key("Return")
	p.until("nothing says why there cannot be more goals", func() bool { return p.look().reds(goalList) > 40 })
	p.still()
	p.modelPicture("goals, one too many")
	p.key("Escape")
	done := wire.GoalDone
	for _, g := range p.goals(wire.GoalOpen)[2:] {
		need(p.C.ChangeGoal(bg, g.ID, wire.GoalChange{Status: &done}))
	}
	p.still()
	if p.all != "" { // the others look only for the usual colors
		for i := range 5 {
			p.goTo("settings", toSettings)
			p.still()
			p.click(graphite.Add(sand.Sub(graphite).Mul(4 - i).Div(4)))
			p.still()
			p.click(center(companionRow))
			p.until("a click did not open the companion", p.companionOpen)
			p.still()
			p.modelPicture("goals, " + p.looks().Theme)
			face, ok := p.look().faceIn(goalList)
			if !ok {
				fail("the thread of a goal has no mark in the theme %s", p.looks().Theme)
			}
			t := p.goals(wire.GoalOpen)[0].Threads[0].ID
			p.click(face.Add(image.Pt(60, 3)))
			p.until("a click on its thread did not open it", func() bool { return !p.companionOpen() })
			p.write("And in this color")
			p.key("Return")
			p.until("the thread is not the person's", func() bool { return need(p.C.Session(bg, t)).Lead.Taken > 0 })
			p.rest()
			p.still()
			p.modelPicture("a thread that is theirs now, " + p.looks().Theme)
			need(p.C.GiveBack(bg, t))
			p.rest()
		}
		p.click(center(companionRow))
		p.until("a click did not open the companion", p.companionOpen)
	}
}

// keepsReason: why a turn of the companion failed is still there after the next one.
func (p *person) keepsReason() {
	id := p.companionID()
	if !p.companionOpen() {
		p.click(center(companionRow))
	}
	done := wire.GoalDone
	for _, g := range p.goals(wire.GoalOpen) {
		need(p.C.ChangeGoal(bg, g.ID, wire.GoalChange{Status: &done}))
	}
	p.still()
	was := p.look()
	p.click(doneGoals) // hides them
	p.changes("that the goals that are done were hidden", goalList, was)
	p.rest()
	time.Sleep(3 * time.Second) // what was there before is told, if there is something
	p.rest()
	p.wheel("5", 40)
	p.still()
	if n := p.look().reds(middle); n > 0 {
		fail("something is wrong in the conversation already")
	}
	need(p.C.SetModel(bg, id, wire.Agent{Model: "script/rate=0"}))
	p.write("Is there news")
	p.key("Return")
	p.until("the companion did not fail", func() bool { return need(p.C.Session(bg, id)).Status == wire.Failed })
	p.until("the window does not say why the companion failed", func() bool { return p.look().reds(middle) > 40 })
	p.still()
	once := p.look().reds(middle)
	p.modelPicture("companion, it failed")
	need(p.C.SetModel(bg, id, wire.Agent{}))
	p.set("orchestrator", plays("All is quiet."))
	p.asksCompanion("And now?", "All is quiet.")
	p.still()
	p.modelPicture("companion, the reason after a later turn")
	if n := p.look().reds(middle); n != once {
		fail("the reason had %d red dots, and after a later turn %d", once, n)
	}
}
