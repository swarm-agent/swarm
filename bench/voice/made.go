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
	defer tooLarge()
	defer tooOften()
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

// tooOften is how often one message of the person can have something sent: three times to make voices and once to save one.
func tooOften() {
	fmt.Println("made: at most three rounds and one save for each message")
	w := begin()
	defer w.end()
	const name = "elevenlabs"
	const noMake, noSave = "asks at most 3 times for new voices", "asks only once to save a voice"
	id, _, _ := w.maker()
	w.connect(name)
	tools := func() (list []string) {
		for _, m := range Must(w.C.Messages(bg, id, 0, 1000)) {
			if m.Role == "tools" {
				list = append(list, m.Text)
			}
		}
		return
	}
	// turn has one message do all steps. during runs meanwhile. want has a part of what the tool says to each.
	turn := func(what string, makes, saves int, steps [][]provider.Call, during func(), want ...string) {
		m, s := w.at.Tried()
		had := len(tools())
		Must(w.C.Send(bg, id, "", script.Calls(steps...)))
		if during != nil {
			during()
		}
		w.WaitIdle(30 * time.Second)
		said := tools()[had:]
		for i, x := range want {
			if i >= len(said) || !strings.Contains(said[i], x) {
				Wrong("%s: answer %d has no %q: %q", what, i+1, x, said)
			}
		}
		m2, s2 := w.at.Tried()
		if m2-m != makes || s2-s != saves {
			Wrong("%s: %d requests to make and %d to save went out, not %d and %d", what, m2-m, s2-s, makes, saves)
		}
		fmt.Printf("  %-52s %d to make, %d to save\n", what, m2-m, s2-s)
	}
	// cut kills Swarm as soon as a request is under way that gets no answer, and starts it again.
	cut := func(makes, saves int) func() {
		m, s := w.at.Tried()
		return func() {
			for end := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
				if m2, s2 := w.at.Tried(); m2-m == makes && s2-s == saves {
					break
				} else if time.Now().After(end) {
					Wrong("the request to cut off did not come")
					break
				}
			}
			w.End(syscall.SIGKILL)
			w.at.Play(name, standin.Voice{})
			w.Start()
		}
	}
	short := voiceCall(map[string]any{"do": "make", "description": "warm", "text": sample})
	turn("four rounds, and two that are refused before", 3, 0, [][]provider.Call{short, makes, short, makes, makes, makes}, nil, "nothing was made", "![Voice 1]", "nothing was made", "![Voice 4]", "![Voice 7]", noMake)
	turn("the next message, four at once", 3, 0, [][]provider.Call{{makes[0], makes[0], makes[0], makes[0]}}, nil, "![Voice 10]", "![Voice 13]", "![Voice 16]", noMake)
	turn("two saves, one refused before, one saved already", 0, 1, [][]provider.Call{saves(1, "one"), saves(1, "Sunny"), saves(1, "Sunny"), saves(2, "Moony"), saves(1, "Sunny")}, nil, "already", `"Sunny" is saved`, `"Sunny" is saved`, noSave, `"Sunny" is saved`)
	turn("the next message saves the second", 0, 1, [][]provider.Call{saves(2, "Moony")}, nil, `"Moony" is saved`)

	w.at.Play(name, standin.Voice{Fault: script.Unpaid})
	turn("requests that fail", 3, 1, [][]provider.Call{makes, makes, makes, makes, saves(3, "Third"), saves(3, "Third")}, nil, "not enough", "not enough", "not enough", noMake, "not enough", noSave)

	w.at.Play(name, standin.Voice{Fault: script.Silent})
	turn("a restart while the first is made", 3, 0, [][]provider.Call{makes, makes, makes, makes}, cut(1, 0), "", "![Voice", "![Voice", noMake)
	w.at.Play(name, standin.Voice{Fault: script.Silent})
	turn("a restart while one is saved", 0, 1, [][]provider.Call{saves(3, "Third"), saves(3, "Third")}, cut(0, 1), "", noSave)
	turn("the next message", 3, 1, [][]provider.Call{makes, makes, makes, saves(20, "Third")}, nil, "![Voice", "![Voice", "![Voice", `"Third" is saved`)

	// News frees nothing.
	m, s := w.at.Tried()
	had := len(tools())
	v := url.Values{"rate": {"1000"}, "tokens": {"1"}, "do": {script.Calls(makes, saves(21, "Fourth"))}}
	Must(w.C.SetModel(bg, id, wire.Agent{Model: "script/" + v.Encode()}))
	Must(client.AsCompanion{C: w.C}.Start(bg, wire.NewThread{Title: "a thread", Text: "hello", Model: "script/tokens=1&rate=1000"}))
	for end := time.Now().Add(20 * time.Second); len(tools()) < had+2; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			Wrong("news began no turn")
			break
		}
	}
	w.WaitIdle(20 * time.Second)
	if m2, s2 := w.at.Tried(); m2 != m || s2 != s {
		Wrong("after news %d requests to make and %d to save went out", m2-m, s2-s)
	}
}

