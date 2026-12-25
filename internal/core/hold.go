package core

import (
	"context"
	"maps"
	"slices"
)

// Swarm restarts itself for a newer version only while no agent works. So the look at
// who works and the stop for who wants to begin are one: Hold. Whoever would begin from
// then on is saved as running, and begins when it is released, or in the next Swarm.
//
// An agent that waits for the plan or for the person's OK runs nothing, and a restart does not
// change what it waits for. It does not count as working, and goes on only past the hold.
//
// What is no agent and must not be cut off either, such as the check of a commit, says so
// with Busy.

// Working names the sessions that a restart would cut off, and what else is Busy.
func (c *Core) Working() (agents, others []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.working(), slices.Sorted(maps.Keys(c.busy))
}

// Busy begins something that is no agent and that a restart would cut off, once nothing is
// held. what says it in a few words.
func (c *Core) Busy(ctx context.Context, what string) (done func(), err error) {
	if err := c.pass(ctx, func() { c.busy[what]++ }); err != nil {
		return nil, err
	}
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.busy[what]--; c.busy[what] == 0 {
			delete(c.busy, what)
		}
	}, nil
}

func (c *Core) working() (ids []string) { // mu is held
	for id := range c.runs {
		if !c.quiet[id] || c.called[id] {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// Hold keeps every agent from beginning, if nothing works now, and says whether it does.
func (c *Core) Hold() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.held != nil || c.closing || len(c.working())+len(c.busy) > 0 {
		return false
	}
	c.held = make(chan struct{})
	return true
}

// Release lets those begin that were kept from it.
func (c *Core) Release() {
	c.mu.Lock()
	held, later := c.held, c.later
	c.held, c.later = nil, map[string]*Live{}
	c.mu.Unlock()
	if held == nil {
		return
	}
	close(held)
	for id, l := range later {
		c.start(id, l)
	}
}

// hush says that an agent only waits from now on.
func (c *Core) hush(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.quiet[id] = true
}

// stir ends that. It returns once the agent may go on, or with the reason why it has to end.
func (c *Core) stir(ctx context.Context, id string) error {
	err := c.pass(ctx, func() {
		delete(c.quiet, id)
		delete(c.called, id)
	})
	if err != nil {
		<-ctx.Done() // Close ends every agent, and says why
	}
	return context.Cause(ctx)
}

// call is for who is about to end the wait of an agent: from then on it counts as working,
// so that nothing comes between the answer and what it allows.
func (c *Core) call(ctx context.Context, ids ...string) error {
	return c.pass(ctx, func() {
		for _, id := range ids {
			c.called[id] = true
		}
	})
}

// uncall takes that back for those that got no answer.
func (c *Core) uncall(ids ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, id := range ids {
		delete(c.called, id)
	}
}

// pass does something in a moment in which nothing is held.
func (c *Core) pass(ctx context.Context, do func()) error {
	for {
		c.mu.Lock()
		held := c.held
		if held == nil {
			do()
		}
		c.mu.Unlock()
		if held == nil {
			return nil
		}
		select {
		case <-held:
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-c.closed:
			return ErrClosed
		}
	}
}
