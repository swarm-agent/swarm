package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	"swarm/bench/services/standin"
	"swarm/client"
	"swarm/internal/provider"
	"swarm/internal/provider/script"
	"swarm/wire"
)

const (
	about  = "A warm and slightly playful voice, middle aged, at an easy pace."
	sample = "Good to hear from you, let us see what is new. Good to hear from you, let us see what is new. Good to hear from you, let us see what is new."
)

func voiceCall(in map[string]any) []provider.Call {
	return []provider.Call{{Name: "voice", Input: Must(json.Marshal(in))}}
}

var makes = voiceCall(map[string]any{"do": "make", "description": about, "text": sample})

func saves(n int, name string) []provider.Call {
	return voiceCall(map[string]any{"do": "save", "number": n, "name": name})
}

// maker lets the companion make voices when it is asked. last is what the tool said last.
func (w *world) maker() (id string, last func() string, ask func(what string, calls []provider.Call, want ...string)) {
	id = Must(w.C.Companion(bg)).Session.ID
	Must(w.C.SetModel(bg, id, wire.Agent{Model: "script/calls=1&tokens=1&rate=1000"}))
	last = func() string { // what the tool said last
		text := ""
		for _, m := range Must(w.C.Messages(bg, id, 0, 1000)) {
			if m.Role == "tools" {
				text = m.Text
			}
		}
		return text
	}
	ask = func(what string, calls []provider.Call, want ...string) {
		Must(w.C.Send(bg, id, "", script.Calls(calls)))
		w.WaitIdle(20 * time.Second)
		for _, x := range want {
			if got := last(); !strings.Contains(got, x) {
				Wrong("%s: %q is not in the answer: %s", what, x, got)
			}
		}
	}
	return
}

// made is a new voice: the companion has some made, saves one after a restart, and Swarm speaks with it in place of another provider.
func made() {
	fmt.Println("made: a voice from words, saved and spoken with")
	w := begin()
	defer firstVoice()
	defer w.end()
	const name = "elevenlabs"
	id, last, ask := w.maker()
	ask("without a key", makes, "There is no key for ElevenLabs", "Voice Generation")
	w.connect("played")
	w.use(wire.Speak, "played", "")
	for _, f := range []struct {
		voice standin.Voice
		want  string
	}{
		{standin.Voice{Lacks: "voice_generation"}, "does not have the right Voice Generation"},
		{standin.Voice{Fault: script.Unpaid}, "credits at ElevenLabs are not enough"},
		{standin.Voice{Fault: standin.NoPlan}, "another plan"},
	} {
		w.at.Play(name, standin.Voice{Lacks: f.voice.Lacks})
		w.connect(name)
		if p := Must(w.C.Providers(bg))[name]; !p.Ready || p.Problem != "" || len(p.Speaks) == 0 || len(p.Hears) == 0 {
			Wrong("without what a new voice needs it is %+v", p)
		}
		w.at.Play(name, f.voice)
		ask(f.want, makes, f.want)
	}
	w.at.Play(name, standin.Voice{})
	ask("voices", makes, "![Voice 1](voices/voice-1.wav)", "![Voice 3](voices/voice-3.wav)")
	wav, err := os.ReadFile(filepath.Join(w.Dir, "files", "voices", "voice-2.wav"))
	le := binary.LittleEndian
	if err != nil || len(wav) < 44 || !bytes.HasPrefix(wav, []byte("RIFF")) || le.Uint16(wav[20:]) != 1 || le.Uint16(wav[22:]) != 1 || le.Uint32(wav[24:]) != 24000 || le.Uint16(wav[34:]) != 16 || int(le.Uint32(wav[40:])) != len(wav)-44 || script.Spoken(wav[44:]) != sample {
		Wrong("the file of a voice is not what it should be: %d bytes, %v", len(wav), err)
	}
	if got := w.setting(wire.Speak); got.Provider != "played" {
		Wrong("before one is saved, %+v speaks", got)
	}
	w.End(syscall.SIGKILL)
	w.Start()
	w.at.Play(name, standin.Voice{Lacks: "voices_write"})
	ask("saving without the right", saves(2, "Sunny"), "does not have the right Voices (Write)")
	w.at.Play(name, standin.Voice{})
	ask("a name that is taken", saves(2, "one"), "already")
	ask("one that is not there", saves(9, "Sunny"), "there is no voice 9")
	ask("saving", saves(2, "Sunny"), `"Sunny" is saved`)
	voices := Must(w.C.Providers(bg))[name].Voices
	if n := len(voices); n != 3 || voices[n-1].ID != "saved-made-2" || voices[n-1].Name != "Sunny" {
		Wrong("the list of voices has %+v", voices)
	}
	ask("saving again", saves(2, "Sunny"), `"Sunny" is saved`)
	if n := len(Must(w.C.Providers(bg))[name].Voices); n != 3 {
		Wrong("saving twice made %d voices", n)
	}
	speaks := func() {
		Must(0, w.C.Speak(bg, strings.NewReader("Hello."), func(wire.VoiceNews) error { return nil }))
		if all := w.at.Texts(); len(all) == 0 || all[len(all)-1] != name+": saved-made-2: Hello." {
			Wrong("it was spoken as %q", all)
		}
	}
	speaks()
	w.End(syscall.SIGTERM)
	w.Start()
	speaks()
	var list []wire.Setting
	Must(0, w.C.Settings(bg, &list))
	for _, s := range list {
		if strings.Contains(string(s.Value), "made-1") {
			Wrong("clients get the setting %s", s.Key)
		}
	}

	// News is no reason.
	v := url.Values{"rate": {"1000"}, "tokens": {"1"}, "do": {script.Calls(makes)}}
	Must(w.C.SetModel(bg, id, wire.Agent{Model: "script/" + v.Encode()}))
	Must(client.AsCompanion{C: w.C}.Start(bg, wire.NewThread{Title: "a thread", Text: "hello", Model: "script/tokens=1&rate=1000"}))
	for end := time.Now().Add(20 * time.Second); !strings.Contains(last(), "did not begin this turn"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			Wrong("in a turn that news began the tool said %s", last())
			break
		}
	}
	if _, err := os.Stat(filepath.Join(w.Dir, "files", "voices", "voice-4.wav")); err == nil {
		Wrong("news made voices")
	}
	w.WaitIdle(20 * time.Second)
}

