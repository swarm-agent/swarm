package api

import (
	"context"
	"net/http"

	"swarm/internal/core"
	"swarm/wire"
)

// goals adds what the person does with their goals. The companion has tools for that, with less that they may do.
func goals(c *core.Core, all func(pattern string, f func(r *http.Request) (any, error)), byAgent func(ctx context.Context) bool) {
	on := func(pattern string, f func(r *http.Request) (any, error)) {
		all(pattern, func(r *http.Request) (any, error) {
			if byAgent(r.Context()) {
				return nil, core.Refuse("%s, not a command of an agent", ownGoals)
			}
			return f(r)
		})
	}
	on("GET /v1/goals", func(r *http.Request) (any, error) {
		limit, err := num(r, "limit", 100, 1000)
		if err != nil {
			return nil, err
		}
		list, seq, err := c.Goals(r.Context(), int(limit))
		return map[string]any{"seq": seq, "goals": list}, err
	})
	on("POST /v1/goals", func(r *http.Request) (any, error) {
		var in wire.NewGoal
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.AddGoal(r.Context(), in, true)
	})
	on("PATCH /v1/goals/{id}", func(r *http.Request) (any, error) {
		var in wire.GoalChange
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.ChangeGoal(r.Context(), r.PathValue("id"), in, true)
	})
}

const ownGoals = "only the person and the companion see and change the goals"
