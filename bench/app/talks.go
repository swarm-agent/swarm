package main

import (
	"context"
	"image"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	. "swarm/bench/kit"
	"swarm/bench/services/standin"
	"swarm/internal/provider/script"
	"swarm/wire"
)

const (
	voice     = "elevenlabs" // hears and speaks here, played by the stand-in, which knows when it was asked for what
	voiceTalk = "eleven_flash_v2_5"
	forgotten = 40                     // seconds without a word until voice mode pauses, in place of 5 minutes
	pause     = time.Second            // more than the app needs to send what is finished
	early     = 200 * time.Millisecond // after the last sound nobody asks before that whether the person has finished
	most      = 4 * time.Second        // after it what does not seem to be finished is sent too
	soon      = 0.8                    // seconds until what is finished is sent, on a computer that has nothing else to do; about 0.6 to 0.7 are wanted
)

// voiceButton is beside the microphone.
func (p *person) voiceButton() image.Point {
	r := p.micButton()
	return r.Min.Add(r.Max).Div(2).Sub(image.Pt(44, 0))
}

// turn says it by the dot after the bars, or while the box is there by the line at its top. There only bars
// for how loud it is reach far to the right.
func (p *person) turn() (listens, speaks bool) {
	bar, s := p.composer(), p.look()
	if s.isTalk(bar) {
		dot := s.dot(p.view)
		return !far(dot, personDot), !far(dot, swarmDot)
	}
	at := func(from, to int) int {
		return s.accents(image.Rect(bar.Min.X+from, bar.Min.Y-30, bar.Min.X+to, bar.Min.Y+6))
	}
	listens = at(60, 150) > 60
	return listens, !listens && at(8, 45) > 70
}

func (p *person) listens() {
	p.until("voice mode does not listen", func() bool { l, _ := p.turn(); return l })
}

func (p *person) speaksNow() {
	p.until("voice mode does not show that it speaks", func() bool { _, s := p.turn(); return s })
}

func (p *person) rests(what string) {
	p.until(what, func() bool { l, s := p.turn(); return !l && !s })
}

// goesOn clicks what it says at the bottom.
func (p *person) goesOn() { p.click(image.Pt(center(p.composer()).X, p.view.Max.Y-30)) }

// out is what the loudspeaker said. Between two requests to speak there is no space, so none count.
func (p *person) out() string { return tight(p.played.text()) }

func tight(s string) string { return strings.Join(strings.Fields(s), "") }

func (p *person) hearsOut(what, text string) {
	if !p.eventually(func() bool { return strings.Contains(p.out(), tight(text)) }) {
		fail("%s was not read aloud, only %q", what, p.out())
	}
}

// said waits for the next message of the person in a thread.
func (p *person) said(chat string, after int) (m wire.Message) {
	p.until("what was said did not arrive", func() bool {
		for _, x := range need(p.C.Messages(bg, chat, after, 1000)) {
			if x.Role == "user" {
				m = x
				return true
			}
		}
		return false
	})
	return
}

// eventually is until for who has more to say about it.
func (p *person) eventually(is func() bool) bool {
	for end := time.Now().Add(patience); !is(); time.Sleep(30 * time.Millisecond) {
		if time.Now().After(end) {
			return false
		}
	}
	return true
}

func (p *person) count(chat string) int { return need(p.C.Session(bg, chat)).Messages }

func (p *person) hears(v standin.Voice) { p.shop.Play(voice, v) }

const (
	firstSaid = "This is the first sentence of the whole answer."
	paced     = firstSaid + " A second one comes after it, while the first one is heard. `rm x` is the third.\n\n```\nnot this\n```\n\nThat is all."
	pacedOut  = firstSaid + " A second one comes after it, while the first one is heard. rm x is the third. That is all."
	endless   = "Now I tell you a very long story about the sea. "
)

// startsOne is a model that starts an agent in answer to every message.
func startsOne(says, title string) wire.Agent {
	a := plays(says, call("start_task", in{"project": "Shop", "title": title, "brief": title}))
	v := Must(url.ParseQuery(strings.TrimPrefix(a.Model, "script/")))
	v["do"] = v["do"][:1]
	a.Model = "script/" + v.Encode()
	return a
}

// slowly is a model that writes word by word.
func slowly(a wire.Agent) wire.Agent { a.Model += "&pace=60"; return a }

