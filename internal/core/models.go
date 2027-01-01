package core

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"swarm/internal/prices"
	"swarm/internal/provider"
	"swarm/wire"
)

// The person chooses two models: the setting "orchestrator" is for the companion and all threads, and "tasks" for all agents.
// Every session takes that of its setting before each step, so a choice counts at once for what is open or at work. A program can
// give one session its own model, which holds until the person chooses for all of its kind.

// companionModel is the setting with the model that the companion had for itself before there were two. It is empty once unite has
// looked at it.
const companionModel = "companion_model"

// model is what a session uses at its next step.
func (c *Core) model(ctx context.Context, s wire.Session) (wire.Agent, error) {
	switch {
	case s.Own:
		return wire.Agent{Model: s.Model, Effort: s.Effort}, nil
	case talks(s.Kind):
		return c.chatModel(ctx)
	}
	return c.agentModel(ctx, s.Chat)
}

func (c *Core) chatModel(ctx context.Context) (wire.Agent, error) {
	a, err := c.agent(ctx, "orchestrator")
	if err == nil && a.Model == "" {
		a, err = c.recommended(ctx, "orchestrator")
	}
	return a, err
}

// agentModel is for agents. While nobody chose one for them, but another than the recommended one for threads, they use that too.
func (c *Core) agentModel(ctx context.Context, chat string) (a wire.Agent, err error) {
	if a, err = c.agent(ctx, "tasks"); err != nil || a.Model != "" {
		return a, err
	}
	if a, err = c.agent(ctx, "orchestrator"); err != nil {
		return a, err
	}
	if chat != "" {
		if s, err := c.Session(ctx, chat); err != nil {
			return a, err
		} else if s.Own {
			a = wire.Agent{Model: s.Model, Effort: s.Effort}
		}
	}
	if a.Model == "" {
		return c.recommended(ctx, "tasks")
	}
	names := c.providers.Names(ctx, a.Model)
	for _, p := range c.providers.Status(ctx) {
		lead := p.Recommended["orchestrator"]
		if best, ok := p.Recommended["tasks"]; ok && a.Effort == lead.Effort && slices.Contains(names, lead.Model) {
			return best, nil
		}
	}
	return a, nil
}

// agent reads one of the settings that choose a model.
func (c *Core) agent(ctx context.Context, key string) (a wire.Agent, err error) {
	list, err := c.Settings(ctx)
	if err != nil {
		return a, err
	}
	for _, s := range list {
		if s.Key == key {
			if err := json.Unmarshal(s.Value, &a); err != nil {
				return a, refuse("the setting %q cannot be read: %v", key, err)
			}
		}
	}
	return a, nil
}

// ownModel is the model that a program gave it, or empty: then that of the setting counts.
func (s sessionRow) ownModel() string {
	if s.Own {
		return s.Model
	}
	return ""
}

// keepUp gives sessions the model of their next step. One that has a model keeps it while nobody knows another: its provider
// says what is wrong.
func (c *Core) keepUp(ctx context.Context, ids ...string) (err error) {
	ctx = context.WithoutCancel(ctx) // a stop is dealt with by the step
	err = c.unite(ctx)
	next := map[string]wire.Agent{}
	for _, id := range ids {
		s, no := c.session(ctx, id)
		if no != nil {
			err = errors.Join(err, no)
			continue
		}
		a, no := c.model(ctx, s.Session)
		if no != nil && s.Model == "" {
			err = errors.Join(err, no)
		}
		if no == nil && a != (wire.Agent{Model: s.Model, Effort: s.Effort}) {
			next[id] = a
		}
	}
	if len(next) == 0 {
		return err
	}
	return errors.Join(err, c.write(ctx, nil, func(t *Tx) error {
		for id, a := range next {
			if _, err := t.change(id, func(s *sessionRow) error {
				if s.Own { // since just now
					return nil
				}
				return s.takes(a, s.Model == a.Model)
			}); err != nil {
				return err
			}
		}
		return nil
	}))
}

func (s *sessionRow) takes(a wire.Agent, same bool) error {
	if !same && s.Rests > 0 { // it waited for the old one
		s.Rests, s.Error = 0, ""
	}
	s.Model, s.Effort = a.Model, a.Effort
	return nil
}

// goOver lets what works, and the companion, take the model that the person has just chosen. All others do it when they go on.
func (c *Core) goOver(ctx context.Context) error {
	ids, err := c.ids("select id from sessions where status='running' or kind='companion'")
	if err != nil {
		return err
	}
	c.keepUp(ctx, ids...) // what has no model says so at its next step
	c.nudge(ids...)       // it can wait for the model from before
	return nil
}

// chosen is the person's choice with this setting: nothing from before it counts any more.
func (t *Tx) chosen(key string) error {
	switch key {
	case "orchestrator":
		if _, err := t.exec("delete from settings where key=?", companionModel); err != nil {
			return err
		}
		t.set = append(t.set, wire.Setting{Key: companionModel, Value: json.RawMessage("{}")})
		return t.allTake("kind in ('chat','companion')")
	case "tasks":
		return t.allTake("kind not in ('chat','companion')")
	}
	return nil
}

