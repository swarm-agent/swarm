package main

import (
	"fmt"
	"image"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	"swarm/bench/services/standin"
	"swarm/internal/provider"
	"swarm/wire"
)

const (
	warm    = "A warm and playful voice, middle aged, at an easy pace. Perfect audio quality."
	deeper  = "A deep and warm voice with a smile in it, older, slow. Perfect audio quality."
	warmly  = "Good to hear from you. I had a look around while you were away, and there is something nice to tell you about."
	deeply  = "There you are. Sit down for a moment, and I will tell you slowly what happened here since we talked the last time."
	asWarm  = "Make your voice warmer and a bit playful."
	asDeep  = "Nice, but I want something different: deeper and slower."
	before  = "I speak as before."
	isSaved = "From now on you hear me with this voice."
	later   = "Good morning, and this is still my voice."
)

// makesVoice is a person who has the companion make its voice: they hear one of the three, want others, and pick one of these in voice
// mode. What counts is what the stand-in was asked, and what came out of the loudspeaker.
func (r *run) makesVoice(pictures string) {
	defer r.end()
	p := r.sit()
	p.all, p.step = pictures, "a new voice"
	p.swarm = filepath.Join(p.home, ".swarm")
	here := p.serves(p.swarm, "Hello.")
	p.C = here.C
	if !p.try(func() { p.hasVoiceMade(here) }) {
		p.keepFailed()
	}
	if strings.Contains(p.log("app.log"), "panicked") {
		Wrong("the app's log has a panic: %s", last(p.log("app.log")))
	}
	if _, wrong := p.shop.Seen(); len(wrong) > 0 {
		Wrong("the stand-in says: %q", wrong)
	}
	here.End(syscall.SIGTERM)
}

// showsVoices is an answer with the cards of three voices.
func showsVoices(first int) string {
	text := "Here are three."
	for n := first; n < first+3; n++ {
		text += fmt.Sprintf("\n\n![Voice %d](voices/voice-%d.wav)", n, n)
	}
	return text + "\n\nWhich one do you want, or what should be different?"
}

// readsLast clicks the button below the last answer.
func (p *person) readsLast() {
	p.still()
	lines := image.Rect(reply.Min.X-8, middle.Min.Y, reply.Min.X+70, p.view.Max.Y-126)
	p.played.clear()
	p.click(image.Pt(lines.Min.X+30, p.bottom(lines)-7))
}

// spokenWith says that all that was read aloud since then has this voice, and that something was.
func (p *person) spokenWith(since int, id string) {
	texts := p.shop.Texts()[since:]
	if len(texts) == 0 || slices.ContainsFunc(texts, func(t string) bool { return !strings.HasPrefix(t, voice+": "+id+": ") }) {
		fail("the voice was not %s: ElevenLabs was asked for %q", id, texts)
	}
	fmt.Printf("  ElevenLabs was asked to speak: %q\n", texts)
}

// hasNoVoice reads aloud with an account that has no voice yet.
func (p *person) hasNoVoice() {
	above := p.composer()
	above = image.Rect(above.Min.X, above.Min.Y-70, above.Max.X, above.Min.Y-4)
	for i, who := range []wire.VoiceSetting{{Provider: voice}, {Provider: voice, Model: voiceTalk}} {
		p.set(wire.Speak, who)
		_, speak, err := p.C.Voice(bg)
		if need(0, err); speak.Ready || !strings.Contains(speak.Problem, "no voice") || !strings.Contains(speak.Problem, "Ask the companion to make one") {
			fail("without a voice it is %+v", speak)
		}
		if i == 0 {
			fmt.Printf("  without a voice: %s\n", speak.Problem)
		}
		p.still()
		was := p.look()
		p.readsLast()
		p.until("the window does not say why nothing is read aloud", func() bool { return p.look().changed(was, above) > 200 })
		p.modelPicture(fmt.Sprintf("1 no voice yet, %d", i+1))
		was = p.look()
		p.press("to choose who speaks", above)
		p.shows("the settings", page, was)
		p.still()
		p.modelPicture(fmt.Sprintf("1 no voice yet, settings, %d", i+1))
		p.key("Escape")
		p.until("Escape does not lead back from the settings", p.companionOpen)
	}
	if n := len(p.shop.Texts()); n != 0 {
		fail("without a voice something was spoken")
	}
}

// hearsVoice clicks a card and hears the voice with this number say the whole of it.
func (p *person) hearsVoice(card image.Point, n int, text, picture string) {
	p.played.clear()
	p.click(card)
	time.Sleep(1500 * time.Millisecond)
	p.modelPicture(picture)
	p.hearsLong(fmt.Sprintf("voice %d", n), fmt.Sprintf("%d. %s", n, text))
	time.Sleep(500 * time.Millisecond)
	if got := tight(p.slow()); got != tight(fmt.Sprintf("%d. %s", n, text)) {
		fail("more than voice %d was heard: %q", n, got)
	}
	fmt.Printf("  the loudspeaker said: %q\n", p.slow())
}

