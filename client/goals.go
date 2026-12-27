package client

import (
	"context"
	"net/url"

	"swarm/wire"
)

// Goals gives all open goals and then those that were done last, with the event number to follow from.
func (c *Client) Goals(ctx context.Context) ([]wire.Goal, int64, error) {
	var out struct {
		Seq   int64
		Goals []wire.Goal
	}
	err := c.call(ctx, "GET", "/goals", nil, &out)
	return out.Goals, out.Seq, err
}

func (c *Client) AddGoal(ctx context.Context, in wire.NewGoal) (g wire.Goal, err error) {
	err = c.call(ctx, "POST", "/goals", in, &g)
	return
}

func (c *Client) ChangeGoal(ctx context.Context, id string, in wire.GoalChange) (g wire.Goal, err error) {
	err = c.call(ctx, "PATCH", "/goals/"+url.PathEscape(id), in, &g)
	return
}
