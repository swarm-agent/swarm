package orchestrator

import (
	"context"

	"swarm/internal/tools"
	"swarm/wire"
)

// What the companion does with the goals of the person. It is told all open ones at each step, so nothing here reads them.
var goalTools = []tools.Tool[*bench]{
	tools.New("add_goal", "Remember something that the person wants to get done.",
		`{"type":"object","properties":{
			"want":{"type":"string","description":"what they want, in their words"},
			"done_when":{"type":"string","description":"what counts as done"},
			"stands":{"type":"string","description":"where it stands, in one sentence"},
			"waits":{"type":"string","description":"what waits on the person, if anything"},
			"threads":{"type":"array","items":{"type":"string"},"description":"IDs of threads that are on it already"}},
		"required":["want","done_when","stands"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct {
			Want     string
			DoneWhen string `json:"done_when"`
			Stands   string
			Waits    string
			Threads  []string
		}) (string, error) {
			if err := b.here(in.Threads...); err != nil {
				return "", err
			}
			g, err := b.core.AddGoal(ctx, wire.NewGoal{Want: in.Want, DoneWhen: in.DoneWhen, Stands: in.Stands, Waits: in.Waits, Threads: in.Threads}, false)
			if err != nil {
				return "", err
			}
			return "Kept as " + g.ID + ".", nil
		}),
	tools.New("change_goal", "Change what is said of a goal, or open one again that was done. Give only what changes.",
		`{"type":"object","properties":{
			"goal":{"type":"string","description":"its ID"},
			"stands":{"type":"string","description":"where it stands, in one sentence"},
			"waits":{"type":"string","description":"what waits on the person; empty if nothing does any more"},
			"want":{"type":"string","description":"only if the person wants something else now"},
			"done_when":{"type":"string","description":"only if they say so"},
			"add_threads":{"type":"array","items":{"type":"string"},"description":"IDs"},
			"remove_threads":{"type":"array","items":{"type":"string"},"description":"IDs"},
			"reopen":{"type":"boolean"}},
		"required":["goal"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct {
			Goal          string
			Stands, Waits *string
			Want          *string
			DoneWhen      *string  `json:"done_when"`
			Add           []string `json:"add_threads"`
			Remove        []string `json:"remove_threads"`
			Reopen        bool
		}) (string, error) {
			if err := b.here(append(in.Add, in.Goal)...); err != nil {
				return "", err
			}
			ch := wire.GoalChange{Want: in.Want, DoneWhen: in.DoneWhen, Stands: in.Stands, Waits: in.Waits, AddThreads: in.Add, RemoveThreads: in.Remove}
			if in.Reopen {
				open := wire.GoalOpen
				ch.Status = &open
			}
			if _, err := b.core.ChangeGoal(ctx, in.Goal, ch, false); err != nil {
				return "", err
			}
			return "Changed.", nil
		}),
	tools.New("finish_goal", "A goal is done, or the person no longer wants it.",
		`{"type":"object","properties":{
			"goal":{"type":"string","description":"its ID"},
			"stands":{"type":"string","description":"what came of it, in one sentence"}},
		"required":["goal","stands"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct{ Goal, Stands string }) (string, error) {
			if err := b.here(in.Goal); err != nil {
				return "", err
			}
			done := wire.GoalDone
			if _, err := b.core.ChangeGoal(ctx, in.Goal, wire.GoalChange{Stands: &in.Stands, Status: &done}, false); err != nil {
				return "", err
			}
			return "It is done.", nil
		}),
}
