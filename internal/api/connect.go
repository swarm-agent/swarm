package api

import (
	"context"
	"errors"
	"net/http"

	"swarm/internal/core"
)

// connect has the requests that connect a provider. What they take is secret: it is in no
// answer, also not in one that says what was wrong with the request.
func connect(c *core.Core, on func(string, func(*http.Request) (any, error)), byAgent func(context.Context) bool) {
	mine := func(pattern string, f func(r *http.Request, name string) (any, error)) {
		on(pattern, func(r *http.Request) (any, error) {
			if byAgent(r.Context()) {
				return nil, core.Refuse("only the person connects providers, not a command of an agent")
			}
			return f(r, r.PathValue("name"))
		})
	}
	secret := func(r *http.Request, into any, want string) error {
		if body(r, into) != nil {
			return bad{errors.New("the body has to be " + want)}
		}
		return nil
	}
	mine("PUT /v1/providers/{name}/key", func(r *http.Request, name string) (any, error) {
		var in struct{ Key string }
		if err := secret(r, &in, `{"key": "..."}`); err != nil {
			return nil, err
		}
		if in.Key == "" {
			return nil, bad{errors.New("there is no key")}
		}
		return c.SetKey(r.Context(), name, in.Key)
	})
	mine("DELETE /v1/providers/{name}/key", func(r *http.Request, name string) (any, error) { return c.SetKey(r.Context(), name, "") })
	mine("POST /v1/providers/{name}/signin", func(r *http.Request, name string) (any, error) {
		var in struct{ Port int }
		if err := secret(r, &in, `{"port": 12345}`); err != nil {
			return nil, err
		}
		return c.SignIn(r.Context(), name, in.Port)
	})
	mine("PUT /v1/providers/{name}/signin", func(r *http.Request, name string) (any, error) {
		var in struct{ Address string }
		if err := secret(r, &in, `{"address": "/..."}`); err != nil {
			return nil, err
		}
		return c.SignedIn(r.Context(), name, in.Address)
	})
	mine("DELETE /v1/providers/{name}/signin", func(r *http.Request, name string) (any, error) { return c.SignOut(r.Context(), name) })
}
