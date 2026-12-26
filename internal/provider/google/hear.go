package google

import (
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"swarm/internal/provider"
	"swarm/internal/provider/plain"
)

// Hearing goes over the Live API, by https://aistudio.google.com/docs/live-api/live-transcribe,
// /docs/live-api/session-management and /api-reference/live, as they were on 2026-12-26. One
// connection lasts ten minutes, so a longer one goes on over several: see turn.

const live = "/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent"

const (
	hearRate  = 16000
	window    = hearRate / 50 * 2 // bytes of 20 ms, to look for a pause
	mostChunk = 5 * window        // Google wants pieces of 100 ms

	openTime  = 10 * time.Second
	turnFrom  = 8*time.Minute + 30*time.Second // of the ten
	turnLast  = 9*time.Minute + 30*time.Second
	turnPause = 400 * time.Millisecond

	// Google does not say when it has said everything, so after the end of the sound it is quiet that ends it.
	quietDone  = time.Second     // after final words or the end of a turn
	quietEmpty = 3 * time.Second // if nothing came: maybe nothing was said
	quietGuess = 4 * time.Second // then the guess is taken as it is
)

// streamEnd makes final what was said until then.
var streamEnd = object{"realtimeInput": object{"audioStreamEnd": true}}

// hears are the models that this code can use. The others do not take sound that still grows.
var hears = map[string]bool{"gemini-transcribe-live-1": true, "gemini-3.5-transcribe-live": true}

func (p Provider) Hear(ctx context.Context, model string, _ bool) (provider.Hearing, error) {
	h := &hearing{p: p, model: model}
	h.ctx, h.hangUp = context.WithCancel(ctx)
	l, err := h.open()
	if err != nil {
		h.hangUp()
		return nil, err
	}
	h.lines, h.all = []*line{l}, []*line{l}
	return h, nil
}

type hearing struct {
	p      Provider
	model  string
	ctx    context.Context
	hangUp context.CancelFunc
	voice  atomic.Bool // there was a sound that could be a word

	mu    sync.Mutex
	lines []*line // the first is the one that Next listens to, the last gets the sound
	all   []*line // also those that are over
	why   error   // there is no next line yet

	// Only for Sound.
	coming chan opened
	next   *line // open, and without sound so far
	again  time.Time
	loud   float64       // how loud it is when somebody speaks
	quiet  time.Duration // since then
	noise  time.Duration // without a break

	// Only for Next.
	any  bool // Google said something
	tail rune // the end of the last final piece
	over bool
}

type opened struct {
	line *line
	err  error
}

// line is one connection.
type line struct {
	*plain.Socket
	drop  context.CancelCauseFunc
	came  chan came
	ended chan struct{} // it gets no more sound

	// With hearing.mu.
	from, last time.Time // when the next line takes over: in a pause after from, and at last in any case
	bytes      int64
	leaving    bool // Google said that it ends soon

	// Only for Next.
	guess          string
	done           bool // said something final after the sound ended
	turnOver       bool
	reported       bool
	pending, spent tokens
}

type tokens struct {
	In  int64 `json:"promptTokenCount"`
	Out int64 `json:"responseTokenCount"`
}

type came struct {
	message
	err error
}

type message struct {
	SetupComplete json.RawMessage
	ServerContent struct {
		Interim            *struct{ Text string } `json:"interimInputTranscription"`
		Final              *struct{ Text string } `json:"inputTranscription"`
		GenerationComplete bool
		TurnComplete       bool
	}
	GoAway *struct{ TimeLeft string }
	Usage  *tokens `json:"usageMetadata"`
}

