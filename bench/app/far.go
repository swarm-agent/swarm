package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	. "swarm/bench/kit"
	"swarm/bench/services/standin"
	"swarm/wire"
)

// Voice mode with a Swarm on another computer. The person measured a round with the real Google and Opus:
// sent 2.7 seconds after their last sound, first words 3.8, first sentence 4.4, first sound 6.1 to 6.3. The
// service and the model take as long here as they did there, and the way is as long as a longer one of theirs.
const (
	way       = 200 * time.Millisecond // each one
	untilSure = 700 * time.Millisecond // from the last sound to the final words, at the service
	untilWord = 900 * time.Millisecond // from the message to the first words, at Swarm
	untilEnd  = 600 * time.Millisecond // from there to the end of the first sentence
	untilHear = 900 * time.Millisecond // from that to its sound, at the service
	goal      = 4.5
	steady    = 900 // noise that the stand-in takes for silence and the app for a sound
)

// distance leads from the socket that the app knows to the real one, as ssh does: a new connection takes nothing
// before word of it was there and back, and everything needs its time for each way.
func distance(from, to string) net.Listener {
	l := Must(net.Listen("unix", from))
	go func() {
		for {
			near, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				at := time.Now()
				time.Sleep(way)
				there, err := net.Dial("unix", to)
				if err != nil {
					near.Close()
					return
				}
				go carry(near, there, at.Add(2*way))
				carry(there, near, at.Add(way))
			}()
		}
	}()
	return l
}

func carry(from, to net.Conn, open time.Time) {
	type piece struct {
		b  []byte
		at time.Time
	}
	pieces := make(chan piece, 1<<16)
	go func() {
		defer close(pieces)
		for {
			b := make([]byte, 32<<10)
			n, err := from.Read(b)
			at := time.Now()
			if at.Before(open) {
				at = open
			}
			pieces <- piece{b[:n], at.Add(way)}
			if err != nil {
				return
			}
		}
	}()
	for p := range pieces {
		time.Sleep(time.Until(p.at))
		if len(p.b) > 0 {
			to.Write(p.b)
		}
	}
	to.Close()
	from.Close()
	io.Copy(io.Discard, from)
}

// distant has the app talk with a Swarm that is far away, and does one of the two parts of that: farTimes or farWaits.
func (r *run) distant(name string, part func(p *person, chat string), alone bool, pictures string) {
	defer r.end()
	if alone {
		defer Quiet()()
	}
	p := r.sit()
	p.all, p.alone = pictures, alone
	p.env = append(p.env, "SWARM_APP_JUDGES_LATER="+p.path("later"))
	p.step = "voice from far away, " + name
	for _, name := range []string{"google", voice} {
		p.shop.Take(name, p.good)
	}
	s := &Swarm{Dir: p.path("there"), Args: []string{"--stand-in", p.shop.URL}, Env: []string{mark + "=" + p.dir}} // of this window, and not of the first
	Must(0, os.Mkdir(s.Dir, 0o700))
	s.Start()
	p.C = s.C
	defer distance(p.path("swarm", "swarm.sock"), p.path("there", "swarm.sock")).Close()
	began := time.Now()
	if !p.try(func() { part(p, p.talksFar()) }) {
		p.keepFailed()
	}
	Number("far away, "+name+": all steps, s", time.Since(began).Seconds(), 0)
	if strings.Contains(p.log("app.log"), "panicked") {
		Wrong("the app's log has a panic: %s", last(p.log("app.log")))
	}
	if _, wrong := p.shop.Seen(); len(wrong) > 0 {
		Wrong("Swarm did not keep to the protocol: %s", strings.Join(wrong, "; "))
	}
	s.Finish()
}

// thinks is a model that needs its time.
func thinks(first time.Duration) wire.Agent {
	a := plays("This is\f" + strings.TrimPrefix(firstSaid, "This is") + " A second one comes after it.")
	a.Model += "&" + url.Values{"wait": {fmt.Sprint(first.Milliseconds())}, "hold": {fmt.Sprint(untilEnd.Milliseconds())}}.Encode()
	return a
}

const thoughtOut = firstSaid + " A second one comes after it."

// farWays are those in which Swarm speaks there.
var farWays = []struct {
	name string
	by   wire.VoiceSetting
}{{"Google", wire.VoiceSetting{Provider: "google"}}, {"ElevenLabs with requests", wire.VoiceSetting{Provider: voice, Model: voiceTalk}}, {"ElevenLabs with a dialogue", wire.VoiceSetting{Provider: voice, Model: "eleven_v4_turbo"}}}