// asksForVoices writes to the companion, which has three made, and waits for their cards.
func (p *person) asksForVoices(text string, wish string, first, cards int) []image.Point {
	made := len(p.shop.Wishes())
	description, sample, _ := strings.Cut(wish, "|")
	p.acts([][][]provider.Call{{{call("voice", in{"do": "make", "description": description, "text": sample})}}}, showsVoices(first))
	p.asksCompanion(text, showsVoices(first))
	want := "make: " + description + " It says: " + sample
	if got := p.shop.Wishes()[made:]; !slices.Equal(got, []string{want}) {
		fail("ElevenLabs was asked to make %q", got)
	}
	fmt.Printf("  ElevenLabs was asked: %q\n", want)
	return p.playButtons(cards)
}

func (p *person) hasVoiceMade(here *Swarm) {
	account := standin.Voice{Words: "the second one please", Drawl: drawl, Count: true}
	empty := account
	empty.Empty = true
	p.hears(empty)
	need(p.C.SetKey(bg, voice, p.good))
	p.hasShop()
	need(p.C.CreateProject(bg, wire.Project{Name: "Shop", Folders: []string{p.home + "/shop"}})) // so it is no first start
	p.begins()
	id := p.companionID()
	if !p.companionOpen() {
		p.click(center(companionIcon))
	}
	p.acts(nil, before)
	p.asksCompanion("How do you sound?", before)
	p.resize(width, screenHeight) // not before: until something was said the companion moves in the middle
	p.hasNoVoice()

	// An account with voices, and the first of them speaks.
	p.hears(account)
	need(p.C.SetKey(bg, voice, p.good))
	p.set(wire.Speak, wire.VoiceSetting{Provider: voice})
	time.Sleep(time.Second)
	p.readsLast()
	p.hearsLong("the answer", before)
	p.spokenWith(0, standin.ElevenVoices[0].ID)

	cards := p.asksForVoices(asWarm, warm+"|"+warmly, 1, 3)
	p.modelPicture("2 three voices")
	p.hearsVoice(cards[0], 1, warmly, "3 the first one plays")
	cards = p.asksForVoices(asDeep, deeper+"|"+deeply, 4, 6)
	p.modelPicture("4 three others")
	p.hearsVoice(cards[4], 5, deeply, "5 the second of the others plays")

	// They say which one, and hear the answer to that with the new voice.
	p.acts([][][]provider.Call{{{call("voice", in{"do": "save", "number": 5, "name": "Honey"})}}}, isSaved)
	p.human.Store(true)
	n, since := p.count(id), len(p.shop.Texts())
	p.played.clear()
	p.click(p.voiceButton())
	p.listens()
	time.Sleep(500 * time.Millisecond)
	p.modelPicture("6 voice mode, before the pick")
	p.words <- 4
	if m := p.said(id, n); m.Text != account.Words || !m.Spoken {
		fail("the pick arrived as %+v", m)
	}
	p.speaksNow()
	time.Sleep(time.Second)
	p.modelPicture("7 the answer with the new voice")
	p.hearsLong("the answer to the pick", isSaved)
	if got := p.shop.Wishes(); got[len(got)-1] != "save: made-5 as Honey" || len(got) != 3 {
		fail("ElevenLabs was asked for %q", got)
	}
	fmt.Printf("  ElevenLabs was asked: %q\n", p.shop.Wishes()[2])
	p.spokenWith(since, "saved-made-5")
	p.listens()
	p.key("Escape")
	p.isThread()
	p.still()
	p.modelPicture("8 what the conversation has")

	p.quits()
	here.End(syscall.SIGTERM)
	here.Start()
	p.C = here.C
	since = len(p.shop.Texts())
	p.begins()
	p.resize(width, screenHeight)
	if !p.companionOpen() {
		p.click(center(companionIcon))
	}
	p.readsLast()
	time.Sleep(1500 * time.Millisecond)
	p.modelPicture("9 read aloud after a restart")
	p.hearsLong("the answer after a restart", isSaved)
	p.spokenWith(since, "saved-made-5")
	p.acts(nil, later)
	n, since = p.count(id), len(p.shop.Texts())
	p.played.clear()
	p.click(p.voiceButton())
	p.listens()
	p.words <- 4
	p.said(id, n)
	p.speaksNow()
	time.Sleep(time.Second)
	p.modelPicture("10 voice mode after a restart")
	p.hearsLong("the answer in voice mode after a restart", later)
	p.spokenWith(since, "saved-made-5")
	p.listens()
	p.key("Escape")
	p.isThread()
	p.resize(width, height)
	p.goTo("settings", toSettings)
	p.wheel("5", 32) // down to the voice
	p.still()
	p.modelPicture("11 the voice in the settings")
}
