package script

import (
	"cmp"
	"context"
	"encoding/binary"
	"io"
	"net/url"
	"strings"
	"sync"
	"time"

	"swarm/internal/provider"
	"swarm/internal/provider/plain"
)

// The script can hear and speak too, with models such as
//
//	words=turn+on+the+light&fault=break
//
// It hears the next of its words in each tone, see Tone, and speaks so that Spoken can read it. It
// recommends no model, so only somebody who chooses it hears with it.

// Faults of the script, and of the stand-in of a service.
const (
	WrongKey = "wrong key"
	Unpaid   = "unpaid" // no money left
	Limit    = "limit"  // too much for now; it ends in 12 seconds
	Busy     = "busy"
	Break    = "break"  // the connection is cut in the middle: after the first word, or in the first piece of the sound
	Silent   = "silent" // it takes everything and never says anything
)

const (
	HearRate  = 16000 // of the sound that the script and the stand-in take
	SpeakRate = 24000 // and give
	toneTime  = 100 * time.Millisecond
	loud      = 2000 // Swarm's own voice in the microphone is softer, also when it swings higher without what is deep
)

// Tone is one word for Ear, as sound, and Pause is no word.
func Tone() []byte {
	b := Pause(toneTime)
	for i := range len(b) / 2 {
		v := int16(8000)
		if i%40 >= 20 { // 400 a second
			v = -v
		}
		binary.LittleEndian.PutUint16(b[2*i:], uint16(v))
	}
	return b
}

func Pause(d time.Duration) []byte { return make([]byte, 2*int(d*HearRate/time.Second)) }

// Ear hears a tone as the next word: first as half of it, then as a whole one, and after a pause of
// 0.4 seconds, or at the end, all since the last pause are final.
type Ear struct {
	Words []string
	Rest  time.Duration // the pause, if it is another one

	guess        []string
	on, whole    bool
	sounds, rest int // samples of the tone, and of the pause after it
	before       bool
}

func (e *Ear) say(final bool, half bool) provider.Heard {
	t := strings.Join(e.guess, " ")
	if last := len(e.guess); half {
		w := []rune(e.guess[last-1])
		t = strings.Join(append(append([]string{}, e.guess[:last-1]...), string(w[:(len(w)+1)/2])), " ")
	}
	if e.before {
		t = " " + t
	}
	return provider.Heard{Text: t, Final: final}
}

func (e *Ear) Hear(pcm []byte) (list []provider.Heard) {
	for i := 0; i+1 < len(pcm); i += 2 {
		v := int16(binary.LittleEndian.Uint16(pcm[i:]))
		if v < loud && v > -loud {
			if e.rest++; e.rest == HearRate/50 {
				e.on = false
			}
			if e.rest == int(cmp.Or(e.Rest, 400*time.Millisecond)*HearRate/time.Second) {
				list = append(list, e.End()...)
			}
			continue
		}
		e.rest = 0
		if !e.on {
			e.on, e.whole, e.sounds = true, true, 0
			if len(e.Words) > 0 {
				e.whole, e.guess, e.Words = false, append(e.guess, e.Words[0]), e.Words[1:]
				list = append(list, e.say(false, true))
			}
		}
		if e.sounds++; e.sounds >= HearRate/20 && !e.whole {
			e.whole = true
			list = append(list, e.say(false, false))
		}
	}
	return list
}

// End makes what is open final.
func (e *Ear) End() (list []provider.Heard) {
	if len(e.guess) > 0 {
		list = append(list, e.say(true, false))
		e.guess, e.before = nil, true
	}
	return list
}

const letter = SpeakRate / 100 // samples; every one takes 10 ms

// Sound is a text as the script speaks it, and Spoken gives the text of a sound.
func Sound(text string) []byte {
	var b []byte
	for _, r := range text {
		b = binary.LittleEndian.AppendUint16(b, uint16(r>>15))
		for range letter - 1 {
			b = binary.LittleEndian.AppendUint16(b, uint16(r&0x7fff))
		}
	}
	return b
}

