package api

import (
	"net/http"

	"swarm/internal/core"
	"swarm/wire"
)

// designs adds the character of the companion, and what a client drew for it. Commands of agents can look at it, and Handler refuses the rest.
func designs(c *core.Core, on func(pattern string, f func(r *http.Request) (any, error))) {
	on("GET /v1/designs", func(r *http.Request) (any, error) { return c.Designs(r.Context()) })
	on("POST /v1/designs", func(r *http.Request) (any, error) {
		var in wire.Wear
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.Wear(r.Context(), in)
	})
	on("POST /v1/drawings/{id}", func(r *http.Request) (any, error) {
		var in wire.Drawn
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return struct{}{}, c.Drawn(r.Context(), r.PathValue("id"), in)
	})
}
