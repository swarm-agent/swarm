package core

import (
	"context"
	"log"

	"swarm/wire"
)

// Seq is the number of the newest event.
func (c *Core) Seq() int64 {
	c.hub.mu.Lock()
	defer c.hub.mu.Unlock()
	return c.hub.head
}

// TellMCP tells clients each time that an MCP server changed, see package mcp. The event does not say what, as events
// are kept in the database and a server can say anything.
func (c *Core) TellMCP(ctx context.Context, changed <-chan struct{}) {
	for {
		select {
		case <-changed:
		case <-ctx.Done():
			return
		}
		if err := c.write(ctx, nil, func(t *Tx) error { return t.event(wire.Event{MCP: true}) }); err != nil && ctx.Err() == nil && err != ErrClosed {
			log.Printf("tell that an MCP server changed: %v", err)
		}
	}
}