// allTake ends what programs chose for single sessions.
func (t *Tx) allTake(which string) error {
	list, err := listed(t.conn, "own=1 and "+which)
	if err != nil {
		return err
	}
	for _, s := range list {
		if _, err := t.exec("update sessions set own=0 where id=?", s.ID); err != nil {
			return err
		}
		s.Own = false
		if err := t.event(wire.Event{Session: &s.Session}); err != nil {
			return err
		}
	}
	return nil
}

// agentsStay gives the setting for agents that has to be saved with one for threads, so that this changes nothing for them.
func (c *Core) agentsStay(ctx context.Context, s wire.Setting) (*wire.Setting, error) {
	var a wire.Agent
	if s.Key != "orchestrator" || json.Unmarshal(s.Value, &a) != nil || a.Model == "" {
		return nil, nil
	}
	if a, err := c.agent(ctx, "tasks"); err != nil || a.Model != "" {
		return nil, err
	}
	a, err := c.agentModel(ctx, "")
	if err != nil { // there is none yet
		return nil, nil
	}
	b, err := json.Marshal(a)
	return &wire.Setting{Key: "tasks", Value: b}, err
}

// checkModel is for a model that somebody chooses.
func (c *Core) checkModel(ctx context.Context, a wire.Agent) error {
	if err := c.providers.Check(a.Model); err != nil {
		return Refused{err}
	}
	if m, ok := c.providers.Model(ctx, a.Model); ok && a.Effort != "" && !slices.Contains(m.Efforts, a.Effort) {
		return refuse("%s does not know the effort %q; it has: %s", m.Name, a.Effort, orNone(m.Efforts))
	}
	name, _, _ := strings.Cut(a.Model, "/")
	if p := c.providers.One(ctx, name); !p.Ready {
		return refuse("%s cannot be used now: %s", p.Name, p.Problem)
	}
	return nil
}

func orNone(efforts []string) string {
	if len(efforts) == 0 {
		return "none to choose"
	}
	return strings.Join(efforts, ", ")
}

// SetModel gives one session a model of its own from its next step on, or without one takes that back. It is for programs: the
// person chooses for all of a kind.
func (c *Core) SetModel(ctx context.Context, id string, a wire.Agent) (s wire.Session, err error) {
	if a.Model != "" {
		if err := c.checkModel(ctx, a); err != nil {
			return s, err
		}
	}
	names := c.providers.Names(ctx, a.Model)
	if err = c.write(ctx, nil, func(t *Tx) error {
		_, err := t.change(id, func(s *sessionRow) error {
			if s.Own = a.Model != ""; !s.Own {
				return nil
			}
			return s.takes(a, slices.Contains(names, s.Model))
		})
		return err
	}); err != nil {
		return s, err
	}
	if a.Model == "" {
		c.keepUp(ctx, id) // if nobody knows one, it says so at its next step
	}
	c.nudge(id)
	return c.Session(ctx, id)
}

// unite is for who updates: the companion had another model than the threads. Both get the cheaper one, or that of the threads if
// nobody knows which one that is. It waits until the provider of the threads can be used, as its models have to be known.
func (c *Core) unite(ctx context.Context) error {
	c.mu.Lock()
	value := c.set[companionModel]
	c.mu.Unlock()
	var own wire.Agent
	if json.Unmarshal([]byte(value), &own); own.Model == "" {
		return nil
	}
	lead, err := c.chatModel(ctx)
	if err != nil {
		return nil // nothing can begin either, and that says why
	}
	if name, _, _ := strings.Cut(lead.Model, "/"); c.providers[name] == nil || !c.providers.One(ctx, name).Ready {
		return nil
	}
	set := []wire.Setting{{Key: companionModel, Value: json.RawMessage("{}")}}
	if c.cheaper(ctx, own, lead) {
		b, err := json.Marshal(own)
		if err != nil {
			return err
		}
		one := wire.Setting{Key: "orchestrator", Value: b}
		agents, err := c.agentsStay(ctx, one)
		if err != nil {
			return err
		}
		if set = append(set, one); agents != nil {
			set = append(set, *agents)
		}
	}
	return c.write(ctx, nil, func(t *Tx) error {
		for _, s := range set {
			if err := t.setting(s); err != nil {
				return err
			}
		}
		return nil
	})
}

// cheaper says whether a is known to cost less than b: by the list price of a usual step, or for the same model by how hard it
// thinks.
func (c *Core) cheaper(ctx context.Context, a, b wire.Agent) bool {
	x, ok := c.providers.Model(ctx, a.Model)
	y, too := c.providers.Model(ctx, b.Model)
	if !ok || !too {
		return false
	}
	if slices.Contains(c.providers.Names(ctx, x.ID), y.ID) {
		less, more := slices.Index(x.Efforts, a.Effort), slices.Index(x.Efforts, b.Effort)
		return less >= 0 && less < more
	}
	cost := func(m provider.Model) (int64, bool) {
		seller, model, _ := strings.Cut(m.Price, "/")
		return prices.Cost(seller, model, time.Now(), provider.Usage{Input: 100_000, CacheRead: 90_000, Output: 1_000})
	}
	less, ok := cost(x)
	more, too := cost(y)
	return ok && too && less < more
}
