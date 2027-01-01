package orchestrator

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"swarm/internal/core"
	"swarm/internal/repo"
	"swarm/internal/tools"
	"swarm/wire"
)

const list = `{"type":"array","items":{"type":"string"}}`

var projectTools = []tools.Tool[*bench]{
	tools.New("read_project", "Everything about one project: its card, notes, environments, the state of its repositories and its last tasks. Read the notes before you brief a task.",
		`{"type":"object","properties":{"project":{"type":"string","description":"name or nickname"}},"required":["project"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct{ Project string }) (string, error) {
			there := b.projectThere(ctx, in.Project)
			p, err := b.project(ctx, in.Project)
			if err != nil && there != "" {
				return there, nil
			} else if err != nil {
				return "", err
			}
			s, err := b.whole(ctx, p)
			if there != "" {
				s = "On this computer: " + s + "\n\n" + there
			}
			return s, err
		}),
	tools.New("add_project", "Add a project. Look into its folder first, so that the sentence about it is true. One project can have several repositories.",
		`{"type":"object","properties":{
			"name":{"type":"string"},
			"about":{"type":"string","description":"one sentence: what it is"},
			"folders":`+list+`,
			"nicknames":`+list+`,
			"notes":`+list+`,
			"create":{"type":"boolean","description":"only for something new: makes the folders, with Git"}},
		"required":["name","about","folders"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct {
			Name, About               string
			Folders, Nicknames, Notes []string
			Create                    bool
		}) (string, error) {
			for i, f := range in.Folders {
				path, err := b.pc.full(f)
				if err != nil {
					return "", err
				}
				if in.Create {
					if err := b.pc.mayMake(path); err != nil {
						return "", err
					}
				}
				in.Folders[i] = path
			}
			card := wire.Project{Name: in.Name, About: in.About, Folders: in.Folders, Nicknames: in.Nicknames, Notes: in.Notes}
			if in.Create {
				// Everything is checked first, or folders would stay behind.
				if err := b.core.CanCreateProject(ctx, card); err != nil {
					return "", err
				}
				for _, f := range in.Folders {
					if err := repo.CanStart(ctx, f); err != nil {
						return "", err
					}
				}
				for _, f := range in.Folders {
					if err := repo.Start(ctx, f); err != nil {
						return "", err
					}
				}
			}
			p, err := b.core.CreateProject(ctx, card)
			if err != nil {
				return "", err
			}
			return "Added. " + b.card(p), nil
		}),
	tools.New("suggest_projects", "Show the person projects they could add, as cards to accept, turn off or change. It adds nothing itself. Give it all of them each time: it replaces what was shown. Only for setting up several folders at once, not for one that the person named.",
		`{"type":"object","properties":{"projects":{"type":"array","minItems":1,"maxItems":40,"items":{"type":"object","properties":{
			"name":{"type":"string"},
			"about":{"type":"string","description":"one short sentence: what it is"},
			"folders":`+list+`,
			"nicknames":`+list+`},
		"required":["name","about","folders"],"additionalProperties":false}}},
		"required":["projects"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct {
			Projects []struct {
				Name, About        string
				Folders, Nicknames []string
			}
		}) (string, error) {
			seen := map[string]bool{}
			once := func(what string) error {
				if seen[what] {
					return fmt.Errorf("%s is there twice", what)
				}
				seen[what] = true
				return nil
			}
			for _, s := range in.Projects {
				if err := once(strings.ToLower(s.Name)); err != nil {
					return "", err
				}
				for i, f := range s.Folders {
					path, err := b.pc.full(f)
					if err != nil {
						return "", err
					}
					r, err := repo.Find(ctx, path)
					if err != nil {
						return "", fmt.Errorf("%s: %w", f, err)
					}
					if _, err := r.Head(ctx); err != nil {
						return "", err
					}
					if s.Folders[i] = r.Root; once(r.Root) != nil {
						return "", fmt.Errorf("%s is there twice", f)
					}
				}
				if err := b.core.CanCreateProject(ctx, wire.Project{Name: s.Name, About: s.About, Folders: s.Folders, Nicknames: s.Nicknames}); err != nil {
					return "", fmt.Errorf("%s: %w", s.Name, err)
				}
			}
			return "Shown. They are added when the person accepts them there. If the person says yes here instead, use add_project for each. Now end your turn.", nil
		}),
	tools.New("update_project", "Change a project's card. Give only what changes.",
		`{"type":"object","properties":{
			"project":{"type":"string","description":"name or nickname"},
			"name":{"type":"string"},
			"about":{"type":"string"},
			"into":{"type":"string","description":"the branch that finished work goes into; empty for the one that is open in the folder"},
			"by_hand":{"type":"boolean","description":"true: finished work stays on its own branch until the person asks for it with merge_task"},
			"add_nicknames":`+list+`,"remove_nicknames":`+list+`,
			"add_folders":`+list+`,"remove_folders":`+list+`,
			"add_notes":`+list+`,"remove_notes":`+list+`},
		"required":["project"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct {
			Project string
			wire.ProjectChange
		}) (string, error) {
			for _, folders := range [][]string{in.AddFolders, in.RemoveFolders} {
				for i, f := range folders {
					path, err := b.pc.full(f)
					if err != nil {
						return "", err
					}
					folders[i] = path
				}
			}
			p, err := b.core.UpdateProject(ctx, in.Project, in.ProjectChange)
			if err != nil {
				return "", err
			}
			return "Saved. " + b.card(p) + bullets("Notes", p.Notes), nil
		}),
	tools.New("remove_project", "Take a project off the list. Its files, branches and tasks stay.",
		`{"type":"object","properties":{"project":{"type":"string"}},"required":["project"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct{ Project string }) (string, error) {
			p, envs, err := b.core.DeleteProject(ctx, in.Project)
			if err != nil {
				return "", err
			}
			s := "Removed: " + b.card(p) + bullets("Its notes were", p.Notes)
			for _, e := range envs {
				if len(e.Projects) == 1 { // as it was before
					s += fmt.Sprintf("\nThe environment %s belongs to no project now.", e.Name)
				}
			}
			return s, nil
		}),
}

func (b *bench) project(ctx context.Context, ref string) (wire.Project, error) {
	all, err := b.core.Projects(ctx)
	if err != nil {
		return wire.Project{}, err
	}
	return core.FindProject(all, ref)
}

func (b *bench) whole(ctx context.Context, p wire.Project) (string, error) {
	s := b.card(p) + bullets("Notes", p.Notes) + "\nRepositories:"
	for _, f := range p.Folders {
		now := "the folder is gone"
		if _, err := os.Stat(f); err == nil {
			if r, err := repo.Find(ctx, f); err != nil {
				now = err.Error()
			} else {
				now = r.Now(ctx)
			}
		}
		s += "\n- " + b.pc.short(f) + ": " + now
	}
	delivered, err := b.core.Deliveries(ctx)
	if err != nil {
		return "", err
	}
	if on := goesOn(p, delivered); on != "" {
		i := slices.IndexFunc(delivered, func(d core.Delivery) bool { return d.Project == p.ID })
		d := delivered[i]
		s += "\nDelivering:" + on + " " + d.State
		if d.Commit != "" {
			s += fmt.Sprintf(", commit %.9s", d.Commit)
		}
		if d.Why != "" {
			s += ": " + d.Why
		}
		if d.Done != "" {
			s += fmt.Sprintf(". Pushed so far: %.9s", d.Done)
		}
	}
	envs, err := b.core.Environments(ctx)
	if err != nil {
		return "", err
	}
	var names []string
	for _, e := range envs {
		if slices.Contains(e.Projects, p.ID) {
			names = append(names, e.Name)
		}
	}
	if len(names) > 0 {
		s += "\nEnvironments: " + strings.Join(names, ", ")
	}
	tasks, err := b.core.Tasks(ctx, "", 200)
	if err != nil {
		return "", err
	}
	tasks = slices.DeleteFunc(tasks, func(t wire.Session) bool { return t.Project != p.ID })
	if len(tasks) > 0 {
		lines, err := b.lines(ctx, tasks[:min(len(tasks), 5)])
		if err != nil {
			return "", err
		}
		s += "\nLast tasks:\n" + lines
	}
	return s, nil
}

func bullets(head string, list []string) string {
	if len(list) == 0 {
		return ""
	}
	return "\n" + head + ":\n- " + strings.Join(list, "\n- ")
}
