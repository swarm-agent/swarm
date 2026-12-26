package google

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"strings"
	"unicode/utf8"

	"swarm/internal/provider"
	"swarm/internal/provider/plain"
)

// Speaking is an interaction whose answer is sound, by https://aistudio.google.com/docs/speech-generation
// and /api-reference/interactions-api for v1beta, as they were on 2026-12-26. v1 does not have it.

const speakRate = 24000

// speaks are the models that this code can use. For the older ones Google documents no stream of plain
// sound, and they end on 2027-01-30.
var speaks = map[string]bool{"gemini-3.8-flash-tts": true, "gemini-3.8-flash-lite-tts": true}

// voices are the ones that Google puts first, with its words for them. Hundreds more are in its library.
var voices = []provider.Voice{
	{ID: "Kore", Name: "Kore", About: "firm"}, // the one without a choice
	{ID: "Achernar", Name: "Achernar", About: "soft"},
	{ID: "Achird", Name: "Achird", About: "friendly"},
	{ID: "Algenib", Name: "Algenib", About: "gravelly"},
	{ID: "Algieba", Name: "Algieba", About: "smooth"},
	{ID: "Alnilam", Name: "Alnilam", About: "firm"},
	{ID: "Aoede", Name: "Aoede", About: "breezy"},
	{ID: "Autonoe", Name: "Autonoe", About: "bright"},
	{ID: "Callirrhoe", Name: "Callirrhoe", About: "easy-going"},
	{ID: "Charon", Name: "Charon", About: "informative"},
	{ID: "Despina", Name: "Despina", About: "smooth"},
	{ID: "Enceladus", Name: "Enceladus", About: "breathy"},
	{ID: "Erinome", Name: "Erinome", About: "clear"},
	{ID: "Fenrir", Name: "Fenrir", About: "excitable"},
	{ID: "Gacrux", Name: "Gacrux", About: "mature"},
	{ID: "Iapetus", Name: "Iapetus", About: "clear"},
	{ID: "Laomedeia", Name: "Laomedeia", About: "upbeat"},
	{ID: "Leda", Name: "Leda", About: "youthful"},
	{ID: "Orus", Name: "Orus", About: "firm"},
	{ID: "Puck", Name: "Puck", About: "upbeat"},
	{ID: "Pulcherrima", Name: "Pulcherrima", About: "forward"},
	{ID: "Rasalgethi", Name: "Rasalgethi", About: "informative"},
	{ID: "Sadachbia", Name: "Sadachbia", About: "lively"},
	{ID: "Sadaltager", Name: "Sadaltager", About: "knowledgeable"},
	{ID: "Schedar", Name: "Schedar", About: "even"},
	{ID: "Sulafat", Name: "Sulafat", About: "warm"},
	{ID: "Umbriel", Name: "Umbriel", About: "easy-going"},
	{ID: "Vindemiatrix", Name: "Vindemiatrix", About: "gentle"},
	{ID: "Zephyr", Name: "Zephyr", About: "bright"},
	{ID: "Zubenelgenubi", Name: "Zubenelgenubi", About: "casual"},
}

type sound struct {
	Type string
	Data []byte
	Mime string `json:"mime_type"`
	Rate int    `json:"sample_rate"`
}

func (p Provider) Speak(ctx context.Context, model, voice string) (provider.Speaking, error) {
	if voice == "" {
		voice = voices[0].ID // the same for all pieces of a text
	}
	p.beta.Warm(ctx)
	return plain.ReadAloud(ctx, speakRate, func(ctx context.Context, said string, out func([]byte)) (u provider.VoiceUsage, err error) {
		body := object{"model": model, "stream": true, "store": false,
			"input":             []object{{"type": "user_input", "content": text(said)}},
			"response_format":   object{"type": "audio", "mime_type": "audio/l16", "sample_rate": speakRate},
			"generation_config": object{"speech_config": []object{{"voice": voice}}}}
		status, bytes := "", 0
		var used usage
		play := func(raw json.RawMessage) error {
			var kind struct{ Type string }
			if json.Unmarshal(raw, &kind); kind.Type != "audio" {
				return nil
			}
			var s sound
			if json.Unmarshal(raw, &s) != nil || s.Mime != "" && !strings.HasPrefix(strings.ToLower(s.Mime), "audio/l16") || s.Rate != 0 && s.Rate != speakRate {
				return &provider.Error{Kind: provider.Bad, Text: p.Name + " sent sound of a kind that Swarm cannot play"}
			}
			bytes += len(s.Data)
			out(s.Data)
			return nil
		}
		err = p.beta.Stream(ctx, "/interactions", nil, body, func(_ string, data []byte) error {
			if string(data) == "[DONE]" {
				return io.EOF
			}
			var e struct {
				Type        string `json:"event_type"`
				Error       failure
				Interaction struct {
					Status string
					Usage  *usage
					Errors []failure
				}
				Step  struct{ Content []json.RawMessage }
				Delta json.RawMessage
			}
			if json.Unmarshal(data, &e) != nil {
				return p.Broken()
			}
			switch e.Type {
			case "error":
				return e.Error.of(&p.Service)
			case "step.start":
				for _, c := range e.Step.Content {
					if err := play(c); err != nil {
						return err
					}
				}
			case "step.delta":
				return play(e.Delta)
			case "interaction.completed":
				if status = e.Interaction.Status; e.Interaction.Usage != nil {
					used = *e.Interaction.Usage
				}
				if status == "failed" && len(e.Interaction.Errors) > 0 {
					return e.Interaction.Errors[0].of(&p.Service)
				}
			}
			return nil
		})
		if u.TextIn, u.SoundOut = used.Input, used.Output; used.Output == 0 && bytes > 0 { // it was stopped before Google said it
			u.TextIn = int64(utf8.RuneCountInString(said)+3) / 4
			u.SoundOut = int64(math.Ceil(float64(bytes) / 2 / speakRate * 25))
		}
		switch {
		case err != nil || status == "completed":
			return u, err
		case status == "incomplete":
			return u, &provider.Error{Kind: provider.Cut, Text: p.Name + " did not read all of it, because it reached the most that the model speaks at once"}
		}
		return u, p.Broken()
	}), nil
}
