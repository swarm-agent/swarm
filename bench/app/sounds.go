package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	. "swarm/bench/kit"
	"swarm/bench/services/standin"
	"swarm/wire"
)

const (
	versions = "Here are two versions.\n\n![Warm and playful](voices/a.wav)\n\n![Calm, a bit deeper, and rather slow, as somebody who reads a story in the evening](voices/b.wav)\n\n"
	unheard  = "![A broken one](voices/broken.wav)\n\n![One that nobody made](voices/none.wav)\n\n"
	whichOne = "Which one do you want?"
)

// hearsFiles is a person who listens to sounds in the conversation with the companion: first without voice mode, then in it, while
// the microphone hears the loudspeaker, 780 milliseconds late.
func (r *run) hearsFiles(pictures string) {
	defer r.end()
	p := r.sit()
	p.all, p.step = pictures, "sounds"
	p.swarm = filepath.Join(p.home, ".swarm")
	here := p.serves(p.swarm, "Hello.")
	p.C = here.C
	if !p.try(p.listensToFiles) {
		p.keepFailed()
	}
	if strings.Contains(p.log("app.log"), "panicked") {
		Wrong("the app's log has a panic: %s", last(p.log("app.log")))
	}
	here.End(syscall.SIGTERM)
}

// wavOf is a WAV with so many syllables, all of them divided by soft. The microphone's rate is not that of the loudspeaker, so they are only higher.
func wavOf(rate, syllables int, soft int16) (file, sound []byte) {
	for range syllables {
		sound = append(append(sound, syllable()...), make([]byte, 3200)...)
	}
	for i := 0; i < len(sound); i += 2 {
		binary.LittleEndian.PutUint16(sound[i:], uint16(int16(binary.LittleEndian.Uint16(sound[i:]))/soft))
	}
	head := []byte("RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00")
	head = binary.LittleEndian.AppendUint32(head, uint32(rate))
	head = binary.LittleEndian.AppendUint32(head, uint32(2*rate))
	head = append(head, "\x02\x00\x10\x00data"...)
	head = binary.LittleEndian.AppendUint32(head, uint32(len(sound)))
	binary.LittleEndian.PutUint32(head[4:], uint32(len(head)+len(sound)-8))
	return append(head, sound...), sound
}

// now is what was recorded until now.
func (s *played) now() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return bytes.Clone(s.raw)
}

// playButtons are the buttons of the cards, from the top: each is a disc with a sign in its middle, so beside that it is high.
func (p *person) playButtons(many int) (all []image.Point) {
	l, r := panels(p.view.Dx())
	p.until(fmt.Sprintf("there are not %d buttons to play a sound", many), func() bool {
		all = nil
		s := p.look()
		for y := 60; y < p.view.Max.Y-140; y++ {
			for x := l; x < p.view.Dx()-r; x++ {
				high := 0
				for !far(s.at(x, y+high), accent) {
					high++
				}
				if high >= 26 && high <= 36 {
					all = append(all, image.Pt(x, y+high/2))
					y += high
					break
				}
			}
		}
		return len(all) == many
	})
	return
}

