package client

import (
	"context"
	"net/url"

	"swarm/wire"
)

func (c *Client) Projects(ctx context.Context) ([]wire.Project, error) {
	var out struct{ Projects []wire.Project }
	err := c.call(ctx, "GET", "/projects", nil, &out)
	return out.Projects, err
}

func (c *Client) CreateProject(ctx context.Context, in wire.Project) (p wire.Project, err error) {
	err = c.call(ctx, "POST", "/projects", in, &p)
	return
}

// UpdateProject takes a project's ID, name or nickname, as do the others.
func (c *Client) UpdateProject(ctx context.Context, ref string, in wire.ProjectChange) (p wire.Project, err error) {
	err = c.call(ctx, "PATCH", "/projects/"+url.PathEscape(ref), in, &p)
	return
}

func (c *Client) DeleteProject(ctx context.Context, ref string) error {
	return c.call(ctx, "DELETE", "/projects/"+url.PathEscape(ref), nil, nil)
}

func (c *Client) Environments(ctx context.Context) ([]wire.Environment, error) {
	var out struct{ Environments []wire.Environment }
	err := c.call(ctx, "GET", "/environments", nil, &out)
	return out.Environments, err
}

func (c *Client) CreateEnvironment(ctx context.Context, in wire.Environment) (e wire.Environment, err error) {
	err = c.call(ctx, "POST", "/environments", in, &e)
	return
}

func (c *Client) UpdateEnvironment(ctx context.Context, ref string, in wire.EnvironmentChange) (e wire.Environment, err error) {
	err = c.call(ctx, "PATCH", "/environments/"+url.PathEscape(ref), in, &e)
	return
}

func (c *Client) DeleteEnvironment(ctx context.Context, ref string) error {
	return c.call(ctx, "DELETE", "/environments/"+url.PathEscape(ref), nil, nil)
}

// Tasks lists the tasks of a chat, or all of them with an empty chat.
func (c *Client) Tasks(ctx context.Context, chat string) ([]wire.Session, error) {
	var out struct{ Tasks []wire.Session }
	err := c.call(ctx, "GET", "/tasks?limit=1000&chat="+url.QueryEscape(chat), nil, &out)
	return out.Tasks, err
}

func (c *Client) StartTask(ctx context.Context, in wire.NewTask) (s wire.Session, err error) {
	err = c.call(ctx, "POST", "/tasks", in, &s)
	return
}

// Merge brings in the work of a task that stayed on its own branch.
func (c *Client) Merge(ctx context.Context, task string) (s wire.Session, err error) {
	err = c.call(ctx, "POST", "/tasks/"+url.PathEscape(task)+"/merge", nil, &s)
	return s, err
}

// Take gives tasks to another chat.
func (c *Client) Take(ctx context.Context, chat string, tasks ...string) error {
	return c.call(ctx, "POST", "/chats/"+url.PathEscape(chat)+"/take", map[string]any{"tasks": tasks}, nil)
}

func (c *Client) Wakeups(ctx context.Context, chat string) ([]wire.Wakeup, error) {
	var out struct{ Wakeups []wire.Wakeup }
	err := c.call(ctx, "GET", "/wakeups?chat="+url.QueryEscape(chat), nil, &out)
	return out.Wakeups, err
}

func (c *Client) SetWakeup(ctx context.Context, in wire.Wakeup) (w wire.Wakeup, err error) {
	err = c.call(ctx, "POST", "/wakeups", in, &w)
	return
}

func (c *Client) CancelWakeup(ctx context.Context, id string) error {
	return c.call(ctx, "DELETE", "/wakeups/"+url.PathEscape(id), nil, nil)
}
