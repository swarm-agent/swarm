package main

import (
	"fmt"
	"image"
	"net/url"
	"slices"
	"strings"
	"time"

	. "swarm/bench/kit"
	"swarm/bench/services/standin"
	"swarm/client"
	"swarm/internal/provider"
	"swarm/internal/provider/script"
	"swarm/wire"
)

// withCompanion is only what has to do with the companion.
var withCompanion = []doing{
	{"first start", (*person).firstStart},
	{"first project", (*person).firstProject},
	{"new thread", (*person).newThread},
	{"marks stay with their words", (*person).marksStay},
	{"command waits for an OK", (*person).asks},
	{"the companion", (*person).companion},
	{"what the companion is called", (*person).callsIt},
	{"the companion has it done", (*person).wholePath},
	{"goals", (*person).keepsGoals},
	{"a thread of a goal is taken over", (*person).takesOver},
	{"a goal waits", (*person).goalWaits},
	{"many goals", (*person).manyGoals},
	{"why the companion failed", (*person).keepsReason},
	{"the companion changes its character", (*person).changesCharacter},
	{"a key from any program", (*person).fromAnywhere},
	{"talk with the companion", (*person).talksToCompanion},
	{"the companion in a light theme", (*person).lightCompanion},
	{"its name in all themes", (*person).calledInAll},
	{"where the light of the companion ends", (*person).lightEnds},
	{"close the window", (*person).closes},
}

// Where it is at the left: its row, Pip in it, and its line.
var (
	companionRow  = image.Rect(9, 53, 241, 104)
	pip           = image.Rect(14, 56, 60, 101)
	companionLine = image.Rect(66, 78, 240, 101)
	bigPip        = image.Rect(left.Max.X+200, 60, right.Min.X-200, 400) // in voice mode
)

// blues is how many dots are as blue as Pip, who has light and shadow.
func (p *picture) blues(in image.Rectangle) (n int) {
	p.each(in, func(i int) {
		if c := p.dots[i]; int(c&255) > int(c>>16&255)+90 {
			n++
		}
	})
	return
}

func (p *person) companionID() string { return need(p.C.Companion(bg)).Session.ID }

// companionOpen says whether its conversation is in sight, by the light behind its row.
func (p *person) companionOpen() bool {
	s := p.look()
	return apart(s.at(companionRow.Max.X-6, 60), s.at(3, 60)) > 15
}

// asksCompanion writes to it and waits for the answer.
func (p *person) asksCompanion(text, answer string) {
	id := p.companionID()
	p.write(text)
	p.key("Return")
	p.until("the companion did not get "+text+" or did not answer", func() bool {
		got, said := p.messages(id, "user"), p.messages(id, "assistant")
		return len(got) > 0 && got[len(got)-1] == text && len(said) > 0 && said[len(said)-1] == answer && need(p.C.Session(bg, id)).Status == wire.Idle
	})
}

