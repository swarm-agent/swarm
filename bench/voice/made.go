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

// made is a new voice: the companion has some made, saves one after a restart, and Swarm speaks with it in place of another provider.
func made() {
	fmt.Println("made: a voice from words, saved and spoken with")
	w := begin()
	defer w.end()
	const name = "elevenlabs"
	about, sample := "A warm and slightly playful voice, middle aged, at an easy pace.", strings.Repeat("Good to hear from you, let us see what is new. ", 3)
	sample = strings.TrimSpace(sample)
	makes := []provider.Call{{Name: "voice", Input: Must(json.Marshal(map[string]any{"do": "make", "description": about, "text": sample}))}}
	saves := func(n int, name string) []provider.Call {
		return []provider.Call{{Name: "voice", Input: Must(json.Marshal(map[string]any{"do": "save", "number": n, "name": name}))}}
	}
	id := Must(w.C.Companion(bg)).Session.ID
	Must(w.C.SetModel(bg, id, wire.Agent{Model: "script/calls=1&tokens=1&rate=1000"}))
	last := func() string { // what the tool said last
		text := ""
		for _, m := range Must(w.C.Messages(bg, id, 0, 1000)) {
			if m.Role == "tools" {
				text = m.Text
			}
		}
		return text
	}
	ask := func(what string, calls []provider.Call, want ...string) {
		Must(w.C.Send(bg, id, "", script.Calls(calls)))
		w.WaitIdle(20 * time.Second)
		for _, x := range want {
			if got := last(); !strings.Contains(got, x) {
				Wrong("%s: %q is not in the answer: %s", what, x, got)
			}
		}
	}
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
