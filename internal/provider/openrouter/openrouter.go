// Package openrouter lets agents think with the models that https://openrouter.ai sells.
package openrouter

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"swarm/internal/keys"
	"swarm/internal/prices"
	"swarm/internal/provider"
	"swarm/internal/provider/completions"
	"swarm/internal/provider/plain"
)

const seller = "openrouter"

type Provider struct{ *plain.Keyed }

// New makes the provider. base is another address in place of the real one, or empty.
func New(key *keys.Key, base string) Provider {
	return Provider{plain.NewKeyed(&plain.Keyed{
		Service: plain.Service{Name: "OpenRouter", Base: cmp.Or(base, "https://openrouter.ai/api/v1")},
		Key:     key, Seller: seller, KeyPage: "https://openrouter.ai/settings/keys",
		About: "Models of many makers, paid for each use. You need a key from openrouter.ai.",
		Check: check,
	})}
}

// check asks about the key, and which models are there now and can use tools.
func check(ctx context.Context, s *plain.Service) (st provider.Status, err error) {
	if err := s.Get(ctx, "/key", &struct{}{}); err != nil {
		return st, err
	}
	var all struct {
		Data []struct {
			ID        string
			Knows     []string `json:"supported_parameters"`
			Reasoning struct {
				Efforts json.RawMessage `json:"supported_efforts"`
			}
		}
	}
	if err := s.Get(ctx, "/models", &all); err != nil {
		return st, err
	}
	efforts := map[string][]string{}
	for _, m := range all.Data {
		if !slices.Contains(m.Knows, "tools") {
			continue
		}
		var list []string // the highest first; null stands for all
		if string(m.Reasoning.Efforts) == "null" {
			list = []string{"high", "medium", "low"}
		} else {
			json.Unmarshal(m.Reasoning.Efforts, &list)
		}
		slices.Reverse(list)
		efforts[m.ID] = list
	}
	st.Models = plain.Models(seller, func(id string) ([]string, bool) { list, ok := efforts[id]; return list, ok })
	return st, nil
}

func (p Provider) Open(_ context.Context, set provider.Setup) (provider.Chat, error) {
	// Without a name it could turn a PDF into text for money also for a model that reads it itself.
	engine := "native"
	if prices.PDFText(seller, set.Model) {
		engine = prices.PDFReader
	}
	return completions.Open(&p.Service, completions.Dialect{Seller: seller, Thinking: "reasoning_details", PDF: engine,
		Ask: func(r map[string]any, _ http.Header, effort, talk string) {
			r["session_id"] = talk
			if effort != "" {
				r["reasoning"] = map[string]any{"effort": effort}
			}
			if strings.HasPrefix(strings.TrimPrefix(set.Model, "~"), "anthropic/") { // the others do it by themselves
				r["cache_control"] = map[string]any{"type": "ephemeral"}
			}
		}}, set), nil
}
