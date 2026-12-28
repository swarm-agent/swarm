package api

import (
	"context"
	"net/http"

	"swarm/internal/core"
	"swarm/wire"
)

// questions adds what is asked. An answer here is always the person's. The others have tools for theirs, so that it is known who they are.
func questions(c *core.Core, all func(pattern string, f func(r *http.Request) (any, error)), byAgent func(ctx context.Context) bool) {
	all("GET /v1/questions", func(r *http.Request) (any, error) {
		if byAgent(r.Context()) { // the companion's are among them
			return nil, core.Refuse("%s, not a command of an agent", ownQuestions)
		}
		limit, err := num(r, "limit", 100, 1000)
		if err != nil {
			return nil, err
		}
		list, seq, err := c.Questions(r.Context(), int(limit))
		return map[string]any{"seq": seq, "questions": list}, err
	})
	all("POST /v1/questions", func(r *http.Request) (any, error) {
		var in wire.NewQuestion
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.Ask(r.Context(), in)
	})
	all("POST /v1/questions/{id}/answer", func(r *http.Request) (any, error) {
		var in wire.NewAnswer
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.Reply(r.Context(), r.PathValue("id"), "", in)
	})
	all("POST /v1/questions/{id}/pass", func(r *http.Request) (any, error) {
		var in wire.From
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.PassOn(r.Context(), r.PathValue("id"), in.From)
	})
	all("POST /v1/questions/{id}/withdraw", func(r *http.Request) (any, error) {
		var in wire.From
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.Withdraw(r.Context(), r.PathValue("id"), in.From, in.Why)
	})
}

const ownQuestions = "only the person sees and answers the questions here"
