package openai

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"swarm/internal/provider"
	"swarm/internal/provider/plain"
)

// Hearing is a transcription session of the Realtime API, by
// https://developers.openai.com/api/docs/guides/realtime-transcription. The words of a turn come while
// the person speaks, and are final once Swarm has ended the turn: the model finds no pauses itself.

const (
	hearRate   = 24000 // the only one that it takes
	setupTime  = 10 * time.Second
	mostTime   = 60 * time.Minute       // of a session
	pause      = 600 * time.Millisecond // ends a turn
	shortPause = 200 * time.Millisecond // is enough to go on in another session
	leastTurn  = hearRate / 10          // samples; a shorter one is filled up with silence
)

// hears are the models that give words while the person speaks. gpt-transcribe waits for the end of a turn.
func hears(model string) bool { return model == "gpt-live-transcribe" }

func (p Provider) Hear(ctx context.Context, model string, turns bool) (provider.Hearing, error) {
	h := &hearing{p: p, model: model, turns: turns}
	h.ctx, h.cancel = context.WithCancel(ctx)
	l, err := h.open()
	if err != nil {
		h.cancel()
		return nil, err
	}
	h.now, h.lines = l, []*line{l}
	return h, nil
}

type hearing struct {
	p      Provider
	model  string
	turns  bool // somebody else ends them
	ctx    context.Context
	cancel context.CancelFunc

	// Only for Sound, Turn and End.
	now   *line // takes the sound
	next  chan opened
	quiet quiet

	// Only for Next.
	said   []provider.Heard
	guess  string // the last one
	before bool   // there was a final piece

	mu    sync.Mutex
	lines []*line // the first one is read until it has said everything; the last one is now
}

// line is one session. The mutex of the hearing is for all below it.
type line struct {
	*plain.Socket
	close       context.CancelCauseFunc
	look, force time.Time // when to look for a pause to go on in another session, and when to do it without one
	sent        int       // samples of the open turn; only for Sound, Turn and End
	sounds      bool      // there was more than silence in it, as sent

	mu                     *sync.Mutex
	asked, committed, done int // turns that Swarm ended, that the service knows of, and whose words are final
	over                   bool
	turns                  []*turn // those that are not final, in their order
}

type turn struct {
	id, text        string
	committed, done bool
}

type opened struct {
	line *line
	err  error
}

type event struct {
	Type       string
	ItemID     string `json:"item_id"`
	Delta      string
	Transcript string
	Session    struct {
		Expires int64 `json:"expires_at"`
	}
	Error struct{ Code string }
}

func (h *hearing) open() (*line, error) {
	ctx, cancel := context.WithCancelCause(h.ctx)
	late := time.AfterFunc(setupTime, func() {
		cancel(&provider.Error{Kind: provider.Busy, Text: h.p.Name + " did not answer in time"})
	})
	defer late.Stop()
	l := &line{close: cancel, mu: &h.mu}
	began := time.Now()
	err := func() (err error) {
		if l.Socket, err = h.p.Dial(ctx, "/realtime?intent=transcription", nil); err != nil {
			return err
		}
		context.AfterFunc(ctx, l.Socket.Close)
		left := mostTime
		wait := func(what string) error {
			for {
				e, _, err := h.read(l)
				if err != nil {
					return err
				}
				if t := time.Until(time.Unix(e.Session.Expires, 0)); t > 0 && t < left {
					left = t
				}
				if e.Type == what {
					return nil
				}
			}
		}
		if err := wait("session.created"); err != nil {
			return err
		}
		if err := l.Send(map[string]any{"type": "session.update", "session": map[string]any{"type": "transcription", "audio": map[string]any{"input": map[string]any{
			"format":         map[string]any{"type": "audio/pcm", "rate": hearRate},
			"transcription":  map[string]any{"model": h.model},
			"turn_detection": nil,
		}}}}); err != nil {
			return err
		}
		if err := wait("session.updated"); err != nil {
			return err
		}
		l.look, l.force = began.Add(left*5/6), began.Add(left*59/60)
		return nil
	}()
	if err == nil && ctx.Err() != nil {
		err = context.Cause(ctx)
	}
	if err != nil {
		cancel(nil)
		return nil, err
	}
	return l, nil
}

