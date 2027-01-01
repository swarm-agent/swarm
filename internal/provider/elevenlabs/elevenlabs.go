// Package elevenlabs is ElevenLabs, with a key and only voice: Scribe hears, and the Eleven models speak.
// It follows the documentation as it was on 2026-12-26, under https://elevenlabs.io/docs:
// /api-reference/speech-to-text/v-1-speech-to-text-realtime, /api-reference/text-to-dialogue/ttd-websocket,
// /api-reference/text-to-speech/stream, /api-reference/voices/search and /eleven-api/resources/errors.
// Making a voice, in make.go, is by /api-reference/text-to-voice/design and /create as they were on 2026-12-31.
package elevenlabs

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"swarm/internal/keys"
	"swarm/internal/provider"
	"swarm/internal/provider/plain"
)

const (
	seller  = "elevenlabs"
	keyPage = "https://elevenlabs.io/app/developers/api-keys"

	tryRight  = 4 * time.Second
	mostPages = 20 // of voices, with a hundred on each
)

// The rights of a key that Swarm needs, as a person finds them. The API calls them speech_to_text, text_to_speech and voices_read.
const (
	toHear     = "Speech to Text"
	toSpeak    = "Text to Speech"
	seesVoices = "Voices (Read)"
)

type ElevenLabs struct{ *plain.Keyed }

// New makes one. base is only for benchmarks.
func New(key *keys.Key, base string) ElevenLabs {
	return ElevenLabs{plain.NewKeyed(&plain.Keyed{
		Service: plain.Service{Name: "ElevenLabs", Base: cmp.Or(base, "https://api.elevenlabs.io"),
			Sign: func(h http.Header, secret string) { h.Set("xi-api-key", secret) }},
		Key: key, Seller: seller, KeyPage: keyPage, VoiceOnly: true,
		About: "Listens and reads aloud, paid for each use. You need a key from elevenlabs.io. If you limit it, allow it these rights: " +
			toHear + ", " + toSpeak + " and " + seesVoices + ". Only for a new voice that the companion has made for you, add " + toMake + " and set Voices to Write. ElevenLabs keeps what you say and what it reads aloud, in the history of your account. A voice that you save stays there until you delete it.",
		Check: check,
	})}
}

func (e ElevenLabs) Open(context.Context, provider.Setup) (provider.Chat, error) {
	return nil, &provider.Error{Kind: provider.Bad, Text: e.Name + " has no models for agents"}
}

// check lists the voices and opens both sockets for a moment, without sound or text, which costs nothing. What a key
// may do is said nowhere else.
func check(ctx context.Context, s *plain.Service) (st provider.Status, err error) {
	var lacks []string
	if st.Voices, err = voices(ctx, s); isLacking(err) {
		lacks = append(lacks, seesVoices)
	} else if err != nil {
		return st, err
	}
	in, cancel := context.WithTimeout(ctx, tryRight)
	defer cancel()
	var hears, speaks error
	var both sync.WaitGroup
	both.Go(func() { hears = tryHearing(in, s) })
	if len(st.Voices) > 0 {
		both.Go(func() { speaks = trySpeaking(in, s, st.Voices[0].ID) })
	}
	both.Wait()
	if ctx.Err() != nil {
		return st, context.Cause(ctx)
	}
	// The key itself is good, so a socket that does not take it wants a right. Other trouble says nothing about it,
	// and whoever wants to hear or speak is told then.
	if isLacking(hears) || isRefused(hears) {
		lacks = append(lacks, toHear)
	} else {
		st.Hears = plain.Hears(seller, live)
	}
	if isLacking(speaks) || isRefused(speaks) {
		lacks = append(lacks, toSpeak)
	} else if len(st.Voices) > 0 {
		st.Speaks = plain.Speaks(seller, func(string) bool { return true })
	}
	if len(lacks) > 0 {
		st.Problem = lacking(lacks...).Text
		if len(st.Hears)+len(st.Speaks) == 0 {
			return st, lacking(lacks...)
		}
	}
	return st, nil
}

// live says whether a model hears while somebody speaks. The others take a whole recording.
func live(id string) bool {
	return strings.HasSuffix(id, "_live") || strings.HasSuffix(id, "_realtime")
}

func voices(ctx context.Context, s *plain.Service) (list []provider.Voice, err error) {
	next := ""
	for range mostPages {
		var page struct {
			Voices []struct {
				ID     string `json:"voice_id"`
				Name   string
				Labels map[string]string
			}
			More bool    `json:"has_more"`
			Next *string `json:"next_page_token"`
		}
		if err := s.Get(ctx, "/v2/voices?page_size=100&include_total_count=false"+next, &page); err != nil {
			return nil, err
		}
		for _, v := range page.Voices {
			var about []string
			for _, l := range []string{"gender", "age", "accent"} {
				if t := strings.ReplaceAll(v.Labels[l], "_", " "); t != "" {
					about = append(about, t)
				}
			}
			list = append(list, provider.Voice{ID: v.ID, Name: v.Name, About: strings.Join(about, ", ")})
		}
		if !page.More || page.Next == nil || *page.Next == "" {
			break
		}
		next = "&next_page_token=" + url.QueryEscape(*page.Next)
	}
	return list, nil
}

// lacking is what a person reads about a key without a right.
func lacking(rights ...string) *provider.Error {
	word := "right"
	if len(rights) > 1 {
		word = "rights"
	}
	return &provider.Error{Kind: provider.SignIn, Text: "Your key for ElevenLabs does not have the " + word + " " + strings.Join(rights, " and ") + ". Allow it at " + keyPage + ", or connect another key."}
}

func isLacking(err error) bool {
	var e *provider.Error
	return errors.As(err, &e) && plain.LacksRight(e.Text)
}

func isRefused(err error) bool {
	var e *provider.Error
	return errors.As(err, &e) && plain.NotAccepted(e.Text)
}

// needs names the right if the key does not have it.
func needs(right string, err error) error {
	if isLacking(err) {
		return lacking(right)
	}
	return err
}

// failed sorts an error that came over a socket: the word for its kind, and what it says.
func failed(line *plain.Socket, word, said string) error {
	status := http.StatusInternalServerError
	is := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(word, w) {
				return true
			}
		}
		return false
	}
	switch {
	case is("concurrent", "rate_limit", "commit_throttled", "queue_overflow"):
		status = http.StatusTooManyRequests
	case is("quota", "credits", "payment"):
		status = http.StatusPaymentRequired
	case is("unaccepted_terms", "permission", "forbidden", "access_denied", "subscription_required", "not_available"):
		status = http.StatusForbidden
	case is("auth", "api_key"):
		status = http.StatusUnauthorized
	case is("invalid", "input", "chunk_size", "not_found", "text", "missing"):
		status = http.StatusBadRequest
	}
	if status == http.StatusInternalServerError {
		word = "" // resource_exhausted is a limit at others, and here the service has too much to do
	}
	b, _ := json.Marshal(map[string]any{"detail": map[string]string{"code": word, "message": said}})
	return line.Failed(status, b)
}