// talks is voice mode.
func (p *person) talks() {
	need(p.C.SetKey(bg, voice, p.good))
	var hear, speak wire.VoiceSetting
	p.setting(wire.Hear, &hear)
	p.setting(wire.Speak, &speak)
	p.set(wire.Hear, wire.VoiceSetting{Provider: voice})
	p.set(wire.Speak, wire.VoiceSetting{Provider: voice, Model: voiceTalk})
	p.set("orchestrator", slowly(plays(paced)))

	chat := p.rounds()
	p.finishes(chat)
	p.hearsItself(chat)
	p.cutsOff(chat)
	p.goesOnSpeaking(chat)
	p.breaks(chat)
	p.asksAloud(chat)
	p.elsewhere(chat)

	// What is typed is no spoken message, and the next Escape ends it.
	n := p.count(chat)
	need(p.C.SetModel(bg, chat, plays("Good.")))
	p.write("typed")
	p.key("Return")
	if m := p.said(chat, n); m.Spoken || m.Text != "typed" {
		fail("what was typed arrived as %+v", m)
	}
	p.hearsOut("the answer to what was typed", "Good.") // until then Escape only cuts it off
	p.listens()
	time.Sleep(300 * time.Millisecond) // the picture can be late, and in it the dot can be between two colors
	p.listens()
	p.key("Escape")
	p.isThread()
	p.hears(standin.Voice{Words: "nobody"})
	n = p.count(chat)
	p.words <- 1
	time.Sleep(2 * time.Second)
	if p.count(chat) != n {
		fail("after voice mode ended something was sent")
	}
	need(p.C.SetKey(bg, voice, ""))
	p.set(wire.Hear, hear)
	p.set(wire.Speak, speak)
}

// alone is how long nobody says anything while Swarm speaks.
var alone = 10 * time.Second

// overIt is a talk in which somebody talks over Swarm.
func (p *person) overIt() {
	p.talksOver(p.greets(), alone)
	p.leaves()
}

// itself is one in which nobody does, and Swarm hears its own voice.
func (p *person) itself() {
	p.answersItself(p.greets())
	p.leaves()
}

// silence is a talk in which nobody says anything for long.
func (p *person) silence() {
	chat := p.greets()
	p.set(wire.Speak, wire.VoiceSetting{Provider: "script", Model: "sound"})
	p.isForgotten(chat)
	p.leaves()
}

func (p *person) leaves() {
	p.key("Escape")
	p.isThread()
	need(p.C.SetKey(bg, voice, ""))
}

// greets begins a talk.
func (p *person) greets() (chat string) {
	need(p.C.SetKey(bg, voice, p.good))
	p.set(wire.Hear, wire.VoiceSetting{Provider: voice})
	p.set(wire.Speak, wire.VoiceSetting{Provider: voice, Model: voiceTalk})
	p.set("orchestrator", plays("Good."))
	p.key("ctrl+n")
	p.still()
	p.hears(standin.Voice{Words: "hello there", Drawl: drawl})
	p.click(p.voiceButton())
	p.listens()
	old := len(p.sessions())
	p.words <- 2
	p.until("no thread was begun", func() bool { return len(p.sessions()) > old })
	p.until("the first answer was not said", func() bool { return p.played.loud() > 0 })
	time.Sleep(2 * time.Second) // until then Escape only cuts it off
	p.listens()
	return p.sessions()[0].ID
}

// rounds speaks, waits and hears the answer, some times, and measures what Swarm adds.
func (p *person) rounds() (chat string) {
	var mu sync.Mutex
	var text string
	var sentence time.Time // when the first one was there
	ctx, stop := context.WithCancel(bg)
	defer stop()
	go p.C.Follow(ctx, -1, "all", func(f wire.Frame, _ int64) error {
		mu.Lock()
		defer mu.Unlock()
		for _, d := range f.Text {
			if text += d.Text; sentence.IsZero() && strings.Contains(text, firstSaid+" ") {
				sentence = time.Now()
			}
		}
		return nil
	})
	p.key("ctrl+n")
	old := p.sessions()
	p.hears(standin.Voice{Words: "what is new today uh-huh"})
	p.click(p.voiceButton())
	var say float64
	n := 0
	for i, words := range []int{4, 3, 4} {
		p.listens()
		mu.Lock()
		text, sentence = "", time.Time{}
		mu.Unlock()
		p.played.clear()
		asked := len(p.shop.Texts())
		if i > 0 { // each connection begins with the first word
			p.hears(standin.Voice{Words: []string{"and then more uh-huh", "and then more please uh-huh"}[i-1]})
			p.pauses() // for the new words
		}
		p.words <- words
		if i == 0 {
			time.Sleep(600 * time.Millisecond)
			p.modelPicture("voice mode listens")
			p.until("no thread was begun", func() bool {
				for _, s := range p.sessions() {
					if !slices.ContainsFunc(old, func(o wire.Session) bool { return o.ID == s.ID }) {
						chat = s.ID
					}
				}
				return chat != ""
			})
		}
		m := p.said(chat, n)
		want := []string{"what is new today", "and then more", "and then more please"}[i]
		if m.Text != want || !m.Spoken {
			fail("%q was said, and Swarm got %+v", want, m)
		}
		if took := time.UnixMilli(m.At).Sub(p.heardOut()); took < early || took > most+700*time.Millisecond {
			fail("it was sent %v after the last sound", took)
		}
		p.speaksNow()
		if p.count(chat) > m.N {
			fail("it only speaks when the whole answer is there")
		}
		_, at := p.shop.Times()
		if got := p.shop.Texts()[asked:]; len(got) == 1 { // the time is of the first one
			mu.Lock()
			say = max(say, float64(at.Sub(sentence).Microseconds())/1000)
			mu.Unlock()
		}
		p.modelPicture("voice mode speaks")
		p.until("nothing says that there is code in the thread", func() bool {
			return p.look().ink(image.Rect(middle.Min.X+40, height-lastLine+8, middle.Max.X-40, height-lastLine+28)) > 150
		})
		p.words <- 1 // this only says that somebody listens
		if !p.eventually(func() bool { return p.out() == tight(pacedOut) }) {
			fail("the answer was not read aloud to its end, but %q, asked for as %q", p.out(), p.shop.Texts()[asked:])
		}
		n = p.count(chat)
	}
	if say == 0 {
		fail("the time from the first sentence to the request to speak was not seen")
	}
	Number("first sentence to the request to speak, ms", say, 0)
	p.listens()
	return chat
}

