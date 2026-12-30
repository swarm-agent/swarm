package deliver

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"swarm/internal/core"
	"swarm/internal/repo"
	"swarm/wire"
)

// A commit that is not good is repaired by a task, one at a time for a project. If it is still not good
// with the second one, the work that broke it is taken out again; search.go finds it among several. Meanwhile step goes on
// with newer commits. All that is decided here goes by what is saved, so it is the same after a kill.

const (
	mostRepairs = 2
	stopped     = "stopped" // the state in which an older Swarm gave up. It is like bad
)

// mend does the next thing about the newest commit, which is not good.
func (j *job) mend(ctx context.Context) (time.Duration, error) {
	if j.p.Cause == "" { // an older Swarm found it
		if err := j.note(ctx, nil, func(p *core.Delivery) { p.State, p.Cause = wire.DeliverBad, p.Why }); err != nil {
			return 0, err
		}
	}
	var last wire.Session
	if j.p.Repair != "" {
		var asks bool
		var err error
		if last, asks, err = j.core.LastRepair(ctx, j.p.Repair); err != nil && !errors.Is(err, core.ErrNotFound) {
			return 0, err
		}
		switch {
		case last.Status == wire.Running:
			return lookEvery, j.because(ctx, "The task "+last.ID+" repairs it", func(p *core.Delivery) { p.Halted = false })
		case asks: // it goes on with the answer. If the question ends without one, it is like any repair that did not finish
			return lookEvery, j.because(ctx, "Its repair, the task "+last.ID+", waits for an answer to its question", func(p *core.Delivery) { p.Halted = false })
		case last.Waits != "":
			return lookEvery, j.trouble(ctx, wire.DeliverBad, fmt.Sprintf("%s. Its repair, the task %s, is finished and cannot go in yet: %s", j.p.Cause, last.ID, last.Waits), nil)
		case last.Status == wire.Idle && last.Branch != "" && last.Merged == "" && !last.Unfinished:
			return lookEvery, j.trouble(ctx, wire.DeliverBad, fmt.Sprintf("%s. Its repair, the task %s, is finished and waits on its branch until you want it merged, as this project does", j.p.Cause, last.ID), nil)
		}
	}
	if j.p.GaveUp == j.tip {
		return lookEvery, nil
	}
	if last.Merged != "" && !j.repo.Holds(ctx, j.tip, last.Merged) {
		if now, err := j.repo.Tip(ctx, j.p.From); err != nil || now != j.tip {
			return 0, err // it went in just now
		}
	}
	if last.Status == wire.Stopped && j.p.Repairs > 0 && !j.p.Halted {
		return lookEvery, j.because(ctx, "Its repair, the task "+last.ID+", was stopped, and no other begins before a newer commit", func(p *core.Delivery) {
			p.Halted, p.GaveUp = true, j.tip
		})
	}
	if why, err := j.core.NoRepair(ctx); err != nil {
		return 0, err
	} else if why != "" {
		return lookEvery, j.trouble(ctx, wire.DeliverBad, j.p.Cause+". No repair begins now: "+why, nil)
	}
	// What the last one put in did not help, and goes when the work goes that it was for.
	repaired := j.p.Repaired
	if last.Merged != "" && j.p.Repairs > 0 && !slices.Contains(repaired, last.Merged) {
		one, err := j.repo.Arrivals(ctx, last.Merged+"^", last.Merged)
		if err != nil {
			return 0, err
		}
		if len(one) == 1 {
			if by, err := j.core.Made(ctx, last.Merged, one[0].Title); err != nil {
				return 0, err
			} else if by == last.ID {
				repaired = append(slices.Clone(repaired), last.Merged)
			}
		}
	}
	if j.p.Repairs < mostRepairs || j.p.Halted {
		return j.repair(ctx, last, repaired)
	}
	return j.undo(ctx, repaired)
}

// repair begins the next task.
func (j *job) repair(ctx context.Context, last wire.Session, repaired []string) (time.Duration, error) {
	from := j.p.Checked
	if from == "" || !j.repo.Has(ctx, from) {
		if from = j.p.Done; from != "" && !j.repo.Has(ctx, from) {
			from = ""
		}
	}
	list, arrived, err := j.arrivals(ctx, from)
	if err != nil {
		return 0, err
	}
	number := j.p.Repairs + 1
	if j.p.Halted {
		number = j.p.Repairs
	}
	before := ""
	if number > 1 && !j.p.Halted && last.ID != "" {
		if before, err = j.core.Report(ctx, last.ID); err != nil {
			return 0, err
		}
	}
	r := core.Repair{Title: fmt.Sprintf("Repair %.9s", j.tip), Brief: j.sayRepair(list, arrived, number > 1, before)}
	if number > 1 {
		r.Title += ", second try"
	}
	for _, a := range list {
		if s, ok := arrived[a.Commit]; ok {
			r.New = append(r.New, s)
		}
	}
	p, err := j.core.StartRepair(ctx, j.p, r, func(p *core.Delivery, task string) {
		p.Repair, p.Repairs, p.Repaired, p.Halted, p.GaveUp = task, number, repaired, false, ""
		p.State, p.Why = wire.DeliverBad, p.Cause+". The task "+task+" repairs it"
	})
	var no core.Refused
	if errors.As(err, &no) {
		return lookEvery, j.trouble(ctx, wire.DeliverBad, j.p.Cause+". No repair could begin: "+err.Error(), nil)
	} else if err != nil {
		return 0, err
	}
	j.p = p
	return lookEvery, nil
}

