package deliver

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"swarm/internal/core"
	"swarm/internal/repo"
	"swarm/wire"
)

const (
	askAgain = 15 * time.Minute // a remote that has something else, or cannot be reached for long
)

// waits are the times until a remote that cannot be reached is asked again.
var waits = []time.Duration{15 * time.Second, time.Minute, 4 * time.Minute, askAgain}

// job is one step for one project. p is what is saved of it.
type job struct {
	*Deliverer
	p    core.Delivery
	name string // of the project
	repo repo.Repo
	to   repo.Remote
	tip  string // the newest commit here
	// there is the newest commit of the remote, once it was asked
	there string
}

// step does the next thing, and says how long nothing has to be done after it.
func (d *Deliverer) step(ctx context.Context, p core.Delivery) (time.Duration, error) {
	j := &job{Deliverer: d, p: p, name: d.project(ctx, p.Project), to: repo.Remote{Address: p.Remote, Branch: p.Branch, Key: p.Key}}
	var err error
	if j.repo, err = repo.Find(ctx, p.Folder); err == nil {
		j.tip, err = j.repo.Tip(ctx, p.From)
	}
	if err != nil {
		if ctx.Err() != nil {
			return 0, context.Cause(ctx)
		}
		return lookEvery, j.trouble(ctx, wire.DeliverWaits, err.Error(), func(p *core.Delivery) {
			if p.Before == nil {
				was := p.Delivery
				p.Before = &was
			}
		})
	}
	if was := p.Before; was != nil {
		if err := j.note(ctx, nil, func(p *core.Delivery) {
			p.State, p.Commit, p.Why, p.Said, p.Before = was.State, was.Commit, was.Why, was.Said, nil
		}); err != nil {
			return 0, err
		}
	}
	if p.Undo == nil && p.Search != nil && p.Search.Turn {
		if wait, did, err := j.goOn(ctx); did || err != nil {
			return wait, err
		}
	}
	if p.Undo != nil || j.tip == p.Settled && (p.State == wire.DeliverBad || p.State == stopped) {
		if err := d.core.May(ctx); err != nil {
			return 0, err
		}
		if p.Undo != nil {
			return j.takeOut(ctx)
		}
		return j.mend(ctx)
	}
	left := time.Until(time.UnixMilli(p.Again))
	waits := left > 0 && (p.Tried == "" || p.Tried == j.tip)
	if j.tip == p.Settled || waits {
		if wait, did, err := j.goOn(ctx); did || err != nil {
			return wait, err
		}
	}
	if j.tip == p.Settled {
		return lookEvery, nil
	}
	if waits {
		return min(left, lookEvery), nil
	}
	if p.Key != "" {
		if _, err := os.Stat(p.Key); err != nil {
			return lookEvery, j.trouble(ctx, wire.DeliverWaits, "the key "+p.Key+" is not there", nil)
		}
	}
	if err := d.core.May(ctx); err != nil { // not in a new Swarm that is still being tried
		return 0, err
	}
	return j.next(ctx)
}

func (j *job) next(ctx context.Context) (time.Duration, error) {
	there, err := j.repo.Newest(ctx, j.runner, j.to)
	if err != nil {
		return j.away(ctx, err)
	}
	if there != "" && !(j.repo.Has(ctx, there) && (j.repo.Holds(ctx, j.tip, there) || j.repo.Holds(ctx, there, j.tip))) {
		if there, err = j.repo.Bring(ctx, j.runner, j.to); err != nil {
			return j.away(ctx, err)
		}
		if !j.repo.Holds(ctx, j.tip, there) {
			return lookEvery, j.behind(ctx, there)
		}
	}
	has := func(commit string) bool { return there != "" && j.repo.Holds(ctx, there, commit) }
	j.repo.Brought(ctx, j.p.Branch)
	if has(j.tip) {
		return lookEvery, j.done(ctx, j.tip)
	}
	if good := j.p.Good; good != "" {
		switch {
		case has(good): // Swarm was killed right after the push
			return 0, j.done(ctx, good)
		case j.repo.Holds(ctx, j.tip, good) && (there == "" || j.repo.Holds(ctx, good, there)):
			return j.push(ctx, good, there)
		} // or the branch here, or the one there, went another way
	}
	j.there = there
	if is, err := j.stays(ctx, false); is || err != nil {
		return lookEvery, err
	}
	return j.check(ctx, there)
}