func (p *person) listensToFiles() {
	need(p.C.SetKey(bg, voice, p.good))
	p.set(wire.Hear, wire.VoiceSetting{Provider: voice})
	p.set(wire.Speak, wire.VoiceSetting{Provider: voice, Model: voiceTalk})
	voices := filepath.Join(p.swarm, "files", "voices")
	need(0, os.MkdirAll(voices, 0o700))
	a, soundA := wavOf(24000, 14, 1)
	b, soundB := wavOf(44100, 14, 2)
	for name, file := range map[string][]byte{"a": a, "b": b, "broken": []byte("RIFF, but this is only text")} {
		need(0, os.WriteFile(filepath.Join(voices, name+".wav"), file, 0o600))
	}
	need(0, os.Mkdir(p.home+"/shop", 0o755))
	p.git("init", "-q", "-b", "main")
	p.git("commit", "-q", "--allow-empty", "-m", "first")
	need(p.C.CreateProject(bg, wire.Project{Name: "Shop", Folders: []string{p.home + "/shop"}})) // so it is no first start
	p.begins()
	id := p.companionID()
	if !p.companionOpen() {
		p.click(center(companionIcon))
	}
	need(p.C.SetModel(bg, id, plays(versions+unheard+whichOne)))
	p.asksCompanion("Make your voice warmer.", versions+unheard+whichOne)
	time.Sleep(time.Second)
	p.modelPicture("sounds, what the thread has")
	silent := func(long time.Duration) {
		was := p.played.loud()
		if time.Sleep(long); p.played.loud() != was {
			fail("something plays that should not")
		}
	}
	silent(time.Second) // none begins by itself

	at := p.playButtons(3)
	p.played.record()
	p.click(at[0])
	time.Sleep(1500 * time.Millisecond)
	p.modelPicture("sounds, the first one plays")
	p.until("the first one was not heard to its end", func() bool { return bytes.Contains(p.played.now(), soundA[:len(soundA)-9600]) })
	p.played.recorded()
	time.Sleep(time.Second)

	// One stops the other, and the same button stops it.
	p.click(at[0])
	time.Sleep(700 * time.Millisecond)
	p.played.record()
	p.click(at[1])
	time.Sleep(1200 * time.Millisecond)
	p.modelPicture("sounds, the second one in place of the first")
	p.click(at[1])
	time.Sleep(400 * time.Millisecond)
	raw := p.played.recorded()
	if !bytes.Contains(raw, soundB[:20000]) || bytes.Contains(raw, soundB[:len(soundB)-9600]) {
		fail("the second one was not heard, or not stopped")
	}
	silent(700 * time.Millisecond)
	p.click(at[2])
	time.Sleep(500 * time.Millisecond)
	p.modelPicture("sounds, a broken one")
	silent(300 * time.Millisecond)
	need(0, os.Rename(p.path(speakerFile), p.path("unplugged")))
	need(0, os.Mkdir(p.path(speakerFile), 0o700)) // so that it cannot be opened
	first := image.Rect(at[0].X, at[0].Y-30, at[0].X+400, at[0].Y+60)
	p.click(at[0])
	p.until("the card does not say that there is no loudspeaker", func() bool { return p.look().reds(first) > 100 })
	p.modelPicture("sounds, no loudspeaker")
	need(0, os.Remove(p.path(speakerFile)))
	need(0, os.Rename(p.path("unplugged"), p.path(speakerFile)))

	// Voice mode: the microphone hears all of it, and hears again after it.
	need(p.C.SetModel(bg, id, plays(versions+whichOne)))
	p.asksCompanion("Again, please.", versions+whichOne)
	p.human.Store(true)
	p.echo.Store(60)
	p.hears(standin.Voice{Words: "I want the second one and nothing else than that one please"})
	p.click(p.voiceButton())
	p.listens()
	time.Sleep(500 * time.Millisecond)
	p.modelPicture("sounds, voice mode")
	n := p.count(id)
	for i := range 2 {
		at = p.playButtons(2)
		loud := p.played.loud()
		p.click(at[i])
		time.Sleep(1500 * time.Millisecond)
		if p.played.loud() == loud {
			fail("nothing is heard in voice mode")
		}
		if l, _ := p.turn(); l {
			fail("voice mode listens while a file plays")
		}
		p.modelPicture(fmt.Sprintf("sounds, voice mode, %d plays", i+1))
		if i == 1 {
			p.key("space") // stops it in the middle
			time.Sleep(400 * time.Millisecond)
			silent(500 * time.Millisecond)
		}
		p.listens()
		time.Sleep(6 * time.Second)
		if p.count(id) != n {
			fail("a sound was taken for words of the person: %q", p.messages(id, "user"))
		}
	}
	need(p.C.SetModel(bg, id, plays("Good, it is the second one.")))
	p.words <- 4
	if m := p.said(id, n); m.Text != "I want the second" || !m.Spoken {
		fail("what was said after the sounds arrived as %+v", m)
	}
	p.hearsOut("the answer", "Good, it is the second one.")
	// Now it knows how late the microphone is.
	p.listens()
	n = p.count(id)
	at = p.playButtons(2)
	p.click(at[0])
	time.Sleep(1200 * time.Millisecond)
	p.click(at[0])
	p.listens()
	time.Sleep(6 * time.Second)
	if p.count(id) != n {
		fail("a sound was taken for words after Swarm spoke: %q", p.messages(id, "user"))
	}
	p.echo.Store(0)
	p.key("Escape")
	p.key("Escape")
	p.isThread()

	need(p.C.SetModel(bg, id, plays(versions+unheard+whichOne)))
	p.asksCompanion("And once more.", versions+unheard+whichOne)
	p.tile(560)
	p.modelPicture("sounds, narrow")
	p.click(p.voiceButton())
	p.listens()
	time.Sleep(700 * time.Millisecond)
	p.modelPicture("sounds, narrow, voice mode")
	p.key("Escape")
	p.arrange("gaps right current set 0, floating enable, resize set 1180 800, move position 0 0", width, height)
	p.goTo("settings", toSettings)
	p.still()
	p.click(sand)
	p.still()
	p.click(center(companionIcon))
	time.Sleep(time.Second)
	p.modelPicture("sounds, light")
	p.click(p.voiceButton())
	time.Sleep(2 * time.Second)
	p.modelPicture("sounds, light, voice mode")
	p.key("Escape")
}
