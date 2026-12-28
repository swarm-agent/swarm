package client

import (
	"context"
	"net/url"

	"swarm/wire"
)

// Afar does what the companion of another computer does here, in its limits.
type Afar struct{ C *Client }

func (a Afar) Start(ctx context.Context, in wire.AfarThread) (s wire.Session, err error) {
	err = a.C.call(ctx, "POST", "/afar/threads", in, &s)
	return
}

func (a Afar) Write(ctx context.Context, thread string, in wire.AfarMessage) (m wire.Message, err error) {
	err = a.C.call(ctx, "POST", "/afar/threads/"+url.PathEscape(thread)+"/messages", in, &m)
	return
}

func (a Afar) Stop(ctx context.Context, thread string, in wire.Afar) (s wire.Session, err error) {
	err = a.C.call(ctx, "POST", "/afar/threads/"+url.PathEscape(thread)+"/stop", in, &s)
	return
}

func (a Afar) Lead(ctx context.Context, thread string, in wire.Afar) (s wire.Session, err error) {
	err = a.C.call(ctx, "POST", "/afar/threads/"+url.PathEscape(thread)+"/lead", in, &s)
	return
}
