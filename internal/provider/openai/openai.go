// Package openai lets agents think with the models of OpenAI: New with a key that is paid for each
// use, and NewPlan with the ChatGPT plan of the person. Only the one with a key can hear.
package openai

import (
	"cmp"
	"context"
	"strings"

	"swarm/internal/keys"
	"swarm/internal/prices"
	"swarm/internal/provider"
	"swarm/internal/provider/plain"
	"swarm/internal/provider/responses"
	"swarm/wire"
)

const (
	seller = "openai"
	api    = "https://api.openai.com/v1"
)

type Provider struct{ *plain.Keyed }

// New makes the provider with a key. base is another address in place of the real one, or empty.
func New(key *keys.Key, base string) Provider {
	return Provider{plain.NewKeyed(&plain.Keyed{
		Service: plain.Service{Name: "OpenAI", Base: cmp.Or(base, api)},
		Key:     key, Seller: seller, KeyPage: "https://platform.openai.com/api-keys",
		About: "The GPT models, paid for each use. It can also listen to you. You need a key from platform.openai.com. OpenAI can keep prompts and answers for 30 days, to look for misuse.",
		Check: check,
	})}
}

// check asks which models the account has. Many of them are not for text, so only those in the
// price list are shown.
func check(ctx context.Context, s *plain.Service) (st provider.Status, err error) {
	var all struct{ Data []struct{ ID string } }
	if err := s.Get(ctx, "/models", &all); err != nil {
		return st, err
	}
	has := map[string]bool{}
	for _, m := range all.Data {
		has[m.ID] = true
	}
	st.Models = plain.Models(seller, func(id string) ([]string, bool) { return efforts(id), has[id] })
	st.Hears = plain.Hears(seller, func(id string) bool { return hears(id) && has[id] })
	return st, nil
}

func (p Provider) Open(_ context.Context, set provider.Setup) (provider.Chat, error) {
	return open(&p.Service, wire.Money, set), nil
}

func open(s *plain.Service, paid string, set provider.Setup) provider.Chat {
	return responses.Open(s, responses.Dialect{Seller: seller, Paid: paid, Grouped: paid == wire.Plan,
		Reasons: efforts(set.Model) != nil, Talk: before56(set.Model)}, set)
}

// before56 are the models before GPT-5.6. The cache of the later ones finds its way by itself, and
// a name for the conversation would only keep agents from sharing their instructions in it.
func before56(model string) bool {
	return starts(model, "gpt-4", "gpt-5", "o") && !starts(model, "gpt-5.6")
}

func starts(model string, with ...string) bool {
	for _, w := range with {
		if strings.HasPrefix(model, w) {
			return true
		}
	}
	return false
}

// efforts are from the page of each model below https://developers.openai.com/api/docs/models.
// There are none for a model that does not think.
func efforts(model string) []string {
	name := prices.Undated(model)
	switch {
	case starts(name, "gpt-4", "gpt-3"):
		return nil
	case name == "gpt-5-pro":
		return []string{"high"}
	case starts(name, "gpt-5.") && strings.HasSuffix(name, "-pro"):
		return []string{"medium", "high", "xhigh"}
	case starts(name, "gpt-5.6", "gpt-6-sol", "gpt-6-luna", "gpt-6.1-terra"):
		return []string{"none", "low", "medium", "high", "xhigh", "max"}
	case starts(name, "gpt-6"):
		return []string{"low", "medium", "high", "xhigh", "max"}
	case starts(name, "gpt-5.2", "gpt-5.4", "gpt-5.5"):
		return []string{"none", "low", "medium", "high", "xhigh"}
	case name == "gpt-5.1":
		return []string{"none", "low", "medium", "high"}
	case name == "gpt-5" || name == "gpt-5-mini" || name == "gpt-5-nano":
		return []string{"minimal", "low", "medium", "high"}
	}
	return []string{"low", "medium", "high"}
}