// finishes has somebody whose words say that they have finished, and that they have not. The tones here are no speech, so
// the sound says little about it.
func (p *person) finishes(chat string) {
	need(p.C.SetModel(bg, chat, plays("Good.")))
	say := func(all string, words ...int) (wire.Message, float64) {
		p.hears(standin.Voice{Words: all, Ends: 200 * time.Millisecond})
		p.pauses()
		n := p.count(chat)
		for i, w := range words {
			if i > 0 {
				time.Sleep(2 * time.Second)
			}
			p.words <- w
			time.Sleep(time.Duration(w) * 200 * time.Millisecond)
		}
		m := p.said(chat, n)
		took := time.UnixMilli(m.At).Sub(p.heardOut()).Seconds()
		p.hearsOut("the answer", "Good.")
		time.Sleep(500 * time.Millisecond) // until then Escape only cuts it off
		return m, took
	}
	var worst float64
	for range 3 {
		m, took := say("thank you", 2)
		if worst = max(worst, took); m.Text != "thank you" {
			fail("%q arrived", m.Text)
		}
	}
	Number("somebody has finished: last sound to sent, s", worst, 0) // other windows are in the way, so no limit
	if worst > soon+0.7 {
		fail("what was finished was sent %.1f seconds after its last sound", worst)
	}
	m, took := say("start it because", 3)
	Number("somebody has not finished: last sound to sent, s", took, 0)
	if m.Text != "start it because" || took < most.Seconds()-0.1 || took > most.Seconds()+0.7 {
		fail("half a sentence was sent %.1f seconds after its last sound: %q", took, m.Text)
	}
	if m, _ := say("start it because it breaks", 3, 2); m.Text != "start it because it breaks" {
		fail("somebody thought for 2 seconds in the middle, and %q arrived", m.Text)
	}
}

// hearsItself has a late microphone: Swarm's last words come out of it when it is the person's turn.
func (p *person) hearsItself(chat string) {
	need(p.C.SetModel(bg, chat, plays("Good. That is all.")))
	p.hears(standin.Voice{Words: "hello there that is all what now"})
	p.pauses()
	n := p.count(chat)
	p.words <- 2
	n = p.said(chat, n).N
	p.hearsOut("the answer", "Good. That is all.")
	time.Sleep(300 * time.Millisecond)
	p.words <- 3
	time.Sleep(3 * time.Second)
	for _, m := range need(p.C.Messages(bg, chat, n, 1000)) {
		if m.Role == "user" {
			fail("Swarm heard itself, and that was sent: %q", m.Text)
		}
	}
	p.listens()
	p.words <- 2
	if m := p.said(chat, n); m.Text != "what now" {
		fail("after Swarm heard itself %q arrived", m.Text)
	}
	p.hearsOut("the answer", "Good. That is all.")
	time.Sleep(500 * time.Millisecond) // until then Escape only cuts it off
	p.listens()
}

// cutsOff speaks itself while Swarm does, with a service that takes long to be there.
func (p *person) cutsOff(chat string) {
	need(p.C.SetModel(bg, chat, slowly(plays(strings.TrimSpace(strings.Repeat(endless, 12))))))
	for _, how := range []string{"space", "Escape", "click"} {
		p.hears(standin.Voice{Words: "tell me uh-huh first second third", Slow: 700 * time.Millisecond})
		n := p.count(chat)
		p.pauses()
		p.words <- 2
		p.said(chat, n)
		p.speaksNow()
		p.hearsOut("the story", "Now I tell you")
		p.words <- 1 // that stops nothing, and is in no message
		time.Sleep(time.Second)
		n = need(p.C.Session(bg, chat)).Messages
		if how == "click" {
			p.goesOn()
		} else {
			p.key(how)
		}
		time.Sleep(300 * time.Millisecond) // this loudspeaker first plays all it has, which a real one does not; the service is there much later
		p.words <- 3
		m := p.said(chat, n)
		if m.Text != "first second third" || m.GoesOn {
			fail("after %s cut it off, %+v was heard", how, m)
		}
		if m.CutAt == nil || !strings.Contains(strings.Repeat(endless, 12), *m.CutAt) || len(strings.Fields(*m.CutAt)) < 3 || len(strings.Fields(*m.CutAt)) > 8 {
			fail("after %s cut it off, the message does not say where: %+v", how, m)
		}
		// Or the last picture of listening would pass for the next one.
		p.until("voice mode still listens after it sent", func() bool { l, _ := p.turn(); return !l })
		need(p.C.Stop(bg, chat))
		p.listens()
		p.played.clear()
		time.Sleep(300 * time.Millisecond)
		if got := p.out(); got != "" {
			fail("after %s cut it off it goes on with %q", how, got)
		}
	}
}