func Spoken(pcm []byte) string {
	var b strings.Builder
	for ; len(pcm) >= 2*letter; pcm = pcm[2*letter:] {
		b.WriteRune(rune(binary.LittleEndian.Uint16(pcm))<<15 | rune(binary.LittleEndian.Uint16(pcm[2:])))
	}
	return b.String()
}

// fails is an error that comes before anything else.
func fails(fault string) error {
	switch fault {
	case WrongKey:
		return &provider.Error{Kind: provider.SignIn, Text: "Script does not accept the key"}
	case Unpaid:
		return &provider.Error{Kind: provider.SignIn, Text: "Script wants to be paid first"}
	case Limit:
		return &provider.Error{Kind: provider.Limit, Text: "The limit of Script is used up for now", Until: time.Now().Add(12 * time.Second)}
	case Busy:
		return &provider.Error{Kind: provider.Busy, Text: "Script has trouble now"}
	}
	return nil
}

var errCut = &provider.Error{Kind: provider.Busy, Text: "the connection to Script was cut"}

func (Provider) Hear(ctx context.Context, model string, _ bool) (provider.Hearing, error) {
	v, err := url.ParseQuery(model)
	if err == nil {
		err = fails(v.Get("fault"))
	}
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	return &hearing{ctx: ctx, cancel: cancel, fault: v.Get("fault"), ear: Ear{Words: strings.Fields(v.Get("words"))}, more: make(chan struct{}, 1)}, nil
}

type hearing struct {
	ctx    context.Context
	cancel context.CancelFunc
	fault  string
	more   chan struct{}

	mu   sync.Mutex
	ear  Ear
	said []provider.Heard
	over error // after what was said
}

func (h *hearing) Rate() int                 { return HearRate }
func (h *hearing) Used() provider.VoiceUsage { return provider.VoiceUsage{} }
func (h *hearing) Close()                    { h.cancel() }

func (h *hearing) add(what func() []provider.Heard, over error) error {
	h.mu.Lock()
	if h.fault != Silent {
		h.said = append(h.said, what()...)
		if h.over == nil {
			h.over = over
		}
		if h.fault == Break && len(h.said) > 0 {
			h.said, h.over = h.said[:1], errCut
		}
	}
	h.mu.Unlock()
	select {
	case h.more <- struct{}{}:
	default:
	}
	return nil
}

func (h *hearing) Sound(pcm []byte) error {
	return h.add(func() []provider.Heard { return h.ear.Hear(pcm) }, nil)
}

func (h *hearing) Turn() error { return h.add(h.ear.End, nil) }
func (h *hearing) End() error  { return h.add(h.ear.End, io.EOF) }

func (h *hearing) Next() (w provider.Heard, err error) {
	for {
		h.mu.Lock()
		if len(h.said) > 0 {
			w, h.said = h.said[0], h.said[1:]
			h.mu.Unlock()
			return w, nil
		}
		err = h.over
		h.mu.Unlock()
		if err != nil {
			return w, err
		}
		select {
		case <-h.more:
		case <-h.ctx.Done():
			return w, context.Cause(h.ctx)
		}
	}
}

func (Provider) Speak(ctx context.Context, model, _ string) (provider.Speaking, error) {
	v, err := url.ParseQuery(model)
	if err == nil {
		err = fails(v.Get("fault"))
	}
	if err != nil {
		return nil, err
	}
	return plain.ReadAloud(ctx, SpeakRate, func(ctx context.Context, text string, out func([]byte)) (u provider.VoiceUsage, err error) {
		pcm := Sound(text)
		switch v.Get("fault") {
		case Silent:
			<-ctx.Done()
			return u, context.Cause(ctx)
		case Break:
			out(pcm[:len(pcm)/2])
			return u, errCut
		}
		for len(pcm) > 0 && ctx.Err() == nil {
			n := min(len(pcm), 4801) // not a whole sample
			out(pcm[:n])
			pcm = pcm[n:]
		}
		return u, context.Cause(ctx)
	}), nil
}
