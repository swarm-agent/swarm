package core

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"swarm/internal/prices"
	"swarm/internal/provider"
	"swarm/wire"
)

// The person chooses two models: the setting "orchestrator" is for the companion and all threads, and "tasks" for all agents.
// Every session takes that of its setting before each step, so a choice counts at once for what is open or at work. A program can
// give one session its own model, and the companion the agents of one thread, if the person asks it to. Both hold until the person
// chooses for all of that kind.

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

// agentModel is for the agents of a chat, which can have one for them alone. While nobody chose one for them, but another than the recommended one for threads, they use that too.
func (c *Core) agentModel(ctx context.Context, chat string) (a wire.Agent, err error) {
	var its wire.Session
	if chat != "" {
		if its, err = c.Session(ctx, chat); err != nil {
			return a, err
		} else if its.Agents != nil {
			return *its.Agents, nil
		}
	}
	if a, err = c.agent(ctx, "tasks"); err != nil || a.Model != "" {
		return a, err
	}
	if a, err = c.agent(ctx, "orchestrator"); err != nil {
		return a, err
	}
	if its.Own {
		a = wire.Agent{Model: its.Model, Effort: its.Effort}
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
		return errors.Join(t.allTake("kind not in ('chat','companion')"), t.noJobs())
	}
	return nil
}

// allTake ends what programs chose for single sessions.
func (t *Tx) allTake(which string, args ...any) error {
	list, err := listed(t.conn, "own=1 and "+which, args...)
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

// noJobs ends what the agents of single threads had for themselves.
func (t *Tx) noJobs() error {
	list, err := listed(t.conn, "agents<>''")
	if err != nil {
		return err
	}
	for _, s := range list {
		if _, err := t.exec("update sessions set agents='' where id=?", s.ID); err != nil {
			return err
		}
		s.Agents = nil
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

// AgentModel is what the agents of a thread use at their next step, or without one those of all threads that have none of their own.
func (c *Core) AgentModel(ctx context.Context, thread string) (wire.Agent, error) {
	return c.agentModel(ctx, thread)
}

// ThreadModel is that of the companion and all threads.
func (c *Core) ThreadModel(ctx context.Context) (wire.Agent, error) { return c.chatModel(ctx) }

// Jobs are the threads whose agents have a model for them alone.
func (c *Core) Jobs(ctx context.Context) (jobs []wire.Session, err error) {
	list, err := listed(c.r, "agents<>''")
	for _, s := range list {
		jobs = append(jobs, s.Session)
	}
	return jobs, err
}

// SetAgents gives the agents of one thread a model for them alone, also those that are there, or without one has them go with all
// others again. Whoever calls it has seen that the person wants it.
func (c *Core) SetAgents(ctx context.Context, thread string, a wire.Agent) (wire.Session, error) {
	if a.Model != "" {
		if err := c.checkModel(ctx, a); err != nil {
			return wire.Session{}, err
		}
	}
	if err := c.write(ctx, nil, func(t *Tx) error {
		if _, err := t.thread(thread); err != nil {
			return err
		}
		if _, err := t.change(thread, func(s *sessionRow) error {
			if s.Agents = nil; a.Model != "" {
				s.Agents = &a
			}
			return nil
		}); err != nil {
			return err
		}
		return t.allTake("kind='task' and chat=?", thread)
	}); err != nil {
		return wire.Session{}, err
	}
	ids, err := c.texts("select id from sessions where status='running' and kind='task' and chat=?", thread)
	if err != nil {
		return wire.Session{}, err
	}
	c.keepUp(ctx, ids...) // as in goOver
	c.nudge(ids...)
	return c.Session(ctx, thread)
}

// Named is a model with the provider that has it.
type Named struct {
	provider.Model
	Of string // the name of the provider
}

// Ready gives the models of all providers that are ready, as the person can choose them.
func (c *Core) Ready(ctx context.Context) (list []Named) {
	all := c.providers.Status(ctx)
	for _, key := range slices.Sorted(maps.Keys(all)) {
		if p := all[key]; p.Ready && !p.VoiceOnly {
			for _, m := range p.Models {
				list = append(list, Named{m, p.Name})
			}
		}
	}
	return
}

// Fits gives the models that a person can mean with this: the one with that ID, or of each provider the one that is called just so,
// else all with these words. A version counts as it stands, so 5 is not 5.6.
func Fits(list []Named, name string) (fit []Named) {
	want := nameWords(name)
	if len(want) == 0 {
		return nil
	}
	exact := map[string]bool{}
	for _, m := range list {
		if id := strings.TrimSpace(name); strings.EqualFold(m.ID, id) || slices.Contains(m.Also, id) {
			return []Named{m}
		}
		exact[m.Of] = exact[m.Of] || m.called(want)
	}
	for _, m := range list {
		has := nameWords(m.Of + " " + m.Name)
		for _, w := range nameWords(m.ID) {
			if strings.ContainsFunc(w, unicode.IsLetter) { // 5 and 6 of claude-opus-5-6 are no versions
				has = append(has, w)
			}
		}
		misses := func(w string) bool { return !slices.Contains(has, w) }
		if exact[m.Of] && m.called(want) || !exact[m.Of] && !slices.ContainsFunc(want, misses) {
			fit = append(fit, m)
		}
	}
	return
}

// called says whether that is all of its name, with its maker in front or without, as in "Anthropic: Claude Opus 5.6".
func (m Named) called(words []string) bool {
	_, short, _ := strings.Cut(m.Name, ": ")
	return slices.Equal(nameWords(m.Name), words) || slices.Equal(nameWords(short), words)
}

func nameWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '.' })
}

