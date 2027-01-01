// Command voice checks hearing and speaking: who does it, the two streams, every fault, what it costs,
// and that nothing of it is kept. It uses Swarm only through its API. The provider "script" does it
// without a service, "played" over the network with a made-up service of bench/services/standin, and the
// real ones with a stand-in that speaks their protocol.
//
//	go run ./bench/voice          every part, about two minutes
//	go run ./bench/voice words    one part: choice, rights, words, turns, longer, sound, faults, silence, cost, time, openai or made
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	. "swarm/bench/kit"
	"swarm/bench/services/standin"
	"swarm/client"
	"swarm/internal/prices"
	"swarm/internal/provider"
	"swarm/internal/provider/script"
	"swarm/wire"
)

var bg = context.Background()

// speaker is a way to speak; without a model it is the recommended one.
type speaker struct{ provider, model string }

// network are the services that are played over the network, each with its own protocol, and speakers
// the ways in which those of them speak that do.
var (
	network  = []string{"played", "google", "openai", "elevenlabs"}
	speakers = []speaker{{"played", ""}, {"google", ""}, {"elevenlabs", ""}, {"elevenlabs", flash}}
)

func main() {
	Main("voice", Part{Name: "choice", Run: choice}, Part{Name: "rights", Run: rights}, Part{Name: "words", Run: words}, Part{Name: "turns", Run: turns}, Part{Name: "longer", Run: longer}, Part{Name: "sound", Run: sound}, Part{Name: "faults", Run: faults},
		Part{Name: "silence", Run: silence}, Part{Name: "cost", Run: cost}, Part{Name: "time", Run: times}, Part{Name: "openai", Run: openai}, Part{Name: "made", Run: made})
}

type world struct {
	*Swarm
	at     *standin.Server
	hidden []string // what must be in no file and no log
}

func begin() *world {
	w := &world{}
	keys := map[string]string{}
	for _, name := range []string{"played", "played-too", "google", "openai", "elevenlabs"} {
		keys[name] = "made-up-" + strings.ToLower(rand.Text())
		w.hidden = append(w.hidden, keys[name])
	}
	w.at = standin.Start(keys)
	w.Swarm = &Swarm{Dir: Must(os.MkdirTemp("", "swarm-bench")), Args: []string{"--stand-in", w.at.URL, "--played-voices"}}
	w.Start()
	Must(0, w.C.Set(bg, "checks", map[string]string{"model": "script/judge=RISKY"}))
	return w
}

func (w *world) connect(name string) { Must(w.C.SetKey(bg, name, w.at.Key(name))) }

func (w *world) end() {
	defer w.at.Close()
	w.End(syscall.SIGTERM)
	filepath.WalkDir(w.Dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || filepath.Dir(path) == filepath.Join(w.Dir, "keys") {
			return nil
		}
		b, _ := os.ReadFile(path)
		for _, h := range w.hidden {
			if bytes.Contains(b, []byte(h)) {
				Wrong("%q is in the file %s", h, strings.TrimPrefix(path, w.Dir))
			}
		}
		return nil
	})
	if _, wrong := w.at.Seen(); len(wrong) > 0 {
		Wrong("Swarm did not keep to the protocol: %s", strings.Join(wrong, "; "))
	}
	w.Start()
	w.Finish()
}

func (w *world) setting(key string) (v wire.VoiceSetting) {
	var list []wire.Setting
	Must(0, w.C.Settings(bg, &list))
	for _, s := range list {
		if s.Key == key {
			json.Unmarshal(s.Value, &v)
		}
	}
	return v
}

func (w *world) use(what, provider, model string) {
	Must(0, w.C.Set(bg, what, wire.VoiceSetting{Provider: provider, Model: model}))
}

// heard is what came back.
type heard struct {
	guesses int
	finals  int
	guess   string // the last one
	text    string // all that is final
	end     string
	err     error
}

// hear sends pieces of sound, and waits as long as wait says after each.
func (w *world) hear(ctx context.Context, wait time.Duration, pieces ...[]byte) (h heard) {
	in, out := io.Pipe()
	defer in.Close()
	h.err = w.C.Hear(ctx, in, func(n wire.VoiceNews) error {
		switch {
		case n.Rate > 0:
			pieces := stretch(n.Rate, pieces...)
			go func() {
				for _, p := range pieces {
					if _, err := out.Write(p); err != nil {
						return
					}
					time.Sleep(wait)
				}
				out.Close()
			}()
		case n.Text != nil && n.Final:
			h.text += *n.Text
			h.guess = ""
			h.finals++
		case n.Text != nil:
			h.guess = *n.Text
			h.guesses++
		}
		h.end = n.End
		return nil
	})
	return h
}

