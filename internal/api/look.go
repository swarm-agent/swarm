package api

import (
	"net/http"

	"swarm/internal/core"
	"swarm/wire"
)

// look adds how the app looks. Commands of agents can read it, and Handler refuses the rest.
func look(c *core.Core, on func(pattern string, f func(r *http.Request) (any, error))) {
	on("GET /v1/look", func(r *http.Request) (any, error) { return c.Look(r.Context()) })
	on("PUT /v1/look", func(r *http.Request) (any, error) {
		var in wire.Look
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.SetLook(r.Context(), in)
	})
}
