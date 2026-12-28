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

func (a Afar) Arrange(ctx context.Context, in wire.AfarArrange) ([]wire.Arranged, error) {
	var out struct{ Threads []wire.Arranged }
	err := a.C.call(ctx, "POST", "/afar/threads/arrange", in, &out)
	return out.Threads, err
}

func (a Afar) AddGoal(ctx context.Context, in wire.AfarGoal) (g wire.Goal, err error) {
	err = a.C.call(ctx, "POST", "/afar/goals", in, &g)
	return
}

func (a Afar) ChangeGoal(ctx context.Context, id string, in wire.AfarGoalChange) (g wire.Goal, err error) {
	err = a.C.call(ctx, "POST", "/afar/goals/"+url.PathEscape(id), in, &g)
	return
}

func (a Afar) Join(ctx context.Context, in wire.Join) (out wire.Joined, err error) {
	err = a.C.call(ctx, "POST", "/afar/join", in, &out)
	return
}

func (a Afar) News(ctx context.Context, in wire.NewsAsked) (out wire.AfarNews, err error) {
	err = a.C.call(ctx, "POST", "/afar/news", in, &out)
	return
}

func (a Afar) Leave(ctx context.Context, in wire.NewsAsked) error {
	return a.C.call(ctx, "POST", "/afar/leave", in, nil)
}

func (a Afar) Answer(ctx context.Context, question string, in wire.AfarAnswer) (q wire.Question, err error) {
	err = a.C.call(ctx, "POST", "/afar/questions/"+url.PathEscape(question)+"/answer", in, &q)
	return
}

func (a Afar) Pass(ctx context.Context, question string, in wire.Afar) (q wire.Question, err error) {
	err = a.C.call(ctx, "POST", "/afar/questions/"+url.PathEscape(question)+"/pass", in, &q)
	return
}