// read gives the next event, and an error for one that is an error. OpenAI says that most of them leave
// the session open, but after each that can come here some of the sound would be missing.
func (h *hearing) read(l *line) (e event, b []byte, err error) {
	b, err = l.Read()
	if err == io.EOF {
		return e, nil, h.p.Broken() // it never hangs up first in good order
	} else if err != nil {
		return e, nil, err
	}
	if json.Unmarshal(b, &e) != nil {
		return e, nil, plain.Garbled(h.p.Name + " said something that cannot be read")
	}
	if e.Type == "error" {
		return e, nil, l.Failed(400, b)
	}
	return e, b, nil
}

func (h *hearing) Rate() int                 { return hearRate }
func (h *hearing) Used() provider.VoiceUsage { return provider.VoiceUsage{} } // it is paid by the time, which Swarm counts
func (h *hearing) Close()                    { h.cancel() }

func (h *hearing) Sound(pcm []byte) error {
	l := h.now
	if err := l.sound(pcm); err != nil {
		return err
	}
	h.quiet.hear(pcm)
	if time.Now().After(l.look) {
		if moved, err := h.move(); moved || err != nil {
			return err
		}
	}
	// Without words there is nothing to end, and noise is no turn.
	l.sounds = l.sounds || h.quiet.time() == 0
	if !h.turns && h.quiet.time() >= pause && l.words() {
		return l.commit(false)
	}
	return nil
}

func (h *hearing) Turn() error {
	if l := h.now; l.sounds || l.words() {
		return l.commit(false)
	}
	return nil
}

func (h *hearing) End() error { return h.now.commit(true) }

// move goes on in another session, between two words if it can. The old one still says what it heard.
func (h *hearing) move() (moved bool, err error) {
	if h.next == nil {
		next := make(chan opened, 1)
		h.next = next
		go func() {
			l, err := h.open()
			next <- opened{l, err}
		}()
	}
	old := h.now
	var o opened
	if must := time.Now().After(old.force); must {
		if o = <-h.next; o.err != nil {
			return false, o.err
		}
	} else if h.quiet.time() < shortPause {
		return false, nil
	} else {
		select {
		case o = <-h.next:
		default:
			return false, nil
		}
	}
	h.next = nil
	if o.err != nil { // there is time to try again
		old.look = time.Now().Add(time.Until(old.force) / 2)
		return false, nil
	}
	h.now = o.line
	h.mu.Lock()
	h.lines = append(h.lines, o.line)
	h.mu.Unlock()
	return true, old.commit(true)
}

func (l *line) sound(pcm []byte) error {
	l.sent += len(pcm) / 2
	return l.Send(map[string]any{"type": "input_audio_buffer.append", "audio": pcm})
}

// words says whether the open turn has some. Until the service knows of the turn before, they can be of that one.
func (l *line) words() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.asked == l.committed && slices.ContainsFunc(l.turns, func(t *turn) bool { return !t.committed && strings.TrimSpace(t.text) != "" })
}

// commit ends the turn, and with last the session.
func (l *line) commit(last bool) error {
	if l.sent > 0 && l.sent < leastTurn {
		if err := l.sound(make([]byte, 2*(leastTurn-l.sent))); err != nil {
			return err
		}
	}
	some := l.sent > 0 // it is an error to end an empty one
	l.sent, l.sounds = 0, false
	l.mu.Lock()
	if some {
		l.asked++
	}
	l.over = last
	end := l.finished()
	l.mu.Unlock()
	if end {
		l.close(nil) // Next waits for nothing
	}
	if !some {
		return nil
	}
	return l.Send(map[string]string{"type": "input_audio_buffer.commit"})
}

