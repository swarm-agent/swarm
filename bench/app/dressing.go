package main

import (
	"fmt"
	"image"
	"os"
	"strings"
	"syscall"
	"time"

	"swarm/bench/services/standin"
	"swarm/wire"
)

// withCharacter is choosing what the companion looks like, in a small window of its own.
var withCharacter = []doing{
	{"first start", (*person).firstStart},
	{"first project", (*person).firstProject},
	{"a ready one", (*person).choosesCharacter},
	{"change it", (*person).altersCharacter},
	{"copy and paste", (*person).pastesCharacter},
	{"back to one of the last", (*person).goesBack},
	{"another client", (*person).otherClient},
	{"describe one", (*person).describes},
	{"after a restart", (*person).restartsCharacter},
	{"without Swarm", (*person).withoutSwarm},
	{"close the window", (*person).closes},
}

// Where things are on the page, from app/src/home/character.rs.
var (
	changeIt  = image.Pt(1066, 403) // in the settings
	stage     = image.Rect(278, 72, 608, 402)
	itsName   = image.Pt(440, 427)
	copyIt    = image.Pt(416, 489)
	pasteIt   = image.Pt(470, 489)
	itsNote   = image.Rect(278, 510, 608, 574)
	choices   = image.Rect(630, 52, 1170, height)
	metal     = image.Pt(742, 615)
	ownToBot  = image.Pt(797, 357) // while it has a shape of its own
	sureOfIt  = image.Rect(640, 375, 780, 440)
	energy    = image.Rect(710, 574, 960, 574) // at the end of the page
	describer = image.Pt(860, 720)
)

// ready is the place of one of the twelve.
func ready(n int) image.Point { return image.Pt(678+82*(n%6), 148+95*(n/6)) }

func looks(name string) string {
	return string(need(os.ReadFile("app/src/looks/" + name + ".txt")))
}

func (p *person) kept() wire.Designs { return need(p.C.Designs(bg)) }

// wears waits until Swarm has this one, and says how many are before it.
func (p *person) wears(what string, is func(d wire.Design) bool) int {
	p.until("Swarm does not have "+what, func() bool { d := p.kept(); return d.Worn != nil && is(*d.Worn) })
	return len(p.kept().Before)
}

// red waits until it is, large and at the left.
func (p *person) red(who string) {
	p.until(who+" is not on the page and at the left", func() bool {
		s := p.look()
		return s.hots(stage) > 3000 && s.blues(stage) < 1000 && s.hots(pip) > 60 && s.blues(pip) < 60
	})
}

func (p *person) blue(who string) {
	p.until(who+" is not on the page and at the left", func() bool {
		s := p.look()
		return s.blues(stage) > 3000 && s.hots(stage) < 1000 && s.blues(pip) > 60
	})
}

func (p *person) toCharacter() {
	p.goTo("settings", toSettings)
	p.fromSettings()
}

func (p *person) fromSettings() {
	p.still()
	p.click(changeIt)
	p.until("the page of the character does not open", func() bool { return p.look().hots(image.Rectangle{Min: ready(1), Max: ready(1)}.Inset(-28)) > 300 })
}

func (p *person) choosesCharacter() {
	p.toCharacter()
	p.blue("Pip")
	if p.kept().Worn != nil {
		fail("a character is kept, and nobody chose one")
	}
	p.click(ready(1))
	if n := p.wears("Ember", func(d wire.Design) bool { return d.Text == looks("ember") }); n != 0 {
		fail("%d are before the first that was chosen", n)
	}
	p.red("Ember")
	p.modelPicture("character, Ember, graphite")
}

