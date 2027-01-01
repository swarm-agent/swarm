package api

import (
	"context"
	"net/http"

	"swarm/internal/core"
	"swarm/wire"
)

// companion adds what is about the companion. What is below /companion/ it does itself, in the
// limits that the core sets it.
func companion(c *core.Core, all func(pattern string, f func(r *http.Request) (any, error)), byAgent func(ctx context.Context) bool) {
	on := func(pattern string, f func(r *http.Request) (any, error)) {
		all(pattern, func(r *http.Request) (any, error) {
			if byAgent(r.Context()) {
				return nil, core.Refuse("only the companion does this, not a command of an agent")
			}
			return f(r)
		})
	}
	all("GET /v1/companion", func(r *http.Request) (any, error) { return c.Now(r.Context()) })
	// This one is the person's.
	all("POST /v1/companion/work_again", func(r *http.Request) (any, error) { return c.WorkAgain(r.Context()) })
	on("POST /v1/companion/threads", func(r *http.Request) (any, error) {
		var in wire.NewThread
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.StartThread(r.Context(), in)
	})
	on("POST /v1/companion/threads/{id}/messages", func(r *http.Request) (any, error) {
		var in wire.NewMessage
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.WriteThread(r.Context(), r.PathValue("id"), in)
	})
	on("POST /v1/companion/threads/{id}/lead", func(r *http.Request) (any, error) {
		var in wire.Words
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.LeadThread(r.Context(), r.PathValue("id"), in.Words)
	})
	on("POST /v1/companion/threads/{id}/stop", func(r *http.Request) (any, error) { return c.StopThread(r.Context(), r.PathValue("id")) })
}
