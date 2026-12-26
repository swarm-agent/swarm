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
	forgotten = 40                      // seconds without a word until voice mode pauses, in place of 5 minutes
	pause     = time.Second             // after the final words
	quiet     = 1200 * time.Millisecond // after the last sound: then they are sent sooner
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
	p.cutsOff(chat)
	p.breaks(chat)
	p.asksAloud(chat)
	p.elsewhere(chat)
	p.isForgotten(chat)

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
	p.key("Escape")
	p.rests("Escape did not end voice mode")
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
	p.hears(standin.Voice{Words: "what is new today and then tell me more of it"})
	p.click(p.voiceButton())
	var send, say float64
	n := 0
	for i, words := range []int{4, 3, 4} {
		p.listens()
		mu.Lock()
		text, sentence = "", time.Time{}
		mu.Unlock()
		p.played.clear()
		asked := len(p.shop.Texts())
		if i > 0 { // each connection begins with the first word
			p.hears(standin.Voice{Words: "and then more please"})
			p.pauses() // for the new words
		}
		p.words <- words
		if i == 0 {
			time.Sleep(1100 * time.Millisecond)
			p.modelPicture("voice mode listens")
			if len(p.sessions()) != len(old) {
				fail("it was sent before the pause was over")
			}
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
		final, _ := p.shop.Times()
		want := []string{"what is new today", "and then more", "and then more please"}[i]
		if m.Text != want || !m.Spoken {
			fail("%q was said, and Swarm got %+v", want, m)
		}
		due := final.Add(pause)
		if sooner := p.heardOut().Add(quiet); sooner.Before(due) {
			due = sooner
		}
		if due.Before(final) {
			due = final
		}
		took := time.UnixMilli(m.At).Sub(due)
		if took < -5*time.Millisecond {
			fail("it was sent %v too early", -took)
		}
		send = max(send, float64(took.Microseconds())/1000)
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
		p.words <- 1 // Swarm would hear itself like this
		if !p.eventually(func() bool { return p.out() == tight(pacedOut) }) {
			fail("the answer was not read aloud to its end, but %q, asked for as %q", p.out(), p.shop.Texts()[asked:])
		}
		n = p.count(chat)
	}
	if say == 0 {
		fail("the time from the first sentence to the request to speak was not seen")
	}
	Number("end of the pause to send, ms", send, 0)
	Number("first sentence to the request to speak, ms", say, 0)
	p.listens()
	return chat
}

// cutsOff speaks itself while Swarm does, with a service that takes long to be there.
func (p *person) cutsOff(chat string) {
	need(p.C.SetModel(bg, chat, slowly(plays(strings.TrimSpace(strings.Repeat(endless, 12))))))
	for _, how := range []string{"space", "Escape", "click"} {
		p.hears(standin.Voice{Words: "first second third", Slow: 700 * time.Millisecond})
		n := p.count(chat)
		p.pauses()
		p.words <- 2
		p.said(chat, n)
		p.speaksNow()
		p.hearsOut("the story", "Now I tell you")
		n = need(p.C.Session(bg, chat)).Messages
		if how == "click" {
			p.goesOn()
		} else {
			p.key(how)
		}
		time.Sleep(300 * time.Millisecond) // this loudspeaker first plays all it has, which a real one does not; the service is there much later
		p.words <- 3
		m := p.said(chat, n)
		if m.Text != "first second third" {
			fail("after %s cut it off, %q was heard", how, m.Text)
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
	n := p.count(chat)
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
	t := need(p.C.Tasks(bg, chat))
	if _, err := os.Stat(done); err == nil || len(t) != 1 || t[0].Asks == nil {
		fail("a voice allowed the command")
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