// open makes a connection that takes sound.
func (h *hearing) open() (*line, error) {
	ctx, drop := context.WithCancelCause(h.ctx)
	late := time.AfterFunc(openTime, func() {
		drop(&provider.Error{Kind: provider.Busy, Text: h.p.Name + " did not answer in time"})
	})
	defer late.Stop()
	began := time.Now()
	l := &line{drop: drop, came: make(chan came, 64), ended: make(chan struct{}), from: began.Add(turnFrom), last: began.Add(turnLast)}
	var err error
	if l.Socket, err = h.p.beta.Dial(ctx, h.p.live, nil); err != nil {
		drop(nil)
		return nil, err
	}
	err = l.Send(object{"setup": object{"model": "models/" + h.model, "generationConfig": object{"responseModalities": []string{"TEXT"}}, "inputAudioTranscription": object{}}})
	for err == nil {
		var m message
		if m, err = h.read(l); m.SetupComplete != nil {
			break
		}
	}
	if err != nil {
		l.Close()
		drop(nil)
		return nil, h.cut(err)
	}
	go func() {
		defer l.Close()
		for {
			m, err := h.read(l)
			if m.GoAway != nil {
				h.leave(l, m.GoAway.TimeLeft)
			}
			select {
			case l.came <- came{m, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	return l, nil
}

func (h *hearing) read(l *line) (m message, err error) {
	b, err := l.Read()
	if err == nil && json.Unmarshal(b, &m) != nil {
		err = plain.Garbled(h.p.Name + " said something that cannot be read")
	}
	return m, err
}

// cut is for a connection that ended in good order, but too early.
func (h *hearing) cut(err error) error {
	if err == io.EOF {
		return h.p.Broken()
	}
	return err
}

// leave is for a connection that Google will end soon, for whatever reason.
func (h *hearing) leave(l *line, in string) {
	left, _ := time.ParseDuration(in)
	now := time.Now()
	h.mu.Lock()
	defer h.mu.Unlock()
	l.leaving = true
	if last := now.Add(left * 2 / 3); last.Before(l.last) { // the rest is for its last words
		l.from, l.last = now, last
	}
}

func (h *hearing) Rate() int { return hearRate }
func (h *hearing) Close()    { h.hangUp() }

func (h *hearing) now() *line {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.lines[len(h.lines)-1]
}

func (h *hearing) Sound(pcm []byte) error {
	l := h.now()
	start := 0
	send := func(end int) error {
		if end == start {
			return nil
		}
		h.mu.Lock()
		l.bytes += int64(end - start)
		h.mu.Unlock()
		piece := pcm[start:end]
		start = end
		return h.cut(l.Send(object{"realtimeInput": object{"audio": object{"data": piece, "mimeType": "audio/pcm;rate=16000"}}}))
	}
	for at := 0; at < len(pcm); {
		end := min(at+window, len(pcm))
		h.listen(pcm[at:end])
		at = end
		next := h.turn(l)
		if next != nil || at-start >= mostChunk || at == len(pcm) {
			if err := send(at); err != nil {
				return err
			}
		}
		if next == nil {
			continue
		}
		h.mu.Lock()
		h.lines, h.all = append(h.lines, next), append(h.all, next)
		h.mu.Unlock()
		if err := h.stop(l); err != nil {
			return err
		}
		l = next
	}
	return nil
}

// Turn is what Google wants from who finds the pauses itself. The next sound opens the stream again.
func (h *hearing) Turn() error { return h.cut(h.now().Send(streamEnd)) }

func (h *hearing) End() error { return h.stop(h.now()) }

// stop ends the sound of a line. What is still a guess becomes final then.
func (h *hearing) stop(l *line) error {
	close(l.ended) // before Google can answer
	return h.cut(l.Send(streamEnd))
}

// listen notes how long nobody has spoken.
func (h *hearing) listen(pcm []byte) {
	sum := 0.0
	for i := 0; i+1 < len(pcm); i += 2 {
		v := float64(int16(binary.LittleEndian.Uint16(pcm[i:])))
		sum += v * v
	}
	level, took := math.Sqrt(sum/float64(max(len(pcm)/2, 1))), time.Duration(len(pcm)/2)*time.Second/hearRate
	h.loud = max(level, h.loud*0.9995) // half of it after 28 seconds
	if h.quiet += took; level > 30 && level > h.loud/8 {
		h.quiet = 0
	}
	if h.noise += took; level < 500 {
		h.noise = 0
	}
	if h.noise >= 100*time.Millisecond {
		h.voice.Store(true)
	}
}

// turn gives the line that takes over now, if it is time for that. It is opened before, so no sound
// waits for it. The change is in a pause, so that no word is cut in two; the longer none comes, the
// shorter it may be. All sound until then is for the old line, and all after it for the new one.
func (h *hearing) turn(l *line) *line {
	h.mu.Lock()
	from, last := l.from, l.last
	h.mu.Unlock()
	now := time.Now()
	if now.Before(from) {
		return nil
	}
	if h.next == nil && h.coming == nil && now.After(h.again) {
		to := make(chan opened, 1)
		h.coming = to
		go func() {
			l, err := h.open()
			to <- opened{l, err}
		}()
	}
	select {
	case o := <-h.coming: // never, if there is none
		h.coming, h.next, h.again = nil, o.line, now.Add(2*time.Second)
		h.mu.Lock()
		h.why = o.err
		h.mu.Unlock()
	default:
	}
	if h.next == nil {
		return nil
	}
	if left := last.Sub(now); left > 0 && h.quiet < time.Duration(float64(turnPause)*float64(left)/float64(last.Sub(from))) {
		return nil
	}
	next := h.next
	h.next = nil
	return next
}

func (h *hearing) Next() (provider.Heard, error) {
	for !h.over {
		h.mu.Lock()
		l := h.lines[0]
		silent := l.bytes == 0
		h.mu.Unlock()
		ended, wait := l.ended, time.Duration(0)
		select {
		case <-l.ended:
			ended = nil
			switch {
			case silent:
				h.finish(l)
				continue
			case l.guess != "":
				wait = quietGuess
			case l.done:
				wait = quietDone
			case h.any || !h.voice.Load():
				wait = quietEmpty
			} // otherwise it owes an answer, and Swarm says when that takes too long
		default:
		}
		var quiet <-chan time.Time
		if wait > 0 {
			quiet = time.After(wait)
		}
		select {
		case m := <-l.came:
			over := false // it can have ended since
			select {
			case <-l.ended:
				over = true
			default:
			}
			if m.err != nil {
				h.mu.Lock()
				why, leaving := h.why, l.leaving
				h.mu.Unlock()
				if over && l.guess == "" && (l.done || leaving || m.err == io.EOF) {
					h.finish(l)
					continue
				}
				if h.ctx.Err() != nil {
					why = nil
				}
				return provider.Heard{}, cmp.Or(why, h.cut(m.err))
			}
			if w, ok := h.take(l, m.message, over); ok {
				return w, nil
			}
		case <-quiet:
			if l.guess != "" {
				l.done = true
				return h.final(l, l.guess), nil
			}
			h.finish(l)
		case <-ended:
		case <-h.ctx.Done():
			return provider.Heard{}, context.Cause(h.ctx)
		}
	}
	return provider.Heard{}, io.EOF
}

// finish leaves a line that has said everything.
func (h *hearing) finish(l *line) {
	l.drop(errors.New("this line is over"))
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.over = len(h.lines) == 1; !h.over {
		h.lines = h.lines[1:]
	}
}

// take reads a message. ended says that no more sound goes there.
func (h *hearing) take(l *line, m message, ended bool) (w provider.Heard, ok bool) {
	h.any = true
	c := m.ServerContent
	if l.turnOver && (c.Interim != nil || c.Final != nil) {
		l.count()
		l.turnOver = false
	}
	if m.Usage != nil { // it can come several times in a turn, and also after the end of it
		l.pending, l.reported = *m.Usage, true
	}
	l.turnOver = l.turnOver || c.TurnComplete
	l.done = l.done || ended && (c.Final != nil || c.TurnComplete || c.GenerationComplete)
	switch {
	case c.Final != nil:
		if text := strings.TrimSpace(c.Final.Text); text != "" || l.guess != "" {
			return h.final(l, text), true
		}
	case c.Interim != nil:
		if text := strings.TrimSpace(c.Interim.Text); text != "" {
			l.guess = text
			return provider.Heard{Text: h.space(text) + text}, true
		}
	}
	return w, false
}

func (h *hearing) final(l *line, text string) provider.Heard {
	l.guess = ""
	if text == "" {
		return provider.Heard{Final: true}
	}
	w := provider.Heard{Text: h.space(text) + text, Final: true}
	h.tail, _ = utf8.DecodeLastRuneInString(text)
	return w
}

// space is what comes before a text. Google does not say whether its pieces have it.
func (h *hearing) space(text string) string {
	first, _ := utf8.DecodeRuneInString(text)
	if h.tail == 0 || unspaced(h.tail) && unspaced(first) {
		return ""
	}
	return " "
}

// unspaced says whether a letter is from a script without spaces between words.
func unspaced(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar) || strings.ContainsRune("。、！？，：；ー「」", r)
}

func (l *line) count() {
	l.spent.In, l.spent.Out, l.pending = l.spent.In+l.pending.In, l.spent.Out+l.pending.Out, tokens{}
}

// Used adds up the turns, because Google takes money for each. A line without a report counts as its
// page of prices estimates: 25 tokens for a second of sound and 175 for the words of a minute.
func (h *hearing) Used() (u provider.VoiceUsage) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, l := range h.all {
		l.count()
		if !l.reported {
			seconds := float64(l.bytes) / 2 / hearRate
			l.spent = tokens{In: int64(math.Ceil(seconds * 25)), Out: int64(math.Ceil(seconds * 175 / 60))}
		}
		u.SoundIn += l.spent.In
		u.TextOut += l.spent.Out
	}
	return u
}