// goesOnSpeaking has a person who had not finished: while Swarm thinks, while the message is on its way, and while the
// answer comes.
func (p *person) goesOnSpeaking(chat string) {
	bar, tone := p.composer(), tones["graphite"]
	whole := func(what string, words int) {
		p.until(what+": the words are not the person's again", func() bool {
			s := p.look()
			list := p.wordsAt(s, tone, tone[1])
			return s.isTalk(bar) && !far(s.dot(p.view), personDot) && len(list) == words
		})
	}
	step := func(n int) wire.Message {
		for _, m := range need(p.C.Messages(bg, chat, n, 1000)) {
			if m.Role == "assistant" {
				return m
			}
		}
		return wire.Message{}
	}
	// It has written and started something, and none of that is heard: the first sentence is not whole yet.
	p.set("tasks", wire.Agent{Model: "script/tokens=600&rate=20"})
	a := startsOne("I have\fa look at everything. It will take long.", "Everything")
	a.Model += "&hold=20000"
	need(p.C.SetModel(bg, chat, a))
	p.hears(standin.Voice{Words: "Listen, why don't you look at the parser first"})
	p.pauses()
	n, asked := p.count(chat), len(p.shop.Texts())
	p.words <- 4
	first := p.said(chat, n)
	if first.Text != "Listen, why don't you" || first.GoesOn || first.CutAt != nil {
		fail("the first half arrived as %+v", first)
	}
	p.until("no agent was started", func() bool { return len(need(p.C.Tasks(bg, chat))) > 0 })
	p.until("it does not think", func() bool { l, s := p.turn(); return !l && !s })
	time.Sleep(1500 * time.Millisecond)                                // it writes
	need(p.C.SetModel(bg, chat, wire.Agent{Model: "script/tokens=1"})) // its answer begins with what it got
	at := time.Now()
	p.words <- 5
	p.until("the step was not stopped", func() bool { return need(p.C.Session(bg, chat)).Status == wire.Stopped })
	Number("the first word after a pause to the step stopped, ms", MS(at), 0)
	whole("while it thinks", 9)
	p.modelPicture("words, the person goes on")
	if l, _ := p.turn(); !l {
		fail("the turn is not the person's again")
	}
	rest := p.said(chat, first.N)
	if rest.Text != "look at the parser first" || !rest.GoesOn || !rest.Spoken || rest.CutAt != nil {
		fail("the rest arrived as %+v", rest)
	}
	p.until("the rest got no answer", func() bool { return step(rest.N).Text != "" })
	if got := step(rest.N).Text; !strings.Contains(got, "read the two as one") || !strings.Contains(got, rest.Text) {
		fail("the model got the rest as %q", got)
	}
	knows := false
	for _, m := range need(p.C.Messages(bg, chat, first.N, 1000)) {
		knows = knows || m.Role == "tools" && m.N < rest.N && strings.Contains(m.Text, need(p.C.Tasks(bg, chat))[0].ID)
	}
	if !knows || need(p.C.Tasks(bg, chat))[0].Status != wire.Running {
		fail("the agent that was started is stopped, or the model does not know it")
	}
	for _, t := range p.shop.Texts()[asked:] {
		if strings.Contains(t, "I have") {
			fail("something was spoken although the person went on: %q", t)
		}
	}
	p.speaksNow() // or Escape would only cut that off, below
	p.key("space")
	p.listens()
	need(p.C.StopAll(bg, chat))

	// At each moment around the pause, and up to the first sound, every word arrives, once and in order. What is
	// said while Swarm speaks stops it, and is a message of its own.
	const all = "one two three four"
	tried, during := 0, 0
	for _, wait := range []time.Duration{300, 350, 400, 450, 500, 550, 600, 650, 700, 750, 900, 1200} {
		need(p.C.SetModel(bg, chat, plays("Good. "+strings.Repeat(endless, 12))))
		p.listens()
		p.hears(standin.Voice{Words: all, Late: 300 * time.Millisecond})
		p.pauses()
		n := p.count(chat)
		p.words <- 2
		time.Sleep(200*time.Millisecond + wait*time.Millisecond)
		p.words <- 2
		at := time.Now()
		spoke := func() bool { // the loudspeaker holds the first sound back for a while, and the microphone has pieces
			first := p.played.first()
			return !first.IsZero() && first.Add(-holds).Before(at.Add(50*time.Millisecond))
		}
		var got []string
		ok := p.eventually(func() bool {
			got = nil
			for _, m := range need(p.C.Messages(bg, chat, n, 1000)) {
				if m.Role == "user" {
					if len(got) > 0 && !m.GoesOn && !spoke() {
						fail("%v after the first words the rest is a message of its own: %+v", wait*time.Millisecond, m)
					}
					got = append(got, m.Text)
				}
			}
			return strings.Join(got, " ") == all || spoke() && time.Since(at) > 3*time.Second
		})
		tried++
		if ok && spoke() {
			if during++; len(got) == 1 && got[0] != "one two" {
				fail("%v after the first words half of the others arrived: %q", wait*time.Millisecond, got)
			}
		}
		if !ok {
			fail("%v after the first words the others were said, and Swarm got %q", wait*time.Millisecond, got)
		}
		if strings.Join(got, " ") == all {
			p.speaksNow()
			p.key("space")
		}
		p.listens()
		need(p.C.Stop(bg, chat))
	}
	Number("moments at which the person went on", float64(tried), 0)
	Number("of these while Swarm spoke already", float64(during), 0)
	if tried-during < 8 {
		fail("the person went on before the first sound only %d times", tried-during)
	}
}

