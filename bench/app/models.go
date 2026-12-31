package main

import (
	"fmt"
	"image"
	"time"

	"swarm/wire"
)

const (
	flashWords  = "flash 1214 v4.1"
	flashModel  = service + "/deepseek/deepseek-v4.1-flash-1214"
	scriptWords = "Scripted text"
	scriptModel = "script/tokens=20"
	card        = 0x232427 // the Graphite color of both the composer and its popup
)

const narrow = 360 // from app/src/home/models.rs: in a box less wide the model has a line of its own

// The box is centered between the panels. Its width stops at 720, as in app/src/chat.rs.
func (p *person) composer() image.Rectangle {
	l, r := panels(p.view.Dx())
	w := min(p.view.Dx()-l-r-56, 720)
	x := l + (p.view.Dx()-l-r-w)/2
	high := 92
	if w < narrow {
		high += 36 // the line for the model
	}
	return image.Rect(x, p.view.Max.Y-20-high, x+w, p.view.Max.Y-20)
}

// panels is how much the threads and the agents take of a window so wide. Where the middle would be less than 420 wide the
// agents fold by themselves, and then the threads, as in app/src/home/sides.rs.
func panels(wide int) (threads, agents int) {
	threads, agents = left.Dx(), right.Dx()
	if wide-threads-agents < 420 {
		agents = strip
	}
	if wide-threads-agents < 420 {
		threads = strip
	}
	return
}

func (p *person) leadButton() image.Point {
	bar := p.composer()
	if bar.Dx() < narrow { // above the microphone and Send
		return image.Pt(bar.Min.X+36, bar.Max.Y-65)
	}
	return image.Pt(bar.Min.X+36, bar.Max.Y-27)
}

// popup finds the card above the box. Its sides must line up with those of the box, and
// there is a gap between the two.
func (p *person) popup(bar image.Rectangle, s *picture) image.Rectangle {
	x, right := bar.Min.X+4, bar.Max.X-5
	is := func(y int) bool { return s.at(x, y) == card && s.at(right, y) == card }
	for y := bar.Min.Y - 5; y > max(22, bar.Min.Y-40); y-- { // further up are the cards of the first start
		if !is(y) || !is(y-22) {
			continue
		}
		bottom := y
		for is(y) && y > 0 {
			y--
		}
		return image.Rect(bar.Min.X, y, bar.Max.X, bottom)
	}
	return image.Rectangle{}
}

func (p *person) openModels(bar image.Rectangle, at image.Point) {
	p.click(at)
	p.until("the list did not open right above the composer, at its full width", func() bool { return !p.popup(bar, p.look()).Empty() })
}

// whose are the two places at the top of the open list, where the model of the thread and that
// of agents stand. In a narrow box they are one below the other.
func (p *person) whose(bar image.Rectangle) (lead, agents image.Rectangle) {
	list := p.popup(bar, p.look())
	lead = image.Rect(list.Min.X+14, list.Min.Y+14, list.Min.X+list.Dx()/2-6, list.Min.Y+56)
	if bar.Dx() < narrow {
		lead.Max.X = list.Max.X - 14
		return lead, lead.Add(image.Pt(0, 57))
	}
	return lead, lead.Add(image.Pt(list.Dx()/2-8, 0))
}

func center(r image.Rectangle) image.Point { return r.Min.Add(r.Size().Div(2)) }

// showsWhose waits until the open list is that for agents, or that for the thread.
func (p *person) showsWhose(bar image.Rectangle, agents bool) {
	p.until("the list does not show whose model it changes", func() bool {
		if p.popup(bar, p.look()).Empty() {
			return false
		}
		one, two := p.whose(bar)
		s := p.look()
		return (s.back(one) == picked) == !agents && (s.back(two) == picked) == agents && s.ink(one) > 60 && s.ink(two) > 60
	})
}

// openAgents takes one click more than the list for the thread.
func (p *person) openAgents(bar image.Rectangle) {
	p.openModels(bar, p.leadButton())
	p.showsWhose(bar, false)
	p.otherModels(bar)
}

const picked = 0x37383b // behind the chosen model, whose model it is, and the button whose list is open

// showsChosen looks for the chosen model in the open list: a line in its color, with a tick.
func (p *person) showsChosen(bar image.Rectangle) {
	p.until("the chosen model is out of sight in the open list", func() bool {
		s := p.look()
		list := p.popup(bar, s)
		for y := list.Min.Y + 50; y < list.Max.Y-20; y++ {
			x, r := list.Min.X+17, list.Max.X-18
			if apart(s.at(x, y), picked) < 2 && apart(s.at(r, y), picked) < 2 && apart(s.at(x, y+15), picked) < 2 &&
				s.accents(image.Rect(r-22, y, r+4, y+20)) > 5 {
				return true
			}
		}
		return false
	})
}

