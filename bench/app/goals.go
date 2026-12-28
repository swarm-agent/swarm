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
	foldLine  = image.Pt(left.Max.X+60, 74)                         // how many there are
	moreGoal  = image.Pt(right.Min.X-60, 111)                       // of the first one
	threadTop = image.Rect(right.Min.X+10, 52, right.Max.X-10, 200) // what is said of the open thread at the right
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

// goalBox is the area that the goals have now, in any theme and window: from its first line that is not the ground
// of the window to the last one before a gap. It is empty if they are folded. The conversation can have such areas too.
func (p *person) goalBox(s *picture) image.Rectangle {
	bar, from, to, gap := p.composer(), 0, 0, 0
	ground := s.at(bar.Min.X-10, foldLine.Y)
	for y := middle.Min.Y; y < bar.Min.Y-30 && gap < 14 && (from > 0 || y < 110); y++ {
		gap++
		for x := bar.Min.X; x < bar.Max.X; x++ {
			if apart(s.at(x, y), ground) > 2 || from == 0 {
				gap = 0
				break
			}
		}
		color, whole := s.at(bar.Min.X+15, y), true
		for x := bar.Min.X + 15; x < bar.Min.X+270 && whole; x++ {
			whole = s.at(x, y) == color
		}
		if whole && apart(color, ground) >= 3 {
			if from == 0 {
				from = y
			}
			to = y
		}
	}
	if from == 0 {
		return image.Rectangle{}
	}
	return image.Rect(bar.Min.X, from, bar.Max.X, to+1)
}

// goalButton is the lowest words there that can be clicked.
func (p *person) goalButton() (image.Point, bool) {
	s := p.look()
	return s.lowestAccent(p.goalBox(s))
}

// foldsGoals clicks the line above the goals, which folds or unfolds them.
func (p *person) foldsGoals(to bool) {
	p.click(foldLine)
	p.until(fmt.Sprint("a click on the line of the goals does not do this: folded ", to), func() bool { return p.goalBox(p.look()).Empty() == to })
	p.still()
}

// strongest is how much the clearest dot there differs from the color of the card.
func (p *picture) strongest(in image.Rectangle, card uint32) (most int) {
	p.each(in, func(i int) { most = max(most, int(apart(p.dots[i], card))) })
	return
}

// textLines is how many lines of text are there.
func (p *picture) textLines(in image.Rectangle) (n int) {
	was := false
	for y := in.Min.Y; y < in.Max.Y; y++ {
		is := p.ink(image.Rect(in.Min.X, y, in.Max.X, y+1)) > 0
		if is && !was {
			n++
		}
		was = is
	}
	return
}

// goalsLook is what holds for the box of the goals whatever is in it: it has an end of its own, and text runs out softly.
func (p *person) goalsLook(what string) *picture {
	p.still()
	p.modelPicture("goals, " + what)
	s := p.look()
	what = fmt.Sprintf("%s, %s, %dx%d", what, p.looks().Theme, p.view.Dx(), p.view.Dy())
	box := p.goalBox(s)
	ground := s.at(box.Min.X-10, foldLine.Y)
	if box.Dy() < 40 {
		fail("%s: the goals are not there: %v", what, box)
	}
	for y := box.Max.Y + 1; y < box.Max.Y+15; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			if apart(s.at(x, y), ground) > 2 {
				fail("%s: %d below the goals is not the ground of the window, but %06x", what, y-box.Max.Y, s.at(x, y))
			}
		}
	}
	for _, at := range []image.Point{box.Min, {box.Max.X - 1, box.Min.Y}, {box.Min.X, box.Max.Y - 1}, box.Max.Sub(image.Pt(1, 1))} {
		if round := apart(s.at(at.X, at.Y), ground) <= 2; round == (p.looks().Theme == "ink") { // it has no round ones
			fail("%s: the corner at %v has the color %06x", what, at, s.at(at.X, at.Y))
		}
	}
	card := s.at(box.Min.X+6, box.Min.Y+12)
	full := s.strongest(box.Inset(2), card)
	for _, y := range []int{box.Min.Y + 2, box.Max.Y - 8} {
		if n := s.strongest(image.Rect(box.Min.X+6, y, box.Max.X-6, y+6), card); n > full/3 {
			fail("%s: something is cut off hard at %d of %v: %d of %d", what, y, box, n, full)
		}
	}
	return s
}

