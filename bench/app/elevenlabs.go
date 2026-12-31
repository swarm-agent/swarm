package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	. "swarm/bench/kit"
	"swarm/bench/services/standin"
	"swarm/internal/provider/script"
	"swarm/wire"
)

// voiced is somebody who connects ElevenLabs in the settings, has an answer read aloud, and then speaks. What they say is the
// sound that came out of the loudspeaker before, because the real service only hears real speech. A script plays the model, so
// that no other service is asked, and Swarm says which words arrived.
var voiced = []doing{
	{"first start", (*person).firstStart},
	{"first project", (*person).firstProject},
	{"connect ElevenLabs", judged((*person).connectsEleven)},
	{"it speaks", judged((*person).elevenSpeaks)},
	{"it hears", judged((*person).elevenHears)},
	{"close the window", func(p *person) { p.closes(); p.leaksNothing("ElevenLabs", p.eleven.key, p.eleven.real) }},
}

const (
	// It has no numbers, no names and no words that can be written in two ways, and is long enough for every model to begin.
	spokenLine = "The small boat crossed the quiet lake before the rain. A white horse was waiting on the other side, next to an old bridge."

	// A real service can hear a word differently, leave a small one out or add one. So this part of the words has to be
	// there, in their order. Something else that somebody says has little more in common with it than "the".
	sameWords = 0.75
)

// eleven is the real ElevenLabs, or the stand-in for it.
type eleven struct {
	key   string
	base  string // the address of its API
	real  bool
	sound []byte // what it spoke, as the microphone takes it
}

// speaksAndHears goes through it with the stand-in, or with the real ElevenLabs: then the key comes in over the standard input,
// where no other process sees it. If that does not answer, or not for this key, the program ends without a result.
func (r *run) speaksAndHears(real bool) {
	r.eleven = &eleven{key: "made-up-" + strings.ToLower(filepath.Base(r.dir)), real: real, base: "https://api.elevenlabs.io"}
	if real {
		r.eleven.key = strings.TrimSpace(string(Must(io.ReadAll(io.LimitReader(os.Stdin, 4096)))))
	}
	all := Must(os.MkdirTemp(r.tmp, "swarm-elevenlabs"))
	fmt.Println("  pictures of every step are in", all)
	defer r.end()
	r.goesWith("", voiced, all, func(p *person) { Must(p.eleven.voice()) })
}

// begins gives what Swarm is started with.
func (e *eleven) begins(shop *standin.Server) string {
	if e.real {
		return "--script-model"
	}
	e.base = shop.URL + "/" + voice
	shop.Take(voice, e.key)
	shop.Play(voice, standin.Voice{Own: true})
	return `--script-model --stand-in "` + shop.URL + `"`
}

// ask gives what ElevenLabs itself says, not what Swarm makes of it. No error has the key or an answer in it.
func (e *eleven) ask(method, path string, body []byte) ([]byte, error) {
	q, err := http.NewRequestWithContext(bg, method, e.base+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	q.Header.Set("xi-api-key", e.key)
	q.Header.Set("Content-Type", "application/json")
	a, err := (&http.Client{Timeout: time.Minute}).Do(q)
	if err != nil {
		return nil, fmt.Errorf("ElevenLabs cannot be reached: %w", err)
	}
	defer a.Body.Close()
	if a.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ElevenLabs does not do this for the key now: it answers with %d to %s", a.StatusCode, strings.Split(path, "?")[0])
	}
	b, err := io.ReadAll(a.Body)
	if err != nil {
		return nil, fmt.Errorf("ElevenLabs broke off: %w", err)
	}
	return b, nil
}

// voice is the first one of the account. Asking for it costs nothing.
func (e *eleven) voice() (string, error) {
	b, err := e.ask("GET", "/v2/voices?page_size=1", nil)
	if err != nil {
		return "", err
	}
	var is struct {
		Voices []struct {
			ID string `json:"voice_id"`
		}
	}
	if err := json.Unmarshal(b, &is); err != nil || len(is.Voices) == 0 {
		return "", fmt.Errorf("the account at ElevenLabs has no voice")
	}
	return is.Voices[0].ID, nil
}

// answers says why ElevenLabs does nothing at all for this key: no credits, a limit, or trouble there. It costs four letters.
func (e *eleven) answers() error {
	id, err := e.voice()
	if err == nil {
		_, err = e.ask("POST", "/v1/text-to-speech/"+id+"/stream?output_format=pcm_24000", Must(json.Marshal(in{"text": "Yes.", "model_id": voiceTalk})))
	}
	return err
}

// judged is a step that needs ElevenLabs. If it goes wrong while ElevenLabs does nothing for this key, nothing is said about Swarm.
func judged(do func(*person)) func(*person) {
	return func(p *person) {
		defer func() {
			if why := recover(); why != nil {
				if _, ok := why.(stopped); ok {
					p.keep(p.all, "where it stopped")
					if err := p.eleven.answers(); err != nil {
						Must(0, fmt.Errorf("%v: %w", why, err))
					}
				}
				panic(why)
			}
		}()
		do(p)
	}
}