// companion is its line, its conversation, and a thread that it began.
func (p *person) companion() {
	id := p.companionID()
	p.until("Pip is not beside the line of the companion", func() bool { return p.look().blues(pip) > 100 })
	if p.look().ink(companionLine) < 40 {
		fail("the companion has no line")
	}
	threads := len(p.sessions())
	p.click(center(companionRow))
	p.until("a click did not open the companion", p.companionOpen)
	p.until("Pip is not there before anything was said", func() bool { return p.look().blues(middle) > 1000 })
	p.modelPicture("companion, nothing said yet")
	p.set("orchestrator", plays("All is quiet."))
	was := p.look()
	p.asksCompanion("How are things?", "All is quiet.")
	p.shows("the answer of the companion", middle, was)
	p.still()
	p.modelPicture("companion, its conversation")
	if n := len(p.sessions()); n != threads {
		fail("%d threads are in the list, and with the companion %d", threads, n)
	}

	// Its line follows what goes on.
	s := p.look()
	if s.face() > 0 {
		fail("a thread of the person has the mark of the companion")
	}
	p.set("orchestrator", thinks(2500*time.Millisecond))
	me := client.AsCompanion{C: p.C}
	// What the person began by themselves is none of its threads.
	own := need(p.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "Tea of the year"})).ID
	need(p.C.Send(bg, own, "tea-of-the-year", "Find a tea for this year."))
	p.until("the thread of the person does not work", func() bool { return need(p.C.Status(bg)).Running == 1 })
	time.Sleep(time.Second)
	if n := p.look().changed(s, companionLine); need(p.C.Session(bg, own)).Status == wire.Running && n > 40 {
		fail("the line of the companion says something else while a thread of the person works: %d dots", n)
	}
	p.until("the thread of the person did not end", func() bool { return need(p.C.Status(bg)).Running == 0 })
	time.Sleep(5 * time.Second) // for a moment it says that all is done
	s = p.look()
	t := need(me.Start(bg, wire.NewThread{Title: "Tea of the month", Text: "Find a tea for this month."}))
	p.until("the line of the companion does not say that something works", func() bool { return p.look().changed(s, companionLine) > 40 })
	p.modelPicture("companion, something works")
	was = p.look()
	need(p.C.Send(bg, id, "how-is-it-going", "How is it going?"))
	p.until("the line of the companion does not say that it thinks while a thread works", func() bool { return p.look().changed(was, companionLine) > 40 })
	p.modelPicture("companion, it thinks and something works")
	p.until("the thread of the companion has no mark", func() bool { return p.look().face() > 0 })
	time.Sleep(500 * time.Millisecond)
	Number("Pip works, % of a core", p.uses(1500*time.Millisecond), 0)
	p.until("the thread of the companion did not end", func() bool { return need(p.C.Session(bg, t.ID)).Status == wire.Idle })
	p.still() // the threads move when one has ended, and a click has to meet the right one
	p.modelPicture("companion, all is done")

	// What it wrote there is not like the words of the person.
	p.click(image.Pt(120, p.look().face()))
	p.until("the thread of the companion is not open", func() bool { return !p.companionOpen() })
	theirs := image.Rect(middle.Min.X, middle.Min.Y, middle.Max.X, 150)
	p.until("the message of the companion does not have its name", func() bool { return p.look().accents(theirs) > 60 })
	p.still()
	p.write("Green tea, please.")
	p.key("Return")
	p.until("the thread of the companion did not hear the person", func() bool { return len(p.messages(t.ID, "user")) == 1 && need(p.C.Status(bg)).Running == 0 })
	p.still()
	p.modelPicture("a thread of the companion")
	if got := p.messages(t.ID, wire.Companion); !slices.Equal(got, []string{"Find a tea for this month."}) {
		fail("the companion wrote %q", got)
	}

	// Folded away it is still there.
	p.key("ctrl+b")
	p.until("the threads were not folded away", func() bool {
		return p.looks().NoLeft && !p.companionOpen() && p.look().blues(image.Rect(48, 48, 250, 104)) == 0
	})
	small := image.Rect(5, 48, 41, 90)
	p.until("Pip is not there while the threads are folded", func() bool { return p.look().blues(small) > 60 })
	p.modelPicture("companion, folded")
	p.click(center(small))
	p.key("ctrl+b")
	p.until("the threads are not there again", func() bool { return !p.looks().NoLeft })
	p.until("a click on Pip did not open the companion", p.companionOpen)

	// Idle it stands there and moves a little, and after a stop it sleeps and does not.
	time.Sleep(7 * time.Second)
	Number("Pip is idle, % of a core", p.uses(5*time.Second), 0)
	need(p.C.Stop(bg, id))
	time.Sleep(4 * time.Second)
	Number("Pip is asleep, % of a core", p.uses(5*time.Second), 0)
	p.modelPicture("companion, asleep")
	p.set("orchestrator", plays("All is quiet."))
	p.asksCompanion("Are you there?", "All is quiet.")
}

// acts lets the companion do and say something for each message that it gets from now on.
func (p *person) acts(does [][][]provider.Call, says ...string) { p.actsAfter(1200, does, says...) }

// actsAfter has it think for so many milliseconds before it says something.
func (p *person) actsAfter(wait int, does [][][]provider.Call, says ...string) {
	id, v := p.companionID(), url.Values{"wait": {fmt.Sprint(wait)}}
	for _, m := range need(p.C.Messages(bg, id, 0, 1000)) {
		if m.Role == "user" || m.Role == wire.Update {
			v.Add("do", "")
			v.Add("say", "")
		}
	}
	for _, d := range does {
		v.Add("do", script.Calls(d...))
	}
	v.Add("do", "")
	v["say"] = append(v["say"], says...)
	need(p.C.SetModel(bg, id, wire.Agent{Model: "script/" + v.Encode()}))
}

// states are those that Pip had, after so many before.
func (p *person) states(after int) (list []string) {
	for l := range strings.SplitSeq(p.log("app.log"), "\n") {
		if s, ok := strings.CutPrefix(l, "companion "); ok {
			list = append(list, s)
		}
	}
	return list[min(after, len(list)):]
}