// pauses turns voice mode off and on, so that the service begins with its first word.
func (p *person) pauses() {
	p.listens()
	p.key("Escape")
	p.isThread()
	p.click(p.voiceButton())
	p.listens()
	p.played.clear()
}

// breaks has services that fail in the middle.
func (p *person) breaks(chat string) {
	need(p.C.SetModel(bg, chat, plays("It works again.")))
	p.hears(standin.Voice{Words: "lighthouse", Fault: script.Break})
	n := p.count(chat)
	p.pauses()
	p.words <- 1
	p.rests("voice mode goes on although the service broke")
	p.still()
	p.modelPicture("voice mode after a fault")
	time.Sleep(pause + 500*time.Millisecond)
	if p.count(chat) != n {
		fail("half a word was sent by itself")
	}
	p.hears(standin.Voice{Words: "keeper"})
	p.goesOn()
	p.listens()
	p.words <- 1
	if m := p.said(chat, n); m.Text != "light keeper" {
		fail("after the service broke, %q arrived", m.Text)
	}
	p.hearsOut("the answer after a fault", "It works again.")
	p.listens()

	n = p.count(chat)
	p.hears(standin.Voice{Words: "once more", Fault: script.Break})
	p.set(wire.Hear, wire.VoiceSetting{Provider: "script", Model: "words=once+more"}) // only the speaking breaks
	p.pauses()
	p.words <- 2
	p.said(chat, n)
	p.until("the answer did not come", func() bool { return p.count(chat) > n+1 })
	p.until("a voice that breaks is not said", func() bool { l, s := p.turn(); return !l && !s && p.says() })
	p.modelPicture("voice mode after the voice broke")
	p.set(wire.Speak, wire.VoiceSetting{Provider: "script", Model: "sound"})
	p.key("space")
	p.listens()
}

// says says whether something is above the words, or above the box.
func (p *person) says() bool {
	bar := p.composer()
	if s := p.look(); s.isTalk(bar) {
		return s.ink(image.Rect(bar.Min.X, 62, bar.Max.X, p.view.Max.Y-340)) > 100
	}
	return p.look().ink(image.Rect(bar.Min.X, bar.Min.Y-75, bar.Max.X, bar.Min.Y-38)) > 100
}

// asksAloud has a command that waits, which no voice allows.
func (p *person) asksAloud(chat string) {
	done := filepath.Join(p.home, "door")
	p.set("tasks", plays("The door is open.", call("bash", in{"command": "touch " + done + " # RISKY"})))
	need(p.C.SetModel(bg, chat, startsOne("An agent does it.", "Open the door")))
	p.set(wire.Hear, wire.VoiceSetting{Provider: "script", Model: "words=yes+allow+it+now"})
	n, before := p.count(chat), need(p.C.Tasks(bg, chat))
	p.pauses()
	p.words <- 2
	p.said(chat, n)
	p.hearsOut("the answer", "An agent does it.")
	p.hearsOut("that a command waits", "A command waits for your OK, in the task Open the door.")
	if strings.Contains(p.out(), "touch") {
		fail("the command itself was read aloud: %q", p.out())
	}
	p.listens()
	p.modelPicture("voice mode with a command that waits")
	need(p.C.SetModel(bg, chat, plays("Only a click does that.")))
	n = p.count(chat)
	p.words <- 2
	p.said(chat, n)
	p.hearsOut("the second answer", "Only a click does that.")
	t := slices.DeleteFunc(need(p.C.Tasks(bg, chat)), func(t wire.Session) bool {
		return slices.ContainsFunc(before, func(b wire.Session) bool { return b.ID == t.ID })
	})
	if _, err := os.Stat(done); err == nil || len(t) != 1 || t[0].Asks == nil {
		fail("a voice allowed the command: the door is open: %v, and the new agents are %+v", err == nil, t)
	}
	p.listens()
	p.played.clear()
	p.press("to allow the command", image.Rect(middle.Min.X, 60, middle.Max.X, height-320))
	// The agent ends, and the Orchestrator writes by itself.
	p.hearsOut("what the Orchestrator wrote by itself", "Only a click does that.")
	if _, err := os.Stat(done); err != nil {
		fail("the command was allowed and did not run: %v", err)
	}
	p.listens()
}

