package client

import (
	"context"
	"net/url"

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

// Draws draws for the companion until the connection ends. f gets each design that this client is asked for.
func (c *Client) Draws(ctx context.Context, f func(text string) wire.Drawn) error {
	return c.follow(ctx, -1, url.Values{"text": {"none"}, "draws": {"true"}}, func(fr wire.Frame, _ int64) error {
		if fr.Draw == nil {
			return nil
		}
		return c.Drawn(ctx, fr.Draw.ID, f(fr.Draw.Text))
	})
}

// Drawn answers a drawing that this client was asked for.
func (c *Client) Drawn(ctx context.Context, id string, in wire.Drawn) error {
	return c.call(ctx, "POST", "/drawings/"+url.PathEscape(id), in, nil)
}
