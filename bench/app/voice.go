package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	. "swarm/bench/kit"
	"swarm/internal/provider/script"
	"swarm/wire"
)

// The pause after each word, and the one of somebody who breathes in the middle of a sentence.
const between, breath = 100 * time.Millisecond, 800 * time.Millisecond

// The pipes through which ALSA of the app gets and gives sound.
const micFile, speakerFile = "microphone", "loudspeaker"

// micLate is how much later than the air the app has what the microphone hears, the person and the loudspeaker alike, as in a
// real room over the network.
const micLate = 780 * time.Millisecond

// sound gives the home a microphone and a loudspeaker for the app's ALSA: pipes that this benchmark
// fills and empties as fast as real ones are. The microphone is quiet, and each word is a tone that
// the script hears.
func (p *person) sound() {
	for _, name := range []string{micFile, speakerFile} {
		Must(0, syscall.Mkfifo(p.path(name), 0o600))
	}
	Must(0, os.WriteFile(p.path("home", ".asoundrc"), fmt.Appendf(nil, `pcm.!default { type asym capture.pcm "mic" playback.pcm "speaker" }
pcm.mic { type plug slave.pcm { type file slave.pcm "null" file "/dev/null" infile "%s" format "raw" } }
pcm.speaker { type plug slave.pcm { type file slave.pcm "null" file "%s" format "raw" } }
`, p.path(micFile), p.path(speakerFile)), 0o600))
	p.words, p.more, p.sounds, p.played = make(chan int, 1), make(chan int, 1), make(chan []byte), &played{}
	air := make(chan []byte, 100) // what the loudspeaker played, on its way through the room
	pipe := func(name string) *os.File {
		f := Must(os.OpenFile(p.path(name), os.O_RDWR, 0))
		c := Must(f.SyscallConn())
		c.Control(func(fd uintptr) { syscall.Syscall(syscall.SYS_FCNTL, fd, 1031, 4096) }) // F_SETPIPE_SZ: as little as a real one holds
		return f
	}
	mic, speaker := pipe(micFile), pipe(speakerFile)
	p.played.pipe = speaker
	const piece = 50 * time.Millisecond // as much as the app asks for at once: ALSA fills up less with silence
	go func() {
		var next []byte
		var late time.Duration
		var way []byte
		for range time.Tick(piece) {
			if now := time.Duration(p.late.Load()); now != late || p.off.Load() {
				late, way = now, script.Pause(now)
			}
			say := func(n int) {
				for range n {
					word := script.Tone()
					if p.human.Load() {
						word = syllable()
					}
					next = append(append(next, word...), script.Pause(between)...)
				}
			}
			select {
			case n := <-p.words:
				say(n)
				select {
				case n := <-p.more:
					next = append(next, script.Pause(breath-between)...)
					say(n)
				default:
				}
			case b := <-p.sounds:
				next = append(next, b...)
			default:
			}
			quiet := script.Pause(piece)
			n := copy(quiet, next)
			next = next[n:]
			if at := loudUntil(quiet[:n]); at > 0 {
				p.spoke.Store(time.Now().Add(time.Duration(at)*time.Second/2/script.HearRate - piece + late).UnixNano()) // for the app that is when it was said
			}
			if v := int16(p.noise.Load()); v > 0 {
				for i := 0; i < len(quiet); i += 2 {
					if quiet[i] == 0 && quiet[i+1] == 0 {
						binary.LittleEndian.PutUint16(quiet[i:], uint16(v))
					}
				}
			}
			select {
			case b := <-air:
				echo(quiet, b, p.echo.Load())
			default:
			}
			mic.SetWriteDeadline(time.Now().Add(piece)) // nobody may listen: then the pipe is full
			way = append(way, quiet...)
			mic.Write(way[:len(quiet)])
			way = way[len(quiet):]
		}
	}()
	go func() {
		b := make([]byte, 2*script.SpeakRate/20)
		for range time.Tick(piece) {
			speaker.SetReadDeadline(time.Now().Add(piece / 2))
			n, _ := speaker.Read(b)
			p.played.add(b[:n])
			if p.echo.Load() > 0 {
				air <- bytes.Clone(b[:n])
			}
		}
	}()
}

