package core

import (
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"swarm/internal/prices"
	"swarm/internal/provider"
	"swarm/wire"
)

// Hearing and speaking. Sound and words only pass through here: they are never saved or logged,
// only how much it was and what it cost.

const (
	mostSilence = 30 * time.Second // without a new word; then hearing ends by itself
	mostFinish  = 10 * time.Second // for the last words after the end of the sound
	mostPause   = 30 * time.Second // for the next sound of a text that is all there
	mostFrame   = 1 << 20          // bytes
)

var errHungUp = errors.New("the client hung up")

// NoVoice says why nobody can hear or speak now.
type NoVoice struct{ State wire.VoiceState }

func (n NoVoice) Error() string { return n.State.Problem }

var voiceWords = map[string]struct{ does, can string }{wire.Hear: {"listens to you", "listen to you"}, wire.Speak: {"reads aloud", "read aloud"}}

// voiceSetting is who hears or speaks. As with the provider in use, Swarm finds the first one once,
// and from then on only the person changes it.
func (c *Core) voiceSetting(ctx context.Context, what string) (v wire.VoiceSetting, err error) {
	list, err := c.Settings(ctx)
	if err != nil {
		return v, err
	}
	for _, s := range list {
		if s.Key == what {
			if err := json.Unmarshal(s.Value, &v); err != nil || v.Provider != "" {
				return v, err
			}
		}
	}
	first := ""
	for name, p := range c.voiced(ctx, what) {
		if _, ok := recommendedVoice(p, what); p.Ready && ok && (first == "" || name < first) {
			first = name
		}
	}
	if use, err := c.inUse(ctx); err != nil {
		return v, err
	} else if first != "" && use != "" && use != first && canVoice(c.providers[use], what) { // several were there before Swarm knew of voices
		if p := c.providers.One(ctx, use); p.Ready {
			if _, ok := recommendedVoice(p, what); ok {
				first = use
			}
		}
	}
	if first == "" || ctx.Err() != nil {
		return v, nil
	}
	value, err := json.Marshal(wire.VoiceSetting{Provider: first})
	if err != nil {
		return v, err
	}
	err = c.write(context.WithoutCancel(ctx), nil, func(t *Tx) error {
		var old string
		if err := t.row("select coalesce((select value from settings where key=?),'{}')", what).Scan(&old); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(old), &v); err != nil || v.Provider != "" { // somebody was faster
			return err
		}
		v.Provider = first
		return t.setting(wire.Setting{Key: what, Value: value})
	})
	return v, err
}

func canVoice(p provider.Provider, what string) (ok bool) {
	if what == wire.Hear {
		_, ok = p.(provider.Hearer)
	} else {
		_, ok = p.(provider.Speaker)
	}
	return ok
}

// voiced asks only the providers that can do it.
func (c *Core) voiced(ctx context.Context, what string) map[string]provider.Status {
	some := provider.Set{}
	for name, p := range c.providers {
		if canVoice(p, what) {
			some[name] = p
		}
	}
	return some.Status(ctx)
}

func voiceModels(p provider.Status, what string) []provider.VoiceModel {
	if what == wire.Hear {
		return p.Hears
	}
	return p.Speaks
}

func recommendedVoice(p provider.Status, what string) (string, bool) {
	list := voiceModels(p, what)
	i := slices.IndexFunc(list, func(m provider.VoiceModel) bool { return m.Recommended })
	if i < 0 {
		return "", false
	}
	return list[i].ID, true
}

func (c *Core) checkVoice(ctx context.Context, what string, v wire.VoiceSetting) error {
	if v.Provider == "" {
		if v != (wire.VoiceSetting{}) {
			return refuse("say which provider the model or the voice is of")
		}
		return nil
	}
	if !canVoice(c.providers[v.Provider], what) {
		return refuse("there is no provider called %q that can %s", v.Provider, voiceWords[what].can)
	}
	if what == wire.Hear && v.Voice != "" {
		return refuse("only the setting %q has a voice", wire.Speak)
	}
	return nil
}

