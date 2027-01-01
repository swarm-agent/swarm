package main

import (
	"fmt"
	"strings"
	"sync"
	"time"

	. "swarm/bench/kit"
	"swarm/bench/services/standin"
	"swarm/internal/provider/script"
	"swarm/wire"
)

// lates is how late the microphone is while somebody lets go of the key right after the last word: 985 and 780 ms were measured
// with a real one over the network, and the app allows for 1500.
var lates = []time.Duration{0, 780 * time.Millisecond, 985 * time.Millisecond, 1500 * time.Millisecond}

func (r *run) letsGo(late time.Duration) {
	name := fmt.Sprintf("%d ms late: ", late.Milliseconds())
	newRun(r.tmp).all(name, []doing{
		{"first start", (*person).firstStart},
		{"first project", (*person).firstProject},
		{"let go after the last word", func(p *person) { p.letsGo(name, late) }},
		{"close the window", (*person).closes},
	}, "")
}

func (p *person) letsGo(name string, late time.Duration) {
	const (
		begins = 500 * time.Millisecond // from the key until they speak
		short  = 400 * time.Millisecond // a pause between two parts of a sentence
		after  = 100 * time.Millisecond // from the last word until they let go
	)
	p.late.Store(int64(late))
	need(p.C.SetKey(bg, voice, p.good))
	p.set(wire.Hear, wire.VoiceSetting{Provider: voice})
	p.set(wire.Speak, wire.VoiceSetting{Provider: voice, Model: voiceTalk})
	p.set("orchestrator", plays("Good."))
	chat := need(p.C.Companion(bg)).Session.ID
	time.Sleep(late + time.Second) // what the microphone heard before is gone

	// Each word is a voice of 0.2 seconds. The service hears one word for each, so a word that is missing at the end was lost,
	// and one too many was Swarm's.
	const all = "what is running right now and is anything waiting for me today then"
	says := func(what string, parts ...int) {
		n, words := p.count(chat), 0
		p.hears(standin.Voice{Words: all, Drawl: 3}) // Swarm's voice is as loud as words then
		var sound []byte
		for i, many := range parts {
			if i > 0 {
				sound = append(sound, script.Pause(short-between)...)
			}
			for range many {
				sound = append(append(sound, syllable()...), script.Pause(between)...)
			}
			words += many
		}
		long := time.Duration(len(sound)/2)*time.Second/script.HearRate - between
		at := len(p.log("app.log"))
		p.off.Store(p.echo.Load() > 0)
		p.xdo("keydown", "ctrl", "keydown", "alt", "keydown", "Return")
		pressed := time.Now()
		if p.echo.Load() > 0 {
			p.until("the microphone is not on", func() bool { return strings.LastIndex(p.log("app.log"), "request Listening") > at })
			time.Sleep(200 * time.Millisecond) // a real loudspeaker is silent at once, and the pipe of this one is not
			p.off.Store(false)
		}
		time.Sleep(time.Until(pressed.Add(begins)))
		p.sounds <- sound
		time.Sleep(long + after)
		go p.xdo("keyup", "Return", "keyup", "alt", "keyup", "ctrl")
		let := time.Now()
		m := p.said(chat, n)
		took := time.Since(let)
		if want := strings.Join(strings.Fields(all)[:words], " "); m.Text != want {
			Wrong("%s%s: %q arrived in place of %q", name, what, m.Text, want)
		}
		Number(name+what+", let go to sent, s", took.Seconds(), 0)
	}
	quiet := func() {
		p.until("the request is not over", func() bool { return strings.HasSuffix(p.log("app.log"), "request away") })
		time.Sleep(late + 300*time.Millisecond)
	}
	says("first request", 9)
	quiet()
	says("pause near the end", 5, 2)
	quiet()
	says("one word", 1)
	quiet()

	// The person hears Swarm, and the microphone does too. It only runs while somebody listens.
	p.echo.Store(60)
	need(p.C.SetModel(bg, chat, plays(strings.TrimSpace(strings.Repeat(endless, 20)))))
	says("before a long answer", 3)
	before := p.played.loud()
	p.until("nothing is read aloud", func() bool { return p.played.loud() > before+3*script.SpeakRate/4 })
	need(p.C.SetModel(bg, chat, plays("Good.")))
	says("cuts Swarm off", 4)
	p.until("the request is not over", func() bool { return strings.HasSuffix(p.log("app.log"), "request away") })
	says("one word right after Swarm", 1)
	quiet()
}

// allLate does it with each in a window of its own, at the same time.
func (r *run) allLate() {
	var beside sync.WaitGroup
	for _, late := range lates {
		beside.Go(func() { r.letsGo(late) })
	}
	beside.Wait()
}
