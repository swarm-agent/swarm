package client

import (
	"context"

	"swarm/wire"
)

// Designs gives the character that the companion wears and those before it.
func (c *Client) Designs(ctx context.Context) (d wire.Designs, err error) {
	err = c.call(ctx, "GET", "/designs", nil, &d)
	return
}

func (c *Client) Wear(ctx context.Context, in wire.Wear) (d wire.Design, err error) {
	err = c.call(ctx, "POST", "/designs", in, &d)
	return
}