// stretch gives sound of package script another rate. It is cut at the same places as before.
func stretch(rate int, pieces ...[]byte) (list [][]byte) {
	if rate == script.HearRate {
		return pieces
	}
	all := bytes.Join(pieces, nil)
	var b []byte
	for i := range len(all) / 2 * rate / script.HearRate {
		n := i * script.HearRate / rate
		b = append(b, all[2*n:2*n+2]...)
	}
	done, from := 0, 0
	for _, p := range pieces {
		done += len(p)
		to := min(done*rate/script.HearRate, len(b))
		list, from = append(list, b[from:to]), to
	}
	return list
}

func kind(err error) string {
	var e *client.VoiceFailed
	if errors.As(err, &e) {
		return e.Kind
	}
	return fmt.Sprint("no answer of Swarm: ", err)
}

// choice is who hears and who speaks, and what a person reads if nobody can.
func choice() {
	fmt.Println("choice: who hears and who speaks")
	w := begin()
	defer w.end()
	nobody := func(when, do, why string) {
		hear, speak, err := w.C.Voice(bg)
		if err != nil || hear.Ready || speak.Ready || hear.Do != do || speak.Do != do || !strings.Contains(hear.Problem, why) || !strings.Contains(speak.Problem, why) {
			Wrong("%s: %+v, %+v, %v", when, hear, speak, err)
		}
		h := w.hear(bg, 0, script.Tone())
		err = w.C.Speak(bg, strings.NewReader("Hello."), func(wire.VoiceNews) error { return nil })
		if kind(h.err) != do || kind(err) != do || !strings.Contains(err.Error(), why) {
			Wrong("%s: hearing says %v, and speaking %v", when, h.err, err)
		}
	}
	is := func(when, name string) {
		hear, speak, err := w.C.Voice(bg)
		if err != nil || !hear.Ready || !speak.Ready || hear.Provider != name || speak.Provider != name || hear.Model == "" || speak.Model == "" {
			Wrong("%s: not %s, but %+v, %+v, %v", when, name, hear, speak, err)
		}
	}
	// The script can, but it recommends nothing, so the person has to say so.
	nobody("at the beginning", wire.Choose, "Nobody is chosen yet")
	w.connect("played-too")
	is("the first one", "played-too")
	w.connect("played") // before it in the alphabet
	is("with a second one", "played-too")
	p := Must(w.C.Providers(bg))["played"]
	if !p.VoiceOnly || !p.Ready || len(p.Models) > 0 || len(p.Hears) == 0 || len(p.Speaks) == 0 || len(p.Voices) != 2 || strings.Join(p.Can, " ") != "hear speak" {
		Wrong("a provider with only voice is %+v", p)
	}
	if err := w.C.Set(bg, wire.InUse, "played"); err == nil || !strings.Contains(err.Error(), "no models for agents") {
		Wrong("a provider with only voice can be in use: %v", err)
	}
	if s, err := w.C.Create(bg, wire.NewSession{Kind: wire.Chat, Title: "nobody"}); err == nil && !strings.HasPrefix(s.Model, "claude/") { // which can be signed in here
		Wrong("a thread begins with the model %q, with nothing but voice", s.Model)
	}

	// It has trouble, also over a restart, and is removed. Nothing takes its place.
	good := w.at.Key("played-too")
	w.at.Take("played-too", "made-up-other")
	w.End(syscall.SIGKILL)
	w.Start()
	nobody("with a key that is not good any more", wire.Connect, "Played Too")
	w.at.Take("played-too", good)
	Must(w.C.SetKey(bg, "played-too", ""))
	nobody("removed", wire.Connect, "There is no key for Played Too")

	// The person chooses.
	for what, v := range map[string]wire.VoiceSetting{wire.Hear: {Provider: "claude"}, wire.Speak: {Model: "x"}} {
		if err := w.C.Set(bg, what, v); err == nil {
			Wrong("%+v can be set for %s", v, what)
		}
	}
	w.use(wire.Hear, "played", "")
	Must(0, w.C.Set(bg, wire.Speak, wire.VoiceSetting{Provider: "played", Voice: "high"}))
	is("chosen", "played")
	Must(0, w.C.Speak(bg, strings.NewReader("Hello."), func(wire.VoiceNews) error { return nil }))
	if got := w.at.Texts(); len(got) != 1 || got[0] != "played: high: Hello." {
		Wrong("the voice is not the one that was chosen: %q", got)
	}
	Must(0, w.C.Set(bg, wire.Hear, struct{}{})) // Swarm chooses again
	if got := w.setting(wire.Hear); got.Provider != "played" && got.Provider != "" {
		Wrong("without a choice it is %+v", got)
	}
	is("left to Swarm", "played")

	// A command of an agent can do none of it.
	Must(0, w.C.Set(bg, wire.Permissions, wire.Bypass))
	repo := Must(os.MkdirTemp("", "swarm-voice"))
	defer os.RemoveAll(repo)
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.name=Person", "-c", "user.email=person@example.com", "commit", "-q", "--allow-empty", "-m", "first"}} {
		Must(exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput())
	}
	curl := "curl -s --unix-socket " + client.Socket(w.Dir) + " http://swarm/v1/"
	line := func(s string) provider.Call {
		return provider.Call{Name: "bash", Input: Must(json.Marshal(map[string]string{"command": s}))}
	}
	s := Must(w.C.Create(bg, wire.NewSession{Title: "an agent", Model: "script/calls=1&rate=1000", Repo: repo}))
	Must(w.C.Send(bg, s.ID, "", script.Calls([]provider.Call{line(curl + `settings/speak -X PUT -d '{"provider":"script"}'`), line(curl + "speak -d hello"), line(curl + "hear -d hello")})))
	w.WaitIdle(20 * time.Second)
	no := 0
	for _, m := range Must(w.C.Messages(bg, s.ID, 0, 100)) {
		if m.Role == "tools" && strings.Contains(m.Text, "only the person") {
			no++
		}
	}
	if no != 3 || w.setting(wire.Speak).Provider != "played" {
		Wrong("a command of an agent was refused %d of 3 times, and who speaks is %+v", no, w.setting(wire.Speak))
	}
}