// inBothSizes looks at the goals in the usual window and in the smallest one.
func (p *person) inBothSizes(what string) {
	p.goalsLook(what)
	p.resize(900, 600)
	p.goalsLook(what + ", small")
	if s, box, bar := p.look(), p.goalBox(p.look()), p.composer(); bar.Min.Y-box.Max.Y < 60 {
		fail("%s: the goals leave no room at 900x600: they end at %d of %d", what, box.Max.Y, s.h)
	}
	p.resize(width, height)
	p.still()
}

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
	p.shows("how many goals there are", image.Rect(goalList.Min.X, 60, goalList.Max.X, 86), empty)
	p.still()
	p.modelPicture("goals, folded")
	if box := p.goalBox(p.look()); !box.Empty() {
		fail("nothing waits, and the goals are not folded from the start: %v", box)
	}
	p.foldsGoals(false)

	// One click away: what counts as done, and the buttons.
	p.click(moreGoal)
	p.until("a click does not show more of the goal", func() bool { _, ok := p.goalButton(); return ok })
	p.still()
	p.modelPicture("goals, more of one")
	at, _ := p.goalButton()          // "It is done"
	p.click(at.Add(image.Pt(70, 0))) // "Change"
	p.still()
	p.modelPicture("goals, changing one")
	saves := p.saveButton()
	p.resize(900, 600)
	p.goalsLook("changing one, small")
	if !slices.Equal(p.saveButton(), saves) {
		fail("Save and Cancel do not look the same at 900x600")
	}
	p.resize(width, height)
	p.still()
	stands := "Somebody else changed this."
	need(p.C.ChangeGoal(bg, id, wire.GoalChange{Stands: &stands}))
	p.write(", online")
	p.key("Return")
	p.until("the goal was not changed, or what another client changed was lost", func() bool {
		g := p.goals(wire.GoalOpen)[0]
		return g.Want == "a shop for my tea, online" && g.Stands == stands
	})
	p.still()
	at, ok := p.goalButton()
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
	at, ok = p.goalButton()
	if !ok {
		fail("the button that opens a goal again is not there")
	}
	p.click(at)
	p.until("the goal was not opened again", func() bool { return len(p.goals(wire.GoalOpen)) == 1 })
	p.click(moreGoal) // less
	p.still()
}

// saveButton is the dots around "Save" and "Cancel".
func (p *person) saveButton() (dots []uint32) {
	s := p.look()
	at, ok := p.goalButton()
	if !ok {
		fail("Save is not there")
	}
	s.each(image.Rect(p.goalBox(s).Min.X+8, at.Y-10, p.goalBox(s).Min.X+110, at.Y+8), func(i int) { dots = append(dots, s.dots[i]) })
	return
}

