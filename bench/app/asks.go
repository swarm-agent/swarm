package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	"swarm/bench/services/standin"
	"swarm/client"
	"swarm/wire"
)

// asksInVoice has questions of two computers that come in voice mode: each is said once, and what the person says to it goes to the one who asked.
func (r *run) asksInVoice(pictures string) {
	defer r.end()
	p := r.sit()
	p.all, p.step = pictures, "questions in voice mode"
	p.swarm = filepath.Join(p.home, ".swarm")
	need(0, os.Mkdir(p.path("way"), 0o700))
	program(p.path("bin", "ssh"), `echo "swarm-zone +0000"
echo "swarm-home `+p.home+`"
echo swarm-link
exec "`+Bin+`" link --dir "`+p.path("way")+`"`)
	here, box := p.serves(p.swarm, heyHere), p.serves(p.path("box"), heyBox)
	p.C = here.C
	defer distance(p.path("way", "swarm.sock"), filepath.Join(box.Dir, "swarm.sock")).Close()
	began := time.Now()
	if !p.try(func() { p.answersAloud(box.C) }) {
		p.keepFailed()
	}
	Number(p.step+", s", time.Since(began).Seconds(), 0)
	if strings.Contains(p.log("app.log"), "panicked") {
		Wrong("the app's log has a panic: %s", last(p.log("app.log")))
	}
	here.End(syscall.SIGTERM)
	box.End(syscall.SIGTERM)
}