// talksFar begins a talk there.
func (p *person) talksFar() (chat string) {
	need(p.C.SetKey(bg, "google", p.good))
	need(p.C.SetKey(bg, voice, p.good))
	p.set("checks", wire.Agent{Model: "script/judge=RISKY"})
	p.set("orchestrator", thinks(untilWord))
	need(0, os.Mkdir(p.home+"/shop", 0o755))
	p.git("init", "-q", "-b", "main")
	p.git("commit", "-q", "--allow-empty", "-m", "first")
	need(p.C.CreateProject(bg, wire.Project{Name: "Shop", Folders: []string{p.home + "/shop"}}))
	p.set(wire.Hear, wire.VoiceSetting{Provider: "google"})
	p.shop.Play("google", standin.Voice{Words: "what is new today what is new today", Rest: untilSure, Ends: untilSure - 400*time.Millisecond, Late: untilHear})

	p.set(wire.Speak, farWays[0].by)
	p.open()
	p.drawn()
	p.sides("the threads of a Swarm far away", left.Dx(), right.Dx())
	p.still()
	p.key("ctrl+n")
	p.click(p.voiceButton())
	p.listens()
	p.speak(4)
	p.until("no thread was begun", func() bool {
		for _, s := range p.sessions() {
			chat = s.ID
		}
		return chat != ""
	})
	p.hearsOut("the first answer", thoughtOut)
	return
}

// farTimes measures how long an answer takes there.
func (p *person) farTimes(chat string) {
	for _, w := range farWays {
		p.set(wire.Speak, w.by)
		p.shop.Play(voice, standin.Voice{Late: untilHear})
		p.pauses()
		p.times(chat, w.name)
	}
	p.breathes(chat)
}

// farWaits has answers that take long, and some that never come.
func (p *person) farWaits(chat string) {
	p.shop.Play(voice, standin.Voice{Late: untilHear})
	p.shop.Play("google", standin.Voice{Words: "what is new today and more"})
	for i, w := range farWays {
		p.set(wire.Speak, w.by)
		long := []time.Duration{63 * time.Second, 5 * time.Second, 22 * time.Second}[i] // the app closes what it opened after a minute, and the service of a dialogue after 20 seconds without a message
		p.waitsFor(chat, w.name, long)
		p.never(chat, w.name)
	}
	p.shop.Play(voice, standin.Voice{Tires: 2 * time.Second})
	p.waitsFor(chat, "a dialogue that ended meanwhile", 5*time.Second)
	if p.shop.Ready() == 0 {
		fail("no text to speak went over a connection that was opened before")
	}
}

// speak says so many words, once the service listens too.
func (p *person) speak(words int) {
	time.Sleep(6*way + 300*time.Millisecond)
	p.words <- words
}

// end is when the last word was over.
func (p *person) end() (at time.Time) {
	time.Sleep(200 * time.Millisecond)
	p.until("the words do not end", func() bool { at = p.heardOut(); return time.Since(at) > 150*time.Millisecond })
	return
}

// times measures a round, each time from the last sound of the person.
func (p *person) times(chat, name string) {
	need(p.C.SetModel(bg, chat, thinks(untilWord)))
	var best []float64
	rounds := 1
	if p.alone {
		rounds = 2 // another program can be in the way
	}
	for range rounds {
		var mu sync.Mutex
		var text string
		var word, sentence time.Time
		ctx, stop := context.WithCancel(bg)
		go p.C.Follow(ctx, -1, "all", func(f wire.Frame, _ int64) error {
			mu.Lock()
			defer mu.Unlock()
			for _, d := range f.Text {
				if text += d.Text; word.IsZero() {
					word = time.Now()
				}
				if sentence.IsZero() && strings.Contains(text, firstSaid) {
					sentence = time.Now()
				}
			}
			return nil
		})
		p.listens()
		p.played.clear()
		n := p.count(chat)
		p.speak(4)
		over := p.end()
		m := p.said(chat, n)
		if m.Text != "what is new today" || !m.Spoken {
			fail("%s: far away Swarm got %+v", name, m)
		}
		p.hearsOut(name+": the answer from far away", thoughtOut)
		stop()
		mu.Lock()
		var now []float64
		for _, at := range []time.Time{time.UnixMilli(m.At), word.Add(way), sentence.Add(way), p.played.first()} { // as the app sees them
			now = append(now, at.Sub(over).Seconds())
		}
		mu.Unlock()
		if best == nil || now[3] < best[3] {
			best = now
		}
	}
	for i, what := range []string{"sent", "first words", "first sentence"} {
		Number(fmt.Sprintf("far away, %s, last sound to %s, s", name, what), best[i], 0)
	}
	limit := goal
	if !p.alone {
		limit = 0 // the other windows are in the way
	}
	Number(fmt.Sprintf("far away, %s, last sound to first sound, s", name), best[3], limit)
	if best[3] > goal+1 {
		fail("%s: the first sound came %.1f seconds after the last one", name, best[3])
	}
}