// syllable is like a voice, where Tone is only loud: pulses, 130 in a second, through a mouth that is open for "ah".
func syllable() []byte {
	const long = script.HearRate / 5
	b, out := make([]byte, 2*long), make([]float64, long)
	for _, f := range []float64{700, 1200, 2600} {
		r := math.Exp(-math.Pi * 90 / script.HearRate)
		var a, c float64
		next := 0.
		for i := range out {
			x := 0.
			if float64(i) >= next {
				x, next = 1, next+script.HearRate/(130+20*math.Sin(float64(i)/900))
			}
			v := x + 2*r*math.Cos(2*math.Pi*f/script.HearRate)*a - r*r*c
			a, c = v, a
			out[i] += v
		}
	}
	most := 0.
	for _, v := range out {
		most = max(most, math.Abs(v))
	}
	for i, v := range out {
		binary.LittleEndian.PutUint16(b[2*i:], uint16(int16(v/most*12000)))
	}
	return b
}

// echo mixes what the loudspeaker played into what the microphone hears, so many hundredths as loud.
func echo(mic, played []byte, part int32) {
	at := func(b []byte, i int) float64 { return float64(int16(binary.LittleEndian.Uint16(b[2*i:]))) }
	for i := 0; 2*i < len(mic) && i*3+3 < len(played); i++ { // 3 samples of the one are 2 of the other
		v := at(played, i*3/2)
		if i%2 == 1 {
			v = (v + at(played, i*3/2+1)) / 2
		}
		v = at(mic, i) + v*float64(part)/100
		binary.LittleEndian.PutUint16(mic[2*i:], uint16(int16(min(32767, max(-32768, v)))))
	}
}

// loudUntil says where the last loud sample ends, or 0.
func loudUntil(pcm []byte) int {
	return len(bytes.TrimRight(pcm, "\x00"))
}

func (p *person) heardOut() time.Time { return time.Unix(0, p.spoke.Load()) }

// soundChip finds the chosen model that speaks, in the settings: it is lit, and the script is first.
// Who hears is above it. This holds while both are ready and nothing was tried.
func (p *person) soundChip() (at image.Point) {
	p.still()
	p.until("the settings do not show who speaks", func() (ok bool) {
		at, ok = p.look().button(image.Rect(page.Min.X, page.Min.Y, page.Min.X+180, page.Max.Y))
		return
	})
	return
}

// From there: the button to try the voice, the model that hears, and the button to try that.
var trySpeak, hearChip, tryHear = image.Pt(605, -72), image.Pt(0, -152), image.Pt(605, -224)

// played is what came out of the loudspeaker.
type played struct {
	mu    sync.Mutex
	pcm   []byte
	over  string    // what was said before, each time read alone: the last piece of one is filled up
	quiet int       // pieces without sound since then
	since time.Time // the first sound
	pipe  *os.File
	many  int // samples that are loud, and when the last one came
	at    time.Time
	keeps bool   // from record on
	raw   []byte // all sound since then, as it is
}

// holds is what ALSA keeps back before it writes to a file: as much as the app wants to wait in the device, PLAYS
// in app/src/sound_linux.rs.
const holds = 100 * time.Millisecond

// taken is how many letters the loudspeaker took, with those of a pause and those that wait in it. With a real one ALSA says how
// much waits, and the app counts that as not heard. With a file it says that nothing does, so this counts it too.
func (s *played) taken() int {
	n := len([]rune(s.all()))
	c := Must(s.pipe.SyscallConn())
	var waits int32
	c.Control(func(fd uintptr) {
		syscall.Syscall(syscall.SYS_IOCTL, fd, syscall.TIOCINQ, uintptr(unsafe.Pointer(&waits)))
	})
	return n + (int(waits)/2+int(holds*script.SpeakRate/time.Second))/(script.SpeakRate/100)
}

// loud is how many loud samples came, and sounded when the last of them did.
func (s *played) loud() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.many
}

func (s *played) sounded() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.at
}

func (s *played) first() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.since
}

func (s *played) add(b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.keeps {
		s.raw = append(s.raw, b...)
	}
	for i := 0; i+1 < len(b); i += 2 {
		if v := int16(binary.LittleEndian.Uint16(b[i:])); v > 300 || v < -300 {
			s.many++
			s.at = time.Now()
		}
	}
	if len(b) > 0 && s.since.IsZero() {
		s.since = time.Now()
	}
	if len(b) > 0 && len(s.pcm) == 0 && s.over != "" {
		s.over += " "
	}
	if s.pcm = append(s.pcm, b...); len(b) > 0 {
		s.quiet = 0
	} else if s.quiet++; s.quiet == 5 && len(s.pcm) > 0 {
		s.over, s.pcm = s.over+script.Spoken(s.pcm), nil
	}
}

// record keeps the sound itself from now on, and recorded gives it and ends that.
func (s *played) record() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keeps, s.raw = true, nil
}

func (s *played) recorded() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keeps = false
	return s.raw
}

// all has a letter 0 for each one of a pause.
func (s *played) all() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.over + script.Spoken(s.pcm)
}

func (s *played) text() string { return strings.ReplaceAll(s.all(), "\x00", "") }