// words is hearing, with pauses, and hanging up.
func words() {
	fmt.Println("words: hearing")
	w := begin()
	defer w.end()
	for _, name := range network {
		w.connect(name)
	}
	said := []string{"zebrafish", "umbrellas", "übermorgen", "kaleidoscope"}
	w.hidden = append(w.hidden, said...)
	for _, name := range network {
		w.at.Play(name, standin.Voice{Words: strings.Join(said, " ")})
	}
	tone, gap, pause := script.Tone(), script.Pause(60*time.Millisecond), script.Pause(500*time.Millisecond)
	for _, name := range append(slices.Clone(network), "script") {
		model := ""
		if name == "script" { // whose words are its model, so they are in the setting
			said = []string{"one", "two", "drei", "four"}
			model = "words=" + strings.Join(said, "+")
		}
		w.use(wire.Hear, name, model)
		// Cut in odd places: a piece can end in the middle of a sample.
		all := bytes.Join([][]byte{tone, gap, tone, pause, tone, gap, tone}, nil)
		h := w.hear(bg, 5*time.Millisecond, all[:1001], all[1001:9000], all[9000:15003], all[15003:])
		if h.err != nil || h.end != wire.Done || h.text != strings.Join(said, " ") || h.guesses != 8 || h.guess != "" {
			Wrong("%s: heard %+v", name, h)
		}
		// Words come while the sound still goes on, and hanging up ends it.
		ctx, stop := context.WithCancel(bg)
		in, out := io.Pipe()
		var hungUp time.Time
		err := w.C.Hear(ctx, in, func(n wire.VoiceNews) error {
			if n.Rate > 0 {
				go out.Write(stretch(n.Rate, tone)[0])
			} else if n.Text != nil && *n.Text == said[0] {
				hungUp = time.Now()
				stop()
			}
			return nil
		})
		stop()
		out.Close()
		if hungUp.IsZero() {
			Wrong("%s: no word came before the end of the sound: %v", name, err)
		} else if name != "script" {
			w.hangsUp(name, "hearing", hungUp)
		}
	}
}

