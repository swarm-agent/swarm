// Package google lets agents think with Gemini, over the Interactions API of Google. The older
// generateContent still works, but Google calls it legacy. It follows
// https://aistudio.google.com/docs/interactions-overview, /docs/streaming, /docs/thinking and
// /docs/api-errors, and /api-reference/interactions-api for v1, as they were on 2026-12-25.
// It also hears and speaks: see hear.go and speak.go.
package google

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"

	"swarm/internal/keys"
	"swarm/internal/provider"
	"swarm/internal/provider/plain"
)

const seller = "google"

type Provider struct {
	*plain.Keyed
	beta *plain.Service // the same at v1beta: only there is anything with sound
	live string         // the address to hear at
}

// New makes the provider. base is another address in place of the real one, or empty.
func New(key *keys.Key, base string) Provider {
	root := cmp.Or(base, "https://generativelanguage.googleapis.com")
	at := func(s plain.Service) *plain.Service {
		s.Base = root + "/v1beta"
		return &s
	}
	k := plain.NewKeyed(&plain.Keyed{
		Service: plain.Service{Name: "Google Gemini", Base: cmp.Or(base, root+"/v1"),
			Sign: func(h http.Header, secret string) { h.Set("X-Goog-Api-Key", secret) }},
		Key: key, Seller: seller, KeyPage: "https://aistudio.google.com/apikeys",
		About: "Google's own models, paid for each use. It can also hear and speak. You need a key from Google AI Studio. Google keeps prompts and answers for 55 days, to look for misuse.",
		Check: func(ctx context.Context, s *plain.Service) (provider.Status, error) { return check(ctx, s, at(*s)) },
	})
	return Provider{Keyed: k, beta: at(k.Service), live: root + live}
}

// levels are the thinking levels, by https://aistudio.google.com/docs/thinking. A model that
// is not there is not for agents, or Google answers with another one in its place.
var levels = map[string][]string{
	"gemini-4-carbon":                    {"low", "medium", "high"},
	"gemini-4-neon":                      {"low", "medium", "high", "xhigh"},
	"gemini-helium":                      {"minimal", "low", "medium", "high", "xhigh"},
	"gemini-4-hydrogen":                  {"low", "medium", "high", "xhigh"},
	"gemini-3.8-flash":                   {"low", "medium", "high"},
	"gemini-3.6-flash":                   {"minimal", "low", "medium", "high"},
	"gemini-3.5-flash-lite":              {"minimal", "low", "medium", "high"},
	"gemini-3.1-pro-preview":             {"low", "medium", "high"},
	"gemini-3.1-pro-preview-customtools": {"low", "medium", "high"}, // the same model
	"gemini-3.1-flash-lite":              {"minimal", "low", "medium", "high"},
	"gemini-3-flash-preview":             {"minimal", "low", "medium", "high"},
	"gemini-2.5-flash-lite":              {"low", "medium", "high"},
}

// check asks which models and voices there are. That costs nothing, but does not say whether the
// account may use them: a step does.
func check(ctx context.Context, s, beta *plain.Service) (st provider.Status, err error) {
	var there, sounds map[string]bool
	var noSound error
	var own struct {
		Voices []struct {
			ID   string
			Name string `json:"display_name"`
		}
	}
	var wg sync.WaitGroup
	wg.Go(func() { there, err = models(ctx, s) })
	wg.Go(func() { sounds, noSound = models(ctx, beta) })
	wg.Go(func() { beta.Get(ctx, "/voices?type=prompted&type=replicated&page_size=1000", &own) }) // without them there are still those of Google
	wg.Wait()
	if err != nil {
		return st, err
	}
	st.Models = plain.Models(seller, func(id string) ([]string, bool) { return levels[id], levels[id] != nil && there[id] })
	var e *provider.Error
	busy := errors.As(noSound, &e) && e.Kind == provider.Busy // that says nothing about the key
	st.Hears = plain.Hears(seller, func(id string) bool { return hears[id] && (busy || sounds[id]) })
	st.Speaks = plain.Speaks(seller, func(id string) bool { return speaks[id] && (busy || sounds[id]) })
	if len(st.Speaks) > 0 {
		for _, v := range own.Voices {
			if v.ID != "" {
				st.Voices = append(st.Voices, provider.Voice{ID: v.ID, Name: cmp.Or(v.Name, v.ID), About: "your own"})
			}
		}
		st.Voices = append(st.Voices, voices...)
	}
	return st, nil
}

func models(ctx context.Context, s *plain.Service) (map[string]bool, error) {
	var all struct{ Models []struct{ Name string } }
	if err := s.Get(ctx, "/models?pageSize=1000", &all); err != nil {
		return nil, err
	}
	there := map[string]bool{}
	for _, m := range all.Models {
		there[strings.TrimPrefix(m.Name, "models/")] = true
	}
	return there, nil
}

func (p Provider) Open(_ context.Context, set provider.Setup) (provider.Chat, error) {
	return open(&p.Service, set), nil
}