// VoiceState says who would hear or speak now, with the model that is taken, or why nobody can.
func (c *Core) VoiceState(ctx context.Context, what string) (s wire.VoiceState, err error) {
	if s.VoiceSetting, err = c.voiceSetting(ctx, what); err != nil {
		return s, err
	}
	word := voiceWords[what]
	noVoice := func(name string) string {
		return name + " cannot read aloud yet: there is no voice in your account there. Ask the companion to make one for you, or choose another provider in the settings."
	}
	if s.Provider == "" {
		var names []string
		limited, why, empty := "", "", ""
		for id, p := range c.voiced(ctx, what) {
			if p.Ready && len(voiceModels(p, what)) > 0 {
				s.Do, s.Problem = wire.Choose, "Nobody is chosen yet to "+word.can+". Choose a provider and a model in the settings."
				return s, nil
			}
			if what == wire.Speak && c.lacksVoice(id, p) {
				empty = p.Name
				continue
			}
			if p.Ready { // the key is good, but not for this
				limited, why = p.Name, p.Problem
				continue
			}
			if p.Connected && p.Problem != "" {
				s.Problem = p.Name + " could " + word.can + ", but not now: " + ended(p.Problem) + " Put that right in the settings, under Providers."
			}
			names = append(names, p.Name)
		}
		if empty != "" {
			s.Do, s.Problem = wire.Choose, noVoice(empty)
			return s, nil
		}
		slices.Sort(names)
		s.Do = wire.Connect
		if why != "" {
			s.Problem = limited + " cannot " + word.can + " yet. " + ended(why)
		} else if len(names) == 0 && limited != "" {
			s.Problem = "Your key for " + limited + " does not allow it to " + word.can + ". Connect it with another key in the settings, under Providers."
		} else if len(names) == 0 {
			s.Problem = "No provider of this Swarm can " + word.can + " yet."
		} else if s.Problem == "" {
			s.Problem = "Nobody can " + word.can + " yet. Connect one of these in the settings, under Providers: " + strings.Join(names, ", ") + "."
		}
		return s, nil
	}
	if !canVoice(c.providers[s.Provider], what) { // the setting can be older than this Swarm
		s.Do, s.Problem = wire.Choose, s.Provider+" cannot "+word.can+" in this Swarm. Choose another provider in the settings."
		return s, nil
	}
	p := c.providers.One(ctx, s.Provider)
	s.Name = p.Name
	if !p.Ready {
		s.Do, s.Problem = wire.Connect, p.Name+" "+word.does+", and cannot now: "+ended(p.Problem)+" Put that right, or choose another provider in the settings."
		return s, nil
	}
	if what == wire.Speak && c.lacksVoice(s.Provider, p) {
		s.Do, s.Problem = wire.Choose, noVoice(p.Name)
		return s, nil
	}
	if s.Model == "" {
		if s.Model, s.Ready = recommendedVoice(p, what); !s.Ready {
			s.Do, s.Problem = wire.Choose, p.Name+" cannot "+word.can+" with the recommended model. "+ended(cmp.Or(p.Problem, "Your key may not allow it"))+" Choose another model or provider in the settings."
			return s, nil
		}
	}
	s.Ready = true
	return s, nil
}

// lacksVoice says whether nothing but a first voice is missing to speak, in an account that can have one made. If the key does not
// show the voices, Problem says so.
func (c *Core) lacksVoice(name string, p provider.Status) bool {
	_, makes := c.providers[name].(provider.VoiceMaker)
	return makes && p.Ready && len(p.Voices)+len(p.Speaks) == 0 && p.Problem == ""
}

func ended(sentence string) string { return strings.TrimSuffix(sentence, ".") + "." }