// connectsEleven goes the way of somebody who wants to speak: the microphone says that nobody hears yet, and leads to the
// settings.
func (p *person) connectsEleven() {
	is := need(p.C.Providers(bg))[voice]
	if is.Connected {
		fail("before anybody connected ElevenLabs it is %+v", is)
	}
	p.until("the companion is not open", p.companionOpen)
	p.stillBut(middle)
	p.clickMic()
	bar, was := p.composer(), p.look()
	p.press("to connect somebody who hears", image.Rect(bar.Min.X, bar.Min.Y-70, bar.Max.X, bar.Min.Y-4))
	p.shows("the settings", page, was)
	p.still()
	p.modelPicture("nobody hears yet")
	at, there := p.look().quiet(page)
	if !there {
		fail("the settings have no button to connect somebody who hears")
	}
	p.click(at)
	p.still()
	p.givesKey(page, voice, p.eleven.key)
	p.until("ElevenLabs is not ready with its key", func() bool { is = need(p.C.Providers(bg))[voice]; return is.Ready })
	if is.Problem != "" {
		fail("ElevenLabs is connected, but not for all of it: %s", is.Problem)
	}
	for _, what := range []string{"hears", "speaks"} {
		p.until("ElevenLabs is connected, and nobody "+what, func() bool {
			hear, speak, err := p.C.Voice(bg)
			who := map[string]wire.VoiceState{"hears": hear, "speaks": speak}[what]
			return err == nil && who.Ready && who.Provider == voice
		})
	}
	p.still()
}

// elevenSpeaks has an answer read aloud, and keeps the sound.
func (p *person) elevenSpeaks() {
	p.set("orchestrator", plays(spokenLine))
	p.key("Escape")
	p.isThread()
	p.say("Tell me a story")
	p.still()
	lines := image.Rect(reply.Min.X-8, middle.Min.Y, reply.Min.X+70, middle.Max.Y)
	y := p.bottom(lines) // the button is the last thing in the thread
	button := image.Rect(lines.Min.X, y-20, lines.Max.X, y+6)
	lit := func() bool { return p.look().accents(button) > 30 }
	p.played.record()
	p.click(image.Pt(button.Min.X+30, button.Min.Y+13))
	p.until("the button does not show that the answer is read", lit)
	p.untilFor(time.Minute, "the answer is not read to its end", func() bool { return !lit() })
	time.Sleep(time.Second) // what the loudspeaker still holds
	pcm := p.played.recorded()
	if len(pcm) == 0 {
		fail("nothing came out of the loudspeaker")
	}
	fmt.Printf("  it spoke for %.1f s\n", float64(len(pcm))/2/script.SpeakRate)
	p.eleven.sound = make([]byte, len(pcm)/6*4) // 3 samples become 2
	echo(p.eleven.sound, pcm, 100)
}

// elevenHears plays that sound into the microphone at the companion, and sends what is then in the box to the script.
func (p *person) elevenHears() {
	p.click(center(companionIcon))
	p.until("a click did not open the companion", p.companionOpen)
	p.stillBut(middle)
	id := p.companionID()
	old := len(p.messages(id, "user"))
	p.clickMic()
	p.micIs(true)
	time.Sleep(time.Second) // the connection
	p.sounds <- p.eleven.sound
	time.Sleep(time.Duration(len(p.eleven.sound))*time.Second/2/script.HearRate + micLate + time.Second)
	p.modelPicture("listens")
	p.clickMic()
	p.micIs(false)
	p.stillBut(middle)
	p.modelPicture("heard")
	p.key("Return")
	heard := ""
	p.until("no word that was spoken arrived", func() bool {
		if got := p.messages(id, "user"); len(got) > old {
			heard = got[old]
		}
		return heard != ""
	})
	part := alike(spokenLine, heard)
	fmt.Printf("  it heard %q: %.0f%% of the words are the same\n", heard, part*100)
	if part < sameWords {
		fail("ElevenLabs spoke %q, and heard %q", spokenLine, heard)
	}
	for _, u := range need(p.C.Usage(bg, "provider,model,result")) {
		if u.Group["provider"] == voice {
			fmt.Printf("  to %s with %s: %d times, %.4f dollars by the list price, %d without a price\n", u.Group["result"], u.Group["model"], u.Steps, float64(u.Cost)/1e9, u.Unpriced)
		}
	}
}

// alike says which part of the words is the same in both, in their order, without signs and capital letters. It is of the
// longer one, so words that nobody said count too.
func alike(a, b string) float64 {
	words := func(s string) []string {
		return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	}
	x, y := words(a), words(b)
	same := make([]int, len(y)+1) // the most so far, up to each word of y
	for _, w := range x {
		before := 0
		for i, v := range y {
			now := same[i+1]
			if same[i+1] = max(now, same[i]); v == w {
				same[i+1] = before + 1
			}
			before = now
		}
	}
	return float64(same[len(y)]) / float64(max(1, len(x), len(y)))
}