func (s *played) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pcm, s.over, s.since = nil, "", time.Time{}
}

// micButton is next to Send, which has a fixed width.
func (p *person) micButton() image.Rectangle {
	bar := p.composer()
	return image.Rect(bar.Max.X-126, bar.Max.Y-46, bar.Max.X-88, bar.Max.Y-8)
}

func (p *person) micIs(on bool) {
	what := map[bool]string{true: "on", false: "off"}[on]
	p.until("the button does not show that the microphone is "+what, func() bool { return p.look().accents(p.micButton()) > 500 == on })
}

func (p *person) clickMic() {
	r := p.micButton()
	p.click(r.Min.Add(r.Max).Div(2))
}

// bottom is the lowest line in a part of the window in which something stands out.
func (p *person) bottom(in image.Rectangle) int {
	s := p.look()
	for y := in.Max.Y; y > in.Min.Y; y-- {
		if s.ink(image.Rect(in.Min.X, y-1, in.Max.X, y)) > 0 {
			return y
		}
	}
	return 0
}

const (
	heard   = "marzipan" // it is spoken and taken out again, so it must be in no file
	written = "## A | B\nSee [the guide](https://example.com/guide) and `app/src/main.rs`.\n\n```\nrm -rf old\n```\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\nc | d\n--- | ---\n3 | 4\n\n- **Done** at https://example.com/x/y"
	said    = "A | B. See the guide and main.rs. Done at example.com."
)

// speaks talks to Swarm and lets it read aloud, first while nobody is chosen for it.
func (p *person) speaks() {
	library := func() bool {
		b := need(os.ReadFile(fmt.Sprintf("/proc/%d/maps", p.app.Process.Pid)))
		return strings.Contains(string(b), "libasound")
	}
	bar := p.composer()
	above := image.Rect(bar.Min.X, bar.Min.Y-70, bar.Max.X, bar.Min.Y-4)
	p.goTo("usage", toUsage)
	p.still()
	costs := p.bottom(page)
	p.set("orchestrator", plays(written))

	p.key("ctrl+n")
	p.click(box)
	p.write("Please now")
	p.still()
	if library() {
		fail("the app loaded the library for sound before anybody wanted sound")
	}
	p.clickMic()
	p.modelPicture("nobody hears yet")
	was := p.look()
	p.press("to choose who hears", above)
	p.shows("the settings", page, was)
	p.still()
	p.modelPicture("voice in the settings")
	was = p.look()
	hears := wire.VoiceSetting{Provider: "script", Model: "words=turn+on+the+light+" + heard}
	p.set(wire.Hear, hears)
	p.set(wire.Speak, wire.VoiceSetting{Provider: "script", Model: "sound"})
	p.until("the settings do not show who hears and speaks", func() bool { return p.look().changed(was, page) > 1000 })
	chip := p.soundChip()
	p.modelPicture("voice in the settings, chosen")
	p.click(chip.Add(hearChip))
	p.until("a click did not choose who hears", func() bool {
		v, _, err := p.C.Voice(bg)
		return err == nil && v.Ready && v.Model == "words=hello+there"
	})
	p.still()
	was = p.look()
	p.click(chip.Add(tryHear))
	p.until("the settings do not show that they listen", func() bool { return p.look().changed(was, page) > 200 })
	p.words <- 2
	time.Sleep(1500 * time.Millisecond)
	p.modelPicture("tries to hear")
	p.click(chip.Add(tryHear))
	chip = p.soundChip()
	p.set(wire.Hear, hears)
	p.still()
	p.played.clear()
	p.click(chip.Add(trySpeak))
	p.until("the settings do not try the voice", func() bool {
		return strings.HasPrefix(strings.Join(strings.Fields(p.played.text()), " "), "Hello. This is how I sound")
	})
	p.modelPicture("tries to speak")
	was = p.look()
	p.key("Escape") // only the voice ends
	p.until("Escape did not end the voice", func() bool { return p.look().changed(was, image.Rect(-40, -20, 40, 20).Add(chip.Add(trySpeak))) > 50 })
	p.still()
	was = p.look()
	p.key("Escape")
	p.changes("the thread after Escape", middle, was) // a new one is empty

	// Into the middle of what is written.
	for range len(" now") {
		p.key("Left")
	}
	p.still()
	before := len(p.sessions())
	p.clickMic()
	p.micIs(true)
	bars := image.Rect(bar.Min.X, bar.Min.Y-30, bar.Min.X+160, bar.Min.Y+6)
	p.until("the window does not show that it listens", func() bool { return p.look().accents(bars) > 100 })
	quiet := p.look().accents(bars)
	p.words <- 4
	p.until("the window does not show how loud it is", func() bool { return p.look().accents(bars) > quiet+120 })
	p.modelPicture("listens")
	time.Sleep(micLate + 1500*time.Millisecond) // all four, and the pause that makes them final
	p.write(",")
	p.words <- 1
	time.Sleep(micLate + 700*time.Millisecond)
	p.modelPicture("heard")
	p.key("Escape")
	p.micIs(false)
	p.until("the bars are still there", func() bool { return p.look().accents(bars) == 0 })
	time.Sleep(300 * time.Millisecond) // the pipe is full of silence, so it does not keep the next word
	p.words <- 1                       // nobody hears this
	time.Sleep(300 * time.Millisecond)
	if n := len(p.sessions()); n != before {
		fail("something was sent by itself")
	}
	for range len(" " + heard) {
		p.key("BackSpace")
	}
	p.key("Return")
	var chat string
	p.until("what was typed and spoken did not arrive", func() bool {
		for _, s := range p.sessions() {
			if got := p.messages(s.ID, "user"); len(got) == 1 && strings.HasPrefix(got[0], "Please") {
				if chat = s.ID; got[0] != "Please turn on the light, now" {
					fail("Swarm got %q", got[0])
				}
				return s.Status == wire.Idle && s.Messages > 1
			}
		}
		return false
	})
	filepath.WalkDir(p.dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		if b, _ := os.ReadFile(path); strings.Contains(string(b), heard) && !strings.Contains(string(b), "words=") {
			fail("what was only spoken is in the file %s", strings.TrimPrefix(path, p.dir))
		}
		return nil
	})
	p.readsAloud(chat)

	// Another click ends it too, and a computer without a microphone only says so.
	p.clickMic()
	p.micIs(true)
	p.clickMic()
	p.micIs(false)
	need(0, os.Rename(p.path(micFile), p.path("unplugged")))
	was = p.look()
	p.clickMic()
	p.until("the window does not say that there is no microphone", func() bool { return p.look().changed(was, above) > 200 })
	p.modelPicture("no microphone")
	p.micIs(false)
	need(0, os.Rename(p.path("unplugged"), p.path(micFile)))

	p.goTo("usage", toUsage)
	p.until("the page usage has no line for voice", func() bool { b := p.bottom(page); return b > costs+15 && b < costs+45 })
}

