package script

import (
	"context"
	"encoding/json"
	"io"

	"swarm/internal/keys"
	"swarm/internal/provider"
	"swarm/internal/provider/plain"
)

// Played is a service that does not exist, with a key, voice and no models for agents. The stand-in
// plays it, so all that real services share is tried without one: the key, the socket, reading
// aloud and the choice. It is also the example for a new one. Its models cost what those of Google do.
type Played struct{ *plain.Keyed }

func NewPlayed(name string, key *keys.Key, base string) Played {
	return Played{plain.NewKeyed(&plain.Keyed{
		Service: plain.Service{Name: name, Base: base},
		Key:     key, KeyPage: "https://example.com/keys", VoiceOnly: true,
		About: "Hears and speaks for benchmarks.",
		Check: func(ctx context.Context, s *plain.Service) (st provider.Status, err error) {
			var all struct{ Voices []provider.Voice }
			if err := s.Get(ctx, "/voices", &all); err != nil {
				return st, err
			}
			first := func(list []provider.VoiceModel) []provider.VoiceModel { // a real one has what swarm-models recommends
				for i := range list {
					list[i].Recommended = i == 0
				}
				return list
			}
			every := func(string) bool { return true }
			st.Hears, st.Speaks, st.Voices = first(plain.Hears("google", every)), first(plain.Speaks("google", every)), all.Voices
			return st, nil
		},
	})}
}

func (p Played) Open(context.Context, provider.Setup) (provider.Chat, error) {
	return nil, &provider.Error{Kind: provider.Bad, Text: p.Name + " has no models for agents"}
}

func (p Played) Hear(ctx context.Context, model string, _ bool) (provider.Hearing, error) {
	line, err := p.Dial(ctx, "/hear?model="+model, nil)
	if err != nil {
		return nil, err
	}
	return &played{Socket: line, p: p}, nil
}

type played struct {
	*plain.Socket
	p    Played
	used provider.VoiceUsage
}

func (h *played) Rate() int                 { return HearRate }
func (h *played) Sound(pcm []byte) error    { return h.SendBytes(pcm) }
func (h *played) Turn() error               { return h.Send(map[string]bool{"turn": true}) }
func (h *played) End() error                { return h.Send(map[string]bool{"end": true}) }
func (h *played) Used() provider.VoiceUsage { return h.used }

func (h *played) Next() (w provider.Heard, err error) {
	b, err := h.Read()
	if err == io.EOF {
		return w, h.p.Broken() // it says when it has said everything
	} else if err != nil {
		return w, err
	}
	var m struct {
		Text   string
		Final  bool
		Error  json.RawMessage
		Tokens *struct{ Sound, Text int64 } // the last message
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return w, plain.Garbled(h.p.Name + " said something that cannot be read")
	}
	switch {
	case m.Error != nil:
		return w, h.Failed(500, b)
	case m.Tokens != nil:
		h.used = provider.VoiceUsage{SoundIn: m.Tokens.Sound, TextOut: m.Tokens.Text}
		return w, io.EOF
	}
	return provider.Heard{Text: m.Text, Final: m.Final}, nil
}

func (p Played) Speak(ctx context.Context, model, voice string) (provider.Speaking, error) {
	p.Warm(ctx)
	return plain.ReadAloud(ctx, SpeakRate, func(ctx context.Context, text string, out func([]byte)) (u provider.VoiceUsage, err error) {
		whole := false
		err = p.Stream(ctx, "/speak", nil, map[string]string{"model": model, "voice": voice, "text": text}, func(_ string, data []byte) error {
			var m struct {
				Sound  []byte
				Error  json.RawMessage
				Tokens *struct{ Sound, Text int64 }
			}
			if err := json.Unmarshal(data, &m); err != nil {
				return plain.Garbled(p.Name + " said something that cannot be read")
			}
			if m.Error != nil {
				return p.Failure(500, nil, data)
			}
			if m.Tokens != nil {
				u, whole = provider.VoiceUsage{TextIn: m.Tokens.Text, SoundOut: m.Tokens.Sound}, true
				return io.EOF
			}
			out(m.Sound)
			return nil
		})
		if err == nil && !whole {
			err = p.Broken()
		}
		return u, err
	}), nil
}
