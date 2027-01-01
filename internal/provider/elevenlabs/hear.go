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
	hearRate = 16000
	least    = hearRate * 2 / 10 // bytes: a tenth of a second, the shortest piece that ElevenLabs advises

	// Our commit at the end can cross one that the service made in a pause, and nothing says which of them an answer is for.
	another = 300 * time.Millisecond // for one more final piece
	nothing = 3 * time.Second        // for the answer when all was final before
)

func (e ElevenLabs) Hear(ctx context.Context, model string, turns bool) (provider.Hearing, error) {
	ends := "vad"
	if turns {
		ends = "manual"
	}
	line, err := dialHearing(ctx, &e.Service, model, ends)
	if err != nil {
		return nil, needs(toHear, err)
	}
	return &hearing{Socket: line, s: &e.Service}, nil
}

func dialHearing(ctx context.Context, s *plain.Service, model, ends string) (*plain.Socket, error) {
	return s.Dial(ctx, "/v1/speech-to-text/realtime?audio_format=pcm_16000&commit_strategy="+ends+"&model_id="+url.QueryEscape(model), nil)
}

// tryHearing says whether the key may do it.
func tryHearing(ctx context.Context, s *plain.Service) error {
	for _, m := range plain.Hears(seller, live) {
		line, err := dialHearing(ctx, s, m.ID, "vad")
		if err != nil {
			return err
		}
		defer line.Close()
		_, err = (&hearing{Socket: line, s: s}).read()
		return err
	}
	return nil
}

type hearing struct {
	*plain.Socket
	s     *plain.Service
	sound []byte // that is too short to be sent alone

	mu    sync.Mutex
	last  rune // of what is final
	open  bool // there is a guess that is not final
	ended bool // by us
	whole bool // there was a final piece after the end
	over  bool // all is said
	quit  *time.Timer
}

type news struct {
	Type  string `json:"message_type"`
	Text  string
	Error string // then Type is its kind
}

// read gives the next message that is no error.
func (h *hearing) read() (n news, err error) {
	b, err := h.Read()
	if err == io.EOF {
		return n, h.s.Broken()
	} else if err != nil {
		return n, needs(toHear, err)
	}
	if json.Unmarshal(b, &n) != nil {
		return n, plain.Garbled(h.s.Name + " said something that cannot be read")
	}
	if n.Error != "" {
		return n, needs(toHear, failed(h.Socket, n.Type, n.Error))
	}
	return n, nil
}

func (h *hearing) Rate() int                 { return hearRate }
func (h *hearing) Used() provider.VoiceUsage { return provider.VoiceUsage{} } // it takes money for the time

func (h *hearing) Sound(pcm []byte) error {
	if h.sound = append(h.sound, pcm...); len(h.sound) < least {
		return nil
	}
	return h.send(false)
}

func (h *hearing) send(commit bool) error {
	b := h.sound
	h.sound = nil
	if b == nil {
		b = []byte{} // null would be no text
	}
	return h.Send(map[string]any{"message_type": "input_audio_chunk", "audio_base_64": b, "commit": commit, "sample_rate": hearRate})
}

func (h *hearing) Turn() error { return h.send(true) }

func (h *hearing) End() error {
	h.mu.Lock()
	h.ended = true
	if h.last != 0 && !h.open {
		h.finish(nothing)
	}
	h.mu.Unlock()
	return h.send(true)
}

// finish hangs up if nothing more comes.
func (h *hearing) finish(after time.Duration) {
	if h.quit != nil {
		h.quit.Stop()
	}
	h.quit = time.AfterFunc(after, func() {
		h.mu.Lock()
		h.over = true
		h.mu.Unlock()
		h.Close()
	})
}

func (h *hearing) Next() (w provider.Heard, err error) {
	for {
		n, err := h.read()
		h.mu.Lock()
		if h.over || err != nil && h.whole {
			h.mu.Unlock()
			return w, io.EOF
		}
		if err != nil {
			h.mu.Unlock()
			return w, err
		}
		text, guess := strings.TrimSpace(n.Text), h.open
		switch n.Type {
		case "partial_transcript":
			if h.open = text != ""; h.open && h.quit != nil {
				h.quit.Stop()
				h.quit = nil
			}
		case "committed_transcript":
			h.open = false
			if h.ended && text == "" && guess {
				h.finish(nothing) // the answer to ours may still have it
			} else if h.ended {
				h.whole = true
				h.finish(another)
			}
		default: // such as that it has begun
			h.mu.Unlock()
			continue
		}
		if text == "" && !guess { // it only says that it is there
			h.mu.Unlock()
			continue
		}
		first, _ := utf8.DecodeRuneInString(text)
		if text != "" && h.last != 0 && spaced(h.last, first) {
			w.Text = " "
		}
		w.Text += text
		if w.Final = n.Type == "committed_transcript"; w.Final && text != "" {
			h.last, _ = utf8.DecodeLastRuneInString(text)
		}
		h.mu.Unlock()
		return w, nil
	}
}

// spaced says whether two final pieces have a space between them. Some scripts have none.
func spaced(before, after rune) bool {
	none := func(r rune) bool {
		return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar) || strings.ContainsRune("。！？、，", r)
	}
	return !none(before) && !none(after) && !strings.ContainsRune(".,!?;:", after)
}