// otherModels clicks the model for agents in the list for the thread.
func (p *person) otherModels(bar image.Rectangle) {
	_, agents := p.whose(bar)
	p.click(center(agents))
	p.showsWhose(bar, true)
}

// notReady takes the key away from the provider of the model for agents. The bar says so, and so
// does the list, which is the way out.
func (p *person) notReady(bar image.Rectangle) {
	line := image.Rect(bar.Min.X+10, bar.Max.Y-41, bar.Max.X-10, bar.Max.Y-13)
	reds := func() int { return p.look().reds(line) }
	if reds() > 0 {
		fail("the bar warns while every model is ready")
	}
	need(p.C.SetKey(bg, service, ""))
	p.openModels(bar, p.leadButton()) // looks at the providers again
	p.key("Escape")
	p.shutModels(bar)
	p.until("the bar does not say that the model for agents is not ready", func() bool { return reds() > 40 })
	p.still()
	p.modelPicture("composer not ready")
	s, at := p.look(), line.Min
	for s.reds(image.Rect(line.Min.X, line.Min.Y, at.X, line.Max.Y)) < 20 {
		at.X++
	}
	p.openModels(bar, image.Pt(at.X, p.leadButton().Y)) // goes right to the agents
	p.showsWhose(bar, true)
	p.still()
	p.modelPicture("composer not ready, the list")
	if lead, agents := p.whose(bar); p.look().reds(agents) < 20 || p.look().reds(lead) > 0 {
		fail("the list does not show which model is not ready")
	}
	p.takeModel(bar, scriptWords)
	p.until("the bar still says that a model is not ready", func() bool { return reds() == 0 })
	need(p.C.SetKey(bg, service, p.good))
}

func (p *person) shutModels(bar image.Rectangle) {
	p.until("the list did not close", func() bool { return p.popup(bar, p.look()).Empty() })
}

// takeModel clicks the first search result, and does something before the click if it is
// given. The first result has a full-width highlight.
func (p *person) takeModel(bar image.Rectangle, words string, before ...func()) {
	rests := func() (full *picture) {
		p.until("the list does not come to rest", func() bool {
			full = p.look()
			time.Sleep(200 * time.Millisecond)
			return p.look().changed(full, p.popup(bar, full)) < 100
		})
		return
	}
	full := rests() // behind it an agent can be writing
	p.write(words)
	// An app that is held up does not move either: then this would be the list from before the search.
	p.until("the list does not show the search for "+words, func() bool { return p.look().changed(full, p.popup(bar, full)) >= 100 })
	rests() // it gets shorter while this is written
	var at image.Point
	p.until("there is no highlighted search result for "+words, func() bool {
		s := p.look()
		list := p.popup(bar, s)
		for y := list.Max.Y - 3; y > list.Min.Y+50; y-- {
			x, r := list.Min.X+17, list.Max.X-18
			c := s.at(x, y)
			if s.at(r, y) == c && s.at(x, y-15) == c && (apart(c, 0x333437) < 4 || apart(c, 0x37383b) < 4) {
				at = image.Pt(x+28, y-10)
				return true
			}
		}
		return false
	})
	if p.look().ink(image.Rect(at.X-20, at.Y-18, at.X+150, at.Y+6)) < 60 {
		fail("the name of the model for %q cannot be read", words)
	}
	for _, do := range before {
		do()
	}
	p.click(at)
	p.shutModels(bar)
}

// narrowBar looks whether the model can be read and clicked in a small window, so wide,
// and that of the agents in its list.
func (p *person) narrowBar(wide int) {
	p.tile(wide)
	p.modelPicture(fmt.Sprintf("composer at %d wide", wide))
	bar, at := p.composer(), p.leadButton()
	button := image.Rect(at.X-20, at.Y-14, at.X+20, at.Y+14)
	p.readable("the model of the thread", image.Rect(at.X-26, at.Y-9, bar.Max.X-24, at.Y+9))
	p.click(at)
	p.until(fmt.Sprintf("the button does not open its list at %d wide", wide), func() bool { return p.look().back(button) == picked })
	p.showsWhose(bar, false)
	p.still()
	p.modelPicture(fmt.Sprintf("composer at %d wide, the list for the thread", wide))
	lead, agents := p.whose(bar)
	for name, r := range map[string]image.Rectangle{"the model of the thread in the list": lead, "the model of agents in the list": agents} {
		p.readable(name, image.Rect(r.Min.X, r.Max.Y-21, r.Max.X, r.Max.Y-2))
	}
	p.otherModels(bar)
	p.still()
	p.modelPicture(fmt.Sprintf("composer at %d wide, the list for agents", wide))
	if p.look().back(button) != picked {
		fail("the button does not show that its list is open, for agents")
	}
	p.click(at) // closes it, also from there
	p.shutModels(bar)
	p.until(fmt.Sprintf("the button is still lit at %d wide", wide), func() bool { return p.look().back(button) != picked })
}