// voicing is one time of hearing or speaking.
type voicing struct {
	c      *Core
	ctx    context.Context
	hangUp context.CancelCauseFunc
	what   string
	who    wire.VoiceState
	began  time.Time
}

func (c *Core) voicing(ctx context.Context, what string) (*voicing, error) {
	c.mu.Lock()
	if c.closing {
		c.mu.Unlock()
		return nil, ErrClosed
	}
	c.voices.Add(1)
	c.mu.Unlock()
	t := &voicing{c: c, what: what, began: time.Now()}
	t.ctx, t.hangUp = context.WithCancelCause(ctx)
	go func() {
		select {
		case <-c.closed:
			t.hangUp(ErrClosed)
		case <-t.ctx.Done():
		}
	}()
	var err error
	if t.who, err = c.VoiceState(t.ctx, what); err == nil && !t.who.Ready {
		err = NoVoice{t.who}
	}
	if err != nil {
		t.end()
		return nil, err
	}
	return t, nil
}

func (t *voicing) end() {
	t.hangUp(errHungUp)
	t.c.voices.Done()
}

// why is the reason for an end that nobody wanted.
func (t *voicing) why(err error) error {
	if t.ctx.Err() != nil {
		return context.Cause(t.ctx)
	}
	return err
}

func (t *voicing) late(text string) func() {
	return func() { t.hangUp(&provider.Error{Kind: provider.Busy, Text: t.who.Name + text}) }
}

// count saves what it cost, also if it was cut off.
func (t *voicing) count(u provider.VoiceUsage) error {
	if u == (provider.VoiceUsage{}) {
		return nil
	}
	seller, model := "", t.who.Model
	for _, m := range voiceModels(t.c.providers.One(context.WithoutCancel(t.ctx), t.who.Provider), t.what) {
		if m.ID == t.who.Model {
			seller, model, _ = strings.Cut(m.Price, "/")
		}
	}
	return t.c.write(context.WithoutCancel(t.ctx), nil, func(x *Tx) error {
		s := wire.Step{Try: 1, Model: t.who.Provider + "/" + t.who.Model, Served: model, Place: t.c.place, Result: t.what, Paid: wire.Money, Started: t.began.UnixMilli(),
			Sound: u.Sound.Milliseconds(), Characters: u.Characters, Tokens: wire.Tokens{Input: u.TextIn + u.SoundIn, Output: u.TextOut + u.SoundOut}}
		if err := x.row("select coalesce(min(n),0)-1 from steps where session=''").Scan(&s.N); err != nil {
			return err
		}
		if n, known := prices.VoiceCost(t.what, seller, model, time.UnixMilli(x.now), u); known {
			s.Cost = &n
		}
		return x.add(s, 0, seller, 0, u.SoundIn+u.SoundOut)
	})
}

// voiceUsage is what a step of hearing or speaking used.
func voiceUsage(s wire.Step, soundTokens int64) provider.VoiceUsage {
	u := provider.VoiceUsage{Sound: time.Duration(s.Sound) * time.Millisecond, Characters: s.Characters, TextIn: s.Input, TextOut: s.Output}
	if s.Result == wire.Hear {
		u.SoundIn, u.TextIn = soundTokens, s.Input-soundTokens
	} else {
		u.SoundOut, u.TextOut = soundTokens, s.Output-soundTokens
	}
	return u
}

func length(bytes int64, rate int) time.Duration {
	return time.Duration(float64(bytes) / 2 / float64(rate) * float64(time.Second))
}

// pieces reads what a client sends until it ends. If it is cut off, the client hung up.
func (t *voicing) pieces(from io.Reader) <-chan []byte {
	to := make(chan []byte)
	go func() {
		for {
			b := make([]byte, 16<<10)
			n, err := from.Read(b)
			if n > 0 {
				select {
				case to <- b[:n]:
				case <-t.ctx.Done():
					return
				}
			}
			if err == io.EOF {
				close(to)
				return
			} else if err != nil {
				t.hangUp(errHungUp)
				return
			}
		}
	}()
	return to
}

