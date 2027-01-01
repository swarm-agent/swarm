package plain

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"swarm/internal/keys"
	"swarm/internal/prices"
	"swarm/internal/provider"
	"swarm/wire"
)

const (
	checkTime     = 8 * time.Second
	recheckReady  = 5 * time.Minute
	recheckRefuse = time.Minute
	recheckBusy   = 5 * time.Second
)

// Keyed is the part of a provider that is about its key: Status and SetKey.
type Keyed struct {
	Service
	Key     *keys.Key
	Seller  string // in the price list
	About   string // see wire.Provider
	KeyPage string
	// Check asks the service something that is free, to see if the key works. It gives a status with
	// only the Models, and if there are any the Hears, Speaks and Voices that this key can use. Its Problem is
	// what a good key cannot do, such as for want of a right.
	Check func(ctx context.Context, s *Service) (provider.Status, error)
	// VoiceOnly is for a service without models for agents.
	VoiceOnly bool

	mu      sync.Mutex
	status  provider.Status
	of      string // the key that status is about
	checked time.Time
	keep    time.Duration
}

// NewKeyed makes one. base is the address of the service.
func NewKeyed(k *Keyed) *Keyed {
	k.Secret = func(context.Context) (string, error) { return k.Key.Get() }
	return k
}

func (k *Keyed) Status(ctx context.Context) provider.Status {
	k.mu.Lock()
	defer k.mu.Unlock()
	key, err := k.Key.Get()
	if err != nil {
		return k.about(provider.Status{Problem: "The key cannot be read: " + err.Error()})
	}
	if key == "" {
		k.of = ""
		return k.about(provider.Status{Problem: "There is no key for " + k.Name + " yet"})
	}
	if key == k.of && time.Since(k.checked) < k.keep {
		return k.status
	}
	can, err := k.try(ctx, key)
	var e *provider.Error
	if ctx.Err() != nil || k.of == key && k.status.Ready && errors.As(err, &e) && e.Kind == provider.Busy {
		if k.of == key {
			return k.status // that says nothing about the key; an agent hears of trouble by itself
		}
		return k.about(provider.Status{Problem: "the check was cut off", Connected: true})
	}
	k.note(key, can, err)
	return k.status
}

func (k *Keyed) try(ctx context.Context, key string) (provider.Status, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, checkTime, &provider.Error{Kind: provider.Busy, Text: k.Name + " did not answer in time"})
	defer cancel()
	s := k.Service
	s.Secret = func(context.Context) (string, error) { return key, nil }
	return k.Check(ctx, &s)
}

func (k *Keyed) note(key string, can provider.Status, err error) {
	k.of, k.checked, k.keep = key, time.Now(), recheckReady
	k.status = provider.Status{Connected: true, Ready: err == nil, Models: can.Models, Hears: can.Hears, Speaks: can.Speaks, Voices: can.Voices, Problem: can.Problem}
	if err != nil {
		k.status.Problem, k.keep = err.Error(), recheckBusy
		var e *provider.Error
		if errors.As(err, &e) && e.Kind == provider.SignIn {
			k.keep = recheckRefuse
		}
	}
	k.status = k.about(k.status)
}

// Change puts something into the status that the provider itself has just changed at the service. If f gives false, nobody
// knows how it is there now, and the next Status asks.
func (k *Keyed) Change(f func(s *provider.Status) bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !f(&k.status) {
		k.checked = time.Time{}
	}
}

func (k *Keyed) about(s provider.Status) provider.Status {
	s.Name, s.About, s.KeyPage, s.Connect, s.VoiceOnly = k.Name, k.About, k.KeyPage, wire.Key, k.VoiceOnly
	s.Recommended = maps.Clone(prices.List()[k.Seller].Recommended)
	if s.Ready { // an account can have fewer models
		maps.DeleteFunc(s.Recommended, func(_ string, a wire.Agent) bool {
			return !slices.ContainsFunc(s.Models, func(m provider.Model) bool { return m.ID == a.Model })
		})
	}
	if !s.Ready {
		s.Fix = &wire.Fix{Do: wire.Key, Label: "Paste a key", Link: k.KeyPage}
	}
	return s
}

// SetKey keeps a key that the service takes. It is also kept if the service cannot be
// reached now: the status says so until it can.
func (k *Keyed) SetKey(ctx context.Context, key string) error {
	key = strings.TrimSpace(key)
	if len(key) > 4096 || strings.ContainsFunc(key, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return errors.New("this is not a key: it has spaces or other signs that no key has")
	}
	if key == "" {
		return k.Key.Set("")
	}
	can, err := k.try(ctx, key)
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	var e *provider.Error
	if err != nil && !(errors.As(err, &e) && (e.Kind == provider.Busy || e.Kind == provider.Limit)) {
		if NotAccepted(err.Error()) { // whoever reads this has just typed it
			return &provider.Error{Kind: provider.SignIn, Text: k.Name + notAccepted + ". Check the key and paste it again."}
		}
		return err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.Key.Set(key); err != nil {
		return err
	}
	k.note(key, can, err)
	return nil
}

// Models has those of a seller in the price list, the recommended ones first. more says which
// efforts one knows, and whether it is to be there at all.
func Models(seller string, more func(id string) (efforts []string, ok bool)) (list []provider.Model) {
	all := prices.List()[seller]
	for id, m := range all.Models {
		if efforts, ok := more(id); ok {
			list = append(list, provider.Model{ID: id, Name: m.Name, Efforts: efforts, Context: m.Context, Price: seller + "/" + id, Pictures: Pictures(seller, id), Takes: Takes(seller, id)})
		}
	}
	rank := func(m provider.Model) string {
		for i, what := range []string{"orchestrator", "tasks"} {
			if all.Recommended[what].Model == m.ID {
				return string(rune('0' + i))
			}
		}
		return "9" + strings.ToLower(m.Name) + m.ID
	}
	slices.SortFunc(list, func(a, b provider.Model) int { return strings.Compare(rank(a), rank(b)) })
	return list
}
