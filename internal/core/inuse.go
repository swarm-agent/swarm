package core

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"

	"swarm/internal/provider"
	"swarm/wire"
)

// One provider is in use: its models are recommended for new work and for the checks of
// commands. Swarm finds it once and keeps it in the setting "provider". From then on only the
// person changes it, also when it has trouble or is removed.

const howToChoose = "choose another one with \"Use this one\" in the settings of the app, under Providers"

// inUse is the name of that provider, or empty if there is none yet. Then the one of the newest
// thread is taken, or without any work the only one that is ready.
func (c *Core) inUse(ctx context.Context) (name string, err error) {
	list, err := c.Settings(ctx)
	if err != nil {
		return "", err
	}
	for _, s := range list {
		if s.Key == wire.InUse {
			return name, json.Unmarshal(s.Value, &name)
		}
	}
	if name, err = c.firstUsed(ctx); err != nil || name == "" || ctx.Err() != nil { // a check that was cut off says nothing
		return "", err
	}
	value, err := json.Marshal(name)
	if err != nil {
		return "", err
	}
	err = c.write(context.WithoutCancel(ctx), nil, func(t *Tx) error {
		var old string
		if err := t.row("select coalesce((select value from settings where key=?),'')", wire.InUse).Scan(&old); err != nil {
			return err
		}
		if old != "" { // somebody was faster
			return json.Unmarshal([]byte(old), &name)
		}
		return t.setting(wire.Setting{Key: wire.InUse, Value: value})
	})
	return name, err
}

func (c *Core) firstUsed(ctx context.Context) (string, error) {
	rows, err := c.r.QueryContext(ctx, `select p from (select substr(model,1,instr(model,'/')-1) p, kind='chat' chat, created from sessions where kind<>'companion')
		group by p order by max(chat*created) desc, max(created) desc`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return "", err
		}
		if c.providers[name] != nil && len(c.providers.One(ctx, name).Recommended) > 0 {
			return name, nil
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	only := ""
	for name, p := range c.providers.Status(ctx) {
		if p.Ready && len(p.Recommended) > 0 {
			if only != "" {
				return "", nil // the person has to say which
			}
			only = name
		}
	}
	return only, nil
}

// settle finds the provider in use if there is none yet, before and after one is connected.
func (c *Core) settle(ctx context.Context) {
	if _, err := c.inUse(ctx); err != nil && ctx.Err() == nil {
		log.Printf("find the provider in use: %v", err)
	}
	if err := c.unite(ctx); err != nil && ctx.Err() == nil {
		log.Printf("give the companion and threads one model: %v", err)
	}
	for _, what := range []string{wire.Hear, wire.Speak} {
		if _, err := c.voiceSetting(ctx, what); err != nil && ctx.Err() == nil {
			log.Printf("find who can %s: %v", what, err)
		}
	}
}

// recommended is the model that the provider in use recommends, for when the person chose
// none. If that one cannot work now, this says why and takes no other.
func (c *Core) recommended(ctx context.Context, what string) (a wire.Agent, err error) {
	name, err := c.inUse(ctx)
	if err != nil {
		return a, err
	}
	if name == "" {
		why := "no provider is connected"
		for _, p := range c.providers.Status(ctx) {
			if p.Ready && len(p.Recommended) > 0 {
				return a, refuse("several providers are ready, and none is in use yet: %s", howToChoose)
			}
			if p.Problem != "" && !p.VoiceOnly && (p.Connected || p.Connect == wire.Program) { // the others are only not used
				why = p.Problem
			}
		}
		return a, refuse("no model is chosen, and none can be recommended: %s", why)
	}
	if c.providers[name] == nil {
		return a, refuse("the provider in use, %q, is not part of this Swarm: %s", name, howToChoose)
	}
	p := c.providers.One(ctx, name)
	if !p.Ready {
		return a, refuse("%s is in use and cannot work now: %s. Put that right, or %s", p.Name, strings.TrimSuffix(p.Problem, "."), howToChoose)
	}
	a, ok := p.Recommended[what]
	if !ok {
		return a, refuse("%s is in use, and your account there does not have the recommended model: choose one in the settings of the app, under Models", p.Name)
	}
	return a, nil
}

// checkUse refuses a provider that new work could not begin with.
func checkUse(p provider.Status) error {
	if p.VoiceOnly {
		return refuse("%s has no models for agents, only for hearing and speaking", p.Name)
	}
	if !p.Ready {
		return refuse("%s cannot be used now: %s", p.Name, p.Problem)
	}
	if len(p.Recommended) == 0 {
		return refuse("%s recommends no model, so choose one of its models instead", p.Name)
	}
	return nil
}

// use is the person's choice. The models that were chosen before were for another provider.
func (t *Tx) use(s wire.Setting) error {
	for _, key := range []string{"orchestrator", "tasks", "checks", companionModel} {
		var there bool
		if err := t.row("select exists(select 1 from settings where key=?)", key).Scan(&there); err != nil {
			return err
		}
		if there {
			if err := t.setting(wire.Setting{Key: key, Value: json.RawMessage("{}")}); err != nil {
				return err
			}
		}
	}
	return errors.Join(t.allTake("true"), t.noJobs(), t.setting(s))
}