// elsewhere goes on talking while something else is in sight.
func (p *person) elsewhere(chat string) {
	p.set(wire.Hear, wire.VoiceSetting{Provider: "script", Model: "words=from+far+away+again"})
	p.pauses()
	p.click(toUsage)
	sign := image.Rect(0, height-38, 200, height)
	p.until("no sign leads back to voice mode", func() bool { return p.look().accents(sign) > 60 })
	n := p.count(chat)
	p.played.clear()
	p.words <- 3
	time.Sleep(1200 * time.Millisecond)
	p.modelPicture("voice mode is on elsewhere")
	if m := p.said(chat, n); m.Text != "from far away" || !m.Spoken {
		fail("from another page %+v arrived", m)
	}
	p.hearsOut("the answer while something else is in sight", "Only a click does that.")
	p.until("it does not listen again", func() bool { return p.look().accents(image.Rect(60, height-38, 160, height)) > 60 })
	p.click(image.Pt(600, height-19))
	p.listens()
}

// isForgotten says nothing for long, while an agent works and then ends.
func (p *person) isForgotten(chat string) {
	uses := func() (n int64) {
		for _, u := range need(p.C.Usage(bg, "result")) {
			if u.Group["result"] == wire.Hear {
				n = u.Steps
			}
		}
		return
	}
	p.set("tasks", wire.Agent{Model: "script/tokens=3400&rate=100"})
	need(p.C.SetModel(bg, chat, startsOne("It takes a while.", "Take a while")))
	p.set(wire.Hear, wire.VoiceSetting{Provider: "script", Model: "words=go+on"})
	p.pauses()
	n := p.count(chat)
	p.words <- 1
	p.said(chat, n)
	p.hearsOut("the answer", "It takes a while.")
	p.listens()
	began, before := time.Now(), uses()
	p.played.clear()
	need(p.C.SetModel(bg, chat, plays("The agent is done.")))
	for time.Since(began) < 31*time.Second {
		if time.Sleep(time.Second); need(p.C.Status(bg)).Running == 0 {
			fail("the agent ended too early for this")
		}
	}
	p.listens()
	if uses() == before {
		fail("the 30 seconds of silence were not reached")
	}
	p.until("what came after the silence is not read aloud", func() bool { return strings.Contains(p.out(), tight("The agent is done.")) })
	p.listens()
	p.rests("voice mode does not pause when nobody says anything")
	if d := time.Since(began); d < (forgotten-2)*time.Second {
		fail("it paused after %v already", d)
	}
	p.until("it does not say why it pauses", p.says)
	p.modelPicture("voice mode pauses")
	n = p.count(chat)
	p.key("space")
	p.listens()
	p.played.clear() // the answer is the same as before
	p.words <- 1
	if m := p.said(chat, n); m.Text != "go" {
		fail("after the pause %q was heard", m.Text)
	}
	p.hearsOut("the answer after the pause", "The agent is done.")
	p.listens()
}

// long is a story that Swarm reads aloud for minutes, with a voice as loud as a real one.
var long = strings.TrimSpace(strings.Repeat(endless, 110))

// talksOver has a person who speaks while Swarm does, first with headphones, and then with a loudspeaker that the microphone hears.
func (p *person) talksOver(chat string, alone time.Duration) {
	p.human.Store(true)
	defer p.human.Store(false)
	defer p.echo.Store(0)
	need(p.C.SetModel(bg, chat, plays(long)))
	begins := func(words string) (n int) {
		p.hears(standin.Voice{Words: "tell me " + words, Drawl: drawl})
		p.pauses()
		n = p.count(chat)
		p.words <- 2
		n = p.said(chat, n).N
		p.speaksNow()
		time.Sleep(6 * time.Second) // by then it knows how much of itself it hears
		return
	}
	user := func(n int) (list []wire.Message) {
		for _, m := range need(p.C.Messages(bg, chat, n, 1000)) {
			if m.Role == "user" {
				list = append(list, m)
			}
		}
		return
	}
	speaks := func(what string) {
		was := p.played.loud()
		time.Sleep(time.Second)
		if p.played.loud() == was {
			fail("%s: Swarm does not speak any more", what)
		}
	}
	for _, with := range []struct {
		name string
		echo int32
	}{{"headphones", 0}, {"a loudspeaker", 6}} { // who hears here takes each louder sound for the person's next word; examples/over has louder ones
		p.echo.Store(with.echo)
		stops := func(what, words string) {
			n := begins(words)
			at := time.Now()
			p.words <- len(strings.Fields(words))
			p.until(with.name+": Swarm is not quiet after "+what, func() bool {
				return time.Since(p.played.sounded()) > 250*time.Millisecond && p.played.sounded().After(at)
			})
			took := p.played.sounded().Sub(at)
			Number(with.name+", "+what+": until it is quiet, s", took.Seconds(), 0)
			m := p.said(chat, n)
			if m.Text != words || m.GoesOn || m.CutAt == nil {
				fail("%s: %q was said over Swarm, and %+v arrived", with.name, words, m)
			}
			if took > 2500*time.Millisecond {
				fail("%s: Swarm went on for %v after %s", with.name, took, what)
			}
			p.speaksNow()
			p.key("Escape")
			p.listens()
			need(p.C.Stop(bg, chat))
		}
		stops("wait, stop", "wait stop")
		stops("a whole sentence", "no take the other one and tell me why")

		n := begins("uh-huh")
		p.words <- 1
		if with.echo > 0 {
			p.until("the bars do not show the person while Swarm speaks", func() bool { return p.look().hasBlue(p.view) })
		}
		time.Sleep(3 * time.Second)
		speaks(with.name + ", uh-huh")
		p.hears(standin.Voice{Drawl: drawl}) // after 30 seconds without a word there is a new connection, which hears none in the noises
		time.Sleep(alone)
		if got := user(n); len(got) > 0 {
			fail("%s: nobody wanted to say anything, and %+v was sent", with.name, got)
		}
		speaks(with.name + ", alone")
		if with.echo > 0 {
			// Short noises like a voice, without a word in them, are no turn: it goes on, however many there are.
			for range 3 {
				p.words <- 1
				time.Sleep(7 * time.Second)
				speaks("after a noise")
			}
			// One that lasts is a turn. Nobody hears words in it, so it stays quiet, and Space has the rest read.
			p.words <- 4
			time.Sleep(6 * time.Second)
			if ago := time.Since(p.played.sounded()); ago < 4*time.Second {
				fail("somebody spoke over Swarm for a second, and it spoke %v ago", ago)
			}
			p.listens()
			p.modelPicture("voice mode, the rest can be read")
			was := p.played.loud()
			p.key("space")
			p.until("Space does not have the rest read", func() bool { return p.played.loud() > was })
			p.speaksNow()
		}
		p.key("space")
		p.listens()
		need(p.C.Stop(bg, chat))
	}
}