// readable looks how wide the words in a line are.
func (p *person) readable(name string, line image.Rectangle) {
	s, first, last := p.look(), 0, 0
	for x := line.Min.X; x < line.Max.X; x++ {
		if s.ink(image.Rect(x, line.Min.Y, x+1, line.Max.Y)) > 0 {
			if last = x; first == 0 {
				first = x
			}
		}
	}
	if last-first < 80 { // "…" and the arrow are 25
		fail("%s has only %d dots at %d wide", name, last-first, p.view.Dx())
	}
}

func (p *person) modelSetting(key string) (a wire.Agent) {
	p.setting(key, &a)
	return
}

func (p *person) sessionModel(id string) wire.Agent {
	for _, s := range p.sessions() {
		if s.ID == id {
			return wire.Agent{Model: s.Model, Effort: s.Effort}
		}
	}
	fail("no session %s", id)
	return wire.Agent{}
}

func (p *person) modelPicture(name string) {
	if p.all != "" {
		p.keep(p.all, name)
	}
}

func (p *person) agentModel() {
	t := p.agentOf(p.thread, "has not finished", func(t wire.Session) bool { return t.Status == wire.Idle })
	tasks, lead := p.modelSetting("tasks"), p.modelSetting("orchestrator")
	p.click(agent)
	bar := p.composer()
	p.openModels(bar, p.leadButton())
	p.modelPicture("model of one agent")
	p.takeModel(bar, scriptWords)
	p.until("the agent kept its old model", func() bool { return p.sessionModel(t.ID).Model == scriptModel })
	if p.modelSetting("tasks") != tasks || p.modelSetting("orchestrator") != lead {
		fail("changing one agent also changed the settings")
	}
}

// workingModel changes the open agent while it writes, which goes on with that.
func (p *person) workingModel(chat string) {
	bar := p.composer()
	p.openModels(bar, p.leadButton())
	p.takeModel(bar, scriptWords)
	t := p.agentOf(chat, "kept its old model", func(t wire.Session) bool { return t.Model == scriptModel })
	if t.Status != wire.Running {
		fail("the agent is %s after its model was changed", t.Status)
	}
}

// refusesModel takes a model whose provider loses its key while the list is open.
func (p *person) refusesModel(chat string, bar image.Rectangle) {
	was, lead := p.sessionModel(chat), p.modelSetting("orchestrator")
	above := image.Rect(bar.Min.X, bar.Min.Y-60, bar.Max.X, bar.Min.Y)
	button := image.Rect(bar.Min.X+10, bar.Max.Y-44, bar.Min.X+240, bar.Max.Y-10)
	p.still()
	before := p.look()
	p.openModels(bar, p.leadButton())
	p.takeModel(bar, flashWords, func() { need(p.C.SetKey(bg, service, "")) })
	p.until("the window does not say why the model was not changed", func() bool { return p.look().reds(above) > 60 })
	p.modelPicture("composer after a refusal")
	if p.sessionModel(chat) != was || p.modelSetting("orchestrator") != lead {
		fail("a refused model changed the thread to %v and the default to %v", p.sessionModel(chat), p.modelSetting("orchestrator"))
	}
	p.as("the button does not show the old model after the refusal", button, before)
	need(p.C.SetKey(bg, service, p.good))
	p.openModels(bar, p.leadButton()) // looks at the providers again
	p.takeModel(bar, scriptWords)
	p.until("the reason is still there after a model was taken", func() bool { return p.look().reds(above) == 0 })
}

// boxGrows looks how high the box is: as high as one line while it is empty, also where its hint
// just fits, and higher with more text.
func (p *person) boxGrows() {
	high := func() (n int) {
		p.still()
		s, at := p.look(), p.leadButton()
		for x := p.composer().Min.X + 4; s.at(x, at.Y-n) == card; n++ {
		}
		return
	}
	one := high()
	p.resize(900, height)
	if h := high(); h != one {
		fail("the empty box is %d higher at 900 wide", h-one)
	}
	p.modelPicture("composer empty at 900 wide")
	p.write("These words need more than the one line that there is in a narrow window, and also more than two, now that the agents fold away by themselves there and leave more room for the box to write in")
	// Before the words are drawn nothing moves either.
	p.until("the box does not grow with its text", func() bool { return high() > one })
	if h := high(); h < one+40 || (h-one)%20 != 0 {
		fail("the box is %d higher with three lines or more, of 20 each", h-one)
	}
	p.key("ctrl+a")
	p.key("BackSpace")
	p.until("the box stays higher after its text is gone", func() bool { return high() == one })
	p.resize(width, height)
}