// breathes stops for a moment in the middle, and speaks where it is never quiet.
func (p *person) breathes(chat string) {
	p.shop.Play("google", standin.Voice{Words: "what is new today what is new today", Rest: 150 * time.Millisecond}) // the first words are final before it is known whether the person has finished, and that is long before the breath is over. The microphone can stay on beside a short answer: then the next words follow these
	p.pauses()
	n := p.count(chat)
	need(0, os.WriteFile(p.path("later"), []byte("400"), 0o600)) // the final words come first then
	p.more <- 2                                                  // the breath is in the sound, so it is as long on a busy computer
	p.speak(2)
	if m := p.said(chat, n); m.Text != "what is new today" {
		fail("a breath of 0.8 seconds sent %q", m.Text)
	}
	need(0, os.Remove(p.path("later")))
	p.hearsOut("the answer after a breath", thoughtOut)
	calm := p.played.first().Sub(time.UnixMilli(need(p.C.Messages(bg, chat, n, 1))[0].At))

	p.listens()
	n = p.count(chat)
	p.played.clear()
	p.noise.Store(steady)
	p.speak(4)
	over := p.end()
	m := p.said(chat, n)
	p.until("the answer in steady noise is not said", func() bool { return !p.played.first().IsZero() })
	p.noise.Store(0)
	took := time.UnixMilli(m.At).Sub(over)
	Number("far away, with steady noise, last sound to sent, s", took.Seconds(), 0)
	if m.Text != "what is new today" || took < early || took > most+4*way {
		fail("with steady noise %q was sent after %v", m.Text, took)
	}
	noisy := p.played.first().Sub(time.UnixMilli(m.At))
	Number("far away, sent to first sound, s", calm.Seconds(), 0)
	Number("far away, sent to first sound with steady noise, s", noisy.Seconds(), 0)
	if noisy > calm+500*time.Millisecond {
		fail("steady noise holds an answer back: its first sound came after %v, and without noise after %v", noisy, calm)
	}
	p.listens()
}

// waitsFor has an answer that takes long.
func (p *person) waitsFor(chat, name string, long time.Duration) {
	need(p.C.SetModel(bg, chat, thinks(long)))
	p.pauses()
	n, asked := p.count(chat), len(p.shop.Texts())
	p.speak(1)
	p.said(chat, n)
	p.rests("voice mode still listens after it sent")
	for end := time.Now().Add(long - time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if l, s := p.turn(); l || s || p.says() {
			fail("%s: while an answer takes long, voice mode does not wait for it quietly", name)
		}
	}
	if len(p.shop.Texts()) != asked {
		fail("%s: something was asked for before there was a text", name)
	}
	p.hearsOut(name+": an answer that took long", thoughtOut)
	p.listens()
}

// never has an answer that does not come. The person says more meanwhile, and then stops it.
func (p *person) never(chat, name string) {
	need(p.C.SetModel(bg, chat, thinks(time.Hour)))
	uses := func() (n int64) {
		for _, u := range need(p.C.Usage(bg, "result")) {
			if u.Group["result"] == wire.Speak {
				n = u.Steps
			}
		}
		return
	}
	p.pauses()
	n, asked, used := p.count(chat), slices.Clone(p.shop.Texts()), uses()
	p.speak(1)
	p.said(chat, n)
	p.rests("voice mode still listens after it sent")
	time.Sleep(6 * way) // the way to speak is open now
	p.key("space")
	p.listens()
	p.speak(2)
	p.until("what was said meanwhile did not arrive", func() bool {
		all := p.messages(chat, "user")
		return len(all) > 0 && all[len(all)-1] == "is new" // after "what": the microphone was on all the time
	})
	p.rests("voice mode still listens after it sent more")
	time.Sleep(6 * way)
	need(p.C.Stop(bg, chat))
	p.listens()
	time.Sleep(4 * way)
	if open, _ := p.shop.Lines(voice); open != 0 {
		fail("%s: %d ways to speak are still open", name, open)
	}
	if p.says() || p.out() != "" || !slices.Equal(p.shop.Texts(), asked) || uses() != used {
		fail("%s: an answer that never came was not closed quietly: %q was asked for, %q was heard, and %d uses were counted", name, p.shop.Texts()[len(asked):], p.out(), uses()-used)
	}
}