// wholePath is what the companion is for: the person says what they want, it has that done in a thread, looks at what
// comes back, and says so. What does not matter nobody sees.
func (p *person) wholePath() {
	id := p.companionID()
	if !p.companionOpen() {
		p.click(center(companionRow))
	}
	p.until("a click did not open the companion", p.companionOpen)
	p.until("something still works", func() bool { return need(p.C.Status(bg)).Running == 0 })
	time.Sleep(3 * time.Second) // what was there before is told, if there is something
	p.until("the companion does not rest", func() bool { return need(p.C.Status(bg)).Running == 0 })
	p.set("orchestrator", thinks(2500*time.Millisecond))
	begins := func(title string) [][][]provider.Call {
		return [][][]provider.Call{{{call("start_thread", in{"title": title, "text": "Find a good one."})}}}
	}
	says := func(text string) func() bool {
		return func() bool {
			all := need(p.C.Messages(bg, id, 0, 1000))
			return all[len(all)-1].Text == text && need(p.C.Status(bg)).Running == 0
		}
	}
	const done = "The tea for winter is found: a smoky one."
	p.acts(begins("Winter tea"), "I have somebody look for it.", done)
	before := len(p.states(0))
	p.write("I want a tea for winter")
	p.key("Return")
	p.until("the companion did not begin a thread", func() bool { return slices.Contains(p.messages(id, "assistant"), "I have somebody look for it.") })
	p.modelPicture("companion, has it done")
	p.until("the companion was not woken, or did not say what came of it", says(done))
	p.until("Pip does not rest", func() bool { s := p.states(before); return len(s) > 0 && s[len(s)-1] == "Idle" })
	p.still()
	p.modelPicture("companion, says what came of it")
	at := 0
	got := p.states(before)
	for _, s := range got {
		if at < 3 && s == []string{"Thinking", "Working", "Idle"}[at] {
			at++
		}
	}
	if at < 3 || slices.Contains(got, "Trouble") {
		fail("Pip was %v, not thinking, then working, then idle", got)
	}
	if n := need(p.C.Session(bg, id)).News; n != p.count(id) {
		fail("the last message is not for the person: news %d of %d", n, p.count(id))
	}

	// Nothing to report: only the list at the left has something new.
	me := client.AsCompanion{C: p.C}
	p.acts(nil, "Nothing to report.")
	was := p.look()
	n := p.count(id)
	need(me.Start(bg, wire.NewThread{Title: "Summer tea", Text: "Find a good one."}))
	p.until("the companion was not woken, or has something to report", func() bool { return p.count(id) > n && says("Nothing to report.")() })
	p.still()
	p.modelPicture("companion, nothing to report")
	p.as("what does not matter is in the conversation", middle, was)

	// Out of sight what it says has a mark, and that goes with a look.
	mark := image.Rect(companionRow.Max.X-24, 60, companionRow.Max.X-2, 76)
	p.key("ctrl+n")
	p.still()
	if p.look().accents(mark) > 0 {
		fail("the companion has the mark for something new, and had nothing to report")
	}
	p.acts(nil, "The spring tea is found.")
	need(me.Start(bg, wire.NewThread{Title: "Spring tea", Text: "Find a good one."}))
	p.until("there is no mark for what the companion said", func() bool { return p.look().accents(mark) > 20 })
	p.modelPicture("companion, has something for the person")
	p.click(center(companionRow))
	p.until("the mark stays after a look", func() bool { return p.companionOpen() && p.look().accents(mark) == 0 })
	p.until("something still works", func() bool { return need(p.C.Status(bg)).Running == 0 })

	// Held back, it says so there.
	p.still()
	was = p.look()
	why := image.Rect(middle.Min.X, middle.Max.Y-40, middle.Max.X, middle.Max.Y+8)
	p.set("automations", in{"paused": true})
	need(me.Start(bg, wire.NewThread{Title: "Autumn tea", Text: "Find a good one."}))
	p.until("nothing says that the companion is held back", func() bool {
		return need(p.C.Companion(bg)).Held != "" && p.look().changed(was, why) > 200
	})
	p.still()
	p.modelPicture("companion, held back")
	n = p.count(id)
	p.set("automations", in{"paused": false})
	p.until("the companion does not hear of it after the pause", func() bool { return p.count(id) > n && need(p.C.Status(bg)).Running == 0 })
	need(p.C.SetModel(bg, id, wire.Agent{})) // that of the setting again
}

// face is the line of the first thread that has the mark of the companion, or 0.
func (p *picture) face() int {
	at, _ := p.faceIn(image.Rect(12, companionRow.Max.Y, 30, height-180))
	return at.Y
}

