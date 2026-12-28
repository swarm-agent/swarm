package core

import (
	"context"
	"time"
)

// Swarm restarts itself for a newer version while agents work. From Hold on no step of a model and
// no command begins, and what runs has a moment to end. Close then cuts off the rest. Whoever would
// begin meanwhile is saved as running, and begins in the next Swarm. That one is held too until it is
// trusted, and Release lets everybody begin.
//
// Where each agent goes on is in answer and cutShort in workshop.go.

// Hold keeps everything from beginning, and returns when nothing runs any more, or after the time most.
func (c *Core) Hold(most time.Duration) {
	c.mu.Lock()
	if c.held == nil {
		c.held = make(chan struct{})
	}
	c.mu.Unlock()
	c.workshop.Pause()
	for end := time.Now().Add(most); time.Now().Before(end) && !c.isClosing(); time.Sleep(20 * time.Millisecond) {
		if !c.working() && c.workshop.Quiet() {
			return
		}
	}
}

// working says whether an agent does more than wait.
func (c *Core) working() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id := range c.runs {
		if !c.quiet[id] {
			return true
		}
	}
	return false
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
	if c.May(ctx) != nil {
		<-ctx.Done() // Close ends every agent, and says why
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.quiet, id)
	return context.Cause(ctx)
}

// gate is where an agent stands before each thing that it begins.
func (c *Core) gate(ctx context.Context, id string) error {
	c.hush(id)
	return c.stir(ctx, id)
}

// May returns once nothing is held, or with the reason why that will not be.
func (c *Core) May(ctx context.Context) error {
	c.mu.Lock()
	held := c.held
	c.mu.Unlock()
	if held == nil {
		return nil
	}
	select {
	case <-held:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-c.closed:
		return ErrClosed
	}
}
