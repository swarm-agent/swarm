package client

import (
	"context"

	"swarm/wire"
)

// Servers are the other computers that Swarm holds a connection to.
func (c *Client) Servers(ctx context.Context) ([]wire.Server, error) {
	var out wire.Servers
	err := c.call(ctx, "GET", "/computers", nil, &out)
	return out.Computers, err
}

func (c *Client) AddServer(ctx context.Context, address string) (s wire.Server, err error) {
	err = c.call(ctx, "POST", "/computers", wire.NewServer{Address: address}, &s)
	return
}

func (c *Client) RemoveServer(ctx context.Context, id string) error {
	return c.call(ctx, "DELETE", "/computers/"+id, nil, nil)
}
