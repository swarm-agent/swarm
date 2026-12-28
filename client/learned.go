package client

import (
	"context"
	"net/url"

	"swarm/wire"
)

// Learned gives what the companion learned about the person by itself, with the event number to follow from.
func (c *Client) Learned(ctx context.Context) (l wire.Learned, err error) {
	err = c.call(ctx, "GET", "/learned", nil, &l)
	return
}

func (c *Client) CorrectLearned(ctx context.Context, id, text string) (i wire.LearnedItem, err error) {
	err = c.call(ctx, "PATCH", "/learned/"+url.PathEscape(id), wire.LearnedChange{Text: text}, &i)
	return
}

func (c *Client) ForgetLearned(ctx context.Context, id string) error {
	return c.call(ctx, "DELETE", "/learned/"+url.PathEscape(id), nil, nil)
}

func (a Afar) Said(ctx context.Context, in wire.SaidAsked) (s wire.Said, err error) {
	err = a.C.call(ctx, "POST", "/afar/said", in, &s)
	return
}
