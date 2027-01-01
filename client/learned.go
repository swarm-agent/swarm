package client

import (
	"context"
	"net/url"
	"strconv"

	"swarm/wire"
)

// Learned gives what the companion learned about the person by itself, with the event number to follow from.
func (c *Client) Learned(ctx context.Context) (l wire.Learned, err error) {
	err = c.call(ctx, "GET", "/learned", nil, &l)
	return
}

// Did looks up what the person did, between two times in milliseconds or 0.
func (c *Client) Did(ctx context.Context, words string, from, to int64) (d wire.Did, err error) {
	q := url.Values{"text": {words}, "from": {strconv.FormatInt(from, 10)}, "to": {strconv.FormatInt(to, 10)}}
	err = c.call(ctx, "GET", "/learned/did?"+q.Encode(), nil, &d)
	return
}

// Kept looks up what the companion keeps of its own work, like Did.
func (c *Client) Kept(ctx context.Context, words string, from, to int64) (d wire.Did, err error) {
	q := url.Values{"text": {words}, "from": {strconv.FormatInt(from, 10)}, "to": {strconv.FormatInt(to, 10)}}
	err = c.call(ctx, "GET", "/learned/kept?"+q.Encode(), nil, &d)
	return
}

func (c *Client) CorrectLearned(ctx context.Context, id, text string) (i wire.LearnedItem, err error) {
	err = c.call(ctx, "PATCH", "/learned/"+url.PathEscape(id), wire.LearnedChange{Text: text}, &i)
	return
}

func (c *Client) ForgetLearned(ctx context.Context, id string) (f wire.Forgotten, err error) {
	err = c.call(ctx, "DELETE", "/learned/"+url.PathEscape(id), nil, &f)
	return
}

func (a Afar) Said(ctx context.Context, in wire.SaidAsked) (s wire.Said, err error) {
	err = a.C.call(ctx, "POST", "/afar/said", in, &s)
	return
}