func (p *person) altersCharacter() {
	p.click(metal)
	p.click(image.Pt(657+40*4, 445)) // the colors of Pip, right after it: both are one change
	n := p.wears("the finish and the colors", func(d wire.Design) bool {
		return strings.Contains(d.Text, "finish: metal\n") && strings.Contains(d.Text, "color: #2f7bff\n")
	})
	if n != 1 {
		fail("after two changes at once there are %d before, and not only Ember", n)
	}
	p.blue("the one with other colors")

	// A slider that is held for long is one change too, and only when it is let go.
	p.xdo("mousemove", "900", "500", "click", "--repeat", "40", "--delay", "10", "5")
	time.Sleep(300 * time.Millisecond)
	was := p.kept().Worn.Text
	args := []string{"mousemove", fmt.Sprint(energy.Min.X), fmt.Sprint(energy.Min.Y), "sleep", "0.1", "mousedown", "1"}
	for i := range 12 {
		args = append(args, "mousemove", fmt.Sprint(energy.Min.X+20*(i+1)), fmt.Sprint(energy.Min.Y), "sleep", "0.25")
	}
	p.xdo(args...)
	if p.kept().Worn.Text != was {
		fail("the slider went to Swarm before it was let go")
	}
	p.xdo("mouseup", "1")
	if n = p.wears("the energy", func(d wire.Design) bool { return d.Text != was && strings.Contains(d.Text, "energy: 1.7") }); n != 2 {
		fail("a slider that was pulled left %d before, and not 2", n)
	}

	// Its name is no part of the character. Without Enter the old one stays.
	was = p.kept().Worn.Text
	name := image.Rect(itsName.X-160, itsName.Y-12, itsName.X+160, itsName.Y+12)
	p.still2("the page")
	old := p.look()
	types := func(text string) {
		p.click(itsName)
		p.key("ctrl+a")
		p.write(text)
	}
	types("Bob")
	p.click(image.Pt(stage.Min.X+10, stage.Min.Y+10))
	p.as("the name that was not kept is still there", name, old)
	if p.called() != "Companion" {
		fail("a click elsewhere made the name %q", p.called())
	}
	left := p.look()
	types("Rudi")
	p.key("Return")
	p.until("the companion did not get its name", func() bool { return p.called() == "Rudi" })
	p.changes("the name at the left", nameLeft, left)
	mine := p.look()
	p.set(wire.CompanionName, "Zoe from elsewhere")
	p.changes("the name from another client in the field", name, mine)
	p.set(wire.CompanionName, "Rudi")
	if time.Sleep(4 * time.Second); p.kept().Worn.Text != was { // what is written is kept after three
		fail("a new name changed the character: %s", p.kept().Worn.Text)
	}
	p.modelPicture("character, changed, graphite")
}

func (p *person) pastesCharacter() {
	was := *p.kept().Worn
	p.click(copyIt)
	p.xdo("mousemove", "900", "300", "click", "--repeat", "40", "--delay", "10", "4")
	time.Sleep(300 * time.Millisecond)
	p.click(ready(1))
	p.wears("Ember", func(d wire.Design) bool { return d.Text == looks("ember") })
	p.red("Ember")
	p.click(pasteIt)
	p.wears("what was pasted", func(d wire.Design) bool { return d.Text == was.Text && d.ID == was.ID })
	p.blue("the pasted one")

	// A bad one, written into the box of a thread and copied from there.
	p.click(closePage)
	p.click(closePage)
	p.click(box)
	for _, line := range []string{"name: Bad", "body: shape", "shape:"} {
		p.write(line)
		p.key("shift+Return")
	}
	p.write("fn shape(q: vec3<f32>) -> f32 { loop { } return 1.0; }")
	p.key("ctrl+a")
	p.key("ctrl+x")
	p.toCharacter()
	p.blue("the one from before")
	quiet := p.look().ink(itsNote)
	p.click(pasteIt)
	p.until("nothing says why the bad one was not taken", func() bool { return p.look().ink(itsNote) > quiet+300 })
	p.modelPicture("character, a bad one was pasted, graphite")
	p.blue("after a bad one the one from before")
	if d := p.kept(); d.Worn.Text != was.Text {
		fail("Swarm got the bad one, or something else: %s", d.Worn.Name)
	}
}

func (p *person) goesBack() {
	// Another body for a shape: first it says that the shape goes.
	p.click(ready(6))
	p.wears("Octo", func(d wire.Design) bool { return d.Text == looks("octo") })
	p.still2("Octo")
	p.click(ownToBot)
	p.until("nothing says that the shape goes", func() bool { return p.look().accents(sureOfIt) > 60 })
	p.modelPicture("character, is the person sure, graphite")
	if time.Sleep(1500 * time.Millisecond); p.kept().Worn.Name != "Octo" || !strings.Contains(p.kept().Worn.Text, "body: shape") {
		fail("the shape went before the person was sure")
	}
	at, ok := p.look().lowestAccent(sureOfIt)
	if !ok {
		fail("the button that changes the body is not there")
	}
	p.click(at)
	p.wears("the other body", func(d wire.Design) bool {
		return d.Name == "Octo" && strings.Contains(d.Text, "body: bot\n") && !strings.Contains(d.Text, "fn shape")
	})

	// The small pictures of the last ones are in the middle, the first at the left.
	before := p.kept().Before
	if before[0].Text != looks("octo") {
		fail("the one with the shape is not the last before this one, but %s", before[0].Name)
	}
	p.xdo("mousemove", "440", "300")
	n := min(len(before), 6)
	first := 443 - (50*n-2)/2
	p.until("the last one is not among the small pictures", func() bool { return p.look().ink(image.Rect(first, 566, first+22, 602)) > 100 })
	p.click(image.Pt(first+24, 582))
	p.wears("the one with the shape again", func(d wire.Design) bool { return d.ID == before[0].ID })
}

