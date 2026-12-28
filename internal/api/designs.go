package api

import (
	"net/http"

	"swarm/internal/core"
	"swarm/wire"
)

// designs adds the character of the companion. Commands of agents can look at it, and Handler refuses the rest.
func designs(c *core.Core, on func(pattern string, f func(r *http.Request) (any, error))) {
	on("GET /v1/designs", func(r *http.Request) (any, error) { return c.Designs(r.Context()) })
	on("POST /v1/designs", func(r *http.Request) (any, error) {
		var in wire.Wear
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.Wear(r.Context(), in)
	})
}
