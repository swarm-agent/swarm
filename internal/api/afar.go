package api

import (
	"net/http"
	"strings"

	"swarm/internal/core"
	"swarm/wire"
)

// afar adds what the companion of another computer does here, in the limits that the core sets it.
func afar(c *core.Core, on func(pattern string, f func(r *http.Request) (any, error))) {
	on("POST /v1/afar/threads", func(r *http.Request) (any, error) {
		var in wire.AfarThread
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.StartAfar(r.Context(), in)
	})
	on("POST /v1/afar/threads/{id}/messages", func(r *http.Request) (any, error) {
		var in wire.AfarMessage
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.WriteAfar(r.Context(), r.PathValue("id"), in)
	})
	on("POST /v1/afar/threads/arrange", func(r *http.Request) (any, error) {
		var in wire.AfarArrange
		if err := body(r, &in); err != nil {
			return nil, err
		}
		list, err := c.ArrangeAfar(r.Context(), in)
		return map[string]any{"threads": list}, err
	})
	on("POST /v1/afar/goals", func(r *http.Request) (any, error) {
		var in wire.AfarGoal
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.AddGoalAfar(r.Context(), in)
	})
	on("POST /v1/afar/goals/{id}", func(r *http.Request) (any, error) {
		var in wire.AfarGoalChange
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.ChangeGoalAfar(r.Context(), r.PathValue("id"), in)
	})
	on("POST /v1/afar/questions/{id}/answer", func(r *http.Request) (any, error) {
		var in wire.AfarAnswer
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.ReplyAfar(r.Context(), r.PathValue("id"), in)
	})
	on("POST /v1/afar/questions/{id}/pass", func(r *http.Request) (any, error) {
		var in wire.Afar
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.PassAfar(r.Context(), r.PathValue("id"), in)
	})
	on("POST /v1/afar/join", func(r *http.Request) (any, error) {
		var in wire.Join
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.Join(r.Context(), in)
	})
	on("POST /v1/afar/news", func(r *http.Request) (any, error) {
		var in wire.NewsAsked
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.News(r.Context(), in)
	})
	on("POST /v1/afar/said", func(r *http.Request) (any, error) {
		var in wire.SaidAsked
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.SaidAfar(r.Context(), in)
	})
	on("POST /v1/afar/leave", func(r *http.Request) (any, error) {
		var in wire.NewsAsked
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return struct{}{}, c.Leave(r.Context(), in)
	})
	for what, do := range map[string]func(r *http.Request, in wire.Afar) (wire.Session, error){
		"stop": func(r *http.Request, in wire.Afar) (wire.Session, error) {
			return c.StopAfar(r.Context(), r.PathValue("id"), in)
		},
		"lead": func(r *http.Request, in wire.Afar) (wire.Session, error) {
			return c.LeadAfar(r.Context(), r.PathValue("id"), in)
		},
	} {
		on("POST /v1/afar/threads/{id}/"+what, func(r *http.Request) (any, error) {
			var in wire.Afar
			if err := body(r, &in); err != nil {
				return nil, err
			}
			return do(r, in)
		})
	}
}

// beyond says whether the companion of another computer asks for what is not for it.
func beyond(r *http.Request) bool {
	if r.Header.Get(wire.Asks) == "" {
		return false
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		return strings.HasPrefix(r.URL.Path+"/", "/v1/computers/") || strings.HasPrefix(r.URL.Path+"/", "/v1/learned/") || strings.HasPrefix(r.URL.Path+"/", "/v1/browser/") || r.FormValue("draws") != ""
	case http.MethodPost:
		return !strings.HasPrefix(r.URL.Path, "/v1/afar/")
	}
	return true
}
