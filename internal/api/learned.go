package api

import (
	"context"
	"net/http"

	"swarm/internal/core"
	"swarm/wire"
)

// learned adds what the person does with what the companion learned about them. Nobody else sees it: see beyond too.
func learned(c *core.Core, all func(pattern string, f func(r *http.Request) (any, error)), byAgent func(ctx context.Context) bool) {
	all("GET /v1/learned", func(r *http.Request) (any, error) {
		if byAgent(r.Context()) {
			return nil, core.Refuse("%s, not a command of an agent", ownLearned)
		}
		return c.Learned(r.Context())
	})
	all("PATCH /v1/learned/{id}", func(r *http.Request) (any, error) {
		var in wire.LearnedChange
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.CorrectLearned(r.Context(), r.PathValue("id"), in.Text)
	})
	all("DELETE /v1/learned/{id}", func(r *http.Request) (any, error) {
		return struct{}{}, c.ForgetLearned(r.Context(), r.PathValue("id"))
	})
}

const ownLearned = "only the person sees and changes what the companion learned about them"