// tooLarge is an answer with voices that are too large or too many, and good ones between them, which stay.
func tooLarge() {
	fmt.Println("made: what of an answer is too large")
	w := begin()
	defer w.end()
	const name = "elevenlabs"
	_, last, ask := w.maker()
	w.connect(name)
	// quiet is an MP3 of so many frames without a tone, which are small.
	quiet := func(head string, size, frames int) []byte {
		return bytes.Repeat(append([]byte(head), make([]byte, size-len(head))...), frames)
	}
	large := quiet("\xff\xfb\x10\xc0", 104, 80_000) // 8 MB, which become 400
	low := quiet("\xff\xf3\x10\xc0", 26, 30_000)    // at 22.05 kHz, which is not turned into a WAV
	claims := append([]byte("ID3\x04\x00\x00\x00\x7f\x7f\x7f"), standin.Tone()...)
	w.at.Play(name, standin.Voice{Gives: []standin.Given{
		{}, {Sound: large}, {Sound: claims}, {ID: strings.Repeat("x", 201)}, {Sound: make([]byte, 20<<20+2)}, {Sound: low},
		{Sound: standin.Tone()}, {Sound: bytes.Repeat(standin.Tone(), 150)}, {Sound: []byte("ID3\x04\x00\x00\x00\x00\x00\x00 and nothing that is one")}, {ID: strings.Repeat("y", 200)}, {}, {},
	}})
	began := time.Now()
	ask("a mixed answer", makes, "Made 5 voices", "sent 12 voices, and Swarm takes only the first 10",
		"Voice 2 of the 10 that came was left out: its sound is larger than 20 MB", "Voice 3 of the 10 that came was left out: the header of its MP3 claims more than the file has",
		"Voice 4 of the 10 that came was left out: its ID has more than 200 letters", "Voice 5 of the 10 that came was left out: its sound is larger", "Voice 6 of the 10 that came was left out: its sound is larger",
		"(voices/voice-1.wav)", "(voices/voice-2.wav)", "(voices/voice-3.wav)", "(voices/voice-4.mp3)", "(voices/voice-5.wav)")
	fmt.Printf("  the tool said: %s\n", last())
	Number("made: a mixed answer, s", time.Since(began).Seconds(), 0)
	Number("made: Swarm's memory at most, MB", Field(w.Proc("status"), "VmHWM")/1024, 400)
	files := func(want int) {
		if list, err := os.ReadDir(filepath.Join(w.Dir, "files", "voices")); err != nil || len(list) != want {
			Wrong("there are %d files of voices, not %d: %v, %v", len(list), want, list, err)
		}
	}
	files(5)
	for n, long := range map[int]float64{2: 0.65, 3: 94} { // the second is the tone 150 times, and where two meet it is none
		wav, err := os.ReadFile(filepath.Join(w.Dir, "files", "voices", fmt.Sprintf("voice-%d.wav", n)))
		if rate, hertz, seconds := heardIn(wav); err != nil || rate != 44100 || n == 2 && (hertz < 435 || hertz > 445) || seconds < long*0.9 || seconds > long*1.1 {
			Wrong("voice %d became a sound of %v Hz for %v seconds at %d, %v", n, hertz, seconds, rate, err)
		}
	}
	w.at.Play(name, standin.Voice{Gives: []standin.Given{{Sound: claims}, {Sound: low}}})
	ask("nothing that can be taken", makes, "no voice could be taken", "claims more than the file has", "larger than 20 MB")
	files(5)
	w.at.Play(name, standin.Voice{})
	ask("the next answer", makes, "![Voice 6](voices/voice-6.wav)")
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