// turns is somebody who says when they have finished: then the words are final at once, and more can follow.
func turns() {
	fmt.Println("turns: the client says when the person has finished")
	w := begin()
	defer w.end()
	for _, name := range network {
		w.connect(name)
		w.at.Play(name, standin.Voice{Words: "one two three four"})
	}
	for _, name := range append(slices.Clone(network), "script") {
		model := ""
		if name == "script" {
			model = "words=one+two+three+four"
		}
		w.use(wire.Hear, name, model)
		in, out := io.Pipe()
		say := func(rate int) {
			for _, piece := range stretch(rate, script.Tone(), script.Pause(60*time.Millisecond), script.Tone(), script.Pause(60*time.Millisecond)) {
				out.Write(client.Frame(piece))
			}
			out.Write(client.Frame(nil)) // long before a service finds a pause
		}
		text, end, rate, finals := "", "", 0, 0
		var asked time.Time
		var took time.Duration
		err := w.C.HearTurns(bg, in, func(n wire.VoiceNews) error {
			if n.Rate > 0 {
				if rate = n.Rate; !n.Turns {
					Wrong("%s: Swarm does not say that it takes turns", name)
				}
				asked = time.Now()
				go say(rate)
			}
			if n.Text != nil && n.Final && *n.Text != "" {
				text += *n.Text
				took = max(took, time.Since(asked))
				if finals++; finals == 1 {
					asked = time.Now()
					go say(rate)
				} else {
					go func() {
						out.Write(client.Frame(nil)) // nothing was said, which is no fault
						out.Close()
					}()
				}
			}
			end = n.End
			return nil
		})
		if err != nil || end != wire.Done || text != "one two three four" || finals != 2 {
			Wrong("%s: two turns were %q in %d pieces, %q, %v", name, text, finals, end, err)
		}
		if took > 700*time.Millisecond {
			Wrong("%s: the words of a turn were final after %v", name, took)
		}
	}
	in, out := io.Pipe()
	go out.Write([]byte{255, 255, 255, 255})
	if err := w.C.HearTurns(bg, in, func(wire.VoiceNews) error { return nil }); kind(err) != "bad" {
		Wrong("a piece that is far too long: %v", err)
	}
}

// longer is somebody who speaks for longer than a connection of the service lasts.
func longer() {
	fmt.Println("longer: hearing over several connections")
	w := begin()
	defer w.end()
	w.connect("google")
	w.use(wire.Hear, "google", "")
	var said []string
	var all []byte
	for i := range 40 {
		said = append(said, fmt.Sprintf("word%d", i))
		all = append(append(all, script.Tone()...), script.Pause([]time.Duration{150, 150, 150, 150, 600}[i%5]*time.Millisecond)...)
	}
	w.at.Play("google", standin.Voice{Words: strings.Join(said, " "), Lasts: 3 * time.Second})
	began := time.Now()
	in, out := io.Pipe()
	var h heard
	h.err = w.C.Hear(bg, in, func(n wire.VoiceNews) error {
		if n.Rate > 0 {
			go func() { // as fast as somebody speaks
				for at := 0; at < len(all); at += 1000 {
					time.Sleep(time.Until(began.Add(time.Duration(at) * time.Second / 2 / script.HearRate)))
					out.Write(all[at:min(at+1000, len(all))])
				}
				out.Close()
			}()
		}
		if n.Text != nil && n.Final {
			h.text += *n.Text
		}
		h.end = n.End
		return nil
	})
	got := w.at.Sounds("google")
	if h.err != nil || h.end != wire.Done || h.text != strings.Join(said, " ") {
		Wrong("longer: heard %+v", h)
	}
	if len(got) < 4 || !bytes.Equal(bytes.Join(got, nil), all) {
		Wrong("longer: %d connections got %d bytes of sound, and not the %d that were sent", len(got), len(bytes.Join(got, nil)), len(all))
	}
}

// hangsUp looks whether the service is hung up on.
func (w *world) hangsUp(name, what string, at time.Time) {
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(2 * time.Millisecond) {
		if open, ended := w.at.Lines(name); open == 0 {
			if took := ended.Sub(at); took > time.Second {
				Wrong("%s, %s: the service was hung up on after %v", name, what, took)
			}
			return
		} else if time.Now().After(end) {
			Wrong("%s, %s: the service was not hung up on", name, what)
			return
		}
	}
}

