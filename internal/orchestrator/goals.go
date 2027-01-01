package orchestrator

import (
	"cmp"
	"context"
	"fmt"

	"swarm/internal/afar"
	"swarm/internal/tools"
	"swarm/wire"
)

// What the companion does with the goals of the person. It is told all open ones at each step, so nothing here reads them.
// A goal is on the computer of its threads.
var goalTools = []tools.Tool[*bench]{
	tools.New("add_goal", "Remember something that the person wants to get done.",
		`{"type":"object","properties":{
			"want":{"type":"string","description":"what they want, in their words"},
			"done_when":{"type":"string","description":"what counts as done"},
			"stands":{"type":"string","description":"where it stands, in one sentence"},
			"waits":{"type":"string","description":"what waits on the person, if anything"},
			"threads":{"type":"array","items":{"type":"string"},"description":"IDs of threads that are on it already"},
			"computer":{"type":"string","description":"name of another computer, if its threads are there or will be"}},
		"required":["want","done_when","stands"],"additionalProperties":false}`,
		func(ctx context.Context, b *bench, in struct {
			Want     string
			DoneWhen string `json:"done_when"`
			Stands   string
			Waits    string
			Threads  []string
			Computer string
		}) (string, error) {
			c, far, err := b.where(ctx, in.Computer)
			if err == nil {
				err = b.together(c, in.Threads...)
			}
			if err != nil {
				return "", err
			}
			goal, on := wire.NewGoal{Want: in.Want, DoneWhen: in.DoneWhen, Stands: in.Stands, Waits: in.Waits, Threads: in.Threads}, ""
			var g wire.Goal
			if far {
				on = " on " + c.Name
				err = b.does(ctx, c, "", func(a wire.Afar) (err error) {
					g, err = b.far.AddGoal(ctx, c, wire.AfarGoal{Afar: a, Goal: goal})
					return
				})
			} else {
				g, err = b.core.AddGoal(ctx, goal, false)
			}
			if err != nil {
				return "", err
			}
			return "Kept as " + g.ID + on + ".", nil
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
			ch := wire.GoalChange{Want: in.Want, DoneWhen: in.DoneWhen, Stands: in.Stands, Waits: in.Waits, AddThreads: in.Add, RemoveThreads: in.Remove}
			if in.Reopen {
				open := wire.GoalOpen
				ch.Status = &open
			}
			if err := b.changeGoal(ctx, in.Goal, ch); err != nil {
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
			done := wire.GoalDone
			if err := b.changeGoal(ctx, in.Goal, wire.GoalChange{Stands: &in.Stands, Status: &done}); err != nil {
				return "", err
			}
			return "It is done.", nil
		}),
}

// changeGoal changes a goal where it is.
func (b *bench) changeGoal(ctx context.Context, goal string, ch wire.GoalChange) error {
	c, _, far := b.there(goal)
	if err := b.together(c, append(ch.AddThreads, ch.RemoveThreads...)...); err != nil {
		return err
	}
	if !far {
		_, err := b.core.ChangeGoal(ctx, goal, ch, false)
		return err
	}
	return b.does(ctx, c, "", func(a wire.Afar) error {
		_, err := b.far.ChangeGoal(ctx, c, goal, wire.AfarGoalChange{Afar: a, Change: ch})
		return err
	})
}

// together says whether all of these are on that computer, or with an empty one on this. What nobody knows is refused there.
func (b *bench) together(on afar.Computer, ids ...string) error {
	for _, id := range ids {
		c, _, far := b.there(id)
		if c.ID != on.ID && (far || b.own(id)) {
			return fmt.Errorf("%s is on %s. A goal has only threads of its own computer", id, cmp.Or(c.Name, thisOne))
		}
	}
	return nil
}
