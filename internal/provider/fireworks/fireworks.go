// Package fireworks lets agents think with the open models that https://fireworks.ai runs.
package fireworks

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"strings"

	"swarm/internal/keys"
	"swarm/internal/provider"
	"swarm/internal/provider/completions"
	"swarm/internal/provider/plain"
)

const (
	seller     = "fireworks"
	mostOutput = 128_000 // the service makes it less where there is less room
)

type Provider struct{ *plain.Keyed }

// New makes the provider. base is another address in place of the real one, or empty.
func New(key *keys.Key, base string) Provider {
	return Provider{plain.NewKeyed(&plain.Keyed{
		Service: plain.Service{Name: "Fireworks", Base: cmp.Or(base, "https://api.fireworks.ai/inference/v1")},
		Key:     key, Seller: seller, KeyPage: "https://app.fireworks.ai/settings/users/api-keys",
		About: "Fast open models, paid for each use. You need a key from fireworks.ai.",
		Check: check,
	})}
}

// check only looks if the service takes the key. What else it says is not in its
// documentation, so nothing depends on that.
func check(ctx context.Context, s *plain.Service) (st provider.Status, err error) {
	err = s.Get(ctx, "/models", &struct{}{})
	var e *provider.Error
	if err != nil && !(errors.As(err, &e) && e.Kind == provider.Bad) {
		return st, err
	}
	st.Models = plain.Models(seller, func(id string) ([]string, bool) { return efforts(id), true })
	return st, nil
}

// efforts are those that differ, by https://docs.fireworks.ai/api-reference/post-chatcompletions.
func efforts(model string) []string {
	name := model[strings.LastIndex(model, "/")+1:]
	for _, k := range []struct {
		start   string
		efforts []string
	}{
		{"deepseek-v4", []string{"none", "low", "high", "max"}},
		{"kimi-k3", []string{"none", "low", "high", "max"}},
		{"glm-5p2", []string{"none", "high", "max"}},
		{"qwen3p8", []string{"none", "low", "medium", "high"}},
	} {
		if strings.HasPrefix(name, k.start) {
			return k.efforts
		}
	}
	return []string{"low", "medium", "high"}
}

func (p Provider) Open(_ context.Context, set provider.Setup) (provider.Chat, error) {
	return completions.Open(&p.Service, completions.Dialect{Seller: seller, Thinking: "reasoning_content",
		Ask: func(r map[string]any, head http.Header, effort, talk string) {
			head.Set("X-Session-Affinity", talk)
			r["max_tokens"] = mostOutput
			if effort != "" {
				r["reasoning_effort"] = effort
			}
		}}, set), nil
}
