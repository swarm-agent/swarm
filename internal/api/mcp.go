package api

import (
	"errors"
	"net/http"

	"swarm/internal/core"
	"swarm/internal/mcp"
	"swarm/wire"
)

// toolServers has the MCP servers of the person. Commands of agents can look at them, and Handler refuses the rest. The values
// of variables and headers, and all of a sign-in, are secret: they are in no answer, also not in one that says what was wrong with the request.
func toolServers(c *core.Core, s *mcp.Servers, on func(string, func(*http.Request) (any, error))) {
	answer := func(v any, err error) (any, error) {
		var no mcp.Refused
		if errors.As(err, &no) {
			return nil, bad{err}
		}
		if errors.Is(err, mcp.ErrNotFound) {
			return nil, core.ErrNotFound
		}
		return v, err
	}
	on("GET /v1/mcp", func(r *http.Request) (any, error) {
		seq := c.Seq() // before the rest, as in Sessions
		return wire.MCPServers{Seq: seq, Servers: s.List()}, nil
	})
	on("POST /v1/mcp", func(r *http.Request) (any, error) {
		var in wire.NewMCPServer
		if body(r, &in) != nil {
			return nil, bad{errors.New(`the body has to be like {"name": "...", "command": "...", "variables": {"NAME": "value"}} or {"name": "...", "address": "https://...", "headers": {"Name": "value"}}`)}
		}
		return answer(s.Add(in))
	})
	on("PATCH /v1/mcp/{id}", func(r *http.Request) (any, error) {
		var in wire.MCPChange
		if body(r, &in) != nil {
			return nil, bad{errors.New("the body can only have name, command, address, on, set_variables, remove_variables, set_headers and remove_headers; values are text")}
		}
		return answer(s.Change(r.PathValue("id"), in))
	})
	on("POST /v1/mcp/{id}/try", func(r *http.Request) (any, error) { return answer(s.Again(r.PathValue("id"))) })
	on("POST /v1/mcp/{id}/signin", func(r *http.Request) (any, error) {
		var in struct{ Port int }
		if body(r, &in) != nil {
			return nil, bad{errors.New(`the body has to be {"port": 12345}`)}
		}
		return answer(s.SignIn(r.Context(), r.PathValue("id"), in.Port))
	})
	on("PUT /v1/mcp/{id}/signin", func(r *http.Request) (any, error) {
		var in struct{ Address string }
		if body(r, &in) != nil {
			return nil, bad{errors.New(`the body has to be {"address": "/..."}`)}
		}
		return answer(s.Answer(r.Context(), r.PathValue("id"), in.Address))
	})
	on("DELETE /v1/mcp/{id}", func(r *http.Request) (any, error) { return answer(struct{}{}, s.Remove(r.PathValue("id"))) })
}