// sound is speaking a text that still grows, and hanging up.
func sound() {
	fmt.Println("sound: speaking")
	w := begin()
	defer w.end()
	for _, name := range network {
		w.connect(name)
	}
	first, rest := "The narwhal swims under the ice, far from here. ", "Then it löst sich auf 🐋 and "+strings.Repeat("nobody saw the narwhal again. ", 30)
	w.hidden = append(w.hidden, "narwhal")
	for _, by := range append(slices.Clone(speakers), speaker{"script", "sound"}) {
		name := by.provider + "/" + by.model
		w.use(wire.Speak, by.provider, by.model)
		in, out := io.Pipe()
		go io.WriteString(out, first+rest[:12]) // which is in the middle of a letter
		var pcm []byte
		more, end := false, ""
		said, from, far := "", 0, 0 // a piece, where its sound begins, and how far the worst one is from its sound
		piece := func() {
			got, want := []rune(script.Spoken(pcm[min(from, len(pcm)):])), []rune(said)
			far = max(far, len(got)-len(want), len(want)-len(got))
		}
		err := w.C.Speak(bg, in, func(n wire.VoiceNews) error {
			if n.Said != "" {
				piece()
				said, from = n.Said, len(pcm)
			}
			if n.Rate > 0 && n.Rate != script.SpeakRate || len(n.Sound)%2 != 0 {
				Wrong("%s: the sound has the rate %d and %d bytes", name, n.Rate, len(n.Sound))
			}
			pcm, end = append(pcm, n.Sound...), n.End
			if !more && len(pcm) > 0 { // before the text is whole
				more = true
				go func() {
					io.WriteString(out, rest[12:])
					out.Close()
				}()
			}
			return nil
		})
		// The spaces between two pieces are not spoken.
		plain := func(s string) string { return strings.Join(strings.Fields(s), "") }
		if got := script.Spoken(pcm); err != nil || end != wire.Done || plain(got) != plain(first+rest) {
			Wrong("%s: spoken was %.200q, %q, %v", name, got, end, err)
		}
		if piece(); said == "" || far > 1 {
			Wrong("%s: a piece of the text is %d letters longer or shorter than its sound", name, far)
		}
	}
	// Who does not listen on pays only for what was asked until then.
	long := strings.Repeat("One more sentence that nobody hears to its end. ", 2000)
	for _, by := range speakers {
		w.use(wire.Speak, by.provider, by.model)
		asked, counted := len(w.at.Texts()), Must(w.C.Usage(bg, ""))[0].Steps
		ctx, stop := context.WithCancel(bg)
		var hungUp time.Time
		w.C.Speak(ctx, strings.NewReader(long), func(n wire.VoiceNews) error {
			if n.Sound != nil {
				time.Sleep(300 * time.Millisecond)
				hungUp = time.Now()
				stop()
			}
			return nil
		})
		stop()
		w.hangsUp(by.provider, "speaking", hungUp)
		if all := w.at.Texts()[asked:]; len(all) > 20 || len(strings.Join(all, "")) > 8000 {
			Wrong("%s was asked for %d pieces with %d letters of a text that was stopped at once", by, len(all), len(strings.Join(all, "")))
		}
		for end := time.Now().Add(5 * time.Second); Must(w.C.Usage(bg, ""))[0].Steps == counted; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) { // it is, a moment after hanging up
				Wrong("%s: a text that was stopped was not counted", by)
				break
			}
		}
		// No words are no sound, and cost nothing.
		before := Must(w.C.Usage(bg, ""))[0].Steps
		if err := w.C.Speak(bg, strings.NewReader(" \n"), func(wire.VoiceNews) error { return nil }); err != nil {
			Wrong("%s: an empty text: %v", by, err)
		}
		if after := Must(w.C.Usage(bg, ""))[0].Steps; after != before {
			Wrong("%s: an empty text was counted", by)
		}
	}
}

// faults says how each of them ends, for hearing and for speaking.
func faults() {
	fmt.Println("faults: how they end")
	w := begin()
	defer w.end()
	for _, name := range network {
		w.connect(name)
	}
	text := "A sentence that is long enough to be spoken alone. "
	for _, f := range []struct{ fault, kind, say string }{
		{script.WrongKey, "sign_in", "does not accept the key"},
		{script.Unpaid, "sign_in", "paid first"},
		{script.Limit, "limit", "limit of"},
		{script.Busy, "busy", "trouble"},
		{script.Break, "busy", "was cut"},
		{string(standin.Trouble), "busy", "trouble"},
	} {
		for _, by := range append(slices.Clone(speakers), speaker{"openai", ""}, speaker{"script", ""}) {
			name := by.provider
			w.at.Play(name, standin.Voice{Words: "one two", Fault: f.fault})
			speaks := name != "openai"
			if name == "script" && f.fault == string(standin.Trouble) {
				continue
			}
			hearing, model := "", by.model
			if name == "script" {
				hearing = "words=one+two&fault=" + strings.ReplaceAll(f.fault, " ", "+")
				model = hearing
			}
			w.use(wire.Hear, name, hearing)
			h := w.hear(bg, 0, script.Tone(), script.Pause(time.Second))
			ends := map[string]error{wire.Hear: h.err}
			var pcm []byte
			if speaks {
				w.use(wire.Speak, name, model)
				ends[wire.Speak] = w.C.Speak(bg, strings.NewReader(text), func(n wire.VoiceNews) error {
					pcm = append(pcm, n.Sound...)
					return nil
				})
			}
			middle := f.fault == script.Break || f.fault == string(standin.Trouble)
			for what, err := range ends {
				var e *client.VoiceFailed
				say := f.say
				if what == wire.Speak && by.model == flash && middle {
					say = "was cut" // a sound alone cannot say why it ends
				}
				silent := name == "google" || name == "elevenlabs" // about when a limit ends
				if !errors.As(err, &e) || e.Kind != f.kind || !strings.Contains(e.Error(), say) || strings.Contains(e.Error(), "made-up") {
					Wrong("%s, %s, %s: %v (%s)", by, f.fault, what, err, kind(err))
				} else if left := time.Until(time.UnixMilli(e.Until)); silent && e.Until != 0 {
					Wrong("%s, %s: it does not say when a limit ends, but Swarm says in %v", name, what, left)
				} else if f.fault == script.Limit && !silent && (left < 5*time.Second || left > 13*time.Second) {
					Wrong("%s, %s: the limit ends in %v", name, what, left)
				}
			}
			if middle != (h.guesses > 0) || speaks && middle != (len(pcm) > 0) {
				Wrong("%s, %s: %d guesses and %d bytes of sound came before it", name, f.fault, h.guesses, len(pcm))
			}
		}
	}
	// It goes on after all of them.
	for _, name := range network {
		w.at.Play(name, standin.Voice{Words: "good"})
		w.use(wire.Hear, name, "")
		if h := w.hear(bg, 0, script.Tone()); h.err != nil || h.text != "good" {
			Wrong("%s, after the faults: %+v", name, h)
		}
	}
}