// frames reads pieces that begin with their length, in four bytes. An empty one is a sign and no end.
func (t *voicing) frames(from io.Reader) <-chan []byte {
	to := make(chan []byte)
	go func() {
		for {
			var n uint32
			err := binary.Read(from, binary.LittleEndian, &n)
			if err == io.EOF {
				close(to)
				return
			}
			b := make([]byte, min(n, mostFrame))
			if err == nil && n > mostFrame {
				t.hangUp(&provider.Error{Kind: provider.Bad, Text: "a piece of the sound is too long"})
				return
			} else if err == nil {
				_, err = io.ReadFull(from, b)
			}
			if err != nil {
				t.hangUp(errHungUp)
				return
			}
			select {
			case to <- b:
			case <-t.ctx.Done():
				return
			}
		}
	}()
	return to
}

// broken waits for a better reason, which the service can have sent, before it takes this one.
func (t *voicing) broken(err error) { time.AfterFunc(2*time.Second, func() { t.hangUp(err) }) }

// Hear gives words to out while sound comes in, and says how it ended: wire.Done or wire.Silence.
// The first thing that out gets is the rate of the sound. out has to give up when its ctx ends. With turns
// the sound comes in frames, and an empty one says that the person has finished for now.
func (c *Core) Hear(ctx context.Context, sound io.Reader, turns bool, out func(context.Context, wire.VoiceNews) error) (end string, err error) {
	t, err := c.voicing(ctx, wire.Hear)
	if err != nil {
		return "", err
	}
	defer t.end()
	h, err := c.providers[t.who.Provider].(provider.Hearer).Hear(t.ctx, t.who.Model, turns)
	if err != nil {
		return "", t.why(err)
	}
	var bytes int64
	pumped := make(chan struct{})
	defer func() {
		t.hangUp(errHungUp)
		h.Close()
		<-pumped
		u := h.Used()
		if u.Sound == 0 {
			u.Sound = length(bytes, h.Rate())
		}
		err = errors.Join(err, t.count(u))
	}()
	silence := time.NewTimer(mostSilence)
	defer silence.Stop()
	over := make(chan string, 1) // how the sound ended
	if err := out(t.ctx, wire.VoiceNews{Rate: h.Rate(), Turns: turns}); err != nil {
		close(pumped)
		return "", errHungUp
	}
	go func() {
		defer close(pumped)
		read, how := t.pieces, wire.Done
		if turns {
			read = t.frames
		}
		in := read(sound)
		var half []byte // of a sample
	loop:
		for {
			select {
			case b, more := <-in:
				if !more {
					break loop
				}
				if turns && len(b) == 0 {
					if err := h.Turn(); err != nil {
						t.broken(err)
						return
					}
					continue
				}
				b = append(half, b...)
				n := len(b) &^ 1
				half = slices.Clone(b[n:])
				if n == 0 {
					continue
				}
				if err := h.Sound(b[:n:n]); err != nil {
					t.broken(err)
					return
				}
				bytes += int64(n)
			case <-silence.C:
				how = wire.Silence
				break loop
			case <-t.ctx.Done():
				return
			}
		}
		over <- how
		time.AfterFunc(mostFinish, t.late(" did not finish in time"))
		if err := h.End(); err != nil && err != io.EOF {
			t.broken(err)
		}
	}()
	last := ""
	for {
		w, err := h.Next()
		if err == io.EOF {
			select {
			case how := <-over:
				return how, nil
			default:
				return "", t.why(&provider.Error{Kind: provider.Busy, Text: t.who.Name + " stopped listening"})
			}
		}
		if err != nil {
			return "", t.why(err)
		}
		if w.Text != last && strings.TrimSpace(w.Text) != "" {
			silence.Reset(mostSilence)
		}
		last = w.Text
		if out(t.ctx, wire.VoiceNews{Text: &w.Text, Final: w.Final}) != nil {
			return "", t.why(errHungUp)
		}
	}
}

