package orchestrator

import (
	"context"
	"maps"
	"slices"

	"swarm/internal/core"
	"swarm/internal/tools"
	"swarm/wire"
)

const envFields = `
			"about":{"type":"string","description":"one sentence: what it is for"},
			"setup":{"type":"string","description":"shell script that makes a fresh copy ready, such as npm ci. It has no admin rights, and programs it starts end with it"},
			"check":{"type":"string","description":"short shell command that shows whether the setup works, not the project's whole tests"},
			"server":{"type":"string","description":"only if it is on another computer: user@host"},`

var environmentTools = []tools.Tool[*bench]{
	tools.New("read_environment", "Everything about one environment, with its setup and variables.",
		`{"type":"object","properties":{"environment":{"type":"string"}},"required":["environment"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct{ Environment string }) (string, error) {
			all, err := b.core.Environments(ctx)
			if err != nil {
				return "", err
			}
			e, err := core.FindEnvironment(all, in.Environment)
			if err != nil {
				return "", err
			}
			return b.env(ctx, e)
		}),
	tools.New("add_environment", "Add an environment. Take its setup from the person or the project's own files, not from a guess. Every task that uses it gets its own.",
		`{"type":"object","properties":{
			"name":{"type":"string"},`+envFields+`
			"projects":{"type":"array","items":{"type":"string"},"description":"names"},
			"variables":{"type":"object","additionalProperties":{"type":"string"},"description":"never a secret"}},
		"required":["name","about","projects"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct {
			Name, About, Setup, Check, Server string
			Projects                          []string
			Variables                         map[string]string
		}) (string, error) {
			e, err := b.core.CreateEnvironment(ctx, wire.Environment{Name: in.Name, About: in.About, Setup: in.Setup, Check: in.Check, Server: in.Server, Projects: in.Projects, Variables: in.Variables})
			if err != nil {
				return "", err
			}
			s, err := b.env(ctx, e)
			return "Added. " + s, err
		}),
	tools.New("update_environment", "Change an environment. Give only what changes; an empty text clears a field. Tasks see it the next time they start or go on.",
		`{"type":"object","properties":{
			"environment":{"type":"string","description":"its name now"},
			"name":{"type":"string"},`+envFields+`
			"add_projects":`+list+`,"remove_projects":`+list+`,
			"set_variables":{"type":"object","additionalProperties":{"type":"string"}},
			"remove_variables":`+list+`},
		"required":["environment"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct {
			Environment string
			wire.EnvironmentChange
		}) (string, error) {
			e, err := b.core.UpdateEnvironment(ctx, in.Environment, in.EnvironmentChange)
			if err != nil {
				return "", err
			}
			s, err := b.env(ctx, e)
			return "Saved. " + s, err
		}),
	tools.New("remove_environment", "Delete an environment. On a server, nothing is changed.",
		`{"type":"object","properties":{"environment":{"type":"string"}},"required":["environment"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct{ Environment string }) (string, error) {
			e, err := b.core.DeleteEnvironment(ctx, in.Environment)
			if err != nil {
				return "", err
			}
			s, err := b.env(ctx, e)
			if err != nil {
				return "", err
			}
			all, err := b.core.Tasks(ctx, "", 1000)
			if err != nil {
				return "", err
			}
			used := slices.DeleteFunc(all, func(t wire.Session) bool { return t.Environment != e.ID || t.Status != wire.Running })
			if len(used) > 0 {
				lines, err := b.lines(ctx, used)
				if err != nil {
					return "", err
				}
				s += "\nThese running tasks have it until they end:\n" + lines
			}
			return "Removed. It was: " + s, nil
		}),
}

func (b *bench) env(ctx context.Context, e wire.Environment) (string, error) {
	projects, err := b.core.Projects(ctx)
	if err != nil {
		return "", err
	}
	s := envCard(e, projects)
	if e.Setup != "" {
		s += "\nSetup:\n" + e.Setup
	}
	if e.Check != "" {
		s += "\nCheck:\n" + e.Check
	}
	var vars []string
	for _, k := range slices.Sorted(maps.Keys(e.Variables)) {
		vars = append(vars, k+"="+e.Variables[k])
	}
	return s + bullets("Variables", vars) + bullets("Commands do not get these variables", core.Unset(e)), nil
}