// keepsFolded: once the person folded them they stay so, whatever begins to wait and also after a restart.
func (p *person) keepsFolded(id string) {
	line := image.Rect(goalList.Min.X, 60, goalList.Max.X, 86)
	says := func() bool { return p.look().accents(line) > 60 }
	waits := func(what string) { need(p.C.ChangeGoal(bg, id, wire.GoalChange{Waits: &what})) }
	folded := func(when string) {
		p.still()
		if box := p.goalBox(p.look()); !box.Empty() {
			fail("the goals did not stay folded %s: %v", when, box)
		}
	}
	p.foldsGoals(true)
	p.until("the line does not say what waits", says)
	p.modelPicture("goals, folded, and one waits")
	waits("")
	p.until("the line still says that something waits", func() bool { return !says() })
	waits("choose a bank")
	p.until("the line does not say what waits now", says)
	folded("when something began to wait")
	p.closes()
	p.open()
	p.drawn()
	p.click(center(companionRow))
	p.until("a click did not open the companion", p.companionOpen)
	p.until("the line does not say what waits after a restart", says)
	folded("after a restart of the app")
	p.foldsGoals(false)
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
	p.inBothSizes("with threads")
	p.keepsFolded(goal.ID)
	face, ok := p.look().faceIn(p.goalBox(p.look()))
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
	side := func() bool { return p.look().accents(threadTop) > 40 }
	if side() {
		fail("the right side has something to click for a thread that is the companion's")
	}
	p.write("I like the small one")
	p.key("Return")
	p.until("the thread is not the person's", func() bool { return taken() > 0 })
	p.rest()
	p.until("nothing in the thread says that it is theirs", line)
	p.until("the right side does not say that the thread is theirs", side)
	p.until("its mark does not show whose it is", func() bool { c := color(); return c != 0 && far(c, accent) })
	p.still()
	p.modelPicture("a thread that is theirs now")
	at, _ := p.look().lowestAccent(middle)
	p.click(at)
	p.until("the thread was not given back", func() bool { return taken() == 0 })
	p.until("the thread still says that it is theirs", func() bool { return !line() && !side() && !far(color(), accent) })
	p.rest()
	p.modelPicture("a thread that was given back")

	// Another client gives it back.
	p.write("The red one")
	p.key("Return")
	p.until("the thread is not the person's again", func() bool { return taken() > 0 && line() && side() })
	need(p.C.GiveBack(bg, t.ID))
	p.until("the thread still says that it is theirs after another client gave it back", func() bool { return !line() && !side() && !far(color(), accent) })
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
	p.saysWaits(true, "while a thread works and a goal waits")
	need(p.C.Stop(bg, t.ID))
	p.until("the stop was not noted", stopped)
	p.until("nothing at the end says that the person stopped the thread", atEnd)
	p.until("the right side does not say that the person stopped the thread", side)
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
	p.until("the thread still says that they stopped it", func() bool { return !atEnd() && !side() })

	// After much more was said, the line in the conversation is far above.
	need(p.C.SetModel(bg, t.ID, plays(strings.TrimSpace(strings.Repeat("One more tea for the shop.\n\n", 40)))))
	p.write("Say all of them")
	p.key("Return")
	p.until("the thread is not the person's after a long answer", func() bool { return taken() > 0 && !works() })
	p.still()
	p.modelPicture("a thread that is theirs, far down")
	if n := p.look().accents(middle); n > 40 {
		fail("the line in the conversation is still in sight, so this shows nothing: %d", n)
	}
	at, ok = p.look().lowestAccent(threadTop)
	if !ok {
		fail("far down in the thread nothing in sight gives it back")
	}
	p.click(at)
	p.until("the thread was not given back from the right side", func() bool { return taken() == 0 && !side() })
	need(p.C.SetModel(bg, t.ID, plays("Here is a tea.")))
	p.rest()
}

// saysWaits: the line of the companion says that something waits for the person, or it does not.
func (p *person) saysWaits(is bool, when string) {
	p.until(fmt.Sprintf("the line of the companion says that something waits: %v, and not %v, %s", !is, is, when), func() bool { return p.look().accents(companionLine) > 40 == is })
}