// silence is a microphone that somebody forgot, and services that say nothing.
func silence() {
	fmt.Println("silence: 30 seconds without a word")
	var all sync.WaitGroup
	for _, name := range []string{"played", "google"} { // the part openai has its own
		all.Go(func() { silent(name) })
	}
	all.Go(elevenSilence)
	all.Go(early)
	all.Wait()
}

func silent(name string) {
	w := begin()
	defer w.end()
	w.connect(name)
	w.at.Play(name, standin.Voice{Words: "hello"})
	w.use(wire.Hear, name, "")
	quiet := make([][]byte, 400) // 40 seconds
	for i := range quiet {
		quiet[i] = script.Pause(100 * time.Millisecond)
	}
	began := time.Now()
	h := w.hear(bg, 100*time.Millisecond, append([][]byte{script.Tone()}, quiet...)...)
	if took := time.Since(began); h.err != nil || h.end != wire.Silence || h.text != "hello" || took < 29*time.Second || took > 35*time.Second {
		Wrong("%s: after silence it ended in %v with %+v", name, took, h)
	}
	w.hangsUp(name, "silence", time.Now())
	// A service that says nothing at all: after the end of the sound, and of the text.
	w.at.Play(name, standin.Voice{Fault: script.Silent})
	w.use(wire.Speak, name, "")
	var wg sync.WaitGroup
	wg.Go(func() {
		began := time.Now()
		if h := w.hear(bg, 0, script.Tone()); kind(h.err) != "busy" || time.Since(began) > 15*time.Second {
			Wrong("%s: a silent service when hearing: %+v after %v", name, h, time.Since(began))
		}
	})
	wg.Go(func() {
		began := time.Now()
		if err := w.C.Speak(bg, strings.NewReader("Hello there."), func(wire.VoiceNews) error { return nil }); kind(err) != "busy" || time.Since(began) > 35*time.Second {
			Wrong("%s: a silent service when speaking: %v after %v", name, err, time.Since(began))
		}
	})
	// Swarm can end meanwhile.
	go w.C.Hear(bg, &endless{}, func(wire.VoiceNews) error { return nil })
	wg.Wait()
	began = time.Now()
	w.End(syscall.SIGTERM)
	if took := time.Since(began); took > 5*time.Second {
		Wrong("Swarm took %v to end while it heard somebody", took)
	}
	w.Start()
}

// early opens every way to speak long before there is a text, and some for nothing.
func early() {
	w := begin()
	defer w.end()
	var all sync.WaitGroup
	const text = "Now there is something to say at last."
	uses := func() int64 { return Must(w.C.Usage(bg, ""))[0].Steps }
	for _, name := range network {
		w.connect(name)
	}
	w.hear(bg, 0, script.Tone()) // so that there is one use
	before := uses()
	for _, by := range speakers {
		w.use(wire.Speak, by.provider, by.model)
		ready := make(chan bool, 2)
		open := func(ctx context.Context, in io.Reader, pcm *[]byte) error {
			return w.C.Speak(ctx, in, func(n wire.VoiceNews) error {
				if n.Rate > 0 {
					ready <- true
				}
				*pcm = append(*pcm, n.Sound...)
				return nil
			})
		}
		ctx, stop := context.WithCancel(bg)
		nothing, _ := io.Pipe()
		all.Go(func() { open(ctx, nothing, new([]byte)) })
		<-ready
		stop()
		in, out := io.Pipe()
		all.Go(func() {
			var pcm []byte
			if err := open(bg, in, &pcm); err != nil || strings.TrimSpace(script.Spoken(pcm)) != text {
				Wrong("%s: a text long after the way to speak was open: %q, %v", by, script.Spoken(pcm), err)
			}
		})
		<-ready
		all.Go(func() {
			time.Sleep(32 * time.Second)
			io.WriteString(out, text)
			out.Close()
		})
	}
	time.Sleep(30 * time.Second)
	if got := w.at.Texts(); len(got) > 0 || uses() != before {
		Wrong("before there was a text, %q was asked for, and %d uses were counted", got, uses()-before)
	}
	all.Wait()
	if got := len(w.at.Texts()); got < len(speakers) || uses() != before+int64(len(speakers)) {
		Wrong("%d texts were asked for, and %d uses were counted", got, uses()-before)
	}
	if w.at.Ready() == 0 {
		Wrong("no text went over a connection that was open before")
	}
}

