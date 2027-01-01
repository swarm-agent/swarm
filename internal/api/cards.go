package api

import (
	"net/http"

	"swarm/internal/core"
	"swarm/wire"
)

// cards adds what is about projects, environments, tasks and automations.
func cards(c *core.Core, on func(pattern string, f func(r *http.Request) (any, error))) {
	on("GET /v1/projects", func(r *http.Request) (any, error) {
		list, err := c.Projects(r.Context())
		return map[string]any{"projects": list}, err
	})
	on("POST /v1/projects", func(r *http.Request) (any, error) {
		var in wire.Project
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.CreateProject(r.Context(), in)
	})
	on("GET /v1/projects/{ref}", func(r *http.Request) (any, error) {
		list, err := c.Projects(r.Context())
		if err != nil {
			return nil, err
		}
		return core.FindProject(list, r.PathValue("ref"))
	})
	on("PATCH /v1/projects/{ref}", func(r *http.Request) (any, error) {
		var in wire.ProjectChange
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.UpdateProject(r.Context(), r.PathValue("ref"), in)
	})
	on("DELETE /v1/projects/{ref}", func(r *http.Request) (any, error) {
		p, _, err := c.DeleteProject(r.Context(), r.PathValue("ref"))
		return p, err
	})

	on("GET /v1/environments", func(r *http.Request) (any, error) {
		list, err := c.Environments(r.Context())
		return map[string]any{"environments": list}, err
	})
	on("POST /v1/environments", func(r *http.Request) (any, error) {
		var in wire.Environment
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.CreateEnvironment(r.Context(), in)
	})
	on("GET /v1/environments/{ref}", func(r *http.Request) (any, error) {
		list, err := c.Environments(r.Context())
		if err != nil {
			return nil, err
		}
		return core.FindEnvironment(list, r.PathValue("ref"))
	})
	on("PATCH /v1/environments/{ref}", func(r *http.Request) (any, error) {
		var in wire.EnvironmentChange
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.UpdateEnvironment(r.Context(), r.PathValue("ref"), in)
	})
	on("DELETE /v1/environments/{ref}", func(r *http.Request) (any, error) {
		return c.DeleteEnvironment(r.Context(), r.PathValue("ref"))
	})

	on("GET /v1/tasks", func(r *http.Request) (any, error) {
		limit, err := num(r, "limit", 100, 1000)
		if err != nil {
			return nil, err
		}
		list, err := c.Tasks(r.Context(), r.FormValue("chat"), int(limit))
		return map[string]any{"tasks": list}, err
	})
	on("POST /v1/tasks/{id}/merge", func(r *http.Request) (any, error) {
		return c.MergeTask(r.Context(), "", r.PathValue("id"))
	})
	on("POST /v1/tasks", func(r *http.Request) (any, error) {
		var in wire.NewTask
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.StartTask(r.Context(), in)
	})
	on("POST /v1/chats/{id}/take", func(r *http.Request) (any, error) {
		var in struct{ Tasks []string }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		list, err := c.TakeTasks(r.Context(), r.PathValue("id"), in.Tasks)
		return map[string]any{"tasks": list}, err
	})

	on("GET /v1/automations", func(r *http.Request) (any, error) {
		list, err := c.Automations(r.Context())
		return map[string]any{"automations": list}, err
	})
	on("POST /v1/automations", func(r *http.Request) (any, error) {
		var in wire.Automation
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.CreateAutomation(r.Context(), in, nil)
	})
	on("PATCH /v1/automations/{id}", func(r *http.Request) (any, error) {
		var in wire.AutomationChange
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return c.ChangeAutomation(r.Context(), r.PathValue("id"), in, nil)
	})
	on("DELETE /v1/automations/{id}", func(r *http.Request) (any, error) {
		return c.DeleteAutomation(r.Context(), r.PathValue("id"), "")
	})
	on("POST /v1/automations/{id}/run", func(r *http.Request) (any, error) {
		return c.RunAutomation(r.Context(), r.PathValue("id"))
	})
	on("GET /v1/automations/{id}/runs", func(r *http.Request) (any, error) {
		list, err := c.Runs(r.Context(), r.PathValue("id"), 50)
		return map[string]any{"sessions": list}, err
	})
}