func (p *person) otherClient() {
	need(p.C.Wear(bg, wire.Wear{Text: looks("shroom")}))
	p.red("what another client put on")
	p.key("ctrl+comma")
	p.still()
	p.click(sand)
	p.until("the theme sand was not chosen", func() bool { return p.looks().Theme == "sand" })
	p.fromSettings()
	p.red("the same in another theme")
	time.Sleep(3 * time.Second) // the small pictures of the last ones
	p.modelPicture("character, Shroom, sand")

	// One that cannot be drawn here: the one before stays, and the page says why.
	quiet := p.look().ink(itsNote)
	need(p.C.Wear(bg, wire.Wear{Text: "name: Odd\nbody: shape\nshape:\nfn shape(q: vec3<f32>) -> f32 { loop { } return 1.0; }\n"}))
	p.until("nothing says why the one of another client is not shown", func() bool { return p.look().ink(itsNote) > quiet+300 })
	p.red("the one from before")
	if p.kept().Worn.Name != "Odd" {
		fail("the window put on another one because it cannot draw this")
	}

	// In voice mode, where it is large.
	need(p.C.SetKey(bg, voice, p.good))
	p.set(wire.Hear, wire.VoiceSetting{Provider: voice})
	p.set(wire.Speak, wire.VoiceSetting{Provider: voice, Model: voiceTalk})
	p.hears(standin.Voice{Words: "how are things", Drawl: drawl})
	time.Sleep(time.Second)
	p.key("ctrl+alt+space")
	p.until("it is not itself in voice mode", func() bool { s := p.look(); return s.hots(bigPip) > 2000 && s.blues(bigPip) < 500 })
	p.modelPicture("character, voice mode, sand")
	p.key("ctrl+alt+space")
	need(p.C.SetKey(bg, voice, ""))
}

func (p *person) describes() {
	p.acts(nil, "I will.")
	p.toCharacter()
	p.xdo("mousemove", "900", "500", "click", "--repeat", "40", "--delay", "10", "5")
	time.Sleep(300 * time.Millisecond)
	p.click(describer)
	p.write("a grumpy cactus")
	p.key("Return")
	p.until("the companion did not get what the person described", func() bool {
		got := p.messages(p.companionID(), "user")
		return len(got) > 0 && strings.HasSuffix(got[len(got)-1], "a grumpy cactus")
	})
	p.until("its conversation is not open", p.companionOpen)
	p.rest()
}

func (p *person) restartsCharacter() {
	need(p.C.Wear(bg, wire.Wear{Text: looks("ember")}))
	p.until("Ember is not at the left", func() bool { s := p.look(); return s.hots(pip) > 60 && s.blues(pip) < 60 })
	time.Sleep(time.Second)
	p.closes()
	p.open()
	p.until("Ember is not there after a restart", func() bool {
		s := p.look()
		if n := s.blues(pip); n > 100 {
			fail("after a restart Pip was there first: %d dots are blue", n)
		}
		return s.hots(pip) > 60
	})
	p.until("the app does not know Swarm again", func() bool { return need(p.C.Status(bg)).Clients > 0 })
}

func (p *person) withoutSwarm() {
	p.toCharacter()
	p.red("Ember")
	was := p.look()
	need(0, syscall.Kill(p.daemon(), syscall.SIGTERM))
	p.until("the page does not say that Swarm is not there", func() bool { return p.look().ink(choices) < was.ink(choices)/4 })
	p.modelPicture("character, without Swarm, sand")
	p.red("without Swarm Ember")
	p.click(ready(4)) // nothing is there any more
	p.click(itsName)
	p.red("after clicks without Swarm Ember")
	at := image.Pt(1110, 88) // "Try again"
	p.click(at)
	p.until("the app did not start Swarm again", func() bool { _, err := p.C.Status(bg); return err == nil })
	p.until("the choices are not back", func() bool { return p.look().ink(choices) > was.ink(choices)/2 })
	if p.kept().Worn.Name != "Ember" {
		fail("Swarm wears %s after a restart", p.kept().Worn.Name)
	}
}