// undo makes the commit that takes out the work that broke it, with its repairs. If it is not known which work
// that is, or others built on it, it stays.
func (j *job) undo(ctx context.Context, repaired []string) (time.Duration, error) {
	why := "it is not known which work broke it"
	if j.p.Broke == "" {
		list, err := j.between(ctx, j.p.First)
		if err != nil {
			return 0, err
		}
		switch s := j.p.Search; {
		case s != nil && s.Unclear != "":
			why = "the search for the work that broke it came to no answer: " + s.Unclear
		case len(list) > 1:
			return j.look(ctx, list)
		case len(list) == 1:
			work, by, err := j.breaks(ctx, list[0])
			if err != nil {
				return 0, err
			}
			if why = fmt.Sprintf("%.9s, which broke it, is the work of no task, or its task put in more since, so it stays", list[0].Commit); work != "" {
				if err := j.note(ctx, nil, func(p *core.Delivery) { p.Broke, p.BrokeBy = work, by }); err != nil {
					return 0, err
				}
			}
		}
	}
	if j.p.Broke != "" {
		works := append([]string{j.p.Broke}, repaired...)
		slices.Reverse(works)
		text := fmt.Sprintf("Take out %.9s, which broke the check\n\nTwo repairs did not help. This undoes:\n", j.p.Broke)
		for _, w := range works {
			text += w + "\n"
		}
		commit, err := j.repo.Undo(ctx, j.tip, works, text)
		if err == nil && j.p.Quick != "" { // it can bring a line again that the work removed
			said, e := j.quick(ctx, []string{commit})
			if e != nil {
				return 0, e
			}
			if said[commit].No != "" {
				err = fmt.Errorf("%w: that would bring back what the quick part of the check refuses", repo.ErrTangled)
			}
		}
		if err == nil {
			if err = j.note(ctx, nil, func(p *core.Delivery) {
				p.Repaired, p.Undo = repaired, &core.Undo{Commit: commit, Top: j.tip}
			}); err != nil {
				return 0, err
			}
			return j.takeOut(ctx)
		}
		if ctx.Err() != nil {
			return 0, context.Cause(ctx)
		} else if !errors.Is(err, repo.ErrTangled) {
			return 0, err
		}
		why = fmt.Sprintf("the work that broke it, %.9s, stays: %v", j.p.Broke, err)
	}
	news := &core.News{Title: "Work of " + j.name + " is not good", Short: fmt.Sprintf("Commit %.9s was not pushed. Two repairs did not help, and %s. Swarm goes on with the next commit.", j.tip, why)}
	return lookEvery, j.note(ctx, news, func(p *core.Delivery) {
		p.Why = p.Cause + ". Two repairs did not help, and " + why
		p.Repair, p.Repairs, p.Repaired, p.Halted, p.GaveUp = "", 0, repaired, false, j.tip
		p.Search = nil
	})
}

// takeOut puts that commit on the branch, and gives the work back to its agent. Swarm can have ended
// after the first.
func (j *job) takeOut(ctx context.Context) (time.Duration, error) {
	u := *j.p.Undo
	if !j.repo.Holds(ctx, j.tip, u.Commit) {
		if j.tip != u.Top { // newer work is there, and is checked first
			return 0, j.note(ctx, nil, func(p *core.Delivery) { p.Undo = nil })
		}
		wait, err := j.repo.Move(ctx, j.p.From, u.Top, u.Commit)
		if err != nil {
			return 0, err
		}
		if wait != "" {
			if now, err := j.repo.Tip(ctx, j.p.From); err != nil || now != j.tip {
				return 0, err
			}
			return lookEvery, j.trouble(ctx, wire.DeliverBad, fmt.Sprintf("%s. The work that broke it, %.9s, cannot be taken out of %s yet: %s", j.p.Cause, j.p.Broke, j.p.From, wait), nil)
		}
	}
	p, err := j.core.BackToAgent(ctx, j.p, j.name, j.sayBack())
	if err == nil {
		j.p = p
	}
	return 0, err
}

// because says what is done about a commit that is not good, if that is new.
func (j *job) because(ctx context.Context, what string, set func(*core.Delivery)) error {
	why := j.p.Cause + ". " + what
	if j.p.State == wire.DeliverBad && j.p.Why == why {
		return nil
	}
	return j.note(ctx, nil, func(p *core.Delivery) {
		if set != nil {
			set(p)
		}
		p.State, p.Why = wire.DeliverBad, why
	})
}