// push delivers a commit whose check said that it is good.
func (j *job) push(ctx context.Context, good, there string) (time.Duration, error) {
	err := j.note(ctx, nil, func(p *core.Delivery) { p.State, p.Commit, p.Why, p.Said = wire.DeliverPushes, good, "", "" })
	if err != nil {
		return 0, err
	}
	err = j.repo.Push(ctx, j.runner, j.to, good)
	switch {
	case err == nil:
		return 0, j.done(ctx, good)
	case !errors.Is(err, repo.ErrRefused) && !errors.Is(err, repo.ErrDenied):
		return j.away(ctx, err)
	}
	if now, e := j.repo.Newest(ctx, j.runner, j.to); e == nil && now != there {
		return 0, nil // somebody else pushed just now: look at that first
	}
	return 0, j.trouble(ctx, wire.DeliverStuck, err.Error(), func(p *core.Delivery) {
		p.Commit, p.Good = good, ""
		if j.tip == good {
			p.Settled = good
		}
	})
}

// done notes that a commit is on the branch of the remote.
func (j *job) done(ctx context.Context, commit string) error {
	return j.note(ctx, nil, func(p *core.Delivery) {
		if p.State, p.Commit, p.Why, p.Said = wire.DeliverDone, commit, "", ""; p.Done != commit {
			p.Done, p.DoneAt = commit, time.Now().UnixMilli()
		}
		if p.Good == commit || j.tip == commit {
			p.Good = ""
		}
		if j.tip == commit {
			p.Settled, p.Stays = commit, nil
		}
		p.Tries, p.Tried, p.Again, p.Told, p.Seen = 0, "", 0, "", ""
		p.Failed = 0
		p.Calm()
	})
}

// away is for a remote that gave no answer, or lets nobody in.
func (j *job) away(ctx context.Context, err error) (time.Duration, error) {
	if ctx.Err() != nil {
		return 0, context.Cause(ctx)
	}
	if errors.Is(err, repo.ErrDenied) { // asking again changes nothing
		return lookEvery, j.trouble(ctx, wire.DeliverStuck, err.Error(), func(p *core.Delivery) { p.Commit, p.Settled = j.tip, j.tip })
	}
	n := j.p.Tries
	if j.p.Tried != "" {
		n = 0
	}
	wait := waits[min(n, len(waits)-1)]
	set := func(p *core.Delivery) {
		p.Commit, p.Tries, p.Tried, p.Again = j.tip, n+1, "", time.Now().Add(wait).UnixMilli()
	}
	if n+1 < len(waits) { // nobody has to hear of a moment without a network
		return wait, j.note(ctx, nil, func(p *core.Delivery) { set(p); p.State, p.Why = wire.DeliverWaits, err.Error() })
	}
	return wait, j.trouble(ctx, wire.DeliverWaits, err.Error(), set)
}

// behind tells the chat of the newest work to bring in what only the remote has.
func (j *job) behind(ctx context.Context, there string) error {
	var news *core.News
	if j.p.Seen != there {
		list, arrived, err := j.arrivals(ctx, there)
		if err != nil {
			return err
		}
		news = j.sayBehind(there, list, arrived)
	}
	return j.note(ctx, news, func(p *core.Delivery) {
		p.State, p.Commit, p.Said, p.Seen = wire.DeliverBehind, j.tip, "", there
		p.Why = fmt.Sprintf("%s has commit %.9s, which is not here. It has to be brought in first", j.p.Branch, there)
		p.Tries, p.Tried, p.Again = 0, j.tip, time.Now().Add(askAgain).UnixMilli()
	})
}

// trouble is what the person has to know, and no fault of a commit. They hear of each once.
func (j *job) trouble(ctx context.Context, state, why string, set func(*core.Delivery)) error {
	var news *core.News
	if j.p.Told != why {
		news = &core.News{Title: "Work of " + j.name + " is not delivered", Short: why}
	} else if j.p.State == state && (set == nil || j.p.Before != nil) {
		return nil
	}
	return j.note(ctx, news, func(p *core.Delivery) {
		if set != nil {
			set(p)
		}
		p.State, p.Why, p.Told = state, why, why
	})
}

func (j *job) note(ctx context.Context, news *core.News, set func(*core.Delivery)) error {
	p, err := j.core.NoteDelivery(ctx, j.p.Project, j.p.DeliverySetting, func(p *core.Delivery) *core.News {
		set(p)
		return news
	})
	if err == nil {
		j.p = p
	}
	return err
}

// arrivals is what a commit would deliver, and which tasks made it.
func (j *job) arrivals(ctx context.Context, there string) ([]repo.Arrival, map[string]wire.Session, error) {
	list, err := j.repo.Arrivals(ctx, there, j.tip)
	if err != nil {
		return nil, nil, err
	}
	ids := make([]string, len(list))
	for i, a := range list {
		ids[i] = a.Commit
	}
	arrived, err := j.core.Arrived(ctx, ids)
	return list, arrived, err
}

func (d *Deliverer) project(ctx context.Context, id string) string {
	list, _ := d.core.Projects(ctx)
	if p, err := core.FindProject(list, id); err == nil {
		return p.Name
	}
	return "a project"
}
