// Command voice checks hearing and speaking: who does it, the two streams, every fault, what it costs,
// and that nothing of it is kept. It uses Swarm only through its API. The provider "script" does it
// without a service, "played" over the network with a made-up service of bench/services/standin, and
// "openai" with the stand-in of a real one.
//
//	go run ./bench/voice          every part, about a minute and a half
//	go run ./bench/voice words    one part: choice, words, sound, faults, silence, cost, time or openai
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

func main() {
	Main("voice", Part{Name: "choice", Run: choice}, Part{Name: "words", Run: words}, Part{Name: "sound", Run: sound}, Part{Name: "faults", Run: faults},
		Part{Name: "silence", Run: silence}, Part{Name: "cost", Run: cost}, Part{Name: "time", Run: times}, Part{Name: "openai", Run: openai})
}

type world struct {
	*Swarm
	at     *standin.Server
	hidden []string // what must be in no file and no log
}

func begin() *world {
	w := &world{}
	keys := map[string]string{}
	for _, name := range []string{"played", "played-too", "openai"} {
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
	w.connect("played")
	w.connect("openai")
	said := []string{"zebrafish", "umbrellas", "übermorgen", "kaleidoscope"}
	w.hidden = append(w.hidden, said...)
	for _, name := range []string{"played", "openai"} {
		w.at.Play(name, standin.Voice{Words: strings.Join(said, " ")})
	}
	tone, gap, pause := script.Tone(), script.Pause(60*time.Millisecond), script.Pause(500*time.Millisecond)
	for _, name := range []string{"played", "openai", "script"} {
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

// hangsUp looks whether the service is hung up on.
func (w *world) hangsUp(service, what string, at time.Time) {
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(2 * time.Millisecond) {
		if open, ended := w.at.Lines(service); open == 0 {
			if took := ended.Sub(at); took > time.Second {
				Wrong("%s: the service was hung up on after %v", what, took)
			}
			return
		} else if time.Now().After(end) {
			Wrong("%s: the service was not hung up on", what)
			return
		}
	}
}

// sound is speaking a text that still grows, and hanging up.
func sound() {
	fmt.Println("sound: speaking")
	w := begin()
	defer w.end()
	w.connect("played")
	first, rest := "The narwhal swims under the ice, far from here. ", "Then it löst sich auf 🐋 and "+strings.Repeat("nobody saw the narwhal again. ", 30)
	w.hidden = append(w.hidden, "narwhal")
	for name, model := range map[string]string{"script": "sound", "played": ""} {
		w.use(wire.Speak, name, model)
		in, out := io.Pipe()
		go io.WriteString(out, first+rest[:12]) // which is in the middle of a letter
		var pcm []byte
		more, end := false, ""
		err := w.C.Speak(bg, in, func(n wire.VoiceNews) error {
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
	}
	// Who does not listen on pays only for what was asked until then.
	asked := len(w.at.Texts())
	long := strings.Repeat("One more sentence that nobody hears to its end. ", 2000)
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
	w.hangsUp("played", "speaking", hungUp)
	if n := len(w.at.Texts()) - asked; n > 20 {
		Wrong("the service was asked for %d pieces of a text that was stopped at once", n)
	}
	// No words are no sound, and cost nothing.
	before := Must(w.C.Usage(bg, ""))[0].Steps
	if err := w.C.Speak(bg, strings.NewReader(" \n"), func(wire.VoiceNews) error { return nil }); err != nil {
		Wrong("an empty text: %v", err)
	}
	if after := Must(w.C.Usage(bg, ""))[0].Steps; after != before {
		Wrong("an empty text was counted")
	}
}

// faults says how each of them ends, for hearing and for speaking.
func faults() {
	fmt.Println("faults: how they end")
	w := begin()
	defer w.end()
	w.connect("played")
	w.connect("openai")
	text := "A sentence that is long enough to be spoken alone. "
	for _, f := range []struct{ fault, kind, say string }{
		{script.WrongKey, "sign_in", "does not accept the key"},
		{script.Unpaid, "sign_in", "paid first"},
		{script.Limit, "limit", "limit of"},
		{script.Busy, "busy", "trouble"},
		{script.Break, "busy", "was cut"},
		{string(standin.Trouble), "busy", "trouble"},
	} {
		for _, name := range []string{"script", "played", "openai"} {
			w.at.Play(name, standin.Voice{Words: "one two", Fault: f.fault})
			speaks := name != "openai"
			if name == "script" && f.fault == string(standin.Trouble) {
				continue
			}
			model := map[string]string{"script": "words=one+two&fault=" + strings.ReplaceAll(f.fault, " ", "+"), "played": ""}[name]
			w.use(wire.Hear, name, model)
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
				if !errors.As(err, &e) || e.Kind != f.kind || !strings.Contains(e.Error(), f.say) || strings.Contains(e.Error(), "made-up") {
					Wrong("%s, %s, %s: %v (%s)", name, f.fault, what, err, kind(err))
				} else if left := time.Until(time.UnixMilli(e.Until)); f.fault == script.Limit && (left < 5*time.Second || left > 13*time.Second) {
					Wrong("%s, %s: the limit ends in %v", name, what, left)
				}
			}
			if middle != (h.guesses > 0) || speaks && middle != (len(pcm) > 0) {
				Wrong("%s, %s: %d guesses and %d bytes of sound came before it", name, f.fault, h.guesses, len(pcm))
			}
		}
	}
	// It goes on after all of them.
	for _, name := range []string{"played", "openai"} {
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
	w := begin()
	defer w.end()
	w.connect("played")
	w.at.Play("played", standin.Voice{Words: "hello"})
	w.use(wire.Hear, "played", "")
	quiet := make([][]byte, 400) // 40 seconds
	for i := range quiet {
		quiet[i] = script.Pause(100 * time.Millisecond)
	}
	began := time.Now()
	h := w.hear(bg, 100*time.Millisecond, append([][]byte{script.Tone()}, quiet...)...)
	if took := time.Since(began); h.err != nil || h.end != wire.Silence || h.text != "hello" || took < 29*time.Second || took > 35*time.Second {
		Wrong("after silence it ended in %v with %+v", took, h)
	}
	w.hangsUp("played", "silence", time.Now())
	// A service that says nothing at all: after the end of the sound, and of the text.
	w.at.Play("played", standin.Voice{Fault: script.Silent})
	w.use(wire.Speak, "played", "")
	var wg sync.WaitGroup
	wg.Go(func() {
		began := time.Now()
		if h := w.hear(bg, 0, script.Tone()); kind(h.err) != "busy" || time.Since(began) > 15*time.Second {
			Wrong("a silent service when hearing: %+v after %v", h, time.Since(began))
		}
	})
	wg.Go(func() {
		began := time.Now()
		if err := w.C.Speak(bg, strings.NewReader("Hello there."), func(wire.VoiceNews) error { return nil }); kind(err) != "busy" || time.Since(began) > 35*time.Second {
			Wrong("a silent service when speaking: %v after %v", err, time.Since(began))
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
