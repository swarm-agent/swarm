package elevenlabs

import (
	"context"
	"encoding/json"
	"io"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"swarm/internal/provider"
	"swarm/internal/provider/plain"
)

const (
	speakRate = 24000
	format    = "output_format=pcm_24000"

	// Text is paid for once it is sent, so only some of it goes ahead of the sound. Nobody speaks as fast as a second allows.
	ahead    = 1000 // letters
	aSecond  = 20
	more     = 500             // if that was too few after all, because no sound comes
	noSound  = 2 * time.Second // for so long
	mostWord = 100             // bytes without a space, as in Chinese

	stayAlive = 10 * time.Second // the service hangs up after 20 without a message
)

// Speak uses the socket "text to dialogue" for the models of Eleven v3 and v4, which take a text while it grows, and a
// request for each piece of a text with the others.
func (e ElevenLabs) Speak(ctx context.Context, model, voice string) (provider.Speaking, error) {
	if voice == "" {
		st := e.Status(ctx)
		if len(st.Voices) == 0 {
			if st.Problem != "" {
				return nil, &provider.Error{Kind: provider.SignIn, Text: st.Problem}
			}
			return nil, &provider.Error{Kind: provider.Bad, Text: "There is no voice in your account at ElevenLabs. Add one there first."}
		}
		voice = st.Voices[0].ID
	}
	if !dialogue(model) {
		e.Warm(ctx)
		return plain.ReadAloud(ctx, speakRate, func(ctx context.Context, text string, out func([]byte)) (u provider.VoiceUsage, err error) {
			return u, needs(toSpeak, e.Bytes(ctx, "/v1/text-to-speech/"+url.PathEscape(voice)+"/stream?"+format, map[string]string{"text": text, "model_id": model}, out))
		}), nil
	}
	line, err := dialSpeaking(ctx, &e.Service, model, voice)
	if err != nil {
		return nil, err
	}
	d := &speaking{Socket: line, s: &e.Service, voice: voice, wake: make(chan struct{}, 1), gone: make(chan struct{}), credit: ahead}
	go d.pump()
	return d, nil
}

func dialogue(model string) bool {
	return strings.HasPrefix(model, "eleven_v3") || strings.HasPrefix(model, "eleven_v4")
}

func dialSpeaking(ctx context.Context, s *plain.Service, model, voice string) (*plain.Socket, error) {
	line, err := s.Dial(ctx, "/v1/text-to-dialogue/stream-input?"+format+"&sync_alignment=true&model_id="+url.QueryEscape(model), nil)
	if err != nil {
		return nil, needs(toSpeak, err)
	}
	if err := line.Send(map[string]any{"voices": []string{voice}}); err != nil && err != io.EOF {
		line.Close()
		return nil, needs(toSpeak, err)
	}
	return line, nil
}

// trySpeaking says whether the key may do it. Without text it costs nothing.
func trySpeaking(ctx context.Context, s *plain.Service, voice string) error {
	for _, m := range plain.Speaks(seller, dialogue) {
		line, err := dialSpeaking(ctx, s, m.ID, voice)
		if err != nil {
			return err
		}
		defer line.Close()
		line.Send(map[string]bool{"close_socket": true}) // what is wrong with it, read says
		_, _, err = read(line, s)
		return err
	}
	return nil
}

// read gives the next sound with what is said in it, if the service knows, or that it was the last.
func read(line *plain.Socket, s *plain.Service) (w provider.Spoken, final bool, err error) {
	b, err := line.Read()
	if err == io.EOF {
		return w, false, s.Broken()
	} else if err != nil {
		return w, false, needs(toSpeak, err)
	}
	var m struct {
		Audio     []byte
		Alignment struct{ Chars []string }
		Final     bool `json:"is_final"`
		Error     string
		Message   string
	}
	if json.Unmarshal(b, &m) != nil {
		return w, false, plain.Garbled(s.Name + " said something that cannot be read")
	}
	if m.Error != "" {
		return w, false, needs(toSpeak, failed(line, m.Error, m.Message))
	}
	return provider.Spoken{Sound: m.Audio, Text: strings.Join(m.Alignment.Chars, "")}, m.Final, nil
}