// goalWaits: what waits in a goal is in the line of the companion and in its face, also beside a command that waits,
// and goes when nothing waits.
func (p *person) goalWaits() {
	face := func(is bool, when string) {
		p.until(fmt.Sprintf("Pip does not show %s whether something waits", when), func() bool { s := p.states(0); return s[len(s)-1] == "Needs" == is })
	}
	p.rest()
	id := p.goals(wire.GoalOpen)[0].ID
	p.saysWaits(true, "while a goal waits")
	face(true, "while a goal waits")
	p.modelPicture("companion, a goal waits")
	p.key("ctrl+b")
	p.until("the threads were not folded away", func() bool { return p.looks().NoLeft })
	p.xdo("mousemove", "23", "69")
	time.Sleep(time.Second)
	p.modelPicture("companion, a goal waits, folded")
	p.key("ctrl+b")
	p.until("the threads are not there again", func() bool { return !p.looks().NoLeft })
	p.saysWaits(true, "after the threads were folded")

	one := p.look()
	chat := p.starts("Open the till", "Open the till", plays("It is open.", call("bash", in{"command": "touch " + p.path("till") + " # RISKY"})))
	t := p.agentOf(chat.ID, "does not wait for an OK", func(t wire.Session) bool { return t.Asks != nil })
	p.until("a command that waits does not count beside the goal", func() bool { s := p.look(); return s.accents(companionLine) > 40 && s.changed(one, companionLine) > 20 })
	p.modelPicture("companion, a goal and a command wait")
	none, bank := "", "choose a bank"
	need(p.C.ChangeGoal(bg, id, wire.GoalChange{Waits: &none}))
	p.until("the goal still counts beside the command", func() bool { s := p.look(); return s.accents(companionLine) > 40 && s.changed(one, companionLine) < 5 })
	need(p.C.Answer(bg, t.ID, t.Asks.Call, true))
	p.rest()
	p.saysWaits(false, "when nothing waits any more")
	face(false, "when nothing waits any more")
	p.modelPicture("companion, nothing waits")
	need(p.C.ChangeGoal(bg, id, wire.GoalChange{Waits: &bank}))
	p.saysWaits(true, "when the goal waits again")
	p.still()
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
	text := strings.TrimSpace(strings.Repeat(long, 9))
	need(p.C.AddGoal(bg, wire.NewGoal{Want: text, Stands: strings.TrimSpace(strings.Repeat(long, 3))}))
	p.until("the window does not have what changed while it had no Swarm", func() bool {
		return p.look().changed(was, goalList.Intersect(image.Rect(0, 230, width, 340))) > 1000
	})
	p.still()
	p.inBothSizes("a long one")
	between := func(s *picture) (y int) { // the lowest line between two goals
		box := p.goalBox(s)
		for y = box.Max.Y - 20; y > box.Min.Y; y-- {
			if c := s.at(box.Min.X+15, y); c != card && s.ink(image.Rect(box.Min.X+15, y, box.Max.X-15, y+1)) == 0 && c == s.at(box.Max.X-16, y) {
				return
			}
		}
		fail("there is no line between two goals")
		return
	}
	s, y := p.look(), between(p.look())
	of := func(s *picture, y int) int {
		return s.textLines(image.Rect(goalList.Min.X+15, y+2, goalList.Max.X-70, p.goalBox(s).Max.Y-2))
	}
	if n := of(s, y); n != 4 {
		fail("a long goal and a long word on where it stands take %d lines and not two each", n)
	}
	p.click(image.Pt(moreGoal.X, y+20))
	p.until("More does not show all of a long goal", func() bool {
		s := p.look()
		return s.changed(was, goalList) > 1000 && s.textLines(p.goalBox(s).Inset(6)) > 9
	})
	p.goalsLook("all of a long one")
	p.click(image.Pt(moreGoal.X, p.goalBox(p.look()).Min.Y+36)) // less: it does not fit, so its beginning is at the top
	p.until("Less still shows all of a long goal", func() bool { s := p.look(); return s.textLines(p.goalBox(s).Inset(6)) < 13 })
	need(p.C.AddGoal(bg, wire.NewGoal{Want: "a tea for day 0", Stands: "Nobody looked for it yet."}))
	p.still()
	p.inBothSizes("three")
	for i := range 27 {
		need(p.C.AddGoal(bg, wire.NewGoal{Want: fmt.Sprint("a tea for day ", i+1), Stands: "Nobody looked for it yet."}))
	}
	p.still()
	p.inBothSizes("30 of them")
	was = p.look()
	if s := was.ink(image.Rect(middle.Min.X, 400, middle.Max.X, middle.Max.Y)); s < 100 {
		fail("the goals leave no room for the conversation")
	}
	p.xdo("mousemove", "600", "250", "click", "--repeat", "60", "--delay", "10", "5", "mousemove", fmt.Sprint(width/2), "2")
	p.shows("the last goals", goalList, was)
	s = p.goalsLook("the last of 30")
	// The last one says the same as the one above it, and is as clear: nothing goes on below it.
	low := p.goalBox(s).Max.Y - 34
	clear := func(y int) (n int) {
		s.each(image.Rect(goalList.Min.X+10, y, goalList.Max.X-70, y+20), func(i int) { n += int(apart(s.dots[i], card)) })
		return
	}
	if last, above := clear(low), clear(low-65); last*10 < above*9 || last == 0 {
		fail("the end of the goals is not clear: %d, and %d above it", last, above)
	}
	for range 6 { // wherever it stands, also in the middle of a line
		p.xdo("mousemove", "600", "250", "click", "4", "mousemove", fmt.Sprint(width/2), "2")
		p.goalsLook("between")
	}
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
			p.inBothSizes("in " + p.looks().Theme)
			p.foldsGoals(true)
			p.modelPicture("goals, folded in " + p.looks().Theme)
			p.foldsGoals(false)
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