// endless is a microphone that nobody turns off.
type endless struct{}

func (endless) Read(b []byte) (int, error) {
	time.Sleep(20 * time.Millisecond)
	clear(b[:640])
	return 640, nil
}

// cost is what each use is counted as.
func cost() {
	fmt.Println("cost: each use is counted, as voice")
	w := begin()
	defer w.end()
	w.connect("played")
	w.at.Play("played", standin.Voice{Words: "one two three"})
	hear, speak, _ := w.C.Voice(bg)
	w.hear(bg, 0, script.Tone(), script.Pause(3900*time.Millisecond))
	text := "Exactly this is what it says."
	Must(0, w.C.Speak(bg, strings.NewReader(text), func(wire.VoiceNews) error { return nil }))
	google := prices.List()["google"]
	in, out := google.Hear.Models[hear.Model].Rates[0], google.Speak.Models[speak.Model].Rates[0]
	for _, r := range google.Speak.Models[speak.Model].Rates {
		if r.From <= time.Now().UTC().Format(time.DateOnly) {
			out = r
		}
	}
	n := float64(len(text))
	want := int64(math.Round((100**in.SoundIn+1**in.TextOut)*1e3)) + int64(math.Round((n**out.TextIn+n**out.SoundOut)*1e3)) // 25 tokens a second
	all := Must(w.C.Usage(bg, "kind,provider,result"))
	sum, results := int64(0), ""
	for _, u := range all {
		if u.Group["kind"] != wire.Voiced || u.Group["provider"] != "played" || u.Steps != 1 || u.Unpriced != 0 {
			Wrong("cost: %+v", u)
		}
		sum += u.Cost
		results += u.Group["result"] + " "
	}
	if sum != want || results != "hear speak " {
		Wrong("cost: %s cost %d, not %d", results, sum, want)
	}
	// Without tokens the time counts, and without a price it is not known.
	w.use(wire.Hear, "script", "words=one")
	w.hear(bg, 0, script.Tone())
	var steps []wire.Step
	ctx, stop := context.WithTimeout(bg, time.Second)
	w.C.Follow(ctx, 0, "none", func(f wire.Frame, _ int64) error {
		for _, e := range f.Events {
			if e.Step != nil {
				steps = append(steps, *e.Step)
			}
		}
		return nil
	})
	stop()
	if len(steps) != 3 || steps[0].Sound != 4000 || steps[1].Characters != int64(n) || steps[2].Sound != 100 || steps[2].Cost != nil || steps[2].Session != "" {
		Wrong("cost: the steps are %+v", steps)
	}
	googles(w)
	w.elevenCost()
	// A price that changes on a day.
	for day, dollars := range map[string]float64{"2026-12-31": 9.5, "2027-01-01": 19} {
		if got, ok := prices.VoiceCost(wire.Speak, "google", "gemini-3.8-flash-tts", Must(time.Parse(time.DateOnly, day)), provider.VoiceUsage{TextIn: 1e6, SoundOut: 1e6}); !ok || got != int64(dollars*1e9) {
			Wrong("cost: a million tokens in and out cost %d on %s", got, day)
		}
	}
	for name, s := range prices.List() {
		for _, l := range []*wire.VoiceList{s.Hear, s.Speak} {
			if l == nil {
				continue
			}
			for id := range l.Models {
				if _, both := s.Models[id]; both {
					Wrong("%s of %s is among the models for agents", id, name)
				}
			}
		}
	}
	minute := prices.List()["google"].Hear.Models[hear.Model].Rates[0].Minute
	if got, ok := prices.VoiceCost(wire.Hear, "google", hear.Model, time.Now(), provider.VoiceUsage{Sound: 30 * time.Second}); !ok || got != int64(math.Round(*minute*5e8)) {
		Wrong("cost: half a minute costs %d", got)
	}
}

