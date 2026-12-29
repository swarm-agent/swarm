package client

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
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

// RunCommand says that this terminal runs a command for the one who asked. It calls begun when it may begin, and keeps the
// connection until Swarm ends it: then call it again with the same key.
func (c *Client) RunCommand(ctx context.Context, id, key string, begun func(wire.Question)) error {
	in, err := json.Marshal(map[string]string{"key": key})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://swarm/v1/questions/"+url.PathEscape(id)+"/run", bytes.NewReader(in))
	if err != nil {
		return err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	d := json.NewDecoder(res.Body)
	if res.StatusCode != 200 {
		var e struct{ Error string }
		d.Decode(&e)
		return &Refused{res.StatusCode, e.Error}
	}
	var q wire.Question
	if err := d.Decode(&q); err != nil {
		return err
	}
	begun(q)
	_, err = io.Copy(io.Discard, res.Body)
	return err
}

// Ran says how that command ended.
func (c *Client) Ran(ctx context.Context, id string, in wire.Ran) (q wire.Question, err error) {
	err = c.call(ctx, "POST", "/questions/"+url.PathEscape(id)+"/ran", in, &q)
	return
}
