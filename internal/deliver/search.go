package deliver

import (
	"context"
	"fmt"
	"time"

	"swarm/internal/core"
	"swarm/internal/repo"
	"swarm/wire"
)

// If several commits are new since the last good one, the check of commits between finds the one that broke
// it. Each answer halves what is left, and is saved at once as the last good or the first bad one, so
// a search that was cut off goes on from there. The newest commit and the search take turns.

// between lists the commits after the last good one up to a bad one, the newest first. It is empty if there is no
// such good one.
func (j *job) between(ctx context.Context, bad string) ([]repo.Arrival, error) {
	good := j.p.Checked
	if good == "" || bad == "" || !j.repo.Holds(ctx, j.tip, bad) || !j.repo.Holds(ctx, bad, good) {
		return nil, nil
	}
	return j.repo.Arrivals(ctx, good, bad)
}

// breaks names the task whose work a commit is, the only one between a good and a bad one. Both are empty
// if there is no such task.
func (j *job) breaks(ctx context.Context, one repo.Arrival) (work, by string, err error) {
	if !j.repo.Follows(ctx, one.Commit, j.p.Checked) {
		return "", "", nil
	}
	if by, err = j.core.Made(ctx, one.Commit, one.Title); err != nil || by == "" {
		return "", "", err
	}
	return one.Commit, by, nil
}

// goOn does the next check of a search that has begun, if there is one to do now.
func (j *job) goOn(ctx context.Context) (wait time.Duration, did bool, err error) {
	s := j.p.Search
	if s == nil || s.Unclear != "" || time.Now().UnixMilli() < s.Again {
		return 0, false, nil
	}
	list, err := j.between(ctx, j.p.First)
	if err != nil || len(list) < 2 {
		return 0, false, err
	}
	if err := j.core.May(ctx); err != nil {
		return 0, false, err
	}
	wait, err = j.look(ctx, list)
	return wait, true, err
}

// look checks the commit in the middle of the list.
func (j *job) look(ctx context.Context, list []repo.Arrival) (time.Duration, error) {
	tries := 1
	if s := j.p.Search; s != nil {
		if left := time.Until(time.UnixMilli(s.Again)); left > 0 {
			return min(left, lookEvery), nil
		}
		tries = s.Tries + 1
	}
	mid := list[len(list)/2].Commit
	if err := j.note(ctx, nil, func(p *core.Delivery) {
		if p.Search == nil {
			p.Search = &core.Search{}
		}
		if p.State == wire.DeliverBad {
			p.Why = fmt.Sprintf("%s. Two repairs did not help. One of %d commits broke it, and a check of %.9s narrows that down", p.Cause, len(list), mid)
		}
	}); err != nil {
		return 0, err
	}
	done, err := j.turns.Beside(ctx)
	if err != nil {
		return 0, err
	}
	defer done()
	there := j.p.Done
	if there != "" && !j.repo.Has(ctx, there) {
		there = ""
	}
	a, err := j.try(ctx, mid, there)
	if err != nil {
		return 0, err
	}
	return 0, j.note(ctx, nil, func(p *core.Delivery) {
		s := &core.Search{}
		switch {
		case a.kind == good:
			p.Checked = mid
		case a.kind == bad:
			p.First = mid
		case a.kind == lost && tries < mostTries:
			s.Tries, s.Again = tries, time.Now().Add(again[tries-1]).UnixMilli()
		default:
			s.Unclear = fmt.Sprintf("%.9s: %s", mid, a.why)
		}
		p.Search = s
	})
}