// googles is what Google counts, and what its page of prices says if somebody hangs up before it does.
func googles(w *world) {
	w.connect("google")
	w.at.Play("google", standin.Voice{Words: "one two three"})
	w.use(wire.Hear, "google", "")
	w.use(wire.Speak, "google", "")
	used := func() (cost int64) {
		for _, u := range Must(w.C.Usage(bg, "provider")) {
			if u.Group["provider"] == "google" {
				if u.Unpriced != 0 {
					Wrong("cost: google has %d uses without a price", u.Unpriced)
				}
				return u.Cost
			}
		}
		return 0
	}
	last := int64(0)
	is := func(what string, least, most float64) { // dollars for a million
		all := used()
		for end := time.Now().Add(5 * time.Second); all == last && time.Now().Before(end); all = used() {
			time.Sleep(20 * time.Millisecond)
		}
		if got := float64(all-last) / 1e3; got < least-.01 || got > most+.01 {
			Wrong("cost: %s of google cost %.2f, not %.2f to %.2f", what, got, least, most)
		}
		last = all
	}
	in, out := prices.List()["google"].Hear.Models["gemini-transcribe-live-1"].Rates[0], prices.List()["google"].Speak.Models["gemini-3.8-flash-tts"].Rates[0]
	for _, r := range prices.List()["google"].Speak.Models["gemini-3.8-flash-tts"].Rates {
		if r.From <= time.Now().UTC().Format(time.DateOnly) {
			out = r
		}
	}
	// Two turns: 100 ms with a pause of a second, and 100 ms. The first ends 0.4 seconds after its word.
	w.hear(bg, 0, script.Tone(), script.Pause(time.Second), script.Tone())
	is("two turns", 28**in.SoundIn+2**in.TextOut, 30**in.SoundIn+2**in.TextOut)
	text := "Exactly this is what it says."
	Must(0, w.C.Speak(bg, strings.NewReader(text), func(wire.VoiceNews) error { return nil }))
	read, spoke := standin.SpeakTokens(text)
	full := float64(read)**out.TextIn + float64(spoke)**out.SoundOut
	is("a text", full, full)
	// Somebody hangs up in the middle, before Google counts: 25 tokens are a second of sound, and 175 the words of a minute.
	ctx, stop := context.WithCancel(bg)
	sound, more := io.Pipe()
	go more.Write(script.Tone())
	w.C.Hear(ctx, sound, func(n wire.VoiceNews) error {
		if n.Text != nil && *n.Text == "one" {
			stop()
		}
		return nil
	})
	is("hearing that was cut off", 3**in.SoundIn+1**in.TextOut, 3**in.SoundIn+1**in.TextOut)
	text = strings.Repeat("Nobody hears this, ", 90) + "or that." // one piece
	read, spoke = standin.SpeakTokens(text)
	ctx, stop = context.WithCancel(bg)
	w.C.Speak(ctx, strings.NewReader(text), func(n wire.VoiceNews) error {
		if n.Sound != nil {
			stop()
		}
		return nil
	})
	is("speaking that was cut off", float64(read)**out.TextIn+1**out.SoundOut, float64(read)**out.TextIn+float64(spoke)**out.SoundOut)
}

// times is how long Swarm takes on the way, with a service that answers at once.
func times() {
	fmt.Println("time: from the last sound to the word")
	w := begin()
	defer w.end()
	w.connect("played")
	w.at.Play("played", standin.Voice{Words: "now"})
	defer Quiet()()
	tone := script.Tone()
	var guess, final, spoken []float64
	for range 40 {
		in, out := io.Pipe()
		var sent time.Time
		Must(0, w.C.Hear(bg, in, func(n wire.VoiceNews) error {
			switch {
			case n.Rate > 0:
				go func() {
					sent = time.Now()
					out.Write(tone)
				}()
			case n.Text != nil && n.Final:
				final = append(final, MS(sent))
			case n.Text != nil && *n.Text == "now":
				guess = append(guess, MS(sent))
				sent = time.Now()
				out.Close()
			}
			return nil
		}))
		began, first := time.Now(), true
		Must(0, w.C.Speak(bg, strings.NewReader("This is said."), func(n wire.VoiceNews) error {
			if n.Sound != nil && first {
				first = false
				spoken = append(spoken, MS(began))
			}
			return nil
		}))
	}
	Number("sound to guess p99 ms", P99(guess), 50)
	Number("end of sound to word p99 ms", P99(final), 50)
	Number("text to sound p99 ms", P99(spoken), 100)
}
