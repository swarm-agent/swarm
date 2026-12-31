package main

import (
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"swarm/bench/services/standin"
	"swarm/wire"
)

// requesting is one request to the companion that is said from another program, alone.
var requesting = []doing{
	{"first start", (*person).firstStart},
	{"first project", (*person).firstProject},
	{"a request from any program", (*person).requests},
	{"close the window", (*person).closes},
}

// Where the settings have the button to change the key, scrolled as below, and where the sign has the one that ends it.
var changeKey, endsSign = image.Pt(983, 510), image.Pt(902, 90)

const unready = "google" // it could hear and speak, and has no key

// requests holds the key while another window has the keyboard, which has to keep it all the time.
func (p *person) requests() {
	need(p.C.SetKey(bg, voice, p.good))
	p.set(wire.Hear, wire.VoiceSetting{Provider: voice})
	p.set(wire.Speak, wire.VoiceSetting{Provider: voice, Model: voiceTalk})
	p.set("orchestrator", plays("I begin with the garden."))
	chat := need(p.C.Companion(bg)).Session.ID
	model := func(says string) { need(p.C.SetModel(bg, chat, plays(says))) }
	p.fresh()
	c := p.other()
	defer c.Close()

	seen := 0
	says := func(what string) { // the next thing that the sign says
		p.until("the sign does not say "+what+", only "+last(p.log("app.log")[min(seen, len(p.log("app.log"))):]), func() bool {
			log := p.log("app.log")
			i := strings.Index(log[min(seen, len(log)):], "request "+what)
			if i >= 0 {
				seen += i + 1
			}
			return i >= 0
		})
	}
	down := func() { p.xdo("keydown", "ctrl", "keydown", "alt", "keydown", "Return") }
	up := func() { p.xdo("keyup", "Return", "keyup", "alt", "keyup", "ctrl") }
	holds := func(n int, words string) {
		p.hears(standin.Voice{Words: words})
		down()
		says("Listening")
		p.words <- n
		says("Listening: " + words)
		p.modelPicture("request, listening to " + words)
		up()
	}
	behind := func(when string) {
		if n := typed(c); n > 0 || p.inFront() {
			fail("%s the app is in front, or %d keys went to the other window", when, n)
		}
		p.key("a")
		if n := typed(c); n != 1 {
			fail("%s the other window got %d keys in place of one", when, n)
		}
	}
	count := func() int { return p.count(chat) }

	n := count()
	model("I plant them today. Which bed do you want, the left or the right one?")
	holds(3, "plant the garden")
	if m := p.said(chat, n); m.Text != "plant the garden" || !m.Spoken || m.Role != "user" {
		fail("the request arrived as %+v", m)
	}
	says("Speaking")
	p.modelPicture("request, speaking")
	behind("while it speaks")
	p.hearsOut("the answer", "I plant them today. Which bed do you want, the left or the right one?")
	says("Your answer?")
	p.modelPicture("request, asks")

	// The answer goes the same way, and then nothing listens any more.
	n = count()
	model("Good.")
	p.played.clear()
	holds(2, "peas please")
	if m := p.said(chat, n); m.Text != "peas please" || m.CutAt != nil {
		fail("the answer arrived as %+v", m)
	}
	p.hearsOut("the second answer", "Good.")
	says("away")
	behind("after it")

	// A question with two choices, and a short press while something is said.
	n = count()
	model(strings.TrimSpace(strings.Repeat(endless, 6)))
	p.played.clear()
	holds(3, "tell me more")
	p.said(chat, n)
	says("Speaking")
	done := filepath.Join(p.home, "door")
	p.set("tasks", plays("Open.", call("bash", in{"command": "touch " + done + " # RISKY"})))
	thread := need(p.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "Shop"})).ID
	task := need(p.C.StartTask(bg, wire.NewTask{Chat: thread, Project: "Shop", Title: "Door", Brief: "Open it"}))
	p.hearsOut("that a command waits", "A command waits for your OK, in the task Door.")
	says("away")
	n = count()
	model(strings.TrimSpace(strings.Repeat(endless, 20)))
	p.played.clear()
	holds(3, "yes allow it")
	p.said(chat, n)
	says("Speaking")
	if _, err := os.Stat(done); err == nil || need(p.C.Session(bg, task.ID)).Asks == nil {
		fail("a spoken yes allowed the command")
	}
	down()
	up()
	says("away")
	time.Sleep(500 * time.Millisecond)
	was := len(p.out())
	time.Sleep(500 * time.Millisecond)
	if now := len(p.out()); now != was {
		fail("a short press did not make it silent")
	}
	behind("after a short press")

	// The command that a desktop runs for a key: it begins, and sends.
	ask := func(more ...string) {
		if out, err := p.command("swarm-app", append([]string{"--request"}, more...)...).CombinedOutput(); err != nil {
			fail("swarm-app --request: %v %s", err, out)
		}
	}
	n = count()
	model("It is open.")
	p.played.clear()
	p.hears(standin.Voice{Words: "open the door now"})
	ask()
	says("Listening")
	p.words <- 4
	says("Listening: open the door now")
	ask()
	if m := p.said(chat, n); m.Text != "open the door now" {
		fail("the request of the command arrived as %+v", m)
	}
	p.hearsOut("the answer to the command", "It is open.")
	says("away")

	// The companion asks with two choices: that is said after its answer, and what the person says then is the answer to it.
	n = count()
	model(endless)
	p.played.clear()
	holds(3, "what is new")
	p.said(chat, n)
	seeds := need(p.C.Ask(bg, wire.NewQuestion{From: chat, Text: "Which seeds?", Choices: []string{"Peas", "Beans"}, Waits: true})).ID
	p.hearsOut("the question of the companion", "asks: Which seeds? Peas, or Beans?")
	says("Your answer?")
	model("Beans it is.")
	p.played.clear()
	holds(1, "beans")
	p.until("the answer to the question did not arrive", func() bool {
		list, _, err := p.C.Questions(bg)
		i := slices.IndexFunc(need(list, err), func(q wire.Question) bool { return q.ID == seeds })
		return i >= 0 && list[i].Status == wire.QuestionAnswered && list[i].Answer.Choice == 2 && list[i].Answer.By == wire.ByPerson
	})
	p.hearsOut("what the companion says to it", "Beans it is.")
	says("away")
	c.Close()

	// Voice mode in another thread pauses for it, and goes on.
	p.until("the app is not in front again", p.inFront)
	if p.companionOpen() {
		fail("the requests left the thread that was open")
	}
	p.click(p.voiceButton())
	p.listens()
	c = p.other()
	n = count()
	p.played.clear()
	holds(2, "how nice")
	p.said(chat, n)
	p.hearsOut("the answer beside voice mode", "Beans it is.")
	says("away")
	p.listens()
	behind("beside voice mode")
	c.Close()
	p.until("the app is not in front again", p.inFront)
	p.key("Escape")
	p.isThread()
	c = p.other()

	// Nobody can speak: the answer is there to be read. Nobody can hear: that is said.
	n = count()
	p.hears(standin.Voice{Words: "what is new"})
	down()
	says("Listening")
	p.words <- 3
	says("Listening: what is new")
	p.set(wire.Speak, wire.VoiceSetting{Provider: unready})
	up()
	p.said(chat, n)
	says("The answer, which nobody could read aloud: Beans it is.")
	p.modelPicture("request, nobody speaks")
	p.set(wire.Hear, wire.VoiceSetting{Provider: unready})
	down()
	says("That did not work")
	p.modelPicture("request, nobody hears")
	up()
	behind("at the end")
	c.Close()
	p.until("the app is not in front again", p.inFront)
	p.key("ctrl+comma")
	p.still()
	p.xdo("mousemove", "600", "500", "click", "--repeat", "5", "--delay", "10", "5", "mousemove", "590", "2")
	p.still()
	p.modelPicture("the keys in the settings")

	// Another key, but not the one that the app has for something else, which the window never gets.
	kept := func() string { return p.log("home/.config/swarm-app.json") }
	p.click(changeKey)
	p.key("ctrl+alt+space")
	time.Sleep(500 * time.Millisecond)
	p.modelPicture("a key that is taken")
	if strings.Contains(kept(), "ctrl-alt-space") {
		fail("both keys are the same now")
	}
	p.key("F9")
	p.until("the new key was not kept", func() bool { return strings.Contains(kept(), `"request":"f9"`) })
	p.key("Escape")
	p.set(wire.Hear, wire.VoiceSetting{Provider: voice})
	p.set(wire.Speak, wire.VoiceSetting{Provider: voice, Model: voiceTalk})
	model(strings.TrimSpace(strings.Repeat(endless, 20)))
	c = p.other()
	p.hears(standin.Voice{Words: "go on"})
	n = count()
	p.xdo("keydown", "F9")
	says("Listening")
	p.words <- 2
	says("Listening: go on")
	p.xdo("keyup", "F9")
	p.said(chat, n)
	says("Speaking")
	p.click(endsSign)
	says("away")
	behind("after a click on the sign")
	c.Close()
}
