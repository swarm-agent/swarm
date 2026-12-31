package client

import (
	"context"

	"swarm/wire"
)

// Look gives how the app looks, as Swarm keeps it.
func (c *Client) Look(ctx context.Context) (l wire.KeptLook, err error) {
	err = c.call(ctx, "GET", "/look", nil, &l)
	return
}

// SetLook replaces all of it, and gives it as it is kept.
func (c *Client) SetLook(ctx context.Context, in wire.Look) (l wire.Look, err error) {
	err = c.call(ctx, "PUT", "/look", in, &l)
	return
}
