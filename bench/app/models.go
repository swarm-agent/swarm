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

const narrow = 280 // from app/src/home/models.rs: a box less wide has a line for each model

// The box is centered between the panels. Its width stops at 720, as in app/src/chat.rs.
func (p *person) composer() image.Rectangle {
	w := min(p.view.Dx()-left.Dx()-right.Dx()-56, 720)
	x := left.Dx() + (p.view.Dx()-left.Dx()-right.Dx()-w)/2
	return image.Rect(x, p.view.Max.Y-112, x+w, p.view.Max.Y-20)
}

func (p *person) leadButton() image.Point {
	bar := p.composer()
	if bar.Dx() < narrow { // above the other one, which is above the microphone and Send
		return image.Pt(bar.Min.X+36, bar.Max.Y-99)
	}
	return image.Pt(bar.Min.X+36, bar.Max.Y-27)
}

// popup finds the card above the box. Its sides must line up with those of the box, and
// there is a gap between the two.
func (p *person) popup(bar image.Rectangle, s *picture) image.Rectangle {
	x, right := bar.Min.X+4, bar.Max.X-5
	is := func(y int) bool { return s.at(x, y) == card && s.at(right, y) == card }
	for y := bar.Min.Y - 5; y > 22; y-- {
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

// agentsButton is the second one. Where there is little room, each has half of it.
func (p *person) agentsButton() image.Point {
	bar := p.composer()
	if bar.Dx() < narrow {
		return image.Pt(bar.Min.X+36, bar.Max.Y-65)
	}
	if bar.Dx() < 500 {
		return image.Pt(bar.Min.X+125, p.leadButton().Y)
	}
	return image.Pt(bar.Min.X+355, p.leadButton().Y)
}

const picked = 0x37383b // behind the chosen model, and the button whose list is open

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

// otherModels clicks the button for agents while the list of the first one is open.
func (p *person) otherModels(bar image.Rectangle) {
	p.click(p.agentsButton())
	lit := func(s *picture, at image.Point) bool {
		return s.back(image.Rect(at.X-20, at.Y-14, at.X+20, at.Y+14)) == picked
	}
	p.until("a click on the other button did not open its list", func() bool {
		s := p.look()
		return lit(s, p.agentsButton()) && !lit(s, p.leadButton()) && !p.popup(bar, s).Empty()
	})
}

// notReady takes the key away from the provider of the model for agents. Its button says so, and
// its list is the way out.
func (p *person) notReady(bar image.Rectangle) {
	at := p.agentsButton()
	reds := func() int { return p.look().reds(image.Rect(at.X-40, at.Y-14, at.X+40, at.Y+14)) }
	need(p.C.SetKey(bg, service, ""))
	p.openModels(bar, p.leadButton()) // looks at the providers again
	p.key("Escape")
	p.shutModels(bar)
	p.until("the button does not say that its model is not ready", func() bool { return reds() > 40 })
	p.modelPicture("composer not ready")
	p.openModels(bar, at)
	p.modelPicture("composer not ready, the list")
	p.takeModel(bar, scriptWords)
	p.until("the button still says that its model is not ready", func() bool { return reds() == 0 })
	need(p.C.SetKey(bg, service, p.good))
}

func (p *person) shutModels(bar image.Rectangle) {
	p.until("the list did not close", func() bool { return p.popup(bar, p.look()).Empty() })
}

// takeModel clicks the first search result, and does something before the click if it is
// given. The first result has a full-width highlight.
func (p *person) takeModel(bar image.Rectangle, words string, before ...func()) {
	p.write(words)
	p.until("the list does not come to rest", func() bool { // it gets shorter while this is written
		was := p.look()
		time.Sleep(200 * time.Millisecond)
		return p.look().changed(was, p.popup(bar, was)) < 100
	})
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

// narrowBar looks whether both models can be read and clicked in a small window between both sides.
func (p *person) narrowBar() {
	p.tile(760)
	p.modelPicture("composer at 760 wide")
	for _, b := range []struct {
		name string
		at   image.Point
	}{{"the thread", p.leadButton()}, {"agents", p.agentsButton()}} {
		s, first, last := p.look(), 0, 0
		for x := b.at.X - 26; x < p.composer().Max.X-24; x++ {
			if s.ink(image.Rect(x, b.at.Y-9, x+1, b.at.Y+9)) > 0 {
				if last = x; first == 0 {
					first = x
				}
			}
		}
		if last-first < 80 { // "…" and the arrow are 25
			fail("the model of %s has only %d dots of the bar at 760 wide", b.name, last-first)
		}
		p.click(b.at)
		p.until("the button for the model of "+b.name+" does not open its list at 760 wide", func() bool {
			return p.look().back(image.Rect(b.at.X-20, b.at.Y-14, b.at.X+20, b.at.Y+14)) == picked
		})
		p.still()
		p.modelPicture("composer at 760 wide, the list for " + b.name)
		p.key("Escape")
		p.until("the list did not close at 760 wide", func() bool {
			return p.look().back(image.Rect(b.at.X-20, b.at.Y-14, b.at.X+20, b.at.Y+14)) != picked
		})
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
	p.write("These words need more than the one line that there is in a narrow window, and also more than two")
	if h := high(); h < one+40 || (h-one)%20 != 0 {
		fail("the box is %d higher with three lines or more, of 20 each", h-one)
	}
	p.key("ctrl+a")
	p.key("BackSpace")
	if h := high(); h != one {
		fail("the box is %d higher after its text is gone", h-one)
	}
	p.resize(width, height)
}

// composerModels uses the bar before a thread starts and after it has replied. It also
// checks the two dismissal paths with an unsent draft, and the popup in four sizes.
func (p *person) composerModels() {
	p.key("ctrl+n")
	p.set("tasks", wire.Agent{})
	bar := p.composer()
	p.openModels(bar, p.leadButton())
	p.takeModel(bar, scriptWords)
	p.until("the new-thread model did not become the default", func() bool { return p.modelSetting("orchestrator").Model == scriptModel })
	chat := p.say("A thread with a model of its own")
	if chat.Model != scriptModel {
		fail("the new thread got %s", chat.Model)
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

	p.openModels(bar, p.agentsButton())
	p.takeModel(bar, scriptWords)
	p.until("the default for agents did not change", func() bool { return p.modelSetting("tasks").Model == scriptModel })
	if p.sessionModel(chat.ID).Model != flashModel || p.modelSetting("orchestrator").Model != flashModel {
		fail("changing agents changed the thread or its default")
	}
	p.still()
	p.openModels(bar, p.leadButton())
	p.takeModel(bar, scriptWords)
	p.until("the thread was not changed back to the script", func() bool { return p.sessionModel(chat.ID).Model == scriptModel })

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
	p.narrowBar()
	p.resize(width, height)
	p.write(" and its keys") // no click back into the box
	p.key("Return")
	p.until("the draft and what was typed after closing the list did not arrive", func() bool {
		got := p.messages(chat.ID, "user")
		return len(got) == 2 && got[1] == "Keep this draft and its keys" && need(p.C.Status(bg)).Running == 0
	})
}
