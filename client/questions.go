package client

import (
	"context"
	"net/url"

	"swarm/wire"
)

// Questions gives all open questions, the first one first, and then those that ended last, with the event number to follow from.
func (c *Client) Questions(ctx context.Context) ([]wire.Question, int64, error) {
	var out struct {
		Seq       int64
		Questions []wire.Question
	}
	err := c.call(ctx, "GET", "/questions", nil, &out)
	return out.Questions, out.Seq, err
}

func (c *Client) Ask(ctx context.Context, in wire.NewQuestion) (q wire.Question, err error) {
	err = c.call(ctx, "POST", "/questions", in, &q)
	return
}

// AnswerQuestion is the person's answer.
func (c *Client) AnswerQuestion(ctx context.Context, id string, in wire.NewAnswer) (q wire.Question, err error) {
	err = c.call(ctx, "POST", "/questions/"+url.PathEscape(id)+"/answer", in, &q)
	return
}

func (c *Client) PassQuestion(ctx context.Context, id, from string) (q wire.Question, err error) {
	err = c.call(ctx, "POST", "/questions/"+url.PathEscape(id)+"/pass", wire.From{From: from}, &q)
	return
}

// WithdrawQuestion takes a question back for the one who asked. Without from the person puts an offer away.
func (c *Client) WithdrawQuestion(ctx context.Context, id string, in wire.From) (q wire.Question, err error) {
	err = c.call(ctx, "POST", "/questions/"+url.PathEscape(id)+"/withdraw", in, &q)
	return
}
