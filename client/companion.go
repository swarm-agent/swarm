package client

import (
	"context"
	"net/url"

	"swarm/wire"
)

// Companion gives the companion, and how many work and wait for the person.
func (c *Client) Companion(ctx context.Context) (o wire.Now, err error) {
	err = c.call(ctx, "GET", "/companion", nil, &o)
	return
}

// WorkAgain has the companion of this Swarm work again, in place of the one on another computer.
func (c *Client) WorkAgain(ctx context.Context) (o wire.Now, err error) {
	err = c.call(ctx, "POST", "/companion/work_again", nil, &o)
	return
}

// GiveBack gives a thread that the person took over back to the companion.
func (c *Client) GiveBack(ctx context.Context, thread string) (s wire.Session, err error) {
	err = c.call(ctx, "POST", "/sessions/"+url.PathEscape(thread)+"/give_back", nil, &s)
	return
}

// AsCompanion does what the companion does itself, in its limits.
type AsCompanion struct{ C *Client }

func (a AsCompanion) Start(ctx context.Context, in wire.NewThread) (s wire.Session, err error) {
	err = a.C.call(ctx, "POST", "/companion/threads", in, &s)
	return
}

func (a AsCompanion) Write(ctx context.Context, thread, key, text string) (m wire.Message, err error) {
	err = a.C.call(ctx, "POST", "/companion/threads/"+url.PathEscape(thread)+"/messages", wire.NewMessage{Key: key, Text: text}, &m)
	return
}

func (a AsCompanion) Stop(ctx context.Context, thread string) (s wire.Session, err error) {
	err = a.C.call(ctx, "POST", "/companion/threads/"+url.PathEscape(thread)+"/stop", nil, &s)
	return
}

// Lead takes back a thread that the person took over, with the words by which they said so.
func (a AsCompanion) Lead(ctx context.Context, thread, words string) (s wire.Session, err error) {
	err = a.C.call(ctx, "POST", "/companion/threads/"+url.PathEscape(thread)+"/lead", wire.Words{Words: words}, &s)
	return
}