// composerModels uses the bar before anything is said in a thread and after it has replied. It also
// checks the two dismissal paths with an unsent draft, and the popup in four sizes.
func (p *person) composerModels() {
	first := p.fresh()
	p.set("tasks", wire.Agent{})
	bar := p.composer()
	p.openModels(bar, p.leadButton())
	p.takeModel(bar, scriptWords)
	p.until("the model of a thread in which nothing was said is not its own and the default", func() bool {
		return p.sessionModel(first.ID).Model == scriptModel && p.modelSetting("orchestrator").Model == scriptModel
	})
	chat := p.say("A thread with a model of its own")
	if chat.Model != scriptModel {
		fail("the next thread got %s", chat.Model)
	}
	p.still()
	p.openModels(bar, p.leadButton())
	p.takeModel(bar, flashWords)
	p.until("both the current thread and the default did not change", func() bool {
		a := p.sessionModel(chat.ID)
		return a.Model == flashModel && p.modelSetting("orchestrator") == a
	})
	if p.modelSetting("tasks").Model != "" {
		fail("the default for agents changed with the thread")
	}
	p.still()
	p.openModels(bar, p.leadButton())
	p.showsChosen(bar)
	p.modelPicture("composer thinking levels")
	list := p.popup(bar, p.look())
	p.click(image.Pt(list.Min.X+95, list.Max.Y-16)) // Default, the first thinking choice
	p.until("the thinking level did not change in the live thread and the default", func() bool {
		a := p.sessionModel(chat.ID)
		return a.Model == flashModel && a.Effort == "" && p.modelSetting("orchestrator") == a
	})
	if p.popup(bar, p.look()).Empty() {
		fail("choosing a thinking level closed the list")
	}
	p.key("Escape")
	p.shutModels(bar)

	p.openAgents(bar)
	p.takeModel(bar, scriptWords)
	p.until("the default for agents did not change", func() bool { return p.modelSetting("tasks").Model == scriptModel })
	if p.sessionModel(chat.ID).Model != flashModel || p.modelSetting("orchestrator").Model != flashModel {
		fail("changing agents changed the thread or its default")
	}
	p.still()
	p.openModels(bar, p.leadButton())
	p.takeModel(bar, scriptWords)
	// The default comes after the thread, in a request of its own.
	p.until("the thread and the default were not changed back to the script", func() bool {
		return p.sessionModel(chat.ID).Model == scriptModel && p.modelSetting("orchestrator").Model == scriptModel
	})

	p.refusesModel(chat.ID, bar)

	p.boxGrows()
	p.write("Keep this draft")
	p.set("tasks", wire.Agent{Model: flashModel}) // far down in a long list
	for _, size := range []image.Point{{width, height}, {900, height}, {900, 700}, {screenWidth, screenHeight}} {
		w, h := size.X, size.Y
		if w != width {
			p.resize(w, h)
		}
		bar = p.composer()
		p.still()
		was := p.look()
		p.openModels(bar, p.leadButton())
		list := p.popup(bar, p.look())
		if list.Min.Y <= 0 || list.Dy() < 300 {
			fail("the long list does not fit above the bar at %dx%d: %v", w, h, list)
		}
		p.showsChosen(bar)
		p.modelPicture(fmt.Sprintf("composer models at %dx%d", w, h))
		p.otherModels(bar)
		p.showsChosen(bar)
		p.modelPicture(fmt.Sprintf("composer models of agents at %dx%d", w, h))
		list = p.popup(bar, p.look())
		if w == 900 {
			p.click(image.Pt(bar.Min.X+30, list.Min.Y-20)) // outside, in the thread
		} else {
			p.key("Escape")
		}
		p.shutModels(bar)
		p.as("the thread or its draft moved under the model list", p.view, was)
		if h == 700 {
			p.notReady(bar)
			p.set("tasks", wire.Agent{Model: flashModel})
			p.openModels(bar, p.leadButton()) // the key is there again
			p.key("Escape")
			p.shutModels(bar)
		}
	}
	p.narrowBar(760)
	p.narrowBar(500) // there the model has a line of its own
	p.resize(width, height)
	p.write(" and its keys") // no click back into the box
	p.key("Return")
	p.until("the draft and what was typed after closing the list did not arrive", func() bool {
		got := p.messages(chat.ID, "user")
		return len(got) == 2 && got[1] == "Keep this draft and its keys" && need(p.C.Status(bg)).Running == 0
	})
}