// Effort is how hard a model thinks if nobody says it, for who has now: as before if that can stay, else as is recommended. The app
// does the same in choose_model in app/src/state.rs.
func (c *Core) Effort(ctx context.Context, m provider.Model, now wire.Agent) string {
	names := c.providers.Names(ctx, m.ID)
	name, _, _ := strings.Cut(m.ID, "/")
	best := c.providers.One(ctx, name).Recommended["tasks"]
	switch {
	case slices.Contains(names, now.Model):
		return now.Effort
	case slices.Contains(names, best.Model):
		return best.Effort
	case slices.Contains(m.Efforts, now.Effort):
		return now.Effort
	case slices.Contains(m.Efforts, "medium"):
		return "medium"
	}
	return ""
}

// ModelName is how a person reads a model with how hard it thinks.
func (c *Core) ModelName(ctx context.Context, a wire.Agent) string {
	name, _, _ := strings.Cut(a.Model, "/")
	m, ok := c.providers.Model(ctx, a.Model)
	s := a.Model
	if ok {
		s = m.Name + " of " + c.providers.One(ctx, name).Name
	}
	if a.Effort != "" {
		s += ", thinking " + a.Effort
	}
	return s
}

// Dearer says whether a model costs more than another by the list price, or that nobody can know it.
func (c *Core) Dearer(ctx context.Context, from, to wire.Agent) string {
	x, ok := c.providers.Model(ctx, from.Model)
	y, too := c.providers.Model(ctx, to.Model)
	if ok && too && slices.Contains(c.providers.Names(ctx, x.ID), y.ID) {
		switch {
		case c.cheaper(ctx, from, to):
			return "It is the same model but thinks harder, which takes more tokens, so it costs more."
		case from.Effort == to.Effort || c.cheaper(ctx, to, from):
			return "It does not cost more."
		}
		return "The price for each token stays the same. Whether it thinks harder than before, and so costs more, is not known."
	}
	before, ok := usual(x)
	after, too := usual(y)
	switch {
	case !too:
		return "Its list price is not known, so it can cost more."
	case !ok:
		return "The list price of the one before is not known, so nobody can say whether the new one costs more."
	case after <= before:
		return "By the list price it does not cost more."
	case before == 0:
		return "By the list price it costs more: the one before is free."
	case after*10 < before*11:
		return "By the list price it costs a little more."
	}
	times := strconv.FormatFloat(float64(after)/float64(before), 'f', 1, 64)
	return "By the list price it costs more: about " + strings.TrimSuffix(times, ".0") + " times as much for the same text."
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
	less, ok := usual(x)
	more, too := usual(y)
	return ok && too && less < more
}

// usual is the list price of a usual step.
func usual(m provider.Model) (int64, bool) {
	seller, model, _ := strings.Cut(m.Price, "/")
	return prices.Cost(seller, model, time.Now(), provider.Usage{Input: 100_000, CacheRead: 90_000, Output: 1_000})
}