// faceIn finds the first mark of the companion. That is a frame 15 wide, in its tag before its name: its sides are
// of one color for some dots, and beside them is what is behind it.
func (p *picture) faceIn(in image.Rectangle) (image.Point, bool) {
	for y := in.Min.Y; y < in.Max.Y; y++ {
		for x := in.Min.X; x < in.Max.X; x++ {
			ok := true
			for i := range 4 {
				side, ground := p.at(x, y+i), p.at(x-1, y+i)
				ok = ok && far(side, ground) && apart(p.at(x+14, y+i), side) < 12 && !far(p.at(x+15, y+i), ground) && !far(p.at(x+2, y+i), ground)
			}
			if ok {
				return image.Pt(x, y+3), true
			}
		}
	}
	return image.Point{}, false
}

// talksToCompanion presses the key while another program has the keyboard, now that somebody hears and speaks.
func (p *person) talksToCompanion() {
	const usual = "ctrl+alt+space"
	id := p.companionID()
	var hear, speak wire.VoiceSetting
	p.setting(wire.Hear, &hear)
	p.setting(wire.Speak, &speak)
	need(p.C.SetKey(bg, voice, p.good))
	p.set(wire.Hear, wire.VoiceSetting{Provider: voice})
	p.set(wire.Speak, wire.VoiceSetting{Provider: voice, Model: voiceTalk})
	p.set("orchestrator", plays(long))
	p.hears(standin.Voice{Words: "how are things wait stop", Drawl: drawl})
	p.human.Store(true)
	defer p.human.Store(false)
	p.key("ctrl+n")
	p.write("half a thought")
	p.still()
	time.Sleep(time.Second) // the app hears of the voices with the settings
	c := p.other()
	defer c.Close()
	p.key(usual)
	p.until("the key did not bring the window to the front", p.inFront)
	p.listens()
	p.until("what was half written for another thread is in the talk", func() bool { return p.look().isTalk(p.composer()) })
	p.until("Pip is not large in voice mode", func() bool { return p.look().blues(bigPip) > 3000 })
	n := p.count(id)
	p.modelPicture("companion, listens")
	Number("Pip listens, % of a core", p.uses(3*time.Second), 0)
	p.words <- 3
	time.Sleep(micLate + 300*time.Millisecond)
	p.modelPicture("companion, hears")
	m := p.said(id, n)
	if m.Text != "how are things" || !m.Spoken {
		fail("the companion got %+v", m)
	}
	p.speaksNow()
	time.Sleep(time.Second)
	p.modelPicture("companion, speaks")
	Number("Pip speaks, % of a core", p.uses(3*time.Second), 0)

	// Somebody talks over it, as in any thread.
	time.Sleep(2 * time.Second) // by then it knows how much of itself it hears
	p.words <- 2
	if m := p.said(id, m.N); m.Text != "wait stop" || !m.Spoken || m.CutAt == nil {
		fail("what was said over the companion arrived as %+v", m)
	}

	// What it says by itself waits until nobody speaks.
	p.speaksNow()
	p.set("orchestrator", plays("Green."))
	const news = "The evening tea is found."
	need(p.C.SetModel(bg, id, plays(news)))
	need(client.AsCompanion{C: p.C}.Start(bg, wire.NewThread{Title: "Evening tea", Text: "Find one for the evening."}))
	p.until("the companion was not woken", func() bool { return slices.Contains(p.messages(id, "assistant"), news) })
	time.Sleep(time.Second)
	if strings.Contains(p.out(), drawn(news)) {
		fail("the companion said its news while it spoke")
	}
	p.speaksNow()
	p.key("Escape")
	p.until("what the companion says by itself was not read aloud", func() bool { return strings.Contains(p.out(), drawn(news)) })
	p.listens()

	p.key(usual)
	p.isThread()
	p.until("the companion is not in sight after voice mode", p.companionOpen)
	p.until("the companion goes on after voice mode", func() bool { return need(p.C.Session(bg, id)).Status != wire.Running })
	before := len(p.messages(p.thread, "user"))
	p.key("ctrl+n") // there is what was half written
	p.key("Return")
	p.until("what was half written is not in its thread again", func() bool {
		return slices.ContainsFunc(p.sessions(), func(s wire.Session) bool { return slices.Contains(p.messages(s.ID, "user"), "half a thought") })
	})
	if len(p.messages(p.thread, "user")) != before {
		fail("what was half written went to another thread")
	}
	p.until("something still works", func() bool { return need(p.C.Status(bg)).Running == 0 })
	need(p.C.SetKey(bg, voice, ""))
	p.set(wire.Hear, hear)
	p.set(wire.Speak, speak)
}