// own is Swarm's voice as a real recognizer heard it out of an overdriven loudspeaker, while nobody spoke: what
// Swarm said, and the pieces of that. The first ones stopped it, and the others came after that.
var own = []struct {
	says   string
	pieces []standin.Piece
}{
	{"A compiler translates the text you write into instructions a processor can run. ", []standin.Piece{
		{Text: "Next you write"}, {Text: "The text you write"}, {Text: "The text you write into"}, {Text: "text you write into an", Final: true},
		{Text: "an is processed"}, {Text: "an is processed", Final: true}, {Text: "a processor can run.", Final: true}}},
	{"A compiler takes the text a programmer writes and makes a program of it. ", []standin.Piece{
		{Text: "I want to"}, {Text: "I want to", Final: true}, {Text: "no wait, take", Final: true}}},
	{"Go ahead, I'm listening. What do you want to know? ", []standin.Piece{
		{Text: "I think the"}, {Text: "I think the", Final: true}, {Text: "You want to"}, {Text: "You want to", Final: true},
		{Text: "I'm listening. What do you want to", Final: true}}},
	{"That was my own voice coming back through the microphone, so I stopped for nothing. Shall I go on with the compiler story? ", []standin.Piece{
		{Text: "That was my own voice coming back through the microphone, so I stopped for"},
		{Text: "That was nothing. Shall I go on?"}, {Text: "That was nothing. Shall I go on?", Final: true}}},
}

// overTheFirst has somebody talk over the first answer when it has just begun, and their words take long.
func (p *person) overTheFirst() { p.interrupts("wait stop", 3, time.Second, 3*time.Second) }

// saysYes is one short word in the middle of an answer.
func (p *person) saysYes() { p.interrupts("yes", 1, 4*time.Second, 2*time.Second) }

// interrupts is a new talk with a loudspeaker. So long after the first sound of the first answer there is a voice of so many
// syllables, and its words come so much later. Until then Swarm says nothing, and then it answers them.
func (p *person) interrupts(words string, syllables int, after, later time.Duration) {
	p.human.Store(true)
	defer p.human.Store(false)
	p.echo.Store(6)
	defer p.echo.Store(0)
	need(p.C.SetKey(bg, voice, p.good))
	p.set(wire.Hear, wire.VoiceSetting{Provider: voice})
	p.set(wire.Speak, wire.VoiceSetting{Provider: voice, Model: voiceTalk})
	p.set("orchestrator", plays(long))
	p.key("ctrl+n")
	p.still()
	says := make(chan standin.Piece)
	p.hears(standin.Voice{Says: says, Drawl: drawl})
	hears := func(text string) {
		select {
		case says <- standin.Piece{Text: text, Final: true}:
		case <-time.After(2 * time.Second):
			fail("the microphone was off when %q was said", text)
		}
	}
	p.click(p.voiceButton())
	p.listens()
	old, was := len(p.sessions()), p.played.loud()
	p.words <- 3
	time.Sleep(micLate + 1500*time.Millisecond)
	hears("tell me more")
	p.until("no thread was begun", func() bool { return len(p.sessions()) > old })
	chat := p.sessions()[0].ID
	n := p.said(chat, 0).N
	p.until("the first answer was not said", func() bool { return p.played.loud() > was })
	time.Sleep(after)
	at := time.Now()
	p.words <- syllables
	time.Sleep(later)
	quiet := p.played.sounded()
	took := quiet.Sub(at)
	Number(words+", in the answer: until it is quiet, s", took.Seconds(), 0)
	if time.Since(quiet) < 250*time.Millisecond {
		fail("%q was said over it %v ago, and Swarm still speaks", words, later)
	}
	hears(words)
	m := p.said(chat, n)
	if m.Text != words || m.CutAt == nil {
		fail("%q was said over Swarm, and %+v arrived", words, m)
	}
	if sent := time.UnixMilli(m.At); p.played.sounded().After(quiet) && p.played.sounded().Before(sent) {
		fail("Swarm became quiet for %q and spoke again before that was sent", words)
	}
	p.speaksNow()
	was = p.played.loud()
	p.until("Swarm does not answer "+words, func() bool { return p.played.loud() > was })
	p.key("Escape")
	p.listens()
	need(p.C.Stop(bg, chat))
	p.leaves()
}

