package core

import (
	"log"

	"swarm/internal/provider"
	"swarm/wire"
)

// An agent that only waits for its commands stops waiting when somebody writes to it: the person, its
// Orchestrator, or whoever answers its question. The message itself is saved for its next step like
// any other, so nothing here has to outlive Swarm. What Swarm itself notes for an agent can wait.

// unread gives a channel that is closed as soon as a session has a message that it reads in its next
// step. Only the session itself asks for it, while it deals with the calls of a step.
func (c *Core) unread(id string) (came <-chan struct{}, done func()) {
	news := make(chan struct{})
	c.mu.Lock()
	c.waiting[id] = news
	c.mu.Unlock()
	// After that, or one that comes in between would be missed.
	var some bool
	if err := c.r.QueryRow(`select exists(select 1 from messages m join sessions s on s.id=m.session
		where s.id=? and m.step>s.steps and m.role in ('user','companion'))`, id).Scan(&some); err != nil {
		log.Printf("session %s: look for messages: %v", id, err)
	}
	if some {
		c.came(id)
	}
	return news, func() {
		c.mu.Lock()
		delete(c.waiting, id)
		c.mu.Unlock()
	}
}

func (c *Core) came(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if news := c.waiting[id]; news != nil {
		close(news)
		delete(c.waiting, id)
	}
}

// interrupt tells agents that wait of the messages among what was just saved.
func (c *Core) interrupt(evs []wire.Event) {
	for _, e := range evs {
		if m := e.Message; m != nil && (m.Role == string(provider.User) || m.Role == wire.Companion) {
			c.came(m.Session)
		}
	}
}
