package openai

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"swarm/internal/keys"
	"swarm/internal/prices"
	"swarm/internal/provider"
	"swarm/internal/provider/plain"
	"swarm/wire"
)

const (
	early      = 5 * time.Minute // before a token runs out it is renewed
	remembered = 5 * time.Minute // that a step was not allowed
	mayUse     = "chatgpt.tokens.use.direct"
)

// Plan is the provider that uses the ChatGPT plan of the person who is signed in, by
// https://developers.openai.com/siwc/token-sharing-open-source.
type Plan struct {
	known   *plain.Keyed // the status, with the tokens as its key
	auth    string       // where to sign in
	tokens  *keys.Key    // see tokens; signing out removes them
	account *keys.Key    // see account; it stays
	host    *keys.Key    // the ID of this computer; it stays

	mu      sync.Mutex
	pending *pending
	other   bool // the next sign-in is for another account
	refused struct {
		why string
		at  time.Time
	}
}

// tokens are what a sign-in gave, as they are kept.
type tokens struct {
	Client  string `json:"client_id"`
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Until   int64  `json:"until"` // when Access runs out, in milliseconds
	Scope   string `json:"scope"`
}

// may says whether the person has allowed the use of the plan, which is not the same as being signed in.
func (t tokens) may() bool {
	return t.Access != "" && slices.Contains(strings.Fields(t.Scope), mayUse)
}

// account is what is used again at the next sign-in. The client ID belongs to one account and workspace.
type account struct {
	Client   string `json:"client_id"`
	Subject  string `json:"subject,omitempty"`
	Email    string `json:"email,omitempty"`
	Declined bool   `json:"declined,omitempty"` // the use of the plan
}

// NewPlan makes the provider with a plan. base is another address in place of the real ones, or empty.
func NewPlan(safe keys.Folder, base string) *Plan {
	p := &Plan{auth: issuer, tokens: safe.Of("chatgpt"), account: safe.Of("chatgpt-account"), host: safe.Of("chatgpt-host")}
	at := api
	if base != "" {
		p.auth, at = base+"/auth", base+"/v1"
	}
	p.known = plain.NewKeyed(&plain.Keyed{
		Service: plain.Service{Name: "ChatGPT", Base: at, Renew: p.token},
		Key:     p.tokens, Seller: seller,
		About: "The GPT models with your ChatGPT plan. You sign in with ChatGPT and need Plus or Pro.",
	})
	p.known.Secret = func(ctx context.Context) (string, error) { return p.token(ctx, "") }
	p.known.Check = func(ctx context.Context, s *plain.Service) (st provider.Status, err error) {
		s.Secret = p.known.Secret // Keyed only knows the whole file
		st.Models, err = models(ctx, s)
		return st, err
	}
	return p
}

// models are those that the account has, in the order of the service.
func models(ctx context.Context, s *plain.Service) (list []provider.Model, err error) {
	var all struct {
		Models []struct {
			Slug, Visibility string
			Name             string `json:"display_name"`
		}
	}
	if err := s.Get(ctx, "/models", &all); err != nil {
		return nil, err
	}
	for _, m := range all.Models {
		if m.Visibility != "list" || m.Slug == "" {
			continue
		}
		model := provider.Model{ID: m.Slug, Name: m.Name, Efforts: efforts(m.Slug)}
		if known, ok := prices.List()[seller].Models[m.Slug]; ok {
			model.Context, model.Price = known.Context, seller+"/"+m.Slug
			model.Pictures, model.Takes = plain.Pictures(seller, m.Slug), plain.Takes(seller, m.Slug)
			model.Takes.PDF = wire.Take{}                // the list is about a key, and nobody says it for a plan
			model.Takes = provider.NoMedia(*model.Takes) // https://developers.openai.com/siwc/token-sharing-open-source/preview-limitations
		}
		list = append(list, model)
	}
	return list, nil
}