// Speak gives sound to out while the text comes in. The first thing that out gets is the rate. If
// out waits, the provider waits too, so that a text that is stopped early costs less.
func (c *Core) Speak(ctx context.Context, text io.Reader, out func(context.Context, wire.VoiceNews) error) (err error) {
	t, err := c.voicing(ctx, wire.Speak)
	if err != nil {
		return err
	}
	defer t.end()
	s, err := c.providers[t.who.Provider].(provider.Speaker).Speak(t.ctx, t.who.Model, t.who.Voice)
	if err != nil {
		return t.why(err)
	}
	var bytes, characters int64
	pumped := make(chan struct{})
	defer func() {
		t.hangUp(errHungUp)
		s.Close()
		<-pumped
		u := s.Used()
		if u.Sound == 0 {
			u.Sound = length(bytes, s.Rate())
		}
		if u.Characters == 0 && bytes > 0 {
			u.Characters = characters
		}
		err = errors.Join(err, t.count(u))
	}()
	if err := out(t.ctx, wire.VoiceNews{Rate: s.Rate()}); err != nil {
		close(pumped)
		return errHungUp
	}
	whole := make(chan struct{})
	go func() {
		defer close(pumped)
		in := t.pieces(text)
		var rest []byte // the beginning of a letter
		say := func(b []byte) bool {
			if len(b) == 0 {
				return true
			}
			piece := strings.ToValidUTF8(string(b), "")
			characters += int64(utf8.RuneCountInString(piece))
			if err := s.Text(piece); err != nil {
				t.broken(err)
				return false
			}
			return true
		}
		for {
			select {
			case b, more := <-in:
				if !more {
					if say(rest) {
						if err := s.End(); err != nil && err != io.EOF {
							t.broken(err)
						}
						close(whole)
					}
					return
				}
				b = append(rest, b...)
				n := len(b)
				for i := 1; i < utf8.UTFMax && i <= len(b); i++ {
					if utf8.RuneStart(b[len(b)-i]) {
						if !utf8.FullRune(b[len(b)-i:]) {
							n = len(b) - i
						}
						break
					}
				}
				rest = slices.Clone(b[n:])
				if !say(b[:n]) {
					return
				}
			case <-t.ctx.Done():
				return
			}
		}
	}()
	late := time.AfterFunc(mostPause, t.late(" gave no sound for too long"))
	late.Stop()
	go func() {
		select {
		case <-whole:
			late.Reset(mostPause)
		case <-t.ctx.Done():
		}
	}()
	defer late.Stop()
	for {
		w, err := s.Next()
		late.Stop()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return t.why(err)
		}
		if out(t.ctx, wire.VoiceNews{Sound: w.Sound, Said: w.Text}) != nil {
			return t.why(errHungUp)
		}
		bytes += int64(len(w.Sound))
		select {
		case <-whole:
			late.Reset(mostPause)
		default:
		}
	}
}

// VoiceError is what a client is told about it.
func VoiceError(err error) *wire.VoiceError {
	var no NoVoice
	var e *provider.Error
	switch {
	case errors.As(err, &no):
		return &wire.VoiceError{Error: err.Error(), Kind: no.State.Do}
	case errors.As(err, &e):
		v := &wire.VoiceError{Error: e.Text, Kind: string(e.Kind)}
		if !e.Until.IsZero() {
			v.Until = e.Until.UnixMilli()
		}
		return v
	case errors.Is(err, ErrClosed):
		return &wire.VoiceError{Error: err.Error(), Kind: string(provider.Busy)}
	}
	return &wire.VoiceError{Error: cmp.Or(err.Error(), "it did not work"), Kind: string(provider.Bad)}
}