// firstVoice is an account without any voice, to which voices come as MP3: one is made, saved and spoken with, also from a file that
// could not be turned into a WAV.
func firstVoice() {
	fmt.Println("made: the first voice of an account, from MP3")
	w := begin()
	defer w.end()
	const name = "elevenlabs"
	_, _, ask := w.maker()
	speaks := func(voice string) {
		Must(0, w.C.Speak(bg, strings.NewReader("Hello."), func(wire.VoiceNews) error { return nil }))
		if all := w.at.Texts(); len(all) == 0 || all[len(all)-1] != name+": "+voice+": Hello." {
			Wrong("it was spoken as %q, not with %s", all, voice)
		}
	}
	w.at.Play(name, standin.Voice{Empty: true, Fault: standin.AsMP3})
	w.connect(name)
	if p := Must(w.C.Providers(bg))[name]; !p.Ready || len(p.Voices)+len(p.Speaks) != 0 {
		Wrong("an account without a voice is %+v", p)
	}
	ask("voices as MP3", makes, "![Voice 1](voices/voice-1.wav)", "![Voice 3](voices/voice-3.wav)")
	wav, err := os.ReadFile(filepath.Join(w.Dir, "files", "voices", "voice-1.wav"))
	if rate, hertz, seconds := heardIn(wav); err != nil || rate != 44100 || hertz < 435 || hertz > 445 || seconds < 0.6 || seconds > 0.7 {
		Wrong("the MP3 became a sound of %v Hz for %v seconds at %d, %v", hertz, seconds, rate, err)
	}
	ask("saving the first", saves(1, "First"), `"First" is saved`, "speaks with it")
	speaks("saved-made-1")
	w.at.Play(name, standin.Voice{Empty: true, Fault: standin.BrokenMP3})
	ask("voices that cannot be turned", makes, "![Voice 4](voices/voice-4.mp3)", "another program", filepath.Join(w.Dir, "files", "voices"))
	if b, err := os.ReadFile(filepath.Join(w.Dir, "files", "voices", "voice-4.mp3")); err != nil || !bytes.HasPrefix(b, []byte("ID3")) {
		Wrong("the MP3 was not kept: %q, %v", b, err)
	}
	w.at.Play(name, standin.Voice{Empty: true})
	ask("saving one of them", saves(4, "Second"), `"Second" is saved`)
	w.End(syscall.SIGTERM)
	w.Start()
	speaks("saved-made-4")
}

// heardIn measures the tone in a WAV with 16 bit and one channel, away from its ends.
func heardIn(wav []byte) (rate int, hertz, seconds float64) {
	le := binary.LittleEndian
	if len(wav) < 46 || le.Uint16(wav[22:]) != 1 || le.Uint16(wav[34:]) != 16 {
		return
	}
	rate, wav = int(le.Uint32(wav[24:])), wav[44:]
	at := func(i int) int16 { return int16(le.Uint16(wav[2*i:])) }
	n, ups := len(wav)/2, 0
	for i := n/4 + 1; i < n*3/4; i++ {
		if at(i-1) < 0 && at(i) >= 0 {
			ups++
		}
	}
	return rate, float64(ups) * float64(rate) / float64(n/2), float64(n) / float64(rate)
}