func (p *Plan) Status(ctx context.Context) provider.Status {
	s := p.known.Status(ctx)
	s.Connect, s.Fix = wire.Page, nil
	if !s.Connected {
		s.Problem = "You are not signed in with ChatGPT"
	} else {
		s.Account = read[account](p.account).Email
		p.mu.Lock()
		if s.Ready && time.Since(p.refused.at) < remembered {
			s.Ready, s.Problem = false, p.refused.why
		}
		p.mu.Unlock()
	}
	switch {
	case s.Ready:
		// The words are from https://developers.openai.com/siwc/ui-ux-guidelines.
		s.Use = &wire.Use{Text: "Using ChatGPT plan", Label: "Manage usage", Link: plain.UsagePage, Title: "You're using your ChatGPT plan",
			About: "Eligible requests of your agents in Swarm use your ChatGPT plan. You can manage usage in your ChatGPT settings."}
	case s.Connected && plain.NotAllowed(s.Problem):
		s.Fix = &wire.Fix{Label: "Open the ChatGPT settings", Link: plain.UsagePage}
	case s.Connected && !read[tokens](p.tokens).may():
		s.Fix = &wire.Fix{Do: wire.Page, Label: "Use my ChatGPT plan"}
	default:
		s.Fix = &wire.Fix{Do: wire.Page, Label: "Continue with ChatGPT"}
	}
	return s
}

func (p *Plan) Open(_ context.Context, set provider.Setup) (provider.Chat, error) {
	return &chat{open(&p.known.Service, wire.Plan, set), p}, nil
}

// chat tells the status when a step shows that the plan may not be used: the list of models does not say so.
type chat struct {
	provider.Chat
	plan *Plan
}

func (c *chat) Step(ctx context.Context, news []provider.Message, out provider.Out) (provider.Reply, error) {
	r, err := c.Chat.Step(ctx, news, out)
	if err == nil {
		c.plan.allowed("")
	} else if plain.NotAllowed(err.Error()) {
		c.plan.allowed(err.Error())
	}
	return r, err
}

// allowed notes why the plan may not be used, or with nothing that it may.
func (p *Plan) allowed(why string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.refused.why, p.refused.at = why, time.Time{}
	if why != "" {
		p.refused.at = time.Now()
	}
}

// read is empty if there is nothing, or nothing that can be read: then signing in helps.
func read[T any](k *keys.Key) (t T) {
	text, _ := k.Get()
	json.Unmarshal([]byte(text), &t)
	return
}

func write(k *keys.Key, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return k.Set(string(b))
}

// token gives one that is good for the next request, and renews it if it runs out soon or is the
// one that was refused.
func (p *Plan) token(ctx context.Context, refused string) (string, error) {
	text, err := p.tokens.Get()
	if text == "" || err != nil {
		return "", err
	}
	var now tokens
	json.Unmarshal([]byte(text), &now)
	if !now.may() {
		return "", &provider.Error{Kind: provider.SignIn, Text: "You are signed in, but Swarm may not use your ChatGPT plan. Allow it in the settings, or use a key of OpenAI."}
	}
	left := time.Until(time.UnixMilli(now.Until))
	if now.Access != refused && left > early {
		return now.Access, nil
	}
	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1) // a stop of the agent does not wait for it
	go func() {
		text, err := p.tokens.Renew(ctx, text, p.renew)
		done <- result{text, err}
	}()
	var got result
	select {
	case got = <-done:
	case <-ctx.Done():
		return "", context.Cause(ctx)
	}
	var e *provider.Error
	switch {
	case errors.As(got.err, &e) && e.Kind == provider.Busy && now.Access != refused && left > 0:
		return now.Access, nil // it still works, and the next request tries again
	case got.err != nil:
		return "", got.err
	case got.text == "":
		return "", &provider.Error{Kind: provider.SignIn, Text: "Your sign-in with ChatGPT has ended. Sign in again in the settings."}
	}
	now = tokens{}
	json.Unmarshal([]byte(got.text), &now)
	return now.Access, nil
}