func (p *person) answersAloud(box *client.Client) {
	need(p.C.SetKey(bg, voice, p.good))
	p.set(wire.Hear, wire.VoiceSetting{Provider: voice})
	p.set(wire.Speak, wire.VoiceSetting{Provider: voice, Model: voiceTalk})
	story := strings.TrimSpace(strings.Repeat(endless, 6))
	p.set("orchestrator", plays(story))
	shop, garden := need(p.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "Shop"})).ID, need(box.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "Garden"})).ID
	ask := func(c *client.Client, from, text, first, second string, offer bool) string {
		return need(c.Ask(bg, wire.NewQuestion{From: from, Text: text, Choices: []string{first, second}, Offer: offer, Waits: !offer})).ID
	}
	find := func(c *client.Client, id string) wire.Question {
		list, _, err := c.Questions(bg)
		all := need(list, err)
		return all[slices.IndexFunc(all, func(q wire.Question) bool { return q.ID == id })]
	}
	answered := func(c *client.Client, id string, choice int, text string) {
		p.until("the answer "+text+" did not arrive", func() bool { return find(c, id).Status == wire.QuestionAnswered })
		if a := find(c, id).Answer; a.By != wire.ByPerson || a.Choice != choice || a.Text != text {
			fail("%q was to be the answer, and it is %+v", text, a)
		}
	}
	once := func(text string) {
		if n := strings.Count(p.out(), tight(text)); n != 1 {
			fail("%q was said %d times: %q", text, n, p.out())
		}
	}

	need(0, os.Mkdir(p.home+"/shop", 0o755))
	p.git("init", "-q", "-b", "main")
	p.git("commit", "-q", "--allow-empty", "-m", "first")
	need(p.C.CreateProject(bg, wire.Project{Name: "Shop", Folders: []string{p.home + "/shop"}}))
	need(0, os.MkdirAll(filepath.Join(p.home, ".config"), 0o700))
	need(0, os.WriteFile(filepath.Join(p.home, ".config", "swarm-app.json"), []byte(`{"servers": ["`+named+`"], "threads": ""}`), 0o600))
	p.human.Store(true) // the app asks whether it was a voice
	p.echo.Store(20)    // and the microphone hears the loudspeaker
	p.begins()
	p.until("the app did not connect to the server", func() bool { return need(box.Status(bg)).Clients > 0 })
	p.key("ctrl+n")
	p.still()
	p.hears(standin.Voice{Words: "hello there a new one use last year's seeds yes tell me about tea no yes"})
	p.click(p.voiceButton())
	p.listens()
	old := len(p.sessions())
	p.words <- 2
	p.until("no thread was begun", func() bool { return len(p.sessions()) > old })
	chat := p.sessions()[slices.IndexFunc(p.sessions(), func(s wire.Session) bool { return s.ID != shop && s.Kind == wire.Chat })].ID

	// It waits until the answer that is read is over.
	p.speaksNow()
	bank := ask(p.C, shop, "Which bank?", "The one you have", "A new one", false)
	const asksBank = "Shop asks: Which bank? The one you have, or A new one?"
	p.hearsOut("the first question", asksBank)
	if !strings.HasPrefix(p.out(), tight(story)+tight(asksBank)) {
		fail("the question came into the answer: %q", p.out())
	}
	p.listens()
	p.modelPicture("a question was asked")
	n := p.count(chat)
	need(p.C.SetModel(bg, chat, plays("Good.")))
	p.words <- 3
	p.hearsOut("what was understood", "Your answer to Shop: A new one.")
	answered(p.C, bank, 2, "A new one")
	once(asksBank)

	// Own words, to another computer.
	seeds := ask(box, garden, "Which seeds?", "Peas", "Beans", false)
	p.hearsOut("the question of the server", "Garden on box asks: Which seeds? Peas, or Beans?")
	p.listens()
	p.words <- 4
	p.hearsOut("whether that is the answer", "Is that your answer to Garden on box?")
	p.listens()
	if find(box, seeds).Status != wire.QuestionOpen {
		fail("the words went before the person said that they are the answer")
	}
	p.words <- 1
	answered(box, seeds, 0, "use last year's seeds")
	if p.count(chat) != n {
		fail("an answer to a question was sent to the thread too")
	}

	// One that is answered before it is said never is. Something else is no answer.
	p.listens()
	gone := ask(p.C, shop, "Which box?", "Red", "Blue", false)
	need(p.C.AnswerQuestion(bg, gone, wire.NewAnswer{Choice: 1}))
	name := ask(p.C, shop, "Which name?", "Tea house", "Tea room", false)
	p.hearsOut("the next question", "Shop asks: Which name? Tea house, or Tea room?")
	p.listens()
	p.words <- 4
	p.hearsOut("whether that is the answer", "Is that your answer to Shop?")
	p.listens()
	p.words <- 1
	if m := p.said(chat, n); m.Text != "tell me about tea" || !m.Spoken {
		fail("what was no answer arrived as %+v", m)
	}
	p.hearsOut("the answer of the thread", "Good.")
	if find(p.C, name).Status != wire.QuestionOpen {
		fail("something else was taken for an answer: %+v", find(p.C, name))
	}
	need(p.C.AnswerQuestion(bg, name, wire.NewAnswer{Choice: 1}))

	// An offer holds up nobody. A yes to a question allows no command.
	ask(p.C, shop, "The till works.", "Test it", "Ship it", true)
	const offers = "What next in Shop? The till works. Test it, or Ship it?"
	p.hearsOut("the offer", offers)
	done := filepath.Join(p.home, "door")
	p.set("tasks", plays("Open.", call("bash", in{"command": "touch " + done + " # RISKY"})))
	task := need(p.C.StartTask(bg, wire.NewTask{Chat: chat, Project: "Shop", Title: "Door", Brief: "Open it"}))
	p.hearsOut("that a command waits", "A command waits for your OK, in the task Door.")
	open := ask(p.C, shop, "Open on Sunday?", "Yes, all day", "No", false)
	p.hearsOut("the question after the offer", "Shop asks: Open on Sunday? Yes, all day, or No?")
	p.listens()
	p.words <- 1
	answered(p.C, open, 1, "Yes, all day")
	if _, err := os.Stat(done); err == nil || need(p.C.Session(bg, task.ID)).Asks == nil {
		fail("a spoken yes allowed the command")
	}
	once(offers)
	once(asksBank)
	if strings.Contains(p.out(), tight("Which box?")) {
		fail("a question was asked that was answered already")
	}
	p.key("Escape")
	p.isThread()
}