func (l *line) finished() bool { return l.over && l.asked == l.done }

func (h *hearing) Next() (w provider.Heard, err error) {
	for {
		if len(h.said) > 0 {
			w, h.said = h.said[0], h.said[1:]
			return w, nil
		}
		h.mu.Lock()
		l, end := h.lines[0], h.lines[0].finished()
		if end && len(h.lines) == 1 {
			h.mu.Unlock()
			return w, io.EOF
		}
		if end {
			h.lines = h.lines[1:]
		}
		h.mu.Unlock()
		if end {
			l.close(nil)
			continue
		}
		e, b, err := h.read(l)
		if err == nil {
			err = h.take(l, e, b)
		}
		if err != nil {
			h.mu.Lock()
			end = l.finished()
			h.mu.Unlock()
			if !end || h.ctx.Err() != nil {
				return w, err
			}
		}
	}
}

func (h *hearing) take(l *line, e event, b []byte) error {
	const about = "conversation.item.input_audio_transcription."
	kind, ok := strings.CutPrefix(e.Type, about)
	if !ok && e.Type != "input_audio_buffer.committed" {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	i := slices.IndexFunc(l.turns, func(t *turn) bool { return t.id == e.ItemID })
	if i < 0 {
		i = len(l.turns)
		l.turns = append(l.turns, &turn{id: e.ItemID})
	}
	t := l.turns[i]
	switch {
	case !ok: // turns are in the order in which they ended; the words can come in another one
		l.committed++
		t.committed = true
		l.turns = slices.Delete(l.turns, i, i+1)
		at := slices.IndexFunc(l.turns, func(t *turn) bool { return !t.committed })
		if at < 0 {
			at = len(l.turns)
		}
		l.turns = slices.Insert(l.turns, at, t)
	case kind == "delta":
		t.text += e.Delta
	case kind == "completed":
		t.text, t.done = e.Transcript, true
	case kind == "failed" && e.Error.Code == "audio_unintelligible": // such as noise; the guess is all there is
		t.done = true
	case kind == "failed":
		return l.Failed(400, b)
	}
	for len(l.turns) > 0 && l.turns[0].committed && l.turns[0].done {
		text := h.after(l.turns[0].text)
		l.turns = l.turns[1:]
		l.done++
		if text != "" || h.guess != "" {
			h.said, h.guess = append(h.said, provider.Heard{Text: text, Final: true}), ""
		}
		h.before = h.before || text != ""
	}
	var all []string
	for _, t := range l.turns {
		if s := strings.TrimSpace(t.text); s != "" {
			all = append(all, s)
		}
	}
	if guess := h.after(strings.Join(all, " ")); guess != h.guess {
		h.said, h.guess = append(h.said, provider.Heard{Text: guess}), guess
	}
	return nil
}

// after puts a space before a piece that follows another one.
func (h *hearing) after(text string) string {
	if text = strings.TrimSpace(text); text != "" && h.before {
		return " " + text
	}
	return text
}

// quiet finds pauses: sound that is much less loud than what was there just before. So it does not
// matter how loud somebody speaks, and some noise can be there.
type quiet struct {
	loud   float64
	sum, n int // of a frame
	frames int // quiet ones in a row
}

const frame = hearRate / 50 // samples

func (q *quiet) hear(pcm []byte) {
	for i := 0; i+1 < len(pcm); i += 2 {
		v := int(int16(binary.LittleEndian.Uint16(pcm[i:])))
		q.sum += max(v, -v)
		if q.n++; q.n < frame {
			continue
		}
		level := float64(q.sum) / frame
		q.sum, q.n = 0, 0
		q.loud = max(level, q.loud*0.99) // half of it after 1.4 seconds
		if q.frames++; level > q.loud/4 {
			q.frames = 0
		}
	}
}

func (q *quiet) time() time.Duration { return time.Duration(q.frames) * time.Second * frame / hearRate }