// readsAloud has two answers, a short one with much in it that nobody wants to hear, and a long one.
func (p *person) readsAloud(chat string) {
	p.resize(width, screenHeight) // both have to be in view
	defer p.resize(width, height)
	lines := image.Rect(reply.Min.X-8, middle.Min.Y, reply.Min.X+70, screenHeight-126)
	button := func() image.Rectangle { // the last thing in the thread
		p.still()
		y := p.bottom(lines)
		return image.Rect(lines.Min.X, y-20, lines.Max.X, y+6)
	}
	lit := func(r image.Rectangle) bool { return p.look().accents(r) > 30 }
	click := func(r image.Rectangle) { p.click(image.Pt(r.Min.X+30, r.Min.Y+13)) }
	text := func() string { return strings.Join(strings.Fields(p.played.text()), " ") }

	short := button()
	p.played.clear() // of what the settings said
	click(short)
	p.until("the answer was not read aloud", func() bool { return text() == said })
	p.until("the button still says that it is read", func() bool { return !lit(short) })
	p.modelPicture("read aloud")

	long := strings.TrimSpace(strings.Repeat("This goes on for a long time. ", 16))
	p.set("orchestrator", plays(long))
	need(p.C.SetModel(bg, chat, plays(long)))
	p.write("More")
	p.key("Return")
	p.until("there is no second answer", func() bool { return len(p.messages(chat, "assistant")) == 2 && need(p.C.Status(bg)).Running == 0 })
	second := button()
	p.played.clear()
	click(second)
	p.until("the long answer is not read aloud", func() bool { return lit(second) && strings.HasPrefix(long, text()) && len(text()) > 20 })
	p.modelPicture("reads aloud")
	click(short)
	p.until("the other answer is not read in place of it", func() bool { return lit(short) && !lit(second) })
	p.until("the short answer does not end", func() bool { return !lit(short) })
	click(second)
	p.until("the long answer is not read again", func() bool { return lit(second) })
	click(second)
	p.until("a click did not stop it", func() bool { return !lit(second) })
	time.Sleep(300 * time.Millisecond)
	n := len(p.played.text())
	time.Sleep(300 * time.Millisecond)
	if now := len(p.played.text()); now != n || n > len(long) {
		fail("after it was stopped it goes on: %d letters, then %d, of %d", n, now, len(long))
	}
}