// overdriven is an echo louder than 16 bits can hold, in hundredths.
const overdriven = 1000

// answersItself has nobody speak, and who hears makes wrong words of Swarm's own voice. None of them may be sent. If Swarm
// becomes quiet for them, that is for nothing, and after three times it does not listen any more while it speaks.
func (p *person) answersItself(chat string) {
	p.human.Store(true)
	defer p.human.Store(false)
	defer p.echo.Store(0)
	n := 0
	begins := func(text string, echo int32) chan standin.Piece {
		says := make(chan standin.Piece)
		need(p.C.SetModel(bg, chat, plays(strings.TrimSpace(strings.Repeat(text, 40)))))
		p.echo.Store(0)
		p.hears(standin.Voice{Says: says, Drawl: drawl})
		p.pauses()
		n = p.count(chat)
		says <- standin.Piece{Text: "tell me more", Final: true}
		n = p.said(chat, n).N
		p.echo.Store(echo)
		p.speaksNow()
		return says
	}
	ends := func() {
		p.key("Escape")
		p.listens()
		need(p.C.Stop(bg, chat))
	}
	// hear is false if nobody listens any more.
	hear := func(says chan standin.Piece, x standin.Piece) bool {
		select {
		case says <- x:
			time.Sleep(300 * time.Millisecond)
			return true
		case <-time.After(2 * time.Second):
			return false
		}
	}
	var sent []string
	look := func() {
		for _, m := range need(p.C.Messages(bg, chat, n, 1000)) {
			if m.Role == "user" {
				sent = append(sent, m.Text)
			}
		}
	}
	for _, o := range own {
		was := p.played.loud()
		says := begins(o.says, overdriven)
		p.until("nothing was said", func() bool { return p.played.loud() > was })
		time.Sleep(micLate + 1500*time.Millisecond) // so all pieces come before it can have been quiet for nothing three times
		for _, x := range o.pieces {
			if !hear(says, x) {
				break
			}
		}
		time.Sleep(most + time.Second) // what is not finished is sent by then
		look()
		was = p.played.loud() // it can be quiet for a noise just now, and that takes some seconds
		if len(sent) == 0 {
			p.until("Swarm stopped for its own words, and does not go on", func() bool { return p.played.loud() > was })
		}
		ends()
	}

	// With headphones words stop it, but then nothing is left of them. It stays quiet, and Space has the rest read from where it was.
	says := begins(own[1].says, 0)
	time.Sleep(6 * time.Second)
	hear(says, standin.Piece{Text: "take the other one"})
	p.until("Swarm did not stop for words with headphones", func() bool { return time.Since(p.played.sounded()) > 700*time.Millisecond })
	p.played.clear()
	hear(says, standin.Piece{Final: true})
	time.Sleep(3 * time.Second)
	if p.out() != "" {
		fail("somebody spoke over Swarm, and it goes on by itself with %q", p.out())
	}
	p.key("space")
	p.until("Space does not have the rest read", func() bool { return time.Since(p.played.sounded()) < 100*time.Millisecond })
	time.Sleep(3 * time.Second)
	if strings.HasPrefix(p.out(), strings.Repeat("A", drawl)) {
		fail("Swarm began again and did not go on where it was: %q", p.out())
	}
	look()
	ends()

	// Its own voice is overdriven, and wrong words come of it again and again: then it does not listen any more while it speaks.
	says = begins(own[0].says, overdriven)
	alone := false
	for i := 0; i < 7 && !alone; i++ {
		time.Sleep(5 * time.Second)
		alone = !hear(says, standin.Piece{Text: []string{"I think the", "You want to"}[i%2], Final: true})
	}
	if alone {
		p.modelPicture("voice mode, Swarm speaks alone")
	}
	look()
	if len(sent) > 0 {
		Wrong("%s: nobody spoke, and Swarm's own words were sent as the person's: %q", p.step, sent)
	}
	if !alone {
		Wrong("%s: Swarm heard wrong words of its own voice seven times, and still listens while it speaks", p.step)
	}
	if len(sent) > 0 || !alone {
		fail("Swarm answers itself")
	}
	ends()
}

// hasBlue says whether the newest bars are the person's.
func (p *picture) hasBlue(view image.Rectangle) bool {
	line, end := view.Max.Y-soundLine, left.Dx()+int(float64(view.Dx()-left.Dx()-right.Dx())*0.84)
	n := 0
	p.each(image.Rect(end-150, line-46, end, line+46), func(i int) {
		if int(p.dots[i]&255) > int(p.dots[i]>>16&255)+50 {
			n++
		}
	})
	return n > 40
}
