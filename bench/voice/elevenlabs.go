package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	. "swarm/bench/kit"
	"swarm/bench/services/standin"
	"swarm/internal/prices"
	"swarm/internal/provider/script"
	"swarm/wire"
)

// What only ElevenLabs has: rights of a key, voices of an account, and models that speak in two ways.

const flash = "eleven_flash_v2_5"

// rights are what a limited key can do, and what a person reads about the rest.
func rights() {
	fmt.Println("rights: keys that may not do everything")
	w := begin()
	defer w.end()
	const name = "elevenlabs"
	if p := Must(w.C.Providers(bg))[name]; !strings.Contains(p.About, "Speech to Text, Text to Speech and Voices (Read)") {
		Wrong("before it is connected nobody reads which rights a key needs: %s", p.About)
	}
	if _, err := w.C.SetKey(bg, name, "made-up-wrong"); err == nil || !strings.Contains(err.Error(), "does not accept the key") || strings.Contains(err.Error(), "made-up") {
		Wrong("a wrong key: %v", err)
	}
	for _, f := range []struct {
		lacks, says  string
		hear, speaks bool
	}{
		{"speech_to_text", "Speech to Text", false, true},
		{"text_to_speech", "Text to Speech", true, false},
		{"voices_read", "Voices (Read)", true, false},
		{"speech_to_text text_to_speech", "Speech to Text and Text to Speech", false, false},
	} {
		w.at.Play(name, standin.Voice{Lacks: f.lacks})
		_, err := w.C.SetKey(bg, name, w.at.Key(name))
		if !f.hear && !f.speaks {
			if err == nil || !strings.Contains(err.Error(), f.says) {
				Wrong("a key without %s: %v", f.lacks, err)
			}
			continue
		}
		p := Must(w.C.Providers(bg))[name]
		if err != nil || !p.Ready || len(p.Hears) > 0 != f.hear || len(p.Speaks) > 0 != f.speaks || !strings.Contains(p.Problem, f.says) {
			Wrong("a key without %s: %v, %+v", f.lacks, err, p)
		}
		w.use(wire.Hear, name, "")
		w.use(wire.Speak, name, "")
		hear, speak, _ := w.C.Voice(bg)
		for _, x := range []struct {
			state wire.VoiceState
			can   bool
		}{{hear, f.hear}, {speak, f.speaks}} {
			if x.state.Ready != x.can || !x.can && !strings.Contains(x.state.Problem, f.says) {
				Wrong("a key without %s: %+v", f.lacks, x.state)
			}
		}
		Must(0, w.C.Set(bg, wire.Hear, struct{}{}))
		Must(0, w.C.Set(bg, wire.Speak, struct{}{}))
	}
	w.at.Play(name, standin.Voice{Words: "one"})
	w.connect(name)
	p := Must(w.C.Providers(bg))[name]
	if !p.Ready || p.Problem != "" || !p.VoiceOnly || !slices.Equal(p.Voices, standin.ElevenVoices) || p.Hears[0].ID != "scribe_v3_live" || p.Speaks[0].ID != "eleven_v4_turbo" ||
		slices.ContainsFunc(p.Hears, func(m wire.VoiceModel) bool { return m.ID == "scribe_v3" }) {
		Wrong("with all rights it is %+v", p)
	}
	if err := w.C.Set(bg, wire.InUse, name); err == nil {
		Wrong("a provider with only voice can be in use")
	}
	// A right that is taken away later.
	w.at.Play(name, standin.Voice{Lacks: "speech_to_text text_to_speech"})
	w.use(wire.Hear, name, "")
	if h := w.hear(bg, 0, script.Tone()); kind(h.err) != "sign_in" || !strings.Contains(h.err.Error(), "Speech to Text") {
		Wrong("hearing without the right: %v", h.err)
	}
	for _, model := range []string{"", flash} {
		w.use(wire.Speak, name, model)
		err := w.C.Speak(bg, strings.NewReader("Hello there."), func(wire.VoiceNews) error { return nil })
		if kind(err) != "sign_in" || !strings.Contains(err.Error(), "Text to Speech") {
			Wrong("%q without the right: %v", model, err)
		}
	}
	// The voice of the person, and else the first.
	w.at.Play(name, standin.Voice{})
	for _, model := range []string{"", flash} {
		for voice, want := range map[string]string{"": "voice-one", "voice-two": "voice-two"} {
			Must(0, w.C.Set(bg, wire.Speak, wire.VoiceSetting{Provider: name, Model: model, Voice: voice}))
			Must(0, w.C.Speak(bg, strings.NewReader("Hello."), func(wire.VoiceNews) error { return nil }))
			if all := w.at.Texts(); len(all) == 0 || all[len(all)-1] != name+": "+want+": Hello." {
				Wrong("%q with the voice %q: %q", model, voice, all)
			}
		}
	}
	// More text than goes ahead of the sound, to its end.
	w.use(wire.Speak, name, "")
	long, pcm := strings.Repeat("All of this has to be said. ", 70), []byte{}
	err := w.C.Speak(bg, strings.NewReader(long), func(n wire.VoiceNews) error { pcm = append(pcm, n.Sound...); return nil })
	if got := script.Spoken(pcm); err != nil || strings.TrimSpace(got) != strings.TrimSpace(long) {
		Wrong("%d of %d letters of a long text were spoken: %v", len(got), len(long), err)
	}
	// All was final before the end, and the service has nothing to add.
	w.at.Play(name, standin.Voice{Words: "one", Fault: standin.NoAnswer})
	if h := w.hear(bg, 300*time.Millisecond, script.Tone(), script.Pause(500*time.Millisecond), script.Pause(500*time.Millisecond)); h.err != nil || h.end != wire.Done || h.text != "one" {
		Wrong("without an answer to the end: %+v", h)
	}
}