// drawn is a text as the loudspeaker says it with a drawl.
func drawn(text string) (out string) {
	for _, c := range tight(text) {
		out += strings.Repeat(string(c), drawl)
	}
	return
}

// lightCompanion only takes pictures: the other steps look for the colors of the usual theme.
func (p *person) lightCompanion() {
	id := p.companionID()
	p.goTo("settings", toSettings)
	p.still()
	p.click(sand)
	p.until("the theme sand was not chosen", func() bool { return p.looks().Theme == "sand" })
	p.click(center(companionRow))
	p.until("a click did not open the companion", p.companionOpen)
	p.still()
	p.modelPicture("companion, sand, its conversation")
	t := slices.IndexFunc(p.sessions(), func(s wire.Session) bool { return s.Lead != nil })
	led := p.sessions()[t]
	need(client.AsCompanion{C: p.C}.Write(bg, led.ID, "again", "And one for the evening."))
	p.until("the thread of the companion did not answer", func() bool { return need(p.C.Session(bg, led.ID)).Status == wire.Idle })
	time.Sleep(time.Second) // now it is the first in the list
	p.until("the thread of the companion has no mark in the theme sand", func() bool { return p.look().face() > 0 })
	p.click(image.Pt(120, p.look().face()))
	p.until("the thread of the companion is not open", func() bool { return !p.companionOpen() })
	p.still()
	p.modelPicture("a thread of the companion, sand")

	need(p.C.SetKey(bg, voice, p.good))
	p.set(wire.Hear, wire.VoiceSetting{Provider: voice})
	p.set(wire.Speak, wire.VoiceSetting{Provider: voice, Model: voiceTalk})
	p.hears(standin.Voice{Words: "how are things", Drawl: drawl})
	need(p.C.SetModel(bg, id, plays(long)))
	time.Sleep(time.Second)
	p.key("ctrl+alt+space")
	p.until("Pip is not large in voice mode", func() bool { return p.look().blues(bigPip) > 3000 })
	time.Sleep(2 * time.Second)
	p.modelPicture("companion, sand, listens")
	n := p.count(id)
	p.words <- 3
	p.said(id, n)
	was := p.played.loud()
	p.until("the companion does not speak", func() bool { return p.played.loud() > was+script.SpeakRate })
	p.modelPicture("companion, sand, speaks")
	p.key("ctrl+alt+space")
	need(p.C.Stop(bg, id))
	need(p.C.SetKey(bg, voice, ""))
}

// lightEnds looks in every theme, while it listens, at the edges of the two places that Pip has: there is only what is
// behind him.
func (p *person) lightEnds() {
	small := image.Rect(16, 58, 56, 98)
	large := image.Rect(424, 92, 716, 384) // 4 inside his place: the words that were said before touch its edge
	need(p.C.SetKey(bg, voice, p.good))
	for i := range 5 {
		p.goTo("settings", toSettings)
		p.still()
		p.click(graphite.Add(sand.Sub(graphite).Mul(i).Div(4)))
		p.still()
		p.click(center(companionRow))
		p.until("a click did not open the companion", p.companionOpen)
		p.key("ctrl+alt+space")
		p.until("Pip is not large in voice mode", func() bool { return p.look().blues(bigPip) > 3000 })
		time.Sleep(2 * time.Second)
		theme := p.looks().Theme
		p.modelPicture("companion, listens, " + theme)
		for range 5 {
			s := p.look()
			if n := s.blues(small); n < 100 {
				fail("Pip is not at the left in the theme %s", theme)
			}
			for _, place := range []image.Rectangle{small, large} {
				back, off := s.at(place.Min.X-1, place.Min.Y-1), 0
				for d := range place.Dx() {
					for _, at := range []image.Point{{d, 0}, {d, place.Dy() - 1}, {0, d}, {place.Dx() - 1, d}} {
						off = max(off, apart(back, s.at(place.Min.X+at.X, place.Min.Y+at.Y)))
					}
				}
				if off > 0 {
					fail("in the theme %s the place of Pip that is %d wide differs at its edge by %d from what is behind it", theme, place.Dx(), off)
				}
			}
			time.Sleep(150 * time.Millisecond)
		}
		p.key("ctrl+alt+space")
		p.until("voice mode does not end", func() bool { return p.look().blues(bigPip) < 500 })
	}
	need(p.C.SetKey(bg, voice, ""))
}