type speaking struct {
	*plain.Socket
	s     *plain.Service
	voice string
	wake  chan struct{} // there is something to send
	gone  chan struct{}
	once  sync.Once
	half  []byte // of a sample
	said  string // of which no whole sample came yet

	mu     sync.Mutex
	text   string // that waits
	last   bool
	credit int   // letters that may be sent now
	sent   int64 // letters
	came   int64 // bytes of sound
	waits  bool  // somebody waits for sound
	bad    bool
	final  bool
	empty  bool // there was nothing to say
}

func (d *speaking) Rate() int           { return speakRate }
func (d *speaking) Text(s string) error { return d.add(s, false) }
func (d *speaking) End() error          { return d.add("", true) }

func (d *speaking) Close() {
	d.once.Do(func() { close(d.gone) })
	d.Socket.Close()
}

func (d *speaking) Used() (u provider.VoiceUsage) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.bad || d.came > 0 {
		u.Characters = d.sent
	}
	return u
}

func (d *speaking) add(s string, last bool) error {
	d.mu.Lock()
	d.text += s
	d.last = d.last || last
	d.mu.Unlock()
	d.awake()
	return nil
}

func (d *speaking) awake() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

// pump sends the text. If that does not work, Next hears why.
func (d *speaking) pump() {
	alive := time.NewTicker(stayAlive)
	defer alive.Stop()
	quiet := time.NewTicker(noSound)
	defer quiet.Stop()
	var before int64
	for {
		piece, over := d.next()
		switch {
		case piece != "":
			if d.Send(map[string]any{"inputs": []any{map[string]any{"text": piece, "voice_id": d.voice, "new_turn": false}}}) != nil {
				return
			}
			alive.Reset(stayAlive)
			continue
		case over:
			d.mu.Lock()
			d.empty = d.sent == 0
			empty := d.empty
			d.mu.Unlock()
			if empty {
				d.Socket.Close()
			} else {
				d.Send(map[string]bool{"close_socket": true})
			}
			return
		}
		select {
		case <-d.wake:
		case <-alive.C:
			if d.Send(map[string]bool{"keep_alive": true}) != nil {
				return
			}
		case <-quiet.C:
			d.mu.Lock()
			if d.waits && d.came == before && d.credit < more {
				d.credit = more
			}
			before = d.came
			d.mu.Unlock()
		case <-d.gone:
			return
		}
	}
}

// next cuts off whole words that may be sent now. over says that all are sent.
func (d *speaking) next() (piece string, over bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.sent == 0 {
		// Nothing without a word: it would be an error, or cost something.
		if !strings.ContainsFunc(d.text, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) {
			return "", d.last
		}
		d.text = strings.TrimLeftFunc(d.text, unicode.IsSpace)
	}
	if d.text == "" {
		return "", d.last
	}
	end, n, word := 0, 0, 0 // word is where the last whole one ends
	for i, r := range d.text {
		if n == d.credit {
			break
		}
		n++
		end = i + utf8.RuneLen(r)
		if unicode.IsSpace(r) {
			word = end
		}
	}
	if end < len(d.text) || !d.last {
		if word == 0 && end < mostWord {
			return "", false
		} else if word > 0 {
			end = word
		}
	}
	piece, d.text = d.text[:end], d.text[end:]
	n = utf8.RuneCountInString(piece)
	d.sent += int64(n)
	d.credit -= n
	return piece, false
}

func (d *speaking) Next() (provider.Spoken, error) {
	for {
		d.mu.Lock()
		final := d.final
		d.waits = true
		d.mu.Unlock()
		if final {
			return provider.Spoken{}, io.EOF
		}
		w, final, err := read(d.Socket, d.s)
		pcm := append(d.half, w.Sound...)
		d.said += w.Text
		n := len(pcm) &^ 1
		d.half = append([]byte(nil), pcm[n:]...)
		d.mu.Lock()
		d.waits = false
		if err != nil && d.empty {
			d.mu.Unlock()
			return provider.Spoken{}, io.EOF
		}
		d.bad, d.final = err != nil, final
		d.credit += int((d.came+int64(n))*aSecond/2/speakRate - d.came*aSecond/2/speakRate)
		d.came += int64(n)
		d.mu.Unlock()
		if err != nil {
			return provider.Spoken{}, err
		}
		if n > 0 {
			d.awake()
			w = provider.Spoken{Sound: pcm[:n:n], Text: d.said}
			d.said = ""
			return w, nil
		}
	}
}