// elevenSilence is silence, and a text that stops for a while.
func elevenSilence() {
	const name = "elevenlabs"
	w := begin()
	defer w.end()
	sound := [][]byte{script.Tone()}
	for range 400 { // 40 seconds
		sound = append(sound, script.Pause(100*time.Millisecond))
	}
	w.connect(name)
	w.at.Play(name, standin.Voice{Words: "hello"})
	w.use(wire.Hear, name, "")
	w.use(wire.Speak, name, "")
	var wg sync.WaitGroup
	wg.Go(func() {
		began := time.Now()
		h := w.hear(bg, 100*time.Millisecond, sound...)
		if took := time.Since(began); h.err != nil || h.end != wire.Silence || h.text != "hello" || took < 29*time.Second || took > 35*time.Second {
			Wrong("%s: after silence it ended in %v with %+v", name, took, h)
		}
	})
	wg.Go(func() { // the text stops for longer than the service waits
		in, out := io.Pipe()
		go func() {
			io.WriteString(out, "Wait a moment ")
			time.Sleep(25 * time.Second)
			io.WriteString(out, "for me.")
			out.Close()
		}()
		var pcm []byte
		err := w.C.Speak(bg, in, func(n wire.VoiceNews) error { pcm = append(pcm, n.Sound...); return nil })
		if got := script.Spoken(pcm); err != nil || got != "Wait a moment for me." {
			Wrong("%s: a text with a long pause: %q, %v", name, got, err)
		}
	})
	wg.Wait()
	w.at.Play(name, standin.Voice{Fault: script.Silent})
	wg.Go(func() {
		if h := w.hear(bg, 0, script.Tone()); kind(h.err) != "busy" {
			Wrong("%s says nothing when hearing: %+v", name, h)
		}
	})
	wg.Go(func() {
		began := time.Now()
		if err := w.C.Speak(bg, strings.NewReader("Hello there."), func(wire.VoiceNews) error { return nil }); kind(err) != "busy" || time.Since(began) > 35*time.Second {
			Wrong("%s says nothing when speaking: %v after %v", name, err, time.Since(began))
		}
	})
	wg.Wait()
}

// elevenCost is by the minute and by the letter.
func (w *world) elevenCost() {
	const name = "elevenlabs"
	w.connect(name)
	w.use(wire.Hear, name, "")
	w.hear(bg, 0, script.Tone(), script.Pause(3900*time.Millisecond))
	text := "Exactly this is what it says."
	want := *prices.List()[name].Hear.Models["scribe_v3_live"].Rates[0].Minute * 4 / 60
	for _, model := range []string{"eleven_v4_turbo", flash} {
		w.use(wire.Speak, name, model)
		Must(0, w.C.Speak(bg, strings.NewReader(text), func(wire.VoiceNews) error { return nil }))
		want += *prices.List()[name].Speak.Models[model].Rates[0].Characters * float64(len(text)) / 1e6
	}
	for _, u := range Must(w.C.Usage(bg, "provider")) {
		if u.Group["provider"] == name && (u.Steps != 3 || u.Unpriced != 0 || u.Cost < int64(want*1e9)-3 || u.Cost > int64(want*1e9)+3) {
			Wrong("cost: %s cost %d in %d steps, not %v dollars", name, u.Cost, u.Steps, want)
		}
	}
}
