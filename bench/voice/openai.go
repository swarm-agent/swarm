package main

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	. "swarm/bench/kit"
	"swarm/bench/services/standin"
	"swarm/internal/prices"
	"swarm/internal/provider/script"
	"swarm/wire"
)

// openai is what only OpenAI has: Swarm ends the turns, a session ends after some time, and a plan hears nothing.
func openai() {
	fmt.Println("openai: turns, sessions that end, a silent service and the cost")
	w := begin()
	defer w.end()
	w.connect("openai")
	all := Must(w.C.Providers(bg))
	if p := all["openai"]; strings.Join(p.Can, " ") != "hear" || len(p.Hears) != 1 || !p.Hears[0].Recommended || len(p.Speaks) != 0 {
		Wrong("OpenAI can %q, with %+v and %+v", p.Can, p.Hears, p.Speaks)
	}
	if p, ok := all["chatgpt"]; !ok || len(p.Can) != 0 || len(p.Hears) != 0 {
		Wrong("the ChatGPT plan offers to hear: %+v", p)
	}
	if err := w.C.Set(bg, wire.Hear, wire.VoiceSetting{Provider: "chatgpt"}); err == nil {
		Wrong("the ChatGPT plan can be chosen to hear")
	}
	w.use(wire.Hear, "openai", "")

	// As from a microphone. Words of the second turn come before the first one is final.
	const piece = 20 * time.Millisecond
	live := func(sound ...[]byte) (pieces [][]byte) {
		for _, s := range sound {
			for n := 2 * int(piece*script.HearRate/time.Second); len(s) > 0; s = s[min(n, len(s)):] {
				pieces = append(pieces, s[:min(n, len(s))])
			}
		}
		return pieces
	}
	tone, gap := script.Tone(), script.Pause(100*time.Millisecond)
	w.at.Play("openai", standin.Voice{Words: "one two für four"})
	sound := live(tone, gap, tone, script.Pause(700*time.Millisecond), tone, gap, tone, script.Pause(1200*time.Millisecond))
	h := w.hear(bg, piece, sound...)
	if h.err != nil || h.end != wire.Done || h.text != "one two für four" || h.guess != "" || h.finals < 2 {
		Wrong("two turns: %+v", h)
	}
	seconds := 0.0
	for _, p := range sound {
		seconds += float64(len(p)) / 2 / script.HearRate
	}
	want := int64(math.Round(*prices.List()["openai"].Hear.Models["gpt-live-transcribe"].Rates[0].Minute * seconds / 60 * 1e9))
	if u := Must(w.C.Usage(bg, "provider")); len(u) != 1 || u[0].Steps != 1 || math.Abs(float64(u[0].Cost-want)) > 1 {
		Wrong("%v seconds cost %+v, not %d", seconds, u, want)
	}

	// Sessions end while somebody speaks. Each word is there once.
	w.at.Play("openai", standin.Voice{Fault: standin.Expire})
	const tones = 16
	var long [][]byte
	for range tones {
		long = append(long, live(tone, script.Pause(900*time.Millisecond))...)
	}
	h = w.hear(bg, piece, long...)
	got, before, word, number := strings.Fields(h.text), 0, 0, 0
	for _, g := range got {
		session := 0
		n, _ := fmt.Sscanf(g, "s%dw%d", &session, &word)
		if session != before {
			if session < before {
				Wrong("the sessions are not in their order: %s", h.text)
			}
			before, number = session, 0
		}
		if number++; n != 2 || word != number {
			Wrong("a word is not where it belongs: %s", h.text)
			break
		}
	}
	if h.err != nil || h.end != wire.Done || len(got) != tones || strings.Count(h.text, "w1 ") < 3 {
		Wrong("%d words in sessions that end: %+v", tones, h)
	}

	// Nobody speaks, and a service that says nothing.
	w.at.Play("openai", standin.Voice{Words: "hello"})
	var wg sync.WaitGroup
	quiet := live(script.Pause(35 * time.Second))
	began := time.Now()
	wg.Go(func() {
		if h := w.hear(bg, piece, append(live(tone), quiet...)...); h.err != nil || h.end != wire.Silence || h.text != "hello" {
			Wrong("after silence: %+v after %v", h, time.Since(began))
		}
	})
	time.Sleep(time.Second)
	w.at.Play("openai", standin.Voice{Fault: script.Silent})
	if h := w.hear(bg, 0, tone); kind(h.err) != "busy" || time.Since(began) > 15*time.Second {
		Wrong("a silent service: %+v after %v", h, time.Since(began))
	}
	wg.Wait()
	w.hangsUp("openai", "silence", time.Now())
}
