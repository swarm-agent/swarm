// Package google lets agents think with Gemini, over the Interactions API of Google. The older
// generateContent still works, but Google calls it legacy. It follows
// https://aistudio.google.com/docs/interactions-overview, /docs/streaming, /docs/thinking and
// /docs/api-errors, and /api-reference/interactions-api for v1, as they were on 2026-12-25.
package google

import (
	"cmp"
	"context"
	"net/http"

	"swarm/internal/keys"
	"swarm/internal/provider"
	"swarm/internal/provider/plain"
)

const seller = "google"

type Provider struct{ *plain.Keyed }

// New makes the provider. base is another address in place of the real one, or empty.
func New(key *keys.Key, base string) Provider {
	return Provider{plain.NewKeyed(&plain.Keyed{
		Service: plain.Service{Name: "Google Gemini", Base: cmp.Or(base, "https://generativelanguage.googleapis.com/v1"),
			Sign: func(h http.Header, secret string) { h.Set("X-Goog-Api-Key", secret) }},
		Key: key, Seller: seller, KeyPage: "https://aistudio.google.com/apikeys",
		About: "Google's own models, paid for each use. You need a key from Google AI Studio.",
		Check: check,
	})}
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

// check asks which models there are. That costs nothing, but does not say whether the
// account may use them: a step does.
func check(ctx context.Context, s *plain.Service) (st provider.Status, err error) {
	var all struct{ Models []struct{ Name string } }
	if err := s.Get(ctx, "/models?pageSize=1000", &all); err != nil {
		return st, err
	}
	there := map[string]bool{}
	for _, m := range all.Models {
		there[m.Name] = true
	}
	st.Models = plain.Models(seller, func(id string) ([]string, bool) { return levels[id], levels[id] != nil && there["models/"+id] })
	return st, nil
}

func (p Provider) Open(_ context.Context, set provider.Setup) (provider.Chat, error) {
	return open(&p.Service, set), nil
}
